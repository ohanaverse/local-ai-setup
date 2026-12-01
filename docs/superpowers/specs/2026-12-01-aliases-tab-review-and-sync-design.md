# Aliases tab: review targets, edit one at a time, sync from `open-*`

Date: 2026-12-01. Status: draft for approval. Refs #806 (the tab half; the CLI
verbs in that issue stay open).

## Intent

A maintenance pass over the model aliases is: review `alias/open-pro` and
`alias/open-flash`, drop or add a model, then bring the four `claude-*` aliases
in line. Each `claude-*` alias is the Claude subscription model first, then a
copy of its `open-*` list with every order shifted by one:

```
alias/open-pro      1:ollama/...  2:openrouter/...
alias/claude-opus   1:claude-opus-5-5  2:ollama/...  3:openrouter/...
```

Today that is done on the Aliases tab of `wt-model model` by retyping a whole
target list as free text, from memory, with no view of what each target is. One
typo re-points routing. The goal is to do the pass on the tab without restating
a live list: see what each target is, change one target at a time, and sync a
`claude-*` alias from an `open-*` one with a diff to approve.

Which models belong in `open-pro` (higher tier, avoid the expensive) and
`open-flash` (faster) stays the owner's judgement. Nothing here picks or
scores models.

## Goals

1. **Review.** For the selected alias, a screen of its targets showing what
   judging one needs: order, model id, tier, score and confidence, input/output
   price and how old the price is, and the target's own context window (flagged
   when below the alias's).
2. **Per-target edits** on that screen: add a target, remove one, move one to
   another order group. Each is one registry write, with no list to retype.
3. **Sync** a `claude-*` alias from an `open-*` one: keep the first (lowest
   order) group, drop the rest, append the source's targets with orders shifted
   to follow the kept group. A diff against the live list is shown first; only
   `y` writes.
4. The same checks and words as `wt-model alias set`: `CheckAlias`, the shrink
   rule and its question, the in-lock re-check, one registry write per action,
   the one route sync on quit.
5. The logic lives in `internal/modeladmin` as pure functions, so the CLI verbs
   of #806 can later wrap the same code.

## Non-goals

- The CLI verbs of #806 (`alias show`, `alias target add|rm|mv`,
  `set --from`) and their `--json` fixture. They stay open; the PR body says
  `Refs #806`, never a closing keyword.
- An alias targeting another alias, or a `claude-*` alias following `open-*`
  live. The registry rule "no alias is a target" is untouched. Sync is a copy,
  run on purpose.
- A stored pairing of `claude-*` to `open-*` (a new registry key would freeze
  older `wt-model` builds). The source is chosen at sync time.
- Any formula or suggestion for which models belong in a list.
- A speed signal. None exists in `scores.toml`; "flash is faster" stays a
  judgement.

## Anti-goals

- A sync that silently rewrites live routing: it never writes without the diff
  and a `y`.
- A review screen that blocks on, or fails because of, missing scores or an
  unreadable price: those cells show `-` and the screen still works.
- Anything the tab does that `wt-model alias set` would refuse.

## Constraints

- Host side only (`wt-model model`); `cmd/wt-session` does not link
  `modeleditor`. Mind the import ratchet (`internal/depcheck`) when
  `modeleditor` starts reading scores.
- Nothing reads a file or dials a server in `Update`: scores, prices and
  sessions are read in a `tea.Cmd`, like the tab's existing read.
