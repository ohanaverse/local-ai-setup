"""What calibration does to a run: the moves `docs/guides/12-model-tiers.md`
describes, over the golden fixtures. `aliases_calibrated.toml` is the fixture
`aliases.toml` after one pass: a declared key for the unresolved record,
marked `candidate = true` because no catalog identity carries it.
`catalog_calibrated.json` is the fixture catalog after the owner added an
identity for the unmatched row; the golden inventory is edited in the test to
name it, as wt would."""

import json
import tomllib
from collections.abc import Callable
from datetime import datetime, timedelta
from pathlib import Path
from typing import Any

import pytest
from conftest import ALIGN_MIN, CATALOG, FIXTURES, INVENTORY, T0, scaled_openrouter
from fakes import FakeFetcher, FakeResolver, Sleeps

from modeltiers import cli, fetch
from modeltiers.assign import NOTE_NO_ROWS
from modeltiers.loader import SourceSpecs

CALIBRATED = FIXTURES / "aliases_calibrated.toml"
CALIBRATED_CATALOG = FIXTURES / "catalog_calibrated.json"
CONTRACTS = FIXTURES / "contracts.toml"
RUN = ["run", "--inventory", str(INVENTORY), "--catalog", str(CATALOG)]
Answers = dict[str, list[bytes | Exception]]

MTPLX_WARNING = (
    "warning: provider mtplx probe status is partial; "
    "models it would have discovered may be absent from this run\n"
)

CATALOG_NOTE_WARNING = (
    "warning: catalog: identity: overlay /Users/user_name/.config/wt-model/identity.toml: "
    'entry "clef": evidence needs a date\n'
)

MEDGEMMA_WARNING = (
    "warning: catalog key google/medgemma-27b (identity medgemma-27b) is not a models.dev key "
    "in this run's data; its entry is written without a score\n"
)


def _deps(
    specs: SourceSpecs,
    answers: Answers,
    *,
    now: datetime = T0,
    aliases_path: Path = CALIBRATED,
    contracts_path: Path = CONTRACTS,
) -> cli.Deps:
    return cli.Deps(
        fetcher=FakeFetcher(answers),
        sleep=Sleeps(),
        resolver=FakeResolver(),
        vendors_path=FIXTURES / "vendors.toml",
        now=lambda: now,
        specs=specs,
        aliases_path=aliases_path,
        contracts_path=contracts_path,
        align_min=ALIGN_MIN,
    )


def _written(out: Path) -> dict[str, Any]:
    return tomllib.loads(out.read_text())


def _named_inventory(tmp_path: Path) -> Path:
    """The golden inventory after wt learned the identity the calibrated
    catalog adds: the gemma4 row names it."""
    doc = json.loads(INVENTORY.read_text())
    (row,) = [m for m in doc["models"] if m["model_name"] == "gemma4:31b-mlx"]
    row["identity_name"] = "gemma4-31b"
    path = tmp_path / "inventory.json"
    path.write_text(json.dumps(doc))
    return path


def _calibrated_run(tmp_path: Path) -> list[str]:
    return [
        "run",
        "--inventory",
        str(_named_inventory(tmp_path)),
        "--catalog",
        str(CALIBRATED_CATALOG),
    ]


def test_a_calibrated_run_leaves_nothing_unmatched_or_unresolved(
    specs: SourceSpecs,
    good_answers: Answers,
    out: Path,
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
) -> None:
    assert cli.main(_calibrated_run(tmp_path), deps=_deps(specs, good_answers)) == 0
    report = capsys.readouterr().out
    assert "catalog: fixture-2, 7 identities (6 with a models.dev key)\n" in report
    assert "identity: 8 rows: 7 with a models.dev key, 1 without a key, 0 unmatched\n" in report
    assert (
        "  ollama/gemma4:31b-mlx           gemma4-31b -> google/gemma-4-31b-it [inherited]\n"
        in report
    )
    assert (
        "unmatched: 0 (each needs an identity: wt-model identity add, "
        "or wt-model identity suggest)\n"
    ) in report
    assert "unresolved: 0 at or above a standard floor" in report
    doc = _written(out)
    # An array with no entries is absent from the file.
    assert "unmatched" not in doc
    assert "unresolved" not in doc
    # One entry per keyed identity (glm-5.3's two rows are one); the key-less
    # nomic identity is written nowhere.
    names = [m["identity_name"] for m in doc["models"]]
    assert len(names) == 6
    assert "gemma4-31b" in names
    assert "nomic-embed-text" not in names


