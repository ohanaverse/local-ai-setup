from collections.abc import Callable
from dataclasses import replace

import pytest
from conftest import FIXTURES

from modeltiers import aliases as aliases_mod
from modeltiers import identity, pipeline, report
from modeltiers.aliases import Alias, Aliases
from modeltiers.assign import NOTE_LARGEST, NOTE_LOCAL, NOTE_NO_ROWS
from modeltiers.catalog import Catalog, CatalogIdentity, CatalogRow
from modeltiers.contracts import Contracts, Sentinel
from modeltiers.errors import ConfigError
from modeltiers.loader import Sources
from modeltiers.pipeline import Assignment
from modeltiers.records import Inventory, InventoryRow, ModelsDevRow, ScoreRecord

MEDGEMMA_WARNING = (
    "catalog key google/medgemma-27b (identity medgemma-27b) is not a models.dev key "
    "in this run's data; its entry is written without a score"
)


def _entry(name: str, key: str, *rows: tuple[str, str]) -> CatalogIdentity:
    return CatalogIdentity(
        identity_name=name,
        identity_family=name,
        vendor="",
        models_dev_key=key,
        supersedes=(),
        checked_on="2026-11-29",
        evidence="fixture",
        source="shipped",
        rows=tuple(CatalogRow(provider_id, model_name, "") for provider_id, model_name in rows),
    )


def _gaining(catalog: Catalog, entry: CatalogIdentity) -> Catalog:
    return replace(catalog, identities=(*catalog.identities, entry))


def _naming(inventory: Inventory, model_name: str, identity_name: str) -> Inventory:
    """The golden inventory with one row naming another identity."""
    rows = tuple(
        replace(row, identity_name=identity_name) if row.model_name == model_name else row
        for row in inventory.rows
    )
    return replace(inventory, rows=rows)


def _with_rows(sources: Sources, change: Callable[[ModelsDevRow], ModelsDevRow]) -> Sources:
    """The golden sources with every models.dev row passed through `change`."""
    modelsdev = sources.modelsdev
    rows = tuple(change(row) for row in modelsdev.data.rows)
    return replace(sources, modelsdev=replace(modelsdev, data=replace(modelsdev.data, rows=rows)))


def _with_extra_rows(sources: Sources, *extra: ModelsDevRow) -> Sources:
    modelsdev = sources.modelsdev
    rows = (*modelsdev.data.rows, *extra)
    return replace(sources, modelsdev=replace(modelsdev, data=replace(modelsdev.data, rows=rows)))


def _tiers(result: Assignment) -> dict[str, tuple[str, str | None]]:
    return {m.identity.row.model_name: (m.verdict.tier, m.verdict.reason) for m in result.models}


def _identity_named(result: Assignment, name: str) -> pipeline.IdentityResult:
    (found,) = [i for i in result.identities if i.entry.identity_name == name]
    return found


# --- resolve_all ----------------------------------------------------------------


def test_every_inventory_row_gets_one_outcome_in_wt_order(
    inventory: Inventory, sources: Sources, fixture_aliases: Aliases, fixture_catalog: Catalog
) -> None:
    result = pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog)
    assert [(r.row.model_name, r.state, r.canonical) for r in result.rows] == [
        ("glm-5.3:cloud", "keyed", "zhipuai/glm-5.3"),
        ("deepseek-v4-pro:cloud", "keyed", "deepseek/deepseek-v4-pro-0813"),
        ("z-ai/glm-5.3", "keyed", "zhipuai/glm-5.3"),
        ("qwen3.8:27b-mlx", "keyed", "alibaba/qwen3.8-27b"),
        ("medgemma:27b", "keyed", "google/medgemma-27b"),
        ("minimax-m3:cloud", "keyed", "minimax/MiniMax-M3"),
        ("nomic-embed-text:latest", "keyless", None),
        ("gemma4:31b-mlx", "unmatched", None),
    ]
    assert [r.row.model_name for r in result.unmatched] == ["gemma4:31b-mlx"]
    assert [r.row.model_name for r in result.keyless] == ["nomic-embed-text:latest"]
    by_name = {r.row.model_name: r for r in result.rows}
    assert by_name["qwen3.8:27b-mlx"].basis == "inherited"
    assert by_name["minimax-m3:cloud"].notes == ()
    # The cloud row's own host row, canonical or not: the context gate reads it.
    assert by_name["minimax-m3:cloud"].host_row is not None
    assert by_name["minimax-m3:cloud"].host_row.context == 512000
    assert by_name["medgemma:27b"].host_row is None  # a local row
    assert result.warnings == (MEDGEMMA_WARNING,)


