import json

import pytest
from fastapi.testclient import TestClient

from desk.app import create_app

H = {"Accept": "application/json, text/event-stream", "Content-Type": "application/json"}


def rpc(client, method, params=None, id=1, headers=None):
  body = {"jsonrpc": "2.0", "id": id, "method": method, "params": params or {}}
  r = client.post("/mcp", content=json.dumps(body), headers={**H, **(headers or {})})
  return r


def call_tool(client, name, args, headers=None):
  r = rpc(client, "tools/call", {"name": name, "arguments": args}, headers=headers)
  assert r.status_code == 200, r.text
  return json.loads(r.json()["result"]["content"][0]["text"])


@pytest.fixture
def open_client():
  with TestClient(create_app(None)) as c:
    yield c


@pytest.fixture
def locked_client():
  with TestClient(create_app("s3cret")) as c:
    yield c


def test_healthz(open_client):
  assert open_client.get("/healthz").json() == {"ok": True}


def test_rest_approve_flow(open_client):
  store = open_client.app.state.store
  rid = store.request("rm -rf build", "clean")["id"]
  items = open_client.get("/api/approvals").json()
  assert items[0]["id"] == rid and items[0]["status"] == "pending"
  r = open_client.post(f"/decide/{rid}", data={"decision": "approved"})
  assert r.status_code == 200 and r.json()["status"] == "approved"
  assert store.get(rid)["decided_at"]
  # a decision is final
  r = open_client.post(f"/decide/{rid}", data={"decision": "denied"})
  assert r.json()["status"] == "approved"


def test_decide_errors(open_client):
  assert open_client.post("/decide/nope", data={"decision": "approved"}).status_code == 404
  rid = open_client.app.state.store.request("x")["id"]
  assert open_client.post(f"/decide/{rid}", data={"decision": "maybe"}).status_code == 400


def test_open_banner(open_client):
  assert "open desk: anyone with this URL can approve" in open_client.get("/").text


def test_mcp_tools_flow(open_client):
  names = {t["name"] for t in rpc(open_client, "tools/list").json()["result"]["tools"]}
  assert names == {"request_approval", "check_approval", "list_approvals"}
  made = call_tool(open_client, "request_approval", {"title": "drop db", "detail": "prod"})
  assert made["status"] == "pending"
  assert call_tool(open_client, "check_approval", {"id": made["id"]})["status"] == "pending"
  open_client.post(f"/decide/{made['id']}", data={"decision": "denied"})
  chk = call_tool(open_client, "check_approval", {"id": made["id"]})
  assert chk["status"] == "denied" and chk["decided_at"]
  listed = rpc(open_client, "tools/call", {"name": "list_approvals", "arguments": {}}).json()
  texts = [json.loads(c["text"]) for c in listed["result"]["content"]]
  assert texts[0]["id"] == made["id"]


def test_token_enforced_on_mcp(locked_client):
  assert rpc(locked_client, "tools/list").status_code == 401
  bad = rpc(locked_client, "tools/list", headers={"Authorization": "Bearer wrong"})
  assert bad.status_code == 401
  ok = rpc(locked_client, "tools/list", headers={"Authorization": "Bearer s3cret"})
  assert ok.status_code == 200


def test_token_enforced_on_page(locked_client):
  assert locked_client.get("/").status_code == 401
  assert locked_client.get("/api/approvals").status_code == 401
  assert locked_client.post("/decide/x", data={"decision": "approved"}).status_code == 401
  assert locked_client.get("/healthz").status_code == 200
  r = locked_client.get("/?token=wrong", follow_redirects=False)
  assert r.status_code == 401
  r = locked_client.get("/?token=s3cret", follow_redirects=False)
  assert r.status_code == 303
  assert "httponly" in r.headers["set-cookie"].lower()
  # the client keeps the cookie, so the page now loads without the banner
  page = locked_client.get("/")
  assert page.status_code == 200 and "open desk" not in page.text
