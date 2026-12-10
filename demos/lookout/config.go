package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const maxURLs = 20

// target is one URL from PROBE_URLS.
type target struct {
	probe *url.URL // as configured, may hold userinfo and a query: never show or log it
	shown string   // scheme, host and path only
}

// parseTargets reads the comma separated list. An error names the entry by its position and never
// repeats the text, because the text can hold a password or a token.
func parseTargets(raw string) ([]target, error) {
	var out []target
	for _, s := range strings.Split(raw, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if len(out) == maxURLs {
			return nil, fmt.Errorf("PROBE_URLS has more than %d URLs", maxURLs)
		}
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Opaque != "" {
			return nil, fmt.Errorf("PROBE_URLS entry %d is not an http or https URL with a host", len(out)+1)
		}
		// A "/", "?" or "#" that is not encoded in a password ends the host early. The rest of
		// the password would then be shown and logged, so refuse an "@" after the host.
		rest := s[strings.Index(s, ":")+1:]
		rest = strings.TrimPrefix(rest, "//")
		if i := strings.IndexAny(rest, "/?#"); i >= 0 && strings.Contains(rest[i:], "@") {
			return nil, fmt.Errorf("PROBE_URLS entry %d has an @ after the host; write it as %%40, and encode / ? # in a password", len(out)+1)
		}
		if port := u.Port(); port != "" {
			if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
				return nil, fmt.Errorf("PROBE_URLS entry %d has a port outside 1 to 65535", len(out)+1)
			}
		}
		out = append(out, target{probe: u, shown: sanitize(u)})
	}
	return out, nil
}

// sanitize drops userinfo, query and fragment.
func sanitize(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
}

// validateProberURL accepts http://host:port with no path, query, fragment or user.
func validateProberURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" ||
		u.Fragment != "" || u.User != nil || u.Opaque != "" || u.ForceQuery {
		return "", fmt.Errorf("PROBER_URL must look like http://host:port with no path")
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil || p < 1 || p > 65535 {
		return "", fmt.Errorf("PROBER_URL must include a port from 1 to 65535")
	}
	return "http://" + u.Host, nil
}
