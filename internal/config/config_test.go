package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func baseEnv() map[string]string {
	return map[string]string{
		"CASTD_PUBLIC_BASE_URL":     "https://podcast.example.com",
		"CASTD_PODCAST_TITLE":       "Private Cast",
		"CASTD_PODCAST_DESCRIPTION": "My private audio feed",
		"CASTD_API_TOKEN":           "secret-token-123",
	}
}

func mapLookup(env map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
}

func TestLoadFromDefaultsAndNormalization(t *testing.T) {
	t.Parallel()

	env := baseEnv()
	env["CASTD_PUBLIC_BASE_URL"] = "https://podcast.example.com/base///"

	cfg, err := LoadFrom(mapLookup(env), func(string) ([]byte, error) {
		return nil, errors.New("unexpected file read")
	})
	if err != nil {
		t.Fatalf("LoadFrom() unexpected error: %v", err)
	}

	if cfg.PublicBaseURL != "https://podcast.example.com/base" {
		t.Fatalf("PublicBaseURL = %q, want %q", cfg.PublicBaseURL, "https://podcast.example.com/base")
	}

	rootEnv := baseEnv()
	rootEnv["CASTD_PUBLIC_BASE_URL"] = "https://podcast.example.com///"
	rootCfg, err := LoadFrom(mapLookup(rootEnv), nil)
	if err != nil {
		t.Fatalf("LoadFrom(root) unexpected error: %v", err)
	}
	if rootCfg.PublicBaseURL != "https://podcast.example.com" {
		t.Fatalf("rootCfg.PublicBaseURL = %q, want %q", rootCfg.PublicBaseURL, "https://podcast.example.com")
	}
	if cfg.DataDir != DefaultDataDir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, DefaultDataDir)
	}
	if cfg.ListenAddr != DefaultListenAddr {
		t.Fatalf("ListenAddr = %q, want %q", cfg.ListenAddr, DefaultListenAddr)
	}
	if cfg.MaxUploadBytes != DefaultMaxUploadBytes {
		t.Fatalf("MaxUploadBytes = %d, want %d", cfg.MaxUploadBytes, DefaultMaxUploadBytes)
	}
	if cfg.APIToken != "secret-token-123" {
		t.Fatalf("APIToken = %q, want %q", cfg.APIToken, "secret-token-123")
	}
	if cfg.AllowUnauthenticated {
		t.Fatal("AllowUnauthenticated = true, want false")
	}
	if cfg.Podcast.Title != "Private Cast" {
		t.Fatalf("Podcast.Title = %q, want %q", cfg.Podcast.Title, "Private Cast")
	}
	if cfg.Podcast.Description != "My private audio feed" {
		t.Fatalf("Podcast.Description = %q, want %q", cfg.Podcast.Description, "My private audio feed")
	}
	if cfg.Podcast.Language != DefaultPodcastLanguage {
		t.Fatalf("Podcast.Language = %q, want %q", cfg.Podcast.Language, DefaultPodcastLanguage)
	}
	if cfg.Podcast.Link != "https://podcast.example.com/base" {
		t.Fatalf("Podcast.Link = %q, want %q", cfg.Podcast.Link, "https://podcast.example.com/base")
	}
	if cfg.Podcast.Author != "" {
		t.Fatalf("Podcast.Author = %q, want empty", cfg.Podcast.Author)
	}
	if cfg.Podcast.ImageURL != "" {
		t.Fatalf("Podcast.ImageURL = %q, want empty", cfg.Podcast.ImageURL)
	}
	if cfg.Podcast.Explicit {
		t.Fatal("Podcast.Explicit = true, want false")
	}
}

