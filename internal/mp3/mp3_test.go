package mp3

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// makeMPEGFrame builds a valid Layer III frame with the given header fields.
// version: 3=MPEG1, 2=MPEG2, 0=MPEG2.5
// bitrateIdx: 1..14, sampleRateIdx: 0..2, channelMode: 0=stereo, 3=mono
func makeMPEGFrame(version, bitrateIdx, sampleRateIdx, padding, channelMode int, payload []byte) []byte {
	bitratesV1 := [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	bitratesV2 := [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	ratesV1 := [3]int{44100, 48000, 32000}
	ratesV2 := [3]int{22050, 24000, 16000}
	ratesV25 := [3]int{11025, 12000, 8000}

	var bitrate, sampleRate, mult int
	if version == 3 {
		bitrate = bitratesV1[bitrateIdx] * 1000
		sampleRate = ratesV1[sampleRateIdx]
		mult = 144
	} else {
		bitrate = bitratesV2[bitrateIdx] * 1000
		if version == 2 {
			sampleRate = ratesV2[sampleRateIdx]
		} else {
			sampleRate = ratesV25[sampleRateIdx]
		}
		mult = 72
	}

	frameLen := (mult*bitrate)/sampleRate + padding
	frame := make([]byte, frameLen)
	frame[0] = 0xFF
	frame[1] = byte(0xE0 | ((version & 0x03) << 3) | (0x01 << 1) | 0x01) // no CRC
	frame[2] = byte(((bitrateIdx & 0x0F) << 4) | ((sampleRateIdx & 0x03) << 2) | ((padding & 0x01) << 1))
	frame[3] = byte((channelMode & 0x03) << 6)
	if len(payload) > 0 && 4+len(payload) <= len(frame) {
		copy(frame[4:], payload)
	}
	return frame
}

func makeID3v2Tag(major byte, flags byte, bodySize int, withFooter bool) []byte {
	total := 10 + bodySize
	if withFooter {
		total += 10
	}
	tag := make([]byte, total)
	copy(tag[0:3], "ID3")
	tag[3] = major
	tag[4] = 0
	tag[5] = flags
	// Syncsafe 28-bit size
	tag[6] = byte((bodySize >> 21) & 0x7F)
	tag[7] = byte((bodySize >> 14) & 0x7F)
	tag[8] = byte((bodySize >> 7) & 0x7F)
	tag[9] = byte(bodySize & 0x7F)
	if withFooter {
		copy(tag[10+bodySize:10+bodySize+3], "3DI")
	}
	return tag
}

func makeID3v1Tag() []byte {
	tag := make([]byte, 128)
	copy(tag[0:3], "TAG")
	copy(tag[3:], "Episode Title")
	return tag
}

func repeatFrames(frame []byte, count int) []byte {
	var buf bytes.Buffer
	buf.Grow(len(frame) * count)
	for range count {
		buf.Write(frame)
	}
	return buf.Bytes()
}

func TestInspectCBR(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		version      int
		bitrateIdx   int
		sampleIdx    int
		frameCount   int
		wantDuration int64
	}{
		{
			name:         "MPEG1 44100Hz 128kbps 3s",
			version:      3,
			bitrateIdx:   9, // 128 kbps
			sampleIdx:    0, // 44100 Hz
			frameCount:   115,
			wantDuration: 3, // 115 * 1152 / 44100 = 3.004s
		},
		{
			name:         "MPEG2 22050Hz 64kbps 2s",
			version:      2,
			bitrateIdx:   8, // 64 kbps
			sampleIdx:    0, // 22050 Hz
			frameCount:   77,
			wantDuration: 2, // 77 * 576 / 22050 = 2.011s
		},
		{
			name:         "MPEG2.5 11025Hz 32kbps 2s",
			version:      0,
			bitrateIdx:   4, // 32 kbps
			sampleIdx:    0, // 11025 Hz
			frameCount:   38,
			wantDuration: 2, // 38 * 576 / 11025 = 1.985s -> rounds to 2
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frame := makeMPEGFrame(tc.version, tc.bitrateIdx, tc.sampleIdx, 0, 0, nil)
			data := repeatFrames(frame, tc.frameCount)

			info, err := Inspect(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("Inspect() unexpected error: %v", err)
			}
			if info.DurationSeconds != tc.wantDuration {
				t.Fatalf("DurationSeconds = %d, want %d", info.DurationSeconds, tc.wantDuration)
			}
			if info.SizeBytes != int64(len(data)) {
				t.Fatalf("SizeBytes = %d, want %d", info.SizeBytes, len(data))
			}
			if info.FrameCount != int64(tc.frameCount) {
				t.Fatalf("FrameCount = %d, want %d", info.FrameCount, tc.frameCount)
			}
		})
	}
}

