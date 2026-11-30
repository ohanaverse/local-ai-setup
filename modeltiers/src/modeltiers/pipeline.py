"""The stages after loading, run in order over one inventory and one set of
sources: `resolve_all` (identity), then `assign_all` (tiers)."""

from collections.abc import Mapping, Sequence
from dataclasses import dataclass

from modeltiers import aliases as aliases_mod
from modeltiers import align, assign, cards, identity
from modeltiers.aliases import SOURCES, Aliases
from modeltiers.align import Aligned, Alignment
from modeltiers.assign import Evidence, Facts, SentinelResult, Verdict
from modeltiers.cards import Card, Vendors
from modeltiers.catalog import Catalog, CatalogIdentity
from modeltiers.contracts import RANK, Contracts
from modeltiers.errors import ConfigError
from modeltiers.identity import Index, Match, RowIdentity, SourceIdentity, shown
from modeltiers.loader import Sources
from modeltiers.records import Inventory, ModelsDev, ModelsDevRow, ScoreRecord

# How an [[ignore]]d row's reason was written into an entry's `notes` by the
# alias resolution this join replaced; the change report still matches on it.
IGNORED_NOTE = "ignored: "


@dataclass(frozen=True)
class Identity:
    """Every inventory row and every source record, joined or not."""

    index: Index
    rows: tuple[RowIdentity, ...]  # one per inventory row, in wt's order
    openrouter: SourceIdentity
    arena: SourceIdentity
    epoch: SourceIdentity
    # alias source ids absent from this run's data, then catalog keys that are
    # in neither models.dev nor an alias
    warnings: tuple[str, ...]

    def sources(self) -> tuple[SourceIdentity, ...]:
        """The three benchmark sources, in the order the report lists them."""
        return tuple(self.source(name) for name in SOURCES)

    def source(self, name: str) -> SourceIdentity:
        found: SourceIdentity = getattr(self, name)
        return found

    @property
    def unmatched(self) -> tuple[RowIdentity, ...]:
        """Rows that name no catalog identity, or one the catalog lacks."""
        return tuple(r for r in self.rows if r.state == identity.UNMATCHED)

    @property
    def keyless(self) -> tuple[RowIdentity, ...]:
        """Rows whose catalog identity has no models.dev key."""
        return tuple(r for r in self.rows if r.state == identity.KEYLESS)


def checked_index(modelsdev: ModelsDev, aliases: Aliases) -> Index:
    """The index of one models.dev snapshot, once the aliases are checked
    against its keys. Raises ConfigError for an alias whose canonical is
    neither a models.dev key nor anchored by a source id, and for one that
    declares a key reading the same as another."""
    modelsdev_keys = tuple(r.canonical for r in modelsdev.rows if r.canonical)
    aliases_mod.check_anchored(aliases, modelsdev_keys)
    aliases_mod.check_spelling(aliases, modelsdev_keys)
    return identity.build_index(modelsdev, aliases)


def _missing_keys(rows: Sequence[RowIdentity], index: Index) -> list[str]:
    """One warning per keyed identity, in first-row order, whose key is
    neither a models.dev key nor declared by an alias: nothing can score it."""
    warned: list[str] = []
    seen: set[str] = set()
    for row in rows:
        entry = row.entry
        if row.canonical is None or entry is None or entry.identity_name in seen:
            continue
        seen.add(entry.identity_name)
        if index.spelling(row.canonical) is None:
            warned.append(
                f"catalog key {shown(row.canonical)} (identity {shown(entry.identity_name)}) "
                "is not a models.dev key in this run's data; its entry is written without a score"
            )
    return warned


def resolve_all(
    inventory: Inventory, sources: Sources, aliases: Aliases, catalog: Catalog
) -> Identity:
    """Join the inventory to the catalog and resolve the three benchmark
    sources, against one models.dev snapshot. Only the source half of
    `aliases` is read. Raises ConfigError for an alias `checked_index`
    refuses."""
    index = checked_index(sources.modelsdev.data, aliases)
    data = {name: getattr(sources, name).data for name in SOURCES}
    present = {name: frozenset(r.source_id for r in records) for name, records in data.items()}
    rows = tuple(identity.join_row(row, catalog, index) for row in inventory.rows)
    return Identity(
        index=index,
        rows=rows,
        warnings=(*aliases_mod.stale_ids(aliases, present), *_missing_keys(rows, index)),
        **{
            name: identity.resolve_source(name, records, index, aliases)
            for name, records in data.items()
        },
    )


@dataclass(frozen=True, kw_only=True)
class Rated:
    """What a key's records and models.dev rows come to: the part an
    inventory model's entry and a candidate's have in common."""

    open_weights: bool | None  # None: ignored, or the key has no models.dev rows
    aligned: Aligned | None  # None: ignored, or no score the alignment can use
    evidence: Evidence
    facts: Facts
    verdict: Verdict
    card: Card | None = None  # where a click-through goes; None: nothing to link


