"""Approval desk: one FastAPI app serving an HTML page and an MCP endpoint at /mcp."""
import contextlib
import hmac
from urllib.parse import parse_qs

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import HTMLResponse, JSONResponse, RedirectResponse
from mcp.server.fastmcp import FastMCP
from mcp.server.transport_security import TransportSecuritySettings

from .store import Store

COOKIE = "desk_approver"
MAX_FORM = 4096  # bytes; a login or decision form is tiny


def _same(a: str, b: str) -> bool:
  # Bytes, so a non-ASCII header value is a mismatch and not a TypeError.
  return hmac.compare_digest(a.encode(), b.encode())


def _credential(name: str, supplied: str | None) -> str:
  """Return the token, or refuse to start. The desk never generates or prints a credential."""
  if supplied and supplied.strip():
    return supplied
  raise RuntimeError(f"{name} is not set. Store it as a Skipper secret named {name} and deploy again.")


def create_app(agent_token: str | None = None, approver_token: str | None = None) -> FastAPI:
  """Two credentials. The agent token is valid only on /mcp (Bearer). The approver token is valid
  only on the human routes (cookie set by POST /login). An unset or empty token raises RuntimeError (the desk refuses to start)."""
  agent_token = _credential("DESK_AGENT_TOKEN", agent_token)
  approver_token = _credential("DESK_APPROVER_TOKEN", approver_token)
  if _same(agent_token, approver_token):
    raise ValueError("DESK_AGENT_TOKEN and DESK_APPROVER_TOKEN must differ")
  store = Store()

  mcp = FastMCP(
    "approval-desk",
    instructions="Ask the desk for human approval before any destructive action.",
    stateless_http=True,
    json_response=True,
    streamable_http_path="/mcp",
    # The Host header is the public hostname behind the proxy; the desk is not a local-only server.
    transport_security=TransportSecuritySettings(enable_dns_rebinding_protection=False),
  )

  @mcp.tool()
  def request_approval(title: str, detail: str = "") -> dict:
    """Ask the human for approval. Returns an id; poll check_approval until it is not pending."""
    return store.request(title, detail)

  @mcp.tool()
  def check_approval(id: str) -> dict:
    """Return {id, status: pending|approved|denied, decided_at} for one request."""
    item = store.get(id)
    if item is None:
      return {"id": id, "status": "unknown", "decided_at": None}
    return {"id": id, "status": item["status"], "decided_at": item["decided_at"]}

  @mcp.tool()
  def list_approvals() -> list[dict]:
    """List all requests, newest first."""
    return store.all()

  mcp_app = mcp.streamable_http_app()

  @contextlib.asynccontextmanager
  async def lifespan(_: FastAPI):
    async with mcp.session_manager.run():
      yield

  app = FastAPI(lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
  app.state.store = store
  app.state.mcp = mcp

  def is_https(request: Request) -> bool:
    fwd = request.headers.get("x-forwarded-proto", "").split(",")[0].strip().lower()
    return fwd == "https" or request.url.scheme == "https"

  @app.middleware("http")
  async def guard(request: Request, call_next):
    path = request.url.path
    if path == "/healthz" or (path == "/login" and request.method == "POST"):
      return await call_next(request)
    if path == "/mcp" or path.startswith("/mcp/"):
      auth = request.headers.get("authorization", "")
      if not (auth.startswith("Bearer ") and _same(auth[7:], agent_token)):
        return JSONResponse({"error": "unauthorized"}, status_code=401,
                            headers={"WWW-Authenticate": "Bearer"})
      return await call_next(request)
    # Human routes: only the approver cookie counts. The agent token and ?token= are never read here.
    if not _same(request.cookies.get(COOKIE, ""), approver_token):
      if path == "/" and request.method == "GET":
        return HTMLResponse(LOGIN.replace("{{ERROR}}", ""), status_code=401)
      return JSONResponse({"error": "unauthorized"}, status_code=401)
    return await call_next(request)

  async def read_form(request: Request) -> dict:
    """Read a small form body. Refuse with 413 above MAX_FORM bytes, before it all sits in memory."""
    if int(request.headers.get("content-length", "0") or "0") > MAX_FORM:
      raise HTTPException(413, "body too large")
    raw = b""
    async for chunk in request.stream():
      raw += chunk
      if len(raw) > MAX_FORM:
        raise HTTPException(413, "body too large")
    return parse_qs(raw.decode(errors="replace"))

  @app.post("/login")
  async def login(request: Request):
    body = await read_form(request)
    supplied = (body.get("token") or [""])[0]
    if not _same(supplied, approver_token):
      return HTMLResponse(LOGIN.replace("{{ERROR}}", "<p class=\"err\">Wrong token.</p>"),
                          status_code=401)
    resp = RedirectResponse("/", status_code=303)
    resp.set_cookie(COOKIE, approver_token, httponly=True, samesite="strict",
                    secure=is_https(request), path="/")
    return resp

  @app.get("/healthz")
  def healthz():
    return {"ok": True}

  @app.get("/api/approvals")
  def api_approvals():
    return store.all()

  @app.post("/decide/{id}")
  async def decide(id: str, request: Request):
    body = await read_form(request)
    decision = (body.get("decision") or [request.query_params.get("decision", "")])[0]
    if decision not in ("approved", "denied"):
      raise HTTPException(400, "decision must be approved or denied")
    item = store.decide(id, decision)
    if item is None:
      raise HTTPException(404, "unknown id")
    return item

  @app.get("/", response_class=HTMLResponse)
  def index():
    return PAGE

  # Everything not matched above (the /mcp path) goes to the MCP app.
  app.mount("/", mcp_app)
  return app


PAGE = """<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Approval desk</title>
<style>
body{font-family:system-ui,sans-serif;margin:0;padding:12px;background:#f4f4f6;color:#111}
h1{font-size:1.3rem;margin:.2rem 0 .8rem}
.item{background:#fff;border-radius:12px;padding:14px;margin-bottom:12px;box-shadow:0 1px 3px #0003}
.item h2{font-size:1.1rem;margin:0 0 6px}
.item pre{white-space:pre-wrap;word-break:break-word;margin:0 0 10px;font-family:inherit}
.row{display:flex;gap:10px}
button{flex:1;font-size:1.25rem;padding:18px;border:0;border-radius:10px;color:#fff;font-weight:700}
.ok{background:#1b7f3b}.no{background:#b00020}
.done{opacity:.7}.tag{font-weight:700}
.approved .tag{color:#1b7f3b}.denied .tag{color:#b00020}
</style></head><body>
<h1>Approval desk</h1>
<div id="list">Loading...</div>
<script>
function esc(s){var d=document.createElement('div');d.textContent=s;return d.innerHTML}
function decide(id,d){
  fetch('/decide/'+encodeURIComponent(id),{method:'POST',
    headers:{'Content-Type':'application/x-www-form-urlencoded'},body:'decision='+d})
  .then(load)}
function render(items){
  var el=document.getElementById('list');
  if(!items.length){el.textContent='No requests yet.';return}
  el.innerHTML=items.map(function(i){
    var p=i.status==='pending';
    return '<div class="item '+(p?'':'done ')+i.status+'"><h2>'+esc(i.title)+'</h2>'+
      (i.detail?'<pre>'+esc(i.detail)+'</pre>':'')+
      (p?'<div class="row"><button class="ok" onclick="decide(\\''+i.id+'\\',\\'approved\\')">Approve</button>'+
         '<button class="no" onclick="decide(\\''+i.id+'\\',\\'denied\\')">Deny</button></div>'
        :'<div class="tag">'+esc(i.status)+'</div>')+'</div>'}).join('');
}
function load(){fetch('/api/approvals').then(function(r){if(r.status===401){location.reload();throw 0}return r.json()}).then(render).catch(function(){})}
load();setInterval(load,3000);
</script></body></html>
"""

LOGIN = """<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Approval desk: sign in</title>
<style>
body{font-family:system-ui,sans-serif;margin:0;padding:12px;background:#f4f4f6;color:#111}
h1{font-size:1.3rem;margin:.2rem 0 .8rem}
input,button{font-size:1.1rem;padding:14px;border-radius:10px;border:1px solid #888;width:100%;box-sizing:border-box;margin-bottom:10px}
button{background:#1b7f3b;color:#fff;border:0;font-weight:700}
.err{color:#b00020;font-weight:600}
</style></head><body>
<h1>Approval desk</h1>
{{ERROR}}
<form method="post" action="/login">
<input type="password" name="token" placeholder="Approver token" autocomplete="current-password" autofocus required>
<button type="submit">Sign in</button>
</form></body></html>
"""

