package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9renpoto/castd/internal/config"
)

func testConfig(dataDir string) config.Config {
	return config.Config{
		PublicBaseURL:        "https://podcast.example.com",
		DataDir:              dataDir,
		ListenAddr:           "127.0.0.1:8080",
		MaxUploadBytes:       config.DefaultMaxUploadBytes,
		APIToken:             "test-token",
		AllowUnauthenticated: false,
		Podcast: config.PodcastConfig{
			Title:       "Private Cast",
			Description: "Test feed description",
			Language:    "en",
			Link:        "https://podcast.example.com",
			Author:      "Host",
			Explicit:    false,
		},
	}
}

func stageMP3(t *testing.T, store *Store, content []byte) string {
	t.Helper()
	f, err := store.CreateTempFile("audio-*.mp3")
	if err != nil {
		t.Fatalf("CreateTempFile() error = %v", err)
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		t.Fatalf("Write() error = %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	return f.Name()
}

func TestOpenInitializesLayoutCleansTmpAndGeneratesFeed(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	tmpDir := filepath.Join(dataDir, ".castd", "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	now := time.Date(2026, 12, 16, 1, 0, 0, 0, time.UTC)
	orphan := filepath.Join(tmpDir, "orphan-upload.tmp")
	if err := os.WriteFile(orphan, []byte("leftover"), 0o600); err != nil {
		t.Fatalf("WriteFile(orphan) error = %v", err)
	}
	staleTime := now.Add(-2 * time.Hour)
	if err := os.Chtimes(orphan, staleTime, staleTime); err != nil {
		t.Fatalf("Chtimes(orphan) error = %v", err)
	}

	store, err := OpenWithClock(testConfig(dataDir), func() time.Time { return now })
	if err != nil {
		t.Fatalf("OpenWithClock() error = %v", err)
	}

	if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan temp file still exists: err=%v", err)
	}

	for _, dir := range []string{
		filepath.Join(dataDir, "episodes"),
		filepath.Join(dataDir, ".castd"),
		filepath.Join(dataDir, ".castd", "tmp"),
	} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("expected directory %s to exist: err=%v", dir, err)
		}
	}

	feedBytes, err := os.ReadFile(filepath.Join(dataDir, "feed.xml"))
	if err != nil {
		t.Fatalf("ReadFile(feed.xml) error = %v", err)
	}
	if !strings.Contains(string(feedBytes), "<title>Private Cast</title>") {
		t.Fatalf("feed.xml missing channel title:\n%s", string(feedBytes))
	}
	if !strings.Contains(string(feedBytes), "<itunes:block>yes</itunes:block>") {
		t.Fatalf("feed.xml missing itunes:block:\n%s", string(feedBytes))
	}

	stateBytes, err := os.ReadFile(filepath.Join(dataDir, ".castd", "state.json"))
	if err != nil {
		t.Fatalf("ReadFile(state.json) error = %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(stateBytes, &raw); err != nil {
		t.Fatalf("Unmarshal(state.json) error = %v", err)
	}
	if raw["schema_version"] != float64(1) {
		t.Fatalf("schema_version = %v, want 1", raw["schema_version"])
	}

	if err := store.CheckHealth(); err != nil {
		t.Fatalf("CheckHealth() error = %v", err)
	}
}

func TestUpsertIdempotentOverwriteAndRegenerateOnRestart(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	currentTime := time.Date(2026, 12, 16, 2, 0, 0, 0, time.UTC)
	clock := func() time.Time { return currentTime }

	store, err := OpenWithClock(testConfig(dataDir), clock)
	if err != nil {
		t.Fatalf("OpenWithClock() error = %v", err)
	}

	explicitTrue := true
	pub1 := time.Date(2026, 12, 15, 5, 0, 0, 0, time.UTC)
	staged1 := stageMP3(t, store, []byte("mp3-v1-bytes"))

	ep1, created, err := store.Upsert(UpsertInput{
		ID:              "ep-001",
		Title:           "Episode 1",
		Description:     "Initial description",
		PublishedAt:     &pub1,
		DurationSeconds: 120,
		SizeBytes:       int64(len("mp3-v1-bytes")),
		Link:            "https://example.com/ep1",
		Explicit:        &explicitTrue,
		StagedAudioPath: staged1,
	})
	if err != nil {
		t.Fatalf("Upsert(create) error = %v", err)
	}
	if !created {
		t.Fatal("Upsert(create) created = false, want true")
	}
	if !ep1.CreatedAt.Equal(currentTime) || !ep1.UpdatedAt.Equal(currentTime) {
		t.Fatalf("timestamps = (%v, %v), want %v", ep1.CreatedAt, ep1.UpdatedAt, currentTime)
	}
	if !ep1.PublishedAt.Equal(pub1) {
		t.Fatalf("PublishedAt = %v, want %v", ep1.PublishedAt, pub1)
	}

	// Verify MP3 file permissions are world-readable (0644) for read-only Nginx.
	mp3Path := filepath.Join(dataDir, "episodes", "ep-001.mp3")
	mp3Info, err := os.Stat(mp3Path)
	if err != nil {
		t.Fatalf("Stat(mp3) error = %v", err)
	}
	if mp3Info.Mode().Perm()&0o004 == 0 {
		t.Fatalf("mp3 mode = %o, want world-readable for static server", mp3Info.Mode().Perm())
	}

	// Overwrite same ID without PublishedAt, Link, Explicit:
	// CreatedAt and PublishedAt must be preserved; Link and Explicit reset; UpdatedAt advances.
	currentTime = currentTime.Add(30 * time.Minute)
	staged2 := stageMP3(t, store, []byte("mp3-v2-updated-bytes"))
	ep2, created, err := store.Upsert(UpsertInput{
		ID:              "ep-001",
		Title:           "Episode 1 Revised",
		Description:     "",
		PublishedAt:     nil,
		DurationSeconds: 185,
		SizeBytes:       int64(len("mp3-v2-updated-bytes")),
		StagedAudioPath: staged2,
	})
	if err != nil {
		t.Fatalf("Upsert(overwrite) error = %v", err)
	}
	if created {
		t.Fatal("Upsert(overwrite) created = true, want false")
	}
	if !ep2.CreatedAt.Equal(ep1.CreatedAt) {
		t.Fatalf("CreatedAt changed: got %v, want %v", ep2.CreatedAt, ep1.CreatedAt)
	}
	if !ep2.PublishedAt.Equal(pub1) {
		t.Fatalf("PublishedAt changed on omit: got %v, want %v", ep2.PublishedAt, pub1)
	}
	if !ep2.UpdatedAt.Equal(currentTime) {
		t.Fatalf("UpdatedAt = %v, want %v", ep2.UpdatedAt, currentTime)
	}
	if ep2.Link != "" || ep2.Explicit != nil {
		t.Fatalf("optional fields not reset on PUT overwrite: link=%q explicit=%v", ep2.Link, ep2.Explicit)
	}

	gotBytes, err := os.ReadFile(mp3Path)
	if err != nil {
		t.Fatalf("ReadFile(mp3) error = %v", err)
	}
	if !bytes.Equal(gotBytes, []byte("mp3-v2-updated-bytes")) {
		t.Fatalf("mp3 content = %q, want updated bytes", string(gotBytes))
	}

	feedBytes, err := os.ReadFile(filepath.Join(dataDir, "feed.xml"))
	if err != nil {
		t.Fatalf("ReadFile(feed.xml) error = %v", err)
	}
	if !strings.Contains(string(feedBytes), "<title>Episode 1 Revised</title>") ||
		!strings.Contains(string(feedBytes), "<itunes:duration>185</itunes:duration>") {
		t.Fatalf("feed.xml not updated:\n%s", string(feedBytes))
	}

	// Re-open with updated channel title and base URL: feed.xml must regenerate on startup.
	cfg2 := testConfig(dataDir)
	cfg2.Podcast.Title = "Renamed Cast"
	cfg2.PublicBaseURL = "https://cdn.example.net/pod"
	store2, err := OpenWithClock(cfg2, clock)
	if err != nil {
		t.Fatalf("OpenWithClock(restart) error = %v", err)
	}
	feed2, err := os.ReadFile(filepath.Join(dataDir, "feed.xml"))
	if err != nil {
		t.Fatalf("ReadFile(feed.xml) after restart error = %v", err)
	}
	if !strings.Contains(string(feed2), "<title>Renamed Cast</title>") ||
		!strings.Contains(string(feed2), `url="https://cdn.example.net/pod/episodes/ep-001.mp3"`) {
		t.Fatalf("feed.xml did not regenerate with new config:\n%s", string(feed2))
	}

	got, err := store2.Get("ep-001")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Title != "Episode 1 Revised" {
		t.Fatalf("Get().Title = %q, want %q", got.Title, "Episode 1 Revised")
	}
}

func TestDeleteAndListOrdering(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	store, err := OpenWithClock(testConfig(dataDir), func() time.Time {
		return time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
	})
	if err != nil {
		t.Fatalf("OpenWithClock() error = %v", err)
	}

	t1 := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	for _, item := range []struct {
		id  string
		pub time.Time
	}{
		{id: "ep-old", pub: t1},
		{id: "ep-b", pub: t2},
		{id: "ep-a", pub: t2},
	} {
		pub := item.pub
		staged := stageMP3(t, store, []byte("audio-"+item.id))
		if _, _, err := store.Upsert(UpsertInput{
			ID:              item.id,
			Title:           item.id,
			PublishedAt:     &pub,
			DurationSeconds: 60,
			SizeBytes:       int64(len("audio-" + item.id)),
			StagedAudioPath: staged,
		}); err != nil {
			t.Fatalf("Upsert(%s) error = %v", item.id, err)
		}
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("len(List) = %d, want 3", len(list))
	}
	wantOrder := []string{"ep-a", "ep-b", "ep-old"}
	for i, wantID := range wantOrder {
		if list[i].ID != wantID {
			t.Fatalf("list[%d].ID = %q, want %q", i, list[i].ID, wantID)
		}
	}

	if err := store.Delete("ep-b"); err != nil {
		t.Fatalf("Delete(ep-b) error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "episodes", "ep-b.mp3")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted mp3 still exists: err=%v", err)
	}
	if _, err := store.Get("ep-b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(ep-b) error = %v, want ErrNotFound", err)
	}
	if err := store.Delete("ep-b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}

	feedBytes, err := os.ReadFile(filepath.Join(dataDir, "feed.xml"))
	if err != nil {
		t.Fatalf("ReadFile(feed.xml) error = %v", err)
	}
	if strings.Contains(string(feedBytes), "ep-b") {
		t.Fatalf("feed.xml still contains deleted episode:\n%s", string(feedBytes))
	}
}

func TestUpsertRejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	store, err := Open(testConfig(dataDir))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	outsideFile := filepath.Join(t.TempDir(), "outside.mp3")
	if err := os.WriteFile(outsideFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	t.Run("staged file outside tmp dir", func(t *testing.T) {
		t.Parallel()
		_, _, err := store.Upsert(UpsertInput{
			ID:              "ep-bad-stage",
			Title:           "Bad",
			StagedAudioPath: outsideFile,
		})
		if err == nil {
			t.Fatal("expected error when staged file is outside .castd/tmp")
		}
	})

	t.Run("path traversal id", func(t *testing.T) {
		t.Parallel()
		staged := stageMP3(t, store, []byte("data"))
		defer os.Remove(staged)
		_, _, err := store.Upsert(UpsertInput{
			ID:              "../escape",
			Title:           "Bad",
			StagedAudioPath: staged,
		})
		if err == nil {
			t.Fatal("expected error for path traversal ID")
		}
	})
}

func TestOpenRejectsUnsupportedSchemaVersion(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	castdDir := filepath.Join(dataDir, ".castd")
	if err := os.MkdirAll(castdDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(castdDir, "state.json"), []byte(`{"schema_version":99,"channels":{}}`), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	if _, err := Open(testConfig(dataDir)); err == nil {
		t.Fatal("expected error for unsupported schema_version")
	}
}

func TestConcurrentUpsertsAndDeletes(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	store, err := Open(testConfig(dataDir))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	const workers = 12
	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("ep-%02d", idx)
			staged := stageMP3(t, store, []byte("concurrent-audio-"+id))
			if _, _, err := store.Upsert(UpsertInput{
				ID:              id,
				Title:           "Title " + id,
				DurationSeconds: 10 + int64(idx),
				SizeBytes:       int64(len("concurrent-audio-" + id)),
				StagedAudioPath: staged,
			}); err != nil {
				errCh <- fmt.Errorf("upsert %s: %w", id, err)
				return
			}
			if idx%3 == 0 {
				if err := store.Delete(id); err != nil {
					errCh <- fmt.Errorf("delete %s: %w", id, err)
				}
			}
		}(i)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent error: %v", err)
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	// 12 workers minus 4 deleted (0, 3, 6, 9) = 8 remaining.
	if len(list) != 8 {
		t.Fatalf("len(List) = %d, want 8", len(list))
	}

	// Ensure tmp directory is clean after all operations.
	entries, err := os.ReadDir(filepath.Join(dataDir, ".castd", "tmp"))
	if err != nil {
		t.Fatalf("ReadDir(tmp) error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty .castd/tmp after operations, found %d entries", len(entries))
	}
}

func TestOpenPreservesFreshUploadsAndCleansStaleTmp(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	tmpDir := filepath.Join(dataDir, ".castd", "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	now := time.Date(2026, 12, 16, 4, 0, 0, 0, time.UTC)
	createWithAge := func(name string, age time.Duration) string {
		p := filepath.Join(tmpDir, name)
		if err := os.WriteFile(p, []byte("data"), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", name, err)
		}
		ts := now.Add(-age)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatalf("Chtimes(%s) error = %v", name, err)
		}
		return p
	}

	freshUpload := createWithAge("upload-live.mp3", 5*time.Minute)
	staleUpload := createWithAge("upload-stale.mp3", 2*time.Hour)
	writeLeftover := createWithAge(".write-leftover", time.Minute)
	backupLeftover := createWithAge(".backup-leftover", time.Minute)

	if _, err := OpenWithClock(testConfig(dataDir), func() time.Time { return now }); err != nil {
		t.Fatalf("OpenWithClock() error = %v", err)
	}

	if _, err := os.Stat(freshUpload); err != nil {
		t.Fatalf("expected fresh active upload %s to be preserved: %v", freshUpload, err)
	}
	for _, removed := range []string{staleUpload, writeLeftover, backupLeftover} {
		if _, err := os.Stat(removed); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected %s to be removed on startup, got err=%v", removed, err)
		}
	}
}

