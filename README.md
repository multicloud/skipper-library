# Skipper library

Demos, starters and blueprints for [Skipper](https://multicloud.io): each entry is one `compose.yaml` that deploys as one Skipper app.

| Shelf | What it is |
|---|---|
| `demos/` | Small apps that show what Skipper does. Our code, our images. |
| `starters/` | A project template with the agent kit (AGENTS.md, CLAUDE.md snippet, build workflow). |
| `blueprints/` | A compose file for an image made by others. You adapt it. |

`catalog.json` lists every entry. Rebuild it with `python3 tools/gen_catalog.py` after you change an `entry.json`.

## Rules for every entry

- One public service and one HTTP port. Images are public, multi-arch (amd64, arm64) and run as a numeric non-zero `USER`.
- No database image, no named volume, no `build:`-only service. The first deploy needs no secret, except a blueprint that says otherwise (agentgateway-terraform-mcp needs `MCP_API_KEY`).
- A secret reaches the container as an environment variable of its name. Do not list it under `environment:`.
- `smoke.sh` in each entry checks the running container. CI builds both platforms and runs it. CI pushes nothing.

## Publish

`publish.yml` is manual (`workflow_dispatch`). It pushes `ghcr.io/multicloud/skipper-<entry>:<version>` and prints the digest to pin in `compose.yaml`.

Status of each entry: see `docs/epics/2026-q4-skipper-compose-paas/skipper-demo-library-plan.md` in the Multicloud monorepo.
