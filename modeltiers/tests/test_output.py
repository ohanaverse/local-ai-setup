import re
import tomllib
from dataclasses import replace
from datetime import UTC, datetime, timedelta
from importlib import metadata
from pathlib import Path
from typing import Any

import pytest
from conftest import SAMPLE, T0, without_timestamps

from modeltiers import aliases as aliases_mod
from modeltiers import output, pipeline
from modeltiers.aliases import Alias, Aliases
from modeltiers.align import Aligned
from modeltiers.catalog import Catalog
from modeltiers.contracts import Contracts
from modeltiers.errors import OutputFileError
from modeltiers.loader import Sources
from modeltiers.pipeline import Assignment
from modeltiers.records import Inventory


def _models(doc: dict[str, Any]) -> dict[str, dict[str, Any]]:
    return {m["identity_name"]: m for m in doc["models"]}


def _alone(
    assignment: Assignment,
    inventory: Inventory,
    sources: Sources,
    name: str,
    **chosen: Any,
) -> dict[str, Any]:
    """The `[[models]]` entry the writer makes for one golden identity whose
    chosen row has `chosen` replaced: a hand-built case the fixtures lack."""
    result = next(r for r in assignment.identities if r.entry.identity_name == name)
    picked = replace(result.chosen, **chosen)
    alone = replace(assignment, identities=(replace(result, rows=(picked,), chosen=picked),))
    (entry,) = output.build_document(alone, inventory, sources, T0, catalog_version="v")["models"]
    return entry


def test_the_document_is_the_contract_sample_apart_from_timestamps(
    document: dict[str, Any],
) -> None:
    assert without_timestamps(output.render(document)) == without_timestamps(SAMPLE.read_text())
    # The sample's timestamps are the fixed T0, so the two are equal byte for byte.
    assert output.render(document) == SAMPLE.read_text()


def test_the_rendered_text_reads_back_as_the_same_document(document: dict[str, Any]) -> None:
    assert tomllib.loads(output.render(document)) == document


def test_tables_are_written_in_the_specs_order(document: dict[str, Any]) -> None:
    assert list(document) == [
        "schema",
        "scorer",
        "generated_at",
        "catalog_version",
        "contracts_version",
        "inventory",
        "sources",
        "alignment",
        "models",
        "candidates",
        "unmatched",
        "unresolved",
    ]
    headers = re.findall(r"^\[+[a-z._]+", output.render(document), re.MULTILINE)
    assert list(dict.fromkeys(headers)) == [
        "[inventory",
        "[inventory.providers",
        "[sources.modelsdev",
        "[sources.openrouter",
        "[sources.arena",
        "[sources.epoch",
        "[alignment",
        "[alignment.arena_agent",
        "[alignment.eci",
        "[[models",
        "[models.attributes",
        "[models.assessment",
        "[models.details",
        "[models.details.votes",
        "[models.details.efforts",
        "[models.details.scores",
        "[[candidates",
        "[candidates.votes",
        "[candidates.efforts",
        "[candidates.scores",
        "[[unmatched",
        "[[unresolved",
    ]
    glm = document["models"][0]
    assert list(glm) == [
        "identity_name",
        "identity_family",
        "display",
        "sort",
        "attributes",
        "assessment",
        "details",
    ]
    assert list(document["sources"]) == ["modelsdev", "openrouter", "arena", "epoch"]


def test_the_head_of_the_file(document: dict[str, Any]) -> None:
    assert document["schema"] == 1
    assert document["scorer"] == "modeltiers"
    assert "scorer_version" not in document  # build_document's default
    assert document["generated_at"] == "2026-10-12T15:58:00Z"
    assert document["catalog_version"] == "fixture-1"
    assert document["contracts_version"] == "fixture-1"
    assert document["inventory"] == {
        "registry": "/home/owner/.config/local-ai/registry.toml",
        "providers": {"mtplx": "partial", "ollama": "ok", "omlx": "ok"},
    }
    assert document["sources"]["arena"] == {
        "status": "ok",
        "fetched_at": "2026-10-12T15:58:00Z",
        "records": 6,
        "unresolved": 1,
        "attribution": "Arena (arena.ai), dataset lmarena-ai/leaderboard-dataset, CC BY 4.0",
    }
    # models.dev is the identity spine: nothing of it is "unresolved".
    assert "unresolved" not in document["sources"]["modelsdev"]