- The tab must fit 40/80/120 columns by 12/24/50 rows
  (`TestAliasesTabFitsTheTerminal` is the precedent). A per-target table with
  seven columns does not fit 40 columns: it drops columns in a stated order
  (PRICED, then CONF, then IN/OUT, then WINDOW; ORD, MODEL and TIER are kept;
  the selected target's detail line always carries what a dropped column held).
- Control characters in registry text never reach the terminal (`visible`).
- Docs move with the code (list below). CLAUDE.md rule: a quoted function name
  that changes is grepped across docs and test comments.

## Approaches considered

- **A. Tab first, on a shared `modeladmin` layer (chosen).** Everything the tab
  needs is a pure function in `modeladmin`; the tab calls it. The CLI verbs are
  a later thin layer over the same code.
- B. CLI first, as #806 is written: `alias show`, `target add|rm|mv`,
  `set --from`, with contract fixtures; the tab afterwards. Safest to script,
  but the tab, where the pass is actually done, changes last.
- C. Both in one change. Most complete, largest to review; per this repo's gate
  it would be several PRs anyway.

Also decided in conversation: sync stays a copy plus an action (not live
following), because live following needs the registry to allow an alias as a
target, touching validation, route building, `cloud-sync`'s removal guard and
every older build.

## Design

### 1. `modeladmin` additions (pure, no I/O except where noted)

- `TargetReviews(cfg, joiner) []TargetReview` for one alias's resolved targets
  (a redirect resolves to its target alias's list, as `AliasViews` does). A
  row: order, model id, the scorer's `Display` (the TIER cell the session
  pickers show, e.g. `S44`, shown verbatim), its `Label` (e.g. `standard`) and
  `Confidence`, input, output and cache price, `pricing_updated_at`, the
  target's own window (with its source: stated or the 262144 default, marked as
  the existing `*`), and a flag `BelowAliasWindow`. A target the catalog does
  not know, or the scorer did not list or scored `-`, has empty score cells; a
  Claude subscription row shows its subscription price or `-`.
  Source of truth: the TIER cell is `scores.Entry.Display` with no
  reformatting, as `internal/tui/score.go` does on the session side (that code
  is session-side and `modeleditor` may not import `internal/tui`, so the
  admin-side cell is a small new function in `modeladmin` over `scores.Entry`;
  it adds no second rule, only the same verbatim read). `wt-model model list`
  prints no tier or price today, so the claim that it shares formatters is
  dropped. Prices come from the registry row (`config` price accessors, the
  flat default; a row with time-windowed prices is marked).
- Per-target edits and sync are **computed under the registry lock**, not
  restated from the tab's cached read. A cached restatement could silently
  revert a change another program made to the alias since the read, and
  `AliasRequest.Targets` replaces the whole list. So `AliasRequest` gains an
  `Edit` function, applied by the writer to the targets it holds under the
  lock (the way `KeepTargets` makes the writer re-read them): `AddTarget(spec)`,
  `RemoveTarget(id)`, `MoveTarget(id, order)` and `SyncFrom(src)` are such
  functions. The tab's own cached computation is used only to show the diff and
  to ask the shrink question; a diff that differs from what the lock saw is
  refused with the reason (the target list changed since the read) and the tab
  re-reads. Each leaves the alias's `context_window` out of the request (the
  existing "left out keeps" behaviour) and goes through `CheckAlias` and
  `SetAlias`. Removing the last target is refused with the writer's own reason.
