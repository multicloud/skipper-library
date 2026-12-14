# agentgateway + Terraform MCP server

A public MCP endpoint for Terraform registry lookups (providers, modules, policies), protected by an API key.

- `gateway`: [agentgateway](https://github.com/agentgateway/agentgateway) `v1.8.1`. Public. Requires `Authorization: Bearer <key>` (apiKey policy, mode `strict`).
- `terraform`: HashiCorp `terraform-mcp-server` `1.4.1`. Private (`expose`, no `ports`). Only the gateway reaches it, at `http://terraform:8080/mcp`.

Status: layer 1 (live containers, local or on a pool) is NOT RUN. The files are checked against upstream source and the Skipper compose check only.

## Deploy

1. Create a key and store it BEFORE the first deploy. Use hex, because the value is pasted into the config text before it is parsed:

   ```bash
   openssl rand -hex 32          # copy the output
   skipper secret set MCP_API_KEY   # paste when asked
   ```

   If the secret does not exist, the gateway stops at start (agentgateway fails on an unset variable). It never starts open.

2. Deploy: `skipper up --pool <pool>`
3. Check: `KEY=<key> ./smoke.sh https://<gateway-host>`

`compose.yaml` has no `environment:` entry for `MCP_API_KEY`. The platform injects every stored secret into every container as an env var of that name. The gateway config says `$$MCP_API_KEY` (compose escape for `$`); agentgateway expands `$MCP_API_KEY` from its own environment when it reads the config.

## Connect an agent

Endpoint: `https://<gateway-host>/mcp` (streamable HTTP). Send the key as a Bearer token. Keep the key in an environment variable, never in a file.

Claude Code, project `.mcp.json`. The client expands `${MCP_API_KEY}` from its environment (UNVERIFIED: client syntax not checked against its docs). Do not use `claude mcp add --header "...${MCP_API_KEY}"`: the shell expands the value and the client stores it in a config file.

```json
{ "mcpServers": { "terraform": { "type": "http", "url": "https://<gateway-host>/mcp",
  "headers": { "Authorization": "Bearer ${MCP_API_KEY}" } } } }
```

Tools come from the `registry` toolset only (for example `search_modules`, `search_provider_docs`, `get_provider_details`). The tool `search_providers` does not exist in 1.4.1.

## What is public, what is private

| Part | Reachable from | Protection |
|---|---|---|
| gateway `/mcp` | the internet | API key, mode `strict`: no key or a wrong key gets 401 |
| terraform server | the gateway only | not exposed; no `ports` |

The gateway removes the client `Authorization` header after it accepts the key (`apikey.rs`, `location.remove`), and the config has no `backendAuth`. The Terraform server treats a Bearer token as a Terraform Cloud token, so the key must not reach it.

The Terraform server runs without `TFE_TOKEN` and with only the public registry tools. No HCP Terraform or Terraform Enterprise access is possible.

## Local run (no Skipper)

```bash
docker compose -f compose.yaml -f compose.local.yaml up
./smoke.sh http://localhost:3000 local-test-key
```

`compose.local.yaml` is for local use only. It sets `MCP_API_KEY=local-test-key` on the gateway. A local run does not prove the stored-secret path on Skipper.

## Risks and open points

- UNVERIFIED on a live pool: Go MCP servers can answer 403 behind the Knative proxy on a PUBLIC service (platform issue 1987). This is why the Go server is private and only the Rust gateway is public.
- UNVERIFIED: the stored secret reaches the gateway as `MCP_API_KEY` and the `$$` expansion works end to end on Skipper.
- Stdio MCP targets in agentgateway (`npx`, `uvx`) do not work here: the gateway image is a minimal Chainguard image without those tools. Use remote HTTP targets only.
- UNVERIFIED: IPv6-only pod networks. The Terraform server refuses a wildcard host other than `0.0.0.0` without TLS (`IsLocalHost` in `pkg/client/tls.go`), so it listens on IPv4 only. If a pool gives pods only IPv6, the gateway cannot reach `terraform:8080`, and no config change fixes that.
- UNVERIFIED: memory use of both containers is unknown. Set limits only after you measure.
- Browser clients: the Terraform server answers 403 to a request with an `Origin` header unless `MCP_ALLOWED_ORIGINS` lists it (`MCP_CORS_MODE=strict` is the default). Agents and CLI clients send no `Origin`.
- The Terraform server has rate limits by default (global 10:20, per session 5:10 requests per second:burst). They are shared by all clients behind the gateway.
- Key rotation: run `skipper secret set MCP_API_KEY` with a new value, then redeploy. The gateway reads the key at start only.
- The config uses the `mcp:` short form of agentgateway. Its `mcp.port` field is marked deprecated upstream in favor of `gateways`, but still works at v1.8.1 (used by the upstream examples).
- A public host name that you delete never comes back on a pool. Do not delete and recreate the gateway service if clients depend on the host name.

## Upstream sources (tag `v1.8.1`, `v1.4.1`)

- agentgateway: `examples/mcp-keyed-rate-limit/config.yaml`, `examples/mcp-authorization/config.yaml`, `Dockerfile` (entrypoint `/app/agentgateway`), `crates/agentgateway-app/src/lib.rs` (`-c/--config` takes the config text), `crates/agentgateway/src/config.rs` (`shellexpand::full`), `crates/agentgateway/src/http/apikey.rs`.
- terraform-mcp-server: `README.md`, `Dockerfile` (user 65532, entrypoint `/bin/terraform-mcp-server`), `pkg/cli/commands.go`, `pkg/mcp-mark3labs/http.go`.
