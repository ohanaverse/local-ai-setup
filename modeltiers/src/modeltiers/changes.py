"""The change report: the new document against the existing output file,
keyed on `identity_name` (an entry that names none, on its pair). Both sides
are plain documents, so a file written by an older version is compared by
whatever fields it has."""

from pathlib import Path

from modeltiers.contracts import SOURCES
from modeltiers.show import (
    Document,
    candidate_name,
    entries,
    model_entries,
    model_name,
    pair_name,
    table,
    table_lines,
)


def _states(doc: Document) -> dict[str, tuple[str, str]]:
    """identity name -> (tier, confidence), in file order. An entry that names
    no identity (a file an older, per-row modeltiers wrote) is keyed by its
    pair and read by the fields it has of its own: its top-level tier and
    confidence. Every entry therefore reads as added or removed by name --
    a pair never equals an identity name, so nothing is ever compared tier
    against tier across the two shapes."""
    states: dict[str, tuple[str, str]] = {}
    # `entries` and `model_entries` walk the same `[[models]]` list, index for
    # index: the raw row carries the pair, the flat entry the written rating.
    for row, entry in zip(entries(doc, "models"), model_entries(doc), strict=True):
        name = model_name(entry)
        if name == "?":
            name = pair_name(row)
        tier = entry.get("tier", row.get("tier", "?"))
        confidence = entry.get("confidence", row.get("confidence", "?"))
        states[name] = (str(tier), str(confidence))
    return states


def _unmatched(doc: Document) -> int:
    return len(entries(doc, "unmatched"))


def _candidates(doc: Document) -> dict[str, str]:
    return {candidate_name(c).lower(): str(c.get("tier", "?")) for c in entries(doc, "candidates")}


def _source_statuses(old: Document, new: Document) -> str:
    def status(doc: Document, name: str) -> str:
        return str(table(table(doc.get("sources")).get(name)).get("status", "?"))

    parts = []
    for name in SOURCES:
        now, was = status(new, name), status(old, name)
        parts.append(f"{name} {now}" if now == was else f"{name} {now} (was {was})")
    return ", ".join(parts)


def change_lines(old: Document | None, new: Document, path: Path) -> list[str]:
    """What `run` prints before it writes. With no existing file it says so
    and prints the full table."""
    if old is None:
        return [f"changes: no existing file at {path}; the full table follows", *table_lines(new)]
    before, after = _states(old), _states(new)
    lines = [f"changes since {old.get('generated_at', 'an undated file')}:"]
    confidence_only = 0
    for name, (tier, confidence) in after.items():
        if name not in before:
            lines.append(f"  added: {name} {tier}")
            continue
        was, was_confidence = before[name]
        if tier == was:
            confidence_only += confidence != was_confidence
        else:
            lines.append(f"  tier: {name} {was} -> {tier}")
    lines.extend(
        f"  removed: {name} (was {was})" for name, (was, _) in before.items() if name not in after
    )
    unmatched, was_unmatched = _unmatched(new), _unmatched(old)
    if unmatched != was_unmatched:
        lines.append(f"  unmatched rows: {unmatched} (was {was_unmatched})")
    if len(lines) == 1:
        lines.append("  no model changed tier, was added or was removed")
    old_candidates, new_candidates = _candidates(old), _candidates(new)
    added = sum(1 for key in new_candidates if key not in old_candidates)
    removed = sum(1 for key in old_candidates if key not in new_candidates)
    moved = sum(1 for key, tier in new_candidates.items() if old_candidates.get(key, tier) != tier)
    lines.append(f"  confidence only: {confidence_only}")
    lines.append(f"  candidates: {added} added, {removed} removed, {moved} changed tier")
    lines.append(f"  sources: {_source_statuses(old, new)}")
    return lines
