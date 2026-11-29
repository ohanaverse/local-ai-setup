# Registry-only Context Windows (Stage 2) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. **Part A and Part C are operational runbooks for the controller with the owner, not subagent tasks; Tasks 1-3 are the code and docs.**

**Goal:** Make the registry's `context_window` the only source of a model's served window, so `internal/windows` stops reading `tiers.toml`, with no window changing for anyone.

**Architecture:** First a one-time import copies today's host-basis `tiers.toml` windows into the registry with the installed binary (nothing visible changes: the registry already wins). Then one PR makes `windows.Model`/`Alias` registry-only (behavior change, tested) and deletes the now-dead tiers plumbing (mechanical), then updates docs. Cutover is `make install` plus a serve restart, verified against a before-snapshot.

**Tech Stack:** Go 1.26 (module `wt/`), python3 -I for the throwaway import script.

**Spec:** `docs/superpowers/specs/2026-11-29-registry-context-windows-design.md` (and section 7 of `2026-11-29-scoring-file-and-identity-catalog-design.md`).

## Global Constraints

- After the cutover every row's window (model rows and alias rows) equals its window before Part A; stage 2 is a pure refactor.
- A window is the registry `config.Model.ContextWindow` only: `> 0` is a window; absent, 0 and malformed (`config.MalformedContextTokens`, -1) are unknown. Never from `tiers.toml`, never from an identity, never from a `context_basis = "largest_row"` value (bug #470).
- A local model gets a window only from its own registry value. `internal/windows` imports only `internal/config`.
- `BuildCatalog` and `wireRow` keep their `tiers.Index`: it still feeds tier, score and sources. `internal/candidates` still reads `tiers.toml` `context` (untouched; the docs say so until stage 3). The wire contract is unchanged (no `modelapi.SchemaVersion` bump); `cmd/wt-session` and session libraries change nothing.
- Registry writes only through `wt-model model edit`. The import script is throwaway and not committed; the import runs before the PR merges, on this machine only.
- Seams are per-call `host` fields, never package vars; every `Test*` has a top-level `//` comment saying what and why; tests stay off the real machine.
- Docs: write `/Users/user_name` for home paths; guides embed no live model state; every doc, skill and comment that states the old rule changes with the behavior (CLAUDE.md rule).
- Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`. The gate is `make pre-pr` (CI is off), run as one `run_in_background` command `bash -c 'make pre-pr > LOG 2>&1; echo GATE_EXIT=$? >> LOG'`; never push on red; PR bodies say `Refs #N`, never a closing keyword.

## Review Focus

Inputs the spec implies but a happy-path test would not hit:

1. A cloud row with a host-basis `tiers.toml` window and no registry window reads unknown on the wire, and so does its alias (Task 1).
2. A malformed registry window (-1) on a cloud row reads unknown, not the `tiers.toml` value it silently fell through to before (Task 1).
3. A registry window on a row whose provider does not resolve a location still counts (the registry always won), and a local row never gains a window from a same-name cloud entry (Task 1).
4. The alias shrink guard does not ask when the old alias window is 0 (an alias holding a windowless cloud target): documented limit, pinned so a future change is deliberate (Task 1).
5. The import is idempotent and resumable, skips `largest_row` and entry-less rows, and writes nothing for local rows (Part A).

## File Structure

| File | Responsibility |
|---|---|
| `wt/internal/windows/windows.go` | `Model`, `Alias` (registry-only), `Short`, `Min` |
| `wt/internal/modelserver/{catalog,catalog_alias}.go` | wire rows and alias rows; `aliasRows` loses `ix` |
| `wt/internal/modeladmin/alias.go` | `AliasViews`, `AliasWindowChange` lose `ix` |
| `wt/cmd/wt-model/{alias,seams,model_tui}.go` | alias commands; the `tiersIndex` seam is deleted |
| `wt/internal/modeleditor/{tabs,aliases_tab,aliases_form}.go` | `AliasDeps.Index` and the tab's `ix` are deleted |
| docs, skill, comments | listed in Task 3 |

---

## Part A: the one-time import (controller with the owner; before Task 1)

Scratch directory: `S=<session scratchpad>/stage2-import` (create it). Run from the repo root on the model-server host with the INSTALLED binaries.

- [ ] **A1: Before snapshot.** `wt model list --server --json > $S/before-catalog.json`; `wt-model alias list --json > $S/before-aliases.json`; `wt-model model list --json > $S/registry-rows.json`; `launchctl list | grep litellm` (note the proxy pid). Reduce the first two with `python3 -I` to `{id: context-or-null}` maps (catalog rows are `rows[]` with `id` and optional `context`, alias rows included; alias list is `aliases[]` with `id` and `context`).
- [ ] **A2: Compute the import set** with a throwaway `$S/import_plan.py` (`python3 -I`). Rule, copied from `windows.Model` as it stands: for every registered row of `registry-rows.json` whose `location` is `cloud`, with **no** `context_window > 0` in the registry (read `registry.toml` at the path in the JSON's `registry` key with `tomllib`, match rows by `id`), find the `tiers.toml` `[[models]]` entry (path: `MODELTIERS_OUT`, else `~/.config/local-ai/tiers.toml`) whose `provider_id` and `model_name` equal the row's exactly; include the row only if that entry's `context_basis == "host"` and `context` is a positive integer; the value to write is that `context`. Print `$S/plan.json` (`id`, `provider_id`, `model_name`, `window`) and a skipped list with the reason of each skipped cloud row. Expected today: 44 rows (22 ollama, 22 openrouter) and 8 skipped. **Stop and report if the counts differ.**
- [ ] **A3: Owner go-ahead.** Show the owner the plan table and the skipped list; wait for a yes. (Stop condition: a write to the live registry.)
- [ ] **A4: First write as a probe.** Run `wt-model model edit <first id> --context-window <N>`; then `wt-model litellm list` (the STORE column must read `db` for routes) and `launchctl list | grep litellm`: the proxy pid must be unchanged. If the proxy restarted, stop and tell the owner before the other 43 writes.
- [ ] **A5: The rest.** Loop the remaining plan rows with `wt-model model edit <id> --context-window <N>`, logging each id and exit code to `$S/apply.log`; stop on the first non-zero exit.
- [ ] **A6: After snapshot and comparison.** Capture the same three files as `after-*`; require the reduced `{id: context}` maps of the catalog and the alias list to be identical to the before maps (same ids, same values, same set of rows with no window), and every local row and the 8 skipped rows still without a window. A difference stops the plan.
- [ ] **A7: Idempotence.** Rerun `import_plan.py`: the plan must be empty.

Rollback: for each row of the archived `~/tmp/stage2-context-import/plan-record.json` (plan.json was overwritten by the idempotence rerun), `wt-model model edit <id> --context-window 0` restores the old state (the installed binary reads `tiers.toml` again).

---

### Task 1: Registry-only windows (behavior) and its tests

**Files:**
- Modify: `wt/internal/windows/windows.go`, `wt/internal/windows/windows_test.go`, `wt/internal/modelserver/catalog_test.go`, `wt/internal/modelserver/catalog_alias_test.go`, `wt/internal/modeladmin/alias_test.go`
- No signature changes in this task (the `ix tiers.Index` parameters stay, unused; Task 2 deletes them), so every package keeps compiling.

**Interfaces:**
- Consumes: `config.Model.ContextWindow`, `config.MalformedContextTokens`, `cfg.AliasTargets`, `config.IndexModelByID`, `cfg.CheckModelRow` (all exist).
- Produces: `windows.Model(cfg *config.Config, m config.Model, _ tiers.Index) int` returning `int(m.ContextWindow)` when `> 0`, else 0 (no location lookup, no tiers); `windows.Alias(cfg, a, _ tiers.Index) (int, string)` unchanged in rule (minimum over targets, 0 and the first unknown target when any is unknown) but through the new `Model`.

- [ ] **Step 1: Write the failing tests**

  In `windows_test.go` replace the old-rule tests (keep `tiersIndex`, which the tests now use to prove tiers is ignored; keep `TestShort`, `TestMin`):
  - `TestRegistryWindowIsTheOnlySource`: a cloud model with a host-basis tiers entry of 200000 and no registry window → `Model == 0`; with `ContextWindow: 64000` and the same tiers entry → 64000.
  - `TestRegistryWindowCountsWhateverTheLocation`: a model whose provider does not resolve a location (`ProviderID: "nope"`) with `ContextWindow: 5000` → 5000; a local model with `ContextWindow: 32768` → 32768 and without one → 0 even when a same-name tiers entry has a host window of 131072.
  - `TestMalformedRegistryWindowReadsUnknown`: a cloud model with `ContextWindow: config.MalformedContextTokens` and a host-basis tiers entry of 200000 → 0.
  - `TestAliasWindowWithheldWhenACloudTargetHasNoRegistryWindow`: an alias over `openrouter/a` (registry 200000) and `openrouter/t` (registry none, tiers host window 100000) → `(0, "openrouter/t")`; give `t` a registry window of 100000 → `(100000, "openrouter/t")`.
  - Keep `TestAliasWindowIsTheMinimum` and the withheld-target test, adapting `aliasCfg` so `openrouter/t` has no registry window.
  - Delete `TestCloudWindowFromTiersWhenLocationIsInherited`.

  In `modelserver/catalog_test.go`: replace `TestCatalogContextOnlyWithHostBasis` with `TestCatalogContextIsTheRegistryWindowOnly` (a cloud row with a host-basis tiers entry and no registry window has no `context` on the wire; with a registry window it carries it; a `largest_row` tiers entry changes nothing); move `TestCatalogJSONMatchesFixture`'s window from the tiers entry (`context = 200000`, `context_basis = host`, ~line 253) to the row's `ContextWindow` while the tiers entry keeps its tier keys; delete `TestCatalogHostContextForUnratedRow` (its premise, a tiers window on an unrated row, is gone) after checking that nothing else it asserts is unique. In `catalog_alias_test.go`: `TestLocalRowCarriesRegistryWindow` expects `openrouter/c` to be 0 (its tiers entry no longer supplies 100000) or give it a registry value; add `TestAliasRowContextIsWithheldWhenACloudTargetHasNoRegistryWindow`.

  In `modeladmin/alias_test.go` add `TestShrinkGuardIsSilentWhenTheOldWindowIsZero`: an alias whose existing target has no registry window (old window 0) set to a new target with a window → `AliasWindowChange(...).Shrinks == false` (comment: the documented limit of today's guard).

- [ ] **Step 2: Run to verify failure**

  Run: `cd wt && go test ./internal/windows ./internal/modelserver ./internal/modeladmin`
  Expected: FAIL on the new assertions (tiers windows still returned).

- [ ] **Step 3: Implement** `Model` and `Alias` in `windows.go` as the Interfaces block says; rewrite the package and function doc comments (registry only; why `largest_row` never mattered again). Do not touch signatures.

- [ ] **Step 4: Run to verify pass**

  Run: `cd wt && go build ./... && go test ./internal/windows ./internal/modelserver ./internal/modeladmin ./internal/modeleditor ./cmd/wt-model ./internal/agents ./internal/catalog`
  Expected: PASS (the agents and catalog packages read windows from the wire/HostContext and must stay green).

- [ ] **Step 5: Commit** — `git add wt/internal && git commit -m "feat(wt): context windows come from the registry only (stage 2)"`

---

### Task 2: Delete the dead tiers plumbing (mechanical)

**Files:**
- Modify: `wt/internal/windows/windows.go`, `wt/internal/modelserver/catalog.go`, `wt/internal/modelserver/catalog_alias.go`, `wt/internal/modeladmin/alias.go`, `wt/cmd/wt-model/{alias,seams,model_tui}.go`, `wt/internal/modeleditor/{tabs,aliases_tab,aliases_form}.go`, and every test file that passes a `tiers.Index` for windows (`cmd/wt-model/{helpers_test,alias_test,model_tui_test}.go`, `internal/modeladmin/alias_test.go`, `internal/modeleditor/aliases_tab_test.go`, `internal/windows/windows_test.go`, the modelserver tests from Task 1)

**Interfaces:**
- Consumes: Task 1's behavior.
- Produces: `windows.Model(m config.Model) int`; `windows.Alias(cfg *config.Config, a config.Alias) (min int, limiting string)`; `modeladmin.AliasViews(cfg *config.Config) []AliasView`; `modeladmin.AliasWindowChange(cfg *config.Config, req AliasRequest) WindowChange`; `aliasShrinkGuard(req modeladmin.AliasRequest, acceptSmaller, approvedShrink bool, approvedOld, approvedNew int) func(*config.Config) error`; `aliasRows(cfg, models, sessions, routed, orderBase)` without `ix`. `BuildCatalog`, `buildRows` and `wireRow` keep their `tiers.Index` (tier, score, sources).

- [ ] **Step 1: Make the compile break the checklist.** Change the two `windows` signatures first; `go build ./...` then lists every call site: the five calls (`catalog.go` `wireRow`, `catalog_alias.go`, `modeladmin/alias.go` three times) and their parameter chains.

- [ ] **Step 2: Delete, following the compiler.**
  - `modelserver`: drop `ix` from `aliasRows` and its call in `buildRows`; `catalog.go` keeps `ix` for `wireRow`'s tier lookup.
  - `modeladmin`: drop `ix` from `AliasViews` and `AliasWindowChange`; remove the `tiers` import.
  - `cmd/wt-model`: delete the `host.tiersIndex` seam (`seams.go` field, default `tiers.Load`, its comment, and the `tiers` import if unused), its `testHost()` stub, the `ix := h.tiersIndex()` locals in `alias.go`, and the `ix` parameter of `aliasShrinkGuard`; delete `model_tui.go`'s `Index:` closure and its comment.
  - `modeleditor`: delete `AliasDeps.Index`, its default in `withDefaults`, the Aliases tab's `ix` fields and `aliasesLoadedMsg.ix`, and the `ix` argument at `aliases_form.go`.
  - Tests: pass nothing where they passed `tiers.Index{}`; delete `model_tui_test.go`'s assertion that `d.Index()` is non-nil.

- [ ] **Step 3: Verify**

  Run: `cd wt && go build ./... && go vet ./... && gofmt -l . && go test ./internal/windows ./internal/modelserver ./internal/modeladmin ./internal/modeleditor ./cmd/wt-model ./internal/depcheck`
  Expected: build and vet clean, gofmt prints nothing, tests PASS. Then `grep -rn "tiersIndex\|Index func() tiers.Index" wt` prints nothing and `go list -deps ./internal/windows | grep internal/tiers` prints nothing.

- [ ] **Step 4: Commit** — `git add wt && git commit -m "refactor(wt): remove the tiers plumbing windows no longer needs"`

---

### Task 3: Docs, skill and comments; the gate

**Files:**
- Modify (each states the old rule today; change it to "the registry's context_window, the only source"; keep `candidates` and `tiers.toml`'s own `context` described as stage-3 leftovers): `wt/CLAUDE.md` (the claude context-window bullet), `CLAUDE.md` (the modeltiers Architecture bullet: wt no longer reads a model's `context` for launches), `docs/guides/02-providers-and-models.md` (~line 71), `docs/guides/04-litellm-config.md` (~line 385, the "known gap" paragraph: a window is declared only when every target row has a registry window, and a fallback target added without one withholds its alias), `docs/guides/12-model-tiers.md` (~line 636), `wt/docs/wt-agents/{claude-wt,pi-wt,slot-profiles}.md`, `wt/docs/wt-model.md` (~363-373 and ~660-665), `wt/docs/wt-model-server.md` (~831, ~869), `wt/docs/internals/{config-and-registry,packages}.md` (packages: the `windows` row now imports only `config`; the `tiers` row's claudeWindow remark), `.claude/skills/wt-manage-slot-profiles/SKILL.md` (~line 91), the earlier design doc's line saying pickers read the file "for windows", and the code comments in `windows.go`, `config.go` (the `ContextWindow`/`HostContext` docs), `catalog/wire.go`, `modelserver/catalog.go`, `agents/claude_window.go`, `modeladmin/alias.go`, plus the test names/comments that say "tiers window" (`TestClaudeBuildDeclaresTheTiersWindow` in `internal/agents`, `testmain_test.go`, `gateway_test.go`): rename only, behavior unchanged.

- [ ] **Step 1: Edit** the files above. Find stragglers with `grep -rn "tiers" wt/docs docs/guides .claude/skills wt/CLAUDE.md CLAUDE.md | grep -i "window\|context"` and `grep -rn "largest_row\|context_basis" wt docs --include='*.md'`; each remaining hit is either a deliberate stage-3 leftover (candidates, modeltiers writing the keys, the sample file) or fixed.
- [ ] **Step 2: Check** — `make lint` (expect `ALL LINKS OK`) and `make -C modeltiers test` (guides 00 and 12 are pinned word for word; expect all passed).
- [ ] **Step 3: Commit** — `git add -A docs wt CLAUDE.md .claude && git commit -m "docs: windows come from the registry only"`
- [ ] **Step 4: Gate** — run `make pre-pr` as the single background command from Global Constraints; read `GATE_EXIT` from the log (expect `GATE_EXIT=0`; a red limited to `internal/modelclient` timing tests is load: rerun once idle). Do not push.

---

## Part C: cutover and verification (controller, after the PR merges)

- [ ] **C0:** On any other host that serves a registry, run the import (Part A) before its `make install` and before stage 3, since stage 3 removes the `tiers.toml` data it reads.
- [ ] **C1:** From the primary checkout on `main` at the merge commit: `make install`, then restart serve (`launchctl bootout gui/$(id -u)/local.wt-model.serve`, then `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/local.wt-model.serve.plist`).
- [ ] **C2:** Capture the after-deploy snapshot as in A1 and require the reduced `{id: context}` maps identical to the before snapshot of Part A; compare with `MODELTIERS_OUT` unset as well (what serve reads).
- [ ] **C3:** Note for the owner: a new cloud row now has no window until `wt-model model edit --context-window N`; the launch-time `wt: note:` names the command. The follow-ups (OpenRouter and ollama fills, the accuracy pass on `glm-5.2`, `glm-5.3-flash`, `qwen3.8-27b` and `minimax-m3`, shrink-guard coverage) are in the design doc.
