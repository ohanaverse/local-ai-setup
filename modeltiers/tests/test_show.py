import ast
import copy
from datetime import timedelta
from pathlib import Path
from typing import Any

import pytest
from conftest import T0

from modeltiers import show
from modeltiers.pipeline import Assignment

ATTRIBUTION = [
    "modelsdev: models.dev (https://models.dev), MIT",
    "openrouter: Source: Artificial Analysis (artificialanalysis.ai) via OpenRouter "
    "(openrouter.ai/rankings).",
    "arena: Arena (arena.ai), dataset lmarena-ai/leaderboard-dataset, CC BY 4.0",
    "epoch: Epoch AI, 'Capabilities & benchmarking', https://epoch.ai/benchmarks, CC BY 4.0",
]

TABLE = [
    "T  tier      conf    identity              models.dev key",
    "S  standard  high    glm-5.3               zhipuai/glm-5.3",
    "S  standard  high    deepseek-v4-pro-0813  deepseek/deepseek-v4-pro-0813",
    "S  standard  low     qwen3.8-27b           alibaba/qwen3.8-27b",
    "-  unrated   none    medgemma-27b          google/medgemma-27b  (no_votes)",
    "Q  quick     high    minimax-m3            minimax/MiniMax-M3",
    "unmatched: 1 (rows with no catalog identity; wt-model identity suggest)",
    "  ollama/gemma4:31b-mlx",
]


def test_the_table_lists_one_line_per_identity_and_counts_the_candidates(
    document: dict[str, Any],
) -> None:
    assert show.table_lines(document) == [*TABLE, "candidates: 2 (list them with --candidates)"]


def test_the_table_lists_candidates_when_asked(document: dict[str, Any]) -> None:
    assert show.table_lines(document, candidates=True) == [
        *TABLE,
        "candidates: 2 (scored by a source, not in the inventory)",
        "M  marathon  high    anthropic/claude-opus-5-5",
        "D  deep      high    anthropic/claude-fable-5",
    ]


def test_an_empty_file_still_prints_a_table() -> None:
    assert show.table_lines({}, candidates=True) == [
        "T  tier      conf    identity  models.dev key",
        "unmatched: 0 (rows with no catalog identity; wt-model identity suggest)",
        "candidates: 0 (scored by a source, not in the inventory)",
    ]


def test_age_in_whole_days_and_the_warning_past_fourteen(document: dict[str, Any]) -> None:
    assert show.age_line(document, T0) == (
        "scores.toml generated 2026-10-12T15:58:00Z (0 days old), contracts fixture-1"
    )
    fourteen = T0 + timedelta(days=14, hours=23)
    assert show.age_days(document, fourteen) == 14
    assert show.stale_warning(document, fourteen) is None
    fifteen = T0 + timedelta(days=15)
    assert "(15 days old)" in show.age_line(document, fifteen)
    assert show.stale_warning(document, fifteen) == (
        "scores.toml is 15 days old; run `modeltiers run` to refresh it"
    )
    # A clock behind the file is not a negative age.
    assert show.age_days(document, T0 - timedelta(days=2)) == 0


def test_a_file_with_no_readable_date_has_no_age() -> None:
    for doc in ({}, {"generated_at": "last tuesday"}, {"generated_at": 20261012}):
        assert show.age_days(doc, T0) is None
        assert show.stale_warning(doc, T0) is None
    assert show.age_line({}, T0) == "scores.toml generated ? (of unknown age), contracts ?"


def test_attribution_lines_for_every_source_or_for_some(document: dict[str, Any]) -> None:
    assert show.attribution_lines(document) == ATTRIBUTION
    assert show.attribution_lines(document, {"epoch", "modelsdev"}) == [
        ATTRIBUTION[0],
        ATTRIBUTION[3],
    ]
    # An older file without the strings prints none rather than failing.
    assert show.attribution_lines({"sources": {"arena": {"status": "ok"}}}) == []
    assert show.attribution_lines({}) == []


