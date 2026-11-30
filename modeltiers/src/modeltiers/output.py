"""`scores.toml`: build the document, write it atomically, read it back.

The document is a plain dict in the order it is written: the head wt reads
(`schema`, `scorer`, `scorer_version`, `generated_at`, `catalog_version`),
modeltiers' own tables, then one `[[models]]` entry per catalog identity
(scores contract v1; the golden run is `docs/contracts/scores.sample.toml`).
Values are formatted by `tomli_w`; `render` lays the file out itself so that
every entry of the four arrays is its own `[[models]]`-style block, in the
spec's table order, whatever its length.
"""

import os
import tempfile
import tomllib
from datetime import datetime
from decimal import ROUND_HALF_UP, Decimal
from importlib import metadata
from pathlib import Path
from typing import Any

import tomli_w

from modeltiers.contracts import STAMP, UNRATED, UNRATED_CODE, Contracts
from modeltiers.errors import OutputFileError
from modeltiers.identity import Index
from modeltiers.loader import Sources
from modeltiers.pipeline import Assignment, Candidate, IdentityResult, Rated
from modeltiers.records import Inventory, InventoryRow

SCHEMA = 1  # the scores contract version this writer follows
SCORER = "modeltiers"  # the `scorer` wt shows: [a-z0-9._-]{1,40}
ARRAYS = ("models", "candidates", "unmatched", "unresolved")  # in the order written
# An entry table left out of the text when it is empty; every other one is
# written as a bare header, so an empty `votes` reads back as an empty table.
_LEFT_OUT_WHEN_EMPTY = frozenset({"attributes"})

Document = dict[str, Any]


def round_half_away(value: float) -> int:
    """`value` to the nearest whole number, a half going away from zero, as
    Go's `math.Round` does (43.5 is 44, -0.5 is -1). Python's `round` sends a
    half to the even neighbour, so it is not used here. The float is read
    exactly, so a value just under a half is not pushed over it."""
    return int(Decimal(value).quantize(Decimal(1), rounding=ROUND_HALF_UP))


def display(code: str, aligned: float | None) -> str:
    """What wt shows for an entry: the tier code and the rounded aligned
    score (`S39`); the bare rounded score for an unrated entry that has one;
    the code alone when there is no score (`-` for unrated, and a rated
    tier's code with no `sort` beside it, Ruling P2)."""
    if aligned is None:
        return code
    rounded = str(round_half_away(aligned))
    return rounded if code == UNRATED_CODE else code + rounded


def scorer_version() -> str | None:
    """The installed modeltiers package's version, or None when its package
    metadata cannot be found."""
    try:
        return metadata.version("modeltiers")
    except metadata.PackageNotFoundError:
        return None


def _rating(rated: Rated, contracts: Contracts) -> Document:
    """A `[[candidates]]` entry's fields from `tier` on. A field whose value
    is unknown is left out: `reason` on a rated entry, `open_weights` and
    `tool_call` for a key with no models.dev rows, `context` (and its
    `context_basis`, "host" or "largest_row") when no row gives one,
    `card_kind` with `card_url` when no link is known, and
    `aligned_score` with `aligned_sources` when no score could be aligned."""
    evidence, facts, verdict, aligned = rated.evidence, rated.facts, rated.verdict, rated.aligned
    entry: Document = {"tier": verdict.tier, "code": contracts.code(verdict.tier)}
    if verdict.reason is not None:
        entry["reason"] = verdict.reason
    entry["confidence"] = evidence.confidence
    if rated.open_weights is not None:
        entry["open_weights"] = rated.open_weights
    if facts.tool_call is not None:
        entry["tool_call"] = facts.tool_call
    if facts.context is not None:
        entry["context"] = facts.context
        if facts.context_basis is not None:
            entry["context_basis"] = facts.context_basis
    if rated.card is not None:
        entry["card_kind"] = rated.card.kind
        entry["card_url"] = rated.card.url
    if aligned is not None:
        entry["aligned_score"] = aligned.score
        entry["aligned_sources"] = list(aligned.sources)
    entry["votes"] = dict(evidence.votes)
    entry["efforts"] = dict(evidence.efforts)
    entry["notes"] = list(verdict.notes)
    entry["scores"] = dict(evidence.scores)
    return entry


def _candidate(candidate: Candidate, contracts: Contracts) -> Document:
    return {
        "canonical": candidate.canonical,
        "resolved_by": candidate.resolved_by,
        **_rating(candidate, contracts),
    }


def _row_name(row: InventoryRow) -> str:
    return f"{row.provider_id}/{row.model_name}"


