package mp3

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

var (
	// ErrEmpty indicates the supplied input has zero bytes.
	ErrEmpty = errors.New("mp3 input is empty")
	// ErrInvalidMP3 indicates the input is not a valid MPEG Layer III stream.
	ErrInvalidMP3 = errors.New("invalid mp3 audio stream")
)

const maxLeadingZeroPadding = 4096

// Info describes a validated MP3 audio stream.
type Info struct {
	DurationSeconds int64
	SizeBytes       int64
	FrameCount      int64
}

type frameHeader struct {
	version         int // 3=MPEG1, 2=MPEG2, 0=MPEG2.5
	sampleRate      int
	samplesPerFrame int
	frameLen        int
	sideInfoSize    int
}

var (
	bitratesV1  = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	bitratesV2  = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	sampleRates = map[int][3]int{
		3: {44100, 48000, 32000},
		2: {22050, 24000, 16000},
		0: {11025, 12000, 8000},
	}
)

// Inspect validates an MP3 stream without loading it entirely into memory and computes its duration.
func Inspect(r io.ReadSeeker) (Info, error) {
	if r == nil {
		return Info{}, fmt.Errorf("%w: nil reader", ErrInvalidMP3)
	}

	totalSize, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return Info{}, fmt.Errorf("seek end: %w", err)
	}
	if totalSize == 0 {
		return Info{}, ErrEmpty
	}

	audioEnd := totalSize
	if totalSize >= 128 {
		if _, err := r.Seek(totalSize-128, io.SeekStart); err != nil {
			return Info{}, fmt.Errorf("seek id3v1: %w", err)
		}
		var tag [3]byte
		if _, err := io.ReadFull(r, tag[:]); err != nil {
			return Info{}, fmt.Errorf("read id3v1: %w", err)
		}
		if bytes.Equal(tag[:], []byte("TAG")) {
			audioEnd = totalSize - 128
		}
	}

	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return Info{}, fmt.Errorf("seek start: %w", err)
	}

	br := bufio.NewReaderSize(io.LimitReader(r, audioEnd), 64*1024)
	offset, err := skipID3v2Tags(br)
	if err != nil {
		return Info{}, err
	}

	offset, err = skipLeadingZeros(br, offset)
	if err != nil {
		return Info{}, err
	}

	if offset >= audioEnd {
		return Info{}, fmt.Errorf("%w: no audio frames found", ErrInvalidMP3)
	}

	var frameCount int64
	var totalSeconds float64

	for offset < audioEnd {
		var hdrBytes [4]byte
		if _, err := io.ReadFull(br, hdrBytes[:]); err != nil {
			return Info{}, fmt.Errorf("%w: truncated frame header: %v", ErrInvalidMP3, err)
		}
		hdr, ok := parseFrameHeader(hdrBytes)
		if !ok {
			return Info{}, fmt.Errorf("%w: invalid frame header at offset %d", ErrInvalidMP3, offset)
		}

		payloadLen := hdr.frameLen - 4
		if offset+int64(hdr.frameLen) > audioEnd {
			return Info{}, fmt.Errorf("%w: truncated frame at offset %d", ErrInvalidMP3, offset)
		}

		if frameCount == 0 {
			payload := make([]byte, payloadLen)
			if _, err := io.ReadFull(br, payload); err != nil {
				return Info{}, fmt.Errorf("%w: truncated first frame payload: %v", ErrInvalidMP3, err)
			}
			offset += int64(hdr.frameLen)
			frameCount++
			totalSeconds += float64(hdr.samplesPerFrame) / float64(hdr.sampleRate)

			if vbrFrames, hasVBR := parseVBRFrameCount(hdr, payload); hasVBR && vbrFrames > 0 {
				if offset < audioEnd {
					var nextHdr [4]byte
					if _, err := io.ReadFull(br, nextHdr[:]); err != nil {
						return Info{}, fmt.Errorf("%w: truncated audio after VBR header: %v", ErrInvalidMP3, err)
					}
					if _, ok := parseFrameHeader(nextHdr); !ok {
						return Info{}, fmt.Errorf("%w: invalid frame after VBR header", ErrInvalidMP3)
					}
				}
				dur := float64(vbrFrames) * float64(hdr.samplesPerFrame) / float64(hdr.sampleRate)
				return Info{
					DurationSeconds: int64(math.Round(dur)),
					SizeBytes:       totalSize,
					FrameCount:      int64(vbrFrames),
				}, nil
			}
			continue
		}

		if _, err := br.Discard(payloadLen); err != nil {
			return Info{}, fmt.Errorf("%w: truncated frame payload: %v", ErrInvalidMP3, err)
		}
		offset += int64(hdr.frameLen)
		frameCount++
		totalSeconds += float64(hdr.samplesPerFrame) / float64(hdr.sampleRate)
	}

	if frameCount == 0 {
		return Info{}, fmt.Errorf("%w: zero audio frames", ErrInvalidMP3)
	}

	return Info{
		DurationSeconds: int64(math.Round(totalSeconds)),
		SizeBytes:       totalSize,
		FrameCount:      frameCount,
	}, nil
}

