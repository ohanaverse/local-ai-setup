from dataclasses import replace

import pytest

from modeltiers import aliases as aliases_mod
from modeltiers import identity
from modeltiers.aliases import Alias, Aliases
from modeltiers.catalog import Catalog, CatalogIdentity, CatalogRow
from modeltiers.identity import RowIdentity
from modeltiers.records import InventoryRow, ModelsDev, ModelsDevRow


def _md(
    provider: str, model_id: str, canonical: str | None, context: int = 1000000
) -> ModelsDevRow:
    return ModelsDevRow(provider, model_id, canonical, True, True, context)


GLM_HOST = _md("ollama-cloud", "glm-5.3", "zhipuai/glm-5.3", 1048576)
DEEPSEEK_HOST = _md("ollama-cloud", "deepseek-v4-pro", None, 1048576)
MODELSDEV = ModelsDev(
    rows=(
        GLM_HOST,
        DEEPSEEK_HOST,
        _md("ollama-cloud", "deepseek-v4-pro:0813", "deepseek/deepseek-v4-pro-0813"),
        _md("ollama-cloud", "gpt-oss:120b", None),
        _md("openrouter", "z-ai/glm-5.3", "zhipuai/glm-5.3"),
        _md("openrouter", "minimax/minimax-m3", "minimax/MiniMax-M3"),
        _md("openrouter", "nex-agi/nex-n2.5-pro", None),
        _md("zhipuai", "glm-5.3", "zhipuai/glm-5.3"),
        _md("deepinfra", "deepseek-ai/DeepSeek-V4-Pro", "deepseek/deepseek-v4-pro"),
        _md("deepinfra", "Qwen/Qwen3.8-27B", "alibaba/qwen3.8-27b"),
        _md("deepinfra", "openai/gpt-oss-120b", "openai/gpt-oss-120b"),
        _md("mistral", "mistral-large-latest", "mistral/mistral-large-latest"),
        # Two keys with one token sequence: `a/` and `b/` are both discarded.
        _md("vendor-a", "twin-1", "vendor-a/twin-1"),
        _md("vendor-b", "twin-1", "vendor-b/twin-1"),
    )
)
NO_ALIASES = Aliases()
INDEX = identity.build_index(MODELSDEV, NO_ALIASES)


def _cloud(provider_id: str, model_name: str) -> InventoryRow:
    return InventoryRow(provider_id, model_name, "cloud", True)


def _local(provider_id: str, model_name: str) -> InventoryRow:
    return InventoryRow(provider_id, model_name, "local", True)


# --- the index ---------------------------------------------------------------


def test_keys_keep_models_dev_spelling_and_are_found_in_any_case() -> None:
    assert INDEX.spelling("minimax/minimax-m3") == "minimax/MiniMax-M3"
    assert INDEX.spelling("MINIMAX/MINIMAX-M3") == "minimax/MiniMax-M3"
    assert INDEX.spelling("minimax/minimax-m4") is None


def test_rows_for_a_key_are_every_models_dev_row_that_names_it() -> None:
    assert [r.provider for r in INDEX.rows_for("ZhipuAI/GLM-5.3")] == [
        "ollama-cloud",
        "openrouter",
        "zhipuai",
    ]
    assert INDEX.rows_for("nobody/nothing") == ()


def test_a_latest_key_is_valid_and_left_out_of_the_normalization_index() -> None:
    assert INDEX.spelling("mistral/mistral-large-latest") == "mistral/mistral-large-latest"
    # `latest` is in the drop list, so without the exclusion this would match.
    assert INDEX.normalized("Mistral Large") is None
    assert all("latest" not in key for keys in INDEX.by_tokens.values() for key in keys)


def test_a_name_that_matches_two_keys_does_not_answer() -> None:
    assert INDEX.by_tokens[("twin", "1")] == ("vendor-a/twin-1", "vendor-b/twin-1")
    assert INDEX.normalized("Twin 1") is None


def test_a_name_with_no_tokens_does_not_answer() -> None:
    assert INDEX.normalized("mlx-4bit:latest") is None


