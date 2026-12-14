# MCP toolbox: agent instructions

## Layout

- `src/toolbox/app.py`: the MCP server, the bearer check and the limits.
- `tests/test_toolbox.py`: tests.
- `compose.yaml`: one service `toolbox`, port 8000, the only public service.
- `smoke.sh`: end-to-end check against `BASE_URL`.

## Deploy

1. Ask the user to store the secret `TOOLBOX_TOKEN` (`skipper secret set TOOLBOX_TOKEN`). Never type the value in a file, a command or a chat.
2. Run `skipper up --pool <pool>`. Keep the app name short.
3. Run `BASE_URL=https://<host> ./smoke.sh` with the token in `AGENT_TOKEN`. The user supplies it in the environment.

The server refuses to start without the secret. If it is down, tell the user to store `TOOLBOX_TOKEN`.

## Configure the MCP server

Both forms read the environment variable `TOOLBOX_TOKEN` on the user's machine. Before the client starts, the user exports it with the same value as the stored secret. `smoke.sh` takes that value as `AGENT_TOKEN`.

Claude Code:

```
claude mcp add --transport http mcp-toolbox https://<host>/mcp --header "Authorization: Bearer $TOOLBOX_TOKEN"
```

`.mcp.json` (Claude Code expands `${TOOLBOX_TOKEN}`; another client may need its own variable syntax):

```json
{
  "mcpServers": {
    "mcp-toolbox": {
      "type": "http",
      "url": "https://<host>/mcp",
      "headers": { "Authorization": "Bearer ${TOOLBOX_TOKEN}" }
    }
  }
}
```

The user runs the command: the shell expands the variable, and Claude Code stores the value on the user's machine. Do not ask for the value, and do not commit it.

## Add your own tool

- Add a `@mcp.tool()` function in `src/toolbox/app.py`. Put a hard upper bound on every input.
- Keep the bearer check. Pin exact versions in `requirements.txt`.
- Test: `uv run --python 3.13 --with-requirements requirements.txt --with pytest --with httpx python -m pytest tests -q`
- The platform never builds images. Build and push yourself (linux/amd64 and linux/arm64), keep the numeric `USER`, and pin the digest in `compose.yaml`.
