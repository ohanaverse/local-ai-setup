"""Shared fixtures: the guards that keep the suite off the network, off wt and
out of the real config and cache directories, plus the fixture-file helpers."""

import copy
import io
import json
import re
import subprocess
import urllib.error
import urllib.request
import zipfile
from collections.abc import Callable
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

import pytest
from fakes import FakeFetcher, Sleeps

from modeltiers import aliases as aliases_mod
from modeltiers import cards, fetch, loader, output, pipeline, show
from modeltiers import catalog as catalog_mod
from modeltiers import contracts as contracts_mod
from modeltiers import inventory as inventory_mod
from modeltiers.aliases import Aliases
from modeltiers.catalog import Catalog
from modeltiers.contracts import Contracts
from modeltiers.loader import Sources, SourceSpecs
from modeltiers.pipeline import Assignment
from modeltiers.records import Inventory

FIXTURES = Path(__file__).parent / "fixtures"
EPOCH_MEMBER = "epoch_capabilities_index/eci_scores.csv"
T0 = datetime(2026, 10, 12, 15, 58, 0, tzinfo=UTC)
# The fixtures share three models between the intelligence index and each of
# the other two signals: the fewest an alignment is fitted on in the tests.
ALIGN_MIN = 3
# The cross-language fixtures at the repo root, beside wt's and llmbench's.
CONTRACTS_DIR = Path(__file__).parents[2] / "docs" / "contracts"
# The inventory contract: one `wt-model model list --json` document. wt's own
# tests hold the same file to what the command prints
# (wt/cmd/wt-model/model_list_contract_test.go), so a key wt renames fails there
# before it can reach a run here. Every test that needs the golden inventory
# reads it through this name.
INVENTORY = CONTRACTS_DIR / "model-list.sample.json"
# The identity catalog fixture: a `wt-model identity list --json` document,
# aligned with the golden inventory above. Every test `run` list names it with
# `--catalog`, so no test reaches wt-model for the catalog either.
CATALOG = FIXTURES / "catalog.json"
# The output contract (scores contract v1): what `run` writes for the golden
# fixtures. wt's internal/scores/contract_test.go parses the same file.
SAMPLE = CONTRACTS_DIR / "scores.sample.toml"
_STAMPS = re.compile(r'^(generated_at|fetched_at) = "[^"]*"$', re.MULTILINE)
# The installed package's version, which `run` writes and the sample leaves out.
_SCORER_VERSION = re.compile(r'^scorer_version = "[^"]*"\n', re.MULTILINE)


def without_timestamps(text: str) -> str:
    """`scores.toml` text with every timestamp replaced by one placeholder
    and the `scorer_version` line, which follows the installed package, left
    out: the two things a run writes that the fixtures do not decide."""
    return _STAMPS.sub(r'\1 = "<time>"', _SCORER_VERSION.sub("", text))


def per_row(doc: dict[str, Any]) -> dict[str, Any]:
    """Transitional, until the readers read the identity-keyed file: a
    `scores.toml` document as the per-row document `show`, the page and the
    change report read it through `show.entries` (one entry per row, the
    unmatched rows under `unmapped`). A deep copy: a test may edit it."""
    found = {key: value for key, value in doc.items() if key not in ("models", "unmatched")}
    found["models"] = show.entries(doc, "models")
    found["unmapped"] = show.entries(doc, "unmapped")
    return copy.deepcopy(found)


def scaled_openrouter(body: bytes, factor: float) -> bytes:
    """An OpenRouter body with every intelligence index multiplied."""
    doc = json.loads(body)
    for model in doc["data"]:
        indices = (model.get("benchmarks") or {}).get("artificial_analysis")
        if indices:
            indices["intelligence_index"] *= factor
    return json.dumps(doc).encode()


def _no_network(*args: Any, **kwargs: Any) -> Any:
    raise urllib.error.URLError("hermetic test: no network")


def _no_subprocess(*args: Any, **kwargs: Any) -> Any:
    raise AssertionError(f"hermetic test: subprocess.run called with {args!r}")