- **The shrink guard moves into `modeladmin`.** Today `aliasShrinkGuard` lives
  in `cmd/wt-model/alias.go` and the tab sets no `Guard`, so the tab only asks
  against its cached config. It moves to `modeladmin` (command and tab both
  call it, the command's behaviour unchanged), and the tab's form save, every
  per-target edit and sync set it, so the in-lock re-check (#689) applies to all
  tab writes. This is a small refactor of existing code and is in scope.
- `SyncPlan(cfg, dest, src) (AliasRequest, Diff, error)`:
  1. Keep the destination's lowest-order group whole (for `claude-*` that is
     the one subscription model). An empty or malformed kept group is refused.
  2. Take the source's targets, keep their relative order groups, and renumber
     them to start at `max kept order + 1`. A source target already in the kept
     group is skipped (shown as `= id (kept)`), since `CheckAlias` refuses a
     duplicate. The source picker offers only non-redirect, usable aliases
     (never the destination), so no redirect resolution is needed here; a
     redirect source is refused by `SyncPlan` for the later CLI.
  3. Diff = per target: kept, removed, added, and an order change. Printed in
     the tab as `- id`, `+ id (order N)` lines.
  4. Refuse: a destination that is a redirect, a destination equal to the
     source, a source with no targets, a source that is malformed.
  5. The destination's own `context_window` is left out of the request (kept).
     Call: the source's window override is not copied, since the destination's
     window is its own policy, not part of "the list".
  If the kept group holds no `claude-subscription` model, the diff carries one
  extra line `note: nothing is kept from a Claude subscription model`; it warns
  and still allows the sync.

### 2. Tab changes (`internal/modeleditor/aliases_tab.go`, new files as needed)

New phases beside list/form/confirm/remove:

- `aliasesTargets` (the review screen). Opened with `t` on an alias row (not a
  redirect: a redirect says it is one, as `enter` does). Shows the alias id and
  its window with source, then the table, the selected target's full id and its
  price line, and hints. Keys: `↑/↓ j/k` move, `a` add, `x` remove, `m` move,
  `r` re-read, `esc` back to the list.
  - `a`: one-line prompt `model[:order]` (the command's own syntax, parsed by
    `ParseAliasTargetsText`; default order = the highest existing group).
  - `m`: one-line prompt for the new order number.
  - `x`: removes the selected target; no prompt (it is one target and
    reversible); the shrink question still applies.
  - A write that would shrink the window uses the existing shrink question, and
    `n` there returns to the screen it came from (today it returns to the form:
    the confirm phase gains a return phase).
  - A refusal from a per-target write or a sync shows on the screen that asked:
    the `a` and `m` prompts carry their own error line (like the form's), `x`
    and a sync show it in that screen's status line. The tab re-reads after
    any refusal, as it does now. An order is any whole number from 1 (the
    writer's rule); `m` may leave a gap (1, 3), which is legal and read as
    relative groups; nothing renumbers behind the user's back.
- `aliasesSync`. Opened with `s` on an alias row. A source picker over the
  other usable aliases, preselected by name (`claude-fable` and `claude-opus`
  to `open-pro`, `claude-sonnet` and `claude-haiku` to `open-flash`, any other
  name to none), then the diff screen: the plan's `-`/`+` lines, the window
  change sentence when it shrinks (the command's words), and `Apply? [y/N]`.
  Only `y` writes; any other key goes back.
- Both screens read the same data as the list (cfg, routed, sessions) plus a
  scores joiner and the identity catalog, loaded in the tab's existing read
  command. If scores or the catalog cannot be read the screens still open; the
  affected cells show `-` and one dim line says why, as the CONTEXT and ROUTED
  columns do.
- Write results reuse `aliasSavedMsg`: status `set alias/x`, `registryChanged`,
  the Models tab marked stale, a held quit completing on success, a refusal
  shown with the registry writer's reason and the tab re-read.
- Remove guard and session counts: unchanged. A per-target edit or a sync of an
  alias that client sessions use is allowed (like `set`); the shrink question
  names those sessions.

### 3. Host wiring

`AliasDeps` gains the scores and catalog read (`cmd/wt-model/model_tui.go`'s
`aliasDeps` fills it through the same loader `wt-model model list` uses, so the
tab and the command read one file by one rule). Default for tests: nothing
scored.

### 4. Docs and fixtures

- `wt/docs/wt-model.md` "The Aliases tab": the new keys, screens, the sync
  rule, the narrow-terminal drop order.
- `wt/docs/internals/packages.md` and `docs/internals/tui.md` entries for the
  new files, phases and the width tests.
- `wt/cmd/wt-model/CLAUDE.md` Aliases-tab sentence.
- `docs/guides/02-providers-and-models.md` and the alias step of
  `docs/guides/04-litellm-config.md`: one line each on the tab's new keys and
  a command-free recipe for the pass (show the keys, not a snapshot of which
  models are in which alias: guides never embed live model state).
- The project `CLAUDE.md` `wt-model alias` line is unchanged (the CLI is).

## Decided in conversation

- Keep copies plus a sync action; do not make aliases follow each other.
- Approach A, tab first on a shared layer.
- Sync keeps the first group, drops the rest, appends the source list.

## My calls (correct any)

- `t` opens the review screen, `s` starts a sync, and the per-target keys are
  `a`, `x`, `m`; `enter` keeps editing the whole list in the form.
- Sync keeps the whole lowest-order group, not strictly one model, and the
  appended orders follow the kept group's highest order.
- The destination's `context_window` is kept; the source's is not copied.
- The source is picked at sync time with a name-based preselection; no stored
  pairing.
- Removing a target has no extra prompt.
- A kept group with no Claude subscription model warns in the diff; it does not
  refuse.
- The default (flat) price is shown; a model with time-windowed prices is marked.
- Missing scores or prices show `-` and never block.
- Per-target edits and sync run as in-lock edit functions, and the shrink guard
  moves into `modeladmin` for both the command and the tab (from the builder
  check; both are mine, not yours).
- A sync source that overlaps the kept group is skipped, not refused; an empty
  or malformed kept group is refused; the picker never offers a redirect.
- The review screen's TIER cell is the scorer's `Display` verbatim, with its
  `Label` and `Confidence`: there is no separate "tier" or "aligned score"
  field to compute.

## Left to the builder

- Exact column widths and drop order on the review screen (stated order above).
- Names of the new files, messages and tests, following the tab's existing
  pattern (`aliases_*.go`, a messages-first `Update`).
- How the shrink question's return phase is stored.
- Pinned tests: each new function and key has a `Test*` with a what-and-why
  comment; width/height fit tests at 40/80/120 by 12/24/50 for both screens;
  a test that sync of `claude-*` from `open-*` on a fixture registry produces
  the shifted list; a test that the dry diff writes nothing.

## Next-time candidates (not in this change)

- A derived line on the list "follows alias/open-pro" / "differs from it by N
  targets", so you see which `claude-*` aliases are stale without a stored
  pairing.
- The CLI verbs of #806 over the same functions.
