package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

//go:embed index.html
var indexHTML []byte

const (
	proberTimeout = 3 * time.Second
	proberCache   = time.Second
	maxStatusSize = 256 << 10
)

// statusSource is the local prober (standalone mode) or the prober service.
type statusSource interface {
	status(ctx context.Context) (statusResp, error)
}

// remoteSource reads the prober service. It keeps the answer (or the error) for 1 s,
// so public requests cause at most one prober call per second.
type remoteSource struct {
	base   string
	client *http.Client

	mu  sync.Mutex
	at  time.Time
	val statusResp
	err error
}

func newRemoteSource(base string) *remoteSource {
	return &remoteSource{base: base, client: &http.Client{
		Timeout:       proberTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (r *remoteSource) status(context.Context) (statusResp, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.at.IsZero() && time.Since(r.at) < proberCache {
		return r.val, r.err
	}
	// Not the request context: the answer is shared with the other callers.
	r.val, r.err = r.fetch(context.Background())
	r.at = time.Now()
	if r.err != nil {
		slog.Warn("prober call failed", "error", r.err.Error())
	}
	return r.val, r.err
}

func (r *remoteSource) fetch(ctx context.Context) (statusResp, error) {
	var s statusResp
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/status", nil)
	if err != nil {
		return s, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return s, fmt.Errorf("prober answered %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxStatusSize)).Decode(&s); err != nil {
		return statusResp{}, err
	}
	return s, nil
}

func statusHandler(src statusSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := src.status(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "prober unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, s)
	}
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func newWebHandler(src statusSource) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/healthz", healthz)
	mux.HandleFunc("/api/status", statusHandler(src))
	return harden(onlyGet(mux))
}

func newProberHandler(p *prober) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthz)
	mux.HandleFunc("/status", statusHandler(p))
	return harden(onlyGet(mux))
}
