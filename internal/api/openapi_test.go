package api

import (
	"strings"
	"testing"

	"github.com/9renpoto/castd/internal/config"
)

func TestDocumentIncludesPhase1Contract(t *testing.T) {
	t.Parallel()

	doc, err := Document(config.Config{MaxUploadBytes: config.DefaultMaxUploadBytes})
	if err != nil {
		t.Fatalf("Document() error = %v", err)
	}
	text := string(doc)
	for _, want := range []string{
		"openapi: 3.1.0",
		"/api/episodes",
		"/api/episodes/{id}",
		"bearerAuth",
		`"201":`,
		"HealthResponse",
		"multipart/form-data",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("generated document does not contain %q", want)
		}
	}
}
