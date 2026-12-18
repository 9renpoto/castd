package api

import (
	"bytes"
	"context"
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

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/9renpoto/castd/internal/config"
	"github.com/9renpoto/castd/internal/mp3"
	"github.com/9renpoto/castd/internal/storage"
)

const (
	maxTitleRunes       = 500
	maxDescriptionRunes = 16384
	maxLinkRunes        = 2048
	maxMultipartHead    = 1 << 20
)

var episodeIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ErrorBody is the machine-readable error returned by the management API.
type ErrorBody struct {
	Code    string `json:"code" doc:"Machine-readable error code."`
	Message string `json:"message" doc:"Human-readable error detail."`
}

// ErrorEnvelope is the JSON envelope used for every API-generated error.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// APIError implements huma.StatusError and huma.HeadersError so the generated
// OpenAPI error schema and the runtime error envelope stay identical.
type APIError struct {
	Status int `json:"-"`
	ErrorEnvelope
}

// Error returns the human-readable error message.
func (e *APIError) Error() string { return e.ErrorEnvelope.Error.Message }

// GetStatus returns the HTTP status code for the error.
func (e *APIError) GetStatus() int { return e.Status }

// GetHeaders closes the connection for errors that may leave a request body
// unread, matching the pre-Huma API behaviour.
func (e *APIError) GetHeaders() http.Header {
	switch e.Status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return http.Header{"Connection": []string{"close"}}
	}
	return nil
}

func init() {
	// Huma exposes NewError as a package variable. Replacing it keeps runtime
	// errors and the generated OpenAPI error schema on the same envelope.
	huma.DefaultArrayNullable = false
	huma.NewError = newAPIError
	huma.NewErrorWithContext = func(_ huma.Context, status int, msg string, errs ...error) huma.StatusError {
		return newAPIError(status, msg, errs...)
	}
}

func newAPIError(status int, msg string, errs ...error) huma.StatusError {
	// Huma reports request validation failures as 422; the castd API has always
	// documented and returned 400 for those.
	if status == http.StatusUnprocessableEntity {
		status = http.StatusBadRequest
	}

	code := codeForStatus(status)
	var details []string
	for _, err := range errs {
		if err == nil {
			continue
		}
		if detailer, ok := err.(huma.ErrorDetailer); ok {
			detail := detailer.ErrorDetail()
			if c := codeForDetail(detail); c != "" {
				code = c
			}
			if detail.Message != "" {
				details = append(details, detail.Message)
			}
			continue
		}
		details = append(details, err.Error())
	}

	message := msg
	if len(details) > 0 {
		if message != "" {
			message += ": "
		}
		message += strings.Join(details, "; ")
	}
	if message == "" {
		message = http.StatusText(status)
	}
	if code == "" {
		code = "error"
	}
	if fixed, ok := fixedMessage(code); ok {
		message = fixed
	}

	return &APIError{
		Status: status,
		ErrorEnvelope: ErrorEnvelope{
			Error: ErrorBody{Code: code, Message: message},
		},
	}
}

func codeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusRequestEntityTooLarge:
		return "payload_too_large"
	case http.StatusUnsupportedMediaType:
		return "unsupported_media_type"
	case http.StatusInternalServerError:
		return "internal_error"
	case http.StatusServiceUnavailable:
		return "storage_unavailable"
	default:
		return "error"
	}
}

func codeForDetail(detail *huma.ErrorDetail) string {
	message := strings.ToLower(detail.Message)
	location := detail.Location
	switch {
	case strings.Contains(message, "expected at most one value"):
		return "duplicate_field"
	case strings.Contains(message, "cannot read multipart form"):
		return "invalid_multipart"
	case strings.Contains(location, "title") && strings.Contains(message, "required"):
		return "missing_title"
	case strings.Contains(location, "audio") && strings.Contains(message, "required"):
		return "missing_audio"
	case strings.Contains(location, "title"):
		return "invalid_title"
	case strings.Contains(location, "description"):
		return "invalid_description"
	case strings.Contains(location, "published_at"):
		return "invalid_published_at"
	case strings.Contains(location, "link"):
		return "invalid_link"
	case strings.Contains(location, "explicit"):
		return "invalid_explicit"
	case strings.Contains(location, "path.id"):
		return "invalid_episode_id"
	}
	return ""
}

