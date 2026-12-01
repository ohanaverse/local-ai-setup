# Scoring file spec and wt-model identity catalog — design

Date: 2026-11-29. Status: draft for approval. Size: a project (three stages, each its own PR series).

## Intent

`modeltiers` writes `~/.config/local-ai/tiers.toml`; wt reads it so the picker, the catalog, `wt profile slots candidates` and Claude's context window can show and use a model's capability tier. The file is modeltiers' private format in practice: wt joins on `(provider_id, model_name)`, composes the TIER cell from a one-letter code (M/D/S/Q) and a rounded score, and ranks aliases by those letters. Nothing but modeltiers can write it.

The goal is a **well-defined scoring file spec** that modeltiers writes today and any other scoring tool (the llmbench capability eval is the obvious second one) could write later, and a **wt-model identity catalog** that gives every model two canonical keys so models join across scorers and tools.

## Decisions made with the owner

- Every model carries a canonical **family** and **name**. wt-model **owns an identity catalog** that maps provider rows `(provider_id, model_name)` to them. Scorers are provider-neutral and speak canonical keys only.
- **The join is on `identity_name` alone.** `identity_family` travels on every entry as a grouping key; a family disagreement between the catalog and a scorer is a warning, never a lost score.
- The scoring file has a few required top-level keys plus nested data. wt-model must get everything it needs to display and manage models from it.
- This is a single-machine setup: all wt sessions run on this machine and the multi-machine setup has not been used. **Breaking changes are allowed** as long as this machine stays consistent. So the file is **replaced in one cutover** (approach C below), with no dual-write and no legacy fallback.
- The owner delegated the set of well-known keys to the design (derived below from the consumer map).

## Goals, non-goals, anti-goals

Goals
1. A documented, versioned file format (`docs/contracts/` fixture + a reference page) that a tool can write without reading wt's code.
2. A stable join key for models across wt-model, scorers, and later llmbench and `wt usage`.
3. wt keeps every current feature that reads the tiers file (picker TIER column and sort, catalog wire, alias tier copy, candidates, slot-profile skill, freshness), or retires it on purpose and says so.
4. Provider-neutral scorers. A provider's served context window never comes from a scorer.

Non-goals
- Ranking across scorers or merging several scorers' scores. One active scorer.
- Changing how modeltiers computes a tier or an aligned score.
- llmbench, `wt usage` and other tools joining on identity (a follow-up; the catalog makes it cheap).
- Retiring modeltiers' own models.dev vocabulary (sentinels, source aliases, card links stay on models.dev keys, bridged by the catalog).

