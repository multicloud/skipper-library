# Mosaic

A page of live tiles. Each tile is drawn by one of two renderer pods. The web service colours each tile by the pod that drew it. When the release changes, the colours change.

It shows these Skipper features: several components, per-tile logs, preview, promote, rollback.

## Three services, one image

One image, one binary `/mosaic`. The compose `command` selects the service.

| Service | Command | Port | Role |
|---|---|---|---|
| `web` | `web` | 8000, public | The page, `/api/tiles`, `/api/tiles/{id}/log`, `/healthz`. It owns the colour. |
| `renderer` | `renderer` | 8081, private, 2 replicas | `GET /tile?id=N` returns the tile, the pod name and the beats this pod has received. |
| `pulse` | `pulse` | none (worker) | Every 5 s it sends `POST /beat` to the renderer and logs which pod answered. |

If `RENDERER_URL` is not set, `web` draws the tiles itself (standalone mode). One container is then enough.

## How to read the colours

The page shows a 6 by 4 grid of tiles 0 to 23. Each tile shows its id, the last 5 characters of the pod name, and the beats of that pod.

`web` gives each pod the lowest free colour slot of the palette. A pod that stays in the answers keeps its colour. A pod that is gone frees its slot for the next new pod. When `web` starts, the pods are sorted by name and take the slots in that order. The legend under the grid shows pod to colour. The text on a tile names the pod, so the colour is never the only signal.

| `PALETTE` | Colours |
|---|---|
| `ocean` (default) | deep blue, light teal, dark teal-green, light indigo |
| `sunset` | deep red, light orange, brown, light yellow |

Each palette has 4 colours. The fifth pod at the same time gets the fixed fallback colour purple (`#6a1b9a`). An unknown `PALETTE` stops `web` at start.

## Release walkthrough

Skipper probes `/healthz` of the public service. The image has no `HEALTHCHECK` (it is built from scratch).

The colour comes from `web`, because a preview deploys only the public service.

1. `mctl up -f compose.yaml`. The page is blue and teal. This is release 1.
2. Change `PALETTE` to `sunset` in `compose.yaml`. Run `mctl up --preview`. The public page stays the same, because a preview has no public URL.
3. `mctl app promote N` (N is the preview release). The tiles turn red and orange.
4. `mctl app rollback M` (M is the earlier release). The tiles turn blue and teal again.

## Per-tile log

Click a tile. `web` asks the renderer for that tile with `log=1`. The pod that answers writes one line, for example `{"msg":"tile logged","tile":7,"pod":"..."}`. Read it with:

```
mctl app logs --service renderer
```

`mctl app logs --service pulse` shows the beat lines.

## Limits

This is a public demo with no login.

- `web` fans out 24 calls per second at most: it caches the answer for 1 s, and at most 8 calls run at once. Each call has a 2 s timeout and its own TCP connection.
- Request bodies are never read beyond 1 KiB. Only GET works on `web`. `/beat` takes POST with an empty body only.
- A tile id must be an integer from 0 to 23, or the answer is 400.
- Every answer has CSP, `nosniff` and `Referrer-Policy: no-referrer`. `/api/*` has `Cache-Control: no-store`.
- There is no rate limit on the click log. Anyone who can open the page can write log lines.
- The beat counter lives in memory. A restart sets it to 0.
- On a screen under 520 px wide, the grid shows 3 columns.
- No secret is needed.

## Local run and test

```
go vet ./... && go test -race -count=1 ./...
docker build -t mosaic .
docker run --rm -p 8000:8000 mosaic
BASE_URL=http://localhost:8000 ./smoke.sh
```

This runs standalone mode: one pod, one colour. `smoke.sh` needs curl and python3. For two pods, set `EXPECT_PODS=2`. To check the palette, set `EXPECT_PALETTE=sunset`.

To run all three services locally, copy `compose.yaml` to a temporary folder. Change the image to your local tag and publish port 8000 of `web` on a free host port.

## Not verified

Proven locally on one machine (Docker, arm64 host, amd64 cross-build): the Go tests with `-race`, the image build and its user `10001:10001`, standalone `smoke.sh`, and a local compose run with two renderer replicas.

- The image `ghcr.io/multicloud/skipper-mosaic:0.1.0` is public (linux/amd64, linux/arm64). `compose.yaml` pins it by digest.
- UNVERIFIED: on Skipper, preview, promote and rollback, and the colour change after each.
- UNVERIFIED: on Skipper, that the 2 replicas share the calls from `web` (a new connection per call is the design, not a proof).
- UNVERIFIED: the `pulse` worker on Skipper, and `mctl app logs --service renderer` output.
- UNVERIFIED: the page in a browser and on a phone. Only the HTML and the API were checked by script.
