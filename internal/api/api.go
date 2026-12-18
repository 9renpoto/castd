package api

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/9renpoto/castd/internal/config"
	"github.com/9renpoto/castd/internal/mp3"
	"github.com/9renpoto/castd/internal/storage"
)

const (
	maxTitleRunes       = 500
	maxDescriptionRunes = 16384
	maxLinkRunes        = 2048
	maxTextFieldBytes   = 128 << 10
	maxMultipartHead    = 1 << 20
)

var episodeIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// EpisodeResponse is the JSON representation returned by the management API.
type EpisodeResponse struct {
	// Episode ID.
	ID string `json:"id" validate:"required" example:"ep-2026-12-15"`
	// Episode title.
	Title string `json:"title" validate:"required" example:"Daily Briefing"`
	// Episode description; may be empty.
	Description string `json:"description" validate:"required"`
	// RFC 3339 publication timestamp in UTC.
	PublishedAt time.Time `json:"published_at" validate:"required" format:"date-time"`
	// MP3 duration in whole seconds, published as <itunes:duration>.
	DurationSeconds int64 `json:"duration_seconds" validate:"required" format:"int64" minimum:"0"`
	// Exact media size in bytes, published as the <enclosure> length.
	SizeBytes int64 `json:"size_bytes" validate:"required" format:"int64" minimum:"1"`
	// Absolute URL of the MP3 file under CASTD_PUBLIC_BASE_URL.
	EnclosureURL string `json:"enclosure_url" validate:"required" format:"uri"`
	// Optional external http(s) link for the episode.
	Link string `json:"link,omitempty" format:"uri"`
	// Episode-level explicit flag. When omitted, the channel-level CASTD_PODCAST_EXPLICIT value applies.
	Explicit *bool `json:"explicit,omitempty"`
	// Timestamp of the first successful upload.
	CreatedAt time.Time `json:"created_at" validate:"required" format:"date-time"`
	// Timestamp of the most recent replacement.
	UpdatedAt time.Time `json:"updated_at" validate:"required" format:"date-time"`
}

// ErrorEnvelope is the JSON envelope returned for API errors.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error" validate:"required"`
}

// ErrorBody describes a machine-readable API error.
type ErrorBody struct {
	// Machine-readable error code.
	Code string `json:"code" validate:"required" example:"invalid_title"`
	// Human-readable error detail.
	Message string `json:"message" validate:"required" example:"title must be non-empty and at most 500 characters"`
}

// HealthResponse is the body returned by GET /healthz.
type HealthResponse struct {
	Status string `json:"status" validate:"required" example:"ok"`
}

type server struct {
	cfg    config.Config
	store  *storage.Store
	logger *slog.Logger
}

// NewHandler constructs the HTTP handler for the castd Phase 1 management API.
func NewHandler(cfg config.Config, store *storage.Store, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	s := &server{
		cfg:    cfg,
		store:  store,
		logger: logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("PUT /api/episodes/{id}", s.handlePutEpisode)
	mux.HandleFunc("DELETE /api/episodes/{id}", s.handleDeleteEpisode)
	mux.HandleFunc("GET /api/episodes", s.handleListEpisodes)
	mux.HandleFunc("GET /api/episodes/{id}", s.handleGetEpisode)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !s.authorize(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid bearer token")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *server) authorize(r *http.Request) bool {
	if s.cfg.AllowUnauthenticated && s.cfg.APIToken == "" {
		return true
	}
	authHeader := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(authHeader) <= len(prefix) || !strings.EqualFold(authHeader[:len(prefix)], prefix) {
		return false
	}
	provided := authHeader[len(prefix):]
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.cfg.APIToken)) == 1
}