Anti-goals (a failure even if it "works")
- A scorer's judgment call (a family boundary) silently unrating a model.
- A served context window over-declared from a model ceiling (bug #470 again).
- An unreadable or unknown file making models disappear with no message anywhere.
- The word `family` meaning two things.

## Constraints found in the code (verified in the recon)

- One parser reads the file: `wt/internal/tiers/tiers.go`, 11 keys, `(provider_id, model_name)` join. Nothing in wt reads `canonical`, `votes`, `efforts` or `scores`. Nothing routes on a tier.
- Server host reads the file on every `/catalog`, `/resolve`, `/candidates` request (no cache). Sessions get tier fields on the wire. One exception reads the file directly: the standalone pickers (`wt start`, `wt smoke`, `internal/tui/modelrows.go`). Stage 2 removed the alias commands' read: `wt-model alias` reads no tiers file now.
- `windows.Model` took a cloud model's window from the file only when `context_basis == "host"` and the registry `context_window` was absent (the registry won); `cloudsync` has no context-window code. Before stage 2 the file was the fallback for those cloud rows, not the only source; stage 2 makes the registry the only source (section 7).
- `Entry.Rated()` is the M/D/S/Q gate used by the catalog wire, candidates, the slot line and the picker; alias rows pick a target by `QSDM` letter rank; `Cell` pads digits; `Notes` composes text from tier name, source count, confidence.
- The picker sorts by the **rounded** score with registry-`family` tie-breaks and borrowing; the first non-blocked row is the default selection. `candidates` sorts by the raw float.
- The registry's `family` is a free-form hand-typed string (74 rows) used by `-F`, the FAMILY column, tie-breaks, llmbench `--family`. It must keep its meaning. `family`, `name`, `alias`, `canonical`, `catalog` are all taken names in wt.
- Registry decode is non-strict; a new required key would block edits of every row, a new top-level table makes older `wt-model` refuse writes. This design adds **no registry key and no registry table**.
- Fixture contracts move together: `docs/contracts/tiers.sample.toml` (read by Go and Python), `model-list.sample.json` (two-way reflection test, read by modeltiers), `model-api.sample.json` (+ `TestCatalogJSONMatchesFixture`, `cleanRow`/`cleanWireRow`), guide samples pinned word for word (`modeltiers/tests/test_guide_samples.py`).
- depcheck: every new `internal/` package must be classified; session libraries (tui, catalog, agents, …) may not link admin packages; `cmd/wt-session` stays off every admin package. Every TestMain that builds tables calls `tiers.IsolateForTest`; a new config path needs the same isolation and an entry in `bin/check-config-dirs-untouched`.
- `internal/cloudsync` is pure; catalog lookups there are injected. `model add` must never fail on a catalog miss.
- The gate is `make pre-pr` (CI is off). Guides never embed live model state. Docs use `/Users/user_name`. PR bodies say `Refs #N`.

## Approaches considered

How the new file ships:
- **A. One file per scorer in a new directory, legacy `tiers.toml` kept as is until retired.** Safest in a multi-machine world; costs two files for a while and fields read from the old one. Rejected: the multi-machine risk it removes does not exist here.
- **B. Same `tiers.toml`, new keys added next to the legacy ones.** A hybrid that stays forever muddy and shares one path between scorers. Rejected.
- **C. Replace the file in one cutover (chosen).** Smallest end state, cleanest format. Its one precondition is that served context windows stop depending on the file first (stage 2).

Join key: name only (chosen) vs `(family, name)` pair vs scorer-supplied family. The data supports name only: no two of models.dev's 672 canonical keys share a name tail across vendors, while family has no automatic source (models.dev's own `family` equals the proposed one for about 5 of 37 keys) and point-release boundaries are a judgment call.

Identity ownership: registry rows carry the keys (registry schema change, older `wt-model` refuses writes) vs wt-model catalog (chosen: `(provider_id, model_name)` → identity is a derived join, no registry change) vs scorer-owned mapping (every scorer redoes identity).

## Design

### 1. Identity vocabulary

Two keys, always written `identity_family` and `identity_name` (never bare `family` or `name`, which the registry and wire already use). Noun everywhere: **identity**.

- `identity_name`: the specific released model. Lower case, dots for version numbers, no vendor prefix, no quantization. A size or date token stays when the sizes or dates are separate releases (`qwen3.6-27b` and `qwen3.6-35b-a3b`, `gpt-oss-20b` and `-120b`, `deepseek-v4-pro-0813`). A `-preview`, `-fast` serving tier or abliterated fine-tune is not the same identity as its base. Unique across the catalog; the catalog validator enforces it.
- `identity_family`: the lineage that shares architecture and generation (`qwen3.8`, `glm-5.3`). Hand-curated with a one-line reason; a model with no known lineage uses its own name. The point-release rule is the catalog author's call and is recorded in each entry's evidence note. Because family is never a join key, a wrong call costs a warning.
- Quantization, MTPLX build variants and local-vs-cloud are properties of a **registry row**, not of the identity: all builds of one model map to one identity and share its score. wt-model computes whether a row's score is **inherited** (a local build showing the scorer's score for the model) at join time; the scorer cannot know.

### 2. The identity catalog (stage 1)

Owned by wt-model. Shipped data under `wt/` embedded with `go:embed`, a mirror in `docs/contracts/` pinned equal by a test (the `process-providers.toml` pattern), plus a user overlay `~/.config/wt-model/identity.toml` in the same format.

