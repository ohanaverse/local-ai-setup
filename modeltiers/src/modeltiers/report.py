"""What `run` prints from the pipeline's own results: how every inventory row
joined the catalog, the unmatched list, the identities whose rows disagree,
the unresolved records and the sentinel check. The change report is
`changes.py`; the table is `show.py`."""

from modeltiers.identity import INHERITED, RowIdentity, shown
from modeltiers.pipeline import Assignment, Identity, ModelResult
from modeltiers.show import short

# The most rows a disagreement line names; the rest are counted.
DISAGREEMENT_ROWS = 4


def _name(entry: RowIdentity) -> str:
    return f"{entry.row.provider_id}/{entry.row.model_name}"


def _outcome(entry: RowIdentity) -> str:
    extras = list(entry.notes)
    if entry.entry is None:
        outcome = "unmatched"
    elif entry.canonical is None:
        outcome = f"{entry.entry.identity_name}  (no models.dev key)"
    else:
        outcome = f"{entry.entry.identity_name} -> {entry.canonical}"
        if entry.basis == INHERITED:
            extras.insert(0, INHERITED)
    return f"{outcome} [{'; '.join(extras)}]" if extras else outcome


def identity_lines(result: Identity) -> list[str]:
    """The identity section of the report, one string per line: a row per
    inventory model in wt's order (its identity and key, its identity alone,
    or unmatched), then the unmatched list."""
    rows = result.rows
    keyed = sum(1 for r in rows if r.canonical is not None)
    unmatched = result.unmatched
    width = max((len(_name(r)) for r in rows), default=0)
    lines = [
        f"identity: {len(rows)} rows: {keyed} with a models.dev key, "
        f"{len(result.keyless)} without a key, {len(unmatched)} unmatched"
    ]
    lines.extend(f"  {_name(r):<{width}}  {_outcome(r)}" for r in rows)
    lines.append(
        f"unmatched: {len(unmatched)} (each needs an identity: wt-model identity add, "
        "or wt-model identity suggest)"
    )
    lines.extend(f"  {_name(r)}" for r in unmatched)
    return lines


def disagreement_lines(assignment: Assignment) -> list[str]:
    """One stderr line per identity whose rows end in different tiers: the
    first rows with their tiers, and the tier written for the identity."""

    def row(model: ModelResult) -> str:
        return f"{shown(_name(model.identity))} {model.verdict.tier}"

    lines = []
    for found in assignment.identities:
        if not found.disagree:
            continue
        named = [row(model) for model in found.rows[:DISAGREEMENT_ROWS]]
        rest = len(found.rows) - DISAGREEMENT_ROWS
        if rest > 0:
            named.append(f"and {rest} more")
        tier = found.chosen.verdict.tier
        lines.append(
            f"warning: identity {shown(found.entry.identity_name)}: rows disagree "
            f"({', '.join(named)}); the lowest, {tier}, is written"
        )
    return lines


def unresolved_lines(assignment: Assignment) -> list[str]:
    """The source records no step resolved: those at or above their signal's
    standard floor by name, then one count line per benchmark source."""
    listed = assignment.unresolved
    lines = [
        f"unresolved: {len(listed)} at or above a standard floor "
        "(each needs an [[alias]] or an [[ignore]] in aliases.toml, "
        "or is left open until evidence identifies it)"
    ]
    lines.extend(f"  {r.source}  {r.source_id}  {short(r.score)}" for r in listed)
    lines.extend(
        f"  {s.source}: {len(s.unresolved)} of {s.records} records unresolved, "
        f"{s.ignored} ignored, {len(s.best)} keys resolved"
        for s in assignment.identity.sources()
    )
    return lines


def alignment_lines(assignment: Assignment) -> list[str]:
    """One line per signal fitted to the intelligence index: how many models
    the line rests on and how far it typically misses."""
    return [
        f"alignment: {fit.signal} on {fit.shared} shared models, "
        f"typical miss {fit.typical_miss:.1f} points"
        for fit in assignment.alignment.fits.values()
    ]


def alignment_warnings(assignment: Assignment) -> list[str]:
    """One line per signal that models have and no line was fitted for."""
    return [
        f"alignment: {signal} is in no aligned score: {reason}"
        for signal, reason in assignment.alignment.refused.items()
    ]


def sentinel_lines(assignment: Assignment) -> list[str]:
    """One line when every sentinel holds. Otherwise every sentinel: its
    scores, its votes, its pinned values and what differs."""
    results = assignment.sentinels
    failed = [r for r in results if not r.ok]
    if not failed:
        return [f"sentinels: {len(results)} of {len(results)} hold"]
    lines = [f"sentinels: {len(failed)} of {len(results)} FAILED"]
    for result in results:
        evidence, pinned = result.evidence, result.sentinel
        scores = ", ".join(f"{k} {short(v)}" for k, v in evidence.scores.items()) or "none"
        votes = ", ".join(f"{k} {v}" for k, v in evidence.votes.items()) or "none"
        pins = ", ".join(f"{k} {v}" for k, v in pinned.votes.items()) or "none"
        lines.append(f"  {'ok  ' if result.ok else 'FAIL'}  {result.canonical}")
        lines.append(f"        scores:  {scores}")
        lines.append(f"        votes:   {votes}; tier before the gates {evidence.pre_gate}")
        lines.append(f"        pinned:  {pins}; tier {pinned.tier}")
        lines.extend(f"        differs: {problem}" for problem in result.problems)
    return lines
