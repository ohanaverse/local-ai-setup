# Observed context-window range (min and max) in the registry: design

Date: 2026-11-30. Status: proposed, awaiting the owner's answers to the questions at the end. Follows the audit in `docs/archive/2026-11-30-context-window-audit.md` and stage 2's follow-ups in `2026-11-29-registry-context-windows-design.md`.

## The question

"Can the registry track the minimum and maximum context window found, so the served window can be set conservatively: the minimum across a model's providers, never below 262,144?"

Yes. Today a row has one number, `context_window` (`config.Model.ContextWindow`, `wt/internal/config/config.go`), set by hand with `wt-model model edit --context-window N`. Nothing records where the number came from, so the audit had to re-fetch every provider's window to learn that an OpenRouter row holding 1,048,576 was served by 6 providers at 262,144 to 1,048,576.

## Intent

Record, per cloud row, the smallest and largest window any provider listed when last looked at, and derive the served window from them by one stated rule. The served `context_window` stays what it is, the only value anything serves from. The new keys are evidence, never read by a session.

## The rule

`served = min(max, max(min, floor))` with `floor = 262,144`.

- An OpenRouter row: `min` and `max` are the smallest and largest `context_length` over every endpoint OpenRouter lists for the model (`GET /api/v1/models/{id}/endpoints`), down endpoints included so an outage does not move the number.
- An ollama cloud row: one host, so `min = max =` the daemon's `*.context_length` for that row (`POST /api/show`). The floor does not apply: `clef:cloud` is really capped at 65,536, and `max` already caps the result.
- Never above `max`: a model whose own window is below the floor (a 196,608 model) is not raised to 262,144.
- The floor is 262,144 (256 Ki), not 260,000: every vendor figure in the audit is a power of two or a round million, and a 260,000 floor would sit below the smallest real window of several rows.

The floor over-states a window for the few endpoints under it; that is the accepted trade, stated in the audit.

## Approaches considered

- **A. Three keys on the model row (chosen).** `context_window_min`, `context_window_max`, `context_window_observed_at` (a date). Small, hand-readable, diffable in the registry, survives a re-fetch failing.
- **B. Store each provider's window.** Exact, but the list changes by the hour and a registry full of it is noise. The audit can re-fetch it when it needs it.
- **C. Store nothing, derive on demand.** No schema change, but every read needs the network, there is no record of when a value was true, and a provider outage changes the answer.

## Design

### Keys

Three optional keys on a `[[models]]` row, read like `context_window` (`ContextTokens`: a malformed value reads as absent and `Malformed()` names it, never failing a load):

- `context_window_min`, `context_window_max`: whole tokens, `min <= max`, both positive. A row with only one, or with `min > max`, reads as having no observation and the audit says so.
- `context_window_observed_at`: a date (`2026-11-30`), stamped when the pair was written.

Registry writes carry unknown keys over (`registry_doc.go` "everything else, unknown keys included, is carried over"), so an older `wt-model` neither rejects nor drops them; the key lists in `registry_doc.go` (line 48 and the model-row schema order) gain the three names so they sit beside `context_window`. `docs/contracts/registry.sample.toml` shows them on one row; llmbench reads the registry read-only and ignores keys it does not know (to be confirmed in the plan).

### Command: `wt-model model windows`

A host-admin command (under `wt` only a pointer, like the others in `wt/cmd/wt-session/moved.go`). It is also the "auditing view of registry windows" stage 2 listed.

```
wt-model model windows [--only openrouter,ollama] [--floor N] [--json]            # report, writes nothing
wt-model model windows --apply [--only ...] [--accept-smaller-window]              # observed range + fills
wt-model model windows --apply --apply-rule [--only ...] [--accept-smaller-window] # also move a set window to the rule's value
```