func fixedMessage(code string) (string, bool) {
	switch code {
	case "missing_title":
		return "title field is required", true
	case "missing_audio":
		return "audio file field is required", true
	case "invalid_title":
		return "title must be non-empty and at most 500 characters", true
	case "invalid_description":
		return "description must be at most 16384 characters", true
	case "invalid_published_at":
		return "published_at must be valid RFC 3339 timestamp", true
	case "invalid_link":
		return "link must be a valid http:// or https:// URL up to 2048 characters", true
	case "invalid_explicit":
		return "explicit must be true or false", true
	case "invalid_episode_id":
		return "episode id must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'", true
	case "invalid_multipart":
		return "failed to parse multipart body", true
	}
	return "", false
}

// EpisodeResponse is the JSON representation returned by the management API.
type EpisodeResponse struct {
	ID              string    `json:"id" doc:"Episode ID." example:"ep-2026-12-15"`
	Title           string    `json:"title" doc:"Episode title." example:"Daily Briefing"`
	Description     string    `json:"description" doc:"Episode description; may be empty."`
	PublishedAt     time.Time `json:"published_at" doc:"RFC 3339 publication timestamp in UTC."`
	DurationSeconds int64     `json:"duration_seconds" minimum:"0" doc:"MP3 duration in whole seconds, published as <itunes:duration>."`
	SizeBytes       int64     `json:"size_bytes" minimum:"1" doc:"Exact media size in bytes, published as the <enclosure> length."`
	EnclosureURL    string    `json:"enclosure_url" format:"uri" doc:"Absolute URL of the MP3 file under CASTD_PUBLIC_BASE_URL."`
	Link            string    `json:"link,omitempty" format:"uri" doc:"Optional external http(s) link."`
	Explicit        *bool     `json:"explicit,omitempty" doc:"Episode-level explicit flag. When omitted, the channel default applies."`
	CreatedAt       time.Time `json:"created_at" doc:"Timestamp of the first successful upload."`
	UpdatedAt       time.Time `json:"updated_at" doc:"Timestamp of the most recent replacement."`
}

type server struct {
	cfg    config.Config
	store  *storage.Store
	logger *slog.Logger
}

type healthOutput struct {
	Body HealthResponse
}

// HealthResponse is the body returned by GET /healthz.
type HealthResponse struct {
	Status string `json:"status"`
}

type episodeListOutput struct {
	Body []EpisodeResponse
}

type episodeOutput struct {
	Status int
	Body   EpisodeResponse
}

type episodePathInput struct {
	ID string `path:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"Caller-assigned episode identifier. It must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ and must not contain '..'."`
}

type episodeUpload struct {
	Audio       huma.FormFile `form:"audio" contentType:"application/octet-stream,audio/mpeg,audio/mp3,audio/x-mpeg" required:"true" doc:"MP3 audio file."`
	Title       string        `json:"title" form:"title" required:"true" minLength:"1" maxLength:"500" doc:"Episode title." example:"Daily Briefing"`
	Description string        `json:"description,omitempty" form:"description" maxLength:"16384" required:"false" doc:"Episode description."`
	PublishedAt time.Time     `json:"published_at,omitempty" form:"published_at" required:"false" doc:"RFC 3339 publication timestamp." example:"2026-12-15T05:00:00Z"`
	Link        string        `json:"link,omitempty" form:"link" maxLength:"2048" pattern:"^https?://" required:"false" doc:"Optional external http(s) link." example:"https://example.com/notes/1"`
	Explicit    string        `json:"explicit,omitempty" form:"explicit" enum:"true,false" required:"false" doc:"Optional explicit flag: true or false."`
}

type putInput struct {
	ID      string `path:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"Caller-assigned episode identifier. It must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ and must not contain '..'."`
	RawBody huma.MultipartFormFiles[episodeUpload]
}

// bufferedResponseWriter lets Huma stream a response while the handler still
// reports an exact Content-Length, which the API contract requires.
type bufferedResponseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	body        bytes.Buffer
}

