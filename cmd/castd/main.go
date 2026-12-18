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
	"path/filepath"
	"syscall"
	"time"

	"github.com/9renpoto/castd/internal/api"
	"github.com/9renpoto/castd/internal/config"
	"github.com/9renpoto/castd/internal/storage"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

const defaultReadTimeout = 10 * time.Minute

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

	// Huma spools multipart uploads to os.TempDir(). Keep those files inside the
	// writable data directory so the container can keep a read-only root
	// filesystem.
	tmpDir := filepath.Join(cfg.DataDir, ".castd", "tmp")
	previousTmp, hadTmp := os.LookupEnv("TMPDIR")
	if err := os.Setenv("TMPDIR", tmpDir); err != nil {
		logger.Error("failed to configure temporary directory", slog.String("error", err.Error()))
		return 1
	}
	defer func() {
		if hadTmp {
			_ = os.Setenv("TMPDIR", previousTmp)
			return
		}
		_ = os.Unsetenv("TMPDIR")
	}()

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