@dataclass(frozen=True, kw_only=True)
class ModelResult(Rated):
    """One keyed inventory row, with its tier."""

    identity: RowIdentity


@dataclass(frozen=True)
class IdentityResult:
    """One keyed catalog identity the inventory reaches: its rows' results in
    wt's order, and the one that stands for the identity."""

    entry: CatalogIdentity
    canonical: str  # in the stored spelling
    rows: tuple[ModelResult, ...]
    chosen: ModelResult  # the lowest tier; on a tie, the first row

    @property
    def disagree(self) -> bool:
        """True when the rows end in more than one tier."""
        return len({row.verdict.tier for row in self.rows}) > 1


def collapse(models: Sequence[ModelResult]) -> tuple[IdentityResult, ...]:
    """One result per identity, in the order its first row comes. Each row
    was rated on its own (a cloud row on its host's context, a local row with
    the context gate skipped); the identity takes the lowest of their tiers,
    and of rows tied at it the first."""
    groups: dict[str, tuple[CatalogIdentity, str, list[ModelResult]]] = {}
    for model in models:
        entry, canonical = model.identity.entry, model.identity.canonical
        if entry is None or canonical is None:
            raise ValueError("collapse: every model result is a keyed row")
        groups.setdefault(entry.identity_name, (entry, canonical, []))[2].append(model)
    return tuple(
        IdentityResult(
            entry=entry,
            canonical=canonical,
            rows=tuple(rows),
            # min keeps the first of equal ranks: a tie goes to the first row.
            chosen=min(rows, key=lambda row: RANK[row.verdict.tier]),
        )
        for entry, canonical, rows in groups.values()
    )


@dataclass(frozen=True, kw_only=True)
class Candidate(Rated):
    """A key with at least one vote and no inventory row."""

    canonical: str  # in the stored spelling
    resolved_by: str  # the earliest of alias, host, normalized among its records


@dataclass(frozen=True)
class Assignment:
    """Everything `tiers.toml` is built from."""

    identity: Identity
    contracts: Contracts
    models: tuple[ModelResult, ...]  # one per keyed row, in wt's order
    identities: tuple[IdentityResult, ...]  # `models` collapsed per identity
    candidates: tuple[Candidate, ...]  # rank descending, then key
    alignment: Alignment  # this run's fits, which every `aligned` was made with
    unresolved: tuple[ScoreRecord, ...]  # at or above a standard floor; source, then score
    sentinels: tuple[SentinelResult, ...]

    @property
    def sentinels_ok(self) -> bool:
        return all(result.ok for result in self.sentinels)


OPENROUTER_SIGNAL = "intelligence_index"  # the signal OpenRouter votes
_RESOLUTION_ORDER = (identity.ALIAS, identity.HOST, identity.NORMALIZED)


def _matches(result: Identity, key: str, contracts: Contracts) -> dict[str, Match]:
    """The key's best record per signal, for the signals whose source has one."""
    found: dict[str, Match] = {}
    for name, signal in contracts.signals.items():
        match = result.source(signal.source).best.get(key.lower())
        if match is not None:
            found[name] = match
    return found


def _weigh(matches: Mapping[str, Match], contracts: Contracts) -> Evidence:
    return assign.weigh({name: match.record for name, match in matches.items()}, contracts)


def _open_weights(rows: Sequence[ModelsDevRow]) -> bool | None:
    """True when any models.dev row of a key says its weights are open; None
    when the key has no rows to say either way."""
    return any(row.open_weights for row in rows) if rows else None


def _voting_scores(evidence: Evidence, contracts: Contracts) -> dict[str, float]:
    """The scores that vote, without the evidence-only ones beside them."""
    return {name: evidence.scores[name] for name in contracts.signals if name in evidence.scores}


def _alignment(result: Identity, contracts: Contracts, min_shared: int) -> Alignment:
    """The fits over every key any source scored, inventory row or not. A
    key's voting score is its best record's, as `assign.weigh` takes it."""
    scores: dict[str, dict[str, float]] = {}
    for name, signal in contracts.signals.items():
        for lower, match in result.source(signal.source).best.items():
            scores.setdefault(lower, {})[name] = match.record.score
    return align.fit_all(scores, min_shared=min_shared)


def _rate(
    result: Identity,
    key: str,
    matches: Mapping[str, Match],
    contracts: Contracts,
    alignment: Alignment,
    vendors: Vendors,
    *,
    location: str | None,
    host_row: ModelsDevRow | None,
) -> Rated:
    """Everything a key's best records and models.dev rows decide, the same
    for an inventory row and for a candidate. `location` and `host_row` are
    the inventory row's; a candidate has neither."""
    evidence = _weigh(matches, contracts)
    rows = result.index.rows_for(key)
    facts = assign.gather(rows, location=location, host_row=host_row)
    scored = matches.get(OPENROUTER_SIGNAL)
    return Rated(
        open_weights=_open_weights(rows),
        aligned=align.aligned(_voting_scores(evidence, contracts), alignment),
        evidence=evidence,
        facts=facts,
        verdict=assign.decide(evidence, facts, contracts),
        card=cards.card_for(key, None if scored is None else scored.record, vendors),
    )


