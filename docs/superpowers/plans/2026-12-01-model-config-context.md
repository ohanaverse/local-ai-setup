# `wt-model config` and context windows in the model screen — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `wt-model config` opens the same three-tab screen as `wt-model model`, and the Models and Aliases tabs list and edit each model's and alias's context window.

**Architecture:** A cobra alias on `modelCmd`. `modeladmin.Row` carries the effective window (`windows.Window`) and a native flag, filled from `windows.Effective`; both tabs draw it through one new cell formatter (`modeladmin.WindowCell`, `windows.Short` plus `*` for a default). The model form gains a Context field wired to the existing `modeladmin.Fields.ContextWindow`. Storage, validation and derivation do not change, and neither do the launch paths (claude and pi already read the registry window).

**Tech Stack:** Go 1.26.7, cobra, bubbletea/bubbles, the module `wt/` (run `go` commands from `wt/` inside the worktree).

**Spec:** `docs/superpowers/specs/2026-12-01-model-config-context-design.md` (read it first; `wt/CLAUDE.md` and `wt/cmd/wt-model/CLAUDE.md` for the package rules).

## Global Constraints

- Work only in the worktree `.worktrees/model-config-context` (branch `model-config-context`). Never commit in the primary checkout.
- A list cell shows a window as `windows.Short` (`262k`, `1M`, `-` for unknown), plus `*` when its source is `windows.SourceDefault`. Never the digits (`262144`) in a table cell.
- Sentences keep exact numbers: the shrink question (`ShrinkSentence`), the alias detail block, the dry-run output and `wt-model alias list` keep using `modeladmin.WindowText` / `WindowMarked`. Do not change those two functions.
- A model with no stated `context_window` reads `windows.DefaultFloor` (262144) with `SourceDefault`; a native model with none has the zero `Window` and shows `-`. Use `windows.Effective`; do not recompute.
- The form's Context field is empty when the model states no window. Clearing a stated window, or entering `0`, removes `context_window`; a non-whole-number, negative or over-`math.MaxInt32` value is refused with the cursor on the field (`modeladmin.FieldContextWindow`). An untouched field is never sent on an edit.
- `claude-subscription` stays out of the add form (`formProviders`). `wt-model`'s import rules hold (`internal/depcheck`): no new import of session-side packages from `cmd/wt-model` or `modeleditor`.
- Every `Test*` has a top-level `//` comment saying what it tests and why. Tests build their own scratch registry (`WT_REGISTRY`) through the package's existing helpers; none touches the real config home.
- Commit trailer: `Co-Authored-By: Claude Code <noreply@anthropic.com>`. No `close/fix/resolve #N` anywhere in a PR body.
- Prose that names `wt-model model` / the tab columns is quoted in docs: after the last task, `grep -rn "context-window field\|SIZE\b" wt/docs docs/guides wt/cmd/wt-model/CLAUDE.md` and fix what the change made false.

## Review Focus

Each line has its test in the task named at its end.

