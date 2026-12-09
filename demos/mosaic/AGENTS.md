# Mosaic: agent instructions

## Layout

- `main.go`: the subcommands `web`, `renderer`, `pulse`, and graceful shutdown.
- `web.go`: the tile fan-out, the 1 s single-flight cache, the pod to colour mapping, the web routes.
- `renderer.go`: the renderer routes, the beat counter, the `RENDERER_URL` check.
- `palette.go`: the palettes `ocean` and `sunset`.
- `pulse.go`: the beat loop with a capped backoff.
- `index.html`: the page (embedded, no external request).
- `mosaic_test.go`: tests.
- `compose.yaml`: services `web` (public, port 8000), `renderer` (private, 2 replicas), `pulse` (worker).
- `smoke.sh`: end-to-end check against `BASE_URL`.

## Deploy

1. Run `mctl up -f compose.yaml --pool <pool>`. Keep the app name short. No secret is needed.
2. Run `BASE_URL=https://<host> EXPECT_PODS=2 ./smoke.sh`. The retry covers a first call that reaches one pod only.
3. Read a tile log with `mctl app logs --service renderer` after a click on a tile.

## Change the palette (a release change)

1. Change `PALETTE` under `web` in `compose.yaml` to `sunset` (or `ocean`).
2. Run `mctl up --preview`. A preview has no public URL: the page does not change.
3. Run `mctl app promote N`. Check with `EXPECT_PALETTE=sunset ./smoke.sh`.
4. Run `mctl app rollback M` to go back.

The palette is set on `web` only, because a preview deploys only the public service.

## Add a tile field

1. Add the field to `tileData` in `renderer.go` and fill it in `localRenderer.Tile`.
2. Copy it to `tileOut` in `web.go` (in `assemble`).
3. Show it in `index.html` with `textContent`. Never use `innerHTML`.
4. Add a test in `mosaic_test.go`.

## Test and build

- Test: `go vet ./... && go test -race -count=1 ./...`
- The standard library only. Do not add a module.
- The platform never builds images. Build and push yourself (linux/amd64 and linux/arm64), keep the numeric `USER`, and pin the digest in `compose.yaml` after the publish.
