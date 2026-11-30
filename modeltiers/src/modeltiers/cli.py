"""The `modeltiers` command line.

`main` builds the real dependencies; a test passes its own `Deps`, so no test
reaches the network, the clock or wt.
"""

import argparse
import sys
import time
from collections.abc import Callable
from dataclasses import dataclass, field
from datetime import UTC, datetime
from functools import partial
from math import inf
from pathlib import Path

from modeltiers import aliases as aliases_mod
from modeltiers import (
    align,
    cards,
    changes,
    identity,
    ladder,
    loader,
    output,
    page,
    paths,
    pipeline,
    report,
    show,
    snapshots,
)
from modeltiers import catalog as catalog_mod
from modeltiers import contracts as contracts_mod
from modeltiers import inventory as inventory_mod
from modeltiers.catalog import RunIdentity
from modeltiers.errors import ConfigError, ModelTiersError
from modeltiers.fetch import Fetcher, Resolver, Sleep, http_fetcher, http_resolver
from modeltiers.identity import printable
from modeltiers.inventory import RunWt
from modeltiers.loader import ScoreRecords, SourceResult, SourceSpec, SourceSpecs
from modeltiers.records import Inventory, ModelsDev

EXIT_OK = 0
EXIT_ERROR = 1
EXIT_STALE = 2
EXIT_SENTINEL = 3


def _utc_now() -> datetime:
    return datetime.now(UTC)


@dataclass(frozen=True)
class Deps:
    """Everything a command takes from outside the process."""

    fetcher: Fetcher = http_fetcher
    sleep: Sleep = time.sleep
    now: Callable[[], datetime] = _utc_now
    run_wt: RunWt = inventory_mod.run_wt
    run_identity: RunIdentity = catalog_mod.run_wt_identity
    specs: SourceSpecs = field(default_factory=loader.build_specs)
    aliases_path: Path | None = None  # None: the committed data/aliases.toml
    contracts_path: Path | None = None  # None: the committed data/contracts.toml
    vendors_path: Path | None = None  # None: the committed data/vendors.toml
    resolver: Resolver = http_resolver  # follows a lab's catalog address to where it ends
    align_min: int = align.MIN_SHARED  # the fewest shared models a signal is aligned on


def _warn(message: str) -> None:
    print(f"warning: {message}", file=sys.stderr)


def _run_failed(code: int, reason: str) -> None:
    """The last thing a failed `run` prints: a blank line, then one line that
    says in capitals that it failed and that `scores.toml` was not written, so
    it is not mistaken for one more note among the report's lines."""
    print(
        f"\nERROR: modeltiers run FAILED (exit {code}): {reason.rstrip('.')}; "
        "scores.toml was not written.",
        file=sys.stderr,
    )


def _source_line(result: SourceResult[ModelsDev] | SourceResult[ScoreRecords]) -> str:
    return (
        f"{result.name}: {result.status}, {result.records} records, "
        f"fetched {result.fetched_at.strftime(contracts_mod.STAMP)}"
    )


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="modeltiers",
        description="Advisory capability tiers for the models wt knows.",
    )
    commands = parser.add_subparsers(dest="command", required=True)
    run = commands.add_parser(
        "run", help="fetch, resolve, assign, print the change report, write scores.toml"
    )
    run.add_argument(
        "--dry-run",
        action="store_true",
        help=(
            "do everything except write the output file; the exit code is the real run's, "
            "except that a redirected registry, which the real run refuses with 1, only warns"
        ),
    )
    run.add_argument(
        "--offline",
        action="store_true",
        help="fetch nothing; read each source's newest good snapshot",
    )
    run.add_argument(
        "--inventory",
        metavar="FILE",
        type=Path,
        help="read saved `wt-model model list --json` output instead of running wt-model",
    )
    run.add_argument(
        "--catalog",
        metavar="FILE",
        type=Path,
        help="read saved `wt-model identity list --json` output instead of running wt-model",
    )
    shown = commands.add_parser("show", help="print the tier table from scores.toml")
    shown.add_argument("--candidates", action="store_true", help="list the candidates too")
    shown.add_argument(
        "--sort",
        choices=show.SORT_COLUMNS,
        default=show.DEFAULT_SORT,
        metavar="COLUMN",
        help=(
            f"order the rows by one of {', '.join(show.SORT_COLUMNS)}: highest first, "
            "rows with no value last; `model` is alphabetical "
            f"(default: {show.DEFAULT_SORT})"
        ),
    )
    shown.add_argument(
        "--wide",
        action="store_true",
        help=(
            "add open weights, context, the scores, the aligned score and the number "
            "of scores it rests on to the table"
        ),
    )
    shown.add_argument(
        "--html",
        metavar="FILE",
        type=Path,
        help=(
            "write the table as one self-contained page, every model and candidate with "
            "every column, to sort and filter in a browser; prints only where it wrote"
        ),
    )
    explain = commands.add_parser(
        "explain", help="print how one model was identified and why it has its tier"
    )
    explain.add_argument(
        "model", help="provider_id/model_name, an identity name, or a canonical key"
    )
    rungs = commands.add_parser(
        "ladder",
        help=(
            "print one signal's resolved scores from the newest snapshots, highest first, "
            "with the gap under each: where a floor can go"
        ),
    )
    rungs.add_argument("signal", choices=ladder.CHOICES)
    rungs.add_argument(
        "--low", type=float, default=-inf, metavar="SCORE", help="leave out lower scores"
    )
    rungs.add_argument(
        "--high", type=float, default=inf, metavar="SCORE", help="leave out higher scores"
    )
    return parser


