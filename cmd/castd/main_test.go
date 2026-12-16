package main

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRunVersionFlag(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
	}{
		{name: "single-dash", args: []string{"-version"}},
		{name: "double-dash", args: []string{"--version"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer
			code := run(context.Background(), tc.args, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("run(%v) exit code = %d, want 0 (stderr=%q)", tc.args, code, stderr.String())
			}
			if got, want := stdout.String(), "castd dev\n"; got != want {
				t.Fatalf("run(%v) stdout = %q, want %q", tc.args, got, want)
			}
			if stderr.Len() != 0 {
				t.Fatalf("run(%v) unexpected stderr = %q", tc.args, stderr.String())
			}
		})
	}
}

func TestRunUnknownFlag(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--unknown"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("run([--unknown]) exit code = %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("unexpected stdout = %q", stdout.String())
	}
	if stderr.Len() == 0 {
		t.Fatal("expected error output on stderr, got empty")
	}
}

func TestRunInvalidConfigFailsWithoutSecretLeak(t *testing.T) {
	t.Setenv("CASTD_PUBLIC_BASE_URL", "")
	t.Setenv("CASTD_PODCAST_TITLE", "Test")
	t.Setenv("CASTD_PODCAST_DESCRIPTION", "Desc")
	t.Setenv("CASTD_API_TOKEN", "super-secret-value-do-not-log")

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), nil, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("run(invalid config) exit code = %d, want 1", code)
	}
	if strings.Contains(stderr.String(), "super-secret-value-do-not-log") {
		t.Fatalf("stderr leaked API token: %s", stderr.String())
	}
}

func TestRunServerLifecycleAndGracefulShutdown(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("CASTD_PUBLIC_BASE_URL", "https://podcast.example.com")
	t.Setenv("CASTD_PODCAST_TITLE", "Daemon Test")
	t.Setenv("CASTD_PODCAST_DESCRIPTION", "Daemon test description")
	t.Setenv("CASTD_API_TOKEN", "daemon-secret-token")
	t.Setenv("CASTD_DATA_DIR", dataDir)
	t.Setenv("CASTD_LISTEN_ADDR", "127.0.0.1:0")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	addrCh := make(chan string, 1)
	doneCh := make(chan int, 1)
	var stdout, stderr bytes.Buffer

	go func() {
		doneCh <- runWithReady(ctx, nil, &stdout, &stderr, func(addr string) {
			addrCh <- addr
		})
	}()

	var listenAddr string
	select {
	case listenAddr = <-addrCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server to listen")
	}

	resp, err := http.Get("http://" + listenAddr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz error = %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}

	cancel()

	select {
	case code := <-doneCh:
		if code != 0 {
			t.Fatalf("run() after graceful shutdown = %d, want 0 (stderr=%s)", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}

	if strings.Contains(stderr.String(), "daemon-secret-token") {
		t.Fatalf("logs leaked API token: %s", stderr.String())
	}
}