GLM = [
    "glm-5.3",
    "  identity:    zhipuai/glm-5.3",
    "  rows:        ollama/glm-5.3:cloud, openrouter/z-ai/glm-5.3",
    "  chosen:      ollama/glm-5.3:cloud",
    "  tier:        standard (S)",
    "  confidence:  high, basis measured",
    "  summary:     score 44 (3 sources) · high confidence",
    "  votes:       intelligence_index standard, arena_agent standard, eci standard",
    "  scores:      intelligence_index 44.8, coding_index 74.8, agentic_index 53.1, "
    "arena_agent 0.0215, arena_agent_ci_lower 0.0143, eci 155.61",
    "  aligned:     44.3 (intelligence_index 44.8; arena_agent 0.0215 as 44.1; eci 155.61 as 44.1)",
    "  efforts:     arena_agent max",
    "  tool_call:   true",
    "  context:     1048576",
    "  open_weights: true",
]


def test_explain_by_a_pair_found_in_details_rows(document: dict[str, Any]) -> None:
    lines = show.explain_lines(document, "openrouter/z-ai/glm-5.3")
    assert lines == [*GLM, *ATTRIBUTION]
    # The one entry lists every row of the identity.
    assert "  rows:        ollama/glm-5.3:cloud, openrouter/z-ai/glm-5.3" in lines
    # The pair is exact: another case is not this row, and the key searches miss too.
    assert show.explain_lines(document, "Openrouter/Z-AI/glm-5.3") is None


def test_explain_by_identity_name(document: dict[str, Any]) -> None:
    assert show.explain_lines(document, "glm-5.3") == [*GLM, *ATTRIBUTION]


def test_explain_by_models_dev_key_in_any_case(document: dict[str, Any]) -> None:
    assert show.explain_lines(document, "ZhipuAI/GLM-5.3") == [*GLM, *ATTRIBUTION]


def test_a_pair_that_looks_like_a_key_is_tried_as_a_pair_first(document: dict[str, Any]) -> None:
    doc = copy.deepcopy(document)
    # An identity whose rows list a pair that spells another identity's key.
    doc["models"][4]["details"]["rows"].append("zhipuai/glm-5.3")  # minimax-m3
    lines = show.explain_lines(doc, "zhipuai/glm-5.3")
    assert lines is not None
    assert lines[0] == "minimax-m3"
    assert "  identity:    minimax/MiniMax-M3" in lines


def test_an_unmatched_row_does_not_shadow_the_models_dev_key(document: dict[str, Any]) -> None:
    doc = copy.deepcopy(document)
    # An [[unmatched]] row whose pair reads as a key other identities carry:
    # the key search answers first, the unmatched list is asked last.
    doc["unmatched"].append({"provider_id": "zhipuai", "model_name": "glm-5.3"})
    assert show.explain_lines(doc, "zhipuai/glm-5.3") == [*GLM, *ATTRIBUTION]


def test_explain_a_candidate_by_its_key_in_any_case(document: dict[str, Any]) -> None:
    assert show.explain_lines(document, "anthropic/Claude-Opus-5-5") == [
        "candidate anthropic/claude-opus-5-5",
        "  identity:    anthropic/claude-opus-5-5, resolved by host",
        "  tier:        marathon (M)",
        "  confidence:  high",
        "  votes:       intelligence_index deep, arena_agent deep, eci deep",
        "  scores:      intelligence_index 57.6, arena_agent 0.1433, "
        "arena_agent_ci_lower 0.1215, eci 167.33",
        "  aligned:     57.0 (intelligence_index 57.6; arena_agent 0.1433 as 56.7; eci 167.33 as 56.8)",
        "  efforts:     arena_agent high",
        "  tool_call:   true",
        "  context:     1000000",
        "  open_weights: false",
        "  note:        context is the largest among the key's models.dev rows",
        *ATTRIBUTION,
    ]