def test_the_three_sources_resolve_against_the_same_index(
    inventory: Inventory, sources: Sources, fixture_aliases: Aliases, fixture_catalog: Catalog
) -> None:
    result = pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog)
    assert [s.source for s in result.sources()] == ["openrouter", "arena", "epoch"]
    assert [(s.records, len(s.best), len(s.unresolved), s.ignored) for s in result.sources()] == [
        (6, 4, 1, 0),  # glm-5.3 and its :batch share a key; lfm has no key
        (6, 5, 1, 0),  # Qwen3.8 Max has no key in the fixture
        (6, 5, 0, 1),  # GPT-5 is ignored by the fixture aliases
    ]
    assert result.arena.best["zhipuai/glm-5.3"].record.effort == "max"
    assert result.arena.best["deepseek/deepseek-v4-pro-0813"].resolved_by == "alias"
    assert result.epoch.best["minimax/minimax-m3"].canonical == "minimax/MiniMax-M3"
    assert [r.source_id for r in result.openrouter.unresolved] == ["liquid/lfm-2.5-2.6b:free"]
    assert result.index.spelling("ZHIPUAI/GLM-5.3") == "zhipuai/glm-5.3"


def test_the_inventory_half_of_aliases_toml_is_not_read(
    inventory: Inventory, sources: Sources, fixture_aliases: Aliases, fixture_catalog: Catalog
) -> None:
    # The fixture aliases name the deepseek and nomic rows; without them the
    # catalog still joins both rows the same way.
    def outcomes(aliases: Aliases) -> list[tuple[str, str | None]]:
        result = pipeline.resolve_all(inventory, sources, aliases, fixture_catalog)
        return [(r.state, r.canonical) for r in result.rows]

    assert outcomes(Aliases()) == outcomes(fixture_aliases)
    result = pipeline.resolve_all(inventory, sources, Aliases(), fixture_catalog)
    assert result.epoch.ignored == 0


def test_an_unanchored_alias_is_a_config_error(
    inventory: Inventory, sources: Sources, fixture_catalog: Catalog
) -> None:
    unanchored = aliases_mod.build(
        [Alias("google/gemini-4-argon", inventory=(("ollama", "medgemma:27b"),))], []
    )
    with pytest.raises(ConfigError, match=r"\(google/gemini-4-argon\): canonical is not a models"):
        pipeline.resolve_all(inventory, sources, unanchored, fixture_catalog)


def test_an_alias_id_absent_from_this_run_is_a_warning_not_an_error(
    inventory: Inventory, sources: Sources, fixture_catalog: Catalog
) -> None:
    stale = aliases_mod.build(
        [Alias("zhipuai/glm-5.3", arena=("GLM 5.3",), epoch=("GLM-5.3", "GLM 5.3 (retired)"))], []
    )
    result = pipeline.resolve_all(inventory, sources, stale, fixture_catalog)
    assert result.warnings == (
        "alias for zhipuai/glm-5.3 names epoch id 'GLM 5.3 (retired)', "
        "which is not in this run's epoch data",
        MEDGEMMA_WARNING,
    )
    assert result.epoch.best["zhipuai/glm-5.3"].resolved_by == "alias"


def test_a_declared_key_spelt_like_a_models_dev_key_is_refused(
    inventory: Inventory, sources: Sources, fixture_catalog: Catalog
) -> None:
    misspelt = aliases_mod.build([Alias("zhipuai/glm-5-3", epoch=("GLM-5.3",))], [])
    with pytest.raises(ConfigError, match="reads the same as the key zhipuai/glm-5.3"):
        pipeline.resolve_all(inventory, sources, misspelt, fixture_catalog)


def test_a_missing_key_is_warned_once_per_identity_and_cut_short(
    inventory: Inventory, sources: Sources, fixture_aliases: Aliases, fixture_catalog: Catalog
) -> None:
    long_key = "lab/" + "m" * 100
    extra = InventoryRow("ollama", "medgemma:27b-q8", "local", True, "medgemma-27b")
    grown = replace(inventory, rows=(*inventory.rows, extra))
    catalog = _gaining(fixture_catalog, _entry("long", long_key, ("ollama", "long:1b")))
    grown = replace(
        grown, rows=(*grown.rows, InventoryRow("ollama", "long:1b", "local", True, "long"))
    )
    result = pipeline.resolve_all(grown, sources, fixture_aliases, catalog)
    assert result.warnings == (
        MEDGEMMA_WARNING,
        f"catalog key {identity.shown(long_key)} (identity long) is not a models.dev key "
        "in this run's data; its entry is written without a score",
    )
    assert identity.shown(long_key).endswith("...")


# --- assign_all ---------------------------------------------------------------


