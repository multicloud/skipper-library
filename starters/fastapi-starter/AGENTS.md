# Agent instructions: fastapi-starter

## Layout
- `src/app/main.py`: the FastAPI app.
- `tests/test_app.py`: tests.
- `compose.yaml`: one service `api`, port 8000, the only public service.
- `smoke.sh`: end-to-end check against `BASE_URL`.

## Edit and test
- Keep state in memory unless the user asks for a database.
- Pin exact versions in `requirements.txt`.
- Run: `uv run --python 3.13 --with-requirements requirements.txt --with pytest --with httpx python -m pytest tests -q`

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
