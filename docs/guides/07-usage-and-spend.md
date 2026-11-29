# Usage and spend — what each gateway alias and served model handled, with `wt usage`

> Use this to: see which model each gateway alias actually reached over a window, whether its chain fell through to a fallback, and what each served model handled in requests, errors, tokens and dollars (`wt usage` on a session machine, `wt-model usage` on the host).
>
> Verified against: wt 0.1.0, LiteLLM 1.98.0, Ollama 0.33.2 on 2026-08-29 · revised 2026-11-28: rewritten around `wt usage` when `wt stats` was retired (commands checked against `wt usage --help`, `wt-model usage --help` and the reference page, not re-run live)

## TL;DR

```bash
wt usage --since 6h         # on any machine with a model server configured
wt-model usage --since 6h   # on the host that runs wt-model serve; serve need not be running
```

One block per gateway alias (the four Claude slot aliases first), each listing the alias's chain, the targets in priority order, with what each one served in the window, then one table of the served models. It answers "which model did `alias/x` really reach, and did the chain fall through to a fallback".

Example (illustrative, 2026-11-28 — your aliases, models and numbers will differ; columns narrow to fit the terminal):

```text
alias/claude-sonnet  since 1h
  #1 claude-sonnet-5-5                       cloud  21 req  100.0%  2 err  180.4k in  21.4k out  $3.70*   8m ago
  #2 openrouter/glm-5.3-flash                cloud   0 req    0.0%                                         never
alias/open-flash     since 1h
  #1 openrouter/glm-5.3-flash                cloud   9 req   81.8%  1 err   40.2k in   9.9k out   $0.04   1m ago
  #2 openrouter/mimo-v2.6-flash              cloud   0 req    0.0%                                         never
  ? openrouter/other/extra-1 (not in chain)          2 req   18.2%  1 err    5.4k in    310 out   $0.00  29m ago
alias/fast           since 1h
  #1 omlx/mini (ambiguous)                   local   0 req    0.0%                                         never
  #2 mtplx/mini (ambiguous)                  local   0 req    0.0%                                         never
  ? openai/mini (ambiguous)                          5 req  100.0%  0 err    2.2k in    640 out   $0.00  18m ago

MODEL                     VIA                  REQ  ERR      IN    OUT   SPEND     LAST
claude-sonnet-5-5         alias/claude-sonnet   21    2  180.4k  21.4k  $3.70*   8m ago
openrouter/glm-5.3-flash  alias/open-flash       9    1   40.2k   9.9k   $0.04   1m ago
openai/mini               alias/fast             5    0    2.2k    640   $0.00  18m ago
openrouter/other/extra-1  alias/open-flash       2    1    5.4k    310   $0.00  29m ago
(no model group)                                 1    1       0      0   $0.00  45m ago
* list-price estimate for a subscription model, not a bill
(no model group) is mostly /v1/models listing and auth failures
```

