import copy
from pathlib import Path
from typing import Any

from modeltiers import changes

PATH = Path("/config/local-ai/scores.toml")
STEADY = [
    "  confidence only: 0",
    "  candidates: 0 added, 0 removed, 0 changed tier",
    "  sources: modelsdev ok, openrouter ok, arena ok, epoch ok",
]


def test_with_no_existing_file_it_says_so_and_prints_the_full_table(
    document: dict[str, Any],
) -> None:
    lines = changes.change_lines(None, document, PATH)
    assert (
        lines[0]
        == "changes: no existing file at /config/local-ai/scores.toml; the full table follows"
    )
    assert lines[1] == "T  tier      conf    identity              models.dev key"
    assert lines[2] == "S  standard  high    glm-5.3               zhipuai/glm-5.3"
    assert lines[-1] == "candidates: 2 (list them with --candidates)"
    assert len(lines) == 1 + 9  # the changes line, then the whole table


def test_the_same_document_twice_reports_nothing(document: dict[str, Any]) -> None:
    assert changes.change_lines(document, document, PATH) == [
        "changes since 2026-10-12T15:58:00Z:",
        "  no model changed tier, was added or was removed",
        *STEADY,
    ]


def test_tier_changes_added_removed_and_unmatched_rows(document: dict[str, Any]) -> None:
    old = copy.deepcopy(document)
    models = {m["identity_name"]: m for m in old["models"]}
    models["glm-5.3"]["details"]["tier"] = "deep"  # was deep, is standard
    models["minimax-m3"]["assessment"]["confidence"] = "medium"  # the tier is the same
    old["models"].remove(models["medgemma-27b"])  # not in the old file: added
    old["models"].append(
        {"identity_name": "retired-model", "assessment": {"label": "deep", "confidence": "high"}}
    )
    new = copy.deepcopy(document)
    new["unmatched"].append({"provider_id": "ollama", "model_name": "left:1b"})
    assert changes.change_lines(old, new, PATH) == [
        "changes since 2026-10-12T15:58:00Z:",
        "  tier: glm-5.3 deep -> standard",
        "  added: medgemma-27b unrated",
        "  removed: retired-model (was deep)",
        "  unmatched rows: 2 (was 1)",
        "  confidence only: 1",
        "  candidates: 0 added, 0 removed, 0 changed tier",
        "  sources: modelsdev ok, openrouter ok, arena ok, epoch ok",
    ]


def test_candidate_changes_are_counts(document: dict[str, Any]) -> None:
    old = copy.deepcopy(document)
    old["candidates"][0]["tier"] = "deep"  # Opus 5.5 was deep, is marathon
    old["candidates"][1]["canonical"] = "Anthropic/Claude-Fable-5"  # the same key
    old["candidates"].append({"canonical": "openai/gpt-6-astra", "tier": "marathon"})
    new = copy.deepcopy(document)
    new["candidates"].append({"canonical": "xiaomi/mimo-v2.6-pro", "tier": "standard"})
    assert changes.change_lines(old, new, PATH)[-2] == (
        "  candidates: 1 added, 1 removed, 1 changed tier"
    )


def test_a_source_status_that_moved_shows_what_it_was(document: dict[str, Any]) -> None:
    new = copy.deepcopy(document)
    new["sources"]["arena"]["status"] = "stale"
    assert changes.change_lines(document, new, PATH)[-1] == (
        "  sources: modelsdev ok, openrouter ok, arena stale (was ok), epoch ok"
    )


def test_a_file_from_an_older_version_is_compared_by_the_fields_it_has(
    document: dict[str, Any],
) -> None:
    # A per-row tiers.toml-shaped document: no identity_name, no generated_at,
    # no sources, no candidates, no unmatched list.
    old = {
        "models": [
            {"provider_id": "ollama", "model_name": "glm-5.3:cloud", "tier": "standard"},
            {"provider_id": "ollama", "model_name": "minimax-m3:cloud"},
        ]
    }
    lines = changes.change_lines(old, document, PATH)
    assert lines[0] == "changes since an undated file:"
    # Every entry reads as removed or added by name, never tier against tier:
    # each old row keeps its own pair and its own tier, one line each.
    assert "  removed: ollama/glm-5.3:cloud (was standard)" in lines
    assert "  removed: ollama/minimax-m3:cloud (was ?)" in lines
    assert not [line for line in lines if line.strip().startswith("removed: ?")]
    assert all(
        line.startswith(("  added: ", "  removed: ", "  unmatched rows: ")) for line in lines[1:-3]
    )
    for name in ("glm-5.3", "deepseek-v4-pro-0813", "qwen3.8-27b", "medgemma-27b", "minimax-m3"):
        assert any(line.startswith(f"  added: {name} ") for line in lines)
    assert lines[-3:] == [
        "  confidence only: 0",  # no name is on both sides
        "  candidates: 2 added, 0 removed, 0 changed tier",
        "  sources: modelsdev ok (was ?), openrouter ok (was ?), arena ok (was ?), "
        "epoch ok (was ?)",
    ]

    # The same rows as the new side: each is added by its pair with the tier
    # its own top-level field gives it, and none collapses into one line.
    swapped = changes.change_lines(document, old, PATH)
    assert swapped[0] == "changes since 2026-10-12T15:58:00Z:"
    assert "  added: ollama/glm-5.3:cloud standard" in swapped
    assert "  added: ollama/minimax-m3:cloud ?" in swapped
    assert not [line for line in swapped if line.strip().startswith(("added: ?", "removed: ?"))]
    assert all(
        line.startswith(("  added: ", "  removed: ", "  unmatched rows: "))
        for line in swapped[1:-3]
    )
    for name in ("glm-5.3", "deepseek-v4-pro-0813", "qwen3.8-27b", "medgemma-27b", "minimax-m3"):
        assert any(line.startswith(f"  removed: {name} ") for line in swapped)


def test_a_shape_broken_file_is_compared_by_what_it_has(document: dict[str, Any]) -> None:
    # [models] as a single table reads as no models at all, and a string under
    # [sources.openrouter] is not a status table.
    old = {
        "generated_at": document["generated_at"],
        "models": {"a": 1},
        "sources": {"openrouter": "ok"},
    }
    lines = changes.change_lines(old, document, PATH)
    assert lines[0] == f"changes since {document['generated_at']}:"
    assert all(line.startswith(("  added: ", "  unmatched rows: ")) for line in lines[1:-3])
    assert lines[-1] == (
        "  sources: modelsdev ok (was ?), openrouter ok (was ?), arena ok (was ?), epoch ok (was ?)"
    )