func TestInspectWithID3Tags(t *testing.T) {
	t.Parallel()

	audio := repeatFrames(makeMPEGFrame(3, 9, 0, 0, 0, nil), 115) // ~3s

	var buf bytes.Buffer
	// ID3v2.3 tag + ID3v2.4 tag with footer + 16-byte zero padding + audio + ID3v1 tag
	buf.Write(makeID3v2Tag(3, 0x00, 256, false))
	buf.Write(makeID3v2Tag(4, 0x10, 128, true))
	buf.Write(make([]byte, 16))
	buf.Write(audio)
	buf.Write(makeID3v1Tag())

	raw := buf.Bytes()
	info, err := Inspect(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("Inspect() unexpected error: %v", err)
	}
	if info.DurationSeconds != 3 {
		t.Fatalf("DurationSeconds = %d, want 3", info.DurationSeconds)
	}
	if info.SizeBytes != int64(len(raw)) {
		t.Fatalf("SizeBytes = %d, want %d", info.SizeBytes, len(raw))
	}
}

func TestInspectVBRHeaders(t *testing.T) {
	t.Parallel()

	t.Run("Xing stereo header", func(t *testing.T) {
		t.Parallel()
		payload := make([]byte, 32+12)
		copy(payload[32:36], "Xing")
		binary.BigEndian.PutUint32(payload[36:40], 0x00000001) // frame count flag
		binary.BigEndian.PutUint32(payload[40:44], 383)        // 383 * 1152 / 44100 = 10.005s

		var buf bytes.Buffer
		buf.Write(makeMPEGFrame(3, 9, 0, 0, 0, payload)) // stereo -> sideInfo 32
		buf.Write(makeMPEGFrame(3, 11, 0, 0, 0, nil))    // valid second frame

		info, err := Inspect(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("Inspect() error = %v", err)
		}
		if info.DurationSeconds != 10 {
			t.Fatalf("DurationSeconds = %d, want 10", info.DurationSeconds)
		}
		if info.FrameCount != 383 {
			t.Fatalf("FrameCount = %d, want 383", info.FrameCount)
		}
	})

	t.Run("Info mono header", func(t *testing.T) {
		t.Parallel()
		payload := make([]byte, 17+12)
		copy(payload[17:21], "Info")
		binary.BigEndian.PutUint32(payload[21:25], 0x00000001)
		binary.BigEndian.PutUint32(payload[25:29], 191) // 191 * 1152 / 44100 = 4.989s -> 5s

		var buf bytes.Buffer
		buf.Write(makeMPEGFrame(3, 9, 0, 0, 3, payload)) // mono -> sideInfo 17
		buf.Write(makeMPEGFrame(3, 9, 0, 0, 3, nil))

		info, err := Inspect(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("Inspect() error = %v", err)
		}
		if info.DurationSeconds != 5 {
			t.Fatalf("DurationSeconds = %d, want 5", info.DurationSeconds)
		}
	})

	t.Run("VBRI header", func(t *testing.T) {
		t.Parallel()
		payload := make([]byte, 32+18)
		copy(payload[32:36], "VBRI")
		binary.BigEndian.PutUint32(payload[46:50], 230) // 230 * 1152 / 44100 = 6.008s

		var buf bytes.Buffer
		buf.Write(makeMPEGFrame(3, 9, 0, 0, 0, payload))
		buf.Write(makeMPEGFrame(3, 9, 0, 0, 0, nil))

		info, err := Inspect(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("Inspect() error = %v", err)
		}
		if info.DurationSeconds != 6 {
			t.Fatalf("DurationSeconds = %d, want 6", info.DurationSeconds)
		}
	})

	t.Run("Headerless VBR frame scan", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		for i := range 153 {
			bitrateIdx := 9 // 128 kbps
			if i%2 == 1 {
				bitrateIdx = 11 // 192 kbps
			}
			buf.Write(makeMPEGFrame(3, bitrateIdx, 0, 0, 0, nil))
		}
		// 153 * 1152 / 44100 = 3.996s -> 4s
		info, err := Inspect(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("Inspect() error = %v", err)
		}
		if info.DurationSeconds != 4 {
			t.Fatalf("DurationSeconds = %d, want 4", info.DurationSeconds)
		}
		if info.FrameCount != 153 {
			t.Fatalf("FrameCount = %d, want 153", info.FrameCount)
		}
	})
}

