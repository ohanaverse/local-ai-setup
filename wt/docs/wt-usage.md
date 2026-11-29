# `wt usage` and `wt-model usage`

Show what each gateway alias and each served model handled over a window:
one block per alias (the four Claude slot aliases first) with every target of
its chain and what it served, then one table of the served models. The report
joins the registry's `[[aliases]]` with LiteLLM's spend log (the
`"LiteLLM_SpendLogs"` table), so it answers "which model did `alias/x`
actually reach, and how often did the chain fall through to a later target".

There are two commands for one report, the way `wt stats` and the host's
tools split elsewhere:

- `wt usage` runs on a session machine and **asks the model server**
  (`GET /control/v1/usage`), so it needs no registry and no database there.
  Unlike `wt stats`, which still prints launch counts with no server, `wt
  usage` **needs a configured model server and exits 1 without one**
  (`[model-server]` in `config.toml`, or `WT_MODEL_URL`; see
  [wt-session.md](wt-session.md)).
- `wt-model usage` runs on the host that runs `wt-model serve`. It reads the
  registry and the spend log directly, so it works with serve stopped.

Both print through one renderer (`internal/usageview`), so the text is the
same.

```bash
wt usage                    # the last hour, through the model server
wt usage --since 6h         # the last six hours
wt usage --since 2d --json  # the last two days, as one JSON document
wt-model usage              # the host's own read: registry + spend log, serve not needed
wt-model usage --since 90m  # a duration
```

## Reading the output

Illustrative example (2026-11-28; your aliases and ids will differ; the
columns narrow to fit the terminal, dropping the provider and then the
location column first):

```text
alias/coder                     since 1h
  #1 claude-subscription/claude-sonnet              cloud  21 req  100.0%  2 err  180.4k in  21.4k out  $0.00*   7m ago
  #2 omlx/qwen3.8-35b                               local   0 req    0.0%                                         never
alias/old-coder -> alias/coder  since 1h
  #1 openrouter/minimax-m2.5                        cloud   4 req  100.0%  0 err   31.2k in   4.1k out   $0.01  39m ago
  #2 omlx/qwen3.8-35b                               local   0 req    0.0%                                         never
alias/fast                      since 1h
  #1 omlx/mini (ambiguous)                          local   0 req    0.0%                                         never
  #2 mtplx/mini (ambiguous)                         local   0 req    0.0%                                         never
  ? openai/mini (ambiguous)                                 5 req  100.0%  0 err    2.2k in    640 out   $0.00  18m ago
alias/review                    since 1h
  #1 omlx/qwen3.8-35b                               local   7 req   77.8%  0 err   40.2k in   9.9k out   $0.00   1m ago
  ? openrouter/minimax/minimax-m2.5 (not in chain)          2 req   22.2%  1 err    5.4k in    310 out   $0.00  29m ago

MODEL                            VIA                           REQ  ERR      IN    OUT   SPEND     LAST
anthropic/claude-sonnet          alias/coder                    21    2  180.4k  21.4k  $0.00*   7m ago
openai/qwen3.8-35b               alias/review                    7    0   40.2k   9.9k   $0.00   1m ago
openrouter/minimax/minimax-m2.5  alias/old-coder,alias/review    6    1   36.6k   4.4k   $0.02  29m ago
openai/mini                      alias/fast                      5    0    2.2k    640   $0.00  18m ago
(no model group)                                                 1    1       0      0   $0.00  45m ago
* list-price estimate for a subscription model, not a bill
(no model group) is mostly /v1/models listing and auth failures
```

The example is the renderer's test fixture, not a real registry: in a real
report a renamed alias (`alias/old-coder -> alias/coder`) lists the chain of
the alias it points at.

- **One block per alias.** `alias/claude-fable`, `alias/claude-opus`,
  `alias/claude-sonnet` and `alias/claude-haiku` (the aliases Claude Code's
  four model slots name) come first, in that order; every other alias
  follows in registry order. A renamed alias (a redirect, `redirect_to`,
  shown as `alias/old -> alias/new`) gets a block only when it has traffic in
  the window; an alias with none still prints its chain with zero counts.
- **`#N` rows are the alias's chain,** in `order`, each with the provider and
  location from the registry and what that target served. `NN%` is the
  target's share of the alias's requests, `-` when the alias had none.
- **`?` rows are traffic the chain does not explain:** a route string no
  target of the alias has (`(not in chain)`: a target removed or changed
  since the traffic, or a request that named the alias but was served by
  something else), or a string that two or more targets share (`(ambiguous)`:
  two targets whose LiteLLM route string is the same, such as `omlx/mini` and
  `mtplx/mini`, which both route as `openai/mini`; the report never guesses
  which of them served it, so each stays at 0 and one `?` row carries the
  count). `(none)` stands in for a row whose served string is empty.
- **`*` after a spend** marks a subscription model (`claude-subscription`):
  the number is LiteLLM's list-price estimate of what the tokens would have
  cost, not a bill. The footnote prints only when a `*` does.
- **The model table** regroups the same rows by served model across every
  alias: `MODEL` is the route string LiteLLM logged, `VIA` the aliases that
  sent it traffic, busiest first. `(no model group)` is last and collapses
  every logged request with an empty model group, which is mostly
  `/v1/models` listing and auth failures; it has no `VIA`.
- `LAST` is the age of the newest request, measured from the report's own
  `as_of` (`<1m`, `7m ago`, `3h ago`, `2d ago`, `never`).

## Flags

