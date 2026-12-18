package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/9renpoto/castd/internal/api"
	"github.com/9renpoto/castd/internal/config"
)

func main() {
	output := flag.String("o", "", "write the document to this file instead of stdout")
	flag.Parse()

	cfg := config.Config{MaxUploadBytes: config.DefaultMaxUploadBytes}
	doc, err := api.Document(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *output == "" {
		os.Stdout.Write(doc)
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