def _attributes(rated: Rated, index: Index, key: str) -> Document:
    """What models.dev says of the identity, each key left out when it is
    unknown: `open_weights`, `tool_call`, and `context_ceiling`, the largest
    context among the key's models.dev rows (a hint, never a served window)."""
    attributes: Document = {}
    if rated.open_weights is not None:
        attributes["open_weights"] = rated.open_weights
    if rated.facts.tool_call is not None:
        attributes["tool_call"] = rated.facts.tool_call
    contexts = [row.context for row in index.rows_for(key) if row.context is not None]
    if contexts:
        attributes["context_ceiling"] = max(contexts)
    return attributes


def _summary(rated: Rated) -> str:
    """`score N (K sources) · <confidence> confidence`, each part left out
    when it has nothing to say: no aligned score, or confidence `none`."""
    parts = []
    if rated.aligned is not None:
        count = len(rated.aligned.sources)
        plural = "" if count == 1 else "s"
        parts.append(f"score {round_half_away(rated.aligned.score)} ({count} source{plural})")
    confidence = rated.evidence.confidence
    if confidence != "none":
        parts.append(f"{confidence} confidence")
    return " · ".join(parts)


def _assessment(rated: Rated) -> Document:
    """`rated`, `label` (the tier name, `unrated` for code `-`), `summary`
    (left out when empty) and `confidence`."""
    tier = rated.verdict.tier
    assessment: Document = {"rated": tier != UNRATED, "label": tier}
    summary = _summary(rated)
    if summary:
        assessment["summary"] = summary
    assessment["confidence"] = rated.evidence.confidence
    return assessment


def _details(result: IdentityResult, contracts: Contracts) -> Document:
    """modeltiers' own record of the identity, opaque to wt: its key, every
    row the inventory gave it (wt's order), the row that stands for it, and
    that row's per-row fields under their old names, each left out when
    unknown exactly as the per-row file left it out."""
    chosen = result.chosen
    evidence, facts, verdict, aligned = (
        chosen.evidence,
        chosen.facts,
        chosen.verdict,
        chosen.aligned,
    )
    details: Document = {
        "models_dev_key": result.canonical,
        "rows": [_row_name(row.identity.row) for row in result.rows],
        "chosen_row": _row_name(chosen.identity.row),
        "tier": verdict.tier,
        "code": contracts.code(verdict.tier),
    }
    if verdict.reason is not None:
        details["reason"] = verdict.reason
    details["basis"] = chosen.identity.basis
    if aligned is not None:
        details["aligned_score"] = aligned.score
        details["aligned_sources"] = list(aligned.sources)
    if facts.context is not None:
        details["context"] = facts.context
        if facts.context_basis is not None:
            details["context_basis"] = facts.context_basis
    if chosen.card is not None:
        details["card_kind"] = chosen.card.kind
        details["card_url"] = chosen.card.url
    details["notes"] = list(verdict.notes)
    details["votes"] = dict(evidence.votes)
    details["efforts"] = dict(evidence.efforts)
    details["scores"] = dict(evidence.scores)
    return details


def _entry(result: IdentityResult, contracts: Contracts, index: Index) -> Document:
    """One `[[models]]` entry: a keyed catalog identity the inventory
    reaches, rated as its chosen row. `sort` is written exactly when there
    is an aligned score; an entry without one shows `-`, or a rated tier's
    code alone, which wt keeps and sorts last (Ruling P2). An empty
    `attributes` is left out."""
    chosen = result.chosen
    aligned = None if chosen.aligned is None else chosen.aligned.score
    entry: Document = {
        "identity_name": result.entry.identity_name,
        "identity_family": result.entry.identity_family,
        "display": display(contracts.code(chosen.verdict.tier), aligned),
    }
    if aligned is not None:
        entry["sort"] = aligned
    attributes = _attributes(chosen, index, result.canonical)
    if attributes:
        entry["attributes"] = attributes
    entry["assessment"] = _assessment(chosen)
    entry["details"] = _details(result, contracts)
    return entry


def _sources(assignment: Assignment, sources: Sources) -> Document:
    unresolved = {s.source: len(s.unresolved) for s in assignment.identity.sources()}
    tables: Document = {}
    for result in sources.results():
        table: Document = {
            "status": result.status,
            "fetched_at": result.fetched_at.strftime(STAMP),
            "records": result.records,
        }
        if result.name in unresolved:  # models.dev is not resolved against anything
            table["unresolved"] = unresolved[result.name]
        table["attribution"] = assignment.contracts.attribution[result.name]
        tables[result.name] = table
    return tables


def _alignment(assignment: Assignment) -> Document:
    """The bounds every line's answer is held within, then one table per
    fitted signal with the line that turns its score into index points, so a
    reader of the file alone can work an aligned score out again. Empty when
    no signal was fitted."""
    alignment = assignment.alignment
    if not alignment.fits:
        return {}
    return {
        "floor": alignment.floor,
        "ceiling": alignment.ceiling,
        **{
            signal: {
                "slope": fit.slope,
                "intercept": fit.intercept,
                "shared": fit.shared,
                "typical_miss": fit.typical_miss,
            }
            for signal, fit in alignment.fits.items()
        },
    }


