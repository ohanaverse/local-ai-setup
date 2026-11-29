# Usage by served model: `wt usage` and `wt-model usage`

Status: draft for approval, 2026-11-28. Two PRs: **PR 1** adds the report; **PR 2**
retires `wt stats`.

## Intent

An alias such as `alias/claude-sonnet` is a priority group: target #1 is the
Claude subscription model, target #2 an ollama cloud model, and LiteLLM falls
over between them. Today nothing shows which concrete model actually answered.
Claude Code's `/usage` reports the alias it asked for, LiteLLM's dashboard
groups by day, and `wt stats` groups by `model_group`, so an alias is one opaque
row.

The owner's main need: for the four Claude slot aliases (`alias/claude-fable`,
`-opus`, `-sonnet`, `-haiku`), see which models are really serving them, and
whether a fallback target is taking traffic. Beyond that, see every model with
its usage over the last few hours. Both must work on the machine that runs
`wt-model` and on a machine that only runs `wt` (a session client).

## What already exists (verified 2026-11-28)

- `LiteLLM_SpendLogs` already records both sides of the question. `model_group`
  is what the client asked for (`alias/claude-haiku`); `model` is what served it
  (`anthropic/claude-haiku-5-5`, `ollama_chat/mimo-v2.6-flash:cloud`). Rows also
  carry `startTime`, `status` (`success`/`failure`), `prompt_tokens`,
  `completion_tokens`, `spend`. No new data collection is needed.
- `GET /control/v1/spend` (`modelserver/support.go`) takes required `start`/`end`
  and returns per-`model_group` totals (`modelapi.SpendReport`). The database
  address never leaves the host (`litellm.DatabaseURL`, read through `psql` by
  `internal/spend`).
- `GET /control/v1/catalog` already returns each alias row with `targets` (id,
  order, provider_id, location, state). It does not say which target served.
- `wt stats` shows spend per `model_group` over a fixed 1d/7d/30d window. Its
  survey half is off since #136; its launch counts come from the client-local
  `usage.jsonl`, which a host does not have.

## Goals

1. **Alias blocks.** One block per registry alias, the four `alias/claude-*`
   first, then the rest. Each block lists the alias's whole target chain in
   priority order, including targets that served nothing in the window, with
   requests, share of the alias's requests, errors, prompt and completion
   tokens, spend, and last-seen time per target.
2. **Model table.** After the blocks, one row per served model (every model
   that answered anything in the window, whether via an alias or called
   directly): requests, errors, tokens, spend, last-seen, and the alias(es) or
   direct id that sent traffic to it.
3. **Variable window**: `--since DURATION` (`90m`, `6h`, `2d`; default `1h`).
4. **Same output on host and client.** `wt usage` (client, over the model
   server) and `wt-model usage` (host, in process) print identical text and
   `--json` for the same data.
5. **Honest dollars.** Spend on a subscription model is LiteLLM's list-price
   estimate, not a bill: mark it (`*`) and footnote it.

## Non-goals

- **Launch counts.** Decided by the owner. The report does not read
  `usage.jsonl` or `survey.jsonl`.
- Latency, time to first token, tokens per second, per-session or per-agent
  breakdowns, cache-hit rates. The columns exist in the table; they can follow.
- A live, refreshing screen (`--watch`). The report is rerun.
- Absolute `--from/--to` windows.
- Changing how aliases route, or writing anything. The report is read-only.

## Anti-goals

- A served row that cannot be matched to a configured target must **never be
  dropped or folded away**. It prints under its alias, marked as not in the
  configured chain. That is exactly what stale routes or config drift look like.
- No fallback inferred from guesses. Share and counts come from logged
  requests; the report does not claim "this was a fallback" beyond showing
  which order the serving target holds.
- No second implementation of the join for the two commands: one report
  builder, two thin front ends.

## Constraints

- **Wire compatibility.** `modelapi` is APIMajor 1; additions must be additive.
  An old `serve` has no usage endpoint: the client must say so in one line
  (server predates `usage`; update and restart `wt-model serve`), not print an
  empty report.
- `docs/contracts/` convention: the JSON the report emits gets a fixture and a
  contract test; a changed `modelapi` type must reach `model-api.sample.json`.
- The database address and any secret never appear in output or errors (the
  existing `internal/spend` rules).
- `wt-model` host commands read the registry directly and do not require
  `serve` to be running; `wt-model usage` must work with `serve` stopped.
- Guides never embed live model state: examples are labelled illustrative or
  dated.
- Two machines work this repo: install the new `wt-model` on the host and
  restart `serve` before expecting `wt usage` to work against it.

## Approaches considered

- **A. Extend `wt stats` in place.** Smallest diff, but client-only (the host
  could not run it), tied to the fixed window and the dead survey half, and it
  changes `stats --json`. Rejected: it leaves out the host, which was asked for.
- **B. A new report with a shared builder and thin front ends** (chosen for
  PR 1). A new `GET /control/v1/usage` endpoint and a shared builder; `wt usage`
  calls the endpoint, `wt-model usage` calls the builder directly.