def test_the_stamp_is_rfc_3339_utc(document: dict[str, Any]) -> None:
    stamp = document["generated_at"]
    assert re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ", stamp)
    assert datetime.fromisoformat(stamp).utcoffset() == timedelta(0)
    assert datetime.fromisoformat(stamp) == T0.astimezone(UTC)


def test_a_rated_identity_has_every_part(document: dict[str, Any]) -> None:
    glm = _models(document)["glm-5.3"]
    assert glm["identity_family"] == "glm-5.3"
    assert (glm["display"], glm["sort"]) == ("S44", 44.3)
    assert glm["assessment"] == {
        "rated": True,
        "label": "standard",
        "summary": "score 44 (3 sources) · high confidence",
        "confidence": "high",
    }
    assert glm["attributes"] == {
        "open_weights": True,
        "tool_call": True,
        "context_ceiling": 1048576,
    }
    details = glm["details"]
    assert details["rows"] == ["ollama/glm-5.3:cloud", "openrouter/z-ai/glm-5.3"]
    assert details["models_dev_key"] == "zhipuai/glm-5.3"
    assert details["chosen_row"] == "ollama/glm-5.3:cloud"
    assert list(details) == [
        "models_dev_key",
        "rows",
        "chosen_row",
        "tier",
        "code",
        "basis",
        "aligned_score",
        "aligned_sources",
        "context",
        "context_basis",
        "card_kind",
        "card_url",
        "notes",
        "votes",
        "efforts",
        "scores",
    ]
    assert details["votes"] == {
        "intelligence_index": "standard",
        "arena_agent": "standard",
        "eci": "standard",
    }
    assert details["efforts"] == {"arena_agent": "max"}


def test_the_golden_entries(document: dict[str, Any]) -> None:
    models = _models(document)
    deepseek = models["deepseek-v4-pro-0813"]
    # A half, rounded away from zero (test_display_rounds_half_away_from_zero).
    assert (deepseek["display"], deepseek["sort"]) == ("S44", 43.5)
    qwen = models["qwen3.8-27b"]
    assert qwen["display"] == "S34"
    assert qwen["assessment"]["confidence"] == "low"
    assert qwen["assessment"]["summary"] == "score 34 (1 source) · low confidence"
    # A local build has no served context, but its key's models.dev rows give a
    # ceiling: a hint from the key, never the window the row is served at.
    assert qwen["attributes"] == {
        "open_weights": True,
        "tool_call": True,
        "context_ceiling": 262144,
    }
    assert "context" not in qwen["details"]
    minimax = models["minimax-m3"]
    # The largest of the key's rows (OpenRouter's), not the host row's 512000,
    # which is the window the cloud row is served at (details.context).
    assert minimax["attributes"]["context_ceiling"] == 1048576
    assert minimax["details"]["context"] == 512000
    assert qwen["details"]["basis"] == "inherited"
    assert (minimax["display"], minimax["assessment"]["label"]) == ("Q35", "quick")
    medgemma = models["medgemma-27b"]
    assert medgemma["display"] == "-"
    assert "sort" not in medgemma
    assert medgemma["assessment"] == {"rated": False, "label": "unrated", "confidence": "none"}
    assert (medgemma["details"]["tier"], medgemma["details"]["reason"]) == ("unrated", "no_votes")
    # The per-row notes are the verdict's: a key with no models.dev rows says
    # so; a cloud row matched to its host carries no identity note any more.
    assert medgemma["details"]["notes"] == [
        "key has no models.dev rows; tool-calling and context gates skipped"
    ]
    assert minimax["details"]["notes"] == []


