# Go starter

A small API with the Go standard library only. It has `GET /healthz`, `GET /`, and in-memory CRUD under `/items`, like the FastAPI starter. The image is multi-arch (amd64 and arm64), is built from scratch, runs as user 10001 and needs no secret.

## Deploy

`compose.yaml` pins the public image `ghcr.io/multicloud/skipper-go-starter:0.1.0` by digest. To run your own code, publish your own image first (see below).

1. Run `skipper up --pool <pool>` in this directory. It uses `compose.yaml`.
2. Keep the app name short. A deleted host name never returns on that pool.
3. Run `BASE_URL=https://<your-host> ./smoke.sh` to check the result.

## API

| Request | Answer |
|---|---|
| `GET /healthz` | 200 `{"status":"ok"}` |
| `GET /` | 200 `{"name","version","hint"}`. Set `APP_VERSION` to change the version. |
| `POST /items` with `{"name","note"}` | 201 `{"name","note","id"}`. `name` has 1 to 100 characters. `note` is optional, at most 1000 characters. |
| `GET /items` | 200, a list of items |
| `GET /items/{id}` | 200, or 404 `{"detail":"item not found"}` |
| `DELETE /items/{id}` | 204, or 404 |

Send `Content-Type: application/json` with `POST /items`, or the answer is 422. `HEAD` works where `GET` works (the FastAPI starter answers 405). Invalid input gets 422 `{"detail":[{"type","loc","msg"}]}`. An unknown path gets 404 and a wrong method gets 405.

Differences from the FastAPI starter:

- There is no `/docs` page.
- A 422 entry has no `input` or `ctx` field. For invalid JSON, `loc` is `["body"]` with no character position.
- An item id must be a plain integer. FastAPI also reads `1.0` or ` 1` as 1.
- A path with a trailing slash, such as `/items/`, gets 404. FastAPI redirects it with 307.
- There are limits (see below).

## Limits

- The store holds 100 items. The next create gets 507 until you delete an item. `smoke.sh` then skips the create, read and delete checks.
- At most 8 `GET /items` answers are in flight. The next one gets 503 with `Retry-After`. A client that does not read keeps its place for up to 15 seconds.
- A request body is at most 64 KiB. A larger body gets 413.
- The server has read, write and idle timeouts. There is no rate limit.

## What is public

Everything the app serves is public: `/`, `/healthz` and `/items`. Anyone can create and delete items. Add authentication before you store real data.

## State

State is in memory. It is lost on each release and on each restart. Each replica has its own items, so run one replica. Add a database service before you keep data.

## Change the code and publish your own image

1. Edit `api.go` (routes) or `store.go` (data).
2. Test: `go vet ./... && go test -race -count=1 ./...`
3. Build and push (multi-arch): `docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/<name>:<tag> --push .`
4. Put the image digest in `compose.yaml` (`image: <registry>/<name>@sha256:...`).
5. Run `skipper up --pool <pool>`.

The platform never builds images. You build and publish them.

## Not verified

Proven locally on one machine (Docker, arm64 host, amd64 cross-build): the Go tests with `-race`, the image build and its user `10001:10001`, and `smoke.sh` against one container. The image `ghcr.io/multicloud/skipper-go-starter:0.1.0` is public (linux/amd64, linux/arm64). `compose.yaml` pins it by digest.

- UNVERIFIED: the Skipper compose check and a live run on Skipper.

## Agent kit

An agent that holds this repo must read `AGENTS.md`.
