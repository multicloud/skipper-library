## Terraform MCP
- MCP server `terraform` at https://<gateway-host>/mcp, key in env `MCP_API_KEY` (header `Authorization: Bearer`).
- Use it to look up Terraform modules and provider docs. Never type or print the key.
- Key changes: ask the user to run `skipper secret set MCP_API_KEY`. Set it BEFORE the first `skipper up`.
- Full guide: AGENTS.md.
