import json
import subprocess
from pathlib import Path
from typing import Any

import pytest
from conftest import CATALOG, CONTRACTS_DIR, INVENTORY

from modeltiers import catalog, inventory
from modeltiers.errors import CatalogError


def _never_run_wt_identity() -> str:
    raise AssertionError("wt-model identity list must not run when --catalog is given")


def _document() -> dict[str, Any]:
    return json.loads(CATALOG.read_text())


def test_the_fixture_catalog_indexes_by_name_and_by_lower_case_key() -> None:
    cat = catalog.parse_catalog(CATALOG.read_text())
    assert cat.by_name["minimax-m3"].key == "minimax/MiniMax-M3"
    assert cat.by_key["minimax/minimax-m3"].identity_name == "minimax-m3"
    assert cat.by_name["nomic-embed-text"].key is None
    assert cat.version == "fixture-1"
    assert len(cat.identities) == 6
    assert len(cat.notes) == 1


def test_every_golden_inventory_row_that_names_an_identity_is_a_row_of_that_identity() -> None:
    cat = catalog.parse_catalog(CATALOG.read_text())
    inv = inventory.parse_inventory(INVENTORY.read_text())
    for row in inv.rows:
        if row.identity_name == "":
            continue
        rows = cat.by_name[row.identity_name].rows
        assert (row.provider_id, row.model_name) in [(r.provider_id, r.model_name) for r in rows]
    (unmatched,) = [r for r in inv.rows if r.model_name == "gemma4:31b-mlx"]
    assert unmatched.identity_name == ""


def test_the_shipped_list_sample_parses() -> None:
    cat = catalog.parse_catalog((CONTRACTS_DIR / "identity-list.sample.json").read_text())
    assert len(cat.identities) == 2
    assert len(cat.notes) == 1


def test_a_document_without_notes_has_none() -> None:
    doc = _document()
    del doc["notes"]
    cat = catalog.parse_catalog(json.dumps(doc))
    assert cat.notes == ()


def test_an_unknown_schema_is_a_catalog_error() -> None:
    doc = _document()
    doc["schema"] = 2
    with pytest.raises(CatalogError, match="schema 2"):
        catalog.parse_catalog(json.dumps(doc))


def test_a_duplicate_identity_name_is_a_catalog_error() -> None:
    doc = _document()
    doc["identities"][1]["identity_name"] = doc["identities"][0]["identity_name"]
    with pytest.raises(CatalogError, match="duplicate identity_name"):
        catalog.parse_catalog(json.dumps(doc))


def test_two_keys_that_differ_only_in_case_are_a_catalog_error() -> None:
    doc = _document()
    doc["identities"][1]["models_dev_key"] = doc["identities"][0]["models_dev_key"].upper()
    with pytest.raises(CatalogError, match="models.dev keys read the same"):
        catalog.parse_catalog(json.dumps(doc))


def test_a_row_of_the_wrong_type_is_a_catalog_error() -> None:
    doc = _document()
    doc["identities"][0]["rows"][0]["provider_id"] = 7
    with pytest.raises(CatalogError, match=r"identities\[0\]\.rows\[0\]\.provider_id"):
        catalog.parse_catalog(json.dumps(doc))


def test_text_that_is_not_json_is_a_catalog_error() -> None:
    with pytest.raises(CatalogError, match="not JSON"):
        catalog.parse_catalog("not json")


def test_a_catalog_file_is_read_and_wt_is_not_run() -> None:
    cat = catalog.load_catalog(path=CATALOG, run_wt=_never_run_wt_identity)
    assert cat.version == "fixture-1"
    assert len(cat.identities) == 6


def test_without_a_file_the_runner_is_called() -> None:
    cat = catalog.load_catalog(path=None, run_wt=CATALOG.read_text)
    assert len(cat.identities) == 6


def test_a_missing_or_non_utf8_file_is_a_catalog_error(tmp_path: Path) -> None:
    with pytest.raises(CatalogError, match="cannot read"):
        catalog.load_catalog(path=tmp_path / "absent.json", run_wt=_never_run_wt_identity)
    saved = tmp_path / "catalog.json"
    saved.write_bytes(CATALOG.read_text().encode("utf-16"))
    with pytest.raises(CatalogError, match="is not UTF-8 text"):
        catalog.load_catalog(path=saved, run_wt=_never_run_wt_identity)


class FakeRun:
    """Stands in for subprocess.run: records each argv, then returns or raises."""

    def __init__(self, result: Any) -> None:
        self.result = result
        self.calls: list[list[str]] = []

    def __call__(self, argv: list[str], **kwargs: Any) -> Any:
        self.calls.append(argv)
        if isinstance(self.result, BaseException):
            raise self.result
        return self.result


def test_run_wt_identity_runs_exactly_identity_list_json(monkeypatch: pytest.MonkeyPatch) -> None:
    done = subprocess.CompletedProcess(["wt-model"], 0, stdout=CATALOG.read_text(), stderr="")
    fake = FakeRun(done)
    monkeypatch.setattr(subprocess, "run", fake)
    assert json.loads(catalog.run_wt_identity())["catalog_version"] == "fixture-1"
    assert fake.calls == [["wt-model", "identity", "list", "--json"]]


def test_wt_not_on_path_failing_or_hanging_is_a_catalog_error(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(subprocess, "run", FakeRun(FileNotFoundError("wt-model")))
    with pytest.raises(CatalogError, match="--catalog FILE"):
        catalog.run_wt_identity()
    done = subprocess.CompletedProcess(["wt-model"], 1, stdout="", stderr="identity.toml: bad\n")
    monkeypatch.setattr(subprocess, "run", FakeRun(done))
    with pytest.raises(CatalogError, match="exited 1: identity.toml: bad"):
        catalog.run_wt_identity()
    monkeypatch.setattr(subprocess, "run", FakeRun(subprocess.TimeoutExpired("wt-model", 60)))
    with pytest.raises(CatalogError, match="gave no answer"):
        catalog.run_wt_identity()