def test_a_keyless_identity_is_written_nowhere_and_an_unmatched_row_is_listed(
    document: dict[str, Any],
) -> None:
    names = list(_models(document))
    assert "nomic-embed-text" not in names
    assert not [name for name in names if name.startswith("gemma4")]
    assert document["unmatched"] == [{"provider_id": "ollama", "model_name": "gemma4:31b-mlx"}]
    assert "unmapped" not in document
    # One entry per keyed identity: glm-5.3's two rows are one entry.
    assert names == ["glm-5.3", "deepseek-v4-pro-0813", "qwen3.8-27b", "medgemma-27b", "minimax-m3"]


def test_display_rounds_half_away_from_zero() -> None:
    assert output.round_half_away(44.5) == 45
    assert output.round_half_away(43.5) == 44
    assert output.round_half_away(33.7) == 34
    assert output.round_half_away(0.5) == 1
    assert output.round_half_away(-0.5) == -1
    assert output.round_half_away(0.49999999999999994) == 0  # under a half, read exactly
    assert round(44.5) == 44  # what the writer must not use
    assert output.display("S", 44.5) == "S45"
    assert output.display("-", 44.5) == "45"
    assert output.display("-", None) == "-"
    assert output.display("S", None) == "S"


def test_an_unrated_entry_with_a_score_writes_the_bare_number_and_is_not_rated(
    assignment: Assignment, inventory: Inventory, sources: Sources
) -> None:
    entry = _alone(
        assignment,
        inventory,
        sources,
        "medgemma-27b",
        aligned=Aligned(9.4, ("intelligence_index",)),
    )
    assert entry["display"] == "9"
    assert entry["sort"] == 9.4
    assert entry["assessment"]["rated"] is False
    assert entry["assessment"]["label"] == "unrated"
    assert entry["assessment"]["summary"] == "score 9 (1 source)"  # confidence none: left out


def test_a_rated_entry_with_no_aligned_score_writes_no_sort(
    assignment: Assignment, inventory: Inventory, sources: Sources
) -> None:
    # Ruling P2: the code alone, and no `sort`; wt keeps it and sorts it last.
    entry = _alone(assignment, inventory, sources, "qwen3.8-27b", aligned=None)
    assert entry["display"] == "S"
    assert "sort" not in entry
    assert entry["assessment"]["rated"] is True
    assert entry["assessment"]["summary"] == "low confidence"
    assert not {"aligned_score", "aligned_sources"} & set(entry["details"])


def test_a_statement_with_one_source_says_source_not_sources(document: dict[str, Any]) -> None:
    models = _models(document)
    assert "(1 source)" in models["qwen3.8-27b"]["assessment"]["summary"]
    assert "(2 sources)" in models["deepseek-v4-pro-0813"]["assessment"]["summary"]


def test_nested_tables_render_with_their_full_header(
    assignment: Assignment, inventory: Inventory, sources: Sources
) -> None:
    result = assignment.identities[0]
    odd = replace(result, entry=replace(result.entry, identity_name='glm "ß" 5.3'))
    doc = output.build_document(
        replace(assignment, identities=(odd,)), inventory, sources, T0, catalog_version="v"
    )
    text = output.render(doc)
    for header in ("votes", "efforts", "scores"):
        assert f"\n[models.details.{header}]\n" in text
    assert "\n[models.votes]" not in text
    assert tomllib.loads(text) == doc
    assert tomllib.loads(text)["models"][0]["identity_name"] == 'glm "ß" 5.3'


def test_an_empty_attributes_table_is_left_out(document: dict[str, Any]) -> None:
    # medgemma's key has no models.dev rows: nothing is known of it.
    assert "attributes" not in _models(document)["medgemma-27b"]
    text = output.render(document)
    medgemma = text.split('identity_name = "medgemma-27b"')[1].split("[[models]]")[0]
    assert "[models.attributes]" not in medgemma
    # An empty one handed to render is left out too; an empty votes is a bare header.
    doc = {"models": [{"identity_name": "x", "attributes": {}, "details": {"votes": {}}}]}
    rendered = output.render(doc)
    assert "[models.attributes]" not in rendered
    assert "[models.details.votes]\n" in rendered