def test_a_declared_key_becomes_a_candidate_with_both_gates_skipped(
    specs: SourceSpecs, good_answers: Answers, out: Path
) -> None:
    cli.main(RUN, deps=_deps(specs, good_answers))
    (entry,) = [c for c in _written(out)["candidates"] if c["canonical"] == "alibaba/qwen3.8-max"]
    assert entry["resolved_by"] == "alias"
    assert entry["tier"] == "standard"
    assert entry["confidence"] == "low"
    assert entry["votes"] == {"arena_agent": "standard"}
    assert entry["notes"] == [NOTE_NO_ROWS]
    # models.dev has no row for a declared key, so it knows neither of these.
    assert "tool_call" not in entry
    assert "context" not in entry
    assert "open_weights" not in entry


def test_the_calibrated_run_warns_only_of_the_catalog_and_the_probe(
    specs: SourceSpecs, good_answers: Answers, capsys: pytest.CaptureFixture[str]
) -> None:
    assert cli.main([*RUN, "--dry-run"], deps=_deps(specs, good_answers)) == 0
    captured = capsys.readouterr()
    # The fixture's catalog note, mtplx probe and catalog-key warnings, and
    # nothing from the alias file itself.
    assert captured.err == CATALOG_NOTE_WARNING + MTPLX_WARNING + MEDGEMMA_WARNING
    assert "MTPLX" not in captured.out


def test_a_row_the_catalog_gains_is_reported_added_with_its_tier(
    specs: SourceSpecs,
    good_answers: Answers,
    out: Path,
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
) -> None:
    # A file from before the catalog knew gemma4: the row is unmatched.
    assert cli.main(RUN, deps=_deps(specs, good_answers)) == 0
    assert [u["model_name"] for u in _written(out)["unmatched"]] == ["gemma4:31b-mlx"]
    capsys.readouterr()
    # The catalog gains the identity and wt names it on the row.
    later = T0 + timedelta(days=1)
    assert cli.main(_calibrated_run(tmp_path), deps=_deps(specs, good_answers, now=later)) == 0
    report = capsys.readouterr().out
    # The change report keys on identity_name: the new identity reads as
    # added with its tier, and the row leaving the unmatched list is a count.
    assert (
        "changes since 2026-10-12T15:58:00Z:\n"
        "  added: gemma4-31b unrated\n"
        "  unmatched rows: 0 (was 1)\n"
        "  confidence only: 0\n"
        "  candidates: 0 added, 0 removed, 0 changed tier\n"
        "  sources: modelsdev ok, openrouter ok, arena ok, epoch ok\n"
    ) in report
    doc = _written(out)
    assert doc["generated_at"] == "2026-10-13T15:58:00Z"
    assert "unmatched" not in doc
    (entry,) = [m for m in doc["models"] if m["identity_name"] == "gemma4-31b"]
    assert (entry["display"], entry["assessment"]["label"]) == ("-", "unrated")
    details = entry["details"]
    assert details["rows"] == ["ollama/gemma4:31b-mlx"]
    assert details["models_dev_key"] == "google/gemma-4-31b-it"
    assert (details["tier"], details["reason"]) == ("unrated", "no_votes")
    assert details["basis"] == "inherited"
    assert entry["attributes"]["open_weights"] is True
    assert "resolved_by" not in details


def _recalibrated(tmp_path: Path) -> Path:
    """The fixture contracts.toml after the owner accepts a moved vote: the
    two sentinels that pinned three deep votes now pin a standard
    intelligence index, and the version is new."""
    old = 'votes = { intelligence_index = "deep", arena_agent = "deep", eci = "deep" }'
    new = 'votes = { intelligence_index = "standard", arena_agent = "deep", eci = "deep" }'
    text = CONTRACTS.read_text()
    assert text.count(old) == 2
    path = tmp_path / "contracts.toml"
    path.write_text(text.replace(old, new).replace('"fixture-1"', '"fixture-2"'))
    return path


def test_editing_the_pinned_votes_is_what_clears_a_moved_sentinel(
    specs: SourceSpecs,
    good_answers: Answers,
    read_fixture: Callable[[str], bytes],
    out: Path,
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
) -> None:
    # Every intelligence index drops by a fifth, as in the sentinel tests.
    drifted = scaled_openrouter(read_fixture("openrouter.json"), 0.8)
    good_answers[fetch.OPENROUTER_URL] = [drifted]

    # The same data twice. With the old pins nothing is written.
    assert cli.main(RUN, deps=_deps(specs, good_answers)) == 3
    assert not out.exists()
    assert "sentinels: 2 of 4 FAILED\n" in capsys.readouterr().out
    # With the pins edited the run is clean and the file names the new version.
    deps = _deps(specs, good_answers, contracts_path=_recalibrated(tmp_path))
    assert cli.main(RUN, deps=deps) == 0
    assert "sentinels: 4 of 4 hold\n" in capsys.readouterr().out
    assert _written(out)["contracts_version"] == "fixture-2"
