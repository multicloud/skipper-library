"""Approval desk: one FastAPI app serving an HTML page and an MCP endpoint at /mcp."""
import contextlib
import hmac
import os
from urllib.parse import parse_qs

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import HTMLResponse, JSONResponse, RedirectResponse
from mcp.server.fastmcp import FastMCP
from mcp.server.transport_security import TransportSecuritySettings

from .store import Store

COOKIE = "desk_token"


def create_app(token: str | None = None) -> FastAPI:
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

  @app.middleware("http")
  async def guard(request: Request, call_next):
    path = request.url.path
    if path == "/healthz" or not token:
      return await call_next(request)
    if path.startswith("/mcp"):
      auth = request.headers.get("authorization", "")
      if not (auth.startswith("Bearer ") and hmac.compare_digest(auth[7:], token)):
        return JSONResponse({"error": "unauthorized"}, status_code=401,
                            headers={"WWW-Authenticate": "Bearer"})
      return await call_next(request)
    supplied = request.query_params.get("token")
    if supplied is not None and hmac.compare_digest(supplied, token):
      resp = RedirectResponse(request.url.path, status_code=303)
      resp.set_cookie(COOKIE, token, httponly=True, samesite="strict",
                      secure=request.headers.get("x-forwarded-proto") == "https"
                      or request.url.scheme == "https")
      return resp
    if not hmac.compare_digest(request.cookies.get(COOKIE, ""), token):
      return HTMLResponse("<h1>401</h1><p>Open this desk with ?token=...</p>", status_code=401)
    return await call_next(request)

  @app.get("/healthz")
  def healthz():
    return {"ok": True}

  @app.get("/api/approvals")
  def api_approvals():
    return store.all()

  @app.post("/decide/{id}")
  async def decide(id: str, request: Request):
    body = parse_qs((await request.body()).decode(errors="replace"))
    decision = (body.get("decision") or [request.query_params.get("decision", "")])[0]
    if decision not in ("approved", "denied"):
      raise HTTPException(400, "decision must be approved or denied")
    item = store.decide(id, decision)
    if item is None:
      raise HTTPException(404, "unknown id")
    return item

  @app.get("/", response_class=HTMLResponse)
  def index():
    banner = "" if token else (
      '<div class="banner">open desk: anyone with this URL can approve '
      "&mdash; set DESK_TOKEN</div>")
    return PAGE.replace("{{BANNER}}", banner)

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
.banner{background:#b00020;color:#fff;padding:10px;border-radius:8px;margin-bottom:12px;font-weight:600}
.item{background:#fff;border-radius:12px;padding:14px;margin-bottom:12px;box-shadow:0 1px 3px #0003}
.item h2{font-size:1.1rem;margin:0 0 6px}
.item pre{white-space:pre-wrap;word-break:break-word;margin:0 0 10px;font-family:inherit}
.row{display:flex;gap:10px}
button{flex:1;font-size:1.25rem;padding:18px;border:0;border-radius:10px;color:#fff;font-weight:700}
.ok{background:#1b7f3b}.no{background:#b00020}
.done{opacity:.7}.tag{font-weight:700}
.approved .tag{color:#1b7f3b}.denied .tag{color:#b00020}
</style></head><body>
{{BANNER}}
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
function load(){fetch('/api/approvals').then(function(r){return r.json()}).then(render).catch(function(){})}
load();setInterval(load,3000);
</script></body></html>
"""

app = create_app(os.environ.get("DESK_TOKEN") or None)
