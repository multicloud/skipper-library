package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func init() { slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil))) }

// fakeSource answers with a pod chosen by tile id and records calls and concurrency.
type fakeSource struct {
	pods     func(id int) string
	delay    time.Duration
	calls    atomic.Int64
	cur, max atomic.Int64
	logged   atomic.Int64
	fail     func(id int) bool
}

func (f *fakeSource) Tile(ctx context.Context, id int, logIt bool) (tileData, error) {
	f.calls.Add(1)
	n := f.cur.Add(1)
	defer f.cur.Add(-1)
	for {
		m := f.max.Load()
		if n <= m || f.max.CompareAndSwap(m, n) {
			break
		}
	}
	if logIt {
		f.logged.Add(1)
	}
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return tileData{}, ctx.Err()
		}
	}
	if f.fail != nil && f.fail(id) {
		return tileData{}, errors.New("boom")
	}
	pod := "pod-b"
	if f.pods != nil {
		pod = f.pods(id)
	}
	return tileData{ID: id, Pod: pod, Beats: int64(id)}, nil
}

func TestPaletteSelection(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "ocean", false},
		{"ocean", "ocean", false},
		{"sunset", "sunset", false},
		{"Sunset", "", true},
		{"neon", "", true},
	}
	for _, tc := range tests {
		p, err := paletteByName(tc.in)
		if (err != nil) != tc.wantErr || (err == nil && p.name != tc.want) {
			t.Errorf("paletteByName(%q) = %q, %v", tc.in, p.name, err)
		}
	}
}

func TestRunFailsClosedOnUnknownPalette(t *testing.T) {
	t.Setenv("PALETTE", "neon")
	err := run(context.Background(), "web")
	if err == nil || !strings.Contains(err.Error(), "unknown PALETTE") {
		t.Fatalf("want unknown PALETTE error, got %v", err)
	}
	if err := run(context.Background(), "bogus"); err == nil {
		t.Fatal("unknown command must fail")
	}
}