// handleHealthz reports daemon health.
//
// @ID getHealth
// @Summary Report daemon health
// @Description Returns 200 when the data directory exists and is both readable and writable. Returns 503 when the storage layer is unavailable.
// @Tags Health
// @Produce json
// @Success 200 {object} HealthResponse "The data directory is readable and writable."
// @Failure 503 {object} ErrorEnvelope "The data directory is not accessible (storage_unavailable)."
// @Router /healthz [get]
func (s *server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	if err := s.store.CheckHealth(); err != nil {
		s.logger.Error("health check failed", slog.String("error", err.Error()))
		s.writeError(w, http.StatusServiceUnavailable, "storage_unavailable", "data directory is not accessible")
		return
	}
	s.writeJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}

// handleListEpisodes lists episodes in the default channel.
//
// @ID listEpisodes
// @Summary List episodes
// @Description Returns every episode in the default channel, sorted by published_at descending with id ascending as the tie-breaker.
// @Tags Episodes
// @Produce json
// @Security BearerAuth
// @Success 200 {array} EpisodeResponse "Episodes in the default channel."
// @Failure 401 {object} ErrorEnvelope "The Bearer token is missing or does not match (unauthorized)."
// @Header 401 {string} WWW-Authenticate "Bearer"
// @Failure 500 {object} ErrorEnvelope "The daemon failed to process the request (internal_error)."
// @Router /api/episodes [get]
func (s *server) handleListEpisodes(w http.ResponseWriter, _ *http.Request) {
	episodes, err := s.store.List()
	if err != nil {
		s.logger.Error("list episodes failed", slog.String("error", err.Error()))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to list episodes")
		return
	}
	resp := make([]EpisodeResponse, 0, len(episodes))
	for _, ep := range episodes {
		resp = append(resp, s.toResponse(ep))
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// handleGetEpisode returns a single episode.
//
// @ID getEpisode
// @Summary Show an episode
// @Description Returns the metadata for a single episode.
// @Tags Episodes
// @Produce json
// @Security BearerAuth
// @Param id path string true "Caller-assigned episode identifier matching ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'." minlength(1) maxlength(128) example(ep-2026-12-15)
// @Success 200 {object} EpisodeResponse "The requested episode."
// @Failure 400 {object} ErrorEnvelope "The episode ID is invalid (invalid_episode_id)."
// @Failure 401 {object} ErrorEnvelope "The Bearer token is missing or does not match (unauthorized)."
// @Header 401 {string} WWW-Authenticate "Bearer"
// @Failure 404 {object} ErrorEnvelope "The episode does not exist (not_found)."
// @Failure 500 {object} ErrorEnvelope "The daemon failed to process the request (internal_error)."
// @Router /api/episodes/{id} [get]
func (s *server) handleGetEpisode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validEpisodeID(id) {
		s.writeError(w, http.StatusBadRequest, "invalid_episode_id", "episode id must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'")
		return
	}
	ep, err := s.store.Get(id)
	if errors.Is(err, storage.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "not_found", "episode not found")
		return
	}
	if err != nil {
		s.logger.Error("get episode failed", slog.String("id", id), slog.String("error", err.Error()))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to retrieve episode")
		return
	}
	s.writeJSON(w, http.StatusOK, s.toResponse(ep))
}

