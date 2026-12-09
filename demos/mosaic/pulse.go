package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// pulseOnce sends one beat and returns the pod that answered.
func pulseOnce(ctx context.Context, c *http.Client, base string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/beat", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("renderer answered %d", resp.StatusCode)
	}
	var r struct {
		Pod string `json:"pod"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&r); err != nil {
		return "", err
	}
	return r.Pod, nil
}

// runPulse beats every interval until ctx ends. After an error it waits longer
// (doubling each time, capped at maxBackoff) and keeps going.
func runPulse(ctx context.Context, c *http.Client, base string, interval, maxBackoff time.Duration) {
	wait := time.Duration(0)
	for {
		pod, err := pulseOnce(ctx, c, base)
		if err != nil {
			if wait == 0 {
				wait = interval
			} else {
				wait *= 2
			}
			if wait > maxBackoff {
				wait = maxBackoff
			}
			slog.Warn("pulse beat failed", "error", err.Error(), "retry_in", wait.String())
		} else {
			wait = 0
			slog.Info("pulse beat sent", "pod", pod)
		}
		d := interval
		if wait > 0 {
			d = wait
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(d):
		}
	}
}
