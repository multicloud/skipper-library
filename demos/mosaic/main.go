// Command mosaic is one binary with three subcommands: web, renderer and pulse.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cmd := "web"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, cmd); err != nil {
		fmt.Fprintln(os.Stderr, "mosaic:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cmd string) error {
	switch cmd {
	case "web":
		p, err := paletteByName(os.Getenv("PALETTE"))
		if err != nil {
			return err
		}
		var src tileSource = newLocalRenderer()
		mode := "standalone"
		if raw := os.Getenv("RENDERER_URL"); raw != "" {
			base, err := validateRendererURL(raw)
			if err != nil {
				return err
			}
			src = newHTTPRenderer(base)
			mode = "renderer " + base
		}
		slog.Info("web starting", "palette", p.name, "version", version, "mode", mode)
		return serve(ctx, newServer(":8000", newWebHandler(p, src)))
	case "renderer":
		r := newLocalRenderer()
		slog.Info("renderer starting", "pod", r.pod)
		return serve(ctx, newServer(":8081", newRendererHandler(r)))
	case "pulse":
		base, err := validateRendererURL(os.Getenv("RENDERER_URL"))
		if err != nil {
			return err
		}
		slog.Info("pulse starting", "renderer", base)
		runPulse(ctx, newNoKeepAliveClient(), base, 5*time.Second, 30*time.Second)
		return nil
	default:
		return fmt.Errorf("unknown command %q: use web, renderer or pulse", cmd)
	}
}

func serve(ctx context.Context, srv *http.Server) error {
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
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