MEDGEMMA = [
    "medgemma-27b",
    "  identity:    google/medgemma-27b",
    "  rows:        ollama/medgemma:27b",
    "  chosen:      ollama/medgemma:27b",
    "  tier:        unrated (-), reason no_votes",
    "  confidence:  none, basis inherited",
    "  votes:       none",
    "  scores:      none",
    "  aligned:     none",
    "  efforts:     none",
    "  tool_call:   unknown",
    "  context:     unknown",
    "  note:        key has no models.dev rows; tool-calling and context gates skipped",
]


def test_explain_a_keyed_identity_with_no_score_prints_unrated_and_its_reason(
    document: dict[str, Any],
) -> None:
    # The catalog keyed it to a key models.dev lacks and nothing scored it.
    assert show.explain_lines(document, "ollama/medgemma:27b") == [*MEDGEMMA, ATTRIBUTION[0]]
    # Two votes, neither from OpenRouter: only its sources' lines are credited.
    deepseek = show.explain_lines(document, "ollama/deepseek-v4-pro:cloud")
    assert deepseek is not None
    assert deepseek[-3:] == [ATTRIBUTION[0], ATTRIBUTION[2], ATTRIBUTION[3]]


QWEN = [
    "qwen3.8-27b",
    "  identity:    alibaba/qwen3.8-27b",
    "  rows:        ollama/qwen3.8:27b-mlx",
    "  chosen:      ollama/qwen3.8:27b-mlx",
    "  tier:        standard (S)",
    "  confidence:  low, basis inherited",
    "  summary:     score 34 (1 source) · low confidence",
    "  votes:       intelligence_index standard",
    "  scores:      intelligence_index 33.7, coding_index 68.1, agentic_index 45.8",
    "  aligned:     33.7 (intelligence_index 33.7)",
    "  efforts:     none",
    "  tool_call:   true",
    "  context:     unknown",
    "  open_weights: true",
    "  note:        local build: served context unknown; context gate skipped",
]


def test_explain_a_local_build_rated_through_inheritance(document: dict[str, Any]) -> None:
    assert show.explain_lines(document, "ollama/qwen3.8:27b-mlx") == [
        *QWEN,
        ATTRIBUTION[0],
        ATTRIBUTION[1],
    ]


def test_explain_shows_the_assessment_summary_and_the_chosen_row(
    document: dict[str, Any],
) -> None:
    lines = show.explain_lines(document, "ollama/minimax-m3:cloud")
    assert lines is not None
    assert lines[0] == "minimax-m3"
    assert "  rows:        ollama/minimax-m3:cloud" in lines
    assert "  chosen:      ollama/minimax-m3:cloud" in lines
    assert "  summary:     score 35 (2 sources) · high confidence" in lines


def test_explain_an_unmatched_row_says_it_needs_an_identity(document: dict[str, Any]) -> None:
    assert show.explain_lines(document, "ollama/gemma4:31b-mlx") == [
        "ollama/gemma4:31b-mlx is unmatched: it has no catalog identity, so it is unrated.",
        "Add it with `wt-model identity add` (wt-model identity suggest lists candidates) "
        "and run `modeltiers run`.",
    ]
    # A key-less identity is written nowhere, so it is in the file nowhere.
    assert show.explain_lines(document, "ollama/nomic-embed-text:latest") is None


def test_explain_with_no_match_is_none(document: dict[str, Any]) -> None:
    assert show.explain_lines(document, "ollama/absent:cloud") is None
    assert show.explain_lines(document, "") is None
    assert show.explain_lines({}, "zhipuai/glm-5.3") is None


def test_an_entry_from_another_scorer_with_no_details_prints_question_marks_and_its_label() -> None:
    # Another scorer's entry: an assessment with a label, no modeltiers details.
    other = {"models": [{"identity_name": "their-model", "assessment": {"label": "standard"}}]}
    assert show.table_lines(other)[1] == "?  standard  ?       their-model  -"
    lines = show.explain_lines(other, "their-model")
    assert lines is not None
    assert lines[0] == "their-model"
    assert "  tier:        standard (?)" in lines
    assert "  confidence:  ?" in lines
    # It has no rows, chosen row or summary to show.
    assert not [line for line in lines if line.startswith(("  rows:", "  chosen:", "  summary:"))]