1. A registry row with a malformed `context_window` (the loader's `config.MalformedContextTokens`, -1) lists as `262k*`, opens the form with Context empty, and an untouched save does not rewrite the key. (Task 4)
2. Typing `262k`, `262,144`, `1.5` or `-5` in the Context field refuses the save with the cursor on Context; it never stores `0` or a truncated number. (Task 4)
3. Typing `262144` stores it explicitly: the list then shows `262k` with no `*`. Clearing it brings `262k*` back. (Task 4)
4. At 80 and 40 columns the Models table drops SIZE, LOC and FAMILY before CONTEXT, and the Aliases table drops SESSIONS and ROUTED before CONTEXT; header and rows stay aligned. (Tasks 2, 3)
5. A native row lists `-` and its form shows the field read-only; a discovered (not yet registered) row lists `262k*` and its register form's field is empty. (Tasks 2, 4)

---

### Task 1: `wt-model config` is an alias of `wt-model model`

**Files:**
- Modify: `wt/cmd/wt-model/model_tui.go` (`modelCmd`)
- Test: `wt/cmd/wt-model/model_tui_test.go`
- Modify: `wt/docs/wt-model.md` (the page's opening lines and the `wt-model model` synopsis, around lines 1-20)

**Interfaces:**
- Produces: `modelCmd(h, rec)` has `Aliases: []string{"config"}`; the no-terminal error names both spellings.

- [ ] **Step 1: Write the failing tests** in `model_tui_test.go`, using whatever root-command helper the file's neighbours use (`rootCmdWith(mk, h)` with `testHost()`; read `model_tui_test.go` for the pattern):
  - `TestConfigIsAnAliasOfModel`: `root.Find([]string{"config"})` returns the same `*cobra.Command` as `root.Find([]string{"model"})`, and `root.Find([]string{"config", "list"})` returns the command `model list` resolves to.
  - `TestModelWithoutATerminalNamesBothSpellings`: running `config` with a non-TTY host fails with an error containing both `wt-model model` and `wt-model config`.
- [ ] **Step 2: Run** `cd wt && go test ./cmd/wt-model -run 'TestConfigIsAnAliasOfModel|TestModelWithoutATerminalNamesBothSpellings'`. Expected: FAIL (`config` unknown).
- [ ] **Step 3: Add `Aliases: []string{"config"}` to `modelCmd`'s `cobra.Command`** and reword the non-terminal error to `wt-model model (or wt-model config) needs a terminal to open the Models tab; without one use `wt-model model list`, …` (keep the rest of the sentence). Update `Short`/`Long` so `--help` says `config` is the same command. Keep `TestHelp…` walks green (the help must not name an old `wt` command).
- [ ] **Step 4: Run** `go test ./cmd/wt-model`. Expected: PASS.
- [ ] **Step 5: Docs.** In `wt/docs/wt-model.md` add one sentence where `wt-model model` is introduced: `wt-model config` is the same command under a second name, `list|add|edit|rm|init` included; it is not `wt config` (the session side, Agents and Mode tabs).
- [ ] **Step 6: Commit** `feat(wt-model): config is an alias of model`.

---

### Task 2: A CONTEXT column on the Models tab

**Files:**
- Modify: `wt/internal/modeladmin/alias.go` (add `WindowCell` beside `WindowMarked`, line ~838)
- Modify: `wt/internal/modeladmin/rows.go` (`Row`, `Rows`)
- Modify: `wt/internal/modeleditor/models_tab.go` (columns, `buildModelsList`, `modelsDropOrder`, the MODEL-narrowing helpers near line 235)
- Test: `wt/internal/modeladmin/rows_test.go` (or the file holding `Rows` tests), `wt/internal/modeladmin/alias_test.go`, `wt/internal/modeleditor/models_tab_test.go`

**Interfaces:**
- Produces: `func WindowCell(w int, src windows.Source) string` in `modeladmin`: `"-"` for `w <= 0`, else `windows.Short(w)` plus `"*"` when `src == windows.SourceDefault`.
- Produces: `Row.Context windows.Window` and `Row.Native bool`. Registry rows: `windows.Effective(m)` and `m.Native`. Discovered rows (`StatusNew`): `windows.Effective(config.Model{})` (the default, since registering one states no window).
- Produces: column constant `mcContext` between `mcModel` and `mcLoc`; header `CONTEXT`.

- [ ] **Step 1: Write the failing tests.**
  - `TestWindowCell` (table test): `(262144, SourceDefault)` → `262k*`; `(262144, SourceSet)` → `262k`; `(1048576, SourceSet)` → `1M`; `(131072, SourceDerived)` → `131k`; `(0, "")` → `-`.
  - `TestRowsCarryTheEffectiveWindow`: a registry with one model stating `context_window = 131072`, one stating none, one native row with none, and an inventory that also holds an unregistered local model. Assert `Row.Context` is `{131072, SourceSet}`, `{262144, SourceDefault}`, the zero `Window` (and `Native == true`), and `{262144, SourceDefault}` for the discovered row.
  - `TestModelsTabShowsContext` in `models_tab_test.go`, built like `TestModelsTabKeepsStatusAndRunning` (line ~758): with those four rows the flat view contains the header `CONTEXT` between `MODEL` and `LOC`, cells `131k`, `262k*`, and for the native row `-`; and never contains `262144` in the table.
  - `TestModelsTabKeepsContextWhenNarrow`: at widths 80 and 40, `CONTEXT` is in the header whenever MODEL is, and SIZE, LOC, FAMILY go first (assert the header at each width loses them in that order, as the existing fit test at line ~460 asserts for the old columns).
- [ ] **Step 2: Run** `cd wt && go test ./internal/modeladmin ./internal/modeleditor -run 'TestWindowCell|TestRowsCarryTheEffectiveWindow|TestModelsTab'`. Expected: FAIL (undefined `WindowCell`, `Row.Context`).
- [ ] **Step 3: Implement** `WindowCell`; the two `Row` fields and their filling in `Rows` (the registry loop and the `found` loop); then the column: `mcContext` after `mcModel`, a width column sized from the longest cell like FAMILY's, `"CONTEXT"` as the header, cell `modeladmin.WindowCell(r.Context.Tokens, r.Context.Source)`. `modelsDropOrder` stays `{mcSize, mcLoc, mcFamily}` (CONTEXT is never dropped); update the comment above it and the "never dropped" sentence to name CONTEXT. Fix any `cols.Widths[...]`/`Heads[...]` code that indexes by a constant (the MODEL narrowing near line 235 indexes `mcModel`, which still holds).
- [ ] **Step 4: Run** `go test ./internal/modeladmin ./internal/modeleditor`. Expected: PASS, after updating any existing Models-tab golden or width assertion the new column moved (fix the expectation, not the column).
- [ ] **Step 5: Commit** `feat(wt-model): a CONTEXT column on the Models tab`.

---

### Task 3: Aliases tab — CONTEXT second, abbreviated

**Files:**
- Modify: `wt/internal/modeleditor/aliases_tab.go` (constants line ~40, `buildAliasesList` line ~196, the cell build line ~261, `setTargetsColumn`/fit code line ~416)
- Test: `wt/internal/modeleditor/aliases_tab_test.go`

**Interfaces:**
- Consumes: `modeladmin.WindowCell` (Task 2).
- Produces: column order `acAlias, acContext, acTargets, acRouted, acSessions`; `aliasesDropOrder` unchanged (`acSessions`, `acRouted`).

- [ ] **Step 1: Write the failing tests** in `aliases_tab_test.go`:
  - `TestAliasesTabListsContextSecondAndAbbreviated`: with the file's `aliasTabRegistry` machine, the header line reads `ALIAS`, `CONTEXT`, `TARGETS`, `ROUTED`, `SESSIONS` in that order (assert the indexes of the words in the header increase), the cells contain `262k*` where `TestAliasesTabMarksADefaultWindow` (line ~650) expects a default and `131k` for 131072, and no table line contains `262144` or `131072`.
  - `TestAliasesTabKeepsContextWhenNarrow`: at 80 and 40 columns CONTEXT is present whenever ALIAS is.
  - Update the existing assertions that list the old order or the digits (`aliases_tab_test.go:181`, `:222` and the default-window test at `:650`) to the new order and the abbreviated cells.
- [ ] **Step 2: Run** `cd wt && go test ./internal/modeleditor -run TestAliasesTab`. Expected: FAIL.
- [ ] **Step 3: Implement.** Reorder the constants and the `Heads`/`Widths`/cells slices in `buildAliasesList` to the new order (the TARGETS cell stays the one drawn at the column's width by `aliasRow.Title`); the context cell comes from `modeladmin.WindowCell(v.Context, v.ContextSource)` in place of `WindowMarked`. `aliasDetail`'s sentences keep `WindowText`/exact numbers.
- [ ] **Step 4: Run** `go test ./internal/modeleditor`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(wt-model): the Aliases tab lists CONTEXT second, abbreviated`.

---

### Task 4: A Context field on the model form

**Files:**
- Modify: `wt/internal/modeladmin/fields.go` (add `ParseContextWindow`)
- Modify: `wt/internal/modeleditor/models_form.go` (`mf*` constants, `modelFormLabels`, `modelFormFields`, `modelForm`, `openModelForm`, `saveModelFormCmd`, `modelFormView`, the `formProviders` comment about the missing field)
- Test: `wt/internal/modeladmin/fields_test.go`, `wt/internal/modeleditor/models_form_test.go`

**Interfaces:**
- Produces: `func ParseContextWindow(text string) (tokens int, given bool, err error)` in `modeladmin`. Empty text → `(0, false, nil)`; `0` → `(0, true, nil)`; a whole number from 1 to `math.MaxInt32` → `(n, true, nil)`; anything else (`262k`, `262,144`, `1.5`, `-5`, too large) → a `FieldError` for `FieldContextWindow` saying `context window must be a whole number of tokens from 1; 0 clears it`.
- Produces: `mfContext` between `mfLocation` and `mfInput`, label `Context`, field name `modeladmin.FieldContextWindow`; `modelForm.native bool` (set when editing a row whose model is native).

- [ ] **Step 1: Write the failing tests.**
  - `TestParseContextWindow` (table): the cases above, asserting the `FieldError`'s field name for each refusal.
  - In `models_form_test.go`, modelled on the file's existing edit-form tests and the `TestAliasFormWindowField` helpers:
    - `TestModelFormContextEmptyWhenNoneStated`: edit of a row with no `context_window` opens with Context empty; with `context_window = 131072` it opens `131072`.
    - `TestModelFormContextSetClearAndZero`: typing `200000` and saving writes `context_window = 200000` (registry text) and the list then shows `200k`; clearing the field writes no key and the list shows `262k*`; typing `0` also removes the key; typing `262144` writes it and the list shows `262k` with no `*`.
    - `TestModelFormContextRefusals`: `262k`, `262,144`, `1.5`, `-5` each refuse the save, leave the registry unchanged, and put the cursor on Context (assert the error text and `f.cursor == mfContext`).
    - `TestModelFormUntouchedContextIsNotSent`: edit a row whose `context_window` is malformed (negative or non-number in the registry text; see how `config.MalformedContextTokens` rows are built in the config tests) and change only Family: the saved registry row's `context_window` text is byte-identical to before.
    - `TestModelFormNativeContextIsReadOnly`: editing a native row shows `(its agent's own)` for Context, the cursor never lands on it, and a save sends no context.
    - `TestModelFormAddWithContext`: the add form with Context `100000` writes `context_window = 100000` on the new row; with Context empty it writes no key.
- [ ] **Step 2: Run** `cd wt && go test ./internal/modeladmin ./internal/modeleditor -run 'TestParseContextWindow|TestModelForm'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
  - `ParseContextWindow` beside `ParsePrice`; reuse `fieldErr` and the alias path's sentence (`AliasSetWindowFix` is the tab-specific tail; use the plain sentence here).
  - The form: add `mfContext` to the constants (before `mfInput`), `"Context"` to `modelFormLabels` and `modeladmin.FieldContextWindow` to `modelFormFields` at the same index. `openModelForm`: for an edit, `values[mfContext]` is the model's own `context_window` as decimal text when positive, else empty; set `f.native = mdl.Native`; give the field the placeholder `tokens (default 262k)` (`windows.Short(windows.DefaultFloor)`; `NewTextInput` takes it as its second argument). `editable`: `mfContext` is not editable when `f.native`. `modelFormView`: a native form's Context value is the text `(its agent's own)`.
  - `saveModelFormCmd`: build `Fields.ContextWindow *int` from `given(mfContext)`: nil when the field is untouched (edit) or empty (add); otherwise `ParseContextWindow`, with its error returned as `modelSavedMsg{err: err}` from the command (before any registry or ollama call, as `CheckAdd`'s refusal is); an edit that empties a field that had a value sends `0`.
  - Update the `formProviders` comment: the form now has a Context field, but `claude-subscription` stays out because its model needs a window and an empty field means none.
- [ ] **Step 4: Run** `go test ./internal/modeladmin ./internal/modeleditor`. Expected: PASS. Check 80x24 and 40x24 layouts: `TestModelFormFits…`-style existing tests count `mfCount`; fix expectations the extra row moved.
- [ ] **Step 5: Commit** `feat(wt-model): a Context field on the model form`.

---

### Task 5: The alias form says the window it derives

**Files:**
- Modify: `wt/internal/modeleditor/aliases_form.go` (`openAliasForm`, line ~66)
- Test: `wt/internal/modeleditor/aliases_tab_test.go` (next to `TestAliasFormWindowField`, line ~724)

**Interfaces:**
- Consumes: `modeladmin.AliasView.Context`, `.ContextSource` (already on the view `v` the form opens from) and `modeladmin.WindowCell` (Task 2).

- [ ] **Step 1: Write the failing test** `TestAliasFormWindowPlaceholderShowsTheDerivedWindow`: editing an alias with no override whose targets derive 131072 (the `alias/pair` row of `aliasTabRegistry`), the Window input's placeholder is `derived 131k (tokens to override)`; one that derives the default shows `derived 262k* (tokens to override)`; an alias that holds an override keeps the existing `tokens (empty or 0 clears)`; a new alias keeps `tokens (empty: no override)`. Read the placeholder from `f.text[afWindow].Placeholder`.
- [ ] **Step 2: Run** `go test ./internal/modeleditor -run TestAliasFormWindowPlaceholder`. Expected: FAIL.
- [ ] **Step 3: Implement** in `openAliasForm`: when `v != nil`, the alias has no override (`!f.hadWindow`) and `v.Context > 0`, `placeholder = "derived " + modeladmin.WindowCell(v.Context, v.ContextSource) + " (tokens to override)"`. The help line under the field (`windowHelp`) is unchanged.
- [ ] **Step 4: Run** `go test ./internal/modeleditor`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(wt-model): the alias form shows the derived window`.

---

### Task 6: Docs and changelog

**Files:**
- Modify: `wt/docs/wt-model.md` ("The Models tab" ~line 995, "The Aliases tab" ~1120, the model-form description, the `claude-subscription` bullet at ~290)
- Modify: `wt/CHANGELOG.md` (Unreleased, `### Added` / `### Changed`; create `### Added` if the section has none)
- Modify: `wt/cmd/wt-model/CLAUDE.md` (the first paragraph: `wt-model model` is also `wt-model config`)
- Check: `grep -rn "SIZE\|context-window field\|TARGETS, CONTEXT" docs/guides wt/docs`

- [ ] **Step 1:** Models tab: columns are `FAMILY, MODEL, CONTEXT, LOC, STATUS, RUNNING, SIZE`; narrow terminals give up SIZE, then LOC, then FAMILY, never MODEL, CONTEXT, STATUS or RUNNING; CONTEXT is `262k` for a stated window, `262k*` for the default, `-` for a native model. Describe the form's Context field (empty means the default; `0` or clearing removes the key; native read-only).
- [ ] **Step 2:** Aliases tab: the table is `ALIAS, CONTEXT, TARGETS, ROUTED, SESSIONS`; a narrow terminal still gives up SESSIONS then ROUTED, never ALIAS, CONTEXT or TARGETS; cells are abbreviated, sentences exact; the form's Window placeholder names the derived window.
- [ ] **Step 3:** The `claude-subscription` bullet: it stays out of the form, now because an empty Context field means no window and the model needs one.
- [ ] **Step 4:** CHANGELOG entries: Added `wt-model config` (alias of `wt-model model`); Changed the two tabs' CONTEXT columns and the Context field, abbreviated cells in both tabs (`wt-model alias list` and the dry run keep exact numbers), and that claude and pi already apply the registry window when a session starts (codex, opencode and copilot do not yet). No `close #N` wording.
- [ ] **Step 5:** Run `cd wt && go test ./internal/modeleditor ./cmd/wt-model` and `bin/check-links` from the worktree root, then commit `docs: wt-model config and the context columns`.

---

### Task 7: Gate and screens

- [ ] **Step 1:** From the worktree root run `make pre-pr` with `run_in_background` (about 5 minutes); read the log's final exit line. Expected: exit 0. A red limited to `internal/modelclient` timing tests is load: rerun idle (see memory `pre-pr-modelclient-timing-flakes`); never push on red.
- [ ] **Step 2:** Build the branch's binary into a scratch dir (`D=$(mktemp -d)`; `go build -o "$D/wt-model" ./cmd/wt-model` from `wt/`) and run it with every path redirected as `wt/CLAUDE.md` shows (`WT_REGISTRY`, `WT_LITELLM_CONFIG`, `WT_LITELLM_RESTART_CMD=true`, a scratch `HOME`) over a registry with a stated-window model, an unstated one, a native row and an alias. Through the pty driver (memory `tui-screens-via-pty`) capture `wt-model config` at 80x24 and 40x24: Models tab, a model's form, Aliases tab, an alias's form. Check CONTEXT sits where Task 2 and 3 say, abbreviated, nothing wraps, and the form fits.
- [ ] **Step 3:** Report the gate exit and the four screens to the user; do not push or open a PR until they say so.

---

## Self-review

- **Spec coverage:** alias → Task 1; Aliases CONTEXT second and abbreviated → Task 3; Models CONTEXT column, native `-`, default `262k*` → Task 2; model Context field (empty default, clear/zero, native read-only) → Task 4; alias placeholder → Task 5; docs/CHANGELOG → Task 6; verification section → Task 7. Non-goals (other agents, profiles, `claude-subscription`) appear only as constraints.
- **Call made while planning (differs from the spec's words):** a native model's Context field is shown read-only as `(its agent's own)` instead of being left out of the form, because hiding one field would change `formWindow`'s field count for a single case.
- **Calls added:** the field's placeholder reads `tokens (default 262k)`; the alias placeholder reads `derived 131k (tokens to override)`; `wt-model alias list` and the dry run keep exact numbers (only the two tabs abbreviate).
