"""The scores contract v1 (the file format wt's `internal/scores` parses),
checked here from the writer's side over the committed sample and the golden
run, so the two readers of `docs/contracts/scores.sample.toml` cannot drift:
wt's contract test asserts the sample's values, this one its rules."""

import copy
import json
import math
import re
import tomllib
from collections.abc import Mapping
from datetime import datetime
from typing import Any

import pytest
from conftest import CATALOG, SAMPLE

from modeltiers import output

MAX_BYTES = 16 << 20  # 16 MiB, the cap wt reads up to
SCORER = re.compile(r"[a-z0-9._-]{1,40}")
CONFIDENCE = frozenset({"high", "medium", "low", "none"})


def _is_number(value: Any) -> bool:
    return isinstance(value, int | float) and not isinstance(value, bool)


def _rfc3339(value: Any) -> bool:
    if not isinstance(value, str) or "T" not in value:
        return False
    try:
        return datetime.fromisoformat(value).tzinfo is not None
    except ValueError:
        return False


def _text(value: Any, most: int, *, least: int = 0) -> bool:
    """A string of `least` to `most` runes with no control character."""
    return isinstance(value, str) and least <= len(value) <= most and value.isprintable()


def _entry(number: int, entry: Mapping[str, Any], seen: set[str]) -> list[str]:
    where = f"models[{number}]"
    found: list[str] = []
    name = entry.get("identity_name")
    if not isinstance(name, str) or not name:
        found.append(f"{where}: identity_name is empty or not a string")
    elif name in seen:
        found.append(f"{where}: identity_name {name!r} is a duplicate")
    else:
        seen.add(name)
    if not _text(entry.get("display"), 12, least=1):
        found.append(f"{where}: display is not 1 to 12 printable runes")
    # A missing sort is allowed (Ruling P2); one that is present is a finite number.
    if "sort" in entry and not (_is_number(entry["sort"]) and math.isfinite(entry["sort"])):
        found.append(f"{where}: sort is not a finite number")
    assessment = entry.get("assessment", {})
    if not isinstance(assessment, Mapping):
        return [*found, f"{where}: assessment is not a table"]
    if "label" in assessment and not _text(assessment["label"], 24):
        found.append(f"{where}: label is over 24 runes or not printable")
    if "summary" in assessment and not _text(assessment["summary"], 120):
        found.append(f"{where}: summary is over 120 runes or not printable")
    if "confidence" in assessment and assessment["confidence"] not in CONFIDENCE:
        found.append(f"{where}: confidence is not one of {sorted(CONFIDENCE)}")
    attributes = entry.get("attributes", {})
    if not isinstance(attributes, Mapping):
        return [*found, f"{where}: attributes is not a table"]
    ceiling = attributes.get("context_ceiling")
    if "context_ceiling" in attributes and not (
        isinstance(ceiling, int) and not isinstance(ceiling, bool)
    ):
        found.append(f"{where}: context_ceiling is not an integer")
    return found


def check_contract(doc: Mapping[str, Any], *, text: str | None = None) -> list[str]:
    """Every way `doc` (and its `text`, when given) breaks Contract section 1."""
    found: list[str] = []
    if text is not None and len(text.encode()) >= MAX_BYTES:
        found.append("the file is 16 MiB or more")
    schema = doc.get("schema")
    if not (isinstance(schema, int) and not isinstance(schema, bool) and schema == 1):
        found.append("schema is not 1")
    scorer = doc.get("scorer")
    if not isinstance(scorer, str) or not SCORER.fullmatch(scorer):
        found.append("scorer is not [a-z0-9._-]{1,40}")
    if not _rfc3339(doc.get("generated_at")):
        found.append("generated_at is not an RFC 3339 time")
    for key in ("scorer_version", "catalog_version"):
        if key in doc and not isinstance(doc[key], str):
            found.append(f"{key} is not a string")
    models = doc.get("models", [])
    if not isinstance(models, list):
        return [*found, "models is not an array of tables"]
    seen: set[str] = set()
    for number, entry in enumerate(models):
        if not isinstance(entry, Mapping):
            found.append(f"models[{number}] is not a table")
            continue
        found.extend(_entry(number, entry, seen))
    return found