| Flag | Meaning |
|---|---|
| `--since DUR` | The window, the time before now: a Go duration (`90m`, `6h`) or whole days (`2d`), from `1m` to `90d`. Default `1h`. The window is `(as_of - since, as_of]`: a request logged exactly at the start is left out, one at `as_of` is counted (the same rule as `wt stats`); the log's zone-less `startTime` column is read as UTC (the query sets `PGTZ=UTC` and writes the window's bounds as UTC `timestamp` literals). `0`, a negative value, `30s`, `91d`, `1.5d` and text are refused before anything is asked or queried, as `--since "…" is not a duration (use 90m, 6h or 2d)` or `--since "…" is outside 1m to 90d`. The wire carries whole seconds, and the server computes the window from its own clock, so a skewed session clock moves nothing. |
| `--json` | Print the report as one JSON document ([below](#--json)) instead of the text. |

`wt` also accepts its global flags; none changes this command.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | The report was printed. |
| 1 | It was not, or not whole: a bad `--since` (nothing is asked or queried); no model server configured, or one that does not answer (`wt usage` only); a server that predates usage (`wt usage` only); or usage that could not be read (no LiteLLM database is named, or the spend log did not answer). In that last case the alias chains are still printed, with no counts, and one stderr line says why. With `--json` the document is printed either way, and `usage_status` says which; the stderr line is dropped. |

The two stderr lines for an unreadable log are, on both commands:

```text
wt-model: usage not configured: no LiteLLM database is named — run 'wt-model litellm set --url URL --api-key KEY'
wt-model: usage unavailable: <reason>
```

(`wt usage` prints the same text with its own `wt:` prefix.) The reason never
holds the database address or a key.

## `--json`

One document, two-space indented, the shape of
[`docs/contracts/usage-report.sample.json`](../../docs/contracts/usage-report.sample.json)
(an answered report) and
[`docs/contracts/usage-report.unavailable.sample.json`](../../docs/contracts/usage-report.unavailable.sample.json)
(the same chains with zero counts, `"models": []`, `usage_status:
"unavailable"` and a `usage_reason`). `wt usage --json` prints the server's
answer and `wt-model usage --json` builds the same one, so both are checked
against the same files. Both fixtures are held by `cmd/wt-model`'s
`usage_contract_test.go`, and the answered one is also the `usage` member of
[`docs/contracts/model-api.sample.json`](../../docs/contracts/model-api.sample.json),
the wire type `modelapi.UsageReport` of `GET /control/v1/usage`
([wt-model-server.md](wt-model-server.md#endpoints)).

| Key | Meaning |
|---|---|
| `version` | The report's own format version, `1` (not the API `schema`, which did not change). |
| `as_of`, `since_seconds` | The window's end (RFC 3339 UTC, the server's clock) and its length in seconds. |
| `usage_status` | `ok`, `not_configured` (no database named) or `unavailable` (named, but the spend log did not answer). Anything but `ok` is exit 1. |
| `usage_reason` | One line, present only when `usage_status` is not `ok`. |
| `aliases` | Always present (`[]` when empty). Each has `id`, `slot`, `redirect_to` (only on a renamed alias), `requests`, `errors` (every logged row of the alias, matched to a target or not) and `targets`. |
| `aliases[].targets` | Always present. A chain target has `id`, `served` (the route string LiteLLM logs), `order`, `provider_id`, `location`, `in_chain: true`, optional `ambiguous` and `subscription`, and `requests`, `errors`, `prompt_tokens`, `completion_tokens`, `spend`, `last_seen` (absent with no traffic). An extra row has `in_chain: false`, `order: 0` and no `id`. |
| `models` | Always present (`[]` when empty or when usage was not read). Each has `model` (the route string, or `(no model group)`), `id` (the registry model, only when exactly one has that route string), `via` (always a list), optional `subscription`, and the same counts. |

`errors` counts the requests whose logged status was not `success`. `spend` is a plain number of dollars; for a `subscription` row it is the list
price, not a charge.

## Old servers and install order

A model server that predates this command answers `GET /control/v1/usage`
with 404 `not_found`, and `wt usage` says so:

```text
wt: this model server predates usage — update wt-model and restart wt-model serve
```

The endpoint did not bump the API `schema`, so an old and a new `wt` and
`wt-model` keep working with each other; only this command needs the new
server. After the change merges, run `make install` on **both** machines (the
host for `wt-model`, the session machine for `wt`) and restart `wt-model
serve` on the host (the running server is the old binary until it is
restarted; [wt-model-server.md](wt-model-server.md)); `wt-model usage` needs
no restart, since it reads the registry and the spend log itself.

## Failure and recovery

- **`usage not configured`.** Nothing names the LiteLLM database. On the
  host, `wt-model litellm set --url URL --api-key KEY` and the
  [spend lookup](../../docs/guides/07-usage-and-spend.md#4-where-the-data-comes-from)
  explain where wt looks. The chains still print.
- **`usage unavailable: …`.** The database is named but the query failed
  (`psql` missing on the host, the database down, a bad connection string).
  The chains still print with no counts.
- **No model server (`wt usage`).** Exit 1, one line saying how to configure
  one (`[model-server]` in `config.toml`, `WT_MODEL_URL`, or the Mode tab of
  `wt config`), or why the configured one did not answer, ending `; usage is
  not shown`. Run `wt-model usage` on the host instead.
- **An alias whose traffic shows as `?`.** A `(not in chain)` row is expected
  right after a target was replaced; an `(ambiguous)` row is a registry where
  two targets of one alias share a route string.

Guide: [07-usage-and-spend.md](../../docs/guides/07-usage-and-spend.md).
Related: [wt-stats.md](wt-stats.md) (launches and spend per model),
[wt-model-server.md](wt-model-server.md) (the endpoint), [wt-model.md](wt-model.md#wt-model-alias)
(the aliases).
