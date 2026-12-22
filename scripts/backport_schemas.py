#!/usr/bin/env python3
"""Copy named schemas from a newer keel-api spec into the vendored spec.

Use this when the client needs a few newer schemas but not everything else
that changed in the source document. Each named schema is replaced whole, with
its prose redacted. Nothing else in the vendored spec changes. `make
backport-schemas` runs this and records the source in SPEC_SOURCE.
"""

from __future__ import annotations

import argparse
import copy
import json
from pathlib import Path

from redact_openapi import redact

REF_PREFIX = "#/components/schemas/"


def references(value: object) -> set[str]:
    found: set[str] = set()
    if isinstance(value, dict):
        ref = value.get("$ref")
        if isinstance(ref, str):
            found.add(ref.removeprefix(REF_PREFIX))
        for child in value.values():
            found |= references(child)
    elif isinstance(value, list):
        for child in value:
            found |= references(child)
    return found


def backport(vendored: dict, source: dict, names: list[str]) -> dict:
    """Return a copy of vendored with the named schemas taken from source."""
    result = copy.deepcopy(vendored)
    schemas = result["components"]["schemas"]
    for name in names:
        if name not in source["components"]["schemas"]:
            raise ValueError(f"source has no schema {name}")
        replacement = copy.deepcopy(source["components"]["schemas"][name])
        redact(replacement, name)
        schemas[name] = replacement
    for name in names:
        missing = references(schemas[name]) - schemas.keys()
        if missing:
            raise ValueError(f"{name} refers to schemas not vendored: {sorted(missing)}")
    return result


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", required=True, type=Path)
    parser.add_argument("--vendored", required=True, type=Path)
    parser.add_argument("schemas", nargs="+")
    args = parser.parse_args()
    vendored = json.loads(args.vendored.read_text(encoding="utf-8"))
    source = json.loads(args.source.read_text(encoding="utf-8"))
    try:
        result = backport(vendored, source, args.schemas)
    except ValueError as error:
        parser.error(str(error))
    args.vendored.write_text(
        json.dumps(result, indent=2, ensure_ascii=False, allow_nan=False) + "\n",
        encoding="utf-8",
    )


if __name__ == "__main__":
    main()