def test_a_shape_broken_file_prints_like_an_empty_one() -> None:
    # [models] as a single table, unmatched as a string and a non-table
    # candidate entry: compared by whatever they have, as an absent array.
    broken = {"models": {"a": 1}, "unmatched": "?", "candidates": [3]}
    assert show.table_lines(broken) == show.table_lines({})
    vote = {"models": [{"identity_name": "a/b", "details": {"votes": "high"}}]}
    assert "  votes:       high" in show.explain_lines(vote, "a/b")


def test_show_imports_nothing_of_the_package_but_the_constants() -> None:
    """`show` and `explain` work from the file alone: the module that prints
    them takes constants from `contracts` and the name of the anchor signal
    from `align`, and nothing from the pipeline, the sources or the writer."""
    assert show.__file__ is not None
    tree = ast.parse(Path(show.__file__).read_text())
    imported = {
        node.module
        for node in ast.walk(tree)
        if isinstance(node, ast.ImportFrom) and node.module and node.module.startswith("modeltiers")
    }
    assert imported == {"modeltiers.contracts", "modeltiers.align"}
    names = {
        alias.name
        for node in ast.walk(tree)
        if isinstance(node, ast.ImportFrom) and node.module == "modeltiers.align"
        for alias in node.names
    }
    assert names == {"ANCHOR"}
    assert not [
        alias.name
        for node in ast.walk(tree)
        if isinstance(node, ast.Import)
        for alias in node.names
        if alias.name.startswith("modeltiers")
    ]


def test_short_scores() -> None:
    assert [show.short(v) for v in (44.8, 0.02147446, -0.0695464, 150.0, 7, "x")] == [
        "44.8",
        "0.0215",
        "-0.0695",
        "150",
        "7",
        "x",
    ]


# --- sort and wide --------------------------------------------------------------


def _models(lines: list[str]) -> list[str]:
    """The identity column of the identity rows of a plain table."""
    end = next(i for i, line in enumerate(lines) if line.startswith("unmatched:"))
    return [line.split()[3] for line in lines[1:end]]


def test_sorting_by_a_score_puts_the_highest_first_and_the_unscored_last(
    document: dict[str, Any],
) -> None:
    assert _models(show.table_lines(document, sort="intelligence_index")) == [
        "glm-5.3",  # 44.8
        "qwen3.8-27b",  # 33.7
        "deepseek-v4-pro-0813",  # no index: the file's order from here
        "medgemma-27b",
        "minimax-m3",
    ]
    assert _models(show.table_lines(document, sort="eci"))[:2] == [
        "glm-5.3",  # 155.61
        "deepseek-v4-pro-0813",  # 155.31
    ]


def test_sorting_by_model_is_alphabetical_by_identity_name(document: dict[str, Any]) -> None:
    assert _models(show.table_lines(document, sort="model")) == [
        "deepseek-v4-pro-0813",
        "glm-5.3",
        "medgemma-27b",
        "minimax-m3",
        "qwen3.8-27b",
    ]
    by_context = _models(show.table_lines(document, sort="context"))
    assert by_context[:3] == [
        "glm-5.3",  # 1048576
        "deepseek-v4-pro-0813",  # 1048576: a tie keeps the file's order
        "minimax-m3",  # 512000
    ]


def test_sorting_by_tier_puts_the_highest_rank_first(document: dict[str, Any]) -> None:
    doc = copy.deepcopy(document)
    doc["models"].reverse()
    doc["models"][0]["details"]["tier"] = "no such tier"  # an unknown tier sorts last
    lines = show.table_lines(doc, sort="tier")
    end = next(i for i, line in enumerate(lines) if line.startswith("unmatched:"))
    assert [line.split()[1] for line in lines[1:end]] == [
        "standard",
        "standard",
        "standard",
        "unrated",
        "no",  # the quick minimax identity, reversed to the front and renamed
    ]


