# Context window on every row: chain, display and alias override — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every non-native model, alias and slot profile has an effective context window with a provenance (`set`, `derived`, `default`); the picker shows it for every row; an alias can carry its own override.

**Architecture:** `internal/windows` becomes the one place the chain is computed (`Effective`, `Smallest`, `Derived`, `Alias`). The model server sends `context` plus a new additive `context_source`; sessions map both onto `config.Model` (`HostContext`, `HostContextSource`) and the picker, `wt profile show` and the launch notes read them. PR 1 adds the chain, the wire key, the alias key's reader and the picker; PR 2 adds the alias writers, after both machines run `make install`.

**Tech Stack:** Go 1.26.7 (`wt/` module), TOML registry, JSON wire fixtures in `docs/contracts/`.

**Spec:** `docs/superpowers/specs/2026-11-30-context-window-defaults-design.md` (companion: `2026-11-30-context-window-range-design.md`). One amendment to the spec, made in Task 8: `windows.Model` keeps meaning "the stated window or 0" (the scorer-free value `internal/candidates` and the slot-profile candidates still want); the chain is the new `windows.Effective`.

## Global Constraints

- Default window `windows.DefaultFloor = 262144` (256 Ki), a constant, no config key.
- Native rows (`config.Model.Native`) with no `context_window` have no wt window: `Effective` returns the zero `Window`, the picker shows `-`.
- A default is never derived from another row (no cloud row's window, no observed range).
- `context_source` values are exactly `set`, `derived`, `default`; the key is additive and `omitempty`; **no `modelapi.SchemaVersion` bump**.
- An alias's new key is `context_window`, a positive whole number of tokens; anything else (zero, negative, non-integer, on a redirect) marks the alias `Malformed`, like `notes`. The key is **read in PR 1 and written only from PR 2**: an older binary freezes an alias with an unknown key, so both machines `make install` between the PRs.
- The picker marks a default with a trailing `*` (`262k*`), never `~` (COST's).
- CTX is the last column given up on a narrow terminal; MODEL, STATUS and RUNNING are never dropped.
- Every `Test*` has a top-level `//` comment saying what it tests and why. No package-level test seams. Registry writes only through `config.UpdateRegistry`. Never `go test ./...` while iterating: scope with `-run`; run `make -C .. pre-pr` once per PR, in the background, and read `GATE_EXIT` from its log.
- Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`; PR bodies end with the Claude Code attribution line and contain no `close`/`fix`/`resolve` + `#N` (write `Refs #N`).

## Review Focus

- A model whose registry `context_window` is malformed (`-1`) reads `default`, not unknown and not an error (Task 2).
- An older model server sends `context` with no `context_source`: sessions treat it as stated (no `*`, no note); one that sends `context: 0` keeps the old `-` and the old "no known window" note (Tasks 3, 4, 5, 6).
- A slot profile's own `context` larger than every slot model: the cell and `wt profile show` show the override, not the minimum (Tasks 4, 6).
- An alias whose smallest target is a default row reads `default` even when another target is stated at the same value (Task 2).
- At 80x24 the CTX column is still shown where the old order dropped it (Task 6).

---

## PR 1: the chain, the wire key, the alias key's reader, the picker

Branch `ctx-window-chain`, stacked on `ctx-window-audit` (the spec; retarget to `main` once #776 merges).

### Task 1: `[[aliases]]` reads `context_window`

**Files:**
- Modify: `wt/internal/config/alias.go` (`Alias` struct, `readAlias`), `wt/internal/config/registry_doc.go:58` (the alias key list: `"id", "redirect_to", "targets", "notes"` gains `"context_window"` after `"targets"`)
- Test: `wt/internal/config/alias_test.go`, `wt/internal/config/registry_doc_test.go`

**Interfaces:**
- Produces: `config.Alias.ContextWindow int` (0 = no override; `toml:"-"`, set by `readAlias`, never written by this task's code).

- [ ] **Step 1: Write the failing tests** in `alias_test.go`: `TestReadAliasContextWindow` — `{id="alias/a", targets=[{model="x/y"}], context_window=500000}` reads `ContextWindow == 500000` and `Malformed == ""`; table cases for `context_window = 0`, `-5`, `"big"`, `1.5` each `Malformed != ""` mentioning `context_window`; a redirect alias (`redirect_to`) with `context_window` is `Malformed`. In `registry_doc_test.go`: `TestSetAliasTargetsKeepsContextWindow` — a registry whose alias has `context_window = 500000` keeps the key and its position after `targets` when `SetAliasTargets` rewrites the targets.
- [ ] **Step 2: Run them to see them fail:** `cd wt && go test ./internal/config -run 'TestReadAliasContextWindow|TestSetAliasTargetsKeepsContextWindow'` — FAIL (unknown key marks the alias malformed).
- [ ] **Step 3: Implement.** In `readAlias` add `"context_window"` to the accepted keys; when present require `int64` in `1..math.MaxInt32` and no `redirect_to`, else `fault("context_window must be a positive whole number of tokens")` (redirect: `fault("a redirect holds no context_window")`); set `a.ContextWindow`. Update the unknown-key fault text to list the key. Add the key to the `aliasSchemas` list at `registry_doc.go:58`.
- [ ] **Step 4: Run the tests** — PASS; then `go test ./internal/config` — PASS.
- [ ] **Step 5: Commit** `feat(config): read an optional context_window on an alias`.

### Task 2: the window chain in `internal/windows`

**Files:**
- Modify: `wt/internal/windows/windows.go`
- Test: `wt/internal/windows/windows_test.go`

**Interfaces:**
- Consumes: `config.Model.ContextWindow`, `config.Model.Native`, `config.Alias.ContextWindow` (Task 1), `cfg.AliasTargets`, `config.IndexModelByID`, `cfg.CheckModelRow`.
- Produces (exact):
  - `type Source string`; `const SourceSet Source = "set"`, `SourceDerived Source = "derived"`, `SourceDefault Source = "default"`
  - `const DefaultFloor = 262144`
  - `type Window struct { Tokens int; Source Source }` (the zero value is "no window")
  - `func Effective(m config.Model) Window`
  - `func Smallest(ws ...Window) Window`
  - `func Derived(cfg *config.Config, a config.Alias) (Window, string)` (the smallest over all targets and the target that sets it)
  - `func Alias(cfg *config.Config, a config.Alias) (Window, string)` (the alias's override when set, else `Derived`; the string is always `Derived`'s limiting target)
  - `Model(m) int` and `Min(ws ...int) int` stay as they are; `Short` unchanged.

- [ ] **Step 1: Write the failing tests** (names and assertions): `TestEffective` — `{ContextWindow:131072}` → `{131072, SourceSet}`; a cloud and a local model with no window → `{262144, SourceDefault}`; `ContextWindow: config.MalformedContextTokens` → `{262144, SourceDefault}`; `Native:true` with no window → `Window{}`; `Native:true, ContextWindow:1000000` → `{1000000, SourceSet}`. `TestSmallest` — `{262144,set},{262144,default}` → `{262144, default}` (a tie prefers default); `{1000000,set},{262144,set}` → `{262144, derived}`; `{262144,default},{1000000,set}` → `{262144, default}`; `{1000000,default},{262144,set}` → `{262144, derived}` (the default member is not the one setting the minimum); no arguments and any zero member → `Window{}`. `TestDerivedAndAlias` — an alias over two models (`1000000` set, no window) → `Derived` = `{262144, default}`, limiting = the second target; the first target on a tie; a target missing from the registry or failing `CheckModelRow` → `Window{}` and that target's id; an alias with no targets → `Window{}, ""`; `a.ContextWindow = 500000` → `Alias` returns `{500000, set}` and the same limiting target as `Derived`.
- [ ] **Step 2: Run:** `cd wt && go test ./internal/windows` — FAIL (undefined).
- [ ] **Step 3: Implement** the interfaces above in `windows.go`. `Smallest` reports `SourceDefault` when any member whose `Tokens` equals the minimum is default, else `SourceDerived`. Update the package doc comment: the answer is now the chain, the registry's `context_window` still the only stated source.
- [ ] **Step 4: Run** `go test ./internal/windows` — PASS.
- [ ] **Step 5: Commit** `feat(windows): the window chain, with provenance (#689 follow-up)`.

### Task 3: the model server sends the effective window and its source

**Files:**
- Modify: `wt/internal/modelapi/modelapi.go` (`Row`: add `ContextSource string \`json:"context_source,omitempty"\`` after `Context`, line ~131; `AliasTarget`: the same key after `Context`, line ~87), `wt/internal/modelserver/catalog.go:150-153`, `wt/internal/modelserver/catalog_alias.go:65-73`, `wt/internal/modeladmin/alias.go:401,602,605` (the three `windows.Alias` callers: use `.Tokens`; this task changes no behavior there)
- Modify: `docs/contracts/model-api.sample.json` (an alias row and a default model row carry `context_source`), `wt/docs/wt-model-server.md` (the catalog row's key list)
- Test: `wt/internal/modelserver/catalog_test.go`, `wt/internal/modelserver/catalog_alias_test.go`, the existing fixture test `TestCatalogJSONMatchesFixture`

**Interfaces:**
- Consumes: Task 2's `windows.Effective`, `windows.Alias`.
- Produces: `modelapi.Row.Context`/`ContextSource` always set for a non-native row (`ContextSource` ∈ `set|derived|default`); an alias row's `Targets[i].ContextSource`; native rows with no window keep both absent.

- [ ] **Step 1: Write the failing tests:** `TestCatalogRowCarriesEffectiveWindow` (cloud row with `context_window = 131072` → `Context 131072`, `ContextSource "set"`; a local row without one → `262144`, `"default"`; a native row → `0`, `""`; a malformed `-1` row → `262144`, `"default"`); `TestCatalogAliasWindowSource` (alias over a set and a default target → `262144`/`"default"`, and each `Targets[i].ContextSource` is that target's; an alias with `context_window = 500000` → `500000`/`"set"`; all-set targets → `"derived"`). Replace the old-rule assertions (`TestLocalRowCarriesRegistryWindow` and the alias withheld cases) with these.
- [ ] **Step 2: Run:** `go test ./internal/modelserver -run 'TestCatalogRowCarriesEffectiveWindow|TestCatalogAliasWindowSource'` — FAIL.
- [ ] **Step 3: Implement.** `catalog.go`: `w := windows.Effective(m); row.Context, row.ContextSource = w.Tokens, string(w.Source)` (update the comment: the chain, not the registry alone). `catalog_alias.go`: `w, _ := windows.Alias(cfg, a)`; set `Context`/`ContextSource`; in the targets loop copy `r.ContextSource` into `at.ContextSource`. Update `modeladmin/alias.go`'s three callers to take `.Tokens`. Add the key to the fixture and `wt-model-server.md`.
- [ ] **Step 4: Run** `go test ./internal/modelserver ./internal/modeladmin ./internal/modelapi` — PASS (fixtures included).
- [ ] **Step 5: Commit** `feat(wt): the catalog carries each row's effective window and its source`.

### Task 4: sessions map the source; a profile row's window

**Files:**
- Modify: `wt/internal/config/config.go` (add `HostContextSource string \`toml:"-"\`` after `HostContext`, line ~483), `wt/internal/catalog/wire.go:40-47`, `wt/internal/catalog/profile.go:65-76`
- Test: `wt/internal/catalog/wire_test.go`, `wt/internal/catalog/profile_test.go`

**Interfaces:**
- Consumes: `modelapi.Row.ContextSource`, `modelapi.AliasTarget.ContextSource` (Task 3), `windows.Window`, `windows.Smallest` (Task 2).
- Produces: `config.Model.HostContextSource string`; `func (p *ProfileRow) Window() windows.Window` (the profile's own `context` when > 0 → `{n, set}`, else `ModelsWindow()`); `func (p *ProfileRow) ModelsWindow() windows.Window` (`windows.Smallest` over the slot models' `{HostContext, HostContextSource}`). The old `Window() int` is replaced.

- [ ] **Step 1: Write the failing tests:** `TestToModelCarriesWindowSource` (a row with `Context 262144, ContextSource "default"` → `HostContext 262144`, `HostContextSource "default"`; an older server's row with `Context 1000000` and no source → `HostContextSource ""`; an alias row with a default target at its minimum → `WindowLimiter` is that target and `HostContext` stays positive; an older server's alias row with `Context 0` keeps the old `WindowLimiter` rule). `TestProfileWindow` (members `{1000000,set},{262144,default}` → `ModelsWindow` `{262144, default}`; a profile `Context: 2000000` → `Window` `{2000000, set}` while `ModelsWindow` is unchanged; a member with `HostContext 0` → `ModelsWindow` `Window{}`; an older server's member with no source reads as `derived`-or-`set` and never `default`).
- [ ] **Step 2: Run:** `go test ./internal/catalog -run 'TestToModelCarriesWindowSource|TestProfileWindow'` — FAIL.
- [ ] **Step 3: Implement.** `wire.go`: set `HostContextSource = r.ContextSource`; `WindowLimiter` is set for an alias when `r.Context <= 0` (first target with `Context <= 0`, as now) **or** `r.ContextSource == "default"` (first target with `Context == r.Context` and `ContextSource == "default"`). `profile.go`: the two methods above, building `windows.Window{Tokens: m.HostContext, Source: windows.Source(m.HostContextSource)}`; an empty source counts as `SourceSet` for `Smallest`'s purposes. Fix every caller of the old `Window()` the compiler names (`internal/tui/modeltable.go`, `cmd/wt-session/profile_slots.go`) with `.Tokens`; behavior changes land in Task 6.
- [ ] **Step 4: Run** `go test ./internal/catalog` — PASS; `go build ./...` — OK.
- [ ] **Step 5: Commit** `feat(catalog): sessions carry a row's window source; a profile row's effective window`.

### Task 5: launch notes name a default window

**Files:**
- Modify: `wt/internal/agents/claude_window.go` (`WindowNote` ~line 151, `SlotWindowNote` ~line 196)
- Test: `wt/internal/agents/claude_window_test.go`

**Interfaces:**
- Consumes: `config.Model.HostContext`, `HostContextSource`, `WindowLimiter` (Task 4).
- Produces: unchanged signatures `WindowNote(agent string, models ...config.Model) string`, `SlotWindowNote(sl profiles.SlotLaunch) string`; new behavior below.

- [ ] **Step 1: Write the failing tests:** `TestWindowNoteDefaultSource` — a claude launch of a non-native model with `HostContext 262144, HostContextSource "default"` returns exactly `<id> has no stated context window: using the default 262144; set it with `wt-model model edit <id> --context-window N``; the same for `pi` with the text unchanged except the same sentence; a model with source `set` or `""` returns `""`; the old unknown case (`HostContext 0`) still returns the old note (`TestWindowNote*` existing cases stay green); an alias default row names `WindowLimiter` in both places. `TestSlotWindowNoteDefaultSource` — a slot launch with no `context` whose default slot model has source `default` returns a note naming that model and the same command; with `sl.Context > 0` or env `CLAUDE_CODE_MAX_CONTEXT_TOKENS` set it returns `""`.
- [ ] **Step 2: Run:** `go test ./internal/agents -run 'TestWindowNoteDefaultSource|TestSlotWindowNoteDefaultSource'` — FAIL.
- [ ] **Step 3: Implement** in the two functions: a model with `HostContext > 0` and `HostContextSource == "default"` is noted with the sentence above (the id is `WindowLimiter` for an alias row, else `m.ID`); `SlotWindowNote` additionally notes the first slot model among `claudeActiveModels` and the other slots with a window whose source is default, after its existing early returns. `claudeWindow`/`claudeSlotWindow` need no change.
- [ ] **Step 4: Run** `go test ./internal/agents` — PASS.
- [ ] **Step 5: Commit** `feat(agents): the launch note names a default window and its fix`.

### Task 6: the picker and `wt profile show`

**Files:**
- Modify: `wt/internal/tui/modeltable.go` (`windowOf` ~114, `windowNote` ~123, the ctx cell ~194, `colDropOrder` ~48 and `unratedDropOrder` ~50), `wt/cmd/wt-session/profile_slots.go:95-122`
- Test: `wt/internal/tui/modeltable_test.go`, `wt/cmd/wt-session/profile_slots_test.go`

**Interfaces:**
- Consumes: `windows.Window`, `ProfileRow.Window()`/`ModelsWindow()` (Task 4), `Model.HostContextSource`.
- Produces: `windowOf(r tableRow) windows.Window`; `windowNote(r tableRow) string`; the CTX cell is `windows.Short(w.Tokens)` plus `*` when `w.Source == windows.SourceDefault`.

- [ ] **Step 1: Write the failing tests:** `TestCtxCellMarksADefault` (`262144/default` → `262k*`; `262144/set` and an empty source → `262k`; `0` → `-`; a profile row with `context` 2000000 → `2M`, with a default slot model → `262k*`). `TestWindowNoteSources` (mode line text exactly: `ctx 262k (default)`; `ctx 262k (set)`; `ctx 262k (derived)` for a derived alias or profile row, and `ctx 262k (default, set by <WindowLimiter>)` for an alias row whose source is default and whose `WindowLimiter` names a target; a profile with `context` → `ctx 1M (profile override)`; an alias whose registry override sets it reads `(set)`; unknown → `""`). `TestCtxIsTheLastColumnDropped` — `colDropOrder` is exactly `30D, 7D, 1D, COST, TIER, LOC, FAMILY, CTX`, and `unratedDropOrder` the same with TIER first; on a width that dropped CTX before and now fits it, the header contains `CTX`; a 40-column table still keeps MODEL, STATUS, RUNNING. Update `TestModelTableUnchangedWhenItFits` for the marker. In `profile_slots_test.go`: `TestProfileShowWindowLine` — `context: 262k* (a slot model has no stated window; default)` when a member is default; the existing `set by the context key` lines keep their text.
- [ ] **Step 2: Run:** `go test ./internal/tui -run 'TestCtxCellMarksADefault|TestWindowNoteSources|TestCtxIsTheLastColumnDropped|TestModelTableUnchangedWhenItFits'` and `go test ./cmd/wt-session -run TestProfileShowWindowLine` — FAIL.
- [ ] **Step 3: Implement** the interfaces; reorder both drop lists; in `profile_slots.go` use `p.ModelsWindow()` for "what the slot models allow" and `p.Window()` for the line's first number, appending the default sentence when `ModelsWindow().Source == windows.SourceDefault`.
- [ ] **Step 4: Run** the scoped tests, then `go test ./internal/tui ./cmd/wt-session -count=1` in the background — PASS.
- [ ] **Step 5: Real screens.** Build `go build -o "$D/wt" ./cmd/wt-session` into a `mktemp -d`, drive the picker through the pty driver against a scratch `wt-model serve` (never the real registry: the redirect recipe in `wt/CLAUDE.md`), and capture the table at **80x24** and **120x30**; both show a CTX column with a `*` on a default row (memory note `tui-screens-via-pty`: the driver must answer the OSC 11 query). Paste both screens into the task report.
- [ ] **Step 6: Commit** `feat(tui): every row shows its window; a default is marked; CTX is dropped last`.

### Task 7: docs, fixtures and the spec amendment

**Files:**
- Modify: `docs/superpowers/specs/2026-11-30-context-window-defaults-design.md` (the `windows.Model` sentence under "Provenance": `Model` stays the stated value, `Effective` is the chain), `wt/CHANGELOG.md`, `wt/CLAUDE.md` (the "claude declares a gateway model's context window" bullet and the `[[aliases]]` bullet: the chain, the key, the read-only status), `docs/guides/02-providers-and-models.md:71` (the window paragraph: defaults, `*`), `wt/docs/wt-agents/slot-profiles.md` (the CTX row and the context section), `wt/docs/internals/tui.md:29` (drop order), `wt/docs/internals/local-models.md:85` (CTX column), `wt/docs/wt-model.md` ("a model's context window")
- Test: `make -C .. check-links`

- [ ] **Step 1:** Edit each page to state the chain (override, derived, default 262,144), the `*` marker, the `context_source` key, that natives show `-`, that an alias may carry `context_window` which wt reads but no command writes until PR 2, and the new drop order. The CHANGELOG entry notes the changed launch declaration (an unstated model now declares 262,144 where Claude assumed 200K).
- [ ] **Step 2:** `cd .. && make check-links` — `ALL LINKS OK`.
- [ ] **Step 3: Commit** `docs: the window chain, its default and the picker marker`.

### Task 8: gate and PR 1

- [ ] **Step 1:** Run `make -C .. pre-pr` in the background (`run_in_background`, output to a log, `echo GATE_EXIT=$?` appended); read the log, not the wrapper's exit.
- [ ] **Step 2:** On `GATE_EXIT=0`, push `ctx-window-chain` (`git push -u origin ctx-window-chain`) and open the PR with `--base ctx-window-audit` (retarget to `main` after #776 merges), body from a file, stating: the chain, the `*` marker, the 200K→262,144 declaration change for unstated models, **INSTALL GATE: both machines run `make install` from a root on `main` before PR 2's build is used**, and the pty screens. No closing keywords.

---

## PR 2: the alias override writers

Branch `ctx-window-alias-writers`, stacked on `ctx-window-chain`. Not to be used before both machines run PR 1's build.

### Task 9: `modeladmin` writes and checks the alias override

**Files:**
- Modify: `wt/internal/modeladmin/alias.go` (`AliasRequest` ~line 30, `table()` ~50, `alias()` ~42, `AliasesTOML` ~301, `AliasWindowChange` ~599), `wt/internal/config/registry_doc.go` (a `SetAliasContextWindow(id string, n int) error` beside `SetAliasTargets`: `n == 0` removes the key, else sets it in schema order; a redirect refuses)
- Test: `wt/internal/modeladmin/alias_test.go`, `wt/internal/config/registry_doc_test.go`

**Interfaces:**
- Consumes: `config.Alias.ContextWindow` (Task 1), `windows.Alias`/`windows.Derived` (Task 2).
- Produces: `AliasRequest.ContextWindow *int` (nil = leave the key alone, `0` = clear, `n > 0` = set); `func AliasOverrideNote(cfg *config.Config, r AliasRequest) string` (`""` unless the override exceeds `windows.Derived`'s tokens, else `alias/x: 1,000,000 is above target <id> at 262,144; a session may compact too late on it`); `AliasWindowChange` compares effective windows (override included); `AliasesTOML` prints `context_window = N` after `targets` for an alias that has one; `SetAlias`, `SetAliases` and `PlanAliases` write and plan it.

- [ ] **Step 1: Write the failing tests:** `TestSetAliasContextWindow` (set, change, clear with `0`, nil leaves it; the key sits after `targets`; a redirect alias refuses with a message naming the redirect target), `TestAliasOverrideNote` (above the derived minimum → the exact sentence; below or equal → `""`; no override → `""`), `TestAliasWindowChangeUsesTheOverride` (an alias going from derived 262,144 to override 100,000 is a shrink and asks; to 500,000 is not), `TestAliasesTOMLRoundTripsTheOverride` (`AliasesTOML` output re-read by the alias apply parser gives an equal request), `TestSetAliasesKeepsAnAliasWithoutAnOverrideUnchanged`.
- [ ] **Step 2:** `go test ./internal/modeladmin ./internal/config -run 'ContextWindow|OverrideNote|UsesTheOverride|RoundTripsTheOverride'` — FAIL.
- [ ] **Step 3: Implement** the interfaces; validate `n >= 0 && n <= math.MaxInt32` in `CheckAlias` (error `context window must be a whole number of tokens from 1; 0 clears it`).
- [ ] **Step 4:** `go test ./internal/modeladmin ./internal/config` — PASS.
- [ ] **Step 5: Commit** `feat(modeladmin): an alias may carry a context window override`.

**Deferred from PR 1's final review (fix in this task, with tests):**
- (a) `alias rename` (`modeladmin.RenameAlias`, `RegistryDoc.RedirectAlias` in `internal/config/registry_doc.go` ~690-702): the redirect row must not keep `context_window` (a redirect holds none; today the real run fails closed with `a redirect holds no context_window` while the dry run says it works). `RedirectAlias` deletes the key from the redirect row and `RenameAlias` sets it on the new alias. Test with a hand-written alias that holds the key: the dry run and the real run agree, the new alias carries the override, the redirect has no key, and the redirect's window (`windows.Alias`, which reads the target alias's override since PR 1) is unchanged.
- (b) `ConfigWithAlias` (`modeladmin/alias.go` ~79-89) must carry `ContextWindow` into the "after" alias, so `alias set` on an alias with an existing override does not report a false shrink (`context: 500000 -> 262144 (smaller…)` while the file keeps 500000). Fix it in `ConfigWithAlias`, not only in the comparison; test that a target change on an overridden alias is not a shrink and the dry run's `context:` line keeps the override.

### Task 10: `wt-model alias set|apply|list` and the fixtures

**Files:**
- Modify: `wt/cmd/wt-model/alias.go` (`set` flags ~347: add `--context-window int` "context window override in tokens for the alias; 0 removes it"; `apply` reads each file alias's `context_window`; `list --json|--toml` print it; after a successful `set`/`apply` print `AliasOverrideNote` to stderr as a `wt-model: note:` line), `docs/contracts/alias-apply.sample.toml`, `docs/contracts/alias-list.sample.json` (a `context_window` member only on an alias that has one), `wt/docs/wt-model.md` (the alias section), `docs/guides/04-litellm-config.md` (the alias window paragraph)
- Test: `wt/cmd/wt-model/alias_test.go`, the contract tests that hold the two fixtures

**Interfaces:**
- Consumes: Task 9's `AliasRequest.ContextWindow`, `AliasOverrideNote`.
- Produces: the CLI surface above; exit codes unchanged (3 = approval missing for a shrink).

- [ ] **Step 1: Write the failing tests:** `TestAliasSetContextWindow` (`alias set alias/a --target m --context-window 500000 --dry-run` prints `context: <old> -> 500000` and changes nothing; the real run writes the key; `--context-window 0` clears; a negative value exits 1 with the `CheckAlias` message), `TestAliasSetOverrideNoteOnStderr` (a value above the minimum prints one `wt-model: note: ...` line and exits 0), `TestAliasApplyReadsContextWindow` and `TestAliasListTOMLPrintsContextWindow` (`apply` of `list --toml`'s output is a no-op), `TestAliasListJSONMatchesTheFixture`.
- [ ] **Step 2:** `go test ./cmd/wt-model -run 'AliasSetContextWindow|AliasSetOverrideNote|AliasApplyReadsContextWindow|AliasListTOMLPrints|AliasListJSONMatches'` — FAIL.
- [ ] **Step 3: Implement**; add the key to both fixtures and the docs.
- [ ] **Step 4:** `go test ./cmd/wt-model -count=1` (background) — PASS.
- [ ] **Step 5: Commit** `feat(wt-model): alias set --context-window, and apply and list carry it`.

**Deferred from PR 1's final review (fix in this task, with tests):**
- (c) Replace PR 1's refusal in `parseAliasFile` (`aliases[N]: alias/x: context_window is not written by this build; …`, pinned by `TestAliasApplyRefusesAContextWindow`) with real handling: the file's `context_window` reaches `AliasRequest.ContextWindow`; rewrite that test to the new behaviour.
- (d) `alias list` text and `--json` show provenance: a `context_source` key (`set|derived|default`) and a `*` on a window resting on the default, and the dry run's `context:` line does too; update `docs/contracts/alias-list.sample.json` and `wt/docs/wt-model.md`.
- (e) Fix the stale help text in `cmd/wt-model/alias.go` (~65 `- when any target's window is unknown`, ~139, ~413 "nothing else": an alias holds `context_window` too; an alias's window is never unknown for a missing stated window any more).

### Task 11: the Aliases tab field

**Files:**
- Modify: `wt/internal/modeleditor/` (the Aliases tab's form and `AliasDeps`; read the tab's existing field style in `tabs.go` and mirror it), `wt/cmd/wt-model/model_tui.go` (`aliasDeps` carries the new field through to `modeladmin`)
- Test: `wt/internal/modeleditor/aliases_test.go` (use the file the tab's tests live in)

**Interfaces:**
- Consumes: Task 9's `AliasRequest.ContextWindow`, `AliasOverrideNote`.
- Produces: a "window" field on the alias form: empty = no override, a whole number = set, `0` = clear; a value above the derived minimum shows the note on the confirm line; a value below it is silent; non-numeric input is refused inline.

- [ ] **Step 1: Write the failing tests** through `Update` then `View()`: `TestAliasFormWindowField` (typing `500000` and saving calls the dep with `ContextWindow` pointing at `500000`; empty saves nil; `0` saves a pointer to `0`; `abc` shows the refusal and saves nothing; an above-minimum value shows the note text).
- [ ] **Step 2:** `go test ./internal/modeleditor -run TestAliasFormWindowField` — FAIL.
- [ ] **Step 3: Implement**; keep the editor off `tui` (the depcheck allow-list only shrinks).
- [ ] **Step 4:** `go test ./internal/modeleditor ./internal/depcheck` — PASS. Capture the Aliases tab at 80x24 through the pty driver.
- [ ] **Step 5: Commit** `feat(modeleditor): a window field on the alias form`.

### Task 12: docs, gate and PR 2

**Files:**
- Modify: `wt/CHANGELOG.md`, `wt/CLAUDE.md` and root `CLAUDE.md` (the `[[aliases]]` bullet: `context_window` is written, and the reader-first install order), `.claude/skills/wt-manage-slot-profiles/` (one sentence: an alias window can be overridden), `docs/contracts/registry.sample.toml` (one alias with the key)
- Test: `make -C .. check-links`, `make -C .. lint-skills`

- [ ] **Step 1:** Make the doc edits; `make -C .. check-links lint-skills` — OK.
- [ ] **Step 2: Commit** `docs: the alias window override and its install order`.
- [ ] **Step 3:** Run `make -C .. pre-pr` in the background; on `GATE_EXIT=0` push `ctx-window-alias-writers` and open the PR with `--base ctx-window-chain`, body stating **INSTALL GATE: both machines must run PR 1's build (`make install`, from a root on `main`) before this build is installed or an alias override is written**. No closing keywords.
