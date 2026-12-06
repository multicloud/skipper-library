# Approval desk: agent instructions

## Rule

Ask the desk before any destructive or hard-to-undo action: deleting files or data, force push, dropping tables, deploying to production, spending money, changing permissions.

1. Call `request_approval(title, detail)`. Put the exact command in `detail`.
2. Poll `check_approval(id)` every few seconds.
3. Continue only on `approved`. On `denied`, stop and tell the user. On `pending` after a long wait, ask the user. Never retry a denied action.

## Configure the MCP server

Use the public URL of your deployed desk plus `/mcp`. The desk is never open: `/mcp` always needs the agent token (`DESK_AGENT_TOKEN`) as a Bearer token. The user gives you this token. It is not the approver token. You do not need the approver token and must not ask for it.

Claude Code:

```
claude mcp add --transport http approval-desk https://<desk-url>/mcp --header "Authorization: Bearer <agent-token>"
```

Generic `.mcp.json`:

```json
{
  "mcpServers": {
    "approval-desk": {
      "type": "http",
      "url": "https://<desk-url>/mcp",
      "headers": { "Authorization": "Bearer <agent-token>" }
    }
  }
}
```

Do not commit the token.

## Notes

- The agent token works on `/mcp` only. You cannot approve your own request: `/decide` needs the human's approver token.
- Never read the desk's logs or env to find the approver token, and never approve for the human.
- The desk refuses to start without both stored secrets. If it is down, tell the user to store `DESK_AGENT_TOKEN` and `DESK_APPROVER_TOKEN`.
- Requests live in memory. A desk restart loses them; request again.
