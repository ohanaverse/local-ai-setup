"""The one test that reads the committed data files. Every other test uses
the copies under tests/fixtures/, so calibration can change the committed
values without changing a test."""

import tomllib
from pathlib import Path

from modeltiers import aliases, cards, contracts

DATA = Path(aliases.__file__).resolve().parent / "data" / "aliases.toml"
MIRROR = Path(__file__).resolve().parents[2] / "docs" / "contracts" / "identity-catalog.toml"


def test_the_committed_aliases_file_loads_and_validates() -> None:
    loaded = aliases.load_aliases()
    assert loaded.origin == "aliases.toml"
    assert loaded.aliases or loaded.ignores
    assert all("/" in alias.canonical for alias in loaded.aliases)
    # Calibration's rule: an alias states the evidence it rests on.
    assert [alias.canonical for alias in loaded.aliases if not alias.note.strip()] == []


def test_the_committed_aliases_hold_no_inventory_pair() -> None:
    # The parser refuses an `inventory` key (the pairs live in the identity
    # catalog now), so the load itself is the check; the scan names the
    # offender if the parser ever loosens.
    aliases.load_aliases()
    doc = tomllib.loads(DATA.read_text(encoding="utf-8"))
    offenders = [
        f"{table} #{index}"
        for table in ("alias", "ignore")
        for index, entry in enumerate(doc.get(table, []), start=1)
        if "inventory" in entry
    ]
    assert offenders == []


def test_every_committed_alias_key_has_a_shipped_catalog_identity_or_is_a_candidate() -> None:
    mirror = tomllib.loads(MIRROR.read_text(encoding="utf-8"))
    known = {
        entry["models_dev_key"].lower()
        for entry in mirror["identity"]
        if entry.get("models_dev_key")
    }
    loaded = aliases.load_aliases()
    offenders = [
        f"[[alias]] #{index} ({alias.canonical})"
        for index, alias in enumerate(loaded.aliases, start=1)
        if not alias.candidate and alias.canonical.lower() not in known
    ]
    assert offenders == []


def test_the_committed_contracts_file_loads_and_validates() -> None:
    loaded = contracts.load_contracts()
    assert loaded.origin == "contracts.toml"
    assert loaded.version
    assert set(loaded.tiers) == set(contracts.TIERS)
    assert set(loaded.signals) == set(contracts.SIGNALS)
    assert set(loaded.attribution) == set(contracts.SOURCES)
    assert loaded.sentinels
    assert all("/" in sentinel.canonical for sentinel in loaded.sentinels)


def test_the_committed_vendors_file_loads_and_validates() -> None:
    loaded = cards.load_vendors()
    assert {"anthropic", "openai", "google"} <= set(loaded)
    assert all(cards.is_https(url) for url in loaded.values())
