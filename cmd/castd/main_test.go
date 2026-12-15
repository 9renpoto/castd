package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunVersionFlag(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"-version"}, {"--version"}} {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("run(%v) exit code = %d, want 0 (stderr=%q)", args, code, stderr.String())
		}
		if got, want := stdout.String(), "castd dev\n"; got != want {
			t.Fatalf("run(%v) stdout = %q, want %q", args, got, want)
		}
		if stderr.Len() != 0 {
			t.Fatalf("run(%v) unexpected stderr = %q", args, stderr.String())
		}
	}
}

func TestRunUnknownFlag(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := run([]string{"--unknown"}, &stdout, &stderr)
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

func TestRunUnimplementedServer(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := run(nil, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("run(nil) exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "not yet implemented") {
		t.Fatalf("stderr = %q, want message containing %q", stderr.String(), "not yet implemented")
	}
}
