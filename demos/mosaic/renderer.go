package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

const (
	gridCols = 6
	gridRows = 4
	numTiles = gridCols * gridRows
)

// tileData is what a renderer returns for one tile.
type tileData struct {
	ID      int    `json:"id"`
	Pod     string `json:"pod"`
	Beats   int64  `json:"beats"`
	DrawnAt string `json:"drawn_at"`
}

// tileSource draws a tile. The renderer pod and the standalone mode implement it.
type tileSource interface {
	Tile(ctx context.Context, id int, logIt bool) (tileData, error)
}

// localRenderer is the renderer logic: a pod name and a beat counter.
type localRenderer struct {
	pod   string
	beats atomic.Int64
	now   func() time.Time
}

func newLocalRenderer() *localRenderer {
	h, err := os.Hostname()
	if err != nil || h == "" {
		h = "unknown"
	}
	return &localRenderer{pod: h, now: time.Now}
}

func (r *localRenderer) Tile(_ context.Context, id int, logIt bool) (tileData, error) {
	if id < 0 || id >= numTiles {
		return tileData{}, fmt.Errorf("tile id %d out of range", id)
	}
	if logIt {
		slog.Info("tile logged", "tile", id, "pod", r.pod)
	}
	return tileData{ID: id, Pod: r.pod, Beats: r.beats.Load(), DrawnAt: r.now().UTC().Format(time.RFC3339)}, nil
}

// parseTileID accepts the decimal digits of 0..23 and nothing else.
func parseTileID(s string) (int, bool) {
	if len(s) == 0 || len(s) > 2 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n >= numTiles {
		return 0, false
	}
	return n, true
}

func newRendererHandler(r *localRenderer) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, req *http.Request) {
		if !methodIs(w, req, http.MethodGet) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/tile", func(w http.ResponseWriter, req *http.Request) {
		if !methodIs(w, req, http.MethodGet) {
			return
		}
		id, ok := parseTileID(req.URL.Query().Get("id"))
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id must be 0 to 23"})
			return
		}
		d, err := r.Tile(req.Context(), id, req.URL.Query().Get("log") == "1")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "render failed"})
			return
		}
		writeJSON(w, http.StatusOK, d)
	})
	mux.HandleFunc("/beat", func(w http.ResponseWriter, req *http.Request) {
		if !methodIs(w, req, http.MethodPost) {
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 1024))
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body too large"})
			return
		}
		if len(body) != 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must be empty"})
			return
		}
		n := r.beats.Add(1)
		writeJSON(w, http.StatusOK, map[string]any{"pod": r.pod, "beats": n})
	})
	return harden(mux)
}

// httpRenderer calls the renderer service. Every call opens a new TCP connection,
// so the cluster IP spreads the calls over all pods.
type httpRenderer struct {
	base   string
	client *http.Client
}

func newHTTPRenderer(base string) *httpRenderer {
	return &httpRenderer{base: base, client: newNoKeepAliveClient()}
}

func newNoKeepAliveClient() *http.Client {
	tr := &http.Transport{DisableKeepAlives: true, MaxIdleConns: 0, ResponseHeaderTimeout: 2 * time.Second}
	return &http.Client{Transport: tr}
}

func (h *httpRenderer) Tile(ctx context.Context, id int, logIt bool) (tileData, error) {
	q := url.Values{"id": {strconv.Itoa(id)}}
	if logIt {
		q.Set("log", "1")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.base+"/tile?"+q.Encode(), nil)
	if err != nil {
		return tileData{}, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return tileData{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return tileData{}, fmt.Errorf("renderer answered %d", resp.StatusCode)
	}
	var d tileData
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&d); err != nil {
		return tileData{}, err
	}
	if d.ID != id || d.Pod == "" {
		return tileData{}, fmt.Errorf("renderer answered a wrong tile")
	}
	return d, nil
}

// validateRendererURL accepts http://host:port with no path, query, fragment or user.
func validateRendererURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("RENDERER_URL: %w", err)
	}
	if u.Scheme != "http" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" ||
		u.Fragment != "" || u.User != nil || u.Opaque != "" || u.ForceQuery {
		return "", fmt.Errorf("RENDERER_URL must look like http://host:port with no path")
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil || p < 1 || p > 65535 {
		return "", fmt.Errorf("RENDERER_URL must include a port from 1 to 65535")
	}
	return "http://" + u.Host, nil
}