func TestLoadFromOptionalOverrides(t *testing.T) {
	t.Parallel()

	env := baseEnv()
	env["CASTD_DATA_DIR"] = "/var/lib/castd"
	env["CASTD_LISTEN_ADDR"] = "127.0.0.1:9090"
	env["CASTD_MAX_UPLOAD_BYTES"] = "1048576"
	env["CASTD_PODCAST_LANGUAGE"] = "ja"
	env["CASTD_PODCAST_LINK"] = "https://example.com/show/"
	env["CASTD_PODCAST_AUTHOR"] = "Cast Host"
	env["CASTD_PODCAST_IMAGE_URL"] = "https://cdn.example.com/cover.jpg"
	env["CASTD_PODCAST_EXPLICIT"] = "true"

	cfg, err := LoadFrom(mapLookup(env), nil)
	if err != nil {
		t.Fatalf("LoadFrom() unexpected error: %v", err)
	}

	if cfg.DataDir != "/var/lib/castd" {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, "/var/lib/castd")
	}
	if cfg.ListenAddr != "127.0.0.1:9090" {
		t.Fatalf("ListenAddr = %q, want %q", cfg.ListenAddr, "127.0.0.1:9090")
	}
	if cfg.MaxUploadBytes != 1048576 {
		t.Fatalf("MaxUploadBytes = %d, want %d", cfg.MaxUploadBytes, 1048576)
	}
	if cfg.Podcast.Language != "ja" {
		t.Fatalf("Podcast.Language = %q, want %q", cfg.Podcast.Language, "ja")
	}
	if cfg.Podcast.Link != "https://example.com/show/" {
		t.Fatalf("Podcast.Link = %q, want %q", cfg.Podcast.Link, "https://example.com/show/")
	}
	if cfg.Podcast.Author != "Cast Host" {
		t.Fatalf("Podcast.Author = %q, want %q", cfg.Podcast.Author, "Cast Host")
	}
	if cfg.Podcast.ImageURL != "https://cdn.example.com/cover.jpg" {
		t.Fatalf("Podcast.ImageURL = %q, want %q", cfg.Podcast.ImageURL, "https://cdn.example.com/cover.jpg")
	}
	if !cfg.Podcast.Explicit {
		t.Fatal("Podcast.Explicit = false, want true")
	}
}