def test_candidates_are_sorted_among_themselves(document: dict[str, Any]) -> None:
    lines = show.table_lines(document, candidates=True, sort="model")
    assert lines[-2:] == [
        "D  deep      high    anthropic/claude-fable-5",
        "M  marathon  high    anthropic/claude-opus-5-5",
    ]
    lines = show.table_lines(document, candidates=True, sort="eci")
    assert [line.split()[-1] for line in lines[-2:]] == [
        "anthropic/claude-opus-5-5",  # 167.33
        "anthropic/claude-fable-5",  # 162.06
    ]
    # The identity rows above them are sorted on their own.
    assert _models(lines)[0] == "glm-5.3"


def test_a_value_that_is_not_a_number_sorts_as_missing() -> None:
    doc = {
        "models": [
            {"identity_name": "p/text", "details": {"scores": {"eci": "high"}}},
            {"identity_name": "p/flag", "details": {"scores": {"eci": True}}},
            {"identity_name": "p/table", "details": {"scores": "none"}},
            {"identity_name": "p/nan", "details": {"scores": {"eci": float("nan")}}},
            {"identity_name": "p/inf", "details": {"scores": {"eci": float("inf")}}},
            # TOML integers have no upper bound; a float does.
            {
                "identity_name": "p/huge",
                "details": {"context": 10**400, "scores": {"eci": 10**400}},
            },
            {"identity_name": "p/scored", "details": {"scores": {"eci": 150.0}}},
        ]
    }
    lines = show.table_lines(doc, sort="eci", wide=True)
    assert [line.split()[-2] for line in lines[1:8]] == [
        "p/scored",
        "p/text",
        "p/flag",
        "p/table",
        "p/nan",
        "p/inf",
        "p/huge",
    ]
    # Each of them is a dash in its own column, not a score.
    assert [line.split()[7] for line in lines[1:8]] == ["150", "-", "-", "-", "-", "-", "-"]
    by_context = show.table_lines(doc, sort="context", wide=True)
    # An integer no float can hold is no context: p/huge stays with the rows
    # that have none, in the file's order, and its own column is a dash.
    assert by_context[1].split()[-2] == "p/text"
    huge = next(line for line in by_context if "p/huge" in line)
    assert huge.split()[4] == "-"


def test_a_score_that_rounds_to_zero_from_below_prints_as_zero() -> None:
    assert show.short(-0.00001) == "0"
    assert show.short(-0.0001) == "-0.0001"
    assert show.short(0.0) == "0"


def test_sorting_by_model_ignores_case_and_candidates_follow_the_score() -> None:
    doc = {
        "models": [
            {"identity_name": "p/beta"},
            {"identity_name": "p/Alpha"},
            {"identity_name": "P/aardvark"},
        ],
        "candidates": [
            {"canonical": "v/low", "scores": {"eci": 140.0}},
            {"canonical": "v/none"},
            {"canonical": "v/high", "scores": {"eci": 160.0}},
        ],
    }
    assert _models(show.table_lines(doc, sort="model")) == ["P/aardvark", "p/Alpha", "p/beta"]
    lines = show.table_lines(doc, candidates=True, sort="eci")
    assert [line.split()[-1] for line in lines[-3:]] == ["v/high", "v/low", "v/none"]


WIDE = [
    "T  tier      conf    open   context     intel     arena       eci    coding   agentic"
    "   aligned  src  identity              models.dev key",
    "S  standard  high    T      1048576      44.8    0.0215    155.61      74.8      53.1"
    "      44.3    3  glm-5.3               zhipuai/glm-5.3",
    "S  standard  high    T      1048576         -    0.0134    155.31         -         -"
    "      43.5    2  deepseek-v4-pro-0813  deepseek/deepseek-v4-pro-0813",
    "S  standard  low     T            -      33.7         -         -      68.1      45.8"
    "      33.7    1  qwen3.8-27b           alibaba/qwen3.8-27b",
]


