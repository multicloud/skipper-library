package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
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
	logCooldown = time.Second // at most one renderer log call per tile per cooldown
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
	return fanOutSem(ctx, src, n, make(chan struct{}, maxConc), timeout)
}

// fanOutSem is fanOut with a caller-owned semaphore, so other paths can share the same bound.
func fanOutSem(ctx context.Context, src tileSource, n int, sem chan struct{}, timeout time.Duration) []result {
	out := make([]result, n)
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

// colourAssigner keeps a pod's palette index while the pod stays in the answers.
// A new pod takes the lowest free index. A pod that is gone frees its index.
type colourAssigner struct {
	mu sync.Mutex
	m  map[string]int
}

func newColourAssigner() *colourAssigner { return &colourAssigner{m: map[string]int{}} }

// assign returns the index per pod (-1 when the palette has no free colour left).
func (a *colourAssigner) assign(pods []string, size int) map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	live := make(map[string]bool, len(pods))
	for _, k := range pods {
		live[k] = true
	}
	used := make([]bool, size)
	for k, i := range a.m {
		if !live[k] {
			delete(a.m, k)
		} else if i >= 0 && i < size {
			used[i] = true
		}
	}
	for _, k := range pods { // pods are sorted: the first answer is deterministic
		if i, ok := a.m[k]; ok && i >= 0 {
			continue
		}
		a.m[k] = -1
		for i := 0; i < size; i++ {
			if !used[i] {
				used[i] = true
				a.m[k] = i
				break
			}
		}
	}
	out := make(map[string]int, len(pods))
	for _, k := range pods {
		out[k] = a.m[k]
	}
	return out
}

// assemble maps pods to colours with the sticky assigner.
func assemble(p palette, res []result, a *colourAssigner) *tilesResp {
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
	idx := a.assign(pods, len(p.colours))
	legend := make([]legendEntry, 0, len(pods))
	for _, k := range pods {
		c := p.colourFor(idx[k])
		legend = append(legend, legendEntry{Pod: k, Short: shortPod(k), Colour: c.BG, Text: c.FG})
	}
	tiles := make([]tileOut, len(res))
	for i, r := range res {
		if r.err != nil {
			tiles[i] = tileOut{ID: i, Colour: noAnswer.BG, Text: noAnswer.FG, Short: "?"}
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
	err  error
}

var errLoadFailed = errors.New("tile load failed")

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

// get returns the cached response. If the loader panics, the waiters and the caller get an error
// and the cache keeps its last value: a nil response is never stored.
func (c *tileCache) get() (val *tilesResp, err error) {
	c.mu.Lock()
	if c.val != nil && c.now().Sub(c.at) < c.ttl {
		v := c.val
		c.mu.Unlock()
		return v, nil
	}
	if c.fl != nil {
		f := c.fl
		c.mu.Unlock()
		<-f.done
		return f.val, f.err
	}
	f := &flight{done: make(chan struct{})}
	c.fl = f
	c.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			slog.Error("tile load panicked", "panic", fmt.Sprint(r))
			f.val, f.err = nil, errLoadFailed
			val, err = nil, errLoadFailed
		}
		c.mu.Lock()
		if f.err == nil && f.val != nil {
			c.val, c.at = f.val, c.now()
		}
		c.fl = nil
		c.mu.Unlock()
		close(f.done)
	}()
	f.val = c.load()
	return f.val, f.err
}

// cooldown lets one call per tile through per window.
type cooldown struct {
	mu   sync.Mutex
	d    time.Duration
	now  func() time.Time
	last map[int]time.Time
}

func newCooldown(d time.Duration, now func() time.Time) *cooldown {
	return &cooldown{d: d, now: now, last: map[int]time.Time{}}
}

func (c *cooldown) allow(id int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.now()
	if l, ok := c.last[id]; ok && t.Sub(l) < c.d {
		return false
	}
	c.last[id] = t
	return true
}

func tilesHandler(cache *tileCache) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		v, err := cache.get()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "tiles unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

var throttled = map[string]bool{"logged": false, "throttled": true}

func newWebHandler(p palette, src tileSource) http.Handler {
	cache := &tileCache{ttl: cacheTTL, now: time.Now}
	sem := make(chan struct{}, maxFanOut) // shared by the tile load and the log path
	colours := newColourAssigner()
	cache.load = func() *tilesResp {
		return assemble(p, fanOutSem(context.Background(), src, numTiles, sem, callTimeout), colours)
	}
	cool := newCooldown(logCooldown, time.Now)
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/api/tiles", tilesHandler(cache))
	mux.HandleFunc("/api/tiles/{id}/log", func(w http.ResponseWriter, req *http.Request) {
		id, ok := parseTileID(req.PathValue("id"))
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id must be 0 to 23"})
			return
		}
		if !cool.allow(id) {
			writeJSON(w, http.StatusOK, throttled)
			return
		}
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		default: // renderer calls are at the bound: skip this one
			writeJSON(w, http.StatusOK, throttled)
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