def _check_registry(inventory: Inventory, *, dry_run: bool) -> None:
    """Refuse a run whose inventory came from a redirected registry: wt
    follows WT_REGISTRY and the output path does not, so a scratch inventory
    would replace the real scores.toml. `--dry-run` writes nothing, so it goes
    on and says that the same run without it would stop here."""
    if paths.out_is_overridden() or paths.registry_is_beside_output(inventory.registry):
        return
    out = paths.output_path()
    found = (
        f"the inventory came from {inventory.registry}, which is not {out.parent / 'registry.toml'}"
    )
    remedy = f"Set {paths.OUT_ENV} to write somewhere else"
    if not dry_run:
        raise ConfigError(f"{found}; refusing to replace {out} from it. {remedy}")
    _warn(f"{found}; without --dry-run this run is refused and exits 1. {remedy}")


def _vendor_links(
    vendors: cards.Vendors, cache: Path, deps: Deps, *, offline: bool
) -> dict[str, str]:
    """Where each lab's catalog is now: its redirects followed (unless
    `offline`) and the answer kept for the next run. A lab that does not
    answer keeps the address it had, and only an address a check confirmed is
    kept; the cache is only a convenience, so one that cannot be written is a
    warning."""
    kept = cards.read_cache(cache, vendors)
    found = cards.refresh(vendors, kept, None if offline else deps.resolver, _warn)
    now_kept = {**kept, **{prefix: found.urls[prefix] for prefix in found.answered}}
    if now_kept != kept:
        try:
            output.write_text(cache / cards.CACHE_FILE, cards.cache_text(now_kept, vendors))
        except OSError as exc:
            _warn(f"cannot keep the vendor links in {cache}: {exc.strerror}")
    return found.urls


def _run(args: argparse.Namespace, deps: Deps) -> int:
    # Before the inventory is read and before any fetch: a bad data file
    # costs no download.
    aliases = aliases_mod.load_aliases(deps.aliases_path)
    contracts = contracts_mod.load_contracts(deps.contracts_path)
    vendors = cards.load_vendors(deps.vendors_path)
    inventory = inventory_mod.load_inventory(path=args.inventory, run_wt=deps.run_wt)
    _check_registry(inventory, dry_run=args.dry_run)
    catalog = catalog_mod.load_catalog(path=args.catalog, run_wt=deps.run_identity)
    # An alias key the catalog has no identity for is refused here, still
    # before any fetch: the bridge between the two hand-kept files.
    aliases_mod.check_bridge(aliases, catalog)
    for note in catalog.notes:
        _warn(f"catalog: {printable(note)}")
    if not inventory.identity_keys:
        _warn("the inventory has no identity_name on any row; every row will be unmatched")
    for line in inventory_mod.provider_warnings(inventory):
        _warn(line)
    now = deps.now()
    cache = paths.cache_dir()
    sources = loader.load_all(
        deps.specs,
        cache=cache,
        fetcher=deps.fetcher,
        sleep=deps.sleep,
        now=now,
        offline=args.offline,
        warn=_warn,
    )
    labs = _vendor_links(vendors, cache, deps, offline=args.offline)
    identity = pipeline.resolve_all(inventory, sources, aliases, catalog)
    for line in identity.warnings:
        _warn(line)
    assignment = pipeline.assign_all(identity, contracts, min_shared=deps.align_min, vendors=labs)
    for line in report.disagreement_lines(assignment):  # each already begins `warning: `
        print(line, file=sys.stderr)
    for line in report.alignment_warnings(assignment):
        _warn(line)
    print(
        f"inventory: {len(inventory.rows)} models "
        f"({inventory.native_dropped} native rows dropped), registry {inventory.registry}"
    )
    keyed = sum(1 for item in catalog.identities if item.key is not None)
    print(
        f"catalog: {catalog.version}, {len(catalog.identities)} identities "
        f"({keyed} with a models.dev key)"
    )
    for result in sources.results():
        print(_source_line(result))
    for line in (
        *report.identity_lines(identity),
        *report.unresolved_lines(assignment),
        *report.sentinel_lines(assignment),
        *report.alignment_lines(assignment),
    ):
        print(line)
    if not assignment.sentinels_ok:
        _run_failed(
            EXIT_SENTINEL,
            f"a sentinel moved. If the move is real, edit {contracts.origin} "
            "(guide 12, step 5, or the wt-sentinel-failure skill)",
        )
        return EXIT_SENTINEL
    out = paths.output_path()
    document = output.build_document(
        assignment,
        inventory,
        sources,
        now,
        catalog_version=catalog.version,
        scorer_version=output.scorer_version(),
    )
    # A first run has no previous file: "no existing file", never an error.
    previous = output.read_previous(out)
    if previous is None and out.exists():
        _warn(f"{out} cannot be read as TOML; it is treated as absent")
    for line in (
        *changes.change_lines(previous, document, out),
        *show.attribution_lines(document),
    ):
        print(line)
    if args.dry_run:
        print(f"dry run: {out} not written")
    else:
        output.write_document(out, document)
        if not args.offline:
            # scores.toml is already on disk: a failed cleanup must not reach
            # main's "scores.toml was not written" line.
            try:
                for result in sources.results():
                    snapshots.prune(cache, result.name)
            except OSError as exc:
                _warn(f"could not prune old snapshots: {exc}")
        print(f"wrote {out}")
    return EXIT_STALE if any(r.fallback for r in sources.results()) else EXIT_OK


