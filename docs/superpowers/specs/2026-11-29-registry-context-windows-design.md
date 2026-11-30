# Registry-only context windows (stage 2) — design

Date: 2026-11-29. Status: approved by the owner 2026-11-29; implemented. Size: a small change (one PR plus a one-time registry import that runs before it). Part of the three-stage design in `2026-11-29-scoring-file-and-identity-catalog-design.md` (section 7); stage 1 (the identity catalog) is merged.

## Intent

Today a cloud model's served context window can come from two places: the registry's `context_window`, or, when that is absent, the `tiers.toml` entry's `context` (only when its `context_basis` is `host`; `windows.Model`, `wt/internal/windows/windows.go`). Stage 3 replaces `tiers.toml` with a provider-neutral scoring file that carries no served windows, so the second source must go first. This stage makes the registry the **only** source of a model's window, without changing any window anyone sees today.

## Decisions made with the owner

- Scope **A: decouple and import only**. No window fill in cloud-sync, no ollama daemon read, no new listing key. (Recon showed both are feasible: OpenRouter's list carries `context_length`, and the ollama daemon's `/api/show` returns an exact `*.context_length` for every ollama cloud row. They are a follow-up, below.)
- **Import today's `tiers.toml` host windows verbatim** into the registry, so stage 2 is a pure refactor with no visible behavior change. Accuracy corrections are a separate, reviewed change.
- `wt profile slots candidates` keeps reading `tiers.toml` `context` until stage 3.
- Single machine: the registry and `tiers.toml` live on this model-server host; breaking changes are fine if this machine stays consistent (the owner's standing decision).

## Goals, non-goals, anti-goals

Goals
1. `windows.Model` and `windows.Alias` read the registry only; `internal/windows` stops importing `internal/tiers`.
2. After the change, every row's window (CTX column, claude and pi window, alias minimum) is exactly what it was before it.
3. No window is lost during the cutover.

Non-goals
- Any automatic window source (cloud-sync, ollama daemon, models.dev). Correcting the values that look wrong. A window listing key in `wt-model model list --json`. Changing the alias shrink guard. Touching modeltiers or `tiers.toml`'s content.

Anti-goals (a failure even if it works)
- A model ceiling (`context_basis = largest_row`) written as a served window (bug #470).
- A local model gaining a window from a same-identity cloud row.
- Any alias or the `claude-fallback` slot profile silently losing its window at cutover.

## Constraints from the recon

- Only 4 registry rows carry a window today (the claude-subscription rows, 1,000,000). **44 cloud rows (22 ollama, 22 openrouter) get theirs only through `tiers.toml`** (host basis). 8 cloud rows have none and stay unknown (`gemma4:cloud` is `largest_row`; `clef:cloud`, `nex-n2.5-pro:free`, the OpenRouter flint `:free` row and the four native rows have no usable entry). All 18 local rows have none and must stay so. All 6 aliases and the `claude-fallback` profile have a known window today and would drop to unknown without the import.
- `windows.Model` already prefers a registry window, and `wt-model model edit --context-window N` exists in the **installed** binary, so the import can run before the new build serves and changes nothing visible until it does.
- Registry windows are per row (host-specific): four identities have different ollama and OpenRouter windows. Never derive one from an identity.
- A window-only registry change needs no route sync; `wt-model model edit` runs one anyway, which is a no-op when the routes are settled.
- Sessions read windows from the wire only (`catalog.ToModel`), so no session-side code changes. The wire contract is unchanged (no `SchemaVersion` bump).
- `wt-model model edit --context-window 0` unsets the key; a malformed registry value reads as unknown (today it silently falls through to `tiers.toml`; after this change it reads unknown, and `wt-model model list --json` already names it in `malformed`).
- Depcheck: `windows` and `tiers` are both in `otherPackages`; dropping the import changes no classification.

## Approaches considered

- **A. Decouple and import only (chosen).** Smallest, a pure refactor, easy to review. Cost: each new OpenRouter or ollama cloud row has no window until set by hand with `wt-model model edit --context-window N`, and every alias or slot profile containing it is withheld (window unknown) until then. The existing launch-time note names the fix.
- **B. A plus an OpenRouter fill in cloud-sync** (fill only when the key is absent). One extra parse of data cloud-sync already fetches, but it needs a choice between OpenRouter's two fields (they disagree for `qwen3.8-27b` and `minimax-m3`), plan-text, test, doc and skill changes.
- **C. B plus an ollama daemon read** (`model add` and cloud-sync). More robust for ollama rows, but a new seam, a signed-in daemon, and bounds checks on fetched values.
B and C are a follow-up stage, one PR per source (OpenRouter first).

## Design

### Step 1: the one-time import (before any build)

Run with the installed binary, on the model-server host. A throwaway script (python3 -I over `wt-model model edit`; not committed, single machine), whose method is part of this design:

1. Compute the import set with `windows.Model`'s own rule, read from the live files: for every registry row whose location resolves to **cloud**, has **no** registry `context_window`, and whose `tiers.toml` entry for exactly `(provider_id, model_name)` has `context_basis == "host"` and a positive `context`: that `context` is the value to write. Rows with `largest_row`, no entry, or no context are skipped. Expect 44 rows (22 ollama, 22 openrouter) on today's data.
2. Before writing, record the **before snapshot**: every row's `context` from `wt model list --server --json` (the catalog as sessions see it) plus each alias's window.
3. Print the plan (provider/model -> window); require the owner to read it, then write with `wt-model model edit <id> --context-window N` per row (each write is a locked, validated registry write). Check once that the first write's route sync restarts nothing (`wt-model litellm list` STORE column `db` means no restart); stop if it restarts the proxy per row.
4. After writing, capture the **after snapshot** and require it byte-identical to the before snapshot (values, and the set of rows with a window). Also confirm the 8 skipped rows and all local rows are still unknown.
5. Idempotent: rerunning finds nothing to write (every row now has a registry window). A partial run is safe and resumable.

### Step 2: the code change (one PR, after the import is verified)

- `windows.Model(cfg, m)` and `windows.Alias(cfg, a)` lose the `tiers.Index` parameter and read `config.Model.ContextWindow` only (`> 0` is a window; absent, 0 and malformed are unknown). The package imports only `config`. Package and function docs updated.
- Delete the tiers plumbing that only existed for windows: the five call sites (`modelserver/catalog.go` `wireRow`, `modelserver/catalog_alias.go`, `modeladmin/alias.go` `AliasViews` and `AliasWindowChange` twice), the `ix` parameter of `aliasRows`, `AliasViews`, `AliasWindowChange` and `aliasShrinkGuard`, the `host.tiersIndex` seam (`cmd/wt-model/seams.go`, `testHost`), `modeleditor.AliasDeps.Index`, the Aliases tab's `ix`, and the now-unused `tiers` imports. `BuildCatalog` and `wireRow` **keep** their tiers index: it still feeds tier, score and sources.
- `wt profile slots candidates` (`internal/candidates`) is untouched and still reads `tiers.toml` `context` (ungated); the docs say so until stage 3.
- Tests: rewrite `windows_test.go` (registry-only; a cloud row with a tiers `context` and no registry window reads 0; a malformed `-1` window reads 0, not tiers; a local row stays 0; an alias is withheld when a cloud target has no registry window; the minimum). Replace the old-rule cases in `modelserver/catalog_test.go` (`TestCatalogContextOnlyWithHostBasis`, `TestCatalogJSONMatchesFixture`'s tiers context, `TestCatalogHostContextForUnratedRow`) and `catalog_alias_test.go` (`TestLocalRowCarriesRegistryWindow`) with registry-window equivalents plus "tiers context is ignored". Signature-only edits in `modeladmin`, `modeleditor` and `cmd/wt-model` alias tests. One test documenting that the alias shrink guard does not ask when the old window is 0 (an alias holding a windowless cloud target), a limit of today's guard that stays.
- Docs, skills and comments that state the old rule (the recon lists them): `wt/CLAUDE.md` (claude context bullet), root `CLAUDE.md` (modeltiers bullet), guides 02, 04, 12, `wt/docs/wt-agents/{claude-wt,pi-wt,slot-profiles}.md`, `wt/docs/wt-model.md` and `wt-model-server.md`, `wt/docs/internals/{config-and-registry,packages}.md`, the `wt-manage-slot-profiles` skill, and the code comments in `windows.go`, `config.go`, `catalog/wire.go`, `modelserver/catalog.go`, `cmd/wt-model/seams.go`, `modeleditor/tabs.go`, `agents/claude_window.go`, `modeladmin/alias.go`. Guide 04's "known gap" is rewritten: a window is declared only when every target row has a registry window, and a new fallback target without one withholds its alias.

### Step 3: cutover and verification

Merge the PR, `make install`, restart `wt-model serve` (bootout then bootstrap), then capture the **after-deploy snapshot** and require it identical to the before snapshot. The old and new server are interchangeable for sessions (the wire is unchanged).

### Rollback

Before the PR merges, `wt-model model edit <id> --context-window 0` unsets any imported value (or restore the registry from its dated backup); the old tiers rule applies again because the old binary is still installed. After it merges, rolling back means reinstalling the previous build; the imported registry windows are harmless to it.

## Follow-ups (not in this stage, ledgered here so they are not lost)

- Stage 2b: fill windows from sources, one flow per PR: the OpenRouter flow first (decide between `context_length` and `top_provider.context_length`; fill only when the key is absent, never overwrite), then an ollama daemon read gated to cloud rows (match the key suffix `context_length`; the empty-prefix case exists).
- A reviewed accuracy pass over values that look wrong: `glm-5.2:cloud` (tiers 976,000, daemon and OpenRouter 1,048,576), `glm-5.3-flash:cloud` (1,000,000 vs 1,048,576), `qwen3.8-27b` on OpenRouter (1,024,000 vs `top_provider` 262,144), `minimax-m3` on OpenRouter (1,048,576 vs 524,288); `gemma4:cloud` (unknown today, 262,144 from the daemon) and `clef:cloud`.
- Shrink-guard coverage (it never asks when the old window is 0, and `model edit` and automatic writes bypass it) and an auditing view of registry windows.
- Stage 3 removes the last `tiers.toml` `context` reader (`candidates`).
- Done 2026-11-30: the accuracy pass over the values above and the OpenRouter field choice are in `docs/archive/2026-11-30-context-window-audit.md`; the auditing view and a recorded min and max are designed in `2026-11-30-context-window-range-design.md` (not built).

## Left to the builder

The import script's code; whether to keep a small before/after snapshot checker as a test helper; the exact wording of the doc edits.

## Calls this design makes that the owner should check

1. The import script is throwaway and uncommitted (single machine); its method is specified above, not its code.
2. The import runs before the PR merges, with the installed binary, so the cutover loses nothing.
3. Imported values are today's `tiers.toml` host windows verbatim, including the four values the recon flagged as likely wrong.
4. Unknown stays unknown for the 8 rows without a host window (including `gemma4:cloud`).
5. A new cloud row with no window withholds its aliases until a window is set by hand (documented; no new warning in this stage).
