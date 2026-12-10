// Command lookout is one binary with two subcommands: web and prober.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const version = "0.1.0"

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cmd := "web"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, cmd); err != nil {
		fmt.Fprintln(os.Stderr, "lookout:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cmd string) error {
	switch cmd {
	case "web":
		if raw := os.Getenv("PROBER_URL"); raw != "" {
			base, err := validateProberURL(raw)
			if err != nil {
				return err
			}
			slog.Info("web starting", "version", version, "mode", "prober "+base)
			return serve(ctx, newServer(":8000", newWebHandler(newRemoteSource(base))), nil)
		}
		p, err := proberFromEnv()
		if err != nil {
			return err
		}
		slog.Info("web starting", "version", version, "mode", "standalone", "urls", len(p.targets))
		return serve(ctx, newServer(":8000", newWebHandler(p)), p.run)
	case "prober":
		p, err := proberFromEnv()
		if err != nil {
			return err
		}
		slog.Info("prober starting", "version", version, "urls", len(p.targets))
		return serve(ctx, newServer(":8081", newProberHandler(p)), p.run)
	default:
		return fmt.Errorf("unknown command %q: use web or prober", cmd)
	}
}

func proberFromEnv() (*prober, error) {
	targets, err := parseTargets(os.Getenv("PROBE_URLS"))
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		slog.Warn("PROBE_URLS is empty: nothing to probe")
	}
	return newProber(targets, probeInterval, probeTimeout, probeConcurrency), nil
}

// serve listens first and then starts the background job, so a probe of the own port finds it open.
func serve(ctx context.Context, srv *http.Server, job func(context.Context)) error {
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	if job != nil {
		go job(ctx)
	}
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		slog.Info("shutdown complete")
		return nil
	}
}