def test_an_alias_declares_a_key_and_models_dev_spelling_wins() -> None:
    declared = aliases_mod.build(
        [
            Alias("google/gemini-4-argon", arena=("Gemini 4 Argon",)),
            Alias("MINIMAX/minimax-m3", arena=("Minimax M3",)),
        ],
        [],
    )
    index = identity.build_index(MODELSDEV, declared)
    assert index.spelling("google/gemini-4-argon") == "google/gemini-4-argon"
    assert index.rows_for("google/gemini-4-argon") == ()
    assert index.normalized("Gemini 4 Argon") == "google/gemini-4-argon"
    assert index.spelling("minimax/minimax-m3") == "minimax/MiniMax-M3"


# --- the host lookup ---------------------------------------------------------


@pytest.mark.parametrize(
    ("host", "model_id", "found"),
    [
        ("ollama", "glm-5.3:cloud", ("ollama-cloud", "glm-5.3")),
        ("ollama", "gpt-oss:120b-cloud", ("ollama-cloud", "gpt-oss:120b")),
        ("ollama", "deepseek-v4-pro:0813-cloud", ("ollama-cloud", "deepseek-v4-pro:0813")),
        ("ollama", "glm-5.3", ("ollama-cloud", "glm-5.3")),
        ("openrouter", "z-ai/glm-5.3", ("openrouter", "z-ai/glm-5.3")),
        ("openrouter", "z-ai/glm-5.3:free", ("openrouter", "z-ai/glm-5.3")),
        ("openrouter", "z-ai/glm-5.3:batch", ("openrouter", "z-ai/glm-5.3")),
        ("openrouter", "z-ai/glm-5.3:cloud", None),  # not an OpenRouter suffix
        ("openrouter", "glm-5.3", None),  # an ollama id, not an OpenRouter one
        ("omlx", "glm-5.3", None),  # models.dev lists no such host
        ("arena", "glm-5.3", None),
    ],
)
def test_host_row(host: str, model_id: str, found: tuple[str, str] | None) -> None:
    row = identity.host_row(INDEX, host, model_id)
    assert (None if row is None else (row.provider, row.model_id)) == found


def test_a_host_id_models_dev_lists_with_its_suffix_is_found_as_written() -> None:
    # models.dev lists some OpenRouter `:free` ids as rows of their own: one
    # that is the model's only row, and one whose context is not the base's.
    index = identity.build_index(
        ModelsDev(
            rows=(
                _md(
                    "openrouter", "nvidia/nemotron-3-nano-omni:free", "nvidia/nemotron-3-nano-omni"
                ),
                _md("openrouter", "thinkingmachines/inkling", "thinkingmachines/inkling", 524288),
                _md(
                    "openrouter",
                    "thinkingmachines/inkling:free",
                    "thinkingmachines/inkling",
                    1048576,
                ),
            )
        ),
        NO_ALIASES,
    )
    only = identity.host_row(index, "openrouter", "nvidia/nemotron-3-nano-omni:free")
    assert only is not None and only.canonical == "nvidia/nemotron-3-nano-omni"
    free = identity.host_row(index, "openrouter", "thinkingmachines/inkling:free")
    base = identity.host_row(index, "openrouter", "thinkingmachines/inkling")
    batch = identity.host_row(index, "openrouter", "thinkingmachines/inkling:batch")
    assert free is not None and free.context == 1048576
    assert base is not None and base.context == 524288
    assert batch is base  # no row of its own: the suffix is removed


# --- inventory rows: the catalog join ----------------------------------------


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


GLM = _entry(
    "glm-5.3", "ZHIPUAI/glm-5.3", ("ollama", "glm-5.3:cloud"), ("openrouter", "z-ai/glm-5.3")
)
QWEN = _entry("qwen3.8-27b", "alibaba/qwen3.8-27b", ("ollama", "qwen3.8:27b-mlx"))
MEDGEMMA = _entry("medgemma-27b", "google/MedGemma-27b", ("ollama", "medgemma:27b"))
NOMIC = _entry("nomic-embed-text", "", ("ollama", "nomic-embed-text:latest"))
CATALOG = Catalog(version="test", identities=(GLM, QWEN, MEDGEMMA, NOMIC), notes=())


def _named(row: InventoryRow, name: str) -> InventoryRow:
    return replace(row, identity_name=name)


def test_a_row_joins_through_its_identity_name_to_the_stored_key_spelling() -> None:
    row = _named(_cloud("openrouter", "z-ai/glm-5.3"), "glm-5.3")
    joined = identity.join_row(row, CATALOG, INDEX)
    assert joined.entry is GLM
    assert joined.canonical == "zhipuai/glm-5.3"
    assert joined.state == identity.KEYED
    assert joined.notes == ()