def test_every_keyed_row_gets_a_tier_in_wt_order(assignment: Assignment) -> None:
    assert [
        (m.identity.row.model_name, m.verdict.tier, m.verdict.reason, m.evidence.confidence)
        for m in assignment.models
    ] == [
        ("glm-5.3:cloud", "standard", None, "high"),
        ("deepseek-v4-pro:cloud", "standard", None, "high"),
        ("z-ai/glm-5.3", "standard", None, "high"),
        ("qwen3.8:27b-mlx", "standard", None, "low"),
        ("medgemma:27b", "unrated", "no_votes", "none"),
        ("minimax-m3:cloud", "quick", None, "high"),
    ]
    # keyed, key-less and unmatched rows are the inventory without its native rows.
    found = assignment.identity
    assert len(assignment.models) + len(found.keyless) + len(found.unmatched) == 8
    assert [i.entry.identity_name for i in assignment.identities] == [
        "glm-5.3",
        "deepseek-v4-pro-0813",
        "qwen3.8-27b",
        "medgemma-27b",
        "minimax-m3",
    ]


def test_rows_of_one_identity_collapse_to_the_first_when_tiers_tie(
    assignment: Assignment,
) -> None:
    glm = _identity_named(assignment, "glm-5.3")
    assert glm.canonical == "zhipuai/glm-5.3"
    assert [r.identity.row.model_name for r in glm.rows] == ["glm-5.3:cloud", "z-ai/glm-5.3"]
    assert glm.chosen.identity.row.provider_id == "ollama"
    assert glm.chosen is glm.rows[0]
    assert glm.disagree is False
    assert report.disagreement_lines(assignment) == []
    # An identity of one row is that row.
    minimax = _identity_named(assignment, "minimax-m3")
    assert minimax.rows == (minimax.chosen,)


