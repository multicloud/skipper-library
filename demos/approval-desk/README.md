# Approval desk

Your coding agent asks a human for approval before a risky action. You approve on your phone.

One public service (`desk`, port 8000) serves two things from one process:

- `GET /` : a mobile page with big Approve and Deny buttons. It polls `/api/approvals` every 3 seconds. No CDN, no JS framework.
- `/mcp` : a remote MCP server (streamable HTTP) with three tools:
  - `request_approval(title, detail="")` returns `{id, status: "pending"}`
  - `check_approval(id)` returns `{id, status: pending|approved|denied, decided_at}`
  - `list_approvals()`

Other routes: `GET /healthz`, `GET /api/approvals`, `POST /decide/{id}` (form field `decision=approved|denied`).

## Run it on Skipper

Deploy `compose.yaml`. Open the public URL on your phone and add `/mcp` to the agent config (see `AGENTS.md`).

Optional protection: store a Skipper secret named `DESK_TOKEN`. It reaches the container as the env var of that name. Never put the token in a compose file.

- With `DESK_TOKEN` set: `/mcp` needs `Authorization: Bearer <token>`. Open the page once as `https://<url>/?token=<token>`; the desk sets an HttpOnly cookie.
- Without it: the desk is open. The page shows the banner "open desk: anyone with this URL can approve — set DESK_TOKEN".

## Limits

- State is in memory. A restart or a release loses all requests.
- The desk needs ONE replica. With two replicas each one holds its own list, and the approval lands on the wrong one.
- This is advice to the agent, not a security control. An agent with deploy rights can read the logs and the env, and can approve its own request. Use it to stop mistakes, not attackers.
- Behaviour behind the Knative proxy is UNVERIFIED. The MCP endpoint answers plain JSON (stateless, no SSE stream), which should pass through a proxy.
- The image tag in `compose.yaml` must be pinned by digest at publish.

## Local run and test

```
uv run --python 3.13 --with-requirements requirements.txt --with pytest --with httpx python -m pytest tests -q
docker build -t approval-desk . && docker run --rm -p 8000:8000 approval-desk
BASE_URL=http://localhost:8000 ./smoke.sh
```

`smoke.sh` needs curl and python3. Versions are pinned in `requirements.txt`: `mcp` 1.x (`FastMCP`); mcp 2.x renamed it to `MCPServer`.
