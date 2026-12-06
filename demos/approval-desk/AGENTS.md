# Approval desk: agent instructions

## Rule

Ask the desk before any destructive or hard-to-undo action: deleting files or data, force push, dropping tables, deploying to production, spending money, changing permissions.

1. Call `request_approval(title, detail)`. Put the exact command in `detail`.
2. Poll `check_approval(id)` every few seconds.
3. Continue only on `approved`. On `denied`, stop and tell the user. On `pending` after a long wait, ask the user. Never retry a denied action.

## Configure the MCP server

Use the public URL of your deployed desk plus `/mcp`.

Claude Code:

```
claude mcp add --transport http approval-desk https://<desk-url>/mcp
# with DESK_TOKEN set:
claude mcp add --transport http approval-desk https://<desk-url>/mcp --header "Authorization: Bearer <token>"
```

Generic `.mcp.json`:

```json
{
  "mcpServers": {
    "approval-desk": {
      "type": "http",
      "url": "https://<desk-url>/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

Leave out `headers` when the desk runs open. Do not commit the token.

## Notes

- This is advice to the agent, not a security control.
- Requests live in memory. A desk restart loses them; request again.
