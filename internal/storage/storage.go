package storage

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/9renpoto/castd/internal/config"
	"github.com/9renpoto/castd/internal/rss"
)

const (
	// SchemaVersion is the supported state.json format version.
	SchemaVersion = 1
	// DefaultChannel is the channel key used in Phase 1.
	DefaultChannel = "default"
	staleTmpMaxAge = time.Hour
)

// ErrNotFound indicates that the requested episode ID does not exist.
var ErrNotFound = errors.New("episode not found")

// Episode represents persisted metadata for a single podcast episode.
type Episode struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Description     string    `json:"description"`
	PublishedAt     time.Time `json:"published_at"`
	DurationSeconds int64     `json:"duration_seconds"`
	SizeBytes       int64     `json:"size_bytes"`
	Link            string    `json:"link,omitempty"`
	Explicit        *bool     `json:"explicit,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// UpsertInput holds fields and the staged audio path for an episode upsert.
type UpsertInput struct {
	ID              string
	Title           string
	Description     string
	PublishedAt     *time.Time
	DurationSeconds int64
	SizeBytes       int64
	Link            string
	Explicit        *bool
	StagedAudioPath string
}

type stateFile struct {
	SchemaVersion int                     `json:"schema_version"`
	Channels      map[string]channelState `json:"channels"`
}

type channelState struct {
	Episodes map[string]Episode `json:"episodes"`
}

// Store manages atomic persistence of MP3 audio, state.json, and feed.xml under CASTD_DATA_DIR.
type Store struct {
	cfg              config.Config
	now              func() time.Time
	mu               sync.Mutex
	beforeWriteState func() error
}

// Open initializes the storage layout, cleans stale temporary files, and regenerates feed.xml.
func Open(cfg config.Config) (*Store, error) {
	return OpenWithClock(cfg, func() time.Time { return time.Now().UTC() })
}

// OpenWithClock is like Open but accepts a custom clock function for testing.
func OpenWithClock(cfg config.Config, now func() time.Time) (*Store, error) {
	if strings.TrimSpace(cfg.DataDir) == "" {
		return nil, errors.New("data directory must not be empty")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}

	s := &Store{
		cfg: cfg,
		now: now,
	}

	for _, dir := range []string{s.episodesDir(), s.castdDir(), s.tmpDir()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create directory %s: %w", dir, err)
		}
	}

	if err := s.withLock(func() error {
		if err := s.cleanTmpDirLocked(); err != nil {
			return fmt.Errorf("clean tmp directory: %w", err)
		}
		st, exists, err := s.loadState()
		if err != nil {
			return err
		}
		if !exists {
			if err := s.writeStateLocked(st); err != nil {
				return err
			}
		}
		return s.writeFeedLocked(st)
	}); err != nil {
		return nil, err
	}

	return s, nil
}

// CreateTempFile creates a uniquely named temporary file inside ${DATA_DIR}/.castd/tmp/.
func (s *Store) CreateTempFile(prefix string) (*os.File, error) {
	return os.CreateTemp(s.tmpDir(), prefix)
}

// CheckHealth verifies the data directory layout is accessible without writing to disk.
func (s *Store) CheckHealth() error {
	for _, dir := range []string{s.cfg.DataDir, s.episodesDir(), s.castdDir()} {
		info, err := os.Stat(dir)
		if err != nil {
			return fmt.Errorf("stat %s: %w", dir, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", dir)
		}
	}
	return nil
}

// EnclosureURL returns the public MP3 enclosure URL for an episode ID.
func (s *Store) EnclosureURL(id string) string {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.PublicBaseURL), "/")
	return base + "/episodes/" + url.PathEscape(id) + ".mp3"
}

// Upsert atomically promotes a staged MP3 into episodes/{id}.mp3, updates state.json, and regenerates feed.xml.
func (s *Store) Upsert(in UpsertInput) (Episode, bool, error) {
	if err := validateEpisodeID(in.ID); err != nil {
		return Episode{}, false, err
	}
	if err := s.validateStagedPath(in.StagedAudioPath); err != nil {
		return Episode{}, false, err
	}

	var saved Episode
	var created bool

	err := s.withLock(func() error {
		st, _, err := s.loadState()
		if err != nil {
			return err
		}

		episodes := st.Channels[DefaultChannel].Episodes
		existing, exists := episodes[in.ID]
		created = !exists

		ts := s.now().UTC()
		createdAt := ts
		if exists && !existing.CreatedAt.IsZero() {
			createdAt = existing.CreatedAt
		}

		publishedAt := ts
		if in.PublishedAt != nil {
			publishedAt = in.PublishedAt.UTC()
		} else if exists && !existing.PublishedAt.IsZero() {
			publishedAt = existing.PublishedAt
		}

		var explicitCopy *bool
		if in.Explicit != nil {
			v := *in.Explicit
			explicitCopy = &v
		}

		ep := Episode{
			ID:              in.ID,
			Title:           in.Title,
			Description:     in.Description,
			PublishedAt:     publishedAt,
			DurationSeconds: in.DurationSeconds,
			SizeBytes:       in.SizeBytes,
			Link:            in.Link,
			Explicit:        explicitCopy,
			CreatedAt:       createdAt,
			UpdatedAt:       ts,
		}

		if err := syncAndChmod(in.StagedAudioPath, 0o644); err != nil {
			return fmt.Errorf("sync staged mp3: %w", err)
		}

		mp3Dest := s.episodePath(in.ID)
		var backupPath string
		if exists {
			var err error
			backupPath, err = s.backupExistingMP3(mp3Dest)
			if err != nil {
				return fmt.Errorf("backup existing mp3: %w", err)
			}
			defer func() {
				if backupPath != "" {
					_ = os.Remove(backupPath)
				}
			}()
		}

		if err := os.Rename(in.StagedAudioPath, mp3Dest); err != nil {
			return fmt.Errorf("promote mp3: %w", err)
		}
		if err := syncDir(s.episodesDir()); err != nil {
			return fmt.Errorf("sync episodes directory: %w", err)
		}

		episodes[in.ID] = ep
		if err := s.writeStateLocked(st); err != nil {
			if created {
				_ = os.Remove(mp3Dest)
				_ = syncDir(s.episodesDir())
			} else if backupPath != "" {
				if restoreErr := os.Rename(backupPath, mp3Dest); restoreErr == nil {
					backupPath = ""
					_ = syncDir(s.episodesDir())
				}
			}
			return err
		}
		if err := s.writeFeedLocked(st); err != nil {
			return err
		}

		saved = cloneEpisode(ep)
		return nil
	})
	if err != nil {
		return Episode{}, false, err
	}
	return saved, created, nil
}

// Delete removes an episode from state.json, regenerates feed.xml, and deletes episodes/{id}.mp3 last.
func (s *Store) Delete(id string) error {
	if err := validateEpisodeID(id); err != nil {
		return err
	}

	return s.withLock(func() error {
		st, _, err := s.loadState()
		if err != nil {
			return err
		}

		episodes := st.Channels[DefaultChannel].Episodes
		if _, exists := episodes[id]; !exists {
			return ErrNotFound
		}

		delete(episodes, id)
		if err := s.writeStateLocked(st); err != nil {
			return err
		}
		if err := s.writeFeedLocked(st); err != nil {
			return err
		}

		if err := os.Remove(s.episodePath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove mp3: %w", err)
		}
		if err := syncDir(s.episodesDir()); err != nil {
			return fmt.Errorf("sync episodes directory: %w", err)
		}
		return nil
	})
}

// List returns all episodes sorted by PublishedAt descending with ID ascending tie-breaker.
func (s *Store) List() ([]Episode, error) {
	var out []Episode
	err := s.withLock(func() error {
		st, _, err := s.loadState()
		if err != nil {
			return err
		}
		episodes := st.Channels[DefaultChannel].Episodes
		out = make([]Episode, 0, len(episodes))
		for _, ep := range episodes {
			out = append(out, cloneEpisode(ep))
		}
		slices.SortFunc(out, func(a, b Episode) int {
			if c := b.PublishedAt.UTC().Compare(a.PublishedAt.UTC()); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns metadata for a single episode ID or ErrNotFound.
func (s *Store) Get(id string) (Episode, error) {
	if err := validateEpisodeID(id); err != nil {
		return Episode{}, err
	}

	var out Episode
	err := s.withLock(func() error {
		st, _, err := s.loadState()
		if err != nil {
			return err
		}
		ep, exists := st.Channels[DefaultChannel].Episodes[id]
		if !exists {
			return ErrNotFound
		}
		out = cloneEpisode(ep)
		return nil
	})
	if err != nil {
		return Episode{}, err
	}
	return out, nil
}

func (s *Store) castdDir() string    { return filepath.Join(s.cfg.DataDir, ".castd") }
func (s *Store) tmpDir() string      { return filepath.Join(s.castdDir(), "tmp") }
func (s *Store) statePath() string   { return filepath.Join(s.castdDir(), "state.json") }
func (s *Store) lockPath() string    { return filepath.Join(s.castdDir(), "lock") }
func (s *Store) episodesDir() string { return filepath.Join(s.cfg.DataDir, "episodes") }
func (s *Store) feedPath() string    { return filepath.Join(s.cfg.DataDir, "feed.xml") }
func (s *Store) episodePath(id string) string {
	return filepath.Join(s.episodesDir(), id+".mp3")
}

func (s *Store) validateStagedPath(staged string) error {
	if strings.TrimSpace(staged) == "" {
		return errors.New("staged audio path must not be empty")
	}
	cleanStaged := filepath.Clean(staged)
	cleanTmp := filepath.Clean(s.tmpDir())
	if filepath.Dir(cleanStaged) != cleanTmp {
		return errors.New("staged audio path must reside directly inside .castd/tmp")
	}
	info, err := os.Stat(cleanStaged)
	if err != nil {
		return fmt.Errorf("stat staged audio: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("staged audio path must be a regular file")
	}
	return nil
}

func validateEpisodeID(id string) error {
	if id == "" || strings.Contains(id, "..") || strings.ContainsAny(id, "/\\") {
		return errors.New("invalid episode id")
	}
	return nil
}

func (s *Store) cleanTmpDirLocked() error {
	entries, err := os.ReadDir(s.tmpDir())
	if err != nil {
		return err
	}
	now := s.now()
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(s.tmpDir(), name)
		// Internal .write-* and .backup-* files are only created while holding the
		// exclusive lock, so any found here belong to a previously crashed writer.
		if strings.HasPrefix(name, ".write-") || strings.HasPrefix(name, ".backup-") {
			if err := os.RemoveAll(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}

		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		if now.Sub(info.ModTime()) >= staleTmpMaxAge {
			if err := os.RemoveAll(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (s *Store) backupExistingMP3(mp3Dest string) (string, error) {
	if _, err := os.Stat(mp3Dest); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(s.tmpDir(), ".backup-*")
	if err != nil {
		return "", err
	}
	backupPath := tmp.Name()
	_ = tmp.Close()
	if err := os.Remove(backupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if err := os.Link(mp3Dest, backupPath); err != nil {
		return "", err
	}
	return backupPath, nil
}

func (s *Store) withLock(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	lf, err := os.OpenFile(s.lockPath(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open lock file: %w", err)
	}
	defer lf.Close()

	for {
		err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EINTR) {
			return fmt.Errorf("acquire flock: %w", err)
		}
	}
	defer func() {
		_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	}()

	return fn()
}

func (s *Store) loadState() (stateFile, bool, error) {
	data, err := os.ReadFile(s.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return newEmptyState(), false, nil
	}
	if err != nil {
		return stateFile{}, false, fmt.Errorf("read state.json: %w", err)
	}

	var st stateFile
	if err := json.Unmarshal(data, &st); err != nil {
		return stateFile{}, false, fmt.Errorf("parse state.json: %w", err)
	}
	if st.SchemaVersion != SchemaVersion {
		return stateFile{}, false, fmt.Errorf("unsupported state.json schema_version %d", st.SchemaVersion)
	}
	if st.Channels == nil {
		st.Channels = make(map[string]channelState)
	}
	ch, ok := st.Channels[DefaultChannel]
	if !ok || ch.Episodes == nil {
		st.Channels[DefaultChannel] = channelState{Episodes: make(map[string]Episode)}
	}
	return st, true, nil
}

func newEmptyState() stateFile {
	return stateFile{
		SchemaVersion: SchemaVersion,
		Channels: map[string]channelState{
			DefaultChannel: {
				Episodes: make(map[string]Episode),
			},
		},
	}
}

func (s *Store) writeStateLocked(st stateFile) error {
	if s.beforeWriteState != nil {
		if err := s.beforeWriteState(); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state.json: %w", err)
	}
	data = append(data, '\n')
	return s.atomicWrite(s.statePath(), data, 0o600)
}

func (s *Store) writeFeedLocked(st stateFile) error {
	episodesMap := st.Channels[DefaultChannel].Episodes
	rssEpisodes := make([]rss.Episode, 0, len(episodesMap))
	for _, ep := range episodesMap {
		var explicitPtr *bool
		if ep.Explicit != nil {
			v := *ep.Explicit
			explicitPtr = &v
		}
		rssEpisodes = append(rssEpisodes, rss.Episode{
			ID:              ep.ID,
			Title:           ep.Title,
			Description:     ep.Description,
			PublishedAt:     ep.PublishedAt,
			DurationSeconds: ep.DurationSeconds,
			SizeBytes:       ep.SizeBytes,
			Link:            ep.Link,
			Explicit:        explicitPtr,
		})
	}

	ch := rss.Channel{
		Title:         s.cfg.Podcast.Title,
		Description:   s.cfg.Podcast.Description,
		PublicBaseURL: s.cfg.PublicBaseURL,
		Link:          s.cfg.Podcast.Link,
		Language:      s.cfg.Podcast.Language,
		Author:        s.cfg.Podcast.Author,
		ImageURL:      s.cfg.Podcast.ImageURL,
		Explicit:      s.cfg.Podcast.Explicit,
		LastBuildDate: s.now().UTC(),
	}

	feedBytes, err := rss.Render(ch, rssEpisodes)
	if err != nil {
		return fmt.Errorf("render feed.xml: %w", err)
	}
	return s.atomicWrite(s.feedPath(), feedBytes, 0o644)
}

func (s *Store) atomicWrite(destPath string, data []byte, perm os.FileMode) error {
	tmpFile, err := os.CreateTemp(s.tmpDir(), ".write-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("rename temp file to %s: %w", destPath, err)
	}
	cleanup = false

	if err := syncDir(filepath.Dir(destPath)); err != nil {
		return fmt.Errorf("sync parent directory for %s: %w", destPath, err)
	}
	return nil
}

func syncAndChmod(path string, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := f.Chmod(perm); err != nil {
		return err
	}
	return f.Sync()
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()

	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		return err
	}
	return nil
}

func cloneEpisode(ep Episode) Episode {
	out := ep
	if ep.Explicit != nil {
		v := *ep.Explicit
		out.Explicit = &v
	}
	return out
}