def test_rows_that_disagree_take_the_lowest_tier(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    """Ollama's cloud serves GLM-5.3 with 64000 tokens here, under the
    standard minimum and over the quick one; OpenRouter with 1048576."""

    def shrink(row: ModelsDevRow) -> ModelsDevRow:
        host = (row.provider, row.model_id) == ("ollama-cloud", "glm-5.3")
        return replace(row, context=64000) if host else row

    found = pipeline.resolve_all(
        inventory, _with_rows(sources, shrink), fixture_aliases, fixture_catalog
    )
    result = pipeline.assign_all(found, rule)
    glm = _identity_named(result, "glm-5.3")
    assert [r.verdict.tier for r in glm.rows] == ["quick", "standard"]
    assert glm.chosen.verdict.tier == "quick"
    assert glm.chosen.identity.row.model_name == "glm-5.3:cloud"
    assert glm.disagree
    assert report.disagreement_lines(result) == [
        "warning: identity glm-5.3: rows disagree (ollama/glm-5.3:cloud quick, "
        "openrouter/z-ai/glm-5.3 standard); the lowest, quick, is written"
    ]
    # The per-row results are still each row's own.
    assert _tiers(result)["z-ai/glm-5.3"] == ("standard", None)


def test_collapse_takes_keyed_rows_only(assignment: Assignment) -> None:
    assert pipeline.collapse(()) == ()
    row = InventoryRow("ollama", "gemma4:31b-mlx", "local", False)
    unmatched = replace(assignment.models[0], identity=identity.RowIdentity(row=row))
    with pytest.raises(ValueError, match="every model result is a keyed row"):
        pipeline.collapse((unmatched,))


def test_a_disagreement_line_names_at_most_four_rows(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    # Five more cloud rows of GLM-5.3 that no host lists, and one served with 64000.
    extra = [
        InventoryRow("openrouter", f"z-ai/glm-5.3-{n}", "cloud", True, "glm-5.3") for n in range(5)
    ]
    grown = replace(inventory, rows=(*inventory.rows, *extra))

    def shrink(row: ModelsDevRow) -> ModelsDevRow:
        host = (row.provider, row.model_id) == ("ollama-cloud", "glm-5.3")
        return replace(row, context=64000) if host else row

    found = pipeline.resolve_all(
        grown, _with_rows(sources, shrink), fixture_aliases, fixture_catalog
    )
    (line,) = report.disagreement_lines(pipeline.assign_all(found, rule))
    assert line == (
        "warning: identity glm-5.3: rows disagree (ollama/glm-5.3:cloud quick, "
        "openrouter/z-ai/glm-5.3 standard, openrouter/z-ai/glm-5.3-0 standard, "
        "openrouter/z-ai/glm-5.3-1 standard, and 3 more); the lowest, quick, is written"
    )


def test_a_local_row_and_a_cloud_row_of_one_identity_gate_on_the_cloud_rows_host_context(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    cloud = InventoryRow("ollama", "qwen3.8:27b-cloud", "cloud", True, "qwen3.8-27b")
    grown = replace(inventory, rows=(*inventory.rows, cloud))

    def served(context: int) -> Sources:
        # The host row has no canonical id: the key's own rows are unchanged.
        host = ModelsDevRow("ollama-cloud", "qwen3.8:27b", None, True, True, context)
        return _with_extra_rows(sources, host)

    narrow = pipeline.assign_all(
        pipeline.resolve_all(grown, served(64000), fixture_aliases, fixture_catalog), rule
    )
    qwen = _identity_named(narrow, "qwen3.8-27b")
    assert [r.identity.row.location for r in qwen.rows] == ["local", "cloud"]
    assert qwen.chosen.identity.row.model_name == "qwen3.8:27b-cloud"
    assert (qwen.chosen.verdict.tier, qwen.chosen.facts.context) == ("quick", 64000)
    assert qwen.chosen.verdict.notes == (
        "gate_context: standard needs 128000, context is 64000; lowered to quick",
    )
    assert qwen.rows[0].verdict.notes == (NOTE_LOCAL,)
    assert qwen.disagree

    # A host that serves enough: a tie, and the first row (the local one) wins.
    wide = pipeline.assign_all(
        pipeline.resolve_all(grown, served(262144), fixture_aliases, fixture_catalog), rule
    )
    qwen = _identity_named(wide, "qwen3.8-27b")
    assert [r.verdict.tier for r in qwen.rows] == ["standard", "standard"]
    assert qwen.chosen.identity.row.model_name == "qwen3.8:27b-mlx"
    assert not qwen.disagree


def test_a_local_only_identity_skips_the_context_gate(assignment: Assignment) -> None:
    qwen = _identity_named(assignment, "qwen3.8-27b")
    assert qwen.chosen.facts.context is None
    assert qwen.chosen.verdict.notes == (NOTE_LOCAL,)
    assert qwen.chosen.identity.basis == "inherited"


def test_a_cloud_row_with_no_host_row_keeps_the_largest_row_basis(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    unlisted = InventoryRow(
        "openrouter", "minimax/minimax-m3-unlisted", "cloud", True, "minimax-m3"
    )
    grown = replace(inventory, rows=(*inventory.rows, unlisted))
    found = pipeline.resolve_all(grown, sources, fixture_aliases, fixture_catalog)
    assert found.rows[-1].host_row is None
    result = pipeline.assign_all(found, rule)
    row = next(m for m in result.models if m.identity.row is unlisted)
    assert (row.facts.context, row.facts.context_basis) == (1048576, "largest_row")
    assert row.verdict.notes == (NOTE_LARGEST,)
    # The ollama row's host serves 512000: both pass quick, so the first wins.
    minimax = _identity_named(result, "minimax-m3")
    assert minimax.chosen.identity.row.model_name == "minimax-m3:cloud"


def test_a_keyed_identity_models_dev_lacks_is_unscored_and_warned(
    assignment: Assignment,
) -> None:
    medgemma = _identity_named(assignment, "medgemma-27b")
    assert medgemma.canonical == "google/medgemma-27b"
    chosen = medgemma.chosen
    assert (chosen.verdict.tier, chosen.verdict.reason) == ("unrated", "no_votes")
    assert chosen.verdict.notes == (NOTE_NO_ROWS,)
    assert (chosen.open_weights, chosen.facts.tool_call, chosen.aligned) == (None, None, None)
    assert assignment.identity.warnings == (MEDGEMMA_WARNING,)


def test_a_keyed_identity_with_models_dev_rows_and_no_scores_is_no_votes(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    gemma = _entry("gemma4-31b", "google/gemma-4-31b-it", ("ollama", "gemma4:31b-mlx"))
    found = pipeline.resolve_all(
        _naming(inventory, "gemma4:31b-mlx", "gemma4-31b"),
        sources,
        fixture_aliases,
        _gaining(fixture_catalog, gemma),
    )
    assert found.unmatched == ()
    result = pipeline.assign_all(found, rule)
    chosen = _identity_named(result, "gemma4-31b").chosen
    assert chosen.identity.canonical == "google/gemma-4-31b-it"
    assert chosen.open_weights is True
    assert chosen.facts.tool_call is True
    assert (chosen.verdict.tier, chosen.verdict.reason) == ("unrated", "no_votes")
    assert found.warnings == (MEDGEMMA_WARNING,)  # the key is a models.dev key


def test_a_keyless_identity_and_an_unmatched_row_hold_no_key_from_the_candidates(
    assignment: Assignment,
) -> None:
    assert [
        (c.canonical, c.verdict.tier, c.resolved_by, c.open_weights) for c in assignment.candidates
    ] == [
        ("anthropic/claude-opus-5-5", "marathon", "host", False),
        ("anthropic/claude-fable-5", "deep", "host", False),
    ]
    held = {m.identity.canonical.lower() for m in assignment.models if m.identity.canonical}
    assert not held & {c.canonical.lower() for c in assignment.candidates}
    # Neither the key-less row nor the unmatched one is a model.
    names = [m.identity.row.model_name for m in assignment.models]
    assert "nomic-embed-text:latest" not in names
    assert "gemma4:31b-mlx" not in names


def test_an_alias_declared_key_in_the_catalog_is_keyed(
    inventory: Inventory,
    sources: Sources,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    calibrated = aliases_mod.load_aliases(FIXTURES / "aliases_calibrated.toml")
    qwen_max = _entry("qwen3.8-max", "alibaba/qwen3.8-max", ("openrouter", "qwen/qwen3.8-max"))
    row = InventoryRow("openrouter", "qwen/qwen3.8-max", "cloud", True, "qwen3.8-max")
    found = pipeline.resolve_all(
        replace(inventory, rows=(*inventory.rows, row)),
        sources,
        calibrated,
        _gaining(fixture_catalog, qwen_max),
    )
    assert found.rows[-1].state == identity.KEYED
    assert found.rows[-1].canonical == "alibaba/qwen3.8-max"
    # The key is not a models.dev key, but an alias declares it: no warning for it.
    assert found.warnings == (MEDGEMMA_WARNING,)
    result = pipeline.assign_all(found, rule)
    chosen = _identity_named(result, "qwen3.8-max").chosen
    assert (chosen.verdict.tier, chosen.evidence.votes) == ("standard", {"arena_agent": "standard"})
    assert chosen.verdict.notes == (NOTE_NO_ROWS,)
    assert "alibaba/qwen3.8-max" not in [c.canonical for c in result.candidates]


def test_a_model_carries_its_votes_scores_and_the_best_records_effort(
    assignment: Assignment,
) -> None:
    glm = assignment.models[0]
    assert glm.evidence.votes == {
        "intelligence_index": "standard",
        "arena_agent": "standard",
        "eci": "standard",
    }
    assert glm.evidence.scores["coding_index"] == 74.8
    assert glm.evidence.efforts == {"arena_agent": "max"}
    # DeepSeek has no OpenRouter record in the fixture: two votes.
    deepseek = assignment.models[1]
    assert list(deepseek.evidence.votes) == ["arena_agent", "eci"]
    assert deepseek.evidence.efforts == {"arena_agent": "high"}


def test_context_comes_from_the_rows_own_host(assignment: Assignment) -> None:
    by_name = {m.identity.row.model_name: m for m in assignment.models}
    # The ollama-cloud row for minimax-m3 has no canonical id and serves
    # 512000; the key's only models.dev row (OpenRouter's) says 1048576.
    assert by_name["minimax-m3:cloud"].facts.context == 512000
    assert by_name["minimax-m3:cloud"].facts.notes == ()
    local = by_name["qwen3.8:27b-mlx"]
    assert (local.facts.tool_call, local.facts.context) == (True, None)
    assert local.verdict.notes == ("local build: served context unknown; context gate skipped",)


def test_a_local_row_is_rated_through_inheritance(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    """A local build takes its key's votes, tier and tool-calling flag: the
    row is `inherited` and rated, on a score no source gave under its name."""
    identity = pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog)
    by_name = {m.identity.row.model_name: m for m in pipeline.assign_all(identity, rule).models}
    local = by_name["qwen3.8:27b-mlx"]
    assert (local.identity.row.location, local.identity.basis) == ("local", "inherited")
    assert local.identity.canonical == "alibaba/qwen3.8-27b"
    # The key's one record is OpenRouter's `qwen/qwen3.8-27b`, joined by name.
    assert identity.openrouter.best["alibaba/qwen3.8-27b"].resolved_by == "normalized"
    assert local.evidence.votes == {"intelligence_index": "standard"}
    assert local.evidence.scores == {
        "intelligence_index": 33.7,
        "coding_index": 68.1,
        "agentic_index": 45.8,
    }
    assert (local.verdict.tier, local.verdict.reason) == ("standard", None)
    assert local.evidence.confidence == "low"  # one vote
    assert local.facts.tool_call is True  # the key's deepinfra row says so
    # With no inventory row the key is a candidate, with the same evidence.
    alone = pipeline.resolve_all(
        replace(inventory, rows=()), sources, fixture_aliases, fixture_catalog
    )
    (candidate,) = [
        c
        for c in pipeline.assign_all(alone, rule).candidates
        if c.canonical == local.identity.canonical
    ]
    assert candidate.evidence == local.evidence
    assert candidate.verdict.tier == local.verdict.tier
    # A local row whose key nothing scored inherits that too.
    medgemma = by_name["medgemma:27b"]
    assert (medgemma.identity.basis, medgemma.verdict.tier, medgemma.verdict.reason) == (
        "inherited",
        "unrated",
        "no_votes",
    )


def test_a_key_no_row_says_calls_tools_is_unrated_gate_tool_call(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    keys = {"minimax/MiniMax-M3", "alibaba/qwen3.8-27b"}
    mute = _with_rows(
        sources, lambda row: replace(row, tool_call=False) if row.canonical in keys else row
    )
    result = pipeline.assign_all(
        pipeline.resolve_all(inventory, mute, fixture_aliases, fixture_catalog), rule
    )
    by_name = {m.identity.row.model_name: m for m in result.models}
    cloud = by_name["minimax-m3:cloud"]
    assert (cloud.verdict.tier, cloud.verdict.reason) == ("unrated", "gate_tool_call")
    # The votes, the confidence and the tier before the gates are untouched.
    assert (cloud.evidence.pre_gate, cloud.evidence.confidence) == ("quick", "high")
    # A local build inherits the flag, and the gate with it.
    local = by_name["qwen3.8:27b-mlx"]
    assert local.facts.tool_call is False
    assert (local.verdict.tier, local.verdict.reason) == ("unrated", "gate_tool_call")
    assert local.evidence.pre_gate == "standard"
    # The sentinel check reads the pre-gate tier: MiniMax-M3 still holds.
    assert result.sentinels_ok
    assert _tiers(result)["glm-5.3:cloud"] == ("standard", None)


def test_a_host_under_the_quick_minimum_is_unrated_gate_context(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    def shrink(row: ModelsDevRow) -> ModelsDevRow:
        host = (row.provider, row.model_id) == ("ollama-cloud", "minimax-m3")
        return replace(row, context=16000) if host else row

    result = pipeline.assign_all(
        pipeline.resolve_all(
            inventory, _with_rows(sources, shrink), fixture_aliases, fixture_catalog
        ),
        rule,
    )
    cloud = next(m for m in result.models if m.identity.row.model_name == "minimax-m3:cloud")
    assert (cloud.verdict.tier, cloud.verdict.reason) == ("unrated", "gate_context")
    assert cloud.verdict.notes == (
        "gate_context: quick needs 32000, context is 16000; lowered to unrated",
    )
    assert cloud.evidence.pre_gate == "quick"
    assert result.sentinels_ok


def test_a_cloud_rows_own_host_context_decides_its_final_tier(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    """Two inventory rows of one key end in two tiers: Ollama's cloud serves
    GLM-5.3 with 64000 tokens here, OpenRouter with 1048576. The key's
    largest context, 1048576, would have left both at standard."""

    def shrink(row: ModelsDevRow) -> ModelsDevRow:
        host = (row.provider, row.model_id) == ("ollama-cloud", "glm-5.3")
        return replace(row, context=64000) if host else row

    identity = pipeline.resolve_all(
        inventory, _with_rows(sources, shrink), fixture_aliases, fixture_catalog
    )
    result = pipeline.assign_all(identity, rule)
    by_name = {m.identity.row.model_name: m for m in result.models}
    ollama, openrouter = by_name["glm-5.3:cloud"], by_name["z-ai/glm-5.3"]
    assert ollama.identity.canonical == openrouter.identity.canonical == "zhipuai/glm-5.3"
    assert ollama.evidence == openrouter.evidence
    assert max(row.context or 0 for row in identity.index.rows_for("zhipuai/glm-5.3")) == 1048576
    assert (ollama.facts.context, openrouter.facts.context) == (64000, 1048576)
    assert (ollama.verdict.tier, ollama.verdict.reason) == ("quick", None)
    assert ollama.verdict.notes == (
        "gate_context: standard needs 128000, context is 64000; lowered to quick",
    )
    assert (openrouter.verdict.tier, openrouter.verdict.notes) == ("standard", ())


def test_a_model_takes_open_weights_from_its_keys_rows(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    def closed(row: ModelsDevRow) -> ModelsDevRow:
        return replace(row, open_weights=False) if row.canonical == "zhipuai/glm-5.3" else row

    def result(data: Sources) -> dict[str, bool | None]:
        identity = pipeline.resolve_all(inventory, data, fixture_aliases, fixture_catalog)
        models = pipeline.assign_all(identity, rule).models
        return {m.identity.row.model_name: m.open_weights for m in models}

    assert result(sources)["glm-5.3:cloud"] is True
    # Every row of the key says closed: both inventory rows of the key do.
    shut = result(_with_rows(sources, closed))
    assert (shut["glm-5.3:cloud"], shut["z-ai/glm-5.3"]) == (False, False)
    assert shut["deepseek-v4-pro:cloud"] is True
    # A key with no models.dev rows says neither.
    assert shut["medgemma:27b"] is None

    # One row of the key is enough, whichever it is: first, last or between.
    glm = [row for row in sources.modelsdev.data.rows if row.canonical == "zhipuai/glm-5.3"]
    assert len(glm) >= 3
    for keep in (glm[0], glm[-1], glm[1]):

        def only(row: ModelsDevRow, keep: ModelsDevRow = keep) -> ModelsDevRow:
            return closed(row) if row is not keep else row

        assert result(_with_rows(sources, only))["glm-5.3:cloud"] is True


def test_candidates_are_keys_with_a_vote_and_no_inventory_row(assignment: Assignment) -> None:
    opus, fable = assignment.candidates
    # Opus 5.5's Arena lower bound is 0.1215; Fable 5's is 0.0767.
    assert (opus.evidence.base, opus.evidence.pre_gate) == ("deep", "marathon")
    assert (fable.evidence.base, fable.evidence.pre_gate) == ("deep", "deep")
    assert opus.facts.context == 1000000
    assert opus.verdict.notes == ("context is the largest among the key's models.dev rows",)


def test_candidates_are_ordered_by_rank_then_key(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    # No inventory: every scored key is a candidate.
    empty = replace(inventory, rows=())
    result = pipeline.assign_all(
        pipeline.resolve_all(empty, sources, fixture_aliases, fixture_catalog), rule
    )
    assert result.identities == ()
    assert [(c.verdict.tier, c.canonical) for c in result.candidates] == [
        ("marathon", "anthropic/claude-opus-5-5"),
        ("deep", "anthropic/claude-fable-5"),
        ("standard", "alibaba/qwen3.8-27b"),
        ("standard", "deepseek/deepseek-v4-pro-0813"),
        ("standard", "zhipuai/glm-5.3"),
        ("quick", "minimax/MiniMax-M3"),
    ]
    # The earliest resolution step among a key's records is the one written.
    assert [c.resolved_by for c in result.candidates] == [
        "host",
        "host",
        "normalized",
        "alias",
        "host",
        "normalized",
    ]


def test_unresolved_lists_only_records_at_or_above_a_standard_floor(
    assignment: Assignment,
) -> None:
    # Arena's "Qwen3.8 Max" (0.0235) is above -0.029; OpenRouter's lfm (8.4)
    # is under 33.0 and is only counted.
    assert [(r.source, r.source_id) for r in assignment.unresolved] == [("arena", "Qwen3.8 Max")]
    assert len(assignment.identity.openrouter.unresolved) == 1


def test_unresolved_keeps_one_record_per_id_in_source_then_score_order(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    def grown(name: str, *extra: ScoreRecord) -> Sources:
        result = getattr(sources, name)
        return replace(sources, **{name: replace(result, data=(*result.data, *extra))})

    sources = grown("openrouter", ScoreRecord("openrouter", "x/unknown", 40.0))
    sources = grown(
        "arena",
        ScoreRecord("arena", "Mystery", -0.01, effort="low"),
        ScoreRecord("arena", "Mystery", 0.04, effort="high"),  # the better effort row
        ScoreRecord("arena", "Too Low", -0.03),
    )
    sources = grown(
        "epoch", ScoreRecord("epoch", "Unknown A", 151.0), ScoreRecord("epoch", "Unknown B", 158.0)
    )
    result = pipeline.assign_all(
        pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog), rule
    )
    assert [(r.source, r.source_id, r.score) for r in result.unresolved] == [
        ("openrouter", "x/unknown", 40.0),
        ("arena", "Mystery", 0.04),
        ("arena", "Qwen3.8 Max", 0.023467932612357068),
        ("epoch", "Unknown B", 158.0),
        ("epoch", "Unknown A", 151.0),
    ]
    # Every unresolved record is still counted, listed or not.
    assert len(result.identity.arena.unresolved) == 4


def test_every_fixture_sentinel_holds(assignment: Assignment) -> None:
    assert assignment.sentinels_ok
    assert [(s.canonical, s.evidence.pre_gate) for s in assignment.sentinels] == [
        ("anthropic/claude-opus-5-5", "marathon"),
        ("anthropic/claude-fable-5", "deep"),
        ("zhipuai/glm-5.3", "standard"),
        ("minimax/MiniMax-M3", "quick"),  # written minimax/minimax-m3 in the file
    ]


def test_scaled_intelligence_indices_fail_a_sentinel_whose_tier_holds(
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
    assert not result.sentinels_ok
    fable = result.sentinels[1]
    assert fable.evidence.votes["intelligence_index"] == "standard"  # 49.6 * 0.8 = 39.68
    assert fable.evidence.pre_gate == "deep"  # standard, deep, deep: the median holds
    assert fable.problems == ("intelligence_index voted standard, pinned deep",)
    # GLM-5.3 at 35.84 still votes standard, and MiniMax has no index pinned.
    assert [s.ok for s in result.sentinels] == [False, False, True, True]


def test_a_sentinel_naming_an_unknown_key_is_a_config_error(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    unknown = Sentinel("anthropic/claude-fable-9", "deep", {})
    broken = replace(rule, sentinels=(*rule.sentinels, unknown))
    identity = pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog)
    with pytest.raises(
        ConfigError,
        match=r"contracts.toml: \[\[sentinels\]\] #5 \(anthropic/claude-fable-9\): not a canonical",
    ):
        pipeline.assign_all(identity, broken)


def test_a_sentinel_may_name_an_alias_declared_key(
    inventory: Inventory, sources: Sources, fixture_catalog: Catalog, rule: Contracts
) -> None:
    declared = aliases_mod.build([Alias("alibaba/qwen3.8-max", arena=("Qwen3.8 Max",))], [])
    pinned = Sentinel("alibaba/qwen3.8-max", "standard", {"arena_agent": "standard"})
    result = pipeline.assign_all(
        pipeline.resolve_all(inventory, sources, declared, fixture_catalog),
        replace(rule, sentinels=(pinned,)),
    )
    assert result.sentinels_ok
    (candidate,) = [c for c in result.candidates if c.canonical == "alibaba/qwen3.8-max"]
    # No models.dev rows: both gates skipped, tool_call and open_weights unknown.
    assert (candidate.facts.tool_call, candidate.open_weights) == (None, None)
    assert candidate.verdict.tier == "standard"
    assert candidate.verdict.notes == (
        "key has no models.dev rows; tool-calling and context gates skipped",
    )


# --- the aligned score ----------------------------------------------------------


def test_every_other_signal_is_fitted_over_the_keys_it_shares_with_the_index(
    assignment: Assignment,
) -> None:
    fits = assignment.alignment.fits
    # GLM-5.3, Opus 5.5 and Fable 5 have all three scores; no other key has
    # the index and another signal.
    assert [(fit.signal, fit.shared) for fit in fits.values()] == [("arena_agent", 3), ("eci", 3)]
    assert fits["eci"].slope == pytest.approx(1.0793, abs=1e-4)
    assert fits["eci"].typical_miss == pytest.approx(1.056, abs=1e-3)
    assert assignment.alignment.refused == {}


def test_a_model_is_aligned_on_the_scores_its_key_has(assignment: Assignment) -> None:
    by_name = {m.identity.row.model_name: m.aligned for m in assignment.models}
    glm = by_name["glm-5.3:cloud"]
    assert glm is not None
    assert (glm.score, glm.sources) == (44.3, ("intelligence_index", "arena_agent", "eci"))
    # Two rows of one key have one score.
    assert by_name["z-ai/glm-5.3"] == glm
    # No index of its own: the two translated scores alone.
    deepseek = by_name["deepseek-v4-pro:cloud"]
    assert deepseek is not None
    assert (deepseek.score, deepseek.sources) == (43.5, ("arena_agent", "eci"))
    # A local build takes its key's score, here the index alone.
    local = by_name["qwen3.8:27b-mlx"]
    assert local is not None
    assert (local.score, local.sources) == (33.7, ("intelligence_index",))
    # A key nothing scored has none.
    assert by_name["medgemma:27b"] is None
    assert [(c.canonical, c.aligned.score) for c in assignment.candidates if c.aligned] == [
        ("anthropic/claude-opus-5-5", 57.0),
        ("anthropic/claude-fable-5", 50.6),
    ]


def test_the_aligned_score_changes_no_tier(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> None:
    identity = pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog)
    fitted = pipeline.assign_all(identity, rule, min_shared=3)
    unfitted = pipeline.assign_all(identity, rule)  # the default minimum: nothing is fitted
    assert unfitted.alignment.fits == {}
    assert list(unfitted.alignment.refused) == ["arena_agent", "eci"]
    assert _tiers(fitted) == _tiers(unfitted)
    assert [c.verdict for c in fitted.candidates] == [c.verdict for c in unfitted.candidates]
    assert fitted.sentinels == unfitted.sentinels
    # With no line, only a model's own index is left.
    scores = {m.identity.row.model_name: m.aligned for m in unfitted.models}
    assert scores["deepseek-v4-pro:cloud"] is None
    glm = scores["glm-5.3:cloud"]
    assert glm is not None
    assert (glm.score, glm.sources) == (44.8, ("intelligence_index",))