- **C. B, then retire `wt stats`** (chosen: PR 1 is B, PR 2 is the retirement).
  Doing the retirement as its own PR keeps the feature diff small and lets the
  new view prove itself first.
- **Rejected: clients reading Postgres directly.** The database address stays
  on the host by design.

## Design

### Data

A new query in `internal/spend` (same `psql`-through-environment runner, same
deadline and error vocabulary) groups the window `(start, end]` by
`(model_group, model)` and returns, per group: `requests`, `errors`
(`status <> 'success'`), `prompt_tokens`, `completion_tokens`, `spend`,
`last_seen` (`max("startTime")`, UTC). A request with an empty `model_group`
counts in `unattributed`, as today. A failed request with an empty `model` is a
served row named `(none)`.

### Join

A new package (suggested `internal/usagereport`) builds the report from two
inputs: the alias chains (from the catalog source the host already has) and the
grouped spend rows. For each alias it maps every served `model` string to one of
its targets. LiteLLM's `model` string is the target's `litellm_params.model` as
`litellm.BuildEntry` writes it (`anthropic/claude-sonnet-5-5`,
`ollama_chat/glm-5.3-flash:cloud`, `openrouter/qwen/qwen3.8-flash`), which is
**not** the registry id (`claude-sonnet-5-5`, `ollama/glm-5.3-flash:cloud`,
`openrouter/qwen--qwen3.8-flash`). The builder derives the match key per target
from the same code that writes the route, not from string munging. The key
needs no secret: `litellm.BuildEntry` resolves `secret_ref`s and fails when a key
is unset, which must never blank this report (`wt-model usage` runs with `serve`
stopped and possibly without provider environment). Split out a small exported
function (the provider's model-string prefix from `PolicyFor`, plus the
model-name rule) that `BuildEntry` also calls, so route and report cannot drift.
If two targets of one alias produce the same key, both are marked ambiguous and
the served row is attributed to neither (it prints once, flagged), never guessed.
Anything left over is the anti-goal row above.

Share is each target's requests over **all** logged requests of the alias,
errors and unmatched rows included. The `*` spend marker is set from the matched
target's provider being a subscription provider; unmatched rows are unmarked.

**Groups that are not a configured alias.** The model table is the same rows
regrouped by served model, with the list of `model_group`s that reached it
(its VIA column). A `model_group` that is neither a registry alias nor a
registry model id (a deleted alias, a client typo) is shown as its raw string in
VIA, never dropped. Requests with an empty `model_group` (failures that never
resolved a model also have `model` `unknown-model`) become one model-table row
named `(no model group)` with their requests, errors and tokens, replacing the
bare `unattributed` count so their errors are not lost.

**Redirect aliases** (`redirect_to`, left by `wt-model alias rename`): a redirect
gets its own block, headed `alias/old -> alias/new`, **only when it has traffic
in the window**; otherwise it is omitted. Its traffic is matched against the
chain of the alias it redirects to.

### Wire

`GET /control/v1/usage?since=DURATION` (a Go duration in seconds or a count of
seconds; the client parses `90m`/`2d` and sends seconds). **The server computes
the window** from its own clock, so a client's skewed clock cannot cut it; this
deliberately differs from `/spend`, which takes `start`/`end`. The window is
`(as_of - since, as_of]`, the rule `spend.InWindow` implements (follow it, not
the `Deps.Spend` comment).

It answers a `modelapi.UsageReport`: `as_of`, `since_seconds`, `aliases[]` (id,
`slot` bool, `redirect_to`, `targets[]` with per-target stats and an `in_chain`
flag), `models[]`, `unattributed` (a row, below), and `usage_status`
(`ok` / `not_configured` / `unavailable`) with `usage_reason`.

**Chains survive unreadable usage.** When the database is not named or cannot be
queried, the endpoint still answers 200: `aliases[]` carries the chains with no
stats, `models[]` is empty, and `usage_status`/`usage_reason` say why. The
client never makes a second call to `/catalog`. A 404 on `/usage` means an old
server (the one-line "server predates usage" message); any other failure is an
ordinary connection error. `/control/v1/spend` and `spend.Query` stay as they
are for older clients.

### Commands

- `wt usage [--since DUR] [--json]`: opens the model server as `wt stats` did
  (`a.openModels`), calls the endpoint, renders.
- `wt-model usage [--since DUR] [--json]`: builds the report in process from the
  registry and the database, renders with the same renderer.
- Exit 0 when a report printed. Exit 1 when the usage data could not be read; the
  alias chains still print (the configured half is useful alone) and one line
  says why. Only a malformed `--since` is a usage error.

### Output sketch (illustrative, from a real six-hour window)

```
alias/claude-sonnet                         since 6h
  #1 claude-sonnet-5-5   subscription   1450 req  99.9%  1 err  277.9M in  1.1M out  $58.50*  last 23:56
  #2 glm-5.3-flash       ollama cloud      0 req   0.0%                                         never
alias/claude-haiku
  #1 claude-haiku-5-5    subscription     20 req  71%    ...
  #2 mimo-v2.6-flash     ollama cloud      5 req  18%    ...
  #2 deepseek-v4.1-flash ollama cloud      2 req   7%    ...

MODEL                    VIA                    REQ  ERR       IN      OUT     SPEND  LAST
claude-sonnet-5-5        alias/claude-sonnet   1450    1  277.9M    1.1M   $58.50*  23:56
...
* list-price estimate for a subscription model, not a bill
```