```toml
schema = 1
version = "2026-11-29.1"          # stamped into every scoring file a scorer resolves against

[[identity]]
identity_name   = "qwen3.8-27b"
identity_family = "qwen3.8"
vendor          = "alibaba"             # optional attribute
models_dev_key  = "alibaba/qwen3.8-27b" # optional bridge for modeltiers; a hint, not evidence
supersedes      = []                    # earlier identity_names that now map here
checked_on      = "2026-11-29"          # a quoted YYYY-MM-DD string, not a TOML date
evidence        = "ollama tag qwen3.8:27b-mlx is the same base as ...; read 2026-11-29"

  [[identity.rows]]
  provider_id = "omlx"
  model_name  = "Qwen3.8-27B-8bit"
  build       = "8bit"                    # optional free text: how this row differs from the reference build
```

Rules
- Rows are explicit `(provider_id, model_name)` pairs, exactly as `wt-model model list --json` reports them. `build` is optional free text (`4bit`, `nvfp4`, `8bit+mtp`, `2.75bpw`) that wt-model may show on a detail line; the score is the model's reference-build score and no measurement of quantization loss is claimed.
- An entry needs a non-empty, dated `evidence` note. A name or architecture match is not evidence in itself, and the note says what the mapping rests on (a publisher or distributor id, a shared digest, a base-model field, or, for a row modeltiers resolved by a models.dev host row or a reviewed name normalization, that method and the date it was read). `aliases.toml`'s dated notes move here unchanged. The validator checks that a note exists and carries a date, not its content.
- `models_dev_key` is unique across the catalog. An identity with no `models_dev_key` (a `-preview`, a `-fast` serving tier, a fine-tune with no models.dev key of its own) is **unscored by modeltiers** and shows `-`; two identities never share a key to borrow a score.
- Overlay may add entries and add rows to a shipped entry. It may not redefine a shipped entry's family (warning, shipped wins). Validation runs at load; an invalid overlay entry is dropped with one note, never fatal. The note reaches stderr as `wt-model: note: identity: <where>: <problem>` (style guide N1 and M4; changed 2026-11-30, issue #770, which first wrote the bare `identity: ...` line); the `notes[]` entries of the `list` and `suggest` documents keep the bare `identity: ...` text, so the contract fixtures did not change.
- A row the catalog does not know is **unmatched**: it has no score, no error, and shows only in `wt-model model list` as a note, as malformed rows do today. Pseudo-rows (`native`, `claude/opusplan`, `alias/<name>`, slot-profile rows) have no identity and no note.
- `wt-model identity list [--json]`, `identity resolve <provider_id>/<model_name>`, `identity add <provider_id>/<model_name> --name N [--family F] --evidence "…"` (writes the overlay with a dated backup), and `identity suggest` (lists unmatched registry rows with a proposal from modeltiers' token normalization; applies nothing). These are `wt-model` commands only; no `wt` pointer stub is registered, because the commands are new and nothing moved. `wt-model model list --json` rows gain `identity_name` and `identity_family` (empty when unmatched).
- Seeded from modeltiers' current resolutions (`aliases.toml` inventory pairs, host rows, reviewed normalizations) and a draft family/name pass over today's models. Seeding is a one-off script, not shipped. **Acceptance bar for stage 1:** a coverage check (a test over a captured `model list --json` and `tiers.toml` pair, and a command the builder can rerun on the live files) shows every registry row that has a score today resolves to an identity whose `models_dev_key` reproduces the same models.dev key modeltiers resolved it to; no scored row may become `-`. Families are seeded from the draft and reviewed as part of the stage-1 PR (the catalog diff is the review surface); a wrong family is a warning, not a lost score, so it is not a separate gate before stage 3.
- depcheck: the catalog package is admin-side. Sessions never read it; they receive identity over the wire.

### 3. The scoring file (v1, stage 3)

Default path `~/.config/local-ai/scores.toml` (neutral name; `MODELTIERS_OUT` keeps naming modeltiers' output path; wt's read path is a `[scoring] file` key in the wt-model home's config with env override `WT_SCORES_FILE`). One active scorer. Unknown keys and tables are ignored at every level, so a scorer may keep private tables (modeltiers keeps `[[candidates]]`, `[[unresolved]]`, `[alignment]`, …).

Top level

| key | required | meaning |
|---|---|---|
| `schema` | yes | integer, 1. A reader that does not know the value treats the file as absent and says so once in `wt-model model list` and the doctor-style notes (never silently) |
| `scorer` | yes | opaque label, `[a-z0-9._-]{1,40}`; not an authority |
| `scorer_version` | no | string |
| `generated_at` | yes | RFC 3339; feeds staleness |
| `catalog_version` | no | the identity catalog version the scorer resolved against; wt-model warns on mismatch |
| `[sources.<name>]` | no | `status` (`ok`, else stale) and anything else; stale sources feed `/candidates` and the slot-profile skill exactly as today |

Per entry (`[[models]]`, one per identity)

| key | required | meaning |
|---|---|---|
| `identity_name` | yes | the join key. Duplicates: first wins, one warning |
| `identity_family` | yes | grouping key; a mismatch with the catalog warns |
| `display` | yes | the cell wt shows as is: 1–12 printable characters, no control characters. `"-"` means "listed, not scored" |
| `sort` | yes (may be omitted only when `display` is `"-"`) | finite number, higher is better, compared as written (the scorer owns the precision). Absent or non-finite sorts last |

`[models.attributes]` — what the model is (scorer-independent facts). Well-known keys wt reads:
- `open_weights` (bool): candidates filter and sort key.
- `tool_call` (bool; absent = unknown): candidates excludes a model that says `false`, flags unknown.
- `context_ceiling` (integer tokens): what the model supports at most. **Never a served window.** wt may show it as a hint; it never feeds `CLAUDE_CODE_MAX_CONTEXT_TOKENS`, pi, the alias window, or the CTX column.

`[models.assessment]` — how this scorer judged it. Well-known keys:
- `rated` (bool, default true when `display` is not `"-"`): replaces the M/D/S/Q gate. `false` with a `display` and `sort` is the "unrated but scored" case (a low score still says something): shown, sorted, flagged, excluded from `--near` and the slot line.
- `label` (string ≤ 24): shown in `wt model list --server`'s TIER column and as the mode line's lead (`standard`).
- `summary` (string ≤ 120): the mode line's text, verbatim (replaces the composed "tier … · score … (3 sources) · … confidence").
- `confidence` (`high`, `medium`, `low`, `none`): the candidates `low-confidence` flag.
- `measured_at` (RFC 3339): per-entry time for scorers with no run-wide clock.

`[models.details]` — opaque to wt, free-form (votes, per-source scores, efforts, notes, `models_dev_key`, card links, …). wt never reads it; tools that know the scorer may. All of what modeltiers captures today lives here.

Consumer mapping (every current reader of the tiers file, and what replaces it)

| today | after |
|---|---|
| `Cell`: code + digit-padded rounded score | `display` right-aligned to the column's widest cell by string width; `"-"` stays the defined "no score" sentinel (the unrated column-drop heuristic keeps working) |
| `Short` (slot line) | `display`, only for rated models |
| `Notes` (mode line) | `label` + `summary` |
| picker `sortRows`: rounded score desc, tie-break registry family then id, unscored borrow family best | `sort` desc as written; unscored last; borrowing and tie-breaks unchanged. Accepted consequence: finer sort values split the old tie groups, families cluster less, and the default row (first non-blocked) may differ on a first run |
| alias row copies the lowest-`QSDM`-letter target's tier fields | copy the lowest-`sort` target among the lowest-order targets; unscored is lowest; ties keep the first listed (same conservatism, no letters) |
| `Rated()` in catalog wire, candidates, slot line | `assessment.rated` |
| candidates: `open_weights`, `tool_call`, `confidence`, raw `Aligned`, `--near` | `attributes.*`, `assessment.confidence`, `sort`, `rated` |
| `wt model list --server` TIER prints the tier name | prints `assessment.label` |
| wire `tier`, `tier_code`, `confidence`, `aligned`, `tier_sources` | replaced (see §5); `tier_sources` is retired |
| `generated_at`, `[sources.*].status` | unchanged keys |
| `context`, `context_basis` | retired from the file (stage 2 gives served windows a new home) |

Trust rules for a file another tool writes (the reader enforces; the doc states them)
- The file is the user's own config, trusted like `registry.toml`; no file mode is required.
- Hard cap 16 MB as today. Strings are length-capped and printable-only as above; violating entries are dropped with a note. A non-finite `sort` is treated as unscored. `scorer` is a label, not an authority.
- URLs in `details` are never opened or rendered by wt. Wire strings go through `cleanRow`/`cleanWireRow`.
- Absent, unreadable, oversized, unparseable, unknown-`schema` and entry-less files all mean "no scores", each with a visible reason in the diagnostic surface instead of silence.
- The host re-parses the file per request today; the reader gets a stat-keyed cache (mtime + size) so identity joins do not multiply the cost.

### 4. Join and wt-model behavior

For each registry row: catalog lookup → `identity_name` → scoring entry → score fields on the wire. Rows with no identity, or an identity the scorer omits, show `-` (no error). `inherited` (a local row whose model the scorer scored) is computed here and put on the wire; whether the picker marks it is a rendering choice left to the builder (recommend: detail line only, no extra column). The catalog family and the entry's family are compared once at load; a mismatch is one warning line in `wt-model model list`.

### 5. Wire and CLI

`modelapi.SchemaVersion` is bumped (single machine; fixtures move with it). `Row` replaces `tier`/`tier_code`/`confidence`/`aligned`/`tier_sources` with the new fields (`score_display`, `score_sort`, `score_label`, `score_summary`, `score_rated`, `confidence`, `score_inherited`; exact names are the builder's, but they carry the `score_` prefix so they cannot collide with registry `family`) and gains `identity_name`, `identity_family`. `Candidate` carries the same. Standalone pickers (`wt start`, `wt smoke`) stop reading the file and take score fields from the same wire as the main picker, which also fixes the remote-session "-" inconsistency. `internal/tiers` is replaced by a scores parser that is not importable from session libraries.

### 6. modeltiers (stage 3)

- Reads the catalog via `wt-model identity list --json` (a Deps seam; `--catalog FILE` offline twin of `--inventory FILE`).
- Replaces `resolve_row` (alias/host/normalization for registry rows) by the catalog join: row → `identity_name` → catalog entry → `models_dev_key` → today's pipeline. `aliases.toml`'s inventory pairs and `[[ignore]]` pairs move to the catalog; its source ids (Arena, Epoch) stay, with a bridge check that every aliased models.dev key has a catalog entry or is a documented candidate.
- Sentinels, `contracts.toml`, card links, `show`/`explain`/`page` stay on models.dev keys; `models_dev_key` is stored in `details`.
- Writes the new format: `display` = tier code + rounded aligned score (`S39`), `sort` = aligned score, `assessment.*`, `attributes.*` from models.dev, everything else in `details`. Writes one entry per identity (about 37 today, not 66 rows).
- Its `[[candidates]]` stay private (wt never read them).

### 7. Served context windows (stage 2)

**Stage 2 landed (2026-11-29; design `2026-11-29-registry-context-windows-design.md`):** `windows.Model` and `windows.Alias` read the registry only and `internal/windows` imports only `config`. What follows is the design as written.

`windows.Model` stops reading the scoring file entirely: the registry's `context_window` wins, else 0 (unknown). Filling it for cloud rows: a spike first — the OpenRouter model list may carry a context length (not yet checked; `cloudsync` decodes none today); ollama cloud has no known source besides models.dev. The minimum shippable version is a one-time import of today's `host` windows from the current file into `context_window` for existing cloud rows, `wt-model model edit --context-window` for new ones, and `cloud-sync` filling OpenRouter rows if the list carries it. Known cost: a **new ollama cloud row has no window until one is set** (picker `-`, Claude's default). **Decided by the owner (2026-11-29): run the spike first; if it finds no ollama cloud source, accept the manual `wt-model model edit --context-window` step.** The side-file alternative (modeltiers writing host windows for `cloud-sync` to read) was considered and not chosen.

## Stages

1. **Identity catalog.** Catalog package + data + mirror fixture + overlay, `wt-model identity …`, `model list --json` identity keys (fixture and reflection test), docs and a short guide section, seeding. Nothing reads it for scores yet. modeltiers is untouched.
2. **Host windows to the registry.** Spike, then the import/fill, `windows.Model` change, alias shrink guard behavior check, docs (`claude-wt.md`, guide 04's note). Independent of stage 3 except that stage 3 requires it.
3. **The cutover.** Spec reference page + `docs/contracts/scores.sample.toml`, scores parser + cache + diagnostics, wire bump and all wt consumers per the mapping table, standalone pickers on the wire, alias rule, candidates, depcheck classification, modeltiers writer + catalog read + `aliases.toml` split, guides 12 and 00, skills (`wt-manage-slot-profiles`, `wt-sentinel-failure`), `tiers.IsolateForTest` replacement in every TestMain, `check-config-dirs-untouched`. One `make install` and a `wt-model serve` restart land it.

Every stage is gated by `make pre-pr` and merged separately.

**Stage 3 is a stack of PRs, not one PR, and production code carries no dual format.** Each PR passes `make pre-pr` on its own; the order is (a) the scores parser, its cache and diagnostics, and the `scores.sample.toml` fixture with tests, added beside `internal/tiers` and read by nothing; (b) the flip: every wt consumer, the wire bump and fixtures, the standalone pickers, the alias rule and candidates move from `internal/tiers` to the new parser, and `internal/tiers` is deleted; (c) the modeltiers writer and its catalog read, the `aliases.toml` split and guides. After (b) merges and before (c) does, the installed stack must not be used: **`make install` and the `wt-model serve` restart happen only after the whole stack has merged** (the stacked-PR playbook's check that the root is on `main` applies). `main` may be briefly inconsistent between merges; that is accepted for a single machine and is the reason no temporary shim is written.

**Stage 3 starts only after stage 2 has merged**, and stage 2 starts with its spike; if the spike finds no source for ollama cloud windows the plan stops there for the owner's decision (see §7).

## Failure modes (each needs a defined behavior and a test)

| case | behavior |
|---|---|
| file missing / unreadable / oversized / unparseable / unknown `schema` / no entries | no scores, one visible reason in `wt-model model list`; never an error to a caller |
| registry row with no identity | `-`, note in `wt model list` |
| identity the scorer omitted | `-` |
| scorer entry for an identity the catalog lacks | ignored by wt, counted in the same note |
| duplicate `identity_name` in a file | first wins, one warning |
| family mismatch (catalog vs entry) | warning only |
| `catalog_version` mismatch | one warning |
| non-finite `sort`, over-long or control-character strings | entry treated as unscored / dropped, with a note |
| catalog update renames a key | `supersedes` maps the old name to the new; a stored file using the old name still joins |
| ollama `:cloud`/`:latest` floating tags | the entry's `checked_on` and evidence say when it was last verified; a stale-evidence reminder is a modeltiers/`identity` doctor concern, not a runtime one |

## Fan-out checklist (the cutover changes all of these together)

`docs/contracts/{tiers→scores}.sample.toml` and its two readers (`wt/internal/tiers/contract_test.go` replacement, modeltiers `tests/`); `model-list.sample.json` and `model-api.sample.json` (+ usage-report samples untouched); `modeltiers/tests/test_guide_samples.py` and guides 12 and 00; `wt/docs/wt-model-server.md`, `wt/docs/internals/{tui,local-models,packages}.md`, `wt/docs/wt-agents/{claude-wt,slot-profiles}.md`, `wt/CLAUDE.md`, root `CLAUDE.md`; the two skills above; style-guide N4 (the registry `family` rule) and the new naming rule; tests in `tiers_test`, `tier_column_test`, `modelrows_test`, `modeltable_columns_test`, `models_client_test`, `model_line_test`, `catalog_test`, `catalog_alias_test`, `support_test`, `candidates_test`, `windows_test`, the three `alias_test`s, `profile_slots_manage_test`, `profile_slots_remote_test`, `model_list_server_test`.

## Out of scope for this effort

llmbench / eval as a second scorer (the spec is designed so it fits: `display` e.g. `71%`, `sort` 71.2, `rated` per its own rule, `scorer = "llmbench-eval"`, nothing provider- or quantization-specific in the identity), `wt usage` roll-up by identity, several simultaneous scorers, cross-scorer ranking, any registry schema change.

## Left to the builder

Exact wire field names (within the `score_` prefix rule), the scores package's name and location (subject to the depcheck rules above), the cache's invalidation detail, `identity suggest`'s output shape, the doctor-style diagnostic surface, whether the picker marks inherited scores, the seed data itself, the guide page layout, and how the stage-2 spike resolves the ollama cloud source.

## Calls the design makes that the owner should check

1. Neutral file name `scores.toml` (not `tiers.toml`) with a wt config key and `WT_SCORES_FILE`.
2. `display` and `sort` are required, with the one exception for `display = "-"`.
3. Three nested tables (`attributes`, `assessment`, `details`) rather than one blob.
4. No registry key; identity is a derived join, with an overlay file for rows the shipped catalog does not know.
5. Raw `sort` compared as written (the old integer tie groups go away on purpose).
6. Alias rows copy the lowest-`sort` target (the old behavior's conservatism, without letters).
7. `tier_sources` is retired; the mode line shows what the scorer writes in `summary`.
8. ~~A new ollama cloud row has no context window until set (stage 2).~~ Decided: accepted if the spike finds no source.
9. Stage 3 is a PR stack with no production shim; install only after the whole stack merges.
10. Stage-1 acceptance bar: no row scored today becomes `-`; evidence may cite a modeltiers resolution method and date; families are reviewed in the stage-1 PR diff.
11. Builds share one identity (optional `build` note per catalog row); an identity with no `models_dev_key` is unscored; `models_dev_key` is unique.

## Stage 1 outcome and carry-overs for stage 3 (2026-11-29, after the stage-1 final review)

Settled while building stage 1 (the stage-1 code and fixtures are the record):
- `models_dev_key` uniqueness is **case-insensitive**, the stored spelling is preserved (modeltiers compares keys in lower case). Stage 3 must compare keys the same way.
- An overlay entry that disagrees with a shipped identity's family keeps the shipped family, warns, and still contributes its rows (the spec's "warning, shipped wins"); one bad overlay entry never costs the others.
- The catalog `version` is the shipped file's only. Stage 3 stamps it into the scoring file as `catalog_version`; whether an overlay change should also change that stamp is open. A change to the shipped data must bump `version`.
- The `identity list --json` and `identity suggest --json` documents carry their own `schema` constants, separate from the TOML file's.

Carry-overs stage 3 must handle before it deletes the inventory half of modeltiers' `aliases.toml`:
- Four `[[alias]]` inventory pairs with dated evidence are **not in the catalog**, because their rows are not registered today: `ollama/mistral-large-3:675b-cloud`, `ollama/nemotron-3.5-lightning:30b-mlx`, `ollama/ornith-1.5:35b`, and `mtplx/Youssofal/Qwen3.8-27B-MTPLX-Optimized-Quality-FP16` (a build of `qwen3.8-27b`). Seed them (identity, family and evidence), or the split loses that evidence.
- The `[[ignore]]` inventory pairs of `aliases.toml` need the same decision (an identity with no `models_dev_key`, or left unmatched on purpose).
- `openrouter/recursive/flint-v1.0:free` is deliberately unmatched in the shipped seed; the owner may add it with `wt-model identity add` once it is confirmed to be the same model as `flint`.
- Stderr shape of the catalog notes, resolved 2026-11-30 (issue #770): `printIdentityNotes` writes `wt-model: note: <note>` (N1, M4) and `noteMalformed` (the registry-row notes of `wt-model model list`, the shared migration item W3) and `noteNoIdentity` write the same prefix, and so do the scores-file lines (`wt-model: note: scores: ...`) and the width line of `model list` (`wt-model: note: PATH not shown at this width; ...`). The JSON `notes[]` is unchanged.
- Doc nit from the stage-1 final review, fixed 2026-11-29 (nothing left for stage 3): `wt/docs/wt-model.md` said `identity list --json` and `identity suggest --json` also print notes on stderr; the page now says what the code does, that the documents carry the lines in `notes[]` only.
