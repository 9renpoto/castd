package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const swagTool = "github.com/swaggo/swag/v2/cmd/swag@v2.0.0-rc6"

func main() {
	output := flag.String("o", "", "write the document to this file instead of stdout")
	flag.Parse()

	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	root, err := findRepoRoot(wd)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	tmpDir, err := os.MkdirTemp("", "castd-openapi-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)

	cmd := exec.Command(
		"go", "run", swagTool,
		"init", "--v3.1", "--quiet",
		"-d", "cmd/castd,internal/api",
		"-g", "main.go",
		"--outputTypes", "yaml",
		"-o", tmpDir,
	)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "swag init failed: %v\n%s", err, stderr.String())
		os.Exit(1)
	}

	raw, err := os.ReadFile(filepath.Join(tmpDir, "swagger.yaml"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	doc, err := postProcess(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if *output == "" {
		_, _ = os.Stdout.Write(doc)
		return
	}
	if err := os.MkdirAll(filepath.Dir(*output), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*output, doc, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func findRepoRoot(start string) (string, error) {
	dir := filepath.Clean(start)
	for {
		info, err := os.Stat(filepath.Join(dir, "go.mod"))
		if err == nil && !info.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found walking up from %s", start)
		}
		dir = parent
	}
}

// postProcess compensates for swag v2.0.0-rc6 OpenAPI 3.1 gaps:
// 1. Removes the empty externalDocs block emitted when no externalDocs are set.
// 2. Injects the ECMA-262 '..' lookahead pattern onto all 3 {id} path schemas.
// 3. Injects the ^https?:// pattern onto the PUT link form field.
// 4. Marks the PUT multipart requestBody as required: true.
// 5. Explicitly sets security: [] on GET /healthz for Redocly security-defined.
func postProcess(raw []byte) ([]byte, error) {
	s := string(raw)

	const emptyExternalDocs = "externalDocs:\n  description: \"\"\n  url: \"\"\n"
	if !strings.Contains(s, emptyExternalDocs) {
		return nil, fmt.Errorf("postProcess: expected empty externalDocs block not found")
	}
	s = strings.Replace(s, emptyExternalDocs, "", 1)

	const idSchema = "        schema:\n          maxLength: 128\n          minLength: 1\n          type: string\n"
	const idSchemaWithPattern = "        schema:\n          maxLength: 128\n          minLength: 1\n          pattern: '^(?!.*\\.\\.)[A-Za-z0-9][A-Za-z0-9._-]{0,127}$'\n          type: string\n"
	if count := strings.Count(s, idSchema); count != 3 {
		return nil, fmt.Errorf("postProcess: expected 3 {id} path schemas, found %d", count)
	}
	s = strings.ReplaceAll(s, idSchema, idSchemaWithPattern)

	const linkProp = "                  format: uri\n                  maxLength: 2048\n                  type: string\n"
	const linkPropWithPattern = "                  format: uri\n                  maxLength: 2048\n                  pattern: ^https?://\n                  type: string\n"
	if count := strings.Count(s, linkProp); count != 1 {
		return nil, fmt.Errorf("postProcess: expected 1 link property schema, found %d", count)
	}
	s = strings.Replace(s, linkProp, linkPropWithPattern, 1)

	const reqBody = "      requestBody:\n        content:\n"
	const reqBodyRequired = "      requestBody:\n        required: true\n        content:\n"
	if count := strings.Count(s, reqBody); count != 1 {
		return nil, fmt.Errorf("postProcess: expected 1 requestBody block, found %d", count)
	}
	s = strings.Replace(s, reqBody, reqBodyRequired, 1)

	const healthzHeader = "  /healthz:\n    get:\n"
	healthzIdx := strings.Index(s, healthzHeader)
	if healthzIdx < 0 {
		return nil, fmt.Errorf("postProcess: expected /healthz get operation not found")
	}
	const healthzSummary = "      summary: Report daemon health\n"
	summaryRelIdx := strings.Index(s[healthzIdx:], healthzSummary)
	if summaryRelIdx < 0 {
		return nil, fmt.Errorf("postProcess: expected /healthz summary anchor not found")
	}
	insertPos := healthzIdx + summaryRelIdx + len(healthzSummary)
	s = s[:insertPos] + "      security: []\n" + s[insertPos:]

	return []byte(s), nil
}
