package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9renpoto/castd/internal/config"
	"github.com/9renpoto/castd/internal/storage"
)

func makeValidMP3(frames int) []byte {
	// MPEG 1 Layer III, 128 kbps (idx 9), 44100 Hz (idx 0) -> 417 bytes/frame, 1152 samples/frame.
	// 115 frames = 115 * 1152 / 44100 = 3.004s -> 3 seconds.
	frame := make([]byte, 417)
	frame[0] = 0xFF
	frame[1] = 0xFB
	frame[2] = 0x90
	frame[3] = 0x00

	var buf bytes.Buffer
	buf.Grow(len(frame) * frames)
	for range frames {
		buf.Write(frame)
	}
	return buf.Bytes()
}

type multipartPart struct {
	field    string
	filename string
	value    []byte
}

func buildMultipartBody(t *testing.T, parts []multipartPart) (string, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		var w io.Writer
		var err error
		if p.filename != "" {
			w, err = mw.CreateFormFile(p.field, p.filename)
		} else {
			w, err = mw.CreateFormField(p.field)
		}
		if err != nil {
			t.Fatalf("CreateForm(%s) error = %v", p.field, err)
		}
		if _, err := w.Write(p.value); err != nil {
			t.Fatalf("Write(%s) error = %v", p.field, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("mw.Close() error = %v", err)
	}
	return mw.FormDataContentType(), &buf
}

func newTestServer(t *testing.T, mutateCfg func(*config.Config)) (http.Handler, config.Config, *storage.Store) {
	t.Helper()
	dataDir := t.TempDir()
	cfg := config.Config{
		PublicBaseURL:        "https://podcast.example.com",
		DataDir:              dataDir,
		ListenAddr:           "127.0.0.1:8080",
		MaxUploadBytes:       config.DefaultMaxUploadBytes,
		APIToken:             "top-secret-token",
		AllowUnauthenticated: false,
		Podcast: config.PodcastConfig{
			Title:       "Private Cast",
			Description: "Test Podcast",
			Language:    "en",
			Link:        "https://podcast.example.com",
		},
	}
	if mutateCfg != nil {
		mutateCfg(&cfg)
	}
	store, err := storage.Open(cfg)
	if err != nil {
		t.Fatalf("storage.Open() error = %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewHandler(cfg, store, logger), cfg, store
}

func decodeErrorCode(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("Unmarshal error response %q: %v", string(body), err)
	}
	if payload.Error.Code == "" || payload.Error.Message == "" {
		t.Fatalf("incomplete error payload: %s", string(body))
	}
	return payload.Error.Code
}

func TestHealthzUnauthenticatedAndFailure(t *testing.T) {
	t.Parallel()

	h, cfg, _ := newTestServer(t, nil)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("GET /healthz body = %s", rec.Body.String())
	}
	if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(rec.Body.Len()); got != want {
		t.Fatalf("GET /healthz Content-Length = %q, want %q", got, want)
	}

	// Remove data directory to simulate storage unavailability.
	if err := os.RemoveAll(cfg.DataDir); err != nil {
		t.Fatalf("RemoveAll() error = %v", err)
	}
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /healthz after removal status = %d, want 503", rec2.Code)
	}
	decodeErrorCode(t, rec2.Body.Bytes())
}