def test_scorer_version_is_the_installed_package_version_or_absent(
    assignment: Assignment,
    inventory: Inventory,
    sources: Sources,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    assert output.scorer_version() == metadata.version("modeltiers")
    doc = output.build_document(
        assignment, inventory, sources, T0, catalog_version="v", scorer_version="0.9.0"
    )
    assert list(doc)[:4] == ["schema", "scorer", "scorer_version", "generated_at"]
    assert 'scorer = "modeltiers"\nscorer_version = "0.9.0"\n' in output.render(doc)

    def missing(name: str) -> str:
        raise metadata.PackageNotFoundError(name)

    monkeypatch.setattr(metadata, "version", missing)
    assert output.scorer_version() is None


def test_a_candidate_keeps_its_flat_shape(document: dict[str, Any]) -> None:
    opus = document["candidates"][0]
    assert list(opus) == [
        "canonical",
        "resolved_by",
        "tier",
        "code",
        "confidence",
        "open_weights",
        "tool_call",
        "context",
        "context_basis",
        "card_kind",
        "card_url",
        "aligned_score",
        "aligned_sources",
        "votes",
        "efforts",
        "notes",
        "scores",
    ]
    assert (opus["canonical"], opus["tier"], opus["code"]) == (
        "anthropic/claude-opus-5-5",
        "marathon",
        "M",
    )
    assert [c["canonical"] for c in document["candidates"]] == [
        "anthropic/claude-opus-5-5",
        "anthropic/claude-fable-5",
    ]
    assert document["unresolved"] == [
        {"source": "arena", "id": "Qwen3.8 Max", "score": 0.023467932612357068}
    ]


def test_a_key_with_no_models_dev_rows_has_no_tool_call_or_open_weights(
    document: dict[str, Any],
    inventory: Inventory,
    sources: Sources,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    # The catalog keys medgemma to a key the fixture models.dev lacks.
    medgemma = _models(document)["medgemma-27b"]
    assert medgemma["details"]["models_dev_key"] == "google/medgemma-27b"
    assert not {"context", "context_basis", "aligned_score", "card_url"} & set(medgemma["details"])
    # So does a key an alias declares, as a candidate.
    declared = aliases_mod.build([Alias("alibaba/qwen3.8-max", arena=("Qwen3.8 Max",))], [])
    assignment = pipeline.assign_all(
        pipeline.resolve_all(inventory, sources, declared, fixture_catalog), rule
    )
    document = output.build_document(assignment, inventory, sources, T0, catalog_version="v")
    (entry,) = [c for c in document["candidates"] if c["canonical"] == "alibaba/qwen3.8-max"]
    assert not {"tool_call", "open_weights", "context", "context_basis"} & set(entry)
    # Nothing unresolved is left at or above a floor: the array is absent.
    assert "unresolved" not in document
    assert "[[unresolved]]" not in output.render(document)


def test_a_stale_source_keeps_its_snapshots_own_time(
    assignment: Assignment, inventory: Inventory, sources: Sources
) -> None:
    stale = replace(sources, arena=replace(sources.arena, status="stale", fallback=True))
    document = output.build_document(
        assignment, inventory, stale, T0 + timedelta(days=7), catalog_version="v"
    )
    assert document["generated_at"] == "2026-10-19T15:58:00Z"
    assert document["sources"]["arena"]["status"] == "stale"
    assert document["sources"]["arena"]["fetched_at"] == "2026-10-12T15:58:00Z"


def test_write_then_read(document: dict[str, Any], tmp_path: Path) -> None:
    path = tmp_path / "new" / "dir" / "scores.toml"
    output.write_document(path, document)
    assert output.read_document(path) == document
    assert [p.name for p in path.parent.iterdir()] == ["scores.toml"]  # no temporary file left


def test_a_failed_write_leaves_the_old_file_and_no_temporary_file(
    document: dict[str, Any], tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    path = tmp_path / "scores.toml"
    path.write_text('generated_at = "old"\n')

    def broken(doc: dict[str, Any]) -> str:
        raise RuntimeError("disk full")

    monkeypatch.setattr(output, "render", broken)
    with pytest.raises(RuntimeError, match="disk full"):
        output.write_document(path, document)
    assert path.read_text() == 'generated_at = "old"\n'
    assert [p.name for p in tmp_path.iterdir() if p.name.startswith("scores.toml")] == [
        "scores.toml"
    ]


def test_reading_a_missing_file_names_the_run_command(tmp_path: Path) -> None:
    with pytest.raises(OutputFileError, match="cannot read .*scores.toml.*run `modeltiers run`"):
        output.read_document(tmp_path / "scores.toml")
    # A first run: no previous file is "no previous run", never an error.
    assert output.read_previous(tmp_path / "scores.toml") is None


def test_an_old_tiers_file_beside_the_output_is_not_read(tmp_path: Path) -> None:
    (tmp_path / "tiers.toml").write_text('generated_at = "2026-01-01T00:00:00Z"\n')
    assert output.read_previous(tmp_path / "scores.toml") is None
    assert (tmp_path / "tiers.toml").exists()


def test_a_file_that_is_not_toml_reads_as_absent_for_the_change_report(tmp_path: Path) -> None:
    path = tmp_path / "scores.toml"
    path.write_text("generated_at = \n")
    with pytest.raises(OutputFileError, match="is not TOML"):
        output.read_document(path)
    assert output.read_previous(path) is None


def test_a_file_that_is_not_utf8_reads_as_absent_for_the_change_report(
    tmp_path: Path,
) -> None:
    path = tmp_path / "scores.toml"
    path.write_bytes(b"\xff\xfe")
    with pytest.raises(OutputFileError, match="is not UTF-8 text"):
        output.read_document(path)
    assert output.read_previous(path) is None


def test_the_file_holds_each_fitted_line_so_a_score_can_be_worked_out_again(
    document: dict[str, Any],
) -> None:
    fits = document["alignment"]
    assert list(fits) == ["floor", "ceiling", "arena_agent", "eci"]
    # The lowest and highest index any fixture key has: Qwen3.8 27B and Opus 5.5.
    assert (fits["floor"], fits["ceiling"]) == (33.7, 57.6)
    assert list(fits["eci"]) == ["slope", "intercept", "shared", "typical_miss"]
    assert fits["eci"]["shared"] == 3
    # DeepSeek has no index: its score is the mean of its two translated scores.
    deepseek = _models(document)["deepseek-v4-pro-0813"]["details"]
    parts = []
    for name in deepseek["aligned_sources"]:
        line = fits[name]
        points = line["slope"] * deepseek["scores"][name] + line["intercept"]
        parts.append(min(max(points, fits["floor"]), fits["ceiling"]))
    assert deepseek["aligned_sources"] == ["arena_agent", "eci"]
    assert deepseek["aligned_score"] == round(sum(parts) / len(parts), 1) == 43.5
    assert tomllib.loads(output.render(document))["alignment"] == document["alignment"]


def test_an_entry_with_nothing_to_align_has_no_sort_and_no_fit_means_no_table(
    assignment: Assignment,
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    document = output.build_document(assignment, inventory, sources, T0, catalog_version="v")
    unscored = _models(document)["medgemma-27b"]
    assert "sort" not in unscored
    assert not {"aligned_score", "aligned_sources"} & set(unscored["details"])
    unfitted = pipeline.assign_all(
        pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog), rule
    )
    bare = output.build_document(unfitted, inventory, sources, T0, catalog_version="v")
    assert "alignment" not in bare
    assert "[alignment" not in output.render(bare)