def _model(
    entry: RowIdentity,
    key: str,
    result: Identity,
    contracts: Contracts,
    alignment: Alignment,
    vendors: Vendors,
) -> ModelResult:
    """One keyed row, rated on its own: a cloud row gated on its host's
    context (the key's largest row's without a host row), a local row with
    the context gate skipped."""
    rated = _rate(
        result,
        key,
        _matches(result, key, contracts),
        contracts,
        alignment,
        vendors,
        location=entry.row.location,
        host_row=entry.host_row,
    )
    return ModelResult(
        identity=entry,
        open_weights=rated.open_weights,
        aligned=rated.aligned,
        evidence=rated.evidence,
        facts=rated.facts,
        verdict=rated.verdict,
        card=rated.card,
    )


def _candidates(
    result: Identity, contracts: Contracts, alignment: Alignment, vendors: Vendors
) -> tuple[Candidate, ...]:
    # Every key a keyed row reached; key-less and unmatched rows hold none.
    held = {entry.canonical.lower() for entry in result.rows if entry.canonical is not None}
    keys: dict[str, str] = {}
    for source in result.sources():
        for lower, match in source.best.items():
            if lower not in held:
                keys.setdefault(lower, match.canonical)
    found: list[Candidate] = []
    for key in keys.values():
        matches = _matches(result, key, contracts)
        steps = {match.resolved_by for match in matches.values()}
        rated = _rate(
            result, key, matches, contracts, alignment, vendors, location=None, host_row=None
        )
        found.append(
            Candidate(
                canonical=key,
                resolved_by=next(step for step in _RESOLUTION_ORDER if step in steps),
                open_weights=rated.open_weights,
                aligned=rated.aligned,
                evidence=rated.evidence,
                facts=rated.facts,
                verdict=rated.verdict,
                card=rated.card,
            )
        )
    found.sort(key=lambda c: (-RANK[c.verdict.tier], c.canonical.lower()))
    return tuple(found)


def _unresolved(result: Identity, contracts: Contracts) -> tuple[ScoreRecord, ...]:
    """Unresolved records at or above their signal's standard floor: the best
    record of each id, in source order and then by score, highest first."""
    floors = {signal.source: signal.floors["standard"] for signal in contracts.signals.values()}
    listed: list[ScoreRecord] = []
    for source in result.sources():
        best: dict[str, ScoreRecord] = {}
        for record in source.unresolved:
            if record.score < floors[source.source]:
                continue
            if record.source_id not in best or record.score > best[record.source_id].score:
                best[record.source_id] = record
        listed.extend(sorted(best.values(), key=lambda record: -record.score))
    return tuple(listed)


def _sentinels(result: Identity, contracts: Contracts) -> tuple[SentinelResult, ...]:
    checked: list[SentinelResult] = []
    for number, sentinel in enumerate(contracts.sentinels, start=1):
        key = result.index.spelling(sentinel.canonical)
        if key is None:
            raise ConfigError(
                f"{contracts.origin}: [[sentinels]] #{number} ({sentinel.canonical}): "
                "not a canonical key in this run's models.dev data or in aliases.toml"
            )
        evidence = _weigh(_matches(result, key, contracts), contracts)
        checked.append(assign.check_sentinel(sentinel, key, evidence))
    return tuple(checked)


def assign_all(
    result: Identity,
    contracts: Contracts,
    *,
    min_shared: int = align.MIN_SHARED,
    vendors: Vendors | None = None,
) -> Assignment:
    """Give every keyed row its tier and its aligned score, then collapse
    the rows into one result per identity. Raises
    ConfigError for a sentinel whose canonical is not a known key. A failed
    sentinel is not an error here: it is in `Assignment.sentinels`, and the
    caller writes nothing. `min_shared` is the fewest shared models a signal
    is fitted to the intelligence index on. `vendors` is each lab's catalog
    address (`cards.refresh`); without it no card links to a lab."""
    labs = vendors or {}
    sentinels = _sentinels(result, contracts)
    alignment = _alignment(result, contracts, min_shared)
    models = tuple(
        _model(entry, entry.canonical, result, contracts, alignment, labs)
        for entry in result.rows
        if entry.canonical is not None
    )
    return Assignment(
        identity=result,
        contracts=contracts,
        models=models,
        identities=collapse(models),
        candidates=_candidates(result, contracts, alignment, labs),
        alignment=alignment,
        unresolved=_unresolved(result, contracts),
        sentinels=sentinels,
    )
