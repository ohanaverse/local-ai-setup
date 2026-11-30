from dataclasses import replace

from modeltiers import assign, identity, pipeline, report
from modeltiers.aliases import Aliases
from modeltiers.catalog import Catalog, CatalogIdentity
from modeltiers.contracts import Contracts, Sentinel
from modeltiers.identity import RowIdentity, SourceIdentity
from modeltiers.loader import Sources
from modeltiers.pipeline import Assignment, Identity
from modeltiers.records import Inventory, InventoryRow, ModelsDev


def _identity(*rows: RowIdentity) -> Identity:
    def empty(source: str) -> SourceIdentity:
        return SourceIdentity(source=source, records=0, best={}, unresolved=(), ignored=0)

    return Identity(
        index=identity.build_index(ModelsDev(rows=()), Aliases()),
        rows=rows,
        openrouter=empty("openrouter"),
        arena=empty("arena"),
        epoch=empty("epoch"),
        warnings=(),
    )


def _entry(name: str, key: str) -> CatalogIdentity:
    return CatalogIdentity(
        identity_name=name,
        identity_family=name,
        vendor="",
        models_dev_key=key,
        supersedes=(),
        checked_on="2026-11-29",
        evidence="fixture",
        source="shipped",
        rows=(),
    )


QWEN = _entry("qwen3.8-27b", "alibaba/qwen3.8-27b")
REMEDY = (
    "unmatched: {} (each needs an identity: wt-model identity add, or wt-model identity suggest)"
)


def test_an_empty_inventory_still_prints_every_section() -> None:
    assert report.identity_lines(_identity()) == [
        "identity: 0 rows: 0 with a models.dev key, 0 without a key, 0 unmatched",
        REMEDY.format(0),
    ]


def test_the_identity_section_counts_keyed_keyless_and_unmatched_rows(
    assignment: Assignment,
) -> None:
    assert report.identity_lines(assignment.identity) == [
        "identity: 8 rows: 6 with a models.dev key, 1 without a key, 1 unmatched",
        "  ollama/glm-5.3:cloud            glm-5.3 -> zhipuai/glm-5.3",
        "  ollama/deepseek-v4-pro:cloud    deepseek-v4-pro-0813 -> deepseek/deepseek-v4-pro-0813",
        "  openrouter/z-ai/glm-5.3         glm-5.3 -> zhipuai/glm-5.3",
        "  ollama/qwen3.8:27b-mlx          qwen3.8-27b -> alibaba/qwen3.8-27b [inherited]",
        "  ollama/medgemma:27b             medgemma-27b -> google/medgemma-27b [inherited]",
        "  ollama/minimax-m3:cloud         minimax-m3 -> minimax/MiniMax-M3",
        "  ollama/nomic-embed-text:latest  nomic-embed-text  (no models.dev key)",
        "  ollama/gemma4:31b-mlx           unmatched",
        REMEDY.format(1),
        "  ollama/gemma4:31b-mlx",
    ]


def test_an_unmatched_row_is_listed_with_the_remedy() -> None:
    row = InventoryRow("omlx", "m", "local", True, "gone")
    unmatched = RowIdentity(row, notes=("catalog has no identity 'gone'",))
    long = RowIdentity(
        InventoryRow("mtplx", "Youssofal/Qwen3.8-27B-MTPLX-Optimized-Quality", "local", True),
        entry=QWEN,
        canonical="alibaba/qwen3.8-27b",
    )
    lines = report.identity_lines(_identity(unmatched, long))
    assert lines == [
        "identity: 2 rows: 1 with a models.dev key, 0 without a key, 1 unmatched",
        # The name column is as wide as the longest name.
        "  omlx/m" + " " * 45 + "  unmatched [catalog has no identity 'gone']",
        "  mtplx/Youssofal/Qwen3.8-27B-MTPLX-Optimized-Quality  "
        "qwen3.8-27b -> alibaba/qwen3.8-27b [inherited]",
        REMEDY.format(1),
        "  omlx/m",
    ]


