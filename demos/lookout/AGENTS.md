# Lookout: agent instructions

## Layout

- `main.go`: the subcommands `web` and `prober`, and graceful shutdown.
- `config.go`: `PROBE_URLS` and `PROBER_URL` checks, and the removal of userinfo, query and fragment.
- `prober.go`: the probe loop, the state, the state-change and summary log lines.
- `web.go`: the web and prober routes, and the cached call from `web` to `prober`.
- `http.go`: security headers, method check, server timeouts.
- `index.html`: the page (embedded, no external request).
- `lookout_test.go`: tests.
- `compose.yaml`: services `web` (public, port 8000) and `prober` (private, port 8081).
- `smoke.sh`: end-to-end check against `BASE_URL`.

## Deploy

1. Set `PROBE_URLS` under `prober` in `compose.yaml`. Do not put a secret in it.
2. Run `mctl up -f compose.yaml --pool <pool>`. Keep the app name short. No secret is needed.
3. Run `BASE_URL=https://<host> ./smoke.sh`. If all your URLs are up, add `EXPECT_DOWN=0`.
4. Read the results with `mctl app logs --service prober`.

A restart of `prober` deletes the history. Do not expect it to survive a release.

## Rules for a change

- The URLs come only from `PROBE_URLS`. Do not add a route that takes a URL.
- Never log or show the configured URL or a Go error from a probe: use `target.shown` and `describe`.
- Show data in `index.html` with `textContent`. Never use `innerHTML`.
- State stays in memory. No database, no volume.

## Test and build

- Test: `go vet ./... && go test -race -count=1 ./...`
- The standard library only. Do not add a module.
- The platform never builds images. Build and push yourself (linux/amd64 and linux/arm64), keep the numeric `USER`, and pin the digest in `compose.yaml` after the publish.
