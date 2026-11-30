# Scores cutover (stage 3) — design addendum

Date: 2026-11-29. Status: draft for approval; the calls in "Decisions" were proposed to the owner and accepted ("go with your recommendations", 2026-11-29). Size: a project (a four-PR stack). Part of `2026-11-29-scoring-file-and-identity-catalog-design.md` (sections 3 to 6 and "Stages"); stages 1 (identity catalog, #769) and 2 (registry-only context windows, #771) are merged and installed. That document stays the authority for the file format, the trust rules, the join and the failure modes; this one fixes what a recon of the merged code found it silent about, and the shape of the stack.

## Intent

Replace `~/.config/local-ai/tiers.toml` (modeltiers' private, per-row format that wt parses with `internal/tiers`) by the provider-neutral `scores.toml` (one entry per identity), join it to registry rows through the identity catalog, and delete `internal/tiers`. After this a second scorer can feed wt without being modeltiers, and no consumer reads a tier letter.

## Recon facts that shape the work (2026-11-29, merged `main`)

- Six non-test importers of `internal/tiers`: `candidates`, `modelserver/{catalog,support,deps}` and `tui/{modelrows,models_client}`. `cmd/wt-session` has none. `internal/tui` is a **session library**, so the new parser (admin-side, joins through `internal/identity`) cannot be imported there: the session side gets a small display type built only from wire fields.
- The standalone pickers (`wt start`, `wt smoke`) take `[]config.Model`, which cannot carry score fields, so `tui.PickStartModel` and its two seams (`smoke.go`, `model_cmds_remote.go`) change input type. Their callers already hold the catalog rows.
- No cache exists today; `Deps.Tiers` and `Deps.TiersFile` each parse per request, and `LoadWithFreshness` parses twice. Failures return a nil index silently, which the parent design forbids.
- `Candidate.Context` is read from the file's `context`; stage 2 left it there on purpose ("candidates keeps reading it until stage 3").
- Live data: `tiers.toml` has 66 entries (34 identities with a score, 5 unrated-but-scored rows, 37 identities with a models.dev key); after the join 61 registry rows score and 13 show `-`; **no row scored today loses its score**. 42 catalog identities (5 without a `models_dev_key`).
- Fixtures the parent design's checklist omits: `docs/contracts/model-list.server.sample.json`, `docs/contracts/wt-model-config.sample.toml`, `wt-model-server.md:878-884` (a stale stage-2 note) and `proxyHomeDoc`, which drops unknown top-level keys on re-encode.

## Goals, non-goals, anti-goals

Goals
1. One cutover that leaves this machine consistent: the same models show the same scores and ranks after it, except the listed differences below.
2. No consumer of the old format remains; `internal/tiers`, `tiers.sample.toml` and every `tiers.toml` sentence are gone from code, tests, docs and skills.
3. A reproducible equivalence check (below) is the acceptance bar.

Non-goals: a second scorer, ranking across scorers, any registry change, changing how modeltiers computes a tier or an aligned score, `wt usage` joining on identity.

Anti-goals (a failure even if it works): a bad or missing scores file leaving remote sessions with `-` everywhere and no reason; a scorer string reaching a terminal unsanitized; a served window derived from `context_ceiling`; `main` shipping code that reads two formats.

## Decisions

Accepted by the owner:
1. **Stack**: PR0 catalog data, PR1 parser, PR2 the flip, PR3 modeltiers and guides (below). `make install` and the serve restart only after PR3 merges.
2. **Where things live**: the parser, cache and join are `internal/scores` (admin-side: `adminBanned`, out of `otherPackages`); the session-side display type (cell, sort, mode-line ladder, slot-line short) lives in `internal/tui` and is fed by wire fields only.
3. **Standalone pickers** take catalog rows (wire rows) like the main picker; this also fixes their `-` on a remote session.
4. **`candidates` `context`** is `windows.Model(m)`, the registry served window, `-` when unknown (the table prints `windows.Short`). It never comes from `attributes.context_ceiling`.
5. **Candidates and wire names move to score wording in the same PR as the skill**: wire `tiers_generated` becomes `scores_generated`, CLI `tiers_generated_at` becomes `scores_generated_at`, candidate `tier` becomes `label`, and `score` stays the raw `sort`. The freshness line is built from the wire `scores` object (decision 6): scorer, age and problem; the host-side file path is never put on the wire (`wt-model model list` prints it).
6. **Scores status on the wire**: `Catalog` gains `scores`, an object with `scorer`, `generated_at` and `problem` (empty when fine; otherwise one line: missing, unreadable, oversized, unparseable, unknown schema, no entries, or a catalog-version mismatch). The picker footer and the candidates report print it; `wt-model model list` prints the same plus the family and unmatched notes.
7. **Alias rows** copy the score fields of the lowest-`sort` target among the lowest-order targets (unscored lowest, ties keep the first listed). An unrated-but-scored target now competes by `sort`; before, it always won as "lowest". An alias row carries no identity keys and `score_inherited` false.
8. **`[scoring] file`** is a new key in the wt-model home `config.toml` (`proxyHomeDoc`, its header comment, `wt-model-config.sample.toml` and the re-encode tests move together); `WT_SCORES_FILE` overrides it; the default is `$XDG_CONFIG_HOME/local-ai/scores.toml`, else `~/.config/local-ai/scores.toml`. modeltiers writes the **same default**; `MODELTIERS_OUT` and `MODELTIERS_CACHE` keep working for modeltiers only. wt does not fall back to `MODELTIERS_OUT`, so an ad-hoc modeltiers run can no longer change what wt shows. The old `tiers.toml` is never deleted by any tool; it stays as the rollback input.
9. **Isolation**: `scores.IsolateForTest` (sets `WT_SCORES_FILE` to a never-created temp path) replaces `tiers.IsolateForTest` in the TestMains that need it (`cmd/wt-model`, `cmd/wt-session`, `internal/modelserver`, `internal/tui`); the vestigial call in `internal/agents` is deleted. `bin/check-config-dirs-untouched` already guards the directories.

My calls (marked for the owner to check):
10. **Wire names** (all `score_*` prefix, `Row` and `Candidate`): `score_display`, `score_sort` (`*float64`: 0 is a valid score), `score_label`, `score_summary`, `score_rated`, `score_inherited`, `confidence` (kept), plus `identity_name` and `identity_family` on `Row`. `SchemaVersion` 2 becomes 3. The parser rejects non-finite values before the wire, and every new string field is added to `modelclient.cleanRow`, `tui.cleanWireRow` and `Candidates()` cleaning, with the 12 / 24 / 120 caps enforced host-side too.
11. **Rendering**: `display` is right-aligned to the column's widest cell (the old layout padded only the digits, so `Q 9` becomes ` Q9`; accepted). The mode line ladder is `label · summary`, then `label`, then nothing; a scorer that writes neither shows nothing there. An unrated-but-scored entry shows its `display` (modeltiers writes the bare number, as the picker shows today), sorts by `sort`, is excluded from the slot line and from `--near` neighbours, and may still be the `--near` reference (today's behaviour).
12. **`score_inherited`** is true when the row's location is `local` and its identity has a scoring entry (the scorer measured the model's reference build, not this build). Detail line only; no extra picker column.
13. **modeltiers entries**: one `[[models]]` per identity that has a `models_dev_key` and is reached by an inventory row; keyed but unscored identities are written with `display = "-"`; key-less identities are omitted (wt shows `-` for an omitted identity anyway). The context gate for an identity with both cloud and local rows uses the cloud row's host context; with local rows only it is skipped, as today. `display` is the tier code plus the rounded aligned score (`S39`), `sort` the aligned score, `rated` false for code `-`, `generated_at` RFC 3339 (the builder reconciles `contracts.STAMP`), `catalog_version` the shipped catalog's version only (an overlay edit never changes the stamp).
14. **Catalog data (PR0)**: the four unregistered inventory pairs become three new identities (`mistral-large-3`, `nemotron-3.5-lightning`, `ornith-1.5-35b`, each with its models.dev key and its dated `aliases.toml` evidence moved unchanged) plus the FP16 row on `qwen3.8-27b`. The `[[ignore]]` inventory pairs become identities **without** a `models_dev_key` (the parent design's own "unscored" rule), their evidence moved unchanged: `nomic-embed-text`, `medgemma-27b`, `ornith-1.5-9b`; `nex-n2.5-pro` already is one. The Epoch source-level ignore stays in `aliases.toml`. The catalog `version` is bumped and the `docs/contracts/identity-catalog.toml` mirror kept equal.
15. **Rollback** before install is trivial (nothing runs). After install: reinstall the previous build and keep `tiers.toml`; the previous binaries read it and the new modeltiers wrote only `scores.toml`.

More of my calls, settled after the builder check (the owner may overrule any):
16. **Several rows, one identity (modeltiers)**: compute each row's gate as today, then collapse to the identity by taking the **lowest tier** (the alias rule's conservatism), ties keeping the first inventory row. Live data has no identity whose rows disagree, so no tier moves; the equivalence checker lists any identity whose rows disagree as a finding to read, not as a pass or a silent failure. A cloud row without a host row keeps today's "largest models.dev row" basis.
17. **The read-only commands read the scores file only.** Each entry's `details` carries `rows` (the `provider_id/model_name` pairs the writer reached), `models_dev_key` and the old per-row notes; `show` prints one line per identity, and `explain` accepts an `identity_name`, a models.dev key or a `provider_id/model_name` found in `details.rows`. Neither needs the catalog at read time. `ladder` still reads snapshots only. The pinned guide 12 and 00 samples move with them.
18. **First run after the cutover**: no previous `scores.toml` means "no previous run", exactly like a first run today; the old `tiers.toml` is never read as a baseline. A missing previous file must not produce exit 2 or 3 (the builder checks sentinel and staleness code for any read of the previous output).
19. **`score_inherited`** is false when the entry's `display` is `-` (nothing was measured), and false on alias rows.
20. **Alias rows copy `rated` too**: the alias shows as unrated, and leaves the slot line and `--near` neighbours, when its chosen target is unrated-but-scored. Targets are not filtered by rating first (that would hide a weak target behind a strong one, against the rule's conservatism).
21. **`supersedes` applies in `internal/scores`** (PR1): an entry's `identity_name` is resolved through the catalog's `ByName` to the current name; when a file lists both an old and its new name for one identity, the first in file order wins with one warning.
22. **A custom wt `[scoring] file`** is not read by modeltiers (it never reads the wt-model home config). That setup fails visibly, not silently: `wt-model model list` prints the path it read and the problem, and `modeltiers run` prints the path it wrote.
23. **Stack dependencies**: PR0 and PR1 are independent of each other and merge in either order; PR2 needs PR1; PR3 needs PR0 (its seed data) and PR1 (the shared fixture). The equivalence capture runs against the installed stack before PR2 merges; the post-install run uses PR3's modeltiers.

## Approaches considered

- **Stack shape.** (1, chosen) PR0 data, PR1 parser beside `internal/tiers`, PR2 the flip with new code added beside old and the last task deleting the old (so every task compiles and nothing dual ever merges), PR3 modeltiers. (2) Split the flip into a host/wire PR and a session PR: rejected, the wire types are shared and the first would need a temporary shim, which the parent design forbids. (3) modeltiers first, writing both files: rejected, no dual-write.
- **Path rule.** (chosen) wt reads `[scoring] file` / `WT_SCORES_FILE`; modeltiers writes the same default; `MODELTIERS_OUT` is modeltiers-only. Alternative: wt falls back to `MODELTIERS_OUT`: rejected, it ties a session-visible file to a developer environment variable and makes an ad-hoc run change wt's display.
- **Candidates context.** (chosen) registry window. Alternatives: drop the column (breaks the golden key list and loses what the skill advises on), show the ceiling under `context` (recreates bug #470).

## The stack

- **PR0 catalog data** (wt only): the seeds in decision 14, version bump, mirror, `seed_test` deviations. Merges first; PR3 needs it.
- **PR1 parser** (read by nothing): `internal/scores` (parse, caps, printable-only strings, duplicates, `Problems`, freshness, stat-keyed cache, identity join helper, `IsolateForTest`), `docs/contracts/scores.sample.toml` with a Go contract test and a Python test that parses the same file, the `[scoring] file` key and `WT_SCORES_FILE`, the reference page (`wt/docs/wt-scores.md`), depcheck classification.
- **PR2 the flip**: wire bump, fixtures (`model-api`, `model-list.server`), `modelserver` (deps, catalog, alias rule, support), `candidates`, `tui` (display type, sort, ladder, pickers), `cmd/wt-session` (TIER column prints the label, candidates report, standalone-picker seams), `wt-model model list` notes, deletion of `internal/tiers` and its fixtures, TestMain isolation, wt docs, CHANGELOG `Breaking:` entry and the `wt-manage-slot-profiles` skill (it must track the CLI document). Each task leaves the tree compiling.
- **PR3 modeltiers**: read the catalog (`wt-model identity list --json`, offline `--catalog FILE`), replace `resolve_row` by the catalog join, write the new format, adapt `show`/`explain`/`ladder`/`page`/`changes`, split `aliases.toml`, guides 00 and 12 (pinned samples), the `wt-sentinel-failure` skill, root and package `CLAUDE.md` text.

## Acceptance (the equivalence check)

Before anything merges, capture with the **installed** stack the catalog's score view (`wt model list --server --json`, picker order) and the candidates document. After install, run `modeltiers run` and require: for every registry row the displayed cell equals the old `code + digits`, the candidate order equals the old order except ties split by the raw score, alias rows follow the new rule, and the differences found are exactly the documented ones (right-alignment, tie splitting, alias rule, candidates context, renamed keys). The checker is a throwaway script archived outside the repo like stage 2's.

## Failure modes

The parent table applies. Added: a scores file that is fine but whose catalog version differs (one warning, scores still used); an identity the scorer lists and the catalog lacks (ignored, counted in the one note); the status field reaching remote sessions for every no-scores case; a stale `tiers.toml` left on disk (never read, never an error).

## Left to the builder

The scores package's file split and cache invalidation detail, the display type's name, the exact wording of problem lines, the picker footer layout at 80x24 (checked on a pty), `identity.Load` caching on the host, the guide layout, and reconciling `contracts.STAMP` with RFC 3339.
