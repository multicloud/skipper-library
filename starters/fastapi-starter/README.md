# FastAPI starter

A small Python API (FastAPI + uvicorn). It has `GET /healthz`, `GET /`, and in-memory CRUD under `/items`. The image is multi-arch (amd64 and arm64), runs as user 10001 and needs no secret.

## Deploy

1. Run `skipper up --pool <pool>` in this directory. It uses `compose.yaml`.
2. Keep the app name short. A deleted host name never returns on that pool.
3. Run `BASE_URL=https://<your-host> ./smoke.sh` to check the result.

## What is public

Everything the app serves is public: `/`, `/healthz`, `/items` and `/docs`. Add authentication before you store real data.

## State

State is in memory. It is lost on each release and on each restart. Add a database service before you keep data.

## Change the code and publish your own image

1. Edit `src/app/main.py`.
2. Test: `uv run --python 3.13 --with-requirements requirements.txt --with pytest --with httpx python -m pytest tests -q`
3. Build and push (multi-arch): `docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/<name>:<tag> --push .`
4. Put the image digest in `compose.yaml` (`image: <registry>/<name>@sha256:...`).
5. Run `skipper up --pool <pool>`.

The platform never builds images. You build and publish them.

## Agent kit

An agent that holds this repo must read `AGENTS.md`.
