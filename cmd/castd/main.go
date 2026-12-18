package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/9renpoto/castd/internal/api"
	"github.com/9renpoto/castd/internal/config"
	"github.com/9renpoto/castd/internal/storage"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

const defaultReadTimeout = 10 * time.Minute

// @title castd Management API
// @version 1.0.0
// @description Management API for castd, a headless daemon that publishes a private podcast RSS feed from uploaded MP3 files.
// @description
// @description The API only accepts and returns metadata; media delivery, TLS, HTTP Basic authentication, and Byte-Range responses belong to a separate read-only static web server that mounts CASTD_DATA_DIR (ADR 0003).
// @description
// @description All /api/ endpoints require a Bearer token configured through CASTD_API_TOKEN or CASTD_API_TOKEN_FILE. Error responses produced by handlers use the envelope {"error":{"code":"...","message":"..."}}. Requests that do not match a registered route or method fall through to Go's http.ServeMux plain-text 404/405 responses.
// @license.name MIT
// @license.url https://opensource.org/licenses/MIT
// @servers.url {scheme}://{host}
// @servers.description A running castd daemon.
// @servers.variables.enum scheme http
// @servers.variables.enum scheme https
// @servers.variables.default scheme http
// @servers.variables.default host 127.0.0.1:8080
// @tag.name Health
// @tag.description Unauthenticated liveness and readiness checks.
// @tag.name Episodes
// @tag.description Management operations for podcast episodes.
// @securityDefinitions.bearerauth BearerAuth
// @description Bearer token configured through CASTD_API_TOKEN or CASTD_API_TOKEN_FILE, sent as Authorization: Bearer <token>.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runWithReady(ctx, args, stdout, stderr, nil)
}

func runWithReady(ctx context.Context, args []string, stdout, stderr io.Writer, onReady func(string)) int {
	fs := flag.NewFlagSet("castd", flag.ContinueOnError)
	fs.SetOutput(stderr)
	showVersion := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	if *showVersion {
		_, _ = fmt.Fprintf(stdout, "castd %s\n", version)
		return 0
	}

	logger := slog.New(slog.NewJSONHandler(stderr, nil))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", slog.String("error", err.Error()))
		return 1
	}

	store, err := storage.Open(cfg)
	if err != nil {
		logger.Error("failed to initialize storage", slog.String("error", err.Error()))
		return 1
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		logger.Error("failed to bind listener", slog.String("listen_addr", cfg.ListenAddr), slog.String("error", err.Error()))
		return 1
	}

	srv := &http.Server{
		Handler:           api.NewHandler(cfg, store, logger),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       defaultReadTimeout,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	logger.Info("castd listening", slog.String("addr", ln.Addr().String()), slog.String("data_dir", cfg.DataDir))
	if onReady != nil {
		onReady(ln.Addr().String())
	}

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server exited with error", slog.String("error", err.Error()))
			return 1
		}
		return 0
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", slog.String("error", err.Error()))
			return 1
		}
		if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server exited with error", slog.String("error", err.Error()))
			return 1
		}
		logger.Info("shutdown complete")
		return 0
	}
}