- **Report (default).** One row per cloud model: served window, observed min and max, the rule's value, the date observed, and a status: `ok` (served equals the rule; a served window above the observed min because the floor lifts it is `ok`, with the lift shown in the min column), `unset` (a source has a value, the row none), `drift` (served differs from the rule), `stale` (observed more than 30 days ago), `unreadable` (the source did not answer; the row is left as it is), `no-source` (OpenRouter no longer lists it: the cloud-sync removal flow's business, only named here). Also lists, for the proposed writes, each alias's window before and after.
- **`--apply`.** Writes the observed range and date for every row it could read, and fills `context_window` only where the key is absent, to the rule's value. Never overwrites a served window.
- **`--apply-rule`.** Also sets `context_window` to the rule's value where it differs. Every alias whose window would shrink is named and needs `--accept-smaller-window` (the alias shrink guard, which `model edit` bypasses today, so this command runs it); with no terminal and no flag it exits 3 with nothing written, like the other write commands.
- **Exit codes.** 0 done or nothing to do, 1 could not start, 2 some row unreadable or refused (the rest done), 3 approval missing; the shape the other `wt-model` commands use.
- **Writes** go through `config.UpdateRegistry` in one locked write with the dated backup; `--dry-run` prints the same plan the report does and writes nothing.

### Sources

- OpenRouter: the list cloud-sync already fetches (`cloudsync.OpenRouterModelsURL`) names the model ids; one `/endpoints` GET per OpenRouter row gives both `min` and `max` (the smallest and largest endpoint `context_length`). The list's own `context_length` is not used, so the result matches the audit table's "Largest" column. A failed or malformed response leaves that row unread, reported, never guessed. Bounded concurrency, a per-request timeout, a size cap on the body, values clamped to positive integers (the bounds PR #773 put on scores).
- Ollama: `POST /api/show` on the local daemon for rows of the ollama provider whose location is cloud (an OpenRouter row is also cloud, and is read from OpenRouter); match a key ending `context_length` (the prefix can be empty, as for `nemotron-3-ultra:cloud`). Needs a running daemon; without one the ollama rows are `unreadable`, not an error.
- Local rows and native rows are never read: a local model gets no window from any cloud source (stage 2 anti-goal), and the windows of the claude-subscription rows are the owner's.
- Both fetchers are pure parse functions behind an injected HTTP seam in `wt/internal/cloudsync`, tested against saved responses (the audit's `/endpoints` and `/api/show` captures become `testdata`).

### Where the rule lives

`windows.Rule(min, max, floor int) int` in `wt/internal/windows` beside `windows.Model` and `windows.Alias`; `windows.DefaultFloor = 262144`. The floor is a constant and a `--floor` flag; no config key until a second value is wanted.

### What does not change

- `windows.Model` and `windows.Alias` still read `context_window` alone; the alias minimum is unchanged.
- No wire change, no `SchemaVersion` bump, nothing for sessions to read.
- `wt-model cloud-sync` is untouched. It never writes a window, and its price flow keeps its own approval rules.

### Anti-goals (a failure even if it works)

- A model's maximum written as a served window with no minimum behind it (bug #470).
- A local row gaining any window from this command.
- An alias window shrinking without the shrink guard naming it.
- Any overwrite of an owner-set `context_window` without `--apply-rule`.

## Staging

1. **PR 1: keys and the report.** The three keys (parse, validate, `Malformed`, schema order, fixture), `windows.Rule`, the OpenRouter and ollama parsers with `testdata`, the read-only `model windows` report and its `--json`. Writes nothing. Docs: `wt/docs/wt-model.md`, guide 04's window section, root `CLAUDE.md` command line, `wt/CHANGELOG.md`.
2. **PR 2: `--apply` and `--apply-rule`.** The write path, the alias shrink report, the exit-3 approval, the `wt-cloud-sync` and `wt-manage-slot-profiles` skill sentences.

## Calls this design makes that the owner should check

1. A new command, not a cloud-sync flow: it needs one request per row and writes only window keys, so it does not fit cloud-sync's price and removal approvals.
2. The rule's minimum includes endpoints that are down. `qwen3.8-flash` shows the effect: 262,144 with the down endpoint, 1,000,000 without it.
3. The three key names, and that `observed_at` is a date, not a timestamp.
4. 30 days as the staleness line.
5. The floor is a flag and a constant, not config.

## Left to the builder

The report's column layout and `--json` key names (held by a new contract fixture, `docs/contracts/`), the exact status wording, and the concurrency bound.
