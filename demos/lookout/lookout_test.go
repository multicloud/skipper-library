package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func init() { slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil))) }

func mustTargets(t *testing.T, raw string) []target {
	t.Helper()
	ts, err := parseTargets(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func testProber(t *testing.T, raw string) *prober {
	t.Helper()
	return newProber(mustTargets(t, raw), time.Hour, 500*time.Millisecond, 4)
}

// closedURL returns a URL of a port with no listener.
func closedURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return "http://" + addr + "/"
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := slog.Default()
	buf := &bytes.Buffer{}
	slog.SetDefault(slog.New(slog.NewJSONHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

func TestParseTargets(t *testing.T) {
	ts := mustTargets(t, " https://user:pw@example.com:8443/a/b?token=s3cret#frag , ,HTTP://[::1]:80,")
	if len(ts) != 2 {
		t.Fatalf("targets = %d", len(ts))
	}
	if ts[0].shown != "https://example.com:8443/a/b" {
		t.Fatalf("shown = %q", ts[0].shown)
	}
	if ts[1].shown != "http://[::1]:80" {
		t.Fatalf("shown = %q", ts[1].shown)
	}
	if got := mustTargets(t, ""); len(got) != 0 {
		t.Fatalf("empty list gave %d", len(got))
	}
}

func TestParseTargetsRejectsWithoutEcho(t *testing.T) {
	for _, raw := range []string{
		"ftp://s3cret@example.com", "file:///etc/passwd", "example.com/s3cret", "https:///s3cret",
		"mailto:s3cret@example.com", "http://u:s3cret#@example.com", "http://exa mple.com/?s3cret",
	} {
		_, err := parseTargets(raw)
		if err == nil {
			t.Errorf("%q accepted", raw)
		} else if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("error repeats the input: %v", err)
		}
	}
}

func TestParseTargetsCap(t *testing.T) {
	list := strings.Repeat("http://a.test,", maxURLs)
	if got := mustTargets(t, list); len(got) != maxURLs {
		t.Fatalf("targets = %d", len(got))
	}
	if _, err := parseTargets(list + "http://a.test"); err == nil {
		t.Fatal("one URL over the cap accepted")
	}
}

func TestValidateProberURL(t *testing.T) {
	if got, err := validateProberURL("http://prober:8081"); err != nil || got != "http://prober:8081" {
		t.Fatalf("%q %v", got, err)
	}
	for _, raw := range []string{"https://prober:8081", "http://prober", "http://prober:8081/x", "http://u@prober:8081", "http://prober:0"} {
		if _, err := validateProberURL(raw); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
}

func TestProbeStatusAndRedirect(t *testing.T) {
	var followed atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
		case "/moved":
			http.Redirect(w, r, "/target", http.StatusFound)
		case "/bad-location":
			w.Header().Set("Location", "http://[::bad")
			w.WriteHeader(http.StatusFound)
		case "/target":
			followed.Add(1)
		case "/auth":
			if u, p, ok := r.BasicAuth(); !ok || u != "u" || p != "p" || r.URL.Query().Get("k") != "v" {
				w.WriteHeader(http.StatusUnauthorized)
			}
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	for _, c := range []struct {
		url  string
		up   bool
		code int
	}{
		{srv.URL + "/ok", true, 200},
		{srv.URL + "/moved", true, 302},
		{srv.URL + "/bad-location", true, 302},
		{"http://u:p@" + host + "/auth?k=v", true, 200},
		{srv.URL + "/missing", false, 404},
		{srv.URL + "/boom", false, 500},
	} {
		p := testProber(t, c.url)
		o := p.probe(context.Background(), p.targets[0])
		if o.up != c.up || o.code != c.code {
			t.Errorf("%s: up=%v code=%d, want %v %d", c.url, o.up, o.code, c.up, c.code)
		}
	}
	if followed.Load() != 0 {
		t.Fatal("a redirect was followed")
	}
}

func TestProbeFailures(t *testing.T) {
	p := testProber(t, closedURL(t))
	if o := p.probe(context.Background(), p.targets[0]); o.up || o.detail != "connection refused" {
		t.Fatalf("closed port: %+v", o)
	}

	block := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer slow.Close()
	defer close(block)
	p = testProber(t, slow.URL)
	if o := p.probe(context.Background(), p.targets[0]); o.up || o.detail != "timeout" {
		t.Fatalf("slow server: %+v", o)
	}

	secure := httptest.NewTLSServer(http.NotFoundHandler())
	defer secure.Close()
	p = testProber(t, secure.URL)
	if o := p.probe(context.Background(), p.targets[0]); o.up || o.detail != "certificate not valid" {
		t.Fatalf("self-signed server: %+v", o)
	}
}

// A 101 answer hands the connection to the caller, and the probe timeout does not close it.
func TestProbeSwitchingProtocolsDoesNotBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		_, _ = io.Copy(io.Discard, rw) // silent until the prober closes the connection
	}))
	defer srv.Close()
	p := testProber(t, srv.URL)
	done := make(chan struct{})
	go func() {
		p.round(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("round blocked on a 101 answer")
	}
	if s := p.snapshot().Targets[0]; s.State != stateDown || s.Code != http.StatusSwitchingProtocols {
		t.Fatalf("state=%s code=%d", s.State, s.Code)
	}
}

func TestProbeBodyIsBounded(t *testing.T) {
	var sent atomic.Int64
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		chunk := make([]byte, 32<<10)
		for {
			n, err := w.Write(chunk) // endless body
			sent.Add(int64(n))
			if err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	p := newProber(mustTargets(t, srv.URL), time.Hour, 5*time.Second, 1)
	start := time.Now()
	o := p.probe(context.Background(), p.targets[0])
	if !o.up || time.Since(start) > 3*time.Second {
		t.Fatalf("outcome %+v after %v", o, time.Since(start))
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the probe did not close the connection")
	}
	if sent.Load() > 32<<20 {
		t.Fatalf("server sent %d bytes", sent.Load())
	}
}

func TestRoundConcurrencyIsBounded(t *testing.T) {
	var cur, peak atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		defer cur.Add(-1)
		for {
			m := peak.Load()
			if n <= m || peak.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}))
	defer srv.Close()
	p := newProber(mustTargets(t, strings.Repeat(srv.URL+",", 10)), time.Hour, 5*time.Second, 3)
	p.round(context.Background())
	if peak.Load() > 3 || peak.Load() < 2 {
		t.Fatalf("peak = %d", peak.Load())
	}
	for _, s := range p.snapshot().Targets {
		if s.State != stateUp {
			t.Fatalf("state %+v", s)
		}
	}
}

