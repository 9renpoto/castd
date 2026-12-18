package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleSwagYAML = `components:
  schemas:
    api.HealthResponse:
      properties:
        status:
          type: string
      type: object
externalDocs:
  description: ""
  url: ""
info:
  title: castd Management API
  version: 1.0.0
openapi: 3.1.0
paths:
  /api/episodes/{id}:
    delete:
      operationId: deleteEpisode
      parameters:
      - description: Episode ID
        example: ep-2026-12-15
        in: path
        name: id
        required: true
        schema:
          maxLength: 128
          minLength: 1
          type: string
    get:
      operationId: getEpisode
      parameters:
      - description: Episode ID
        example: ep-2026-12-15
        in: path
        name: id
        required: true
        schema:
          maxLength: 128
          minLength: 1
          type: string
    put:
      operationId: putEpisode
      parameters:
      - description: Episode ID
        example: ep-2026-12-15
        in: path
        name: id
        required: true
        schema:
          maxLength: 128
          minLength: 1
          type: string
      requestBody:
        content:
          multipart/form-data:
            schema:
              properties:
                audio:
                  format: binary
                  type: string
                link:
                  description: Optional external http(s) link
                  example: https://example.com/notes/1
                  format: uri
                  maxLength: 2048
                  type: string
                title:
                  type: string
        description: MP3 audio file
  /healthz:
    get:
      operationId: getHealth
      responses:
        "200":
          description: OK
      summary: Report daemon health
      tags:
      - Health
`

func TestPostProcess(t *testing.T) {
	t.Parallel()

	gotBytes, err := postProcess([]byte(sampleSwagYAML))
	if err != nil {
		t.Fatalf("postProcess() error = %v", err)
	}
	got := string(gotBytes)

	if strings.Contains(got, "externalDocs:") {
		t.Error("expected empty externalDocs block to be removed")
	}
	if !strings.Contains(got, "      summary: Report daemon health\n      security: []\n") {
		t.Errorf("expected /healthz get to have security: [], got:\n%s", got)
	}
	if count := strings.Count(got, "          pattern: '^(?!.*\\.\\.)[A-Za-z0-9][A-Za-z0-9._-]{0,127}$'\n"); count != 3 {
		t.Errorf("expected id pattern in 3 operations, got %d:\n%s", count, got)
	}
	if !strings.Contains(got, "                  maxLength: 2048\n                  pattern: ^https?://\n                  type: string\n") {
		t.Errorf("expected link pattern in put requestBody, got:\n%s", got)
	}
	if !strings.Contains(got, "      requestBody:\n        required: true\n        content:\n") {
		t.Errorf("expected required: true on put requestBody, got:\n%s", got)
	}

	second, err := postProcess([]byte(sampleSwagYAML))
	if err != nil {
		t.Fatalf("second postProcess() error = %v", err)
	}
	if !bytes.Equal(gotBytes, second) {
		t.Fatal("postProcess() is not deterministic")
	}
}

func TestPostProcessMissingAnchors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		replace string
		with    string
	}{
		{
			name:    "missing empty externalDocs",
			replace: "externalDocs:\n  description: \"\"\n  url: \"\"\n",
			with:    "",
		},
		{
			name:    "missing id path schema anchor",
			replace: "        schema:\n          maxLength: 128\n          minLength: 1\n          type: string\n",
			with:    "        schema:\n          type: string\n",
		},
		{
			name:    "missing link maxLength anchor",
			replace: "                  format: uri\n                  maxLength: 2048\n                  type: string\n",
			with:    "                  format: uri\n                  type: string\n",
		},
		{
			name:    "missing requestBody anchor",
			replace: "      requestBody:\n        content:\n",
			with:    "      body:\n        content:\n",
		},
		{
			name:    "missing healthz anchor",
			replace: "  /healthz:\n    get:\n",
			with:    "  /readyz:\n    get:\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			input := strings.ReplaceAll(sampleSwagYAML, tc.replace, tc.with)
			if input == sampleSwagYAML {
				t.Fatalf("test setup did not modify sampleSwagYAML")
			}
			if _, err := postProcess([]byte(input)); err == nil {
				t.Fatalf("postProcess() expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestFindRepoRoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/test\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(go.mod) error = %v", err)
	}
	nested := filepath.Join(root, "cmd", "openapi")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	got, err := findRepoRoot(nested)
	if err != nil {
		t.Fatalf("findRepoRoot(%q) error = %v", nested, err)
	}
	if got != root {
		t.Fatalf("findRepoRoot(%q) = %q, want %q", nested, got, root)
	}

	noMod := t.TempDir()
	if _, err := findRepoRoot(noMod); err == nil {
		t.Fatalf("findRepoRoot(%q) expected error when go.mod is absent", noMod)
	}
}