def test_the_wide_table_adds_open_weights_context_and_the_scores(
    document: dict[str, Any],
) -> None:
    lines = show.table_lines(document, candidates=True, wide=True)
    assert lines[:4] == WIDE
    # A key with no models.dev rows and no scores knows none of them; a local
    # build has no served context.
    assert lines[4] == (
        "-  unrated   none    -            -         -         -         -         -         -"
        "         -    -  medgemma-27b          google/medgemma-27b  (no_votes)"
    )
    assert lines[3].split()[3:6] == ["T", "-", "33.7"]
    # A candidate row has the same columns before its key.
    assert lines[-2] == (
        "M  marathon  high    F      1000000      57.6    0.1433    167.33"
        "         -         -      57.0    3  anthropic/claude-opus-5-5"
    )
    assert len(lines) == len(show.table_lines(document, candidates=True))


def test_the_wide_table_of_an_empty_file_is_its_header() -> None:
    assert show.table_lines({}, wide=True)[0] == (
        "T  tier      conf    open   context     intel     arena       eci    coding   agentic"
        "   aligned  src  identity  models.dev key"
    )


# --- the aligned score ------------------------------------------------------------


def test_sorting_by_aligned_ranks_models_that_different_sources_scored(
    document: dict[str, Any],
) -> None:
    assert _models(show.table_lines(document, sort="aligned")) == [
        "glm-5.3",  # 44.3
        "deepseek-v4-pro-0813",  # 43.5, with no index of its own
        "minimax-m3",  # 34.7, likewise
        "qwen3.8-27b",  # 33.7
        "medgemma-27b",  # none
    ]
    assert "aligned" in show.SORT_COLUMNS


def test_the_wide_table_ends_its_scores_with_the_aligned_score_and_its_source_count(
    document: dict[str, Any],
) -> None:
    lines = show.table_lines(document, candidates=True, wide=True)
    heading, glm, deepseek = (lines[i].split() for i in (0, 1, 2))
    assert heading[10:12] == ["aligned", "src"]
    assert glm[10:12] == ["44.3", "3"]
    assert deepseek[10:12] == ["43.5", "2"]
    assert lines[4].split()[10:12] == ["-", "-"]  # medgemma: nothing scored its key
    assert lines[-2].split()[10:12] == ["57.0", "3"]  # Opus 5.5: one decimal, as written


def test_an_aligned_score_of_the_wrong_type_is_a_dash_and_sorts_last() -> None:
    doc = {
        "models": [
            {"identity_name": "p/text", "details": {"aligned_score": "high"}},
            {"identity_name": "p/bare", "details": {"aligned_score": 40.0}},
            {
                "identity_name": "p/odd",
                "details": {"aligned_score": 50.0, "aligned_sources": 3},
            },
        ]
    }
    lines = show.table_lines(doc, sort="aligned", wide=True)
    assert [line.split()[-2] for line in lines[1:4]] == ["p/odd", "p/bare", "p/text"]
    # A count is shown only beside a score, and only for a list of names.
    assert [line.split()[10:12] for line in lines[1:4]] == [
        ["50.0", "-"],
        ["40.0", "-"],
        ["-", "-"],
    ]
    doc["models"][0]["details"]["aligned_sources"] = ["eci", "arena_agent"]  # no score beside it
    doc["models"][1]["details"]["aligned_sources"] = ["eci", 7]
    doc["models"][2]["details"]["aligned_sources"] = ["eci", "arena_agent"]
    lines = show.table_lines(doc, sort="aligned", wide=True)
    assert [line.split()[10:12] for line in lines[1:4]] == [
        ["50.0", "2"],
        ["40.0", "-"],
        ["-", "-"],
    ]


def test_explain_says_what_the_aligned_score_is_made_of(document: dict[str, Any]) -> None:
    lines = show.explain_lines(document, "ollama/deepseek-v4-pro:cloud")
    assert lines is not None
    assert "  aligned:     43.5 (arena_agent 0.0134 as 43.3; eci 155.31 as 43.8)" in lines
    glm = show.explain_lines(document, "ollama/glm-5.3:cloud")
    assert glm is not None
    assert (
        "  aligned:     44.3 (intelligence_index 44.8; arena_agent 0.0215 as 44.1; "
        "eci 155.61 as 44.1)" in glm
    )
    # It follows the scores it was made from.
    assert glm.index(next(line for line in glm if line.startswith("  aligned:"))) == (
        glm.index(next(line for line in glm if line.startswith("  scores:"))) + 1
    )
    unscored = show.explain_lines(document, "ollama/medgemma:27b")
    assert unscored is not None
    assert "  aligned:     none" in unscored


