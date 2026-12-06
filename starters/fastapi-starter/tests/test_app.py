import pathlib
import sys

from fastapi.testclient import TestClient

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / "src"))

from app.main import app  # noqa: E402

client = TestClient(app)


def test_healthz():
    r = client.get("/healthz")
    assert r.status_code == 200
    assert r.json() == {"status": "ok"}


def test_root():
    body = client.get("/").json()
    assert body["name"] == "fastapi-starter"
    assert body["version"]
    assert body["hint"]


def test_crud():
    r = client.post("/items", json={"name": "a", "note": "n"})
    assert r.status_code == 201
    item = r.json()
    assert item["name"] == "a"
    assert client.get(f"/items/{item['id']}").json() == item
    assert item in client.get("/items").json()
    assert client.delete(f"/items/{item['id']}").status_code == 204
    assert client.get(f"/items/{item['id']}").status_code == 404
    assert client.delete(f"/items/{item['id']}").status_code == 404


def test_validation():
    assert client.post("/items", json={"name": ""}).status_code == 422