func lum(hex string) float64 {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	ch := func(x uint64) float64 {
		c := float64(x) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(v>>16&255) + 0.7152*ch(v>>8&255) + 0.0722*ch(v&255)
}

func ratio(a, b string) float64 {
	x, y := lum(a), lum(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

func TestPaletteContrastAndCharacter(t *testing.T) {
	for name, p := range palettes {
		if len(p.colours) < 2 {
			t.Errorf("%s: need 2 colours", name)
		}
		all := append(append([]colour{}, p.colours...), fallback, noAnswer)
		for i, c := range all {
			if r := ratio(c.BG, c.FG); r < 4.5 {
				t.Errorf("%s colour %d: text contrast %.2f < 4.5", name, i, r)
			}
		}
		if r := ratio(p.colours[0].BG, p.colours[1].BG); r < 1.8 {
			t.Errorf("%s: first two colours too close, ratio %.2f", name, r)
		}
		if len(p.colours) < 3 {
			t.Errorf("%s: need 3 colours for a rolling-update surge", name)
		}
		for i := range p.colours {
			if p.colours[i].BG == fallback.BG || p.colours[i].BG == noAnswer.BG {
				t.Errorf("%s colour %d equals the fallback or no-answer colour", name, i)
			}
			for j := i + 1; j < len(p.colours); j++ {
				if p.colours[i].BG == p.colours[j].BG {
					t.Errorf("%s: colours %d and %d are equal", name, i, j)
				}
			}
		}
		if fallback.BG == noAnswer.BG {
			t.Error("fallback must differ from the no-answer colour")
		}
	}
	// ocean is cool (blue above red), sunset is warm (red above blue)
	rb := func(h string) (int64, int64) {
		v, _ := strconv.ParseInt(h[1:], 16, 32)
		return v >> 16 & 255, v & 255
	}
	for _, c := range palettes["ocean"].colours {
		if r, b := rb(c.BG); b <= r {
			t.Errorf("ocean %s is not cool", c.BG)
		}
	}
	for _, c := range palettes["sunset"].colours {
		if r, b := rb(c.BG); r <= b {
			t.Errorf("sunset %s is not warm", c.BG)
		}
	}
	for i := range palettes["ocean"].colours {
		if palettes["ocean"].colours[i].BG == palettes["sunset"].colours[i].BG {
			t.Error("palettes share a colour")
		}
	}
}

func TestColourForFallback(t *testing.T) {
	p := palettes["ocean"]
	for _, i := range []int{-1, 4, 5, 99} {
		if p.colourFor(i) != fallback {
			t.Errorf("index %d must use the fallback", i)
		}
	}
	if p.colourFor(0) == p.colourFor(1) {
		t.Error("index 0 and 1 must differ")
	}
}

func TestPodColourBySortedOrder(t *testing.T) {
	// the same set of pods in any arrival order gives the same colours
	mk := func(order []string) *tilesResp {
		res := make([]result, 0, len(order))
		for i, p := range order {
			res = append(res, result{d: tileData{ID: i, Pod: p}})
		}
		return assemble(palettes["ocean"], res, newColourAssigner())
	}
	a := mk([]string{"r-zzz", "r-aaa", "r-zzz", "r-aaa"})
	b := mk([]string{"r-aaa", "r-zzz", "r-aaa", "r-zzz"})
	col := func(r *tilesResp, pod string) string {
		for _, l := range r.Legend {
			if l.Pod == pod {
				return l.Colour
			}
		}
		return ""
	}
	if col(a, "r-aaa") != palettes["ocean"].colours[0].BG || col(a, "r-zzz") != palettes["ocean"].colours[1].BG {
		t.Errorf("wrong colours: %+v", a.Legend)
	}
	if col(a, "r-aaa") != col(b, "r-aaa") || col(a, "r-zzz") != col(b, "r-zzz") {
		t.Error("colour depends on arrival order")
	}
	if strings.Join(a.Pods, ",") != "r-aaa,r-zzz" {
		t.Errorf("pods not sorted unique: %v", a.Pods)
	}
	// a third pod gets its own colour, not the fallback and not the no-answer colour
	c := assemble(palettes["ocean"], []result{{d: tileData{Pod: "a"}}, {d: tileData{Pod: "b"}}, {d: tileData{Pod: "c"}}}, newColourAssigner())
	if c.Tiles[2].Colour == fallback.BG || c.Tiles[2].Colour == noAnswer.BG {
		t.Errorf("third pod colour %s, want a palette colour", c.Tiles[2].Colour)
	}
	// a pod beyond the palette gets the fallback
	var many []result
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		many = append(many, result{d: tileData{Pod: n}})
	}
	if m := assemble(palettes["ocean"], many, newColourAssigner()); m.Tiles[4].Colour != fallback.BG {
		t.Errorf("fifth pod colour %s, want fallback", m.Tiles[4].Colour)
	}
	// the same pod changes colour when the palette changes
	d := assemble(palettes["sunset"], []result{{d: tileData{Pod: "a"}}}, newColourAssigner())
	e := assemble(palettes["ocean"], []result{{d: tileData{Pod: "a"}}}, newColourAssigner())
	if d.Tiles[0].Colour == e.Tiles[0].Colour {
		t.Error("palette change must change the colour")
	}
}

func TestParseTileID(t *testing.T) {
	tests := []struct {
		in   string
		want int
		ok   bool
	}{
		{"0", 0, true}, {"7", 7, true}, {"23", 23, true},
		{"24", 0, false}, {"99", 0, false}, {"100", 0, false}, {"-1", 0, false}, {"+1", 0, false},
		{"", 0, false}, {"07", 0, false}, {"1a", 0, false}, {"1.0", 0, false}, {" 1", 0, false},
	}
	for _, tc := range tests {
		got, ok := parseTileID(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("parseTileID(%q) = %d, %v", tc.in, got, ok)
		}
	}
}

func TestCacheSingleFlightAndTTL(t *testing.T) {
	src := &fakeSource{delay: 50 * time.Millisecond}
	h := newWebHandler(palettes["ocean"], src)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tiles", nil))
			if rec.Code != 200 {
				t.Errorf("status %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	if got := src.calls.Load(); got != numTiles {
		t.Fatalf("40 concurrent requests made %d renderer calls, want %d (one fan-out)", got, numTiles)
	}
	// within the TTL: no new fan-out
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tiles", nil))
	if got := src.calls.Load(); got != numTiles {
		t.Fatalf("cached request made calls: %d", got)
	}
}

func TestCacheExpires(t *testing.T) {
	var loads atomic.Int64
	now := time.Unix(1000, 0)
	var mu sync.Mutex
	c := &tileCache{ttl: time.Second, now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		load: func() *tilesResp { loads.Add(1); return &tilesResp{} }}
	c.get()
	c.get()
	if loads.Load() != 1 {
		t.Fatalf("loads=%d, want 1", loads.Load())
	}
	mu.Lock()
	now = now.Add(1100 * time.Millisecond)
	mu.Unlock()
	c.get()
	if loads.Load() != 2 {
		t.Fatalf("loads=%d after expiry, want 2", loads.Load())
	}
}

func TestFanOutConcurrencyBound(t *testing.T) {
	src := &fakeSource{delay: 20 * time.Millisecond}
	res := fanOut(context.Background(), src, numTiles, 8, time.Second)
	if len(res) != numTiles {
		t.Fatalf("len %d", len(res))
	}
	if m := src.max.Load(); m > 8 || m < 2 {
		t.Fatalf("max concurrency %d, want 2..8", m)
	}
	for i, r := range res {
		if r.err != nil || r.d.ID != i {
			t.Fatalf("tile %d: %+v", i, r)
		}
	}
}

func TestFanOutPerCallTimeout(t *testing.T) {
	src := &fakeSource{delay: 5 * time.Second}
	start := time.Now()
	res := fanOut(context.Background(), src, 8, 8, 100*time.Millisecond)
	if time.Since(start) > 2*time.Second {
		t.Fatalf("fan-out took %v", time.Since(start))
	}
	for _, r := range res {
		if r.err == nil {
			t.Fatal("slow call must fail")
		}
	}
	out := assemble(palettes["ocean"], res, newColourAssigner())
	if len(out.Pods) != 0 || out.Tiles[0].OK || out.Tiles[0].Colour != noAnswer.BG {
		t.Errorf("failed tiles must be marked: %+v", out.Tiles[0])
	}
}

func TestHTTPRendererTimeoutAndOneConnectionPerCall(t *testing.T) {
	var conns atomic.Int64
	slow := atomic.Bool{}
	rend := newLocalRenderer()
	inner := newRendererHandler(rend)
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow.Load() {
			time.Sleep(500 * time.Millisecond)
		}
		inner.ServeHTTP(w, r)
	}))
	ts.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	ts.Start()
	defer ts.Close()
	base, err := validateRendererURL(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	h := newHTTPRenderer(base)
	for i := 0; i < 5; i++ {
		d, err := h.Tile(context.Background(), i, false)
		if err != nil || d.ID != i || d.Pod != rend.pod {
			t.Fatalf("tile %d: %+v %v", i, d, err)
		}
	}
	if conns.Load() != 5 {
		t.Fatalf("%d connections for 5 calls, want 5", conns.Load())
	}
	slow.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := h.Tile(ctx, 1, false); err == nil {
		t.Fatal("slow renderer must time out")
	}
}

func TestRendererTileAndLog(t *testing.T) {
	r := newLocalRenderer()
	h := newRendererHandler(r)
	tests := []struct {
		url  string
		code int
	}{
		{"/tile?id=0", 200}, {"/tile?id=23", 200}, {"/tile?id=24", 400}, {"/tile?id=x", 400}, {"/tile", 400},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", tc.url, nil))
		if rec.Code != tc.code {
			t.Errorf("%s: %d, want %d", tc.url, rec.Code, tc.code)
		}
		if tc.code == 200 {
			var d tileData
			if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || d.Pod != r.pod || d.DrawnAt == "" {
				t.Errorf("%s: bad body %s", tc.url, rec.Body)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Error("no-store missing")
			}
		}
	}
}

func TestBeatCounterMethodAndBody(t *testing.T) {
	r := newLocalRenderer()
	h := newRendererHandler(r)
	do := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/beat", strings.NewReader(body)))
		return rec
	}
	for i := 1; i <= 3; i++ {
		rec := do("POST", "")
		var got struct {
			Pod   string
			Beats int64
		}
		json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != 200 || got.Beats != int64(i) {
			t.Fatalf("beat %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	tile := httptest.NewRecorder()
	h.ServeHTTP(tile, httptest.NewRequest("GET", "/tile?id=1", nil))
	var d tileData
	json.Unmarshal(tile.Body.Bytes(), &d)
	if d.Beats != 3 {
		t.Errorf("tile beats %d, want 3", d.Beats)
	}
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		if rec := do(m, ""); rec.Code != 405 {
			t.Errorf("%s /beat: %d, want 405", m, rec.Code)
		}
	}
	if rec := do("POST", "x"); rec.Code != 400 {
		t.Errorf("body x: %d, want 400", rec.Code)
	}
	if rec := do("POST", strings.Repeat("a", 5000)); rec.Code != 413 {
		t.Errorf("big body: %d, want 413", rec.Code)
	}
	if r.beats.Load() != 3 {
		t.Errorf("rejected beats were counted: %d", r.beats.Load())
	}
}

func TestBeatCounterRace(t *testing.T) {
	r := newLocalRenderer()
	h := newRendererHandler(r)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/beat", nil))
		}()
	}
	wg.Wait()
	if r.beats.Load() != 50 {
		t.Fatalf("beats %d, want 50", r.beats.Load())
	}
}