def test_explain_without_the_files_fits_names_the_sources_alone(
    document: dict[str, Any],
) -> None:
    doc = copy.deepcopy(document)
    del doc["alignment"]["arena_agent"]
    doc["alignment"]["eci"] = "gone"
    lines = show.explain_lines(doc, "ollama/glm-5.3:cloud")
    assert lines is not None
    assert "  aligned:     44.3 (intelligence_index 44.8; arena_agent; eci)" in lines
    # A source the entry lists and has no score for is still named.
    del doc["models"][0]["details"]["scores"]["eci"]
    lines = show.explain_lines(doc, "ollama/glm-5.3:cloud")
    assert lines is not None
    assert "  aligned:     44.3 (intelligence_index 44.8; arena_agent; eci)" in lines
    # Anything but a list of names, and a list that names nothing: the score alone.
    for sources in ("all", []):
        doc["models"][0]["details"]["aligned_sources"] = sources
        lines = show.explain_lines(doc, "ollama/glm-5.3:cloud")
        assert lines is not None
        assert "  aligned:     44.3" in lines


def test_candidates_are_sorted_by_their_aligned_scores_too() -> None:
    doc = {
        "candidates": [
            {"canonical": "v/low", "aligned_score": 20.0, "aligned_sources": ["eci"]},
            {"canonical": "v/none"},
            {"canonical": "v/high", "aligned_score": 50.0, "aligned_sources": ["eci"]},
        ]
    }
    lines = show.table_lines(doc, candidates=True, sort="aligned")
    assert [line.split()[-1] for line in lines[-3:]] == ["v/high", "v/low", "v/none"]


@pytest.mark.parametrize("raw", [60.0, 150.0, 155.61, 167.33, 400.0])
def test_explain_translates_a_score_as_the_run_that_wrote_the_file_did(
    assignment: Assignment, document: dict[str, Any], raw: float
) -> None:
    """`show` reads the file alone, so it works the line and its bounds out
    itself. This holds it to `Alignment.translate`: under the bounds, inside
    them and over."""
    doc = copy.deepcopy(document)
    doc["models"][0]["details"]["scores"]["eci"] = raw
    lines = show.explain_lines(doc, "ollama/glm-5.3:cloud")
    assert lines is not None
    points = assignment.alignment.translate("eci", raw)
    aligned = next(line for line in lines if "aligned:" in line)
    assert f"eci {show.short(raw)} as {points:.1f})" in aligned


def test_explain_holds_a_translated_score_inside_the_files_bounds(
    document: dict[str, Any],
) -> None:
    doc = copy.deepcopy(document)
    doc["alignment"].update(floor=44.5, ceiling=50.0)
    lines = show.explain_lines(doc, "ollama/glm-5.3:cloud")
    assert lines is not None
    # Each line alone gives 44.1; the file says nothing under 44.5. The index
    # is the model's own and is not held.
    assert (
        "  aligned:     44.3 (intelligence_index 44.8; arena_agent 0.0215 as 44.5; "
        "eci 155.61 as 44.5)" in lines
    )
    opus = show.explain_lines(doc, "anthropic/claude-opus-5-5")
    assert opus is not None
    assert "eci 167.33 as 50.0)" in next(line for line in opus if "aligned:" in line)
    # Bounds of another type are no bounds.
    doc["alignment"].update(floor="low", ceiling=True)
    lines = show.explain_lines(doc, "ollama/glm-5.3:cloud")
    assert lines is not None
    assert "eci 155.61 as 44.1)" in next(line for line in lines if "aligned:" in line)
