package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	// DefaultDataDir is the default directory for feed.xml, episodes/, and .castd/.
	DefaultDataDir = "/data"
	// DefaultListenAddr is the default HTTP listen address.
	DefaultListenAddr = "0.0.0.0:8080"
	// DefaultMaxUploadBytes is the default PUT upload limit (256 MiB).
	DefaultMaxUploadBytes int64 = 256 << 20
	// DefaultPodcastLanguage is the default RSS <language> value.
	DefaultPodcastLanguage = "en"
)

// PodcastConfig holds channel metadata injected into the generated RSS feed.
type PodcastConfig struct {
	Title       string
	Description string
	Language    string
	Link        string
	Author      string
	ImageURL    string
	Explicit    bool
}

// Config holds runtime configuration for the castd daemon.
type Config struct {
	PublicBaseURL        string
	DataDir              string
	ListenAddr           string
	MaxUploadBytes       int64
	APIToken             string
	AllowUnauthenticated bool
	Podcast              PodcastConfig
}

// Load reads configuration from process environment variables and secret files.
func Load() (Config, error) {
	return LoadFrom(os.LookupEnv, os.ReadFile)
}

// LoadFrom reads and validates configuration using the supplied lookup and file-reading functions.
func LoadFrom(lookup func(string) (string, bool), readFile func(string) ([]byte, error)) (Config, error) {
	if lookup == nil {
		return Config{}, errors.New("lookup function must not be nil")
	}

	baseURLRaw, err := requireNonEmpty(lookup, "CASTD_PUBLIC_BASE_URL")
	if err != nil {
		return Config{}, err
	}
	baseURL, err := validateBaseURL("CASTD_PUBLIC_BASE_URL", baseURLRaw)
	if err != nil {
		return Config{}, err
	}

	title, err := requireNonEmpty(lookup, "CASTD_PODCAST_TITLE")
	if err != nil {
		return Config{}, err
	}
	description, err := requireNonEmpty(lookup, "CASTD_PODCAST_DESCRIPTION")
	if err != nil {
		return Config{}, err
	}

	dataDir, err := stringWithDefault(lookup, "CASTD_DATA_DIR", DefaultDataDir)
	if err != nil {
		return Config{}, err
	}
	listenAddr, err := stringWithDefault(lookup, "CASTD_LISTEN_ADDR", DefaultListenAddr)
	if err != nil {
		return Config{}, err
	}
	language, err := stringWithDefault(lookup, "CASTD_PODCAST_LANGUAGE", DefaultPodcastLanguage)
	if err != nil {
		return Config{}, err
	}

	maxUploadBytes := DefaultMaxUploadBytes
	if raw, ok := lookup("CASTD_MAX_UPLOAD_BYTES"); ok {
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if parseErr != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("CASTD_MAX_UPLOAD_BYTES must be a positive integer")
		}
		maxUploadBytes = parsed
	}

	allowUnauth, err := boolWithDefault(lookup, "CASTD_ALLOW_UNAUTHENTICATED", false)
	if err != nil {
		return Config{}, err
	}
	explicit, err := boolWithDefault(lookup, "CASTD_PODCAST_EXPLICIT", false)
	if err != nil {
		return Config{}, err
	}

	token, err := loadAPIToken(lookup, readFile, allowUnauth)
	if err != nil {
		return Config{}, err
	}

	link := baseURL
	if raw, ok := lookup("CASTD_PODCAST_LINK"); ok {
		validated, urlErr := validateHTTPURL("CASTD_PODCAST_LINK", raw)
		if urlErr != nil {
			return Config{}, urlErr
		}
		link = validated
	}

	var imageURL string
	if raw, ok := lookup("CASTD_PODCAST_IMAGE_URL"); ok && strings.TrimSpace(raw) != "" {
		validated, urlErr := validateHTTPURL("CASTD_PODCAST_IMAGE_URL", raw)
		if urlErr != nil {
			return Config{}, urlErr
		}
		imageURL = validated
	} else if ok {
		return Config{}, fmt.Errorf("CASTD_PODCAST_IMAGE_URL must not be blank when set")
	}

	var author string
	if raw, ok := lookup("CASTD_PODCAST_AUTHOR"); ok {
		author = strings.TrimSpace(raw)
	}

	return Config{
		PublicBaseURL:        baseURL,
		DataDir:              dataDir,
		ListenAddr:           listenAddr,
		MaxUploadBytes:       maxUploadBytes,
		APIToken:             token,
		AllowUnauthenticated: allowUnauth,
		Podcast: PodcastConfig{
			Title:       title,
			Description: description,
			Language:    language,
			Link:        link,
			Author:      author,
			ImageURL:    imageURL,
			Explicit:    explicit,
		},
	}, nil
}

func loadAPIToken(
	lookup func(string) (string, bool),
	readFile func(string) ([]byte, error),
	allowUnauth bool,
) (string, error) {
	rawToken, hasToken := lookup("CASTD_API_TOKEN")
	rawFile, hasFile := lookup("CASTD_API_TOKEN_FILE")

	if hasToken && hasFile {
		return "", errors.New("CASTD_API_TOKEN and CASTD_API_TOKEN_FILE are mutually exclusive")
	}

	if hasToken {
		token := strings.TrimSpace(rawToken)
		if token == "" {
			return "", errors.New("CASTD_API_TOKEN must not be empty")
		}
		return token, nil
	}

	if hasFile {
		path := strings.TrimSpace(rawFile)
		if path == "" {
			return "", errors.New("CASTD_API_TOKEN_FILE must not be empty")
		}
		if readFile == nil {
			return "", errors.New("CASTD_API_TOKEN_FILE cannot be read without a file reader")
		}
		data, err := readFile(path)
		if err != nil {
			return "", fmt.Errorf("read CASTD_API_TOKEN_FILE: %w", err)
		}
		token := strings.TrimSpace(string(data))
		if token == "" {
			return "", errors.New("CASTD_API_TOKEN_FILE resolved to an empty token")
		}
		return token, nil
	}

	if allowUnauth {
		return "", nil
	}

	return "", errors.New("CASTD_API_TOKEN or CASTD_API_TOKEN_FILE is required unless CASTD_ALLOW_UNAUTHENTICATED=true")
}

func requireNonEmpty(lookup func(string) (string, bool), key string) (string, error) {
	raw, ok := lookup(key)
	if !ok {
		return "", fmt.Errorf("%s is required", key)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%s must not be empty", key)
	}
	return trimmed, nil
}

func stringWithDefault(lookup func(string) (string, bool), key, def string) (string, error) {
	raw, ok := lookup(key)
	if !ok {
		return def, nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%s must not be blank when set", key)
	}
	return trimmed, nil
}

func boolWithDefault(lookup func(string) (string, bool), key string, def bool) (bool, error) {
	raw, ok := lookup(key)
	if !ok {
		return def, nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(trimmed)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean (got %q)", key, raw)
	}
	return v, nil
}

func validateHTTPURL(key, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%s must be a valid URL: %w", key, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%s must be an http:// or https:// URL with a host", key)
	}
	return trimmed, nil
}

func validateBaseURL(key, raw string) (string, error) {
	trimmed, err := validateHTTPURL(key, raw)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%s must be a valid URL: %w", key, err)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(trimmed, "#") {
		return "", fmt.Errorf("%s must not include a query string or fragment", key)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return u.String(), nil
}
