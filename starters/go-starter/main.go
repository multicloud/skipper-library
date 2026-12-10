// Command go-starter is a small HTTP API: a health check, root info and in-memory CRUD under /items.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	version := os.Getenv("APP_VERSION")
	if version == "" {
		version = "0.1.0"
	}
	// ":8000" listens on IPv4 and IPv6.
	srv := newServer(":8000", newHandler(version, newStore(maxItems)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("starting", "addr", srv.Addr, "version", version)
	select {
	case err := <-errc:
		slog.Error("server failed", "error", err)
		os.Exit(1)
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second) // longer than WriteTimeout
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			slog.Error("shutdown failed", "error", err)
			os.Exit(1)
		}
		slog.Info("shutdown complete")
	}
}

func newServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}