func TestInspectRejections(t *testing.T) {
	t.Parallel()

	t.Run("empty input", func(t *testing.T) {
		t.Parallel()
		_, err := Inspect(bytes.NewReader(nil))
		if !errors.Is(err, ErrEmpty) {
			t.Fatalf("Inspect(empty) error = %v, want ErrEmpty", err)
		}
	})

	validFrame := makeMPEGFrame(3, 9, 0, 0, 0, nil)
	nonLayer3 := append([]byte(nil), validFrame...)
	nonLayer3[1] = (nonLayer3[1] &^ 0x06) | (0x02 << 1) // Layer II

	xingPayload := make([]byte, 32+12)
	copy(xingPayload[32:36], "Xing")
	binary.BigEndian.PutUint32(xingPayload[36:40], 0x00000001)
	binary.BigEndian.PutUint32(xingPayload[40:44], 100)
	xingFrame := makeMPEGFrame(3, 9, 0, 0, 0, xingPayload)

	vbriPayload := make([]byte, 32+18)
	copy(vbriPayload[32:36], "VBRI")
	binary.BigEndian.PutUint32(vbriPayload[46:50], 100)
	vbriFrame := makeMPEGFrame(3, 9, 0, 0, 0, vbriPayload)

	xingTruncatedSecond := append(append([]byte(nil), xingFrame...), validFrame[:20]...)
	xingTrailingCorrupt := append(append(append([]byte(nil), xingFrame...), validFrame...), []byte("corrupt-trailing-data")...)
	vbriTruncatedSecond := append(append([]byte(nil), vbriFrame...), validFrame[:20]...)

	cases := []struct {
		name string
		data []byte
	}{
		{
			name: "plain text",
			data: []byte("hello world, this is not an mp3 file at all"),
		},
		{
			name: "WAV header",
			data: []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00"),
		},
		{
			name: "PNG header",
			data: []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01"),
		},
		{
			name: "truncated ID3v2 header",
			data: []byte("ID3\x03\x00\x00\x00\x00\x01\x00abcd"),
		},
		{
			name: "ID3v2 tag with zero audio frames",
			data: makeID3v2Tag(3, 0, 64, false),
		},
		{
			name: "non-Layer-III MPEG frame",
			data: nonLayer3,
		},
		{
			name: "truncated audio frame",
			data: validFrame[:len(validFrame)-10],
		},
		{
			name: "corrupted bytes after first frame",
			data: append(append([]byte(nil), validFrame...), []byte("not-a-valid-frame-sync-bytes-here")...),
		},
		{
			name: "Xing header with truncated second frame",
			data: xingTruncatedSecond,
		},
		{
			name: "Xing header with trailing corrupt bytes",
			data: xingTrailingCorrupt,
		},
		{
			name: "VBRI header with truncated second frame",
			data: vbriTruncatedSecond,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := Inspect(bytes.NewReader(tc.data))
			if !errors.Is(err, ErrInvalidMP3) {
				t.Fatalf("Inspect(%s) error = %v, want ErrInvalidMP3", tc.name, err)
			}
		})
	}
}