func skipID3v2Tags(br *bufio.Reader) (int64, error) {
	var skipped int64
	for {
		peek, err := br.Peek(3)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, bufio.ErrBufferFull) {
				return skipped, nil
			}
			return 0, fmt.Errorf("%w: %v", ErrInvalidMP3, err)
		}
		if !bytes.Equal(peek, []byte("ID3")) {
			return skipped, nil
		}

		var header [10]byte
		if _, err := io.ReadFull(br, header[:]); err != nil {
			return 0, fmt.Errorf("%w: truncated ID3v2 header", ErrInvalidMP3)
		}
		major := header[3]
		flags := header[5]
		if major == 0xFF || header[4] == 0xFF {
			return 0, fmt.Errorf("%w: invalid ID3v2 version", ErrInvalidMP3)
		}
		for _, b := range header[6:10] {
			if b&0x80 != 0 {
				return 0, fmt.Errorf("%w: invalid ID3v2 syncsafe size", ErrInvalidMP3)
			}
		}

		tagBodySize := int64(header[6])<<21 | int64(header[7])<<14 | int64(header[8])<<7 | int64(header[9])
		if major == 4 && flags&0x10 != 0 {
			tagBodySize += 10
		}

		discarded, err := io.CopyN(io.Discard, br, tagBodySize)
		if err != nil || discarded != tagBodySize {
			return 0, fmt.Errorf("%w: truncated ID3v2 body", ErrInvalidMP3)
		}
		skipped += 10 + tagBodySize
	}
}

func skipLeadingZeros(br *bufio.Reader, offset int64) (int64, error) {
	for i := 0; i < maxLeadingZeroPadding; i++ {
		b, err := br.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return offset, nil
			}
			return offset, fmt.Errorf("%w: %v", ErrInvalidMP3, err)
		}
		if b != 0 {
			if err := br.UnreadByte(); err != nil {
				return offset, err
			}
			return offset, nil
		}
		offset++
	}
	return offset, nil
}

func parseFrameHeader(b [4]byte) (frameHeader, bool) {
	if b[0] != 0xFF || (b[1]&0xE0) != 0xE0 {
		return frameHeader{}, false
	}

	version := int((b[1] >> 3) & 0x03)
	if version == 1 {
		return frameHeader{}, false
	}

	layer := int((b[1] >> 1) & 0x03)
	if layer != 1 { // Layer III only
		return frameHeader{}, false
	}

	bitrateIdx := int((b[2] >> 4) & 0x0F)
	if bitrateIdx == 0 || bitrateIdx == 15 {
		return frameHeader{}, false
	}

	sampleIdx := int((b[2] >> 2) & 0x03)
	if sampleIdx == 3 {
		return frameHeader{}, false
	}

	padding := int((b[2] >> 1) & 0x01)
	channelMode := int((b[3] >> 6) & 0x03)

	rates := sampleRates[version]
	sampleRate := rates[sampleIdx]

	var bitrateKbps, samplesPerFrame, mult, sideInfoSize int
	if version == 3 {
		bitrateKbps = bitratesV1[bitrateIdx]
		samplesPerFrame = 1152
		mult = 144
		if channelMode == 3 {
			sideInfoSize = 17
		} else {
			sideInfoSize = 32
		}
	} else {
		bitrateKbps = bitratesV2[bitrateIdx]
		samplesPerFrame = 576
		mult = 72
		if channelMode == 3 {
			sideInfoSize = 9
		} else {
			sideInfoSize = 17
		}
	}

	frameLen := (mult*(bitrateKbps*1000))/sampleRate + padding
	if frameLen <= 4 {
		return frameHeader{}, false
	}

	return frameHeader{
		version:         version,
		sampleRate:      sampleRate,
		samplesPerFrame: samplesPerFrame,
		frameLen:        frameLen,
		sideInfoSize:    sideInfoSize,
	}, true
}

func parseVBRFrameCount(hdr frameHeader, payload []byte) (uint32, bool) {
	xingOff := hdr.sideInfoSize
	if len(payload) >= xingOff+12 {
		tag := payload[xingOff : xingOff+4]
		if bytes.Equal(tag, []byte("Xing")) || bytes.Equal(tag, []byte("Info")) {
			flags := binary.BigEndian.Uint32(payload[xingOff+4 : xingOff+8])
			if flags&0x01 != 0 {
				return binary.BigEndian.Uint32(payload[xingOff+8 : xingOff+12]), true
			}
			return 0, true
		}
	}

	// VBRI header sits at byte offset 36 of the frame (offset 32 of payload).
	const vbriOff = 32
	if len(payload) >= vbriOff+18 && bytes.Equal(payload[vbriOff:vbriOff+4], []byte("VBRI")) {
		return binary.BigEndian.Uint32(payload[vbriOff+14 : vbriOff+18]), true
	}

	return 0, false
}
