package main

import (
	"context"
	_ "embed"
	"net/http"
	"sort"
	"sync"
	"time"
)

//go:embed index.html
var indexHTML []byte

const (
	version     = "0.1.0"
	maxFanOut   = 8
	callTimeout = 2 * time.Second
	cacheTTL    = time.Second
)

type tileOut struct {
	ID      int    `json:"id"`
	OK      bool   `json:"ok"`
	Pod     string `json:"pod"`
	Short   string `json:"short"`
	Beats   int64  `json:"beats"`
	DrawnAt string `json:"drawn_at"`
	Colour  string `json:"colour"`
	Text    string `json:"text"`
}

type legendEntry struct {
	Pod    string `json:"pod"`
	Short  string `json:"short"`
	Colour string `json:"colour"`
	Text   string `json:"text"`
}

type tilesResp struct {
	Palette string        `json:"palette"`
	Version string        `json:"version"`
	Pods    []string      `json:"pods"`
	Legend  []legendEntry `json:"legend"`
	Tiles   []tileOut     `json:"tiles"`
}

type result struct {
	d   tileData
	err error
}

// fanOut asks src for tiles 0..n-1. At most maxConc calls run at once; each has its own timeout.
func fanOut(ctx context.Context, src tileSource, n, maxConc int, timeout time.Duration) []result {
	out := make([]result, n)
	sem := make(chan struct{}, maxConc)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			d, err := src.Tile(cctx, i, false)
			out[i] = result{d: d, err: err}
		}(i)
	}
	wg.Wait()
	return out
}

func shortPod(p string) string {
	if len(p) <= 5 {
		return p
	}
	return p[len(p)-5:]
}

// assemble maps pods to colours by index in the sorted pod list.
func assemble(p palette, res []result) *tilesResp {
	set := map[string]bool{}
	for _, r := range res {
		if r.err == nil {
			set[r.d.Pod] = true
		}
	}
	pods := make([]string, 0, len(set))
	for k := range set {
		pods = append(pods, k)
	}
	sort.Strings(pods)
	idx := make(map[string]int, len(pods))
	legend := make([]legendEntry, 0, len(pods))
	for i, k := range pods {
		idx[k] = i
		c := p.colourFor(i)
		legend = append(legend, legendEntry{Pod: k, Short: shortPod(k), Colour: c.BG, Text: c.FG})
	}
	tiles := make([]tileOut, len(res))
	for i, r := range res {
		if r.err != nil {
			tiles[i] = tileOut{ID: i, Colour: fallback.BG, Text: fallback.FG, Short: "?"}
			continue
		}
		c := p.colourFor(idx[r.d.Pod])
		tiles[i] = tileOut{ID: i, OK: true, Pod: r.d.Pod, Short: shortPod(r.d.Pod), Beats: r.d.Beats,
			DrawnAt: r.d.DrawnAt, Colour: c.BG, Text: c.FG}
	}
	return &tilesResp{Palette: p.name, Version: version, Pods: pods, Legend: legend, Tiles: tiles}
}

type flight struct {
	done chan struct{}
	val  *tilesResp
}

// tileCache keeps the assembled response for ttl and joins concurrent loads (single-flight).
type tileCache struct {
	mu   sync.Mutex
	ttl  time.Duration
	now  func() time.Time
	load func() *tilesResp
	at   time.Time
	val  *tilesResp
	fl   *flight
}

func (c *tileCache) get() *tilesResp {
	c.mu.Lock()
	if c.val != nil && c.now().Sub(c.at) < c.ttl {
		v := c.val
		c.mu.Unlock()
		return v
	}
	if c.fl != nil {
		f := c.fl
		c.mu.Unlock()
		<-f.done
		return f.val
	}
	f := &flight{done: make(chan struct{})}
	c.fl = f
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		c.val, c.at, c.fl = f.val, c.now(), nil
		c.mu.Unlock()
		close(f.done)
	}()
	f.val = c.load()
	return f.val
}

func newWebHandler(p palette, src tileSource) http.Handler {
	cache := &tileCache{ttl: cacheTTL, now: time.Now}
	cache.load = func() *tilesResp {
		return assemble(p, fanOut(context.Background(), src, numTiles, maxFanOut, callTimeout))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/api/tiles", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, cache.get())
	})
	mux.HandleFunc("/api/tiles/{id}/log", func(w http.ResponseWriter, req *http.Request) {
		id, ok := parseTileID(req.PathValue("id"))
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id must be 0 to 23"})
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), callTimeout)
		defer cancel()
		if _, err := src.Tile(ctx, id, true); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]bool{"logged": false})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"logged": true})
	})
	return harden(onlyGet(mux))
}