func TestAuthMiddleware(t *testing.T) {
	t.Parallel()

	h, _, _ := newTestServer(t, nil)

	cases := []struct {
		name   string
		header string
	}{
		{name: "missing header", header: ""},
		{name: "basic scheme", header: "Basic dXNlcjpwYXNz"},
		{name: "wrong bearer token", header: "Bearer wrong-token"},
		{name: "empty bearer token", header: "Bearer "},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/api/episodes", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Fatalf("WWW-Authenticate = %q, want Bearer", got)
			}
			if got := rec.Header().Get("Connection"); got != "close" {
				t.Fatalf("Connection = %q, want close", got)
			}
			if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(rec.Body.Len()); got != want {
				t.Fatalf("Content-Length = %q, want %q", got, want)
			}
			if code := decodeErrorCode(t, rec.Body.Bytes()); code != "unauthorized" {
				t.Fatalf("error code = %q, want unauthorized", code)
			}
		})
	}

	t.Run("allow unauthenticated", func(t *testing.T) {
		t.Parallel()
		unauthH, _, _ := newTestServer(t, func(c *config.Config) {
			c.APIToken = ""
			c.AllowUnauthenticated = true
		})
		rec := httptest.NewRecorder()
		unauthH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/episodes", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
}

func TestPutGetDeleteEpisodeLifecycle(t *testing.T) {
	t.Parallel()

	h, cfg, _ := newTestServer(t, nil)
	mp3Bytes := makeValidMP3(115) // 3 seconds

	// Empty list initially.
	listReq := httptest.NewRequest(http.MethodGet, "/api/episodes", nil)
	listReq.Header.Set("Authorization", "Bearer top-secret-token")
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/episodes status = %d, want 200", listRec.Code)
	}
	if strings.TrimSpace(listRec.Body.String()) != "[]" {
		t.Fatalf("empty list body = %s, want []", listRec.Body.String())
	}

	// PUT new episode -> 201 Created.
	ct, body := buildMultipartBody(t, []multipartPart{
		{field: "title", value: []byte("Daily Briefing")},
		{field: "description", value: []byte("Today's notes")},
		{field: "published_at", value: []byte("2026-12-15T05:00:00Z")},
		{field: "link", value: []byte("https://example.com/notes/1")},
		{field: "explicit", value: []byte("true")},
		{field: "audio", filename: "ep.mp3", value: mp3Bytes},
	})
	putReq := httptest.NewRequest(http.MethodPut, "/api/episodes/ep-2026-12-15", body)
	putReq.Header.Set("Authorization", "Bearer top-secret-token")
	putReq.Header.Set("Content-Type", ct)
	putRec := httptest.NewRecorder()
	h.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusCreated {
		t.Fatalf("PUT create status = %d, want 201 (body=%s)", putRec.Code, putRec.Body.String())
	}

	var created EpisodeResponse
	if err := json.Unmarshal(putRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("Unmarshal PUT response error = %v", err)
	}
	if created.ID != "ep-2026-12-15" ||
		created.Title != "Daily Briefing" ||
		created.Description != "Today's notes" ||
		created.DurationSeconds != 3 ||
		created.SizeBytes != int64(len(mp3Bytes)) ||
		created.EnclosureURL != "https://podcast.example.com/episodes/ep-2026-12-15.mp3" ||
		created.Link != "https://example.com/notes/1" ||
		created.Explicit == nil || !*created.Explicit {
		t.Fatalf("unexpected created response: %+v", created)
	}

	// PUT overwrite omitting published_at, link, explicit -> 200 OK, published_at & created_at preserved.
	mp3BytesV2 := makeValidMP3(191) // 5 seconds
	ct2, body2 := buildMultipartBody(t, []multipartPart{
		{field: "title", value: []byte("Daily Briefing v2")},
		{field: "audio", filename: "ep2.mp3", value: mp3BytesV2},
	})
	putReq2 := httptest.NewRequest(http.MethodPut, "/api/episodes/ep-2026-12-15", body2)
	putReq2.Header.Set("Authorization", "Bearer top-secret-token")
	putReq2.Header.Set("Content-Type", ct2)
	putRec2 := httptest.NewRecorder()
	h.ServeHTTP(putRec2, putReq2)
	if putRec2.Code != http.StatusOK {
		t.Fatalf("PUT overwrite status = %d, want 200 (body=%s)", putRec2.Code, putRec2.Body.String())
	}

	var updated EpisodeResponse
	if err := json.Unmarshal(putRec2.Body.Bytes(), &updated); err != nil {
		t.Fatalf("Unmarshal PUT v2 error = %v", err)
	}
	if !updated.PublishedAt.Equal(created.PublishedAt) || !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("timestamps not preserved on overwrite: created=%+v updated=%+v", created, updated)
	}
	if updated.DurationSeconds != 5 || updated.Link != "" || updated.Explicit != nil {
		t.Fatalf("unexpected overwritten fields: %+v", updated)
	}

	// GET single episode.
	getReq := httptest.NewRequest(http.MethodGet, "/api/episodes/ep-2026-12-15", nil)
	getReq.Header.Set("Authorization", "Bearer top-secret-token")
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET item status = %d, want 200", getRec.Code)
	}

	// Verify feed.xml reflects updated episode.
	feedBytes, err := os.ReadFile(filepath.Join(cfg.DataDir, "feed.xml"))
	if err != nil {
		t.Fatalf("ReadFile(feed.xml) error = %v", err)
	}
	if !strings.Contains(string(feedBytes), "<title>Daily Briefing v2</title>") ||
		!strings.Contains(string(feedBytes), "<itunes:duration>5</itunes:duration>") {
		t.Fatalf("feed.xml not updated:\n%s", string(feedBytes))
	}

	// DELETE episode -> 204 No Content, then 404.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/episodes/ep-2026-12-15", nil)
	delReq.Header.Set("Authorization", "Bearer top-secret-token")
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204", delRec.Code)
	}

	delReq2 := httptest.NewRequest(http.MethodDelete, "/api/episodes/ep-2026-12-15", nil)
	delReq2.Header.Set("Authorization", "Bearer top-secret-token")
	delRec2 := httptest.NewRecorder()
	h.ServeHTTP(delRec2, delReq2)
	if delRec2.Code != http.StatusNotFound {
		t.Fatalf("second DELETE status = %d, want 404", delRec2.Code)
	}

	getMissing := httptest.NewRequest(http.MethodGet, "/api/episodes/ep-2026-12-15", nil)
	getMissing.Header.Set("Authorization", "Bearer top-secret-token")
	getMissingRec := httptest.NewRecorder()
	h.ServeHTTP(getMissingRec, getMissing)
	if getMissingRec.Code != http.StatusNotFound {
		t.Fatalf("GET missing status = %d, want 404", getMissingRec.Code)
	}
}