@pytest.fixture(autouse=True)
def _hermetic(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    """No test may fetch, run wt-model, or read or write the real output file or the
    real snapshot cache. `urllib.request` and `subprocess` are each one shared
    module object, so these two patches hold for the whole process. A test
    that needs either replaces it with its own fake."""
    monkeypatch.setattr(urllib.request, "urlopen", _no_network)
    monkeypatch.setattr(subprocess, "run", _no_subprocess)
    home = tmp_path / "home"
    home.mkdir()
    monkeypatch.setenv("HOME", str(home))
    monkeypatch.setenv("XDG_CONFIG_HOME", str(tmp_path / "xdg-config"))
    monkeypatch.setenv("XDG_CACHE_HOME", str(tmp_path / "xdg-cache"))
    monkeypatch.setenv("MODELTIERS_OUT", str(tmp_path / "out" / "scores.toml"))
    monkeypatch.setenv("MODELTIERS_CACHE", str(tmp_path / "cache"))


@pytest.fixture
def out(tmp_path: Path) -> Path:
    """Where `_hermetic` points MODELTIERS_OUT."""
    return tmp_path / "out" / "scores.toml"


@pytest.fixture
def read_fixture() -> Callable[[str], bytes]:
    """The bytes of one file under tests/fixtures/."""

    def read(name: str) -> bytes:
        return (FIXTURES / name).read_bytes()

    return read


@pytest.fixture
def epoch_zip(read_fixture: Callable[[str], bytes]) -> Callable[[str], bytes]:
    """A ZIP archive holding one CSV fixture as Epoch's scores file. The CSVs
    are kept as text so they can be read and diffed."""

    def build(csv_name: str = "eci_scores.csv") -> bytes:
        buffer = io.BytesIO()
        with zipfile.ZipFile(buffer, "w") as archive:
            archive.writestr(EPOCH_MEMBER, read_fixture(csv_name))
        return buffer.getvalue()

    return build


@pytest.fixture
def arena_doc(read_fixture: Callable[[str], bytes]) -> Callable[..., bytes]:
    """An Arena snapshot: the named page fixtures in one wrapper document."""

    def build(*page_names: str) -> bytes:
        names = page_names or ("arena_page1.json", "arena_page2.json")
        return fetch.wrap_arena_pages([read_fixture(name) for name in names])

    return build


@pytest.fixture
def specs() -> SourceSpecs:
    """The four sources with minimums that fit the golden fixtures."""
    return loader.build_specs(modelsdev_min=12, openrouter_min=6, arena_min=6, epoch_min=6)


@pytest.fixture
def good_answers(
    read_fixture: Callable[[str], bytes], epoch_zip: Callable[..., bytes]
) -> dict[str, list[bytes | Exception]]:
    """What a FakeFetcher needs for one clean run of all four sources: each
    URL answered once from the golden fixtures. A test edits a queue to make
    one source fail."""
    return {
        fetch.MODELSDEV_URL: [read_fixture("modelsdev.json")],
        fetch.OPENROUTER_URL: [read_fixture("openrouter.json")],
        fetch.arena_page_url(0): [read_fixture("arena_page1.json")],
        fetch.arena_page_url(3): [read_fixture("arena_page2.json")],
        fetch.EPOCH_URL: [epoch_zip()],
    }


@pytest.fixture
def rule() -> Contracts:
    """The fixture-local contracts.toml, never the committed one."""
    return contracts_mod.load_contracts(FIXTURES / "contracts.toml")


@pytest.fixture
def inventory() -> Inventory:
    """The golden inventory (the shared contract fixture), parsed."""
    return inventory_mod.parse_inventory(INVENTORY.read_text())


@pytest.fixture
def sources(
    specs: SourceSpecs, good_answers: dict[str, list[bytes | Exception]], tmp_path: Path
) -> Sources:
    """The four golden fixtures through the loader, fetched at T0."""
    return loader.load_all(
        specs,
        cache=tmp_path / "cache",
        fetcher=FakeFetcher(good_answers),
        sleep=Sleeps(),
        now=T0,
        offline=False,
        warn=lambda message: None,
    )


@pytest.fixture
def fixture_aliases() -> Aliases:
    return aliases_mod.load_aliases(FIXTURES / "aliases.toml")


@pytest.fixture
def fixture_catalog() -> Catalog:
    """The identity catalog fixture, aligned with the golden inventory."""
    return catalog_mod.parse_catalog(CATALOG.read_text())


@pytest.fixture
def assignment(
    inventory: Inventory,
    sources: Sources,
    fixture_aliases: Aliases,
    fixture_catalog: Catalog,
    rule: Contracts,
) -> Assignment:
    """The golden fixtures resolved and assigned: what `run` writes."""
    identity = pipeline.resolve_all(inventory, sources, fixture_aliases, fixture_catalog)
    vendors = cards.load_vendors(FIXTURES / "vendors.toml")
    return pipeline.assign_all(identity, rule, min_shared=ALIGN_MIN, vendors=vendors)


@pytest.fixture
def document(
    assignment: Assignment, inventory: Inventory, sources: Sources, fixture_catalog: Catalog
) -> dict[str, Any]:
    """`scores.toml` for the golden fixtures, generated at T0, as a dict."""
    return output.build_document(
        assignment, inventory, sources, T0, catalog_version=fixture_catalog.version
    )