// handleDeleteEpisode deletes an episode.
//
// @ID deleteEpisode
// @Summary Delete an episode
// @Description Removes the episode from the state index, deletes episodes/{id}.mp3, and regenerates feed.xml.
// @Tags Episodes
// @Produce json
// @Security BearerAuth
// @Param id path string true "Caller-assigned episode identifier matching ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'." minlength(1) maxlength(128) example(ep-2026-12-15)
// @Success 204 "The episode was deleted."
// @Failure 400 {object} ErrorEnvelope "The episode ID is invalid (invalid_episode_id)."
// @Failure 401 {object} ErrorEnvelope "The Bearer token is missing or does not match (unauthorized)."
// @Header 401 {string} WWW-Authenticate "Bearer"
// @Failure 404 {object} ErrorEnvelope "The episode does not exist (not_found)."
// @Failure 500 {object} ErrorEnvelope "The daemon failed to process the request (internal_error)."
// @Router /api/episodes/{id} [delete]
func (s *server) handleDeleteEpisode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validEpisodeID(id) {
		s.writeError(w, http.StatusBadRequest, "invalid_episode_id", "episode id must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'")
		return
	}
	err := s.store.Delete(id)
	if errors.Is(err, storage.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "not_found", "episode not found")
		return
	}
	if err != nil {
		s.logger.Error("delete episode failed", slog.String("id", id), slog.String("error", err.Error()))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to delete episode")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePutEpisode creates or replaces an episode.
//
// @ID putEpisode
// @Summary Create or replace an episode
// @Description Creates the episode when {id} does not exist and replaces it otherwise. The body must be multipart/form-data. Replacing an episode keeps its original created_at, updates updated_at, and regenerates feed.xml atomically. Omitted optional fields are cleared on replacement, except published_at, which defaults to the existing value on update and to the current time on create. The audio part is validated as MP3 in pure Go.
// @Tags Episodes
// @Accept multipart/form-data
// @Produce json
// @Security BearerAuth
// @Param id path string true "Caller-assigned episode identifier matching ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'." minlength(1) maxlength(128) example(ep-2026-12-15)
// @Param audio formData file true "MP3 audio file"
// @Param title formData string true "Episode title" minlength(1) maxlength(500) example(Daily Briefing)
// @Param description formData string false "Episode description" maxlength(16384)
// @Param published_at formData string false "RFC 3339 publication timestamp" format(date-time) example(2026-12-15T05:00:00Z)
// @Param link formData string false "Optional external http(s) link" format(uri) maxlength(2048) example(https://example.com/notes/1)
// @Param explicit formData string false "Optional explicit flag" Enums(true, false)
// @Success 201 {object} EpisodeResponse "The episode was created."
// @Success 200 {object} EpisodeResponse "The existing episode was replaced."
// @Failure 400 {object} ErrorEnvelope "The request is invalid (invalid_episode_id, invalid_multipart, invalid_field, duplicate_field, unknown_field, field_too_large, invalid_title, invalid_description, invalid_published_at, invalid_link, invalid_explicit, missing_title, or missing_audio)."
// @Failure 401 {object} ErrorEnvelope "The Bearer token is missing or does not match (unauthorized)."
// @Header 401 {string} WWW-Authenticate "Bearer"
// @Failure 413 {object} ErrorEnvelope "The upload exceeds the configured size limit (payload_too_large)."
// @Failure 415 {object} ErrorEnvelope "Content-Type is not multipart/form-data with a boundary (unsupported_media_type)."
// @Failure 422 {object} ErrorEnvelope "The uploaded audio is not a valid MP3 stream (invalid_mp3)."
// @Failure 500 {object} ErrorEnvelope "The daemon failed to process the request (internal_error)."
// @Router /api/episodes/{id} [put]
func (s *server) handlePutEpisode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validEpisodeID(id) {
		s.writeError(w, http.StatusBadRequest, "invalid_episode_id", "episode id must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'")
		return
	}

	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || strings.TrimSpace(params["boundary"]) == "" {
		s.writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be multipart/form-data with a boundary")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes+maxMultipartHead)
	mr := multipart.NewReader(r.Body, params["boundary"])

	var (
		stagedPath string
		tmpClosed  bool
		promoted   bool
	)
	defer func() {
		if stagedPath != "" && !promoted {
			_ = os.Remove(stagedPath)
		}
	}()

	seen := make(map[string]bool)
	var (
		title       string
		description string
		publishedAt *time.Time
		link        string
		explicit    *bool
	)

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if isMaxBytesError(err) {
				s.writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "upload exceeds maximum allowed size")
				return
			}
			s.writeError(w, http.StatusBadRequest, "invalid_multipart", "failed to parse multipart body")
			return
		}

		name := part.FormName()
		if name == "" {
			_ = part.Close()
			s.writeError(w, http.StatusBadRequest, "invalid_field", "multipart part missing field name")
			return
		}
		if seen[name] {
			_ = part.Close()
			s.writeError(w, http.StatusBadRequest, "duplicate_field", fmt.Sprintf("duplicate field %q", name))
			return
		}
		seen[name] = true

		switch name {
		case "audio":
			tmpFile, err := s.store.CreateTempFile("upload-*.mp3")
			if err != nil {
				_ = part.Close()
				s.logger.Error("create staged file failed", slog.String("error", err.Error()))
				s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to stage upload")
				return
			}
			stagedPath = tmpFile.Name()

			_, copyErr := io.CopyN(tmpFile, part, s.cfg.MaxUploadBytes+1)
			_ = part.Close()
			if copyErr == nil {
				_ = tmpFile.Close()
				s.writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "audio file exceeds maximum upload limit")
				return
			}
			if !errors.Is(copyErr, io.EOF) {
				_ = tmpFile.Close()
				if isMaxBytesError(copyErr) {
					s.writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "audio file exceeds maximum upload limit")
					return
				}
				s.writeError(w, http.StatusBadRequest, "invalid_multipart", "failed to read audio upload")
				return
			}

			if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
				_ = tmpFile.Close()
				s.logger.Error("seek staged audio failed", slog.String("error", err.Error()))
				s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to inspect staged audio")
				return
			}
			if err := tmpFile.Close(); err != nil {
				s.logger.Error("close staged audio failed", slog.String("error", err.Error()))
				s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to finalize staged audio")
				return
			}
			tmpClosed = true

		case "title", "description", "published_at", "link", "explicit":
			val, status, code, msg := readTextPart(part)
			_ = part.Close()
			if status != 0 {
				s.writeError(w, status, code, msg)
				return
			}
			switch name {
			case "title":
				trimmed := strings.TrimSpace(val)
				if trimmed == "" || utf8.RuneCountInString(trimmed) > maxTitleRunes {
					s.writeError(w, http.StatusBadRequest, "invalid_title", "title must be non-empty and at most 500 characters")
					return
				}
				title = trimmed
			case "description":
				if utf8.RuneCountInString(val) > maxDescriptionRunes {
					s.writeError(w, http.StatusBadRequest, "invalid_description", "description must be at most 16384 characters")
					return
				}
				description = val
			case "published_at":
				parsed, parseErr := time.Parse(time.RFC3339Nano, strings.TrimSpace(val))
				if parseErr != nil {
					s.writeError(w, http.StatusBadRequest, "invalid_published_at", "published_at must be valid RFC 3339 timestamp")
					return
				}
				utc := parsed.UTC()
				publishedAt = &utc
			case "link":
				trimmed := strings.TrimSpace(val)
				if trimmed != "" {
					if utf8.RuneCountInString(trimmed) > maxLinkRunes || !validHTTPURL(trimmed) {
						s.writeError(w, http.StatusBadRequest, "invalid_link", "link must be a valid http:// or https:// URL up to 2048 characters")
						return
					}
					link = trimmed
				}
			case "explicit":
				trimmed := strings.TrimSpace(val)
				switch trimmed {
				case "true":
					v := true
					explicit = &v
				case "false":
					v := false
					explicit = &v
				default:
					s.writeError(w, http.StatusBadRequest, "invalid_explicit", "explicit must be true or false")
					return
				}
			}

		default:
			_ = part.Close()
			s.writeError(w, http.StatusBadRequest, "unknown_field", fmt.Sprintf("unknown multipart field %q", name))
			return
		}
	}

	if !seen["title"] {
		s.writeError(w, http.StatusBadRequest, "missing_title", "title field is required")
		return
	}
	if !seen["audio"] || !tmpClosed {
		s.writeError(w, http.StatusBadRequest, "missing_audio", "audio file field is required")
		return
	}

	mp3File, err := os.Open(stagedPath)
	if err != nil {
		s.logger.Error("reopen staged audio failed", slog.String("error", err.Error()))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to inspect audio")
		return
	}
	mp3Info, inspectErr := mp3.Inspect(mp3File)
	_ = mp3File.Close()
	if inspectErr != nil {
		if errors.Is(inspectErr, mp3.ErrEmpty) || errors.Is(inspectErr, mp3.ErrInvalidMP3) {
			s.writeError(w, http.StatusUnprocessableEntity, "invalid_mp3", "uploaded audio is not a valid MP3 stream")
			return
		}
		s.logger.Error("inspect mp3 failed", slog.String("error", inspectErr.Error()))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to inspect audio")
		return
	}

	ep, created, err := s.store.Upsert(storage.UpsertInput{
		ID:              id,
		Title:           title,
		Description:     description,
		PublishedAt:     publishedAt,
		DurationSeconds: mp3Info.DurationSeconds,
		SizeBytes:       mp3Info.SizeBytes,
		Link:            link,
		Explicit:        explicit,
		StagedAudioPath: stagedPath,
	})
	if err != nil {
		s.logger.Error("upsert episode failed", slog.String("id", id), slog.String("error", err.Error()))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to persist episode")
		return
	}
	promoted = true

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	s.writeJSON(w, status, s.toResponse(ep))
}

