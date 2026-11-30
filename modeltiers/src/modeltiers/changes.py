"""The change report: the new document against the existing output file,
keyed on `identity_name`. Both sides are plain documents, so a file written
by an older version is compared by whatever fields it has."""

from pathlib import Path

from modeltiers.contracts import SOURCES
from modeltiers.show import (
    Document,
    candidate_name,
    entries,
    model_entries,
    model_name,
    table,
    table_lines,
)


def _states(doc: Document) -> dict[str, tuple[str, str]]:
    """identity name -> (tier, confidence), in file order. An entry that names
    no identity (a file another scorer wrote) reads as `?`."""
    return {
        model_name(entry): (str(entry.get("tier", "?")), str(entry.get("confidence", "?")))
        for entry in model_entries(doc)
    }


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
