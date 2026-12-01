# Every row has a context window: defaults, overrides and the picker

Date: 2026-11-30. Status: proposed, for the owner's review; nothing is built. Companion to `2026-11-30-context-window-range-design.md` (which records each cloud row's observed minimum and maximum and derives a served window from them) and to the audit in `docs/archive/2026-11-30-context-window-audit.md`.

## Intent

Today a window is optional and sometimes absent. 13 of 70 catalog rows have none: nine local models, plus `claude/native`, `claude/opusplan`, `copilot/native` and `agy/native`. An alias is withheld (no window at all) while any target lacks one, and a slot profile's picker cell reads `-` while any slot model lacks one. The owner's rule:

1. Every model, alias and slot profile has a context window.
2. Each defaults to the minimum of the model windows involved.
3. Any row's window can be overridden.
4. The model selector shows each row's window.

## The chain

One rule for every kind of row: an **override** if the row has one, else a **derived** value, else the **default**. The picker and the launch code read the same answer.

| Row | Override (stated by the owner) | Derived | Default |
|---|---|---|---|
| Model | `context_window` (exists) | none | 262,144 (`windows.DefaultFloor`) |
| Alias | `context_window` (new optional key) | the smallest effective window over all targets | none needed: its targets always have one |
| Slot profile | `context` (exists, #689) | the smallest effective window over its slot models | none needed |

- The default is the same 262,144 floor the range design uses, and pi's existing unknown-window value (`piDefaultWindow`). It is a constant; no config key.
- The range design's `context_window_min/max` stay evidence. A served window the audit rule produces is written into `context_window`, so it is an override in this chain.
- Native rows (`claude/native`, `claude/opusplan`, `copilot/native`, `agy/native`) stay without a wt window: the agent supplies its own, wt neither declares nor knows it, and showing 262,144 there would be false. They display `-` and the mode line says the agent sets it. The claude-subscription rows already carry a window.
- A default never comes from another row (stage 2's anti-goal stands: a local model does not borrow a cloud row's window).

## Provenance

A default and a stated value read the same number but mean different things, so every effective window carries where it came from: `set` (a model's `context_window`, an alias's or profile's override), `derived` (the minimum over members), or `default`. It is an additive key `context_source` next to `context` on catalog rows and profile rows (`internal/modelapi`, `internal/catalog`), carried in the fixture `docs/contracts/model-api.sample.json`. No `SchemaVersion` bump: an older client ignores a key it does not know. `windows.Model` becomes `windows.Effective(m) (tokens int, source Source)`; the old "0 means unknown" survives only for native rows.

*Amendment (2026-11-30, PR 1, as built):* `windows.Model` is not replaced. It stays "the stated window, or 0" because `internal/candidates` needs the stated value (a default is not a candidate's window). The chain is `windows.Effective` (a model: set, else default) and `windows.Alias` (an alias: its own override, else derived over the targets), both returning a `Window{Tokens, Source}`; a native row with no `context_window` is not given a default and carries no `context`.

An alias or profile whose minimum is set by a default member says so in its source (`derived` from a `default` member reads as `default`), so a row is never shown as stated when any part of it is assumed.

## What changes in behavior

- **Aliases are never withheld.** `windows.Alias`'s "any unknown target withholds the window" rule goes (the targets always have one); its `limiting` target still names the member that sets the minimum.
- **A launch of a model with no stated window now declares 262,144.** Today Claude Code assumes 200K for such a model; after this change `CLAUDE_CODE_MAX_CONTEXT_TOKENS` is 262,144. For a local model served below that, Claude compacts later than it should. The owner chose this default knowing so. To keep the nudge, the existing launch note (`agents.WindowNote`, `SlotWindowNote`) stays for a `default` row, reworded from "no window" to "using the default 262,144; set the real one with `wt-model model edit <id> --context-window N`". A `set` or `derived` row prints nothing, as now.
- **`claudeSlotWindow`** keeps its rules (a profile's own `context` wins, then the smallest over slots) and no longer skips a slot for having no window; only native slots are skipped.
- **pi's `models.json`** already uses 262,144 for an unknown window, so its entries do not move.
- **`wt-model model edit --context-window 0`** still clears the key; the row then reads `default`.
- **The alias shrink guard** compares effective windows, so a row falling from a stated window to the default is now seen where before the old window of an unknown alias read 0 and never asked.

## Alias override

`[[aliases]]` accepts one more optional key, `context_window` (whole tokens, positive; `ContextTokens`, so a malformed value reads as absent and `Malformed()` names it).

- **Writers.** `wt-model alias set <alias/name> --context-window N` (0 clears; with no `--target` the stored targets are kept, and with `--target ID...` they are restated), the `[[aliases]]` file `alias apply` reads and `alias list --toml` prints, and a field on the Aliases tab. `docs/contracts/alias-apply.sample.toml` shows it.
- **A value above the derived minimum** is allowed and prints one note naming the smallest target (`alias/x: 1,000,000 is above target ollama/... at 262,144; a session may compact too late on it`). It is an override, so it is the owner's call; nothing is refused.
- **A value below it** is a legitimate cap (compact earlier on purpose) and prints nothing.
- **Rollout order matters.** An older `wt-model` reads an alias with any key it does not know as malformed and freezes it (`wt/CLAUDE.md`, the `[[aliases]]` rule), so the key must be readable on every machine before any machine writes one. The reader ships first (PR 1) and both machines run `make install` before PR 2's writers are used; PR 2's description carries that install gate, as #766's did.

## Picker display

The model table already has a CTX column (`internal/tui/modeltable.go`, `windows.Short`: `262k`, `1M`), and a profile row already shows the smallest slot window. What is missing:

- **Every row shows a window.** After the chain above, no non-native cell is `-`.
- **A default is marked.** The cell reads `262k*` for `default` provenance and plain `262k` for `set` and `derived`. The mode line for the highlighted row spells it out: `ctx 262k (default)`, `ctx 262k (set)`, `ctx 262k (min of 6 targets, set by openrouter/z-ai--glm-5.3)`, `ctx 1M (profile override)`. `*` rather than `~`, which COST uses for a price that varies by time.
- **The profile's own `context` shows.** Today the cell ignores it ("`wt profile show` says what the session declares"); the cell now shows the same effective value `wt profile show` declares.
- **CTX is kept longer on a narrow terminal.** Today it is the fourth column given up (`colDropOrder`: 30D, 7D, 1D, CTX, COST, TIER, LOC, FAMILY). It moves to last: 30D, 7D, 1D, COST, TIER, LOC, FAMILY, CTX; MODEL, STATUS and RUNNING are still never dropped. It is checked on real screens at 80x24 and 120x30 through the pty driver, and `TestModelTableUnchangedWhenItFits` is updated for the marker.
- The standalone pickers (`wt start`, `wt smoke`) share the table, so they follow.

## Anti-goals (a failure even if it works)

- A default shown or declared as if the owner had stated it (no provenance).
- An alias or profile window above what any of its members can hold, except by an explicit override.
- A native row given a wt window.
- A machine writing an alias `context_window` before every machine can read it.
- A model's window borrowed from another row or from an observed range.

## Staging

1. **PR 1: the chain and the display.** `windows.Effective`, `DefaultFloor`, `context_source` on the wire and the fixture, alias `context_window` read (never written), the launch-note rewording, the profile cell and mode line, the CTX column's marker and drop order, docs (`wt/docs/wt-model.md`, `wt-agents/slot-profiles.md`, `claude-wt.md`, `internals/tui.md`, guide 02's window paragraph, root and `wt/CLAUDE.md`), `wt/CHANGELOG.md`. Both machines `make install` before the next PR is used.
2. **PR 2: the alias override writers.** `alias set --context-window`, `apply`, `list --toml`, the Aliases tab field, the above-minimum note, the sample file, the `wt-manage-slot-profiles` skill sentence.

The range design's PRs are independent of these two; whichever lands first defines `windows.DefaultFloor`.

## Calls this design makes that the owner should check

1. Native rows stay without a window and show `-`.
2. The 262,144 default means an unstated local model now declares 262,144 to Claude Code where it assumed 200K.
3. An alias override above its smallest target is allowed with a note, not refused.
4. `*` marks a default; `~` stays COST's.
5. CTX becomes the last column dropped, not the fourth.
6. `context_source` is additive with no schema bump.

## Left to the builder

The `Source` type's spelling, the exact mode-line wording, the Aliases tab field layout, and the cases the golden pty screens cover.