func readTextPart(part *multipart.Part) (string, int, string, string) {
	data, err := io.ReadAll(io.LimitReader(part, maxTextFieldBytes+1))
	if err != nil {
		if isMaxBytesError(err) {
			return "", http.StatusRequestEntityTooLarge, "payload_too_large", "request exceeds maximum allowed size"
		}
		return "", http.StatusBadRequest, "invalid_multipart", "failed to read form field"
	}
	if len(data) > maxTextFieldBytes {
		return "", http.StatusBadRequest, "field_too_large", "text field exceeds maximum size"
	}
	return string(data), 0, "", ""
}

func validEpisodeID(id string) bool {
	return episodeIDPattern.MatchString(id) && !strings.Contains(id, "..")
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func isMaxBytesError(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

func (s *server) toResponse(ep storage.Episode) EpisodeResponse {
	var explicitCopy *bool
	if ep.Explicit != nil {
		v := *ep.Explicit
		explicitCopy = &v
	}
	return EpisodeResponse{
		ID:              ep.ID,
		Title:           ep.Title,
		Description:     ep.Description,
		PublishedAt:     ep.PublishedAt,
		DurationSeconds: ep.DurationSeconds,
		SizeBytes:       ep.SizeBytes,
		EnclosureURL:    s.store.EnclosureURL(ep.ID),
		Link:            ep.Link,
		Explicit:        explicitCopy,
		CreatedAt:       ep.CreatedAt,
		UpdatedAt:       ep.UpdatedAt,
	}
}

func (s *server) writeError(w http.ResponseWriter, status int, code, message string) {
	closeAfterError := false
	switch status {
	case http.StatusUnauthorized, http.StatusBadRequest, http.StatusUnsupportedMediaType, http.StatusRequestEntityTooLarge:
		closeAfterError = true
		w.Header().Set("Connection", "close")
	}
	s.writeJSON(w, status, ErrorEnvelope{
		Error: ErrorBody{
			Code:    code,
			Message: message,
		},
	})
	if closeAfterError {
		// Flush the error response and close the underlying connection directly so
		// net/http does not hang draining an unread request body in finishRequest.
		rc := http.NewResponseController(w)
		_ = rc.Flush()
		if conn, rw, err := rc.Hijack(); err == nil {
			_ = rw.Flush()
			_ = conn.Close()
		}
	}
}

func (s *server) writeJSON(w http.ResponseWriter, status int, payload any) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(payload); err != nil {
		s.logger.Error("encode json response failed", slog.String("error", err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(status)
	if _, err := w.Write(buf.Bytes()); err != nil {
		s.logger.Error("write json response failed", slog.String("error", err.Error()))
	}
}