func TestUpsertOverwriteRestoresPreviousMP3OnStateWriteFailure(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	store, err := OpenWithClock(testConfig(dataDir), func() time.Time {
		return time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC)
	})
	if err != nil {
		t.Fatalf("OpenWithClock() error = %v", err)
	}

	pub1 := time.Date(2026, 12, 15, 5, 0, 0, 0, time.UTC)
	staged1 := stageMP3(t, store, []byte("mp3-v1-original"))
	if _, _, err := store.Upsert(UpsertInput{
		ID:              "ep-001",
		Title:           "Original Title",
		PublishedAt:     &pub1,
		DurationSeconds: 100,
		SizeBytes:       int64(len("mp3-v1-original")),
		StagedAudioPath: staged1,
	}); err != nil {
		t.Fatalf("initial Upsert() error = %v", err)
	}

	store.beforeWriteState = func() error {
		return errors.New("simulated disk full")
	}

	staged2 := stageMP3(t, store, []byte("mp3-v2-failed"))
	if _, _, err := store.Upsert(UpsertInput{
		ID:              "ep-001",
		Title:           "Updated Title",
		DurationSeconds: 200,
		SizeBytes:       int64(len("mp3-v2-failed")),
		StagedAudioPath: staged2,
	}); err == nil {
		t.Fatal("expected overwrite Upsert() to fail when beforeWriteState returns error")
	}

	gotBytes, err := os.ReadFile(filepath.Join(dataDir, "episodes", "ep-001.mp3"))
	if err != nil {
		t.Fatalf("ReadFile(mp3) error = %v", err)
	}
	if !bytes.Equal(gotBytes, []byte("mp3-v1-original")) {
		t.Fatalf("mp3 content = %q, want %q", string(gotBytes), "mp3-v1-original")
	}

	gotEp, err := store.Get("ep-001")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if gotEp.Title != "Original Title" || gotEp.SizeBytes != int64(len("mp3-v1-original")) {
		t.Fatalf("Get() = %+v, want original metadata", gotEp)
	}

	entries, err := os.ReadDir(filepath.Join(dataDir, ".castd", "tmp"))
	if err != nil {
		t.Fatalf("ReadDir(tmp) error = %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".backup-") {
			t.Fatalf("unexpected leftover backup file %s", entry.Name())
		}
	}
}
