#!/usr/bin/env python3
"""Build catalog.json from every <shelf>/<entry>/entry.json. Run: python3 tools/gen_catalog.py [--check]."""
import json
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
SHELVES = ("demos", "starters", "blueprints")


def build():
  entries = []
  for shelf in SHELVES:
    for p in sorted((ROOT / shelf).glob("*/entry.json")):
      e = json.loads(p.read_text(encoding="utf-8"))
      e["path"] = p.parent.relative_to(ROOT).as_posix()
      e["compose"] = f'{e["path"]}/{e["compose"]}'
      entries.append(e)
  return {"version": 1, "entries": entries}


if __name__ == "__main__":
  text = json.dumps(build(), indent=2) + "\n"
  out = ROOT / "catalog.json"
  if "--check" in sys.argv:
    sys.exit(0 if out.exists() and out.read_text(encoding="utf-8") == text
             else "catalog.json is stale: run tools/gen_catalog.py")
  out.write_text(text, encoding="utf-8")
  print(f"{len(json.loads(text)['entries'])} entries")
