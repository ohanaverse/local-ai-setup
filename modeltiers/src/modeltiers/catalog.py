"""The identity catalog: `wt-model identity list --json`, or a saved copy of
its output, as the records every later stage joins through."""

import json
import subprocess
from collections.abc import Callable, Mapping
from dataclasses import dataclass
from functools import cached_property
from pathlib import Path
from typing import Any

from modeltiers import configfile
from modeltiers.errors import CatalogError

# Returns the stdout of `wt-model identity list --json`, or raises CatalogError.
RunIdentity = Callable[[], str]

SCHEMA = 1
WT_COMMAND = ("wt-model", "identity", "list", "--json")
WT_TIMEOUT_SECONDS = 60


@dataclass(frozen=True)
class CatalogRow:
    """One inventory row of an identity, as the catalog lists it."""

    provider_id: str
    model_name: str
    build: str  # a build tag the registry row carries, "" when it has none


@dataclass(frozen=True)
class CatalogIdentity:
    """One catalog identity: which inventory rows are the same model, and
    which models.dev key (if any) that model has."""

    identity_name: str
    identity_family: str
    vendor: str
    models_dev_key: str  # "" for a key-less identity
    supersedes: tuple[str, ...]
    checked_on: str
    evidence: str
    source: str
    rows: tuple[CatalogRow, ...]

    @property
    def key(self) -> str | None:
        """The models.dev key in its stored spelling, or None when the
        identity has none."""
        return None if self.models_dev_key == "" else self.models_dev_key


@dataclass(frozen=True)
class Catalog:
    """The whole `identity list --json` document, indexed two ways."""

    version: str
    identities: tuple[CatalogIdentity, ...]
    notes: tuple[str, ...]

    # Both maps are built once per Catalog (`join_row` asks `by_name` for every
    # inventory row), not once per access.
    @cached_property
    def by_name(self) -> Mapping[str, CatalogIdentity]:
        return {identity.identity_name: identity for identity in self.identities}

    @cached_property
    def by_key(self) -> Mapping[str, CatalogIdentity]:
        """Keyed by the lower case of each identity's models.dev key; a
        key-less identity is not in this map."""
        return {
            identity.models_dev_key.lower(): identity
            for identity in self.identities
            if identity.models_dev_key != ""
        }


def _field(table: dict[str, Any], key: str, kind: type, where: str) -> Any:
    value = table.get(key)
    if not isinstance(value, kind):
        raise CatalogError(f"catalog: {where}.{key} is missing or not a {kind.__name__}")
    return value


def _identity(entry: Any, index: int) -> CatalogIdentity:
    where = f"identities[{index}]"
    if not isinstance(entry, dict):
        raise CatalogError(f"catalog: {where} is not an object")
    supersedes = entry.get("supersedes")
    if not isinstance(supersedes, list) or not all(isinstance(item, str) for item in supersedes):
        raise CatalogError(f"catalog: {where}.supersedes is missing or not a list of strings")
    rows = entry.get("rows")
    if not isinstance(rows, list):
        raise CatalogError(f"catalog: {where}.rows is missing or not a list")
    parsed: list[CatalogRow] = []
    for row_index, row in enumerate(rows):
        row_where = f"{where}.rows[{row_index}]"
        if not isinstance(row, dict):
            raise CatalogError(f"catalog: {row_where} is not an object")
        parsed.append(
            CatalogRow(
                provider_id=_field(row, "provider_id", str, row_where),
                model_name=_field(row, "model_name", str, row_where),
                build=_field(row, "build", str, row_where),
            )
        )
    return CatalogIdentity(
        identity_name=_field(entry, "identity_name", str, where),
        identity_family=_field(entry, "identity_family", str, where),
        vendor=_field(entry, "vendor", str, where),
        models_dev_key=_field(entry, "models_dev_key", str, where),
        supersedes=tuple(supersedes),
        checked_on=_field(entry, "checked_on", str, where),
        evidence=_field(entry, "evidence", str, where),
        source=_field(entry, "source", str, where),
        rows=tuple(parsed),
    )


def parse_catalog(text: str) -> Catalog:
    """Read the document: an object with `schema`, `catalog_version`,
    `identities` and (optionally) `notes`. One identity name and one
    models.dev key (compared in lower case) per identity."""
    try:
        doc = json.loads(text)
    except json.JSONDecodeError as exc:
        raise CatalogError(f"catalog: not JSON: {exc}") from exc
    if not isinstance(doc, dict):
        raise CatalogError(
            "catalog: expected an object with schema, catalog_version and identities"
        )
    schema = doc.get("schema")
    if schema != SCHEMA:
        raise CatalogError(
            f"catalog: unknown schema {schema!r}; this modeltiers reads schema {SCHEMA}"
        )
    version = doc.get("catalog_version")
    if not isinstance(version, str):
        raise CatalogError("catalog: catalog_version is missing or not a string")
    entries = doc.get("identities")
    if not isinstance(entries, list):
        raise CatalogError("catalog: identities is missing or not a list")
    notes = doc.get("notes", [])
    if not isinstance(notes, list) or not all(isinstance(note, str) for note in notes):
        raise CatalogError("catalog: notes is not a list of strings")
    identities: list[CatalogIdentity] = []
    names: set[str] = set()
    keys: dict[str, str] = {}
    for index, entry in enumerate(entries):
        identity = _identity(entry, index)
        if identity.identity_name in names:
            raise CatalogError(f"catalog: duplicate identity_name {identity.identity_name!r}")
        names.add(identity.identity_name)
        lower = identity.models_dev_key.lower()
        if identity.models_dev_key and lower in keys:
            raise CatalogError(
                "catalog: two identities' models.dev keys read the same: "
                f"{keys[lower]!r} and {identity.models_dev_key!r}"
            )
        if identity.models_dev_key:
            keys[lower] = identity.models_dev_key
        identities.append(identity)
    return Catalog(version=version, identities=tuple(identities), notes=tuple(notes))


def run_wt_identity() -> str:
    """Run `wt-model identity list --json`, the identity half of the wt seam."""
    command = " ".join(WT_COMMAND)
    try:
        done = subprocess.run(
            list(WT_COMMAND),
            capture_output=True,
            text=True,
            encoding="utf-8",
            check=False,
            timeout=WT_TIMEOUT_SECONDS,
        )
    except FileNotFoundError as exc:
        raise CatalogError(
            "wt-model is not on PATH; install it (make install) or pass --catalog FILE"
        ) from exc
    except subprocess.TimeoutExpired as exc:
        raise CatalogError(f"`{command}` gave no answer in {WT_TIMEOUT_SECONDS} s") from exc
    if done.returncode != 0:
        detail = done.stderr.strip() or "no message"
        raise CatalogError(f"`{command}` exited {done.returncode}: {detail}")
    return done.stdout


def load_catalog(*, path: Path | None, run_wt: RunIdentity) -> Catalog:
    """Read `path` when given (and never run wt-model), else run wt-model."""
    if path is None:
        return parse_catalog(run_wt())
    return parse_catalog(configfile.read_text(path, "catalog", CatalogError))
