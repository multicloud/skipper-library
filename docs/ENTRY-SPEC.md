# Entry specification

Every entry lives in `demos/<name>/`, `starters/<name>/` or `blueprints/<name>/`.

## Files

| File | Required | Purpose |
|---|---|---|
| `compose.yaml` | yes | The Skipper app. One public service (`ports: [{target: N}]`), others private (`expose`) or workers |
| `entry.json` | yes | Catalog data: `name`, `kind`, `pitch`, `compose`, `slices`, `location_near`, `services`, `secrets`, `public_service`, `port`. Optional `ci_env` for CI test values |
| `README.md` | yes | What it is, how to deploy, how it was tested, known limits |
| `AGENTS.md` | yes | Instructions for a coding agent that works on or deploys the entry |
| `CLAUDE.md` | yes | A snippet for Claude Code projects |
| `smoke.sh` | demos, starters | Checks a running instance. Exit 0 only when behaviour is right |
| `Dockerfile`, `src/`, `tests/` | demos, starters | Our code and its tests |
| `compose.local.yaml` | blueprints with a secret | Local-only override that supplies test values. Never deploy it |

## Slices and location

`slices` is the size of the app on the shared hosted pool. Count every service and every copy (`deploy.replicas`, `x-skipper.scale`). One slice is 256 MB of memory and 25 cpu-units. A copy takes the larger of its memory need and its CPU need, rounded up. A service with no memory limit gets 256 MB on the shared hosted pool, so a copy without `cpus` is 1 slice. With `x-skipper.scale`, count the maximum. Change `slices` in the same pull request when you change `compose.yaml`.

`location_near` says what the app must run near. Give a short text only when the app talks all the time to something outside the app that has a fixed place, for example an external database. Otherwise use `null`. The person who deploys the app then sets `x-skipper.location` to a location near that thing. Do not set a location in the entry, because the author does not know the place.

## Rules

1. One public service and one HTTP port per entry.
2. Images are public and multi-arch (amd64, arm64). Our images run with a numeric `USER` that is not 0. Pin by digest after publish.
3. No `build:`-only service, no database image, no named volume, no `configs`.
4. A stored secret reaches a container as an environment variable of its name. Do not list it under `environment:`. With no `secrets:` list in the file, every service gets every secret. An entry with more than one service names each secret under `secrets:` of the service that needs it, and in the top-level `secrets:`; then each service gets only its own. Reference it as `$$NAME` inside `command` or config.
5. Local `docker compose` turns `$$NAME` into the text `$NAME`. A local run therefore does not prove the stored-secret path on Skipper.
6. Choose a short app name. A deleted public host name does not return on the same pool.
7. State how you tested it and the known limits. Do not pad the README with untested edge cases.

## Test layers

1. **Pull request CI:** build both platforms, check the image user, run the container, run `smoke.sh`. Nothing is pushed.
2. **Compose check:** the real Skipper check reports 0 stops for `compose.yaml`.
3. **Live run:** deploy to a real pool and delete the app afterwards. A maintainer does this.
4. **Agent run:** a coding agent deploys the entry from its `AGENTS.md`.

An entry is `live-proven` only after layer 3.