def test_the_committed_sample_satisfies_the_contract() -> None:
    text = SAMPLE.read_text()
    assert check_contract(tomllib.loads(text), text=text) == []


def test_the_golden_run_satisfies_the_contract(document: dict[str, Any]) -> None:
    assert check_contract(document, text=output.render(document)) == []


GOOD: dict[str, Any] = {
    "schema": 1,
    "scorer": "modeltiers",
    "generated_at": "2026-10-12T15:58:00Z",
    "models": [
        {
            "identity_name": "a",
            "display": "S1",
            "sort": 1.0,
            "attributes": {"context_ceiling": 8192},
            "assessment": {"label": "standard", "summary": "s", "confidence": "high"},
        },
        {"identity_name": "b", "display": "-"},
    ],
}


def _bad(path: tuple[Any, ...], value: Any) -> dict[str, Any]:
    doc = copy.deepcopy(GOOD)
    target: Any = doc
    for step in path[:-1]:
        target = target[step]
    target[path[-1]] = value
    return doc


def test_the_good_document_breaks_no_rule() -> None:
    assert check_contract(GOOD) == []
    # A scored entry with no sort is kept (Ruling P2): no violation.
    sortless = copy.deepcopy(GOOD)
    del sortless["models"][0]["sort"]
    assert check_contract(sortless) == []


@pytest.mark.parametrize(
    ("doc", "rule"),
    [
        (_bad(("models", 0, "display"), "S" * 13), "display"),
        (_bad(("models", 0, "display"), "S\x071"), "display"),
        (_bad(("models", 0, "sort"), float("nan")), "sort"),
        (_bad(("models", 0, "sort"), "1"), "sort"),
        (_bad(("models", 1, "identity_name"), "a"), "duplicate"),
        (_bad(("models", 1, "identity_name"), ""), "identity_name"),
        (_bad(("models", 0, "assessment", "label"), "l" * 25), "label"),
        (_bad(("models", 0, "assessment", "summary"), "s" * 121), "summary"),
        (_bad(("models", 0, "assessment", "confidence"), "certain"), "confidence"),
        (_bad(("models", 0, "attributes", "context_ceiling"), 8192.0), "context_ceiling"),
        (_bad(("scorer",), "Bad Name"), "scorer"),
        (_bad(("schema",), 2), "schema"),
        (_bad(("generated_at",), "yesterday"), "generated_at"),
    ],
    ids=[
        "display-13-runes",
        "display-control-character",
        "sort-nan",
        "sort-string",
        "duplicate-name",
        "empty-name",
        "label-25-runes",
        "summary-121-runes",
        "confidence-unknown",
        "context-ceiling-float",
        "scorer-bad-name",
        "schema-2",
        "generated-at-not-rfc3339",
    ],
)
def test_check_contract_flags_each_rule(doc: dict[str, Any], rule: str) -> None:
    (found,) = check_contract(doc)
    assert rule in found


def test_check_contract_flags_a_file_over_the_cap() -> None:
    assert check_contract(GOOD, text="x" * MAX_BYTES) == ["the file is 16 MiB or more"]


# The test equates "keyed" with "reached by a row" (it checks only `models_dev_key`); they coincide in the fixture because the catalog is aligned with the inventory — a future keyed-but-unreached fixture identity would make the test demand an entry the writer must omit.
def test_the_sample_has_one_entry_per_identity_with_a_key_reached_by_a_row() -> None:
    catalog = json.loads(CATALOG.read_text())
    keyed = [i["identity_name"] for i in catalog["identities"] if i["models_dev_key"]]
    assert "nomic-embed-text" not in keyed  # the fixture's one key-less identity
    sample = tomllib.loads(SAMPLE.read_text())
    assert [m["identity_name"] for m in sample["models"]] == keyed
    assert sample["catalog_version"] == catalog["catalog_version"]
