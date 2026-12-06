# Approval desk

Your coding agent asks a human for approval before a risky action. You approve on your phone.

One public service (`desk`, port 8000) serves two things from one process:

- `GET /` : a mobile page with big Approve and Deny buttons. It polls `/api/approvals` every 3 seconds. No CDN, no JS framework. It asks for the approver token first.
- `/mcp` : a remote MCP server (streamable HTTP) with three tools:
  - `request_approval(title, detail="")` returns `{id, status: "pending"}`
  - `check_approval(id)` returns `{id, status: pending|approved|denied, decided_at}`
  - `list_approvals()`

Other routes: `GET /healthz` (open), `POST /login`, `GET /api/approvals`, `POST /decide/{id}` (form field `decision=approved|denied`).

## Two credentials

| Token | Env var | Accepted on | How |
|---|---|---|---|
| Agent token | `DESK_AGENT_TOKEN` | `/mcp` only | `Authorization: Bearer <token>` |
| Approver token | `DESK_APPROVER_TOKEN` | `/`, `/api/approvals`, `/decide/{id}` only | cookie, set by `POST /login` |

Each token is refused on the other's routes with 401. The agent token cannot approve its own request. Tokens are compared with `hmac.compare_digest`. The desk never reads a token from a query string: `?token=` is ignored. `/healthz` needs no credential.

Give the agent only the agent token. Keep the approver token for yourself.

Login: open the desk URL. Without a valid cookie `GET /` answers 401 with a sign-in form (field `token`, type password) that posts to `/login`. A correct approver token sets an HttpOnly, SameSite=Strict cookie (Secure when the request is HTTPS or `X-Forwarded-Proto: https`) and redirects to `/`. A wrong token answers 401.

## Run it on Skipper

Deploy `compose.yaml`. Open the public URL on your phone and add `/mcp` to the agent config (see `AGENTS.md`). No secret is needed on the first deploy.

The desk is never open. If a token env var is unset or empty, the desk generates one at startup with `secrets.token_urlsafe(32)` and prints one line per generated token to stdout:

```
desk: generated DESK_AGENT_TOKEN=<value> (set it as a stored secret to keep it across restarts)
desk: generated DESK_APPROVER_TOKEN=<value> (set it as a stored secret to keep it across restarts)
```

Read the two lines in the service logs, sign in with the approver token and give the agent token to the agent. These are the only places a token value is printed. A token that comes from the environment is never logged.

Generated tokens change on every restart and differ per replica. The store is in memory, so the desk runs one replica anyway, but a restart or a release invalidates the generated tokens and the agent config. To keep the tokens, store two Skipper secrets named `DESK_AGENT_TOKEN` and `DESK_APPROVER_TOKEN` with different values (the desk refuses to start when both are equal). Each reaches the container as the env var of that name. Never put a token in a compose file.

## Limits

- State is in memory. A restart or a release loses all requests.
- The desk needs ONE replica. With two replicas each one holds its own list and its own generated tokens, and the approval lands on the wrong one.
- The agent token cannot approve. That holds only while the agent cannot read the approver token. An agent with deploy rights or log access can read the desk's logs (generated tokens) or its env, and can then approve its own request. Store the approver token as a Skipper secret and keep it out of the agent's reach.
- The login has no rate limit and no logout. The cookie is a session cookie that holds the approver token.
- Behaviour behind the Knative proxy is UNVERIFIED. The MCP endpoint answers plain JSON (stateless, no SSE stream), which should pass through a proxy.
- The image tag in `compose.yaml` must be pinned by digest at publish.

## Local run and test

```
uv run --python 3.13 --with-requirements requirements.txt --with pytest --with httpx python -m pytest tests -q
docker build -t approval-desk .
docker run --rm -p 8000:8000 -e DESK_AGENT_TOKEN=agent-secret -e DESK_APPROVER_TOKEN=approver-secret approval-desk
BASE_URL=http://localhost:8000 AGENT_TOKEN=agent-secret APPROVER_TOKEN=approver-secret ./smoke.sh
```

`smoke.sh` needs curl and python3 and both tokens in `AGENT_TOKEN` and `APPROVER_TOKEN`. It checks the credential separation and the full request, login, approve, check flow. Versions are pinned in `requirements.txt`: `mcp` 1.x (`FastMCP`); mcp 2.x renamed it to `MCPServer`.