func TestRendererURLValidation(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"http://renderer:8081", "http://renderer:8081", true},
		{"http://127.0.0.1:9", "http://127.0.0.1:9", true},
		{"http://[::1]:8081", "http://[::1]:8081", true},
		{"", "", false},
		{"https://renderer:8081", "", false},
		{"http://renderer", "", false},
		{"http://renderer:8081/", "", false},
		{"http://renderer:8081/x", "", false},
		{"http://renderer:8081?a=1", "", false},
		{"http://renderer:8081#f", "", false},
		{"http://u:p@renderer:8081", "", false},
		{"http://:8081", "", false},
		{"http://renderer:0", "", false},
		{"http://renderer:99999", "", false},
		{"renderer:8081", "", false},
		{"ftp://renderer:8081", "", false},
	}
	for _, tc := range tests {
		got, err := validateRendererURL(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("validateRendererURL(%q) = %q, %v", tc.in, got, err)
		}
	}
}

func TestWebRoutesAndHeaders(t *testing.T) {
	src := &fakeSource{}
	h := newWebHandler(palettes["sunset"], src)
	tests := []struct {
		method, path string
		code         int
	}{
		{"GET", "/", 200}, {"GET", "/healthz", 200}, {"GET", "/api/tiles", 200},
		{"GET", "/api/tiles/7/log", 200}, {"GET", "/api/tiles/99/log", 400}, {"GET", "/api/tiles/x/log", 400},
		{"GET", "/nope", 404},
		{"POST", "/", 405}, {"POST", "/api/tiles", 405}, {"PUT", "/healthz", 405}, {"DELETE", "/api/tiles/1/log", 405},
		{"POST", "/api/tiles/99/log", 405},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader("abc")))
		if rec.Code != tc.code {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, rec.Code, tc.code)
		}
		hd := rec.Header()
		if hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Referrer-Policy") != "no-referrer" ||
			!strings.Contains(hd.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s %s: security headers missing: %v", tc.method, tc.path, hd)
		}
		if strings.HasPrefix(tc.path, "/api/") && hd.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: Cache-Control %q", tc.method, tc.path, hd.Get("Cache-Control"))
		}
	}
	if src.logged.Load() != 1 {
		t.Errorf("log forwarded %d times, want 1 (only the valid GET)", src.logged.Load())
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tiles/8/log", nil))
	if strings.TrimSpace(rec.Body.String()) != `{"logged":true}` {
		t.Errorf("log body %q", rec.Body)
	}
	fail := newWebHandler(palettes["ocean"], &fakeSource{fail: func(int) bool { return true }})
	rec = httptest.NewRecorder()
	fail.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tiles/7/log", nil))
	if rec.Code != 502 {
		t.Errorf("failed log: %d, want 502", rec.Code)
	}
}