def test_the_review_list_is_gone(assignment: Assignment) -> None:
    lines = report.identity_lines(assignment.identity)
    assert not [line for line in lines if line.startswith("review:")]
    assert not [line for line in lines if "normalized" in line]


def test_unresolved_records_at_a_floor_are_named_and_the_rest_counted(
    assignment: Assignment,
) -> None:
    assert report.unresolved_lines(assignment) == [
        "unresolved: 1 at or above a standard floor "
        "(each needs an [[alias]] or an [[ignore]] in aliases.toml, "
        "or is left open until evidence identifies it)",
        "  arena  Qwen3.8 Max  0.0235",
        "  openrouter: 1 of 6 records unresolved, 0 ignored, 4 keys resolved",
        "  arena: 1 of 6 records unresolved, 0 ignored, 5 keys resolved",
        "  epoch: 0 of 6 records unresolved, 1 ignored, 5 keys resolved",
    ]


def test_sentinels_that_hold_are_one_line(assignment: Assignment) -> None:
    assert report.sentinel_lines(assignment) == ["sentinels: 4 of 4 hold"]


def test_a_failed_check_prints_every_sentinel_with_scores_votes_and_pins(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    scaled = tuple(replace(r, score=r.score * 0.8) for r in sources.openrouter.data)
    drifted = replace(sources, openrouter=replace(sources.openrouter, data=scaled))
    result = pipeline.assign_all(
        pipeline.resolve_all(inventory, drifted, fixture_aliases, fixture_catalog), rule
    )
    lines = report.sentinel_lines(result)
    assert lines[0] == "sentinels: 2 of 4 FAILED"
    # Fable 5: the vote moved, the tier did not.
    assert lines[6:11] == [
        "  FAIL  anthropic/claude-fable-5",
        "        scores:  intelligence_index 39.68, coding_index 76.5, agentic_index 50.7, "
        "arena_agent 0.0894, arena_agent_ci_lower 0.0767, eci 162.06",
        "        votes:   intelligence_index standard, arena_agent deep, eci deep; "
        "tier before the gates deep",
        "        pinned:  intelligence_index deep, arena_agent deep, eci deep; tier deep",
        "        differs: intelligence_index voted standard, pinned deep",
    ]
    # A sentinel that holds is printed too, without a `differs` line.
    assert lines[-4:] == [
        "  ok    minimax/MiniMax-M3",
        "        scores:  arena_agent -0.0695, arena_agent_ci_lower -0.0786, eci 146.95",
        "        votes:   arena_agent quick, eci quick; tier before the gates quick",
        "        pinned:  arena_agent quick, eci quick; tier quick",
    ]


def test_a_sentinel_with_no_record_prints_none(assignment: Assignment, rule: Contracts) -> None:
    absent = assign.check_sentinel(
        Sentinel("alibaba/qwen3.8-27b", "quick", {}), "alibaba/qwen3.8-27b", assign.weigh({}, rule)
    )
    lines = report.sentinel_lines(replace(assignment, sentinels=(absent,)))
    assert lines == [
        "sentinels: 1 of 1 FAILED",
        "  FAIL  alibaba/qwen3.8-27b",
        "        scores:  none",
        "        votes:   none; tier before the gates unrated",
        "        pinned:  none; tier quick",
        "        differs: tier before the gates is unrated, pinned quick",
    ]


def test_a_line_per_fitted_signal_and_a_warning_per_refused_one(
    assignment: Assignment,
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    assert report.alignment_lines(assignment) == [
        "alignment: arena_agent on 3 shared models, typical miss 1.1 points",
        "alignment: eci on 3 shared models, typical miss 1.1 points",
    ]
    assert report.alignment_warnings(assignment) == []
    unfitted = pipeline.assign_all(
        pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog), rule
    )
    assert report.alignment_lines(unfitted) == []
    assert report.alignment_warnings(unfitted) == [
        "alignment: arena_agent is in no aligned score: 3 models have both it and "
        "intelligence_index, under the minimum of 20",
        "alignment: eci is in no aligned score: 3 models have both it and "
        "intelligence_index, under the minimum of 20",
    ]
