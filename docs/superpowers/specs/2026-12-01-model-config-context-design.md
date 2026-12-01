# `wt-model config` and context windows in the model screen — design

Date: 2026-12-01. Size: a small change (short design).

## Intent

`wt-model model` opens a three-tab admin screen (Models, Aliases, Setup). The
user wants to see and set a context window for every model and alias there,
without dropping to `wt-model model edit --context-window N`, and wants
`wt-model config` as a second name for the same screen. A window set there must
be the one a session starts with.

## Goals

- `wt-model config` is `wt-model model`, subcommands included.
- Aliases tab: CONTEXT is the second column (before TARGETS), so it shows
  before the long targets text.
- Models tab: a new CONTEXT column.
- Every list shows a window abbreviated (`262k`, `1M`, via `windows.Short`),
  never the digits (`262144`). A window resting on the default 262144 keeps the
  `*` marker (`262k*`), as the picker's CTX column does.
- Model form: an editable Context field. It is empty when the model states no
  window (the list shows the default `262k*`). Entering tokens sets
  `context_window`; clearing a stated one, or entering `0`, removes it (the
  alias form's rule).
- Alias form: the empty Window field hints at the window the alias derives from
  its targets, rather than saying only "no override".

## Non-goals

- Native models: no CONTEXT cell (`-`) and no Context field. Their window is
  their agent's own.
- codex, opencode and copilot do not read a registry window today (only claude,
  through `CLAUDE_CODE_MAX_CONTEXT_TOKENS`, and pi, through its models file,
  do). Making them honor one is a follow-up.
- Profiles (slot profiles and the others) in a config tab is a follow-up. It
  belongs in `wt config` (`sessioneditor`): the profiles live on the session
  side and `cmd/wt-model` is held off that code by `internal/depcheck`.
- `claude-subscription` stays out of the add form. Letting it in means refusing
  an empty window for that provider.
- No change to how a window is stored, validated or derived.

## Anti-goals

A number in a list that differs from what a session gets. The list, the form
and the launch must all read `windows.Effective` / `windows.Alias`.

## Approaches

- **A. A cobra alias on `modelCmd` (chosen).** `wt-model config` and
  `wt-model model` are one command, including `list|add|edit|rm|init`. One
  line, cannot drift. Cost: `wt-model config list` also works, and `wt config`
  (the session side) has other subcommands.
- B. A separate `config` command that only opens the screen. Keeps the words
  distinct but adds a command to keep in sync, with its own help and tests.

Chosen: A, by the user.

## Design

- `cmd/wt-model/model_tui.go`: `Aliases: []string{"config"}` on `modelCmd`; the
  non-terminal error names `wt-model config` as well. Help text and
  `docs/wt-model.md` say the two names are one command.
- `modeladmin.Row` gains the model's effective window (`windows.Window`) and
  whether it is native, filled by `modeladmin.Rows` from `windows.Effective`.
  A native row with no stated window has the zero Window and shows `-`.
- `modeleditor/models_tab.go`: a CONTEXT column (`mcContext`) after MODEL,
  never dropped on a narrow terminal (the number matters more than SIZE, LOC
  and FAMILY, which go first). Cell is `windows.Short` plus `*` for a default.
- `modeleditor/aliases_tab.go`: `acContext` moves ahead of `acTargets`;
  `modeladmin.WindowMarked` uses `windows.Short` for the table cell. The
  sentences (the shrink question, the detail block) keep exact numbers: a
  confirmation about shrinking a window should be precise.
- `modeleditor/models_form.go`: a Context field (`mfContext`) wired to
  `modeladmin.Fields.ContextWindow` for add and edit, using the form's
  existing initial-value diff (an untouched field is never rewritten). Not
  shown for a native model. A non-numeric or negative value refuses with the
  field at fault (`modeladmin.FieldContextWindow`).
- Alias form placeholder: the derived window and its limiting target when the
  alias has no override.
- Docs: `docs/wt-model.md`, `docs/guides` where they describe the tabs or the
  columns (a guide shows the command, not live values), and the CHANGELOG.

## Left to the builder

Exact column widths and key hints at 80x24 (check the screens through the pty
driver). Test names. Whether the Models detail block also names the window in
words.

## Verification

Unit tests on the new column, the form's set/clear/zero/native cases and the
alias order; the goldens that print the tabs; `make pre-pr`. The Models and
Aliases screens are checked at 80x24 through a pty.
