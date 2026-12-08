import asyncio
import hashlib
import json
import socket
import subprocess
import sys
import threading
import time
from pathlib import Path

import pytest
import uvicorn
from mcp import ClientSession
from mcp.client.streamable_http import streamablehttp_client
from starlette.testclient import TestClient

from toolbox.app import MAX_BODY, MAX_TEXT, create_app

TOKEN = "test-s3cret"
AUTH = {"Authorization": f"Bearer {TOKEN}"}
H = {"Accept": "application/json, text/event-stream", "Content-Type": "application/json"}


def rpc(client, method, params=None, headers=None):
  body = {"jsonrpc": "2.0", "id": 1, "method": method, "params": params or {}}
  return client.post("/mcp", content=json.dumps(body), headers={**H, **(AUTH if headers is None else headers)})


def message(response):
  """The last JSON-RPC message of an SSE body."""
  assert response.status_code == 200, response.text
  return json.loads([l[5:] for l in response.text.splitlines() if l.startswith("data:")][-1])


def call(client, name, args):
  return message(rpc(client, "tools/call", {"name": name, "arguments": args}))["result"]


@pytest.fixture
def client():
  with TestClient(create_app(TOKEN)) as c:
    yield c


def test_healthz_is_open(client):
  assert client.get("/healthz").json() == {"ok": True}


@pytest.mark.parametrize("headers", [{}, {"Authorization": "Bearer wrong"}, {"Authorization": TOKEN},
                                     {"Authorization": b"Bearer \xff"}])
def test_mcp_needs_the_token(client, headers):
  assert rpc(client, "tools/list", headers=headers).status_code == 401


def test_tools_list(client):
  tools = message(rpc(client, "tools/list"))["result"]["tools"]
  assert {t["name"] for t in tools} == {"time_now", "hash_text", "slow_count"}


@pytest.mark.parametrize("host", ["toolbox.edge.example.com", "app.example.com:8443", "10.1.2.3:8000"])
def test_any_host_header_is_accepted(client, host):
  r = rpc(client, "tools/list", headers={**AUTH, "Host": host, "Origin": f"https://{host}"})
  assert r.status_code == 200, r.text


def test_time_and_hash(client):
  assert call(client, "time_now", {})["content"][0]["text"].endswith("+00:00")
  got = call(client, "hash_text", {"text": "abc"})["content"][0]["text"]
  assert got == hashlib.sha256(b"abc").hexdigest()


@pytest.mark.parametrize("name,args", [
  ("slow_count", {"count": 0}),
  ("slow_count", {"count": 21}),
  ("slow_count", {"delay_seconds": -1}),
  ("slow_count", {"delay_seconds": 2.1}),
  ("slow_count", {"delay_seconds": "nan"}),
  ("hash_text", {"text": "x" * (MAX_TEXT + 1)}),
  ("hash_text", {"text": "x", "algorithm": "md5"}),
])
def test_bounds(client, name, args):
  assert call(client, name, args)["isError"] is True


def test_body_cap(client):
  assert client.post("/mcp", content=b"x" * (MAX_BODY + 1), headers={**H, **AUTH}).status_code == 413


@pytest.mark.parametrize("token", [None, "", "   "])
def test_refuses_without_token(token):
  with pytest.raises(RuntimeError, match="TOOLBOX_TOKEN"):
    create_app(token)


def test_process_exits_without_token():
  src = Path(__file__).resolve().parents[1] / "src"
  p = subprocess.run([sys.executable, "-m", "toolbox"], env={"PYTHONPATH": str(src)},
                     capture_output=True, text=True, timeout=30)
  assert p.returncode == 1
  assert "TOOLBOX_TOKEN is not set" in p.stderr


def test_progress_arrives_spread_over_time():
  """A real server and the SDK client: TestClient would buffer the whole stream."""
  sock = socket.socket()
  sock.bind(("127.0.0.1", 0))
  server = uvicorn.Server(uvicorn.Config(create_app(TOKEN), log_level="warning"))
  thread = threading.Thread(target=server.run, kwargs={"sockets": [sock]}, daemon=True)
  thread.start()
  seen = []

  async def run():
    url = f"http://127.0.0.1:{sock.getsockname()[1]}/mcp"
    async with streamablehttp_client(url, headers=AUTH) as (read, write, _):
      async with ClientSession(read, write) as session:
        await session.initialize()

        async def on_progress(progress, total, msg):
          seen.append((progress, time.monotonic()))

        result = await session.call_tool("slow_count", {"count": 4, "delay_seconds": 0.3},
                                         progress_callback=on_progress)
        return result.content[0].text, time.monotonic()

  try:
    while not server.started:
      time.sleep(0.05)
    text, done = asyncio.run(run())
  finally:
    server.should_exit = True
    thread.join(10)
  assert text == "counted to 4"
  assert [p for p, _ in seen] == [1, 2, 3, 4]
  assert all(b - a > 0.15 for (_, a), (_, b) in zip(seen, seen[1:]))
  assert done - seen[0][1] > 0.6


def test_token_with_trailing_newline_is_stripped():
  from starlette.testclient import TestClient
  from toolbox.app import create_app
  with TestClient(create_app("s3cret\n")) as client:
    r = client.post("/mcp", headers={"Authorization": "Bearer s3cret", "Accept": "application/json, text/event-stream"},
                    json={"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}})
  assert r.status_code == 200
