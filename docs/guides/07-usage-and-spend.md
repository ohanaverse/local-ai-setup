# Usage and spend — usage by alias and served model with `wt usage`; launches and LiteLLM spend per model with `wt stats`

> Use this to: see which model each gateway alias actually reached over a window (`wt usage`), and which models wt launched and what LiteLLM logged for them in requests, tokens and dollars (`wt stats`).
>
> Verified against: wt 0.1.0, LiteLLM 1.98.0, Ollama 0.33.2 on 2026-08-29 · revised 2026-10 (commands checked against `wt --help` and `llmbench --help`, not re-run live) · "Usage by alias and served model" added 2026-11-28 (checked against `wt usage --help`, `wt-model usage --help` and the reference page, not re-run live)

## Usage by alias and served model

### TL;DR

```bash
wt usage --since 6h      # on any machine with a model server configured
wt-model usage --since 6h   # on the host that runs wt-model serve; serve need not be running
```

One block per gateway alias (the four Claude slot aliases first), each listing the alias's chain, the targets in priority order, with what each one served in the window, then one table of the served models. It answers "which model did `alias/x` really reach, and did the chain fall through to a fallback". `wt usage` shows spend by alias and served model; the `wt stats` sections below are unchanged.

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

### How to read it

- **Slot aliases first.** `alias/claude-fable`, `alias/claude-opus`, `alias/claude-sonnet` and `alias/claude-haiku` (the four aliases Claude Code's model slots name) lead; every other alias follows in registry order. An alias with no traffic still prints its chain, with `0 req` and `never`.
- **`#N` is the chain, in priority order.** Each row is one target of the alias with the share of the alias's requests it served (`100.0%` on `#1` and `0.0%` on `#2` means the fallback was never used in the window). The `ERR` count is requests whose logged status was not `success`.
- **`?` is traffic the chain does not explain.** `(not in chain)` is a route string none of the alias's targets has: a target replaced since that traffic, or a request served by something else. `(ambiguous)` is a route string that two or more targets share (here `omlx/mini` and `mtplx/mini` both route as `openai/mini`): wt never guesses which one served it, so each stays at `0 req` and one `?` row carries the count. `(none)` stands in for a row whose served model is empty.
- **`*` on a spend is a list-price estimate**, shown for a subscription model (`claude-subscription`): it is what the tokens would have cost at the list price, not a charge, and the footnote prints when a `*` does.
- **`(no model group)`** is every request LiteLLM logged without a model group, mostly `/v1/models` listings and auth failures. It is always the last row and has no `VIA`.
- **`MODEL`** in the model table is the registry id when exactly one registry model has the logged route string (the name the alias blocks print), else the route string LiteLLM logged; `--json` carries both.
- **`VIA`** is the model groups that sent the model traffic: an alias, a model id a client asked for directly, or any other logged group (a deleted alias, a typo) as its raw string. A model several groups share is one row. A `VIA` too long for the terminal keeps its first entries whole and ends `,+N` for the `N` left out; `--json` lists them all.
- `LAST` is how long before the report's end the newest request was.

### `--since` and the two commands

`--since` is a duration (`90m`, `6h`) or whole days (`2d`), from `1m` to `90d`; the default is `1h`. It is measured back from now (the server's clock), the window excludes its start instant and includes its end, and anything else (`0`, `30s`, `91d`, `1.5d`, text) is refused before anything is asked.

| Command | Where | What it needs |
|---|---|---|
| `wt usage [--since DUR] [--json]` | any session machine | a configured model server (`[model-server]` in `config.toml`, or `WT_MODEL_URL`): it asks the server, which holds the registry and the database. Unlike `wt stats`, **it exits 1 without one**. |
| `wt-model usage [--since DUR] [--json]` | the host that runs `wt-model serve` | the host's registry and a LiteLLM database address, found as [Where the data comes from](#4-where-the-data-comes-from) says (not the proxy pair `wt-model litellm set` writes); serve need not be running. |

Both exit 1 when the spend log could not be read (no database named, or the query failed) after printing the chains with no counts and one line saying why. With no database named, `wt-model usage` names the file it read and the fix, and `wt usage` (whose server sends no reason for it) says to run `wt-model usage` on the host; `--json` prints the document either way, with `usage_status` `ok`, `not_configured` or `unavailable`. A model server that predates the command answers 404, and `wt usage` says to update `wt-model` and restart `wt-model serve`. After updating, run `make install` on both machines. Flags, exit codes and the JSON document: [wt/docs/wt-usage.md](../../wt/docs/wt-usage.md).

The spend log is the same `LiteLLM_SpendLogs` table `wt stats` reads, so the prerequisites below (LiteLLM with Postgres spend logging) apply to both. The sections that follow describe `wt stats`.

## Prerequisites

- **LiteLLM proxy running with Postgres spend logging** — the stack from [01-initial-setup](01-initial-setup.md) / [04-litellm-config](04-litellm-config.md). Spend rows land in the Postgres `LiteLLM_SpendLogs` table and reach `wt stats` through the model server (`wt-model serve`); without the table the REQUESTS, PROMPT, COMPLETION and SPEND columns have nothing to read (launch counts still work).
- **wt launch history exists**: `~/.config/agent-wt/usage.jsonl` — wt appends one JSON line per model launch, from the picker or not (guide 06 §8). Example line (captured 2026-08-29 — your model ids will differ, and a current line also carries an `agent` field):
  ```json
  {"model_id":"ollama/gemma4:9b","timestamp":"2026-08-22T15:00:03.102105Z"}
  ```
- **Survey history exists** (optional — only the survey table needs it): `~/.config/agent-wt/survey.jsonl` — the post-session survey's answers, one JSON line each, 30-day retention. **The survey is switched off** (#136), so no new answers are recorded: the survey table reports what is already in the file, and reads `no survey data` on a fresh install or once the last answers age out.
- `wt` on PATH (`make install` from the repo root) and a model server configured (`[model-server]` in `~/.config/agent-wt/config.toml`, [wt-session.md](../../wt/docs/wt-session.md)); `psql` is needed only on the machine that runs `wt-model serve`, where the spend rows are read.
- Everything in this guide is **read-only**: it reads `usage.jsonl`, `survey.jsonl` and the model server's spend query (which reads the Postgres spend table on the server's host); it mutates nothing.

## TL;DR

```bash
wt stats --window 7d
```

Two tables for one window: the survey table, then the usage table (launches and LiteLLM spend per model). The survey table covers the answers already in `survey.jsonl`; the survey is switched off (#136), so expect `no survey data` unless answers were recorded while it was on. For a copy to keep, `wt stats --json` prints the same report as one JSON line; append it to a file to build a history:

```bash
wt stats --json >> ~/notes/wt-stats.jsonl
```

## Steps

### 1. Run it

```bash
wt stats --window 7d
```

`--window` is `1d`, `7d` or `30d` (default `30d`); there are no other lengths. Example usage table (illustrative values — your models and numbers will differ; the survey table above it is left out here):

```
MODEL                        LAUNCHES  REQUESTS     PROMPT  COMPLETION    SPEND
ollama/gemma4:9b                    2     1,204  1,234,567         630  $0.0000
openrouter/qwen/qwen3.8-27b         0         5        517       3,135  $0.0085
```

### 2. Read the table

One row per model seen on either side, launch history or LiteLLM spend. Both columns cover the same window: after `as_of - window`, up to and including `as_of`.

- **Launches and requests both above 0**: agent traffic went through the LiteLLM proxy. Normal for a model routed through LiteLLM.
- **Launches with `0` requests**: the launch bypassed the proxy. A native launch (the agent's own subscription model) never reaches LiteLLM and logs nothing to Postgres; every non-native launch goes through the model server's gateway and so through LiteLLM. When most of your launches are native, most rows look like this; it is not a bug.
- **Requests with `0` launches**: something used the proxy that wt did not launch in the window — `curl`, a script, another client. A session launched just before the window starts shows the same row.

Every non-native launch goes through the model server's gateway and so through LiteLLM, so rows with both numbers are the norm.

### 3. Filters

| Flag | Narrows |
|---|---|
| `--model <id>` | both tables to one model id |
| `--family <family>` | the usage table to one model family |
| `--agent <agent>` | the survey table and the launch counts to one agent; spend is then not shown, and a note on stderr says so |

### 4. Where the data comes from

One source per table — the survey table's first, then the usage table's two:

- `~/.config/agent-wt/survey.jsonl` — the **survey table's** only source: one JSON object per answered post-session survey (agent, model, verdict, speed, quality, task). wt writes it at exit when the survey asks; the survey is switched off (#136), so it holds only older answers and thins out as they pass 30 days.
- `~/.config/agent-wt/usage.jsonl` — one JSON object per model launch by wt: `model_id`, `agent` and `timestamp` (no tokens, no cost, no keys). Each write drops lines older than 30 days; a line written before the `agent` field existed has none. Sample line quoted in Prerequisites.
- Postgres table `LiteLLM_SpendLogs`, read for `wt stats` by the model server (`GET /control/v1/spend`) — LiteLLM's standard spend log (one row per proxy request: model, tokens, cost), on the machine that runs `wt-model serve`. Local Postgres allows passwordless access; the table lives in the `litellm` database, not the default `postgres` one. Probe (on that machine):

  ```bash
  psql litellm -tAc 'select count(*) from "LiteLLM_SpendLogs"'
  ```

  Expected: a single integer, the number of logged proxy requests. `0` (or a `relation does not exist` error) means spend logging is not wired up. Stack setup: [01-initial-setup](01-initial-setup.md), [04-litellm-config](04-litellm-config.md).

The model server finds the database with nothing exported. The connection string is the first of `WT_LITELLM_DATABASE_URL`; `MODELMAN_LITELLM_DATABASE_URL` (the older name, still read); `general_settings.database_url` in LiteLLM's `config.yaml`; and `DATABASE_URL`, when `config.yaml` names none. `DATABASE_URL`, and a `config.yaml` value written `os.environ/NAME`, are looked up in the server's environment and then in the proxy's LaunchAgent plist, as the proxy itself sees them. The address is read on the host and never sent to a client.

With no model server configured the spend cells show `-` and one note says why (spend status `not_configured`); a server with no database named reads the same, and a database it could not query (or a server that is not answering) is spend status `unavailable`. For either status that one note reads `spend unavailable: <reason>`, and the exit code is 0 either way. Requests the proxy logged with no model are counted in a note on stderr. With no catalog row for a model the report still prints; its family is then its id's provider prefix.

## What `modelman usage report` had that `wt stats` does not

`wt stats` replaced `modelman usage report` ([08-maintenance-and-troubleshooting](08-maintenance-and-troubleshooting.md), "Where modelman's commands went"). Four things were dropped:

- **An arbitrary `--days N`.** The windows are `1d`, `7d` and `30d`.
- **Markdown output.** `wt stats` prints a plain table, or one JSON document with `--json`.
- **The Reconciliation sections.** Read them off the table (Step 2).
- **The "Last wt launch" line.** `cat ~/.config/agent-wt/last-picked.state` shows it: the row launched last, a model or a slot profile, and nothing more.

Totals can differ at the edges of a window from a report made with the old command: wt compares the proxy's timestamps as UTC, and leaves out a request logged exactly at the start of the window, as it leaves out a launch at that instant.

## Verification

- `wt stats --window 1d` exits 0. With launches or spend in the window, the usage table's header row starts `MODEL`; with none, it prints `no usage data`. The survey table above it does the same: rows for the answers in the window, `no survey data` when there are none — which is the usual state while the survey is switched off.
- The JSON form has four top-level keys:

  ```bash
  wt stats --json | python3 -c 'import json,sys; print(sorted(json.load(sys.stdin)))'
  ```

  Expected: `['as_of', 'survey', 'usage', 'window']`.
- No mutations: a run only reads `survey.jsonl`, `usage.jsonl` and the model server's spend query (Postgres on the server's host, read-only).

## Gotchas

- **Only LiteLLM-routed traffic produces spend.** A native launch (the agent's own subscription model) never appears in LiteLLM spend: it is a row with launches and `0` requests. Expect those when some of your launches are native.
- **`last-picked.state` is the *last* launch, nothing more** — one line, a model or a slot profile; `esc`/canceled prompts never touch it. It is not a usage summary (guide 06), and `wt stats` does not print it.
- **A slot profile is a row with launches and no spend.** A launch of `profile/<name>` (guide 06 §10) is counted on its own row, and the spend columns there read `-`. The proxy logs the session's requests under the slot models, so the spend is on their rows, which can show requests without a launch. wt does not attribute spend back to a profile.
- **Point-in-time snapshot.** Every model launch appends to `usage.jsonl` and LiteLLM logs to Postgres asynchronously — rerun tomorrow (or in a minute) and the numbers shift. There is no live/budget dashboard here.

## Going deeper

- Full reference for the command: [wt/docs/wt-stats.md](../../wt/docs/wt-stats.md).
- Design of the report `wt stats` replaced (history): `~/github/ohanaverse/local-ai-setup/docs/superpowers/modelman/specs/2026-08-28-modelman-usage-design.md` — data sources, window rules, and the SQL it ran against `LiteLLM_SpendLogs`.
- Launch side of the data: [06-wt-agents-and-models](06-wt-agents-and-models.md) (picker, `last-picked.state` and `usage.jsonl` writers).
- LiteLLM wiring and spend logging setup: [01-initial-setup](01-initial-setup.md), [04-litellm-config](04-litellm-config.md).
- Raw request/response text for one specific session (not aggregate spend): `litellm-session-logs/` at the repo root — a standalone pipeline that pulls a session's rows from `LiteLLM_SpendLogs` and rebuilds a readable chat transcript; see `litellm-session-logs/CLAUDE.md`.
- This is a leaf guide — nothing further builds on it in `docs/guides/`.