func TestLoadFromTokenFileAndLoadIntegration(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "api-token")
	if err := os.WriteFile(tokenPath, []byte("  file-secret-xyz \r\n"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	t.Setenv("CASTD_PUBLIC_BASE_URL", "http://localhost:8081/")
	t.Setenv("CASTD_PODCAST_TITLE", "Local Cast")
	t.Setenv("CASTD_PODCAST_DESCRIPTION", "Local test podcast")
	t.Setenv("CASTD_API_TOKEN", "")
	t.Setenv("CASTD_API_TOKEN_FILE", tokenPath)
	t.Setenv("CASTD_ALLOW_UNAUTHENTICATED", "")

	// Unset CASTD_API_TOKEN so it is not treated as conflicting empty-vs-set.
	if err := os.Unsetenv("CASTD_API_TOKEN"); err != nil {
		t.Fatalf("Unsetenv error = %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.APIToken != "file-secret-xyz" {
		t.Fatalf("APIToken = %q, want %q", cfg.APIToken, "file-secret-xyz")
	}
	if cfg.PublicBaseURL != "http://localhost:8081" {
		t.Fatalf("PublicBaseURL = %q, want %q", cfg.PublicBaseURL, "http://localhost:8081")
	}
}

func TestLoadFromAllowUnauthenticated(t *testing.T) {
	t.Parallel()

	env := baseEnv()
	delete(env, "CASTD_API_TOKEN")
	env["CASTD_ALLOW_UNAUTHENTICATED"] = "true"

	cfg, err := LoadFrom(mapLookup(env), nil)
	if err != nil {
		t.Fatalf("LoadFrom() unexpected error: %v", err)
	}
	if !cfg.AllowUnauthenticated {
		t.Fatal("AllowUnauthenticated = false, want true")
	}
	if cfg.APIToken != "" {
		t.Fatalf("APIToken = %q, want empty", cfg.APIToken)
	}
}

func TestLoadFromValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(map[string]string)
		readFile func(string) ([]byte, error)
		wantErr  string
	}{
		{
			name:    "missing public base url",
			mutate:  func(m map[string]string) { delete(m, "CASTD_PUBLIC_BASE_URL") },
			wantErr: "CASTD_PUBLIC_BASE_URL",
		},
		{
			name:    "invalid public base url scheme",
			mutate:  func(m map[string]string) { m["CASTD_PUBLIC_BASE_URL"] = "ftp://example.com" },
			wantErr: "CASTD_PUBLIC_BASE_URL",
		},
		{
			name:    "missing host in public base url",
			mutate:  func(m map[string]string) { m["CASTD_PUBLIC_BASE_URL"] = "https://" },
			wantErr: "CASTD_PUBLIC_BASE_URL",
		},
		{
			name:    "query string in public base url",
			mutate:  func(m map[string]string) { m["CASTD_PUBLIC_BASE_URL"] = "https://podcast.example.com?campaign=/" },
			wantErr: "CASTD_PUBLIC_BASE_URL",
		},
		{
			name:    "bare question mark in public base url",
			mutate:  func(m map[string]string) { m["CASTD_PUBLIC_BASE_URL"] = "https://podcast.example.com?" },
			wantErr: "CASTD_PUBLIC_BASE_URL",
		},
		{
			name:    "fragment in public base url",
			mutate:  func(m map[string]string) { m["CASTD_PUBLIC_BASE_URL"] = "https://podcast.example.com#frag/" },
			wantErr: "CASTD_PUBLIC_BASE_URL",
		},
		{
			name:    "missing podcast title",
			mutate:  func(m map[string]string) { m["CASTD_PODCAST_TITLE"] = "   " },
			wantErr: "CASTD_PODCAST_TITLE",
		},
		{
			name:    "missing podcast description",
			mutate:  func(m map[string]string) { delete(m, "CASTD_PODCAST_DESCRIPTION") },
			wantErr: "CASTD_PODCAST_DESCRIPTION",
		},
		{
			name:    "no token and unauthenticated false",
			mutate:  func(m map[string]string) { delete(m, "CASTD_API_TOKEN") },
			wantErr: "CASTD_API_TOKEN",
		},
		{
			name: "both token and token file set",
			mutate: func(m map[string]string) {
				m["CASTD_API_TOKEN_FILE"] = "/run/secrets/token"
			},
			wantErr: "mutually exclusive",
		},
		{
			name:    "empty api token",
			mutate:  func(m map[string]string) { m["CASTD_API_TOKEN"] = "  \n" },
			wantErr: "CASTD_API_TOKEN",
		},
		{
			name: "empty token file",
			mutate: func(m map[string]string) {
				delete(m, "CASTD_API_TOKEN")
				m["CASTD_API_TOKEN_FILE"] = "/run/secrets/token"
			},
			readFile: func(string) ([]byte, error) { return []byte(" \n\t "), nil },
			wantErr:  "CASTD_API_TOKEN_FILE",
		},
		{
			name: "token file read failure",
			mutate: func(m map[string]string) {
				delete(m, "CASTD_API_TOKEN")
				m["CASTD_API_TOKEN_FILE"] = "/run/secrets/missing"
			},
			readFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
			wantErr:  "CASTD_API_TOKEN_FILE",
		},
		{
			name:    "invalid allow unauthenticated bool",
			mutate:  func(m map[string]string) { m["CASTD_ALLOW_UNAUTHENTICATED"] = "maybe" },
			wantErr: "CASTD_ALLOW_UNAUTHENTICATED",
		},
		{
			name:    "invalid podcast explicit bool",
			mutate:  func(m map[string]string) { m["CASTD_PODCAST_EXPLICIT"] = "not-a-bool" },
			wantErr: "CASTD_PODCAST_EXPLICIT",
		},
		{
			name:    "zero max upload bytes",
			mutate:  func(m map[string]string) { m["CASTD_MAX_UPLOAD_BYTES"] = "0" },
			wantErr: "CASTD_MAX_UPLOAD_BYTES",
		},
		{
			name:    "negative max upload bytes",
			mutate:  func(m map[string]string) { m["CASTD_MAX_UPLOAD_BYTES"] = "-10" },
			wantErr: "CASTD_MAX_UPLOAD_BYTES",
		},
		{
			name:    "non-numeric max upload bytes",
			mutate:  func(m map[string]string) { m["CASTD_MAX_UPLOAD_BYTES"] = "256MiB" },
			wantErr: "CASTD_MAX_UPLOAD_BYTES",
		},
		{
			name:    "invalid podcast link url",
			mutate:  func(m map[string]string) { m["CASTD_PODCAST_LINK"] = "javascript:alert(1)" },
			wantErr: "CASTD_PODCAST_LINK",
		},
		{
			name:    "invalid podcast image url",
			mutate:  func(m map[string]string) { m["CASTD_PODCAST_IMAGE_URL"] = "/cover.png" },
			wantErr: "CASTD_PODCAST_IMAGE_URL",
		},
		{
			name:    "blank data dir",
			mutate:  func(m map[string]string) { m["CASTD_DATA_DIR"] = "   " },
			wantErr: "CASTD_DATA_DIR",
		},
		{
			name:    "blank listen addr",
			mutate:  func(m map[string]string) { m["CASTD_LISTEN_ADDR"] = "" },
			wantErr: "CASTD_LISTEN_ADDR",
		},
		{
			name:    "blank podcast language",
			mutate:  func(m map[string]string) { m["CASTD_PODCAST_LANGUAGE"] = "  " },
			wantErr: "CASTD_PODCAST_LANGUAGE",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := baseEnv()
			tc.mutate(env)
			rf := tc.readFile
			if rf == nil {
				rf = func(string) ([]byte, error) { return nil, errors.New("unexpected file read") }
			}
			_, err := LoadFrom(mapLookup(env), rf)
			if err == nil {
				t.Fatalf("LoadFrom() succeeded, want error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}