### PR 2: retire `wt stats`

- `wt stats` becomes a hidden stub that prints one line pointing at `wt usage`
  and exits 1, using the existing removed-command pattern
  (`cmd/wt-session/moved.go`, `removedCmdAnnotation`), with its wording and
  test updated; the same applies to its flags.
- Delete the command, its tests, `spendFromServer` and the usage-table and JSON
  code; delete `wt/docs/wt-stats.md`; rewrite `docs/guides/07-usage-and-spend.md`
  around `wt usage`; update `docs/guides/00-config-map.md`, `wt/CLAUDE.md`, root
  `CLAUDE.md` and `wt/docs/wt-session.md` references.
- **Keep the `usage.jsonl` launch log** (owner decision, 2026-11-28, after the
  recon found that the picker's 1D/7D/30D columns and `wt profile slots usage`
  also read it; see Amendments). Delete only the code and docs that served
  `wt stats` alone.
- **Keep** the survey prompt code (disabled, kept to bring the survey back),
  `GET /control/v1/spend`, `spend.Query` and `modelapi.SpendReport` (older
  clients' `wt stats` call the endpoint).

## Decisions taken in the conversation

- Two views: alias blocks first, then all models; the four Claude slot aliases
  first among the aliases.
- Variable windows; "within the past hour" is the motivating case.
- Reachable from the host (`wt-model`) and from clients (`wt`).
- Approach B, then C. Launch counts are a non-goal. PR 2 keeps the launch log.

## Calls made by the designer (to be checked)

- New endpoint `GET /control/v1/usage` rather than extending `/spend`: the row
  shape differs, and `/spend` must keep serving older clients.
- Command names `wt usage` and `wt-model usage` (no clash with
  `wt-model served`, which lists loaded models, or `wt profile slots usage`).
- Default window `1h`; `--since` takes Go-style durations plus a `d` suffix.
- The server does the join and the commands only render; the host command calls
  the same builder in process.
- Exit 1 with the chains still printed when usage data is unreadable (the
  endpoint answers 200 with `usage_status`; the command maps it to the exit).
- "Slot aliases" = the four `alias/claude-*` ids, a fixed list in the renderer
  or derived from slot-profile usage: builder's choice, as long as the four
  come first.
- After the builder check: `/usage` takes `since` and the server computes the
  window; unreadable usage is a 200 with chains plus `usage_status`; empty and
  unknown `model_group`s print as rows; a redirect alias prints only with
  traffic; the match key comes from a secret-free function shared with
  `BuildEntry`; duplicate keys within an alias are flagged ambiguous, not
  guessed.

## Left to the builder

- The exact mapping from a served `model` string to a target (the main
  technical risk; see Join), and how the subscription targets, whose gateway
  rows carry hash ids rather than `wta:` ids, are matched.
- Column widths, relative vs absolute last-seen, number formatting (`277.9M`).
- JSON field names beyond those above, the fixture, and the contract test.
- Exact wording of the stub, the old-server message and the notes.
- How the `--since` parser reports bad input.

## Open for the owner

Nothing.

## Amendments after recon (2026-11-28)

Settled while writing the plan; each was checked against the code.

- `usage.jsonl` has three readers, not one: `wt stats`, the picker's launch-count
  columns (`internal/tui/modelrows.go`) and `wt profile slots usage`, which the
  `wt-manage-slot-profiles` skill uses. The owner chose to keep the log. PR 2
  therefore deletes `usage.AllCounts`, `survey.ComboRow`/`AllAgentModelStats` and
  the stats command, and rewords comments; the writer and the other readers stay.
- Package boundaries (`internal/depcheck`): session binaries may not link
  `litellm`, `spend`, `modelserver` and friends. So the renderer is its own
  package (`internal/usageview`, imports only `modelapi` and `cli`), the join is
  another (`internal/usagereport`, host side), and the match-key function lives
  in `internal/provider` (`RouteModel`), which everything may import.
- Empty `model_group` rows are dominated by `/v1/models` listing and auth
  failures, not lost inference (52 of 74 in 30 days). Every `('', *)` group
  collapses into one `(no model group)` row; `(none)` is only a served model of
  `''` under a non-empty group. The footnote says what the row mostly is.
- `usage.jsonl`-free fixture facts: `model_id` is useless as a key (subscription
  rows log changing 64-hex ids); `startTime` is zone-less UTC; the table is 2 GB
  but windows hit an index (30 days: 12 ms).
- `Client.Spend` has no caller once `wt stats` is gone: PR 2 deletes it and its
  tests; the server endpoint and `spend.Query` stay for older clients.
- `since` is bounded to 1 minute to 90 days on both client and server.
- Notes use `wt: note:` (style guide M4), not stats' bare `wt:`.
- The CLI `--json` document is the wire `UsageReport` verbatim (it carries
  `version`), so host and client print byte-identical JSON.
