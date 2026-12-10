package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	probeInterval    = 30 * time.Second // pause between the end of a round and the next one
	probeTimeout     = 5 * time.Second
	probeConcurrency = 4
	maxBodyBytes     = 64 << 10
	historyLen       = 30
)

const (
	statePending = "pending"
	stateUp      = "up"
	stateDown    = "down"
)

type targetStatus struct {
	URL       string `json:"url"`
	State     string `json:"state"`
	Code      int    `json:"code"`
	Detail    string `json:"detail"`
	LatencyMS int64  `json:"latency_ms"`
	CheckedAt string `json:"checked_at"`
	Since     string `json:"since"`
	History   []bool `json:"history"` // oldest first, true is up
}

type statusResp struct {
	Version         string         `json:"version"`
	StartedAt       string         `json:"started_at"`
	IntervalSeconds int            `json:"interval_seconds"`
	Targets         []targetStatus `json:"targets"`
}

// prober holds the targets and their state. All state is in memory.
type prober struct {
	targets  []target // fixed at start: no HTTP input can change it
	interval time.Duration
	timeout  time.Duration
	conc     int
	rt       http.RoundTripper
	now      func() time.Time
	started  time.Time

	mu    sync.Mutex
	state []targetStatus
}

func newProber(targets []target, interval, timeout time.Duration, conc int) *prober {
	p := &prober{
		targets:  targets,
		interval: interval,
		timeout:  timeout,
		conc:     conc,
		// A new connection per probe, so each probe tests the connect path.
		rt: &http.Transport{
			DialContext:            (&net.Dialer{Timeout: timeout}).DialContext,
			TLSHandshakeTimeout:    timeout,
			DisableKeepAlives:      true,
			ForceAttemptHTTP2:      true,
			MaxResponseHeaderBytes: 64 << 10,
		},
		now:   time.Now,
		state: make([]targetStatus, len(targets)),
	}
	p.started = p.now()
	for i, t := range targets {
		p.state[i] = targetStatus{URL: t.shown, State: statePending, History: []bool{}}
	}
	return p
}

type outcome struct {
	up      bool
	code    int
	detail  string
	latency time.Duration
}

// probe sends one GET. It calls the transport directly, so a redirect is never followed:
// a 3xx answer counts as up. The status line decides; the body is read up to maxBodyBytes.
func (p *prober) probe(ctx context.Context, t target) outcome {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.probe.String(), nil)
	if err != nil {
		return outcome{detail: "request failed"}
	}
	if u := t.probe.User; u != nil {
		pw, _ := u.Password()
		req.SetBasicAuth(u.Username(), pw)
	}
	req.Header.Set("User-Agent", "lookout/"+version)
	start := p.now()
	resp, err := p.rt.RoundTrip(req)
	latency := p.now().Sub(start)
	if err != nil {
		return outcome{detail: describe(err), latency: latency}
	}
	defer resp.Body.Close()
	// After a 101 the body is the raw connection: the probe timeout does not end a read of it.
	// Do not read it. The deferred Close closes the connection.
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	}
	return outcome{up: resp.StatusCode >= 200 && resp.StatusCode < 400, code: resp.StatusCode,
		detail: "HTTP answer", latency: latency}
}

// describe maps an error to a fixed text. The error text itself is never shown, so no part of a
// configured URL can leak through it.
func describe(err error) string {
	var ne net.Error
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "name lookup failed"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &cert):
		return "certificate not valid"
	}
	return "request failed"
}

// record stores one result and logs a line when the state changes.
func (p *prober) record(i int, o outcome) {
	state := stateDown
	if o.up {
		state = stateUp
	}
	now := p.now().UTC().Format(time.RFC3339)
	p.mu.Lock()
	defer p.mu.Unlock()
	s := &p.state[i]
	if s.State != state {
		slog.Info("state changed", "url", s.URL, "from", s.State, "to", state, "code", o.code, "detail", o.detail)
		s.State, s.Since = state, now
	}
	s.Code, s.Detail, s.LatencyMS, s.CheckedAt = o.code, o.detail, o.latency.Milliseconds(), now
	s.History = append(s.History, o.up)
	if len(s.History) > historyLen {
		s.History = slices.Clone(s.History[len(s.History)-historyLen:])
	}
}

// round probes every target once, at most conc at a time.
func (p *prober) round(ctx context.Context) {
	sem := make(chan struct{}, p.conc)
	var wg sync.WaitGroup
	for i, t := range p.targets {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			o := p.probe(ctx, t)
			if ctx.Err() != nil { // shutdown: a cancelled probe says nothing about the target
				return
			}
			p.record(i, o)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	up, down := 0, 0
	for _, s := range p.snapshot().Targets {
		switch s.State {
		case stateUp:
			up++
		case stateDown:
			down++
		}
	}
	slog.Info("round done", "up", up, "down", down, "total", len(p.targets))
}

// run probes at once and then after each interval until ctx ends. Rounds never overlap.
func (p *prober) run(ctx context.Context) {
	if len(p.targets) == 0 {
		return
	}
	for {
		p.round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(p.interval):
		}
	}
}

func (p *prober) snapshot() statusResp {
	p.mu.Lock()
	defer p.mu.Unlock()
	targets := make([]targetStatus, len(p.state))
	for i, s := range p.state {
		s.History = append([]bool{}, s.History...)
		targets[i] = s
	}
	return statusResp{Version: version, StartedAt: p.started.UTC().Format(time.RFC3339),
		IntervalSeconds: int(p.interval / time.Second), Targets: targets}
}

// status makes the prober a statusSource for standalone web.
func (p *prober) status(context.Context) (statusResp, error) { return p.snapshot(), nil }
