import json

import pytest
from fastapi.testclient import TestClient

from desk.app import COOKIE, create_app

H = {"Accept": "application/json, text/event-stream", "Content-Type": "application/json"}
AGENT = "agent-s3cret"
APPROVER = "approver-s3cret"


def rpc(client, method, params=None, id=1, headers=None):
  body = {"jsonrpc": "2.0", "id": id, "method": method, "params": params or {}}
  return client.post("/mcp", content=json.dumps(body), headers={**H, **(headers or {})})


def agent_hdr(token=AGENT):
  return {"Authorization": f"Bearer {token}"}


def call_tool(client, name, args):
  r = rpc(client, "tools/call", {"name": name, "arguments": args}, headers=agent_hdr())
  assert r.status_code == 200, r.text
  return json.loads(r.json()["result"]["content"][0]["text"])


@pytest.fixture
def client():
  with TestClient(create_app(AGENT, APPROVER)) as c:
    yield c


@pytest.fixture
def approver(client):
  """The same app, signed in as the human."""
  r = client.post("/login", data={"token": APPROVER}, follow_redirects=False)
  assert r.status_code == 303
  return client


def test_healthz_is_open(client):
  assert client.get("/healthz").json() == {"ok": True}


def test_agent_token_works_on_mcp_only(client):
  assert rpc(client, "tools/list").status_code == 401
  assert rpc(client, "tools/list", headers=agent_hdr("wrong")).status_code == 401
  ok = rpc(client, "tools/list", headers=agent_hdr())
  assert ok.status_code == 200
  names = {t["name"] for t in ok.json()["result"]["tools"]}
  assert names == {"request_approval", "check_approval", "list_approvals"}


def test_approver_token_rejected_on_mcp(client):
  assert rpc(client, "tools/list", headers=agent_hdr(APPROVER)).status_code == 401
  client.cookies.set(COOKIE, APPROVER)
  assert rpc(client, "tools/list").status_code == 401  # a valid cookie is not an agent credential


def test_agent_token_rejected_on_human_routes(client):
  rid = client.app.state.store.request("x")["id"]
  bearer = agent_hdr()
  assert client.get("/api/approvals", headers=bearer).status_code == 401
  assert client.get("/", headers=bearer).status_code == 401
  r = client.post(f"/decide/{rid}", data={"decision": "approved"}, headers=bearer)
  assert r.status_code == 401
  # the agent token as the cookie value
  client.cookies.set(COOKIE, AGENT)
  assert client.get("/api/approvals").status_code == 401
  assert client.post(f"/decide/{rid}", data={"decision": "approved"}).status_code == 401
  assert client.app.state.store.get(rid)["status"] == "pending"


def test_agent_cannot_approve_own_request(client):
  made = call_tool(client, "request_approval", {"title": "drop db"})
  r = client.post(f"/decide/{made['id']}", data={"decision": "approved"}, headers=agent_hdr())
  assert r.status_code == 401
  assert call_tool(client, "check_approval", {"id": made["id"]})["status"] == "pending"


def test_human_routes_need_login(client):
  assert client.get("/api/approvals").status_code == 401
  assert client.post("/decide/x", data={"decision": "approved"}).status_code == 401
  assert client.get("/healthz").status_code == 200


def test_login_page_and_flow(client):
  page = client.get("/")
  assert page.status_code == 401
  assert 'action="/login"' in page.text and 'method="post"' in page.text
  assert 'type="password"' in page.text and 'name="token"' in page.text
  assert APPROVER not in page.text
  bad = client.post("/login", data={"token": "wrong"}, follow_redirects=False)
  assert bad.status_code == 401 and "set-cookie" not in bad.headers
  assert client.post("/login", data={"token": AGENT}, follow_redirects=False).status_code == 401
  ok = client.post("/login", data={"token": APPROVER}, follow_redirects=False)
  assert ok.status_code == 303 and ok.headers["location"] == "/"
  cookie = ok.headers["set-cookie"].lower()
  assert "httponly" in cookie and "samesite=strict" in cookie and "secure" not in cookie
  home = client.get("/")
  assert home.status_code == 200 and "Approval desk" in home.text and "banner" not in home.text


def test_login_cookie_secure_behind_https_proxy(client):
  r = client.post("/login", data={"token": APPROVER}, follow_redirects=False,
                  headers={"X-Forwarded-Proto": "https"})
  assert r.status_code == 303 and "secure" in r.headers["set-cookie"].lower()


def test_query_string_token_is_ignored(client):
  for url in (f"/?token={APPROVER}", f"/api/approvals?token={APPROVER}"):
    r = client.get(url, follow_redirects=False)
    assert r.status_code == 401 and "set-cookie" not in r.headers
  rid = client.app.state.store.request("x")["id"]
  r = client.post(f"/decide/{rid}?token={APPROVER}", data={"decision": "approved"})
  assert r.status_code == 401
  r = client.post(f"/mcp?token={AGENT}", content="{}", headers=H)
  assert r.status_code == 401