func (w *bufferedResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.status = status
	w.wroteHeader = true
}

func (w *bufferedResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.body.Write(p)
}

func (w *bufferedResponseWriter) Flush() {}

func (w *bufferedResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *bufferedResponseWriter) finish() {
	if !w.wroteHeader {
		w.status = http.StatusOK
	}
	switch w.status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		w.Header().Set("Connection", "close")
	}
	if w.status == http.StatusNoContent || w.status == http.StatusNotModified {
		w.ResponseWriter.WriteHeader(w.status)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(w.body.Len()))
	w.ResponseWriter.WriteHeader(w.status)
	if _, err := w.ResponseWriter.Write(w.body.Bytes()); err != nil {
		return
	}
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
	s.register(mux)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !s.authorize(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid bearer token")
			return
		}
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/episodes/") {
			mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "multipart/form-data" || strings.TrimSpace(params["boundary"]) == "" {
				s.writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be multipart/form-data with a boundary")
				return
			}
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		bw := &bufferedResponseWriter{ResponseWriter: w}
		mux.ServeHTTP(bw, r)
		bw.finish()
	})
}

func (s *server) register(mux *http.ServeMux) huma.API {
	cfg := huma.DefaultConfig("castd Management API", "1.0.0")
	cfg.OpenAPI.Info.Description = "Management API for castd, a headless daemon that publishes a private podcast RSS feed from uploaded MP3 files.\n\nAll /api/ endpoints require a Bearer token configured through CASTD_API_TOKEN or CASTD_API_TOKEN_FILE. Error responses use the envelope {\"error\":{\"code\":\"...\",\"message\":\"...\"}}. Requests that do not match a registered route or method fall through to Go's http.ServeMux plain-text 404/405 responses."
	cfg.OpenAPI.Info.License = &huma.License{Name: "MIT", Identifier: "MIT"}
	cfg.OpenAPIPath = ""
	cfg.DocsPath = ""
	cfg.SchemasPath = ""
	// Disable the default link transformer, which would add `$schema` fields to
	// response bodies.
	cfg.CreateHooks = nil
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearerAuth": {Type: "http", Scheme: "bearer"},
	}
	cfg.Servers = []*huma.Server{{
		URL:         "{scheme}://{host}",
		Description: "A running castd daemon.",
		Variables: map[string]*huma.ServerVariable{
			"scheme": {Enum: []string{"http", "https"}, Default: "http"},
			"host":   {Default: "127.0.0.1:8080"},
		},
	}}
	cfg.Tags = []*huma.Tag{
		{Name: "Health", Description: "Unauthenticated liveness and readiness checks."},
		{Name: "Episodes", Description: "Management operations for podcast episodes."},
	}

	api := humago.New(mux, cfg)

	huma.Register(api, huma.Operation{
		OperationID: "getHealth",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Report daemon health",
		Description: "Returns 200 when the data directory exists and is both readable and writable. Returns 503 when the storage layer is unavailable.",
		Tags:        []string{"Health"},
		Security:    []map[string][]string{},
		Errors:      []int{http.StatusServiceUnavailable},
	}, s.handleHealthz)

	huma.Register(api, huma.Operation{
		OperationID: "listEpisodes",
		Method:      http.MethodGet,
		Path:        "/api/episodes",
		Summary:     "List episodes",
		Description: "Returns every episode in the default channel, sorted by published_at descending with id ascending as the tie-breaker.",
		Tags:        []string{"Episodes"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
		Errors:      []int{http.StatusUnauthorized, http.StatusInternalServerError},
	}, s.handleListEpisodes)

	huma.Register(api, huma.Operation{
		OperationID: "getEpisode",
		Method:      http.MethodGet,
		Path:        "/api/episodes/{id}",
		Summary:     "Show an episode",
		Description: "Returns the metadata for a single episode.",
		Tags:        []string{"Episodes"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusInternalServerError},
	}, s.handleGetEpisode)

	huma.Register(api, huma.Operation{
		OperationID: "deleteEpisode",
		Method:      http.MethodDelete,
		Path:        "/api/episodes/{id}",
		Summary:     "Delete an episode",
		Description: "Removes the episode from the state index, deletes episodes/{id}.mp3, and regenerates feed.xml.",
		Tags:        []string{"Episodes"},
		Security:    []map[string][]string{{"bearerAuth": {}}},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusInternalServerError},
	}, s.handleDeleteEpisode)

	huma.Register(api, huma.Operation{
		OperationID:     "putEpisode",
		Method:          http.MethodPut,
		Path:            "/api/episodes/{id}",
		Summary:         "Create or replace an episode",
		Description:     "Creates the episode when {id} does not exist and replaces it otherwise. The body must be multipart/form-data. Replacing an episode keeps its original created_at, updates updated_at, and regenerates feed.xml atomically. Omitted optional fields are cleared on replacement, except published_at, which defaults to the existing value on update and to the current time on create. The audio part is validated as MP3 in pure Go.",
		Tags:            []string{"Episodes"},
		Security:        []map[string][]string{{"bearerAuth": {}}},
		Errors:          []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusInternalServerError},
		MaxBodyBytes:    s.cfg.MaxUploadBytes + maxMultipartHead,
		BodyReadTimeout: 10 * time.Minute,
	}, s.handlePutEpisode)

	return api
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

