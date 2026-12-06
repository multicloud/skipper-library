"""In-memory approval store. Single process, lost on restart."""
import threading
import uuid
from datetime import datetime, timezone

MAX_ITEMS = 200


def _now() -> str:
  return datetime.now(timezone.utc).isoformat(timespec="seconds")


class Store:
  def __init__(self) -> None:
    self._lock = threading.Lock()
    self._items: dict[str, dict] = {}

  def request(self, title: str, detail: str = "") -> dict:
    item = {
      "id": uuid.uuid4().hex[:12],
      "title": title[:200],
      "detail": detail[:2000],
      "status": "pending",
      "created_at": _now(),
      "decided_at": None,
    }
    with self._lock:
      self._items[item["id"]] = item
      while len(self._items) > MAX_ITEMS:
        self._items.pop(next(iter(self._items)))
    return {"id": item["id"], "status": "pending"}

  def get(self, id: str) -> dict | None:
    with self._lock:
      item = self._items.get(id)
      return dict(item) if item else None

  def decide(self, id: str, status: str) -> dict | None:
    with self._lock:
      item = self._items.get(id)
      if item is None:
        return None
      if item["status"] == "pending":
        item["status"] = status
        item["decided_at"] = _now()
      return dict(item)

  def all(self) -> list[dict]:
    with self._lock:
      return [dict(i) for i in reversed(self._items.values())]