def test_a_cloud_row_keeps_its_host_row() -> None:
    row = _named(_cloud("ollama", "glm-5.3:cloud"), "glm-5.3")
    joined = identity.join_row(row, CATALOG, INDEX)
    assert joined == RowIdentity(row=row, entry=GLM, canonical="zhipuai/glm-5.3", host_row=GLM_HOST)
    assert joined.basis == "measured"
    # A host row with no canonical id is still the row's host row: it carries
    # the context the host serves.
    deepseek = _named(_cloud("ollama", "deepseek-v4-pro:cloud"), "glm-5.3")
    assert identity.join_row(deepseek, CATALOG, INDEX).host_row is DEEPSEEK_HOST


def test_a_local_row_has_no_host_row_and_is_inherited() -> None:
    # `glm-5.3` is an ollama-cloud id; a local tag of that name is never served there.
    local = identity.join_row(_named(_local("ollama", "glm-5.3"), "glm-5.3"), CATALOG, INDEX)
    assert (local.canonical, local.host_row) == ("zhipuai/glm-5.3", None)
    assert local.basis == "inherited"
    row = _named(_local("ollama", "qwen3.8:27b-mlx"), "qwen3.8-27b")
    assert identity.join_row(row, CATALOG, INDEX) == RowIdentity(
        row=row, entry=QWEN, canonical="alibaba/qwen3.8-27b"
    )


def test_a_keyless_identity_is_matched_with_no_canonical() -> None:
    row = _named(_local("ollama", "nomic-embed-text:latest"), "nomic-embed-text")
    joined = identity.join_row(row, CATALOG, INDEX)
    assert joined == RowIdentity(row=row, entry=NOMIC)
    assert joined.state == identity.KEYLESS
    # A key-less cloud row looks up no host row: nothing reads one.
    cloud = _named(_cloud("ollama", "glm-5.3:cloud"), "nomic-embed-text")
    assert identity.join_row(cloud, CATALOG, INDEX).host_row is None


def test_an_empty_identity_name_is_unmatched() -> None:
    # An inventory saved before wt wrote identity_name has it empty on every row.
    row = _cloud("ollama", "glm-5.3:cloud")
    joined = identity.join_row(row, CATALOG, INDEX)
    assert joined == RowIdentity(row=row)
    assert joined.state == identity.UNMATCHED


def test_an_identity_name_the_catalog_lacks_is_unmatched_with_a_note() -> None:
    row = _named(_local("ollama", "gemma4:31b-mlx"), "gemma4-31b")
    joined = identity.join_row(row, CATALOG, INDEX)
    assert joined.state == identity.UNMATCHED
    assert (joined.entry, joined.canonical, joined.host_row) == (None, None, None)
    assert joined.notes == ("catalog has no identity 'gemma4-31b'",)
    # The name comes from wt: a long one is cut short in the note.
    long = identity.join_row(_named(row, "x" * 200), CATALOG, INDEX)
    assert long.notes == (f"catalog has no identity '{'x' * (identity.SHOWN_MAX - 3)}...'",)


def test_a_key_models_dev_lacks_keeps_the_catalogs_spelling() -> None:
    row = _named(_local("ollama", "medgemma:27b"), "medgemma-27b")
    joined = identity.join_row(row, CATALOG, INDEX)
    assert joined.canonical == "google/MedGemma-27b"
    assert joined.state == identity.KEYED
    assert INDEX.spelling("google/medgemma-27b") is None


def test_a_row_identity_with_a_canonical_and_no_entry_cannot_be_built() -> None:
    with pytest.raises(ValueError, match="a canonical key needs a catalog entry"):
        RowIdentity(row=_local("ollama", "m"), canonical="zhipuai/glm-5.3")


@pytest.mark.parametrize(
    ("value", "expected"),
    [
        ("glm-5.3", "glm-5.3"),
        ("a\tb\x1bc", "a?b?c"),
        ("y" * 64, "y" * 64),
        ("y" * 65, "y" * 61 + "..."),
    ],
)
def test_shown_cuts_long_values_and_replaces_control_characters(value: str, expected: str) -> None:
    assert identity.shown(value) == expected
