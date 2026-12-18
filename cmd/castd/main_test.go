package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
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
	originalTmp, hadTmp := os.LookupEnv("TMPDIR")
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

	if got, want := os.Getenv("TMPDIR"), filepath.Join(dataDir, ".castd", "tmp"); got != want {
		t.Fatalf("TMPDIR = %q, want %q", got, want)
	}

	client := &http.Client{Transport: &http.Transport{}}
	defer client.CloseIdleConnections()

	resp, err := client.Get("http://" + listenAddr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz error = %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}

	unauthResp, err := client.Get("http://" + listenAddr + "/api/episodes")
	if err != nil {
		t.Fatalf("GET /api/episodes error = %v", err)
	}
	unauthBody, readErr := io.ReadAll(unauthResp.Body)
	_ = unauthResp.Body.Close()
	if readErr != nil {
		t.Fatalf("read unauthenticated 401 body error = %v", readErr)
	}
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/episodes status = %d, want 401", unauthResp.StatusCode)
	}
	if !strings.Contains(string(unauthBody), `"unauthorized"`) {
		t.Fatalf("GET /api/episodes body = %q, want unauthorized code", string(unauthBody))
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

	if hadTmp {
		if got := os.Getenv("TMPDIR"); got != originalTmp {
			t.Fatalf("TMPDIR after shutdown = %q, want %q", got, originalTmp)
		}
	} else if _, ok := os.LookupEnv("TMPDIR"); ok {
		t.Fatal("TMPDIR was not restored after shutdown")
	}
}

func TestRunRejectedRequestDoesNotDrainStalledBody(t *testing.T) {
	if defaultReadTimeout <= 0 {
		t.Fatalf("defaultReadTimeout = %v, want > 0", defaultReadTimeout)
	}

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

	conn, err := net.DialTimeout("tcp", listenAddr, 2*time.Second)
	if err != nil {
		t.Fatalf("DialTimeout() error = %v", err)
	}
	defer conn.Close()

	// Send unauthenticated PUT with Content-Length: 1 but withhold the body byte.
	reqRaw := "PUT /api/episodes/stalled HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1\r\n\r\n"
	if _, err := conn.Write([]byte(reqRaw)); err != nil {
		t.Fatalf("conn.Write() error = %v", err)
	}

	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("SetReadDeadline() error = %v", err)
	}
	dummyReq, _ := http.NewRequest(http.MethodPut, "http://localhost/api/episodes/stalled", nil)
	resp, err := http.ReadResponse(bufio.NewReader(conn), dummyReq)
	if err != nil {
		t.Fatalf("http.ReadResponse() error = %v", err)
	}
	respBody, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		t.Fatalf("read 401 response body error = %v", readErr)
	}
	if resp.Header.Get("Content-Length") == "" {
		t.Fatalf("expected Content-Length header on rejected 401 response")
	}
	if !strings.Contains(string(respBody), `"unauthorized"`) {
		t.Fatalf("401 body = %q, want unauthorized code", string(respBody))
	}

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	if !resp.Close {
		t.Fatal("expected Connection: close on rejected 401 response")
	}

	// Cancel context while the stalled TCP socket is still open; shutdown must not hang draining the body.
	cancel()
	select {
	case code := <-doneCh:
		if code != 0 {
			t.Fatalf("run() exit code = %d, want 0 (stderr=%s)", code, stderr.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server shutdown hung waiting on stalled request body")
	}
}
