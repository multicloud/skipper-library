# MCP toolbox

A remote MCP server that your agent deploys for itself. **It needs one stored secret, `TOOLBOX_TOKEN`, BEFORE the first deploy.**

One public service (`toolbox`, port 8000):

- `/mcp` : a remote MCP server (streamable HTTP, stateless, SSE responses). It needs `Authorization: Bearer <token>`.
- `GET /healthz` : open.

| Tool | Returns | Limits |
|---|---|---|
| `time_now()` | the UTC time, ISO 8601 | none |
| `hash_text(text, algorithm="sha256")` | hex digest | `text` up to 10000 characters; `sha256` or `sha512` |
| `slow_count(count=5, delay_seconds=0.5)` | `counted to N`, after one progress notification per step | `count` 1 to 20; `delay_seconds` 0 to 2 (40 s at most) |

`slow_count` proves that streaming passes the edge proxy: the progress messages must arrive one by one, not in a burst at the end. The client gets them only when it sends a progress token. A request body above 256 KiB gets 413.

## Run it on Skipper

Store a long random value as the Skipper secret `TOOLBOX_TOKEN`, then deploy `compose.yaml`. The secret reaches the container as the env var of that name. Never put the token in a compose file. Add `/mcp` to the agent config (see `AGENTS.md`).

The server is never open and never generates or prints a credential. If `TOOLBOX_TOKEN` is unset or blank, it exits at startup with `toolbox: TOOLBOX_TOKEN is not set. ...`.

## Any Host header is accepted

The MCP SDK has DNS-rebinding protection that rejects a Host header outside an allow-list. This server turns it off, on purpose:

- The public host name is chosen at deploy time, so the image cannot list it.
- DNS rebinding makes a victim's browser reach a server that trusts its network position. This server trusts only the bearer token, which a rebinding web page does not have.

The same setting also turns off the Origin check. The server accepts any Origin. The bearer token alone controls access.

Keep the token check if you change the code.

## Limits

- No rate limit. A holder of the token can run many `slow_count` calls at once.
- Streaming through the Skipper pool edge is UNVERIFIED until a live run. Run `smoke.sh` against the public URL to prove it.
- The Skipper stored-secret path is UNVERIFIED: a local run does not prove it.
- The image is not published. Pin it by digest in `compose.yaml` after publish.

## Local run and test

```
uv run --python 3.13 --with-requirements requirements.txt --with pytest --with httpx python -m pytest tests -q
docker build -t mcp-toolbox .
docker run --rm -p 8000:8000 -e TOOLBOX_TOKEN=local-test-token mcp-toolbox
BASE_URL=http://localhost:8000 AGENT_TOKEN=local-test-token ./smoke.sh
```

`smoke.sh` needs curl and python3 and the token in `AGENT_TOKEN`. Versions are pinned in `requirements.txt`: `mcp` 1.x (`FastMCP`); mcp 2.x renamed it to `MCPServer`.