func TestTilesResponseShape(t *testing.T) {
	src := &fakeSource{pods: func(id int) string { return []string{"zeta-1", "alpha-2"}[id%2] }}
	h := newWebHandler(palettes["sunset"], src)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tiles", nil))
	var r tilesResp
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.Palette != "sunset" || r.Version != version || fmt.Sprint(r.Pods) != "[alpha-2 zeta-1]" || len(r.Tiles) != 24 {
		t.Fatalf("bad response: %+v", r)
	}
	for i, tl := range r.Tiles {
		if tl.ID != i || !tl.OK || tl.Colour == "" || tl.Short == "" {
			t.Fatalf("tile %d: %+v", i, tl)
		}
	}
	if r.Tiles[0].Colour != palettes["sunset"].colours[1].BG { // zeta-1 is second in sorted order
		t.Errorf("tile 0 colour %s", r.Tiles[0].Colour)
	}
}

func TestPageHasNoExternalURL(t *testing.T) {
	s := string(indexHTML)
	for _, bad := range []string{"http://", "https://", "//cdn", "@import", "<link", "src=\"http"} {
		if strings.Contains(s, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
	if strings.Contains(s, "innerHTML") {
		t.Error("page uses innerHTML")
	}
	for _, need := range []string{`id="mosaic-grid"`, "mctl app logs --service renderer", "textContent"} {
		if !strings.Contains(s, need) {
			t.Errorf("page lacks %q", need)
		}
	}
}

func TestServerLimits(t *testing.T) {
	s := newServer(":0", http.NewServeMux())
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.WriteTimeout == 0 || s.IdleTimeout == 0 || s.MaxHeaderBytes != 16<<10 {
		t.Fatalf("limits not set: %+v", s)
	}
}

func TestPulseSurvivesFailingRenderer(t *testing.T) {
	var hits atomic.Int64
	healthy := atomic.Bool{}
	rend := newLocalRenderer()
	inner := newRendererHandler(rend)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !healthy.Load() {
			http.Error(w, "down", 500)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	defer ts.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runPulse(ctx, newNoKeepAliveClient(), ts.URL, 5*time.Millisecond, 20*time.Millisecond)
		close(done)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for hits.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if hits.Load() < 3 {
		t.Fatal("pulse stopped after errors")
	}
	healthy.Store(true)
	for rend.beats.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rend.beats.Load() < 2 {
		t.Fatal("pulse did not recover")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pulse did not stop on cancel")
	}
	// unreachable renderer: pulseOnce returns an error, no panic
	if _, err := pulseOnce(context.Background(), newNoKeepAliveClient(), "http://127.0.0.1:1"); err == nil {
		t.Error("want error for closed port")
	}
}

func TestColoursStickyAcrossRollingUpdate(t *testing.T) {
	p := palettes["ocean"]
	a := newColourAssigner()
	rs := func(pods ...string) []result {
		var r []result
		for _, n := range pods {
			r = append(r, result{d: tileData{Pod: n}})
		}
		return r
	}
	col := func(r *tilesResp, pod string) string {
		for _, l := range r.Legend {
			if l.Pod == pod {
				return l.Colour
			}
		}
		return ""
	}
	r1 := assemble(p, rs("m", "z"), a)
	cm, cz := col(r1, "m"), col(r1, "z")
	// a new pod sorts before both: the survivors keep their colours
	r2 := assemble(p, rs("a", "m", "z"), a)
	if col(r2, "m") != cm || col(r2, "z") != cz {
		t.Errorf("survivor colour changed: %+v", r2.Legend)
	}
	ca := col(r2, "a")
	if ca == cm || ca == cz || ca == fallback.BG || ca == noAnswer.BG {
		t.Errorf("new pod colour %s clashes", ca)
	}
	// an old pod leaves: the other keeps its colour, and the freed colour is reused
	r3 := assemble(p, rs("a", "z"), a)
	if col(r3, "a") != ca || col(r3, "z") != cz {
		t.Errorf("colours changed after a pod left: %+v", r3.Legend)
	}
	r4 := assemble(p, rs("a", "b", "z"), a)
	if col(r4, "b") != cm {
		t.Errorf("freed colour not reused: %+v", r4.Legend)
	}
}

func TestLogEndpointCooldownAndBound(t *testing.T) {
	src := &fakeSource{}
	h := newWebHandler(palettes["ocean"], src)
	var wg sync.WaitGroup
	var okN atomic.Int64
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tiles/3/log", nil))
			b := strings.TrimSpace(rec.Body.String())
			if rec.Code != 200 || (b != `{"logged":true}` && b != `{"logged":false,"throttled":true}`) {
				t.Errorf("log: %d %q", rec.Code, rec.Body)
			}
			if b == `{"logged":true}` {
				okN.Add(1)
			}
		}()
	}
	wg.Wait()
	if okN.Load() != 1 {
		t.Errorf("%d requests said logged:true, want exactly 1; the rest must say throttled", okN.Load())
	}
	if n := src.calls.Load(); n != 1 {
		t.Errorf("200 log requests for one tile made %d renderer calls, want 1", n)
	}
	// another tile is not blocked by the first
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tiles/4/log", nil))
	if src.calls.Load() != 2 {
		t.Errorf("tile 4 log not forwarded: %d calls", src.calls.Load())
	}
}

func TestCooldownWindow(t *testing.T) {
	now := time.Unix(100, 0)
	c := newCooldown(time.Second, func() time.Time { return now })
	if !c.allow(1) || c.allow(1) || !c.allow(2) {
		t.Error("first call per tile passes, the second is skipped")
	}
	now = now.Add(1100 * time.Millisecond)
	if !c.allow(1) {
		t.Error("call after the window must pass")
	}
}

func TestLogPathSharesSemaphore(t *testing.T) {
	src := &fakeSource{delay: 300 * time.Millisecond}
	h := newWebHandler(palettes["ocean"], src)
	var wg sync.WaitGroup
	for i := 0; i < numTiles; i++ { // distinct tiles: the cooldown does not skip them
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", fmt.Sprintf("/api/tiles/%d/log", i), nil))
		}(i)
	}
	wg.Wait()
	if m := src.max.Load(); m > maxFanOut {
		t.Errorf("log path ran %d renderer calls at once, bound is %d", m, maxFanOut)
	}
}

