# Terraform MCP via agentgateway (agent guide)

This project has a Terraform registry MCP server behind an API-key gateway.

## Use it

- Endpoint: `https://<gateway-host>/mcp` (streamable HTTP). Get the host from `skipper ps` or the project owner.
- Auth: header `Authorization: Bearer <MCP_API_KEY>`. Read the key from the environment variable `MCP_API_KEY`. Never type, print, log or commit the value.
- Tools (registry only): `search_modules`, `get_module_details`, `search_provider_docs`, `get_provider_details`, `get_latest_provider_version`, `search_policies`. No private or workspace tools exist.
- Check the deployment with `KEY="$MCP_API_KEY" ./smoke.sh https://<gateway-host>`.

## Rules

- Create or rotate the key only with `skipper secret set MCP_API_KEY`. Ask the user to run it. The user types the value.
- Set the secret BEFORE the first `skipper up`.
- Do not add `MCP_API_KEY` to `compose.yaml` under `environment:`. The `secrets:` list of `gateway` injects it. Do not add it to `terraform`.
- Do not add `ports` to the `terraform` service. It stays private.
- Keep `mode: strict` in the apiKey policy. The upstream default `optional` lets requests without a key through.
- Use `$$MCP_API_KEY` (double `$`) in `compose.yaml` and `$MCP_API_KEY` in `config.yaml`.

## CLAUDE.md snippet

```markdown
## Terraform MCP
- MCP server `terraform` at https://<gateway-host>/mcp, key in env `MCP_API_KEY` (header `Authorization: Bearer`).
- Use it to look up Terraform modules and provider docs. Never type or print the key.
- Key changes: ask the user to run `skipper secret set MCP_API_KEY`.
```
