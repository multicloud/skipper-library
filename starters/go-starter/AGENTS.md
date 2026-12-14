# Agent instructions: go-starter

## Layout
- `main.go`: the server, its timeouts and the shutdown.
- `api.go`: the routes and the input checks.
- `store.go`: the in-memory items and the cap.
- `api_test.go`: tests.
- `compose.yaml`: one service `api`, port 8000, the only public service.
- `smoke.sh`: end-to-end check against `BASE_URL`.

## Edit and test
- Keep state in memory unless the user asks for a database.
- Use the standard library only, unless the user asks for a module. A module needs `go.sum` in the Dockerfile `COPY`.
- Run: `go vet ./... && go test -race -count=1 ./...`

## Build (multi-arch)
- The image must support linux/amd64 and linux/arm64.
- Keep a numeric non-zero `USER` (10001) in the Dockerfile.
- Run: `docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/<name>:<tag> --push .`
- Pin the pushed image by digest in `compose.yaml`.
- Do not add `build:` without `image:`. Do not add `volumes:`.

## Deploy
- Run `skipper up --pool <pool>`. Keep the app name short.
- Run `BASE_URL=https://<host> ./smoke.sh` after the deploy.

## Secrets
- Never type a secret value in a file, a command or a chat. Use `skipper secret set <NAME>`.
- This starter needs no secret for the first deploy.