func (s *server) handleHealthz(_ context.Context, _ *struct{}) (*healthOutput, error) {
	if err := s.store.CheckHealth(); err != nil {
		s.logger.Error("health check failed", slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusServiceUnavailable, "data directory is not accessible")
	}
	out := &healthOutput{}
	out.Body.Status = "ok"
	return out, nil
}

func (s *server) handleListEpisodes(_ context.Context, _ *struct{}) (*episodeListOutput, error) {
	episodes, err := s.store.List()
	if err != nil {
		s.logger.Error("list episodes failed", slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to list episodes")
	}
	resp := make([]EpisodeResponse, 0, len(episodes))
	for _, ep := range episodes {
		resp = append(resp, s.toResponse(ep))
	}
	return &episodeListOutput{Body: resp}, nil
}

func (s *server) handleGetEpisode(_ context.Context, in *episodePathInput) (*episodeOutput, error) {
	if !validEpisodeID(in.ID) {
		return nil, invalidEpisodeIDError()
	}
	ep, err := s.store.Get(in.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, newAPIError(http.StatusNotFound, "episode not found")
	}
	if err != nil {
		s.logger.Error("get episode failed", slog.String("id", in.ID), slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to retrieve episode")
	}
	return &episodeOutput{Status: http.StatusOK, Body: s.toResponse(ep)}, nil
}

func (s *server) handleDeleteEpisode(_ context.Context, in *episodePathInput) (*struct{}, error) {
	if !validEpisodeID(in.ID) {
		return nil, invalidEpisodeIDError()
	}
	err := s.store.Delete(in.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, newAPIError(http.StatusNotFound, "episode not found")
	}
	if err != nil {
		s.logger.Error("delete episode failed", slog.String("id", in.ID), slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to delete episode")
	}
	return nil, nil
}

func (s *server) handlePutEpisode(_ context.Context, in *putInput) (*episodeOutput, error) {
	if !validEpisodeID(in.ID) {
		return nil, invalidEpisodeIDError()
	}

	form := in.RawBody.Form
	if form == nil {
		return nil, newAPIError(http.StatusBadRequest, "failed to parse multipart body")
	}
	if err := rejectUnknownFields(form); err != nil {
		return nil, err
	}

	data := in.RawBody.Data()
	if data == nil {
		return nil, newAPIError(http.StatusBadRequest, "failed to parse multipart body")
	}
	if data.Audio.File != nil {
		defer data.Audio.File.Close()
	}

	title := strings.TrimSpace(data.Title)
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		return nil, fieldError("invalid_title", "title must be non-empty and at most 500 characters")
	}
	description := data.Description
	if utf8.RuneCountInString(description) > maxDescriptionRunes {
		return nil, fieldError("invalid_description", "description must be at most 16384 characters")
	}

	var publishedAt *time.Time
	if !data.PublishedAt.IsZero() {
		utc := data.PublishedAt.UTC()
		publishedAt = &utc
	}

	link := strings.TrimSpace(data.Link)
	if link != "" {
		if utf8.RuneCountInString(link) > maxLinkRunes || !validHTTPURL(link) {
			return nil, fieldError("invalid_link", "link must be a valid http:// or https:// URL up to 2048 characters")
		}
	}

	var explicit *bool
	switch strings.TrimSpace(data.Explicit) {
	case "":
	case "true":
		v := true
		explicit = &v
	case "false":
		v := false
		explicit = &v
	default:
		return nil, fieldError("invalid_explicit", "explicit must be true or false")
	}

	if data.Audio.Size > s.cfg.MaxUploadBytes {
		return nil, newAPIError(http.StatusRequestEntityTooLarge, "audio file exceeds maximum upload limit")
	}

	stagedPath := ""
	promoted := false
	defer func() {
		if stagedPath != "" && !promoted {
			_ = os.Remove(stagedPath)
		}
	}()

	tmpFile, err := s.store.CreateTempFile("upload-*.mp3")
	if err != nil {
		s.logger.Error("create staged file failed", slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to stage upload")
	}
	stagedPath = tmpFile.Name()

	if _, err := io.Copy(tmpFile, data.Audio.File); err != nil {
		_ = tmpFile.Close()
		if isMaxBytesError(err) {
			return nil, newAPIError(http.StatusRequestEntityTooLarge, "upload exceeds maximum allowed size")
		}
		return nil, newAPIError(http.StatusBadRequest, "failed to read audio upload")
	}
	if err := tmpFile.Close(); err != nil {
		s.logger.Error("close staged audio failed", slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to finalize staged audio")
	}

	mp3File, err := os.Open(stagedPath)
	if err != nil {
		s.logger.Error("reopen staged audio failed", slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to inspect audio")
	}
	mp3Info, inspectErr := mp3.Inspect(mp3File)
	_ = mp3File.Close()
	if inspectErr != nil {
		if errors.Is(inspectErr, mp3.ErrEmpty) || errors.Is(inspectErr, mp3.ErrInvalidMP3) {
			return nil, &APIError{
				Status: http.StatusUnprocessableEntity,
				ErrorEnvelope: ErrorEnvelope{Error: ErrorBody{
					Code:    "invalid_mp3",
					Message: "uploaded audio is not a valid MP3 stream",
				}},
			}
		}
		s.logger.Error("inspect mp3 failed", slog.String("error", inspectErr.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to inspect audio")
	}

	ep, created, err := s.store.Upsert(storage.UpsertInput{
		ID:              in.ID,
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
		s.logger.Error("upsert episode failed", slog.String("id", in.ID), slog.String("error", err.Error()))
		return nil, newAPIError(http.StatusInternalServerError, "failed to persist episode")
	}
	promoted = true

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return &episodeOutput{Status: status, Body: s.toResponse(ep)}, nil
}

func rejectUnknownFields(form *multipart.Form) error {
	allowed := map[string]struct{}{
		"audio": {}, "title": {}, "description": {}, "published_at": {}, "link": {}, "explicit": {},
	}
	for name := range form.Value {
		if _, ok := allowed[name]; !ok {
			return fieldError("unknown_field", fmt.Sprintf("unknown multipart field %q", name))
		}
	}
	for name := range form.File {
		if _, ok := allowed[name]; !ok {
			return fieldError("unknown_field", fmt.Sprintf("unknown multipart field %q", name))
		}
	}
	return nil
}

func invalidEpisodeIDError() *APIError {
	return fieldError("invalid_episode_id", "episode id must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'")
}

func fieldError(code, message string) *APIError {
	return &APIError{
		Status:        http.StatusBadRequest,
		ErrorEnvelope: ErrorEnvelope{Error: ErrorBody{Code: code, Message: message}},
	}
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
	w.Header().Set("Connection", "close")
	s.writeJSON(w, status, ErrorEnvelope{Error: ErrorBody{Code: code, Message: message}})
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	if conn, rw, err := rc.Hijack(); err == nil {
		_ = rw.Flush()
		_ = conn.Close()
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
