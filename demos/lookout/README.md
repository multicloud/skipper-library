# Lookout

A status page that probes your URLs. A private prober checks them. The public page shows which are up and which are down.

It shows these Skipper features: a public service with a private service behind it, per-service logs, a release that changes configuration.

## Two services, one image

One image, one binary `/lookout`. The compose `command` selects the service.

| Service | Command | Port | Role |
|---|---|---|---|
| `web` | `web` | 8000, public | The page, `/api/status`, `/healthz`. It reads `prober`. |
| `prober` | `prober` | 8081, private | Probes the URLs and keeps the results. `GET /status`, `/healthz`. |

If `PROBER_URL` is not set, `web` probes the URLs itself (standalone mode). One container is then enough.

## Configure the URLs

Set `PROBE_URLS` on `prober` (in standalone mode: on `web`). Run `mctl up` again to release the change.

- Comma separated, `http` or `https` only, at most 20. A URL cannot contain a comma.
- A bad entry or too many entries stop the service at start. The error names the position, not the text.
- The URLs come only from `PROBE_URLS`. No HTTP request can add or change a URL.
- The compose default is `https://example.com` (up) and `https://does-not-exist.invalid` (down).

The page is public and has no login. It and the logs show the scheme, host and path of each URL. They drop userinfo, query and fragment. A secret in a path or a host name is visible: do not put one there. The prober does send userinfo (as Basic auth) and the query. A `PROBE_URLS` value in a compose file is not a stored secret.

## What counts as up

- A 2xx or 3xx answer is up. The prober does not follow redirects, so it does not check the redirect target.
- A 4xx or 5xx answer, a timeout, a name lookup failure, a refused connection or a bad certificate is down.
- The status line decides. The prober reads at most 64 KiB of the body.
- The prober sends `GET` with a 5 s timeout, at most 4 at once. It waits 30 s after one round before the next.

The page and the logs show each URL without its user, password, query and fragment. Two URLs that differ only there look the same. Write an `@` in a path as `%40`.

## History

The state is in the memory of `prober` (in standalone mode: of `web`). Each URL keeps its last 30 results. **A restart of `prober` deletes the history.** Do not expect the history to survive a release. There is no database and no volume.

## Logs

`prober` writes one line when the state of a URL changes, and one summary line after each round. The first result of a URL is also a change.

```
mctl app logs --service prober
```

## Limits

- Run one `prober` replica. Two replicas keep two different histories.
- `web` calls `prober` at most once per second, whatever the number of visitors.
- Only GET and HEAD work. Request bodies are capped at 1 KiB and not used.
- Every answer has CSP (with `frame-ancestors 'none'`), `nosniff` and `Referrer-Policy: no-referrer`.
- The prober can reach private addresses if `PROBE_URLS` names them. The page then shows those names.

## Local run and test

```
go vet ./... && go test -race -count=1 ./...
docker build -t lookout .
docker run --rm -p 8000:8000 -e PROBE_URLS=http://127.0.0.1:8000/healthz,http://127.0.0.1:1/ lookout
BASE_URL=http://localhost:8000 ./smoke.sh
```

This runs standalone mode. The two URLs need no internet. `smoke.sh` needs curl and python3.

To run both services locally, copy `compose.yaml` to a temporary folder. Change the image to your local tag and publish port 8000 of `web` on a free host port.

## Not verified

Proven locally on one machine (Docker, arm64 host, amd64 cross-build): the Go tests with `-race`, the image build and its user `10001:10001`, standalone `smoke.sh`, and a local compose run with `web` and `prober`. The image `ghcr.io/multicloud/skipper-lookout:0.1.0` is public (linux/amd64, linux/arm64). `compose.yaml` pins it by digest.

- UNVERIFIED: the Skipper compose check, and any deploy on Skipper.
- UNVERIFIED: on Skipper, that `web` reaches `prober` by name, and that `prober` has outbound access to your URLs.
- UNVERIFIED: the output of `mctl app logs --service prober` on Skipper.
- UNVERIFIED: which release restarts the `prober` pod on Skipper. A release that changes only `web` may keep the history.
- UNVERIFIED: the page in a browser and on a phone. Only the HTML and the API were checked by script.