func TestPutValidationAndErrorStatuses(t *testing.T) {
	t.Parallel()

	validMP3 := makeValidMP3(77)

	t.Run("invalid episode IDs", func(t *testing.T) {
		t.Parallel()
		h, _, _ := newTestServer(t, nil)
		for _, badID := range []string{"-leading", ".dot", "bad..id", "has%20space", strings.Repeat("a", 129)} {
			req := httptest.NewRequest(http.MethodGet, "/api/episodes/"+badID, nil)
			req.Header.Set("Authorization", "Bearer top-secret-token")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("GET /api/episodes/%s status = %d, want 400", badID, rec.Code)
			}
			decodeErrorCode(t, rec.Body.Bytes())
		}
	})

	t.Run("non-multipart content type", func(t *testing.T) {
		t.Parallel()
		h, _, _ := newTestServer(t, nil)
		req := httptest.NewRequest(http.MethodPut, "/api/episodes/ep1", strings.NewReader(`{"title":"x"}`))
		req.Header.Set("Authorization", "Bearer top-secret-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("status = %d, want 415", rec.Code)
		}
		if got := rec.Header().Get("Connection"); got != "close" {
			t.Fatalf("Connection = %q, want close", got)
		}
		if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(rec.Body.Len()); got != want {
			t.Fatalf("Content-Length = %q, want %q", got, want)
		}
		decodeErrorCode(t, rec.Body.Bytes())
	})

	t.Run("unknown duplicate and invalid fields", func(t *testing.T) {
		t.Parallel()
		h, cfg, _ := newTestServer(t, nil)

		cases := []struct {
			name       string
			parts      []multipartPart
			wantStatus int
		}{
			{
				name: "unknown field",
				parts: []multipartPart{
					{field: "unexpected_field", value: []byte("value")},
					{field: "title", value: []byte("Valid")},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "duplicate title field",
				parts: []multipartPart{
					{field: "title", value: []byte("First")},
					{field: "title", value: []byte("Second")},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "blank title",
				parts: []multipartPart{
					{field: "title", value: []byte("   ")},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "title over 500 chars",
				parts: []multipartPart{
					{field: "title", value: []byte(strings.Repeat("x", 501))},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "description over 16384 chars",
				parts: []multipartPart{
					{field: "title", value: []byte("Ok")},
					{field: "description", value: []byte(strings.Repeat("d", 16385))},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "invalid published_at",
				parts: []multipartPart{
					{field: "title", value: []byte("Ok")},
					{field: "published_at", value: []byte("2026/12/15")},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "invalid link scheme",
				parts: []multipartPart{
					{field: "title", value: []byte("Ok")},
					{field: "link", value: []byte("ftp://example.com")},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "invalid explicit value",
				parts: []multipartPart{
					{field: "title", value: []byte("Ok")},
					{field: "explicit", value: []byte("yes")},
					{field: "audio", filename: "a.mp3", value: validMP3},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "missing audio",
				parts: []multipartPart{
					{field: "title", value: []byte("Ok")},
				},
				wantStatus: http.StatusBadRequest,
			},
			{
				name: "empty audio",
				parts: []multipartPart{
					{field: "title", value: []byte("Ok")},
					{field: "audio", filename: "empty.mp3", value: nil},
				},
				wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name: "non-mp3 audio",
				parts: []multipartPart{
					{field: "title", value: []byte("Ok")},
					{field: "audio", filename: "fake.mp3", value: []byte("definitely not mp3 audio bytes")},
				},
				wantStatus: http.StatusUnprocessableEntity,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ct, body := buildMultipartBody(t, tc.parts)
				req := httptest.NewRequest(http.MethodPut, "/api/episodes/ep-val", body)
				req.Header.Set("Authorization", "Bearer top-secret-token")
				req.Header.Set("Content-Type", ct)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != tc.wantStatus {
					t.Fatalf("%s status = %d, want %d (body=%s)", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
				}
				decodeErrorCode(t, rec.Body.Bytes())
			})
		}

		entries, err := os.ReadDir(filepath.Join(cfg.DataDir, ".castd", "tmp"))
		if err != nil {
			t.Fatalf("ReadDir(tmp) error = %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("stray temp files remain after errors: %d", len(entries))
		}
	})

	t.Run("oversized audio returns 413 and cleans temp file", func(t *testing.T) {
		t.Parallel()
		h, cfg, _ := newTestServer(t, func(c *config.Config) {
			c.MaxUploadBytes = 1024 // 1 KiB limit
		})
		ct, body := buildMultipartBody(t, []multipartPart{
			{field: "title", value: []byte("Too Big")},
			{field: "audio", filename: "big.mp3", value: makeValidMP3(10)}, // 4170 bytes > 1024
		})
		req := httptest.NewRequest(http.MethodPut, "/api/episodes/ep-big", body)
		req.Header.Set("Authorization", "Bearer top-secret-token")
		req.Header.Set("Content-Type", ct)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413 (body=%s)", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Connection"); got != "close" {
			t.Fatalf("Connection = %q, want close", got)
		}
		if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(rec.Body.Len()); got != want {
			t.Fatalf("Content-Length = %q, want %q", got, want)
		}
		decodeErrorCode(t, rec.Body.Bytes())

		entries, err := os.ReadDir(filepath.Join(cfg.DataDir, ".castd", "tmp"))
		if err != nil {
			t.Fatalf("ReadDir(tmp) error = %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("stray temp files remain after 413: %d", len(entries))
		}
	})
}

func TestConcurrentAPIOperations(t *testing.T) {
	t.Parallel()

	h, cfg, _ := newTestServer(t, nil)
	mp3Bytes := makeValidMP3(77)

	const workers = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("conc-%02d", idx)
			ct, body := buildMultipartBody(t, []multipartPart{
				{field: "title", value: []byte("Episode " + id)},
				{field: "published_at", value: []byte(time.Date(2026, 12, 16, 0, idx, 0, 0, time.UTC).Format(time.RFC3339))},
				{field: "audio", filename: id + ".mp3", value: mp3Bytes},
			})
			req := httptest.NewRequest(http.MethodPut, "/api/episodes/"+id, body)
			req.Header.Set("Authorization", "Bearer top-secret-token")
			req.Header.Set("Content-Type", ct)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				errCh <- fmt.Errorf("PUT %s status = %d: %s", id, rec.Code, rec.Body.String())
				return
			}

			if idx%2 == 0 {
				delReq := httptest.NewRequest(http.MethodDelete, "/api/episodes/"+id, nil)
				delReq.Header.Set("Authorization", "Bearer top-secret-token")
				delRec := httptest.NewRecorder()
				h.ServeHTTP(delRec, delReq)
				if delRec.Code != http.StatusNoContent {
					errCh <- fmt.Errorf("DELETE %s status = %d", id, delRec.Code)
				}
			}
		}(i)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent API error: %v", err)
	}

	entries, err := os.ReadDir(filepath.Join(cfg.DataDir, ".castd", "tmp"))
	if err != nil {
		t.Fatalf("ReadDir(tmp) error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("stray temp files remain after concurrent ops: %d", len(entries))
	}
}