def test_rest_approve_flow(approver):
  store = approver.app.state.store
  rid = store.request("rm -rf build", "clean")["id"]
  items = approver.get("/api/approvals").json()
  assert items[0]["id"] == rid and items[0]["status"] == "pending"
  r = approver.post(f"/decide/{rid}", data={"decision": "approved"})
  assert r.status_code == 200 and r.json()["status"] == "approved"
  assert store.get(rid)["decided_at"]


def test_decided_request_cannot_change(approver):
  rid = approver.app.state.store.request("x")["id"]
  assert approver.post(f"/decide/{rid}", data={"decision": "approved"}).json()["status"] == "approved"
  assert approver.post(f"/decide/{rid}", data={"decision": "denied"}).json()["status"] == "approved"
  assert call_tool(approver, "check_approval", {"id": rid})["status"] == "approved"


def test_decide_errors(approver):
  assert approver.post("/decide/nope", data={"decision": "approved"}).status_code == 404
  rid = approver.app.state.store.request("x")["id"]
  assert approver.post(f"/decide/{rid}", data={"decision": "maybe"}).status_code == 400


def test_mcp_tools_flow(approver):
  made = call_tool(approver, "request_approval", {"title": "drop db", "detail": "prod"})
  assert made["status"] == "pending"
  assert call_tool(approver, "check_approval", {"id": made["id"]})["status"] == "pending"
  approver.post(f"/decide/{made['id']}", data={"decision": "denied"})
  chk = call_tool(approver, "check_approval", {"id": made["id"]})
  assert chk["status"] == "denied" and chk["decided_at"]
  listed = rpc(approver, "tools/call", {"name": "list_approvals", "arguments": {}},
               headers=agent_hdr()).json()
  texts = [json.loads(c["text"]) for c in listed["result"]["content"]]
  assert texts[0]["id"] == made["id"]


@pytest.mark.parametrize("agent,approver_", [(None, None), ("", ""), ("  ", None)])
def test_unset_tokens_fail_closed_and_log_generated(agent, approver_, capsys):
  with TestClient(create_app(agent, approver_)) as c:
    out = capsys.readouterr().out.splitlines()
    gen = [line for line in out if line.startswith("desk: generated ")]
    assert len(gen) == 2
    suffix = " (set it as a stored secret to keep it across restarts)"
    a = gen[0].removeprefix("desk: generated DESK_AGENT_TOKEN=").removesuffix(suffix)
    h = gen[1].removeprefix("desk: generated DESK_APPROVER_TOKEN=").removesuffix(suffix)
    assert len(a) >= 43 and len(h) >= 43 and a != h
    # no open mode: nothing works without a credential
    assert rpc(c, "tools/list").status_code == 401
    assert c.get("/").status_code == 401
    assert c.get("/api/approvals").status_code == 401
    assert c.post("/decide/x", data={"decision": "approved"}).status_code == 401
    assert c.get("/healthz").status_code == 200
    # the logged values work, each on its own routes only
    assert rpc(c, "tools/list", headers=agent_hdr(a)).status_code == 200
    assert rpc(c, "tools/list", headers=agent_hdr(h)).status_code == 401
    assert c.get("/api/approvals", headers=agent_hdr(a)).status_code == 401
    assert c.post("/login", data={"token": a}, follow_redirects=False).status_code == 401
    assert c.post("/login", data={"token": h}, follow_redirects=False).status_code == 303
    assert c.get("/api/approvals").status_code == 200


def test_env_tokens_are_never_logged(capsys):
  with TestClient(create_app(AGENT, APPROVER)):
    pass
  out = capsys.readouterr().out
  assert AGENT not in out and APPROVER not in out and "generated" not in out


def test_only_the_missing_token_is_generated(capsys):
  with TestClient(create_app(AGENT, None)):
    pass
  out = capsys.readouterr().out
  assert "generated DESK_APPROVER_TOKEN=" in out and "generated DESK_AGENT_TOKEN" not in out
  assert AGENT not in out


def test_same_token_for_both_is_refused():
  with pytest.raises(ValueError):
    create_app("same", "same")


def test_non_ascii_credentials_are_401_not_500(client):
  raw = "caf\u00e9".encode("latin-1")
  r = client.post("/mcp", content="{}", headers={**H, "Authorization": b"Bearer " + raw})
  assert r.status_code == 401
  assert client.get("/api/approvals", headers={"Cookie": b"desk_approver=" + raw}).status_code == 401
  assert client.post("/login", data={"token": "caf\u00e9"}, follow_redirects=False).status_code == 401