func TestPollScript(t *testing.T) {
	s := string(indexHTML)
	if strings.Contains(s, "setInterval") {
		t.Error("poll must chain setTimeout after each response, not setInterval")
	}
	if strings.Contains(s, `indexOf("could not")`) || !strings.Contains(s, "pollError") {
		t.Error("the error banner must clear by an error flag")
	}
}

func TestThrottledWhenSemaphoreFull(t *testing.T) {
	// slow renderer calls on distinct tiles fill the shared bound
	h := newWebHandler(palettes["ocean"], &fakeSource{delay: 300 * time.Millisecond})
	var wg sync.WaitGroup
	var throttledN atomic.Int64
	for i := 0; i < numTiles; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/api/tiles/%d/log", i), nil))
			if strings.TrimSpace(rec.Body.String()) == `{"logged":false,"throttled":true}` && rec.Code == 200 {
				throttledN.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if throttledN.Load() == 0 {
		t.Error("no request was throttled by the full semaphore")
	}
}

func TestHeadAllowed(t *testing.T) {
	srv := httptest.NewServer(newWebHandler(palettes["ocean"], &fakeSource{}))
	defer srv.Close()
	for _, p := range []string{"/healthz", "/"} {
		resp, err := http.Head(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || len(body) != 0 {
			t.Errorf("HEAD %s: %d, body %d bytes", p, resp.StatusCode, len(body))
		}
	}
	resp, err := http.Post(srv.URL+"/healthz", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 405 {
		t.Errorf("POST /healthz: %d, want 405", resp.StatusCode)
	}
}

func TestCacheLoaderPanic(t *testing.T) {
	var calls atomic.Int64
	c := &tileCache{ttl: time.Second, now: time.Now}
	c.load = func() *tilesResp {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		panic("boom")
	}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := c.get(); err == nil || v != nil {
				t.Errorf("got %v, %v; want nil value and an error", v, err)
			}
		}()
	}
	wg.Wait()
	// the cache must recover: a good load works after the panic
	c.load = func() *tilesResp { return &tilesResp{Version: "ok"} }
	if v, err := c.get(); err != nil || v == nil || v.Version != "ok" {
		t.Errorf("after panic: %v, %v", v, err)
	}
}

func TestTilesHandlerPanicGives502(t *testing.T) {
	cache := &tileCache{ttl: time.Second, now: time.Now, load: func() *tilesResp { panic("x") }}
	rec := httptest.NewRecorder()
	tilesHandler(cache)(rec, httptest.NewRequest("GET", "/api/tiles", nil))
	if rec.Code != 502 || strings.Contains(rec.Body.String(), "null") || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("panic: %d %q, want 502 with a JSON error", rec.Code, rec.Body)
	}
}