func TestLogsOnStateChangeAndNeverTheSecrets(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	p := testProber(t, "http://admin:s3cret@"+host+"/x?token=s3cret#s3cret")
	buf := captureLogs(t)
	p.round(context.Background())
	p.round(context.Background())
	fail.Store(true)
	p.round(context.Background())
	p.round(context.Background())
	out := buf.String()
	if n := strings.Count(out, `"msg":"state changed"`); n != 2 {
		t.Fatalf("state lines = %d\n%s", n, out)
	}
	if n := strings.Count(out, `"msg":"round done"`); n != 4 {
		t.Fatalf("summary lines = %d", n)
	}
	body, _ := json.Marshal(p.snapshot())
	for _, s := range []string{"s3cret", "admin", "token"} {
		if strings.Contains(out, s) || strings.Contains(string(body), s) {
			t.Fatalf("%q leaked:\n%s\n%s", s, out, body)
		}
	}
}

func TestHistoryIsBounded(t *testing.T) {
	p := testProber(t, "http://a.test")
	for i := 0; i < historyLen*3; i++ {
		p.record(0, outcome{up: i%2 == 0})
	}
	if n := len(p.snapshot().Targets[0].History); n != historyLen {
		t.Fatalf("history = %d", n)
	}
}

func TestCancelledRoundRecordsNothing(t *testing.T) {
	p := testProber(t, closedURL(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.round(ctx)
	if s := p.snapshot().Targets[0]; s.State != statePending {
		t.Fatalf("state = %s", s.State)
	}
}

func get(h http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestWebRoutes(t *testing.T) {
	p := testProber(t, "http://a.test")
	h := newWebHandler(p)
	for _, path := range []string{"/", "/healthz", "/api/status"} {
		for _, m := range []string{"GET", "HEAD"} {
			if c := get(h, m, path).Code; c != 200 {
				t.Errorf("%s %s = %d", m, path, c)
			}
		}
		if c := get(h, "POST", path).Code; c != 405 {
			t.Errorf("POST %s = %d", path, c)
		}
	}
	w := get(h, "GET", "/api/status?url=http://evil.test&PROBE_URLS=http://evil.test")
	if strings.Contains(w.Body.String(), "evil") || len(p.targets) != 1 {
		t.Fatalf("a request added a URL: %s", w.Body)
	}
	hd := w.Header()
	for _, want := range []string{"frame-ancestors 'none'", "base-uri 'none'", "form-action 'none'", "default-src 'none'"} {
		if !strings.Contains(hd.Get("Content-Security-Policy"), want) {
			t.Errorf("CSP misses %s", want)
		}
	}
	if hd.Get("Cache-Control") != "no-store" || hd.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", hd)
	}
	page := string(indexHTML)
	for _, bad := range []string{"innerHTML", "src=\"http", "href=\"http", "@import", "url("} {
		if strings.Contains(page, bad) {
			t.Errorf("page contains %s", bad)
		}
	}
}

func TestWebReadsProber(t *testing.T) {
	p := testProber(t, "http://a.test/path?k=s3cret")
	p.record(0, outcome{up: true, code: 200})
	var calls atomic.Int64
	inner := newProberHandler(p)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		inner.ServeHTTP(w, r)
	}))
	defer srv.Close()
	h := newWebHandler(newRemoteSource(srv.URL))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			get(h, "GET", "/api/status")
		}()
	}
	wg.Wait()
	w := get(h, "GET", "/api/status")
	var got statusResp
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	if len(got.Targets) != 1 || got.Targets[0].URL != "http://a.test/path" || got.Targets[0].State != stateUp {
		t.Fatalf("%+v", got.Targets)
	}
	// 21 requests; a slow machine can cross the 1 s cache window once or twice.
	if calls.Load() > 3 {
		t.Fatalf("prober calls = %d, want 1 (cached)", calls.Load())
	}
}

func TestWebWithProberDown(t *testing.T) {
	h := newWebHandler(newRemoteSource(strings.TrimSuffix(closedURL(t), "/")))
	if c := get(h, "GET", "/api/status").Code; c != 502 {
		t.Fatalf("status = %d", c)
	}
	if c := get(h, "GET", "/healthz").Code; c != 200 {
		t.Fatalf("healthz = %d", c)
	}
}

func TestParseTargetsRejectsLeakingForms(t *testing.T) {
	for _, raw := range []string{
		"https://tok/en@h.test", "https://tok?en@h.test", "https://tok#en@h.test",
		"https://us@er/tok@h.test", "http://h.test:99999", "http://h.test:0",
	} {
		_, err := parseTargets(raw)
		if err == nil || strings.Contains(err.Error(), "tok") {
			t.Errorf("%q: err = %v", raw, err)
		}
	}
	for _, raw := range []string{"https://u:p%2Fw@h.test/a", "https://h.test/%40user", "http://[::1]:8080/"} {
		if _, err := parseTargets(raw); err != nil {
			t.Errorf("%q: %v", raw, err)
		}
	}
}
