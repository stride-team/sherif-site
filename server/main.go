// Command sherif serves the prebuilt Astro site of "Шериф Плюс" and accepts
// quote requests into Postgres.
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
)

const (
	healthcheckTimeout = 3 * time.Second
	shutdownTimeout    = 10 * time.Second
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "GET http://127.0.0.1:$PORT/healthz and exit 0 on HTTP 200, 1 otherwise")
	flag.Parse()

	cfg := loadConfig(os.Getenv)
	if *healthcheck {
		os.Exit(runHealthcheck(cfg.Port, os.Stderr))
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, logger); err != nil {
		logger.Error("server stopped", "err", err.Error())
		stop()
		os.Exit(1)
	}
}

// runHealthcheck probes the local /healthz endpoint. It is used as the Docker
// HEALTHCHECK command in a distroless image, which has no shell or curl.
func runHealthcheck(port string, stderr io.Writer) int {
	if err := validatePort(port); err != nil {
		fmt.Fprintln(stderr, "healthcheck:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
	defer cancel()
	if err := checkHealth(ctx, "http://127.0.0.1:"+port+"/healthz"); err != nil {
		fmt.Fprintln(stderr, "healthcheck:", err)
		return 1
	}
	return 0
}

func checkHealth(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: healthcheckTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

// run validates the configuration, binds the port and serves until ctx is done.
func run(ctx context.Context, cfg Config, logger *slog.Logger) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		return err
	}
	return serve(ctx, cfg, logger, ln)
}

// serve runs the HTTP server on ln until ctx is cancelled, then shuts down
// gracefully within shutdownTimeout.
func serve(ctx context.Context, cfg Config, logger *slog.Logger, ln net.Listener) error {
	app := newApp(cfg, logger)
	app.logStartup()

	bgCtx, cancelBg := context.WithCancel(ctx)
	defer cancelBg()
	if cfg.DatabaseURL != "" {
		app.startDatabase(bgCtx, cfg.DatabaseURL)
	}

	srv := &http.Server{
		Handler:           app.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	logger.Info("listening", "addr", ln.Addr().String())

	var serveErr error
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	cancelBg()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && serveErr == nil {
		serveErr = fmt.Errorf("shutdown: %w", err)
	}
	app.Shutdown(shutdownCtx)
	logger.Info("stopped")
	return serveErr
}