(A longer illustrative example, with a renamed alias, is in [wt-usage.md](../../wt/docs/wt-usage.md#reading-the-output).)

## Prerequisites

- **LiteLLM proxy running with Postgres spend logging** — the stack from [01-initial-setup](01-initial-setup.md) / [04-litellm-config](04-litellm-config.md). Spend rows land in the Postgres `LiteLLM_SpendLogs` table; without that table the report still prints every alias chain, with no counts (and exits 1).
- **At least one alias in the registry** to get alias blocks (`wt-model alias list`, [wt-model.md](../../wt/docs/wt-model.md#wt-model-alias)); the model table needs none.
- `wt` on PATH (`make install` from the repo root) and, for `wt usage`, a model server configured (`[model-server]` in `~/.config/agent-wt/config.toml`, [wt-session.md](../../wt/docs/wt-session.md)). `psql` is needed only on the machine that runs `wt-model serve` (or runs `wt-model usage`), where the spend rows are read.
- Everything in this guide is **read-only**: it reads the registry and the spend table; it mutates nothing.

## Steps

### 1. Run it

```bash
wt usage                  # the last hour
wt usage --since 2d       # the last two days
wt usage --since 2d --json   # one JSON document, for a script or a history file
```

`--since` is a duration (`90m`, `6h`) or whole days (`2d`), from `1m` to `90d`; the default is `1h`. It is measured back from now (the server's clock), the window excludes its start instant and includes its end, and anything else (`0`, `30s`, `91d`, `1.5d`, text) is refused before anything is asked.

### 2. Read the output

- **Slot aliases first.** `alias/claude-fable`, `alias/claude-opus`, `alias/claude-sonnet` and `alias/claude-haiku` (the four aliases Claude Code's model slots name) lead; every other alias follows in registry order. An alias with no traffic still prints its chain, with `0 req` and `never`.
- **`#N` is the chain, in priority order.** Each row is one target of the alias with the share of the alias's requests it served (`100.0%` on `#1` and `0.0%` on `#2` means the fallback was never used in the window). The `ERR` count is requests whose logged status was not `success`.
- **`?` is traffic the chain does not explain.** `(not in chain)` is a route string none of the alias's targets has: a target replaced since that traffic, or a request served by something else. `(ambiguous)` is a route string that two or more targets share (here `omlx/mini` and `mtplx/mini` both route as `openai/mini`): wt never guesses which one served it, so each stays at `0 req` and one `?` row carries the count. `(none)` stands in for a row whose served model is empty.
- **`*` on a spend is a list-price estimate**, shown for a subscription model (`claude-subscription`): it is what the tokens would have cost at the list price, not a charge, and the footnote prints when a `*` does.
- **`(no model group)`** is every request LiteLLM logged without a model group, mostly `/v1/models` listings and auth failures. It is always the last row and has no `VIA`.
- **`MODEL`** in the model table is the registry id when exactly one registry model has the logged route string (the name the alias blocks print), else the route string LiteLLM logged; `--json` carries both.
- **`VIA`** is the model groups that sent the model traffic: an alias, a model id a client asked for directly, or any other logged group (a deleted alias, a typo) as its raw string. A model several groups share is one row. A `VIA` too long for the terminal keeps its first entries whole and ends `,+N` for the `N` left out; `--json` lists them all.
- `LAST` is how long before the report's end the newest request was.

### 3. The two commands

| Command | Where | What it needs |
|---|---|---|
| `wt usage [--since DUR] [--json]` | any session machine | a configured model server (`[model-server]` in `config.toml`, or `WT_MODEL_URL`): it asks the server, which holds the registry and the database. **It exits 1 without one.** |
| `wt-model usage [--since DUR] [--json]` | the host that runs `wt-model serve` | the host's registry and a LiteLLM database address, found as [Where the data comes from](#4-where-the-data-comes-from) says (not the proxy pair `wt-model litellm set` writes); serve need not be running. |

Both exit 1 when the spend log could not be read (no database named, or the query failed) after printing the chains with no counts and one line saying why. With no database named, `wt-model usage` names the file it read and the fix, and `wt usage` (whose server sends no reason for it) says to run `wt-model usage` on the host; `--json` prints the document either way, with `usage_status` `ok`, `not_configured` or `unavailable`. A model server that predates the command answers 404, and `wt usage` says to update `wt-model` and restart `wt-model serve`. After updating, run `make install` on both machines. Flags, exit codes and the JSON document: [wt/docs/wt-usage.md](../../wt/docs/wt-usage.md).

### 4. Where the data comes from

The report joins two sources; neither is a wt log file.

- **The registry's `[[aliases]]`** (`~/.config/local-ai/registry.toml` on the host): the chains, in priority order. `wt-model alias list` shows them.
- **Postgres table `LiteLLM_SpendLogs`** — LiteLLM's standard spend log (one row per proxy request: model group, served model, tokens, cost, status), on the machine that runs `wt-model serve`. Local Postgres allows passwordless access; the table lives in the `litellm` database, not the default `postgres` one. Probe (on that machine):

  ```bash
  psql litellm -tAc 'select count(*) from "LiteLLM_SpendLogs"'
  ```

  Expected: a single integer, the number of logged proxy requests. `0` (or a `relation does not exist` error) means spend logging is not wired up. Stack setup: [01-initial-setup](01-initial-setup.md), [04-litellm-config](04-litellm-config.md).

The host finds the database with nothing exported. The connection string is the first of `WT_LITELLM_DATABASE_URL`; `MODELMAN_LITELLM_DATABASE_URL` (the older name, still read); `general_settings.database_url` in LiteLLM's `config.yaml`; and `DATABASE_URL`, when `config.yaml` names none. `DATABASE_URL`, and a `config.yaml` value written `os.environ/NAME`, are looked up in the process's environment and then in the proxy's LaunchAgent plist, as the proxy itself sees them. The address is read on the host and never sent to a client. How `psql` is run there (no `PG*` variable of the shell is passed on, so a password goes in the string, its `passfile` or `~/.pgpass`; the password is never on `psql`'s command line), its time limits, and what each `usage unavailable:` reason means: [wt-usage.md, Where the spend log is read](../../wt/docs/wt-usage.md#where-the-spend-log-is-read).

The window is cut the same way everywhere: after `as_of - since`, up to and including `as_of`, with the log's zone-less `startTime` read as UTC. A request the proxy logged with no model group is the `(no model group)` row; the report still prints for a model with no registry row, under the route string LiteLLM logged.

## Verification

- `wt usage --since 1h` exits 0 and prints one block per alias in the registry, then a `MODEL` table. An empty window prints the chains with `0 req` and `never`, and the model table is empty; that is not a failure.
- The JSON form has stable top-level keys; check a few:

  ```bash
  wt usage --json | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["usage_status"], sorted(d)[:3])'
  ```

  Expected: `ok` first. `not_configured` or `unavailable` means the spend log was not read (exit 1); see step 3.
- No mutations: a run only reads the registry and the spend table.

## Gotchas

- **`wt stats` is retired.** It is a hidden stub that prints `wt: stats was removed: run 'wt usage' …` and exits 1, so a script that ran it fails loudly instead of printing an old table. `wt usage` reports spend by alias and served model; it has no launch counts and no survey table. The launch log `~/.config/agent-wt/usage.jsonl` is still written on every launch and still feeds the model picker's 1D/7D/30D launch columns and `wt profile slots usage` ([06-wt-agents-and-models](06-wt-agents-and-models.md) §8).
- **Only gateway traffic is logged.** A native launch (the agent's own subscription model) never reaches LiteLLM and never appears here.
- **Spend is attributed to what LiteLLM logged, not to a launch.** A slot-profile session's requests are logged under the slot models' groups; wt does not attribute them back to the profile.
- **An old model server answers 404.** `wt usage` needs the new `wt-model serve`: `make install` on both machines, then restart serve on the host.
- **Point-in-time snapshot.** LiteLLM logs to Postgres asynchronously, so a request from the last seconds can be missing; rerun in a minute and the numbers shift. There is no live or budget dashboard here.
- **`last-picked.state` is the *last* launch, nothing more** — one line, a model or a slot profile. It is not a usage summary (guide 06).

## Going deeper

- Full reference for the command, flags, exit codes and the JSON document: [wt/docs/wt-usage.md](../../wt/docs/wt-usage.md).
- Aliases and their chains: [wt-model.md](../../wt/docs/wt-model.md#wt-model-alias), [04-litellm-config](04-litellm-config.md).
- Launch side of the data (picker, `last-picked.state`, the `usage.jsonl` launch log): [06-wt-agents-and-models](06-wt-agents-and-models.md).
- LiteLLM wiring and spend logging setup: [01-initial-setup](01-initial-setup.md), [04-litellm-config](04-litellm-config.md).
- Raw request/response text for one specific session (not aggregate spend): `litellm-session-logs/` at the repo root — a standalone pipeline that pulls a session's rows from `LiteLLM_SpendLogs` and rebuilds a readable chat transcript; see `litellm-session-logs/CLAUDE.md`.
- This is a leaf guide — nothing further builds on it in `docs/guides/`.
