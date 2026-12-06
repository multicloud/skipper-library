"""FastAPI starter: health check, root info and in-memory CRUD under /items."""
import itertools
import os

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

VERSION = os.environ.get("APP_VERSION", "0.1.0")

app = FastAPI(title="fastapi-starter", version=VERSION)


class ItemIn(BaseModel):
    name: str = Field(min_length=1, max_length=100)
    note: str = Field(default="", max_length=1000)


class Item(ItemIn):
    id: int


_items: dict[int, Item] = {}
_ids = itertools.count(1)


@app.get("/healthz")
def healthz() -> dict:
    return {"status": "ok"}


@app.get("/")
def root() -> dict:
    return {
        "name": "fastapi-starter",
        "version": VERSION,
        "hint": "Try GET /items, POST /items, or open /docs.",
    }


@app.post("/items", response_model=Item, status_code=201)
def create_item(body: ItemIn) -> Item:
    item = Item(id=next(_ids), **body.model_dump())
    _items[item.id] = item
    return item


@app.get("/items", response_model=list[Item])
def list_items() -> list[Item]:
    return list(_items.values())


@app.get("/items/{item_id}", response_model=Item)
def get_item(item_id: int) -> Item:
    if item_id not in _items:
        raise HTTPException(status_code=404, detail="item not found")
    return _items[item_id]


@app.delete("/items/{item_id}", status_code=204)
def delete_item(item_id: int) -> None:
    if _items.pop(item_id, None) is None:
        raise HTTPException(status_code=404, detail="item not found")