def build_document(
    assignment: Assignment,
    inventory: Inventory,
    sources: Sources,
    now: datetime,
    *,
    catalog_version: str,
    scorer_version: str | None = None,
) -> Document:
    """The whole of `scores.toml`; `scorer_version` is left out when None.
    `[[models]]` holds one entry per keyed identity an inventory row
    reaches, in the order its first row comes; `[[unmatched]]` the rows that
    joined no catalog identity; a row of a key-less identity is written
    nowhere. An array with no entries is left out (an absent `[[unmatched]]`
    is an empty one), and so is `[alignment]` when no signal was fitted."""
    contracts = assignment.contracts
    doc: Document = {"schema": SCHEMA, "scorer": SCORER}
    if scorer_version is not None:
        doc["scorer_version"] = scorer_version
    doc["generated_at"] = now.strftime(STAMP)
    doc["catalog_version"] = catalog_version
    doc["contracts_version"] = contracts.version
    doc["inventory"] = {"registry": inventory.registry, "providers": dict(inventory.providers)}
    doc["sources"] = _sources(assignment, sources)
    alignment = _alignment(assignment)
    if alignment:
        doc["alignment"] = alignment
    index = assignment.identity.index
    arrays: Document = {
        "models": [_entry(result, contracts, index) for result in assignment.identities],
        "candidates": [_candidate(c, contracts) for c in assignment.candidates],
        "unmatched": [
            {"provider_id": entry.row.provider_id, "model_name": entry.row.model_name}
            for entry in assignment.identity.unmatched
        ],
        "unresolved": [
            {"source": record.source, "id": record.source_id, "score": record.score}
            for record in assignment.unresolved
        ],
    }
    doc.update({name: entries for name, entries in arrays.items() if entries})
    return doc


def _blocks(header: str, path: str, table: Document) -> list[str]:
    """One table of an entry as text: its header and plain values, then each
    table inside it under its full dotted header (`[models.details.votes]`),
    recursively. An empty table is a bare header, except one named in
    _LEFT_OUT_WHEN_EMPTY, which is left out."""
    plain = {key: value for key, value in table.items() if not isinstance(value, dict)}
    blocks = [f"{header}\n{tomli_w.dumps(plain)}"]
    for key, value in table.items():
        if not isinstance(value, dict) or (not value and key in _LEFT_OUT_WHEN_EMPTY):
            continue
        blocks.extend(_blocks(f"[{path}.{key}]", f"{path}.{key}", value))
    return blocks


def render(doc: Document) -> str:
    """The document as TOML text: the plain keys, `[inventory]`, `[sources.*]`,
    `[alignment]` and `[alignment.*]` first, then one block per entry of each
    array in ARRAYS, every table inside an entry under its full header."""
    parts = [tomli_w.dumps({key: value for key, value in doc.items() if key not in ARRAYS})]
    for name in ARRAYS:
        for entry in doc.get(name, []):
            parts.extend(_blocks(f"[[{name}]]", name, entry))
    return "\n".join(parts)


def write_text(path: Path, text: str) -> None:
    """Write a file atomically: a temporary file in the same directory, then
    a rename over `path`. A reader sees the old file or the new one."""
    path.parent.mkdir(parents=True, exist_ok=True)
    handle, name = tempfile.mkstemp(dir=path.parent, prefix=path.name + ".", suffix=".tmp")
    temporary = Path(name)
    try:
        with os.fdopen(handle, "w", encoding="utf-8") as stream:
            stream.write(text)
        temporary.replace(path)
    except BaseException:
        temporary.unlink(missing_ok=True)
        raise


def write_document(path: Path, doc: Document) -> None:
    """Write `scores.toml`, atomically."""
    write_text(path, render(doc))


def read_document(path: Path) -> Document:
    """Read `scores.toml` for `show` and `explain`. Raises OutputFileError
    when it is missing, is not TOML, or is not UTF-8 text."""
    try:
        text = path.read_text(encoding="utf-8")
    except OSError as exc:
        raise OutputFileError(
            f"cannot read {path}: {exc.strerror}; run `modeltiers run` to write it"
        ) from exc
    except UnicodeDecodeError as exc:
        raise OutputFileError(
            f"{path} is not UTF-8 text; run `modeltiers run` to write it again"
        ) from exc
    try:
        return tomllib.loads(text)
    except tomllib.TOMLDecodeError as exc:
        raise OutputFileError(
            f"{path} is not TOML ({exc}); run `modeltiers run` to write it again"
        ) from exc


def read_previous(path: Path) -> Document | None:
    """The existing file, for the change report. The file is advisory: one
    that is absent (a first run) or cannot be parsed reads as absent. Only
    `path` is read: a `tiers.toml` an older modeltiers left beside it is
    neither read nor removed."""
    try:
        return read_document(path)
    except OutputFileError:
        return None
