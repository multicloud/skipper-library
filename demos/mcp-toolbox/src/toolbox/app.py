"""MCP toolbox: a remote MCP server (streamable HTTP) at /mcp, behind a bearer token."""
import asyncio
import hashlib
import hmac
from datetime import datetime, timezone
from typing import Annotated, Literal

from mcp.server.fastmcp import Context, FastMCP
from mcp.server.transport_security import TransportSecuritySettings
from pydantic import Field
from starlette.requests import Request
from starlette.responses import JSONResponse

MAX_COUNT = 20
MAX_DELAY = 2.0  # seconds; the longest slow_count call is MAX_COUNT * MAX_DELAY = 40 s
MAX_TEXT = 10_000  # characters
MAX_BODY = 256 * 1024  # bytes; MAX_TEXT fully \u-escaped is about 120 KiB


def create_app(token: str | None = None):
  """Return the ASGI app. An unset or blank token raises RuntimeError (the server refuses to start)."""
  token = (token or "").strip()  # a stored secret often ends with a newline
  if not token:
    raise RuntimeError("TOOLBOX_TOKEN is not set. Store it as a Skipper secret named TOOLBOX_TOKEN and deploy again.")
  expected = f"Bearer {token}".encode()

  mcp = FastMCP(
    "mcp-toolbox",
    instructions="Small tools: the time, a text hash, and a slow counter that reports progress.",
    stateless_http=True,
    # SSE responses, not one JSON body: progress notifications must leave before the result.
    json_response=False,
    streamable_http_path="/mcp",
    # The Host header is the public hostname behind the proxy; the bearer token is the access control.
    transport_security=TransportSecuritySettings(enable_dns_rebinding_protection=False),
  )

  @mcp.tool()
  def time_now() -> str:
    """Return the current time in UTC (ISO 8601)."""
    return datetime.now(timezone.utc).isoformat(timespec="seconds")

  @mcp.tool()
  def hash_text(
    text: Annotated[str, Field(max_length=MAX_TEXT)],
    algorithm: Literal["sha256", "sha512"] = "sha256",
  ) -> str:
    """Return the hex digest of the UTF-8 text."""
    return hashlib.new(algorithm, text.encode()).hexdigest()

  @mcp.tool()
  async def slow_count(
    ctx: Context,
    count: Annotated[int, Field(ge=1, le=MAX_COUNT)] = 5,
    delay_seconds: Annotated[float, Field(ge=0, le=MAX_DELAY)] = 0.5,
  ) -> str:
    """Count to `count`, one step per `delay_seconds`, with one progress notification per step."""
    for step in range(1, count + 1):
      await asyncio.sleep(delay_seconds)
      await ctx.report_progress(step, total=count, message=f"counted {step} of {count}")
    return f"counted to {count}"

  @mcp.custom_route("/healthz", methods=["GET"])
  async def healthz(_: Request):
    return JSONResponse({"ok": True})

  return Guard(mcp.streamable_http_app(), expected)


class Guard:
  """Bearer check and body cap, as plain ASGI so the response stream passes through untouched.
  Everything except /healthz needs the token."""

  def __init__(self, app, expected: bytes) -> None:
    self.app = app
    self.expected = expected

  async def __call__(self, scope, receive, send):
    if scope["type"] == "lifespan" or (scope["type"] == "http" and scope["path"] == "/healthz"):
      return await self.app(scope, receive, send)
    if scope["type"] != "http":
      return  # no websocket routes
    supplied = dict(scope["headers"]).get(b"authorization", b"")
    if not hmac.compare_digest(supplied, self.expected):
      resp = JSONResponse({"error": "unauthorized"}, status_code=401, headers={"WWW-Authenticate": "Bearer"})
      return await resp(scope, receive, send)

    body, more = b"", True
    while more:
      message = await receive()
      if message["type"] == "http.disconnect":
        return
      body += message.get("body", b"")
      more = message.get("more_body", False)
      if len(body) > MAX_BODY:
        return await JSONResponse({"error": "body too large"}, status_code=413)(scope, receive, send)
    pending = [{"type": "http.request", "body": body, "more_body": False}]

    async def replay():
      return pending.pop() if pending else await receive()

    await self.app(scope, replay, send)
