# Aliases Tab: Review, Per-Target Edits, Sync Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On the Aliases tab of `wt-model model`, review an alias's targets (tier, price, window), add/remove/move one target at a time, and sync a `claude-*` alias from `alias/open-pro` or `alias/open-flash` with a diff to approve.

**Architecture:** The logic is pure functions in `internal/modeladmin`: an `AliasRequest.Edit` the registry writer applies to the targets it holds under the lock (a stale tab read can never revert another program's change), an `Approved` list that makes a sync refuse when the lock would write something other than the approved diff, the shrink guard moved there from `cmd/wt-model`, target edits, `SyncPlan` and `TargetReviews`. `internal/modeleditor` adds a targets screen, an add/move prompt and a sync pick + diff, all calling them; scores reach the tab through one new `AliasDeps` seam filled by `cmd/wt-model`.

**Tech Stack:** Go 1.26, Bubble Tea + bubbles (`list`, `textinput`), `internal/tuilayout`, `internal/editorkit`. Work in `wt/` (module root) of the worktree `.worktrees/alias-tab-review`.

**Spec:** `docs/superpowers/specs/2026-12-01-aliases-tab-review-and-sync-design.md` (committed c4be55a4). Read it and `wt/cmd/wt-model/CLAUDE.md` first.

## Global Constraints

- One locked registry write per user action; the one LiteLLM route sync stays the caller's, on quit (`Result.RegistryChanged`). Nothing reads a file or dials a server in `Update`: scores, prices and sessions are read in a `tea.Cmd`.
- Every write checks with `CheckAlias` and sets `Guard`; a window shrink asks the existing question (`WindowChange.ShrinkSentence`), only `y` writes. `wt-model alias` CLI behaviour is unchanged.
- Per-target edits and sync leave the alias's `context_window` out of the request (`ContextWindow == nil`, "left out keeps").
- **An `Edit` request is never read for targets until it is resolved.** Client-side code (`CheckAlias`, `AliasWindowChange`, `AliasOverrideNote`, `AliasTargetsEqual`, the shrink question) is handed `ResolveRequest`'s result; the writer and `ShrinkGuard` get the Edit request and resolve it again under the lock.
- Fit 40/80/120 columns by 12/24/50 rows for every new screen (`assertFits`); registry text goes through `visible()` before it is drawn; a refusal shown on the tab never says `--target` or `--context-window` (the tab has no flags).
- No closing keyword plus `#806` in a commit message or PR body: write `Refs #806`.
- Guides never embed live model state (no "today open-pro holds X"); show keys and commands.
- Every `Test*` has a top-level `//` comment saying what it tests and why. Seams are per-call values, not package vars. Tests stay off the machine (scratch registry through `WT_REGISTRY`, no real scores file).
- The gate is `make pre-pr` (run with `run_in_background`; read the exit from the log), not CI.
- Commits end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

## Review Focus

Inputs the spec implies that no task's main tests are about; each has a pinning test in the task named.

1. Another program changes the alias between the tab's read and the write: a per-target edit applies to the fresh list (T1, T9); a sync whose lock-time list differs from the approved diff is refused, nothing written (T1, T10).
2. The scores file is missing or unusable, or the identity catalog has a problem or does not know a target: screens still open, cells show `-`, one dim line says why (T5, T6, T8).
3. A sync source target already in the kept group (`CheckAlias` refuses duplicates): skipped, not refused (T4).
4. Removing the last target; `t`/`s`/`a`/`x`/`m` on a redirect or malformed alias; the alias vanishing while a screen is open (T3, T8, T9, T10).
5. Keys during a write in flight: `q` holds the quit, other keys write nothing twice (T8, T9, T10); control characters and 90-character ids at 40x12 (T8, T10).

## File Structure

- Create `wt/internal/modeladmin/alias_edit.go` — `AliasEdit`, `ResolveRequest`, `AddTarget`, `RemoveTarget`, `MoveTarget`.
- Create `wt/internal/modeladmin/alias_guard.go` — `ShrinkGuard` (moved from `cmd/wt-model/alias.go`).
- Create `wt/internal/modeladmin/alias_sync.go` — `SyncFrom`, `SyncPlan`, `SyncDiff`, `SyncSources`, `SuggestSyncSource`.
- Create `wt/internal/modeladmin/alias_review.go` — `TargetReview`, `TargetReviews`, `ScoreCell`.
- Modify `wt/internal/modeladmin/alias.go` — `AliasRequest.Edit`, `.Approved`; `SetAlias` and `applyAliasRequests` call `ResolveRequest`.
- Modify `wt/cmd/wt-model/alias.go`, `alias_test.go`, `model_tui.go` — use `modeladmin.ShrinkGuard`; fill the new `AliasDeps` fields.
- Modify `wt/internal/modeleditor/tabs.go`, `aliases_tab.go`, `aliases_form.go`, `aliases_tab_test.go` — deps, phases, write plumbing.
- Create `wt/internal/modeleditor/aliases_targets.go`, `aliases_sync.go` and tests `aliases_targets_test.go`, `aliases_sync_test.go`.
- Docs: `wt/docs/wt-model.md`, `wt/docs/internals/packages.md`, `wt/docs/internals/tui.md`, `wt/cmd/wt-model/CLAUDE.md`, `docs/guides/02-providers-and-models.md`, `docs/guides/04-litellm-config.md`.

Commands below run from `wt/` unless stated.

---

### Task 1: In-lock target edits (`Edit`, `Approved`, `ResolveRequest`)

**Files:**
- Create: `internal/modeladmin/alias_edit.go`
- Modify: `internal/modeladmin/alias.go` (`AliasRequest`, `SetAlias`, `applyAliasRequests`)
- Test: `internal/modeladmin/alias_edit_test.go`

**Interfaces:**
- Produces:
  - `type AliasEdit func(cfg *config.Config, id string, cur []config.AliasTarget) ([]config.AliasTarget, error)` — `cfg` is the registry as the caller holds it (the locked document when the writer calls it); `id` is the alias being edited (so an edit words its own errors); `cur` is the alias's stored targets with every omitted order filled with its 1-based position.
  - `AliasRequest.Edit AliasEdit` (exclusive with `KeepTargets`; `Targets` ignored when set) and `AliasRequest.Approved []config.AliasTarget` (when non-nil, the list a person approved).
  - `func ResolveRequest(cfg *config.Config, r AliasRequest) (AliasRequest, error)` — returns a **copy** of r with `Targets` filled and `Edit`/`KeepTargets`/`Approved` left as they were. `KeepTargets`: as `KeepStoredTargets`. `Edit`: the stored targets (same refusals as `KeepStoredTargets`: missing alias, redirect, targets malformed) passed through `Edit`; then, when `Approved != nil` and the result differs from `Approved` by (model, effective order) (`effectiveTargets`' equality), the error `alias <id> changed since the diff was made; nothing was changed`. Neither: r unchanged. `KeepTargets` with `Edit` is the error `AliasRequest: KeepTargets and Edit are exclusive`.
- Consumes: `KeepStoredTargets`, `effectiveTargets`, `Config.AliasTargets`.

- [ ] **Step 1: Write the failing tests** in `alias_edit_test.go`, using the scratch-registry helper the package's existing alias tests use (read `alias_test.go`/`apply_test.go` first; `aliasRegistry` holds no aliases, so add a local const with `alias/pair` = `openrouter/big:1, openrouter/small:2`, `alias/main` = `big:1`, and models `openrouter/unknown`, `openrouter/spare` in no alias):
  - `TestResolveRequestFillsTargetsAndKeepsTheEdit`: the copy has `Edit != nil` and `Targets` equal to the edit's output; the input is not changed. The `cur` the edit receives has orders filled (store a target with no `order` key; the edit sees `Order == 1`) and the `id` it receives is `alias/pair`.
  - `TestResolveRequestRefusesEditOnMissingOrRedirectAlias`: an id not in cfg and a redirect each return `KeepStoredTargets`' wording.
  - `TestResolveRequestRefusesKeepTargetsWithEdit`.
  - `TestResolveRequestApprovedMismatch`: `Approved` equal to the edit's result → ok; one target different → the `changed since the diff was made` error.
  - `TestSetAliasAppliesEditUnderTheLock`: `req := AliasRequest{ID: "alias/pair", Edit: <appends openrouter/unknown at order 3>}`; **before** `SetAlias(req)`, change the stored alias as another program would, through a second `SetAlias` with explicit targets `big:1` only (dropping `small`); then `SetAlias(req)`, reload, assert the stored targets are `big:1, unknown:3`.
  - `TestSetAliasRefusesAnApprovedListTheLockDoesNotProduce`: same setup with `Approved` set to the list the edit gave before the other program's change → error, registry unchanged.
  - `TestPlanAliasesUsesEdit`: `PlanAliases([]AliasRequest{{ID: "alias/pair", Edit: ...}})` reports the id changed and writes nothing.
- [ ] **Step 2: Run to verify failure** — `go test ./internal/modeladmin -run 'ResolveRequest|SetAliasAppliesEdit|SetAliasRefuses|PlanAliasesUses'` → FAIL (undefined).
- [ ] **Step 3: Implement** the types and `ResolveRequest`. In `SetAlias` and `applyAliasRequests` replace the two `if r.KeepTargets { KeepStoredTargets(...) }` blocks with `r, err = ResolveRequest(d.RefConfig(), r)`; their existing `if !r.KeepTargets` target-write branch already writes an `Edit` request's `Targets`. Do not change `KeepStoredTargets`.
- [ ] **Step 4: Run to verify pass** — `go test ./internal/modeladmin` → PASS (existing alias tests included).
- [ ] **Step 5: Commit** — `feat(modeladmin): in-lock alias target edits (Refs #806)`.

---

### Task 2: Move the shrink guard into `modeladmin`

**Files:**
- Create: `internal/modeladmin/alias_guard.go`
- Modify: `cmd/wt-model/alias.go` (delete `aliasShrinkGuard`; call `modeladmin.ShrinkGuard` at its two call sites, ~lines 448 and 734), `cmd/wt-model/alias_test.go` (~526, ~560)
- Test: `internal/modeladmin/alias_guard_test.go`

**Interfaces:**
- Consumes: `ResolveRequest` (T1), `AliasWindowChange`, `WindowText`.
- Produces: `func ShrinkGuard(req AliasRequest, acceptSmaller, approvedShrink bool, approvedOld, approvedNew int) func(*config.Config) error` — today's `aliasShrinkGuard` body, with its `KeepTargets` block replaced by `r, err = ResolveRequest(c, req)` so an `Edit` request is judged on the targets the lock will write. Pure.

- [ ] **Step 1: Failing tests** in `alias_guard_test.go` (fixture as T1): `TestShrinkGuardRefusesAnUnapprovedShrink` (setting `alias/main` to `openrouter/small` takes 262144→131072; `ShrinkGuard(req,false,false,0,0)(cfg)` errors containing `the window changed since the check`), `TestShrinkGuardAllowsTheApprovedPair`, `TestShrinkGuardAcceptSmallerAlwaysPasses`, `TestShrinkGuardJudgesAnEditOnTheLockedTargets` (req with a literal `Edit` that appends `openrouter/small` to `alias/main`; the guard is given a cfg in which `alias/main` already holds `small` too: judged over that cfg's list, not a cached one).
- [ ] **Step 2:** `go test ./internal/modeladmin -run ShrinkGuard` → FAIL.
- [ ] **Step 3: Move** `aliasShrinkGuard` with its doc comment, renamed; update the command's call sites and tests.
- [ ] **Step 4:** `go test ./internal/modeladmin ./cmd/wt-model -run 'Alias|Guard'` → PASS.
- [ ] **Step 5: Commit** — `refactor(wt-model): the alias shrink guard lives in modeladmin (Refs #806)`.

---

### Task 3: Per-target edit constructors

**Files:** Modify `internal/modeladmin/alias_edit.go`; Test `internal/modeladmin/alias_edit_test.go`.

**Interfaces** (each returns an `AliasEdit`; results are in (order, position) order):
- `func AddTarget(spec string) AliasEdit` — `spec` is `model[:order]` read by `ParseAliasTargets(cfg, []string{spec})`; no order → the highest order in `cur` (an empty `cur`: 1); a model already in `cur` → `target <model> is already in <id>`. It refuses only a bad `id:order` and a duplicate: a bare id the registry does not know passes `AddTarget` and is refused by `CheckAlias` (`names no model`).
- `func RemoveTarget(model string) AliasEdit` — absent model → `target <model> is not in <id>`. Removing the only target returns an empty list and no error of its own: `CheckAlias` refuses it with the writer's wording (`alias "<id>": targets must hold at least one target`).
- `func MoveTarget(model string, order int) AliasEdit` — `order < 1` → `an order must be a whole number from 1`; absent model as above; gaps and merging into an existing group are allowed; the target's own order is a no-op.

- [ ] **Step 1: Failing tests** (via `ResolveRequest(cfg, AliasRequest{ID: ..., Edit: ...})`, then `CheckAlias` where noted): `TestAddTargetDefaultsToTheLastGroup` (`alias/pair` + `openrouter/unknown` → `unknown:2`); `TestAddTargetWithOrderAndRefusals` (`openrouter/unknown:1`; a duplicate; `openrouter/nope:2` → contains `not a registry model`; bare `openrouter/nope` resolves and `CheckAlias` says `names no model`); `TestAddTargetModelIdEndingInDigits` (with `ollama/qwen3:8` registered, `ollama/qwen3:8` adds it at the default order, `ollama/qwen3:8:2` at order 2, unregistered `ollama/qwen3:9` is refused whole naming the value as typed); `TestRemoveTarget` (removes `small`; absent model; the only target of `alias/main` resolves to empty `Targets` and `CheckAlias` returns an error containing `at least one target`); `TestMoveTargetAllowsGapsAndMerges` (`small` to 3 → `big:1, small:3`; to 1 → one group; order 0 refused); `TestMoveTargetToItsOwnOrderIsNoChange` (`AliasTargetsEqual` says equal).
- [ ] **Step 2:** `go test ./internal/modeladmin -run 'AddTarget|RemoveTarget|MoveTarget'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeladmin` → PASS.
- [ ] **Step 5: Commit** — `feat(modeladmin): add, remove and move one alias target (Refs #806)`.

---

### Task 4: Sync

**Files:** Create `internal/modeladmin/alias_sync.go`; Test `internal/modeladmin/alias_sync_test.go`.

**Interfaces:**
- Consumes: T1, `CheckAlias`, `config.SubscriptionProvider`.
- Produces:
  - `func SyncFrom(src string) AliasEdit` — keeps `cur`'s lowest-order group whole; reads `src` from the `cfg` it is handed (under the lock: the fresh source); skips a source target already in the kept group; renumbers the rest to start at `maxKeptOrder+1`, source groups compressed to consecutive numbers (a source gap does not survive; a source group skipped in full leaves no gap). Errors name `id`/`src`: source missing, a redirect, malformed or without targets (`alias <src> cannot be a sync source: <reason>`); dest with no first group (`alias <id> has no first group to keep`).
  - `type SyncKind int` (`SyncSame`, `SyncKept`, `SyncRemoved`, `SyncAdded`, `SyncMoved`); `type SyncLine struct{ Kind SyncKind; Model string; Order, WasOrder int }`; `type SyncDiff struct{ Lines []SyncLine; Notes []string; Changed bool }`. Kinds are decided by model id against the destination's OLD list: *Kept* in the kept group; *Same* in new and old lists at the same order, not kept; *Moved* in both at different orders (`WasOrder` = old order); *Added* only in the new list; *Removed* only in the old list. `Lines` order: kept, then the other new-list lines in new-list order, then Removed in old order. `Notes` gets `nothing is kept from a Claude subscription model` when no kept target's provider is `config.SubscriptionProvider`. `Changed` is false when the new list equals the old.
  - `func SyncPlan(cfg *config.Config, dest, src string) (AliasRequest, SyncDiff, error)` — resolves `AliasRequest{ID: dest, Edit: SyncFrom(src)}` over `cfg`, runs `CheckAlias(cfg, resolved)` (returns its error, no diff), computes the diff, and returns the request with `Approved` set to the resolved targets (no `ContextWindow`). Refuses `dest == src`, an unknown or redirect `dest`, a `dest` with any `Malformed` text (words the reason for the tab: open it with enter to repair).
  - `func SyncSources(cfg *config.Config, dest string) []string` — aliases other than `dest` that are not redirects, not malformed, with at least one target, in file order.
  - `func SuggestSyncSource(dest string, sources []string) string` — `alias/open-pro` when `dest` contains `fable` or `opus`, `alias/open-flash` for `sonnet` or `haiku`, only if in `sources`; else `""`.

- [ ] **Step 1: Failing tests.** Fixture: `claude-subscription` models `claude-opus-5-5` (read how existing config tests declare that provider), `alias/claude-opus` = `[opus:1, ollama/a:2, openrouter/x:3]`, `alias/open-pro` = `[ollama/b:1, ollama/c:1, openrouter/y:2]`.
  - `TestSyncPlanKeepsFirstGroupAndAppendsSourceShifted` (resolved `[opus:1, b:2, c:2, y:3]`; lines: opus Kept, b/c/y Added, a/x Removed in that order).
  - `TestSyncFromOrdering` (table over `SyncFrom` directly, compare (model, order) pairs): gapped source (`k:1` kept; source `a:1,b:3` → `k:1,a:2,b:3`); multi-model kept group (`p:1,q:1`; source `a:1,b:2` → `p:1,q:1,a:2,b:3`); lowest kept group not order 1 (dest `x:2,y:5`, source `a:1` → `x:2,a:3`); a whole source group skipped (`k:1`; source `k:1,a:2,b:3` → `k:1,a:2,b:3`); partly skipped group (source `k:1,a:1,b:2` → `k:1,a:2,b:3`).
  - `TestSyncPlanSkipsSourceTargetsAlreadyKept` (no `CheckAlias` error; the skipped model's line is `SyncKept`).
  - `TestSyncPlanSameAndMovedAgainstDestinationOrder` (dest `[opus:1, c:2, y:3, a:4]`, source `[c:1, y:1, b:2]` → resolved `[opus:1, c:2, y:2, b:3]`: `c` Same, `y` Moved with `WasOrder` 3, `b` Added, `a` Removed).
  - `TestSyncPlanNoteWithoutSubscriptionModel`, `TestSyncPlanNoChangeWhenAlreadySynced` (`Changed` false), `TestSyncPlanRunsCheckAlias` (a plan the registry rules refuse, e.g. two local Exclusive-tenancy targets, returns that error and no diff), `TestSyncPlanRefusals` (dest == src, source redirect, source with no targets, dest redirect, malformed dest), `TestSyncPlanKeepsDestinationWindow` (dest has `context_window = 500000`; after `SetAlias(req)` the override is intact), `TestSyncPlanApprovedGuardsTheLock` (plan, change the source in the registry, `SetAlias(req)` → `changed since the diff was made`, registry unchanged), `TestSyncSourcesAndSuggestion`.
- [ ] **Step 2:** `go test ./internal/modeladmin -run Sync` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeladmin` → PASS.
- [ ] **Step 5: Commit** — `feat(modeladmin): plan a sync of one alias from another (Refs #806)`.

---

### Task 5: `TargetReviews` and the score cell

**Files:** Create `internal/modeladmin/alias_review.go`; Test `internal/modeladmin/alias_review_test.go`.

**Interfaces:**
- Consumes: `scores.Joiner`/`Joined`, `windows.Effective`/`Alias`, `ModelCost.Flat`/`TimePriced`, `Model.PricingUpdated`, `Config.AliasTargets`.
- Produces:
  - `func ScoreCell(j scores.Joined) string` — `j.Entry.Display` verbatim when `Matched && Scored`, else `"-"`.
  - `type TargetReview struct { Order int; Model string; Known bool; Score, Label, Confidence string; Input, Cache, Output, Subscription *float64; TimePriced bool; PricedAt time.Time; HasPricedAt bool; Window windows.Window; BelowAlias bool }`.
  - `func TargetReviews(cfg *config.Config, aliasID string, j scores.Joiner) []TargetReview` — the alias's resolved targets (a redirect gives its target alias's, as `AliasViews` does), lowest order first, orders filled with position. `Known` is false for a target the registry has no model for (other fields zero except `Score == "-"`). `Label`/`Confidence` set only when `Matched && Scored`. `Subscription` is the model's `Cost.SubscriptionPrice`. `BelowAlias`: the target's window tokens are below the alias's (`windows.Alias`). A nil `j` scores nothing.
- Run `go test ./internal/depcheck` too: modeladmin importing `scores`/`windows` must pass the ratchet. If it refuses, stop and report the rule; do not edit the ratchet.

- [ ] **Step 1: Failing tests:** `TestScoreCell` (matched+scored `S44`; matched, listed `-`; unmatched); `TestTargetReviewsFillsScoresPricesAndWindows` (stub joiner `Display:"S44",Label:"standard",Confidence:"high"`; flat prices and `pricing_updated_at`; a `time_prices` model → `TimePriced`; a model with no stated window → `Window.Source == windows.SourceDefault`; a 131072 target under an alias whose window is 262144 → `BelowAlias`; a subscription model → `Subscription` set); `TestTargetReviewsToleratesMissingEverything` (nil joiner, unknown id, no price: no panic, `Score == "-"`, `Known == false`); `TestTargetReviewsResolvesARedirect`.
- [ ] **Step 2:** `go test ./internal/modeladmin -run 'ScoreCell|TargetReviews'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeladmin ./internal/depcheck` → PASS.
- [ ] **Step 5: Commit** — `feat(modeladmin): per-target review rows for an alias (Refs #806)`.

---

### Task 6: Scores and a clock reach the tab

**Files:** Modify `internal/modeleditor/tabs.go` (`AliasDeps`, `withDefaults`), `aliases_tab.go` (`aliasesTab`, `aliasesLoadedMsg`, `loadAliasesCmd`, `applyAliases`), `cmd/wt-model/model_tui.go` (`aliasDeps`); Test `internal/modeleditor/aliases_tab_test.go`, `cmd/wt-model/model_tui_test.go` (create; follow the neighbouring host-seam tests, `testHost()`).

**Interfaces:**
- Produces:
  - `AliasDeps.Scores func(ctx context.Context) (scores.Joiner, string)` — the joiner (nil: nothing scored) and one line saying why scores or the catalog are unavailable (`""` when fine; never starts with `scores: `). Default `nil, ""`.
  - `AliasDeps.Now func() time.Time` — default `time.Now`.
  - `aliasesTab.joiner`, `.scoresNote`, `.now`, set by `applyAliases` from the load message (the read command calls both deps once).
  - Host: `loaded := h.identityLoad(); res := h.scoresLoad(&loaded.Catalog)`; joiner `scores.NewJoiner(&loaded.Catalog, res.Index)`; note = `res.Info.Problem` when set, else the first of `loaded.Notes` then `res.Notes`, else `""`; through `cli.VisibleID`, with a leading `scores: ` trimmed (as `printScoresNotes` does).
- [ ] **Step 1: Failing tests:** `TestAliasesTabReadsScoresOnceInACommand` (extend `aliasMachine` with `joiner`, `scoresNote`, `now`, `scoreReads`; after `aliasEditor(...)` `scoreReads == 1` and the tab holds both; `r` makes it 2); `TestAliasDepsScoresComeFromTheHostLoaders` in `cmd/wt-model`: stubbed loaders; case 1 `Info.Problem = "scores: file missing"` → note `file missing`; case 2 `identity.Loaded{Notes: []string{"identity: bad overlay"}}` with a clean scores result → note `identity: bad overlay`; case 3 clean → `""` and a joiner that resolves a stub row.
- [ ] **Step 2:** `go test ./internal/modeleditor ./cmd/wt-model -run 'AliasesTabReadsScores|AliasDepsScores'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeleditor ./cmd/wt-model` → PASS.
- [ ] **Step 5: Commit** — `feat(wt-model): the Aliases tab can read scores (Refs #806)`.

---

### Task 7: Tab write plumbing

**Files:** Modify `internal/modeleditor/aliases_tab.go` (`startAliasWrite`, `aliasSavedMsg`, `applyAliasSaved`, `updateAliasConfirm`, `aliasesPhase`, `aliasesTab`), `aliases_form.go` (`saveAliasForm`, `formSaveError`); Test `aliases_tab_test.go`.

**Interfaces:**
- Produces:
  - Phase constants `aliasesTargets`, `aliasesPrompt`, `aliasesSyncPick`, `aliasesSyncDiff` (declared here, used by T8–T10); `aliasesTab.targetsID string` (the alias those screens are about), `aliasesTab.confirmBack aliasesPhase`.
  - `func (m *model) startAliasWrite(req modeladmin.AliasRequest, wc modeladmin.WindowChange, from aliasesPhase) tea.Cmd` — sets `req.Guard = modeladmin.ShrinkGuard(req, false, wc.Shrinks, wc.Old, wc.New)`; computes the override note from the **resolved** request (`modeladmin.ResolveRequest(al.cfg, req)`; a resolve error is a refusal shown as below); marks busy/writing; `SetAlias` runs in a command. From `aliasesForm` it marks the form `saving` as today.
  - `aliasSavedMsg.from aliasesPhase`. `applyAliasSaved` after a **refusal** (text through the extended `formSaveError`, status prefixed `not saved: `): from the form → form error as today; from `aliasesPrompt` → the prompt stays open with the error line; from `aliasesTargets` → status on the targets screen; from `aliasesSyncDiff` → back to the list with the status. All re-read. After **success**: from the form or the sync diff → the list with the cursor on the alias; from `aliasesPrompt` or `aliasesTargets` → `aliasesTargets` (stays open). Held-quit and `m.models.asked = false` behave as today.
  - `formSaveError` additionally maps `--target ` → `target ` (as `formTargetError`) and the `alias rm`/`--target` remedies of `KeepStoredTargets`/`stillMalformed` to tab wording (`open it with enter to repair it` / `remove it with d`).
- `saveAliasForm` sets `al.confirmBack = aliasesForm` on the same line that sets `al.phase = aliasesConfirm`, passes its `wc` and `aliasesForm` to `startAliasWrite`; `updateAliasConfirm` returns to `al.confirmBack` on every key (`aliasesList` is the zero value, so never rely on the default).
- [ ] **Step 1: Failing tests:** `TestAliasFormSaveSetsTheShrinkGuard` (edit `alias/main` to `openrouter/small`, a shrink, answer `y`; between the question and the write change `openrouter/small`'s `context_window` to 65536 in the registry file so the real shrink differs from the approved one → the form error contains `the window changed since the check`, registry unchanged); `TestAliasesTabConfirmReturnsToWhereItWasOpened` (set `confirmBack = aliasesList` and `phase = aliasesConfirm` by hand; `n` → list; the form's existing `TestAliasesTabShrinkAsksFirst` still returns to the form); `TestFormSaveErrorSpeaksTheTabsWords` (the mapped text contains neither `--target` nor `--context-window`).
- [ ] **Step 2:** `go test ./internal/modeleditor -run 'ShrinkGuard|ConfirmReturns|FormSaveError'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeleditor` → PASS (all existing alias tab tests).
- [ ] **Step 5: Commit** — `fix(wt-model): Aliases tab writes get the in-lock shrink guard (Refs #806)`.

---

### Task 8: The targets screen (review, read-only)

**Files:** Create `internal/modeleditor/aliases_targets.go`; Modify `aliases_tab.go` (`updateAliases`: `t`; dispatch and view for `aliasesTargets`; `applyAliases`; hints); Test `aliases_targets_test.go`.

**Interfaces:**
- Consumes: `modeladmin.TargetReviews` (T5), `al.joiner/scoresNote/now` (T6), phases (T7).
- Produces:
  - `t` on an alias row: a redirect → status `alias/x is a redirect to alias/y: open that one`; a malformed alias → status `alias/x is malformed (<reason>): open it with enter to repair it`; else `al.targetsID = id`, phase `aliasesTargets`. The table is built from `al.targetsID`, not from the list's cursor.
  - Keys: `↑/↓ j/k` move; `esc` back; `r` re-read; `tab` `m.switchTab()`; `q`/`ctrl+c` `m.quit()` (held while `al.writing`; the view includes `aliasesStatus()` so the held-quit notice shows); `r`, `a`, `x`, `m` call `noteAliasesBusy()` and do nothing while `al.busy`; while `al.writing` every key but `q`/`ctrl+c` is ignored. Hints `a add · x remove · m move · r refresh · esc back · q quit` (shorter at 40 columns).
  - Columns ORD, MODEL, TIER (`TargetReview.Score`), CONF, IN/OUT, PRICED, WINDOW. `func priceCell(r modeladmin.TargetReview) string` = `in/out` to two decimals, `-` for an absent price, `*` appended when `TimePriced`; a row with `Subscription != nil` shows that price instead (`-/-` is the cell for a row with neither). `func pricedCell(r modeladmin.TargetReview, now time.Time) string` = `5d`, `3h`, `-` when `!HasPricedAt`. WINDOW is `modeladmin.WindowMarked`, a `!` after it when `BelowAlias`. Drop order when narrow: PRICED, CONF, IN/OUT, WINDOW; ORD, MODEL, TIER never. A `setModelColumn(cols, w)` helper and `targetsMinModel = 12` cut MODEL as `fitAliases` cuts TARGETS (full width first, then `max(width-over, targetsMinModel)`).
  - Under the table: the alias id and its window with source, then the selected target's whole id, `Label` and `Confidence`, its window with the `*` mark and, when `BelowAlias`, `below the alias window`, a price line (per-million figures or the subscription price) and `pricing_updated_at`; when `al.scoresNote != ""` one dim line `scores: <note>` (the note holds no prefix).
  - `applyAliases` rebuilds the table while the phase is `aliasesTargets`, `aliasesPrompt`, `aliasesSyncPick` or `aliasesSyncDiff`, keeping the cursor on the same model by id; if `al.targetsID` is gone, a redirect now or without targets, it returns to `aliasesList` with status `alias/x was removed` / `is now a redirect` / `has no targets` and clears `targetsID`.
  - Build the table like `buildAliasesList` (`tuilayout.NewColumns`, `themes.ListDelegate`, no filter, `DisableQuitKeybindings`); frames fullest first as `aliasesFrames` (give up blank lines, then detail lines, then hints; never tab bar, header or table); `fitTargets` called where `fitAliases` is.
- [ ] **Step 1: Failing tests.** Fixture `aliasReviewRegistry` (= `aliasTabRegistry` plus: a `claude-subscription` model with `subscription_price`; `openrouter/big` flat `0.60`/`2.20` with `pricing_updated_at` five days before the machine's `now`; `openrouter/small` flat `0.10`/`0.40` **and** a `time_prices` row; registered `openrouter/spare` in no alias; `alias/review` = `big:1, small:2, unknown:3`), stub joiner `S44`/`standard`/`high` for `big` only:
  - `TestTargetsScreenShowsTheReviewColumns` at 120x24: header words `ORD MODEL TIER CONF IN/OUT PRICED WINDOW`; assert cells by slicing each row at the header words' offsets and `TrimSpace`: big TIER `S44`, IN/OUT `0.60/2.20`, PRICED `5d`; small IN/OUT `0.10/0.40*`; an unregistered target's TIER `-`, IN/OUT `-/-`, PRICED `-`; the subscription row's IN/OUT shows its subscription price. (WINDOW `262144*` is the default-window mark: not evidence of `TimePriced`.)
  - `TestTargetCells` (unexported functions): nil prices `-/-`, `TimePriced` appends `*`, `HasPricedAt` false gives `-`.
  - `TestTargetsScreenFlagsATargetBelowTheAliasWindow` — `!` on the row; with it selected the detail contains `below the alias window`.
  - `TestTargetsScreenOpensWithoutScores` — nil joiner, `scoresNote = "file missing"`: opens, TIER cells `-`, one dim line reads `scores: file missing` (not doubled).
  - `TestTargetsScreenRefusesARedirectAndAMalformedAlias`; `TestTargetsScreenKeysMoveEscAndQuit` (`q` quits, `tab` switches); `TestTargetsScreenFallsBackWhenTheAliasVanishes` (another program removes `alias/review`, `r` → list with `alias/review was removed`; second case: it became a redirect).
  - `TestTargetsScreenFitsTheTerminal` — 40/80/120 × 12/24/50, `assertFits`; at 40 columns the header keeps `ORD`, `MODEL`, `TIER`, a 90-character id's row still shows its TIER cell, the detail shows the whole id, the below-window detail survives with WINDOW dropped, and an id containing `\x1b[31m` never puts the escape in `m.View()`.
- [ ] **Step 2:** `go test ./internal/modeleditor -run 'TargetsScreen|TargetCells'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeleditor` → PASS.
- [ ] **Step 5: Commit** — `feat(wt-model): Aliases tab target review screen (Refs #806)`.

---

### Task 9: Per-target edits: `a`, `x`, `m`

**Files:** Modify `aliases_targets.go`; Test `aliases_targets_test.go` and the `press` helper in `aliases_tab_test.go` (treat `aliasesPrompt` like `aliasesForm`: do not run the cursor-blink command for typed keys).

**Interfaces:**
- Consumes: T1/T3 constructors, `ResolveRequest`, `CheckAlias`, `AliasWindowChange`, `AliasTargetsEqual`, `startAliasWrite` (T7), `confirmBack`.
- Produces: `a` opens phase `aliasesPrompt` (one `editorkit.NewTextInput`, title `Add a target to alias/x`, help `model[:order]; no order joins the last group`); `m` the same (`Move <model> to order`, `a whole number from 1`); `enter` submits, `esc` cancels; in the prompt only `ctrl+c` quits (`q` is text) and while `al.writing` every key but `ctrl+c` is ignored. A refusal shows on the prompt's own error line (parser errors through `formTargetError`). `x` removes the selected target with no prompt. All three: `req := AliasRequest{ID: id, Edit: <edit>}`; `resolved, err := ResolveRequest(al.cfg, req)`; `CheckAlias(al.cfg, resolved)`; `AliasTargetsEqual` → status `no change: <id>`; `wc := AliasWindowChange(al.cfg, resolved)`; a shrink sets `al.pending = req`, `al.wc`, `confirmBack = aliasesTargets`, phase `aliasesConfirm`; else `startAliasWrite(req, wc, from)` (`from` = `aliasesPrompt` for `a`/`m`, `aliasesTargets` for `x`). Errors from `x` show on the targets screen's status verbatim (writer's words). After a write the cursor stays on the same model (after `x`, the next row). While `al.busy`, `a`/`x`/`m` call `noteAliasesBusy()` and write nothing.
- [ ] **Step 1: Failing tests.** Fixture `aliasTabRegistry` (`alias/pair` = big:1, small:2; `alias/main` = big:1; `openrouter/unknown` and `claude/native-one` in no alias); `aliasReviewRegistry` is for display tests only:
  - `TestTargetAddJoinsTheLastGroupAndWrites` — `alias/pair`, `t`, `a`, type `openrouter/unknown`, `enter`: status `set alias/pair`, stored `big:1, small:2, unknown:2`, `m.registryChanged`.
  - `TestTargetAddWithOrderAndRefusals` — `openrouter/unknown:1` stores `big:1, unknown:1, small:2`; a duplicate `openrouter/big`, `openrouter/nope`, and `claude/native-one` each show the writer's words on the prompt line (never `--target`), nothing written.
  - `TestTargetRemoveWritesWithoutAPrompt`; `TestTargetRemoveTheLastTargetIsRefused` (`alias/main`: status contains `at least one target`, registry unchanged).
  - `TestTargetMoveReGroupsAndAllowsAGap` — `small` to 3 → `big:1, small:3`; to 1 → `big:1, small:1`.
  - `TestTargetAddAsksTheShrinkQuestionAndNReturnsToTheScreen` — `alias/main` (262144), `a`, `openrouter/small`, `enter`: the question appears (262144→131072); `n` returns to the targets screen, nothing written; again with `y`: both targets stored. `TestTargetRemoveAndMoveNeverAskTheShrinkQuestion` — `x` on big in `alias/pair`, and `m` of small, write at once.
  - `TestTargetEditAppliesToTheFreshListNotTheCachedOne` — after the tab's read, another program adds `unknown` to `alias/pair` in the file; press `x` on `small`: stored list is `big:1, unknown:...` (the other program's addition kept).
  - `TestTargetEditOnAMalformedAliasIsRefused` — status has the tab's words, no `--target`.
  - `TestTargetEditQuitWaitsForTheWrite` — `x`, then `q`: held with the notice, quit when the write reports; a `ctrl+c` variant from the prompt.
  - `TestTargetKeysWhileAWriteIsInFlightWriteNothing` — `x`, then without delivering the saved message `j`, `x`, `a`, `m`: one write only, busy note shown, registry has only the first removal.
- [ ] **Step 2:** `go test ./internal/modeleditor -run 'TargetAdd|TargetRemove|TargetMove|TargetEdit|TargetKeys'` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeleditor` → PASS.
- [ ] **Step 5: Commit** — `feat(wt-model): add, remove and move one alias target on the tab (Refs #806)`.

---

### Task 10: Sync screens (`s`)

**Files:** Create `internal/modeleditor/aliases_sync.go`; Modify `aliases_tab.go` (`s` key, view/dispatch, hints); Test `aliases_sync_test.go`.

**Interfaces:**
- Consumes: T4, `AliasWindowChange`, `startAliasWrite`, `confirmBack`.
- Produces: `s` on an alias row: redirect or malformed → status as for `t`; else `al.targetsID = id`, phase `aliasesSyncPick`: a vertical list of `SyncSources(al.cfg, id)` with the cursor on `SuggestSyncSource` (else the first); none → status `no other alias to sync from`. `↑/↓`, `enter` picks, `esc` back; `q`/`ctrl+c` quit. Picking runs `SyncPlan(al.cfg, id, src)`; an error shows on the list status; success opens `aliasesSyncDiff`. A diff with `Changed == false`: status `no change: <id> already matches <src>`, no question. The diff screen renders lines `= N:id (kept)`, `= N:id` (Same), `~ N:id (was M)` (Moved), `+ N:id`, `- N:id` (WasOrder not shown for Removed lines), the `Notes` dim, the shrink sentence (`WindowChange.ShrinkSentence`) when `AliasWindowChange(al.cfg, resolved)` shrinks, and `Apply? [y/N]`. `y` → `startAliasWrite(req, wc, aliasesSyncDiff)` (the request carries `Edit` and `Approved`); only `ctrl+c` quits here and any other key (`q` included) goes back; while `al.writing` keys are ignored except quit; while `al.busy`, `s` and `y` write nothing. A refusal (including `changed since the diff was made`) shows on the list status and the tab re-reads. The diff may be taller than the terminal: it loses lines from its middle behind one marker (`tuilayout.MessageAlone`), as the existing prompts do.
- [ ] **Step 1: Failing tests** (fixture as T4 in a registry that also holds `alias/claude-sonnet`, `alias/open-flash`):
  - `TestSyncPickPreselectsByName` (`claude-opus` → `alias/open-pro`; `claude-sonnet` → `alias/open-flash`).
  - `TestSyncDiffShowsThePlanAndYWrites` — view has `- 2:ollama/a`, `+ 2:ollama/b`, `Apply? [y/N]`; `y` → `opus:1` then the source's targets at 2 and 3, the alias's `context_window` untouched, `registryChanged`.
  - `TestSyncDiffRendersSameAndMoved` — a hand-built `SyncDiff` shows `= 2:ollama/c` and `~ 2:openrouter/y (was 3)`.
  - `TestSyncDiffAnyOtherKeyWritesNothing`; `TestSyncAlreadyMatchesSaysNoChange`; `TestSyncRefusesARedirectOrMalformedAndNeverOffersARedirect`.
  - `TestSyncRefusesWhenTheSourceChangedAfterTheDiff` — between the diff and `y` another program edits `open-pro`: status contains `changed since the diff was made`, the registry keeps what that program left, the tab re-read; a new `s` plans against the new source.
  - `TestSyncShrinkAddsTheSentence` — a source with a smaller-window target: the diff shows the sentence; nothing is written until `y`.
  - `TestSyncScreensQuitKeys` — pick: `q` quits; diff: `ctrl+c` quits and `q` goes back. `TestSyncKeysWhileBusyWriteNothing`.
  - `TestSyncScreensFitTheTerminal` — pick and diff at 40x12, 80x24, 120x50.
- [ ] **Step 2:** `go test ./internal/modeleditor -run Sync` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/modeleditor` → PASS.
- [ ] **Step 5: Commit** — `feat(wt-model): sync an alias from another on the Aliases tab (Refs #806)`.

---

### Task 11: Docs and the gate

**Files:** `wt/docs/wt-model.md` ("The Aliases tab" and its key table), `wt/docs/internals/packages.md` (`internal/modeleditor/`, `internal/modeladmin` entries: new files), `wt/docs/internals/tui.md` (the Aliases-tab sizing sentence: add the targets screen and `fitTargets`), `wt/cmd/wt-model/CLAUDE.md` (the Aliases-tab sentence: per-target edits and sync run in-lock, the shrink guard is `modeladmin.ShrinkGuard`), `docs/guides/02-providers-and-models.md`, `docs/guides/04-litellm-config.md` (one line each: keys `t`, `s`, and in the targets screen `a`/`x`/`m`; a recipe in keys, never today's lists).

- [ ] **Step 1:** Update each file. In `wt/docs/wt-model.md` document the screens, the key rows (`t` targets, `s` sync; targets screen `a`, `x`, `m`, `esc`, `q`), the sync rule (keeps the first group whole, skips duplicates, appends the source shifted, keeps the alias's own `context_window`, warns without a subscription model in the kept group, refuses when the list at write time differs from the approved diff), the narrow drop order, the refusals for a redirect or malformed alias, and that the CLI verbs of #806 are not part of this change.
- [ ] **Step 2:** `grep -rn 'aliasShrinkGuard' .. --include='*.md' --include='*.go'` → no match left (a renamed function quoted in prose, per `wt/CLAUDE.md`).
- [ ] **Step 3: Gate:** `make -C .. pre-pr` with `run_in_background`; read the log for the exit; expected 0. A red limited to `internal/modelclient` timing tests is load: rerun idle; never push on red.
- [ ] **Step 4: Commit** — `docs: the Aliases tab's review, per-target edits and sync (Refs #806)`.
- [ ] **Step 5: Live check (report only):** on a scratch registry (`WT_REGISTRY`, `WT_LITELLM_CONFIG`, redirected home per `wt/CLAUDE.md`'s isolated-run recipe) run `wt-model model` in a pty at 80x24, open the Aliases tab, press `t`, then `s`; record what was seen in the PR body. Never against the real registry.