def _show(args: argparse.Namespace, deps: Deps) -> int:
    document = output.read_document(paths.output_path())
    now = deps.now()
    warning = show.stale_warning(document, now)
    if warning is not None:
        _warn(warning)
    if args.html is not None:
        target: Path = args.html.resolve()
        # The same file, not the same spelling: on a file system that ignores
        # case `SCORES.toml` is scores.toml, and the two paths differ.
        if target.exists() and target.samefile(paths.output_path()):
            raise ConfigError(
                f"--html {target} is scores.toml itself; name another file for the page"
            )
        output.write_text(target, page.page_html(document, now, sort=args.sort))
        print(f"wrote {target}")
        return EXIT_OK
    for line in (
        show.age_line(document, now),
        *show.table_lines(document, candidates=args.candidates, sort=args.sort, wide=args.wide),
        *show.attribution_lines(document),
    ):
        print(line)
    return EXIT_OK


def _explain(args: argparse.Namespace, deps: Deps) -> int:
    document = output.read_document(paths.output_path())
    lines = show.explain_lines(document, args.model)
    if lines is None:
        print(
            f"modeltiers: no model, identity name or canonical key {args.model!r} "
            f"in scores.toml generated {document.get('generated_at', 'at an unknown time')}",
            file=sys.stderr,
        )
        return EXIT_ERROR
    for line in lines:
        print(line)
    return EXIT_OK


def _ladder(args: argparse.Namespace, deps: Deps) -> int:
    """Reads the newest good snapshot of models.dev and of the signal's own
    source, and nothing else: no fetch, no wt, no output file."""
    aliases = aliases_mod.load_aliases(deps.aliases_path)
    source = contracts_mod.SIGNAL_SOURCE[args.signal.removesuffix(contracts_mod.CI_LOWER)]
    spec: SourceSpec[ScoreRecords] = getattr(deps.specs, source)
    load = partial(
        loader.load_source,
        cache=paths.cache_dir(),
        fetcher=deps.fetcher,
        sleep=deps.sleep,
        now=deps.now(),
        offline=True,
        warn=_warn,
    )
    modelsdev = load(deps.specs.modelsdev)
    scored = load(spec)
    index = pipeline.checked_index(modelsdev.data, aliases)
    best = identity.resolve_source(source, scored.data, index, aliases).best.values()
    lines = ladder.ladder_lines(
        best, lower_bound=args.signal.endswith(contracts_mod.CI_LOWER), low=args.low, high=args.high
    )
    if not lines:
        print(
            f"modeltiers: no resolved {args.signal} score from {args.low} to {args.high}",
            file=sys.stderr,
        )
        return EXIT_ERROR
    for line in (_source_line(modelsdev), _source_line(scored), *lines):
        print(line)
    return EXIT_OK


_COMMANDS: dict[str, Callable[[argparse.Namespace, Deps], int]] = {
    "run": _run,
    "show": _show,
    "explain": _explain,
    "ladder": _ladder,
}


def main(argv: list[str] | None = None, *, deps: Deps | None = None) -> int:
    args = _parser().parse_args(argv)
    try:
        return _COMMANDS[args.command](args, deps or Deps())
    # OSError covers the cache and the output paths: an unwritable, unreadable
    # or non-directory MODELTIERS_CACHE (or a full disk) is a user-facing
    # condition like any other, not a traceback.
    except (ModelTiersError, OSError) as exc:
        if args.command == "run":
            _run_failed(EXIT_ERROR, str(exc))
        else:
            print(f"modeltiers: {exc}", file=sys.stderr)
        return EXIT_ERROR
