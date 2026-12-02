# LiteLLM config — `~/.config/litellm/config.yaml`, wt routes, admin UI

> Use this to: read and audit the LiteLLM proxy config, understand how `wt-model litellm sync` decides which models are on :4000 (and preview it with `--dry-run`), hand-edit rows and the proxy-only sections without fighting the tool, and use the admin dashboard at :4000/ui.
>
> Verified against: wt 0.1.0, LiteLLM 1.98.0, Ollama 0.33.2 on 2026-08-29 · revised 2026-10 (commands checked against `wt --help` and `llmbench --help`, not re-run live; host commands renamed to `wt-model` 2026-11 and checked against `wt-model --help`)

## Prerequisites

- [01-initial-setup](01-initial-setup.md) complete: proxy running under the `local.litellm.proxy` LaunchAgent with `--config ~/.config/litellm/config.yaml --port 4000`, master key in the plist's `EnvironmentVariables`, Postgres + Redis up (health checks: guide 01 §6).
- `wt` on PATH (`make install` from the repo root) — it owns every write to `config.yaml`. Registry context (adding providers and models — which is what puts a model on the proxy): [02-providers-and-models](02-providers-and-models.md).
- Live pre-flight — all three lines must match before relying on anything below:

```bash
launchctl list | grep local.litellm.proxy
curl -s -o /dev/null -w "api:%{http_code}\n" http://localhost:4000/v1/models
curl -s -o /dev/null -w "ui:%{http_code}\n" http://localhost:4000/ui
```

```text
40191	0	local.litellm.proxy
api:401
ui:307
```

(PID differs per boot. 401 = proxy up and demanding the master key. 307 = admin UI redirecting to login. The `launchctl list` middle column may read `0` or `-15` right after a `kickstart -k` (SIGTERM residue).)

## TL;DR

<!-- UNVERIFIED — not run as one block: a real `wt-model litellm sync` mutates the live ~/.config/litellm/config.yaml and restarts the proxy. `wt-model litellm sync --dry-run` and `wt-model litellm list` (both read-only) were run live 2026-10-03 (then under `wt`, before `litellm sync` and `litellm list` moved to `wt-model`); the kickstart + confirm-curl portion was run live earlier, see §5 and Verification. -->

There is no per-model "put this on the proxy" command. **wt derives the routes**: every cloud model `registry.toml` configures, plus each local model while it runs (an ollama model while it is pulled) — a local model needs no registry entry (#179 Phase B). So the workflow is: add a cloud model to the registry, or start a local one (guide 02), and the sync that follows writes its row. `wt-model model add|edit|rm` and the Models tab of `wt-model model` run that sync after their own write (guide 02 Step 1), `wt start`/`wt stop` update the routes themselves; run `wt-model litellm sync` yourself after a hand edit of `registry.toml`, or after starting a server outside wt when the client will not go through wt (a launch through wt writes a running model's missing route itself — §2).

```bash
wt-model litellm sync --dry-run   # read-only: what a sync would add/adopt/rewrite/remove, plus its probe warnings
wt-model litellm sync             # write it: config.yaml is updated and the proxy restarted, only if something changed
wt-model litellm list             # what is routed now: ID, STORE (file|db), OWNER (wt|hand-written)

wt-model litellm restart   # only if wt's automatic restart failed: LiteLLM re-reads config.yaml only at start; it lets a request in flight finish first (§5)

LITELLM_MASTER_KEY=$(awk '/<key>LITELLM_MASTER_KEY<\/key>/{getline; sub(/.*<string>/,""); sub(/<\/string>.*/,""); print}' ~/Library/LaunchAgents/local.litellm.proxy.plist)   # value never echoed
curl -s -H "Authorization: Bearer $LITELLM_MASTER_KEY" http://localhost:4000/v1/models \
  | python3 -m json.tool | grep '"id"' | grep '<model-id>'
```

Example output after adding one cloud model to the registry (illustrative — `openrouter/qwen/qwen3.8-27b` stands in for your id; `wt-model litellm list` prints a table, one routed id per row):

```text
openrouter/qwen/qwen3.8-27b: would route
openrouter/qwen/qwen3.8-27b: routed
openrouter/qwen/qwen3.8-27b
kickstart OK
        "id": "openrouter/qwen/qwen3.8-27b",
```

To take a **cloud** model off the proxy, remove it from the registry — `wt-model model rm <id>`, or `d` on its row in the Models tab of `wt-model model` (guide 02 Step 1) — and the sync that follows drops its row. A **local** model is unrouted by stopping it (`wt stop <omlx model>` unroutes just that model; mtplx and mlx_lm_server unroute the whole provider; `wt-model stop omlx` and `wt-model stop --all` halt the omlx service and unroute every omlx model); a pulled ollama model stays routed until it is removed (`ollama rm`, then a sync). Deleting only a local model's registry entry does not unroute it while it is on disk and running — it is then routed under its discovered id (to unroute it, stop it — for ollama, `ollama rm` it — and sync). An `mlx_lm_server` pairing is the exception: it has no discovered id, so deleting its entry does unroute it at the next sync, running or not.

## Steps

### 1. config.yaml anatomy

One file drives the proxy; the LaunchAgent starts `litellm` with it and the env block in the same plist carries the secrets (`LITELLM_MASTER_KEY`, `UI_USERNAME`, `UI_PASSWORD`, `OPENROUTER_API_KEY`, `DATABASE_URL`, `LITELLM_SALT_KEY` — 6 secret keys (plus `PATH`); **values never printed here**). **wt** writes this file (`wt-model litellm sync` and the automatic route updates of `wt start`/`wt stop`; override the path with `WT_LITELLM_CONFIG`, legacy alias `MODELMAN_LITELLM_CONFIG`; default `~/.config/litellm/config.yaml`).

Shape — example rows, redacted; your `model_list` holds whatever is routed (`wt-model litellm list` shows it). The `api_key` on an OpenRouter row is a **real key on disk**; shown as `sk-or-v1-…`:

```yaml
model_list:
  # ---- Ollama (local) ----                      # ← comment banners are hand-written; wt preserves comments (§1)
  - model_name: ollama/qwen3.8:27b-mlx            # = registry model id (also the client-facing id)
    litellm_params:
      model: ollama_chat/qwen3.8:27b-mlx          # = provider prefix + registry model_name
      api_base: http://localhost:11434
      additional_drop_params: [reasoning_effort, frequency_penalty, presence_penalty]   # bridge param wt adds to ollama_chat/ rows
    model_info:
      input_cost_per_token: 0                     # pricing derived from the registry's [models.cost]
      output_cost_per_token: 0
      supports_function_calling: true             # copied from the registry model by wt
      wt_managed: true                            # ownership marker: wt wrote this row

  - model_name: openrouter/qwen/qwen3.8-27b
    litellm_params:
      model: openrouter/qwen/qwen3.8-27b
      api_base: https://openrouter.ai/api/v1
      api_key: sk-or-v1-…                         # REDACTED — the on-disk file carries the real key (see Gotchas)
    model_info:
      input_cost_per_token: 1.5e-07
      output_cost_per_token: 6.0e-07
      wt_managed: true

  - model_name: my-alias                          # no wt_managed marker, not a registry id → hand-written; wt never touches it
    litellm_params:
      model: openrouter/qwen/qwen3.8-27b
      api_key: sk-or-v1-…

general_settings:
  database_url: "postgresql://keith@localhost:5432/litellm"
  coordination_redis:
    host: localhost
    port: 6379
```

Field provenance (from `wt/internal/litellm/policy.go` — the provider policy table — and `entry.go`, the entry builder):

| Field | Comes from |
|---|---|
| `model_name` | registry model id (`registry.toml` `id`, e.g. `ollama/qwen3.8:27b-mlx`); for a local model with no registry entry, its discovered id `<family>/<artifact>` |
| `litellm_params.model` | provider prefix + registry `model_name` (the artifact name for a model with no registry entry) — `ollama_chat/` (ollama), `openai/` (omlx, omlx-6bit, mtplx, mlx_lm_server), `openrouter/` |
| `api_base` | provider `auth.base_url` — `:11434` ollama; the OpenAI-compatible local servers get `<origin>/v1` (e.g. `:8000/v1` omlx; an mtplx `base_url` on this machine that names no port gets `:8003/v1`, the port `wt start` serves mtplx on — [02-providers-and-models](02-providers-and-models.md), Step 1); `https://openrouter.ai/api/v1` |
| `api_key` | ollama: omitted · omlx/omlx-6bit/mtplx/mlx_lm_server: literal `"not-needed"` · openrouter: the provider's `auth.secret_ref`, **resolved** (an env-var name or `os.environ/NAME`, an `exec:` helper, or a literal key) |
| `model_info` | per-token pricing derived from the registry's `[models.cost]` (explicit `0` when a price is absent; the model's own flat prices; a model with exactly one `cost.time_prices` row in UTC also gets that row as `off_peak_pricing`, which LiteLLM applies to the row's hours; a model with several rows, or a row in another timezone, is warned about by `wt-model litellm sync` and bills the flat price at every hour; for a model OpenRouter prices by time of day the flat price is the dearest level of its schedule), then the registry model's own `model_info` keys, then `wt_managed: true` — always last, so a registry `model_info` cannot disown a wt row. A model with no registry entry gets the `0` prices and the marker only |

A route stored in LiteLLM's database (the usual case: `wt-model litellm list` shows `STORE db`) carries the same per-token prices in `litellm_params`, not `model_info`, because LiteLLM drops them from `model_info` on that path; the file example above is the file shape.

`general_settings` (block above) is the Postgres/Redis wiring: `database_url` points at the `litellm` database (trust auth, no password on the local socket — the plist additionally carries `DATABASE_URL` + `LITELLM_SALT_KEY` for the proxy process). There is **no** `master_key` in config.yaml on this machine — auth comes from the plist env `LITELLM_MASTER_KEY`.

What wt manages vs preserves (enforced in code, `wt/internal/litellm`):

- **Owns the rows it wrote, plus a few launcher-required `litellm_settings`.** Every row wt writes carries `model_info.wt_managed: true`. wt touches a row only when it owns it: it carries that marker, or its `model_name` is a registry id wt manages (a cloud or local model with a LiteLLM mapping — this clause adopts rows written before the marker existed). wt value-enforces `litellm_settings.drop_params: true` and `litellm_settings.use_chat_completions_url_for_anthropic_messages: true`, and adds the per-row bridge params (`additional_drop_params` on `ollama_chat/*` rows, `use_chat_completions_api` on loopback `openai/*` rows) when missing — on every row, hand-written ones included. It also writes `general_settings.cancel_on_disconnect: true` when that key is absent, so the proxy cancels the upstream call when a client abandons a non-streamed request; without it LiteLLM never notices the client left and a local backend keeps generating for nobody until the proxy restarts (§ Gotchas). It also fills in the session-affinity `router_settings` keys (`optional_pre_call_checks`, `deployment_affinity_ttl_seconds`, `session_affinity_repin_on_failover`) when they are absent (§7).
- **Never removes or rewrites a hand-written row** — an unmarked row whose `model_name` is not a managed registry id keeps its content apart from the bridge params above (§2) and one more repair: **an ollama row with no `api_base` is given the registry's ollama address — `http://localhost:11434` when the registry names none —** on the next write, and the sync says so (`<id>: api_base set`). LiteLLM starts its own `ollama serve` at proxy startup for any ollama row without one; with Ollama already running, that second server shares the port, clients split between the two, and a model ends up loaded in both (Gotchas). A row that names an address of its own is never changed. wt also leaves a row alone when LiteLLM's own test catches it but the ollama address would be wrong for it (a model like `openai/ollama-proxy`) — it warns instead (Gotchas). That includes an unmarked row named like a *discovered* model's id: wt leaves the name to your row and writes none of its own.
- **Preserves everything else** — `general_settings` (apart from `cancel_on_disconnect`, above) and unrecognized sections survive every write; the one other section wt writes into is `router_settings`, and only to fill in absent session-affinity keys (§7). Writes are atomic (unique temp file + rename), keep permission bits, and take a flock on `<config>.lock`.
- **Comments are preserved** (yaml.v3), with one cosmetic caveat: the first wt write normalizes list indentation and drops blank lines. A comment attached to a row wt replaces moves to the new row; a comment next to a row wt removes can be dropped.

Count the live list:

```bash
python3 -c "import yaml;d=yaml.safe_load(open('$HOME/.config/litellm/config.yaml'));print('model_list entries:',len(d['model_list']))"
```

Output is one line, `model_list entries: <N>`, where N is however many rows `config.yaml` holds (wt's rows plus any hand-written ones — `wt-model litellm list` shows which is which).

### 2. How a model gets on the proxy — `wt-model litellm sync`

`wt-model litellm sync` reconciles `model_list` with the registry and the live providers. It takes no ids: the set it routes (the *desired* set) is derived, never stored.

**Desired set.**

- **Every registry cloud model** — location `cloud` on the model or its provider (OpenRouter models, ollama `:cloud` models) — whose provider is not native and has a LiteLLM mapping (`wt-model litellm providers`). There is no ready gate and no download: configured means routed.
- **Every running local model, registered or discovered.** "Running" comes from live probes of ollama, omlx, mtplx and mlx_lm_server — one probe per local provider family the registry has a local `[[providers]]` row (`location = "local"`) or a local model for. For **ollama it means pulled**: ollama loads a model on its first request, so a pulled ollama model is desired whether or not it is loaded right now (only while ollama's probe fully succeeds). A model a registry entry matches (same provider family and `model_name`) is routed under that entry's `id`; one with no entry is *discovered* and routed under `<family>/<artifact>` — `ollama/<name:tag>`, `omlx/<model directory name>`, `mtplx/<org>/<name>` — with a marked row like any other.
- **A Claude subscription model** (provider `claude-subscription`, #597) is a cloud model too, routed as a **keyless** row: `model: anthropic/<id>` with no `api_key` and no `api_base`, so the client's own claude.ai login (which wt-model's gateway forwards in its header mode) is the credential. Because LiteLLM forwards a client's login to every `anthropic/` deployment and a keyless row would take any credential the proxy has, such rows stay **unrouted**, with one sync warning naming the reason (never a value), while the proxy has `ANTHROPIC_API_KEY` (or another `ANTHROPIC_*` credential or address) in its environment, turns on client-header forwarding (`forward_client_headers_to_llm_api`), has a foreign `anthropic/` deployment (an `api_base` or `base_url` other than `https://api.anthropic.com`, a wildcard, a `litellm_credential_name`), or any other hazard on the full list ([wt-model-server.md](../../wt/docs/wt-model-server.md#what-keeps-it-off), which also lists what the check cannot see). A sync that cannot list the deployments keeps the subscription rows that exist and adds none. With `general_settings.store_prompts_in_spend_logs` on, the proxy keeps the prompts of subscription requests in its spend log (one warning): never paste a token into a prompt.
- **Never**: native models (`claude/native`, `copilot/native` — they need no route), models of a provider with no LiteLLM mapping, cloud models not in `registry.toml`, and an unregistered `mlx_lm_server` pairing (that family cannot be discovered, so it needs its entry).

**What one sync does** (the plan is made under the `config.yaml` lock):

| Plan bucket | Means | Output (`sync` / `sync --dry-run`) |
|---|---|---|
| add | a desired id has no row — wt appends one | `<id>: routed` / `<id>: would route` |
| adopt | a desired id has an **unmarked** row (written by hand or by a pre-#179 wt) — wt replaces it with a marked row | `<id>: adopted` / `<id>: would adopt` |
| rewrite | a desired id's marked row differs from what the registry now builds (a price, base URL or credential change) | `<id>: rewritten` / `<id>: would rewrite` |
| remove | a row wt owns whose id is no longer desired (cloud model deleted from the registry, a local model stopped (`wt stop <omlx model>` drops only that model; a service halt drops all its models), an ollama model no longer pulled, a discovered model's artifact gone) | `<id>: unrouted` / `<id>: would unroute` |
| repair | an ollama row the sync otherwise leaves in place — hand-written ones included — has no `api_base`; wt sets that one field (§1, Gotchas). A row with no `model_name` is named `(no model_name: <model>)` | `<id>: api_base set` / `<id>: would set api_base` |

A row that already matches is left alone, so a sync that changes nothing writes nothing and does not restart the proxy. When the file did change, wt restarts LiteLLM once (below).

**Hand edits across a rebuild.** When wt adopts or rewrites a row, it rebuilds `model`, `api_base` and `api_key` (in `litellm_params`) and all of `model_info` from the registry — a hand-edit to any of those is overwritten on the next sync. Every **other** `litellm_params` key on the old row (a `timeout`, an `rpm` limit, extra headers, …) is carried over onto the rebuilt row, unless the rebuilt row already sets that key; comments attached to the row ride along. Registry-level customization belongs in the registry entry instead: its `model_info` keys are merged into every row wt builds.

**Hand-written rows.** An unmarked row whose `model_name` is not a managed registry id is yours: no sync removes or rewrites it (wt still adds the bridge params above when missing, and fills an empty `api_base` on an ollama row). That is how to route something wt has no policy for, or an alias. Three cases cross over:

- An unmarked row **named like a managed registry id** is treated as wt's: adopted (marked, rebuilt as above) when the id is desired, removed when it is not — e.g. a hand-written row for a local model that is not running. `wt-model litellm list` still shows OWNER `hand-written` for such a row until the sync that adopts or removes it, so check `wt-model litellm sync --dry-run` before relying on one. Don't hand-write rows for registry local models.
- A marked row whose id is **not** a managed registry id and is not a desired discovered model's id either (its registry model was deleted, its provider lost its mapping, or the discovered model stopped or left the disk) is removed by marker alone — and only the marked copy: an unmarked row of the same name stays.
- An unmarked row **named like a discovered model's id** (say an `ollama/<name:tag>` alias you wrote for a model you never registered) is *not* adopted: a discovered route never replaces a hand-written row. wt writes no row for that model — neither sync nor `wt start` — and yours keeps serving the name. Delete it if you want wt's marked row, then run `wt-model litellm sync`.

**When sync leaves routes alone.**

- A local family (ollama, omlx/omlx-6bit, mtplx, mlx_lm_server) whose probe ran and did not fully succeed is *untrusted*: every local route of the family — its registry models' rows and its discovered rows (any row named `<family>/…`) — is left exactly as it is, neither added, rewritten nor removed (the `api_base` repair above still applies: it does not depend on the probe), with a `warning: provider "<family>" probe did not succeed …` line (for a family with only discovered routes, the warning appears when `config.yaml` holds a wt-marked row of it). Models whose provider has no probe (retired llamacpp) are left alone silently.
- The exception is a server that **refused the connection**: nothing is listening, so its local routes are treated as stale and removed. That warns only when it matters — a local route of the family was in `config.yaml` (a registry model's, or a discovered model's wt-marked row), or the family serves registry cloud models (ollama `:cloud`), which stay routed but fail until the daemon is back.
- A family the registry references but cannot place — a provider row with no `location`, a provider row whose `location` is neither `local` nor `cloud` (a typo such as `Local`), or a model of the family with a data gap (next bullet) — and that therefore went unprobed is frozen the same way, with `warning: provider "<family>" could not be probed (<reason>) …` when `config.yaml` holds a wt-marked row of it — a discovered model's, or one of the family's own gap models'. The reason names what to repair: `its registry entry has no location`, `its registry entry has location "Local"; expected "local" or "cloud"`, `the registry has models for it but no provider entry`, or `model "<id>" has location "Local"; expected "local" or "cloud"` when the typo is on the model's own `location`. A family the registry does not reference at all (no local provider row, no local model) is not probed and **not** frozen: no probe could ever vouch for it, so its leftover wt-marked routes are removed rather than kept forever.
- A registry model with a data gap (a `provider_id` naming no `[[providers]]` entry, no location on model or provider, or a location that is neither `local` nor `cloud`) keeps its existing row until the registry is repaired.
- A desired row that cannot be built — most often a `secret_ref` that resolves empty (`secret_ref "…" for provider "openrouter" resolved empty (variable unset in this shell?)`), or an empty `model_name` — is reported per id on stderr and **its existing row is kept**; the rest of the sync still applies, and the command exits 1.
- A `config.yaml` whose `model_list` is present but is not a list is refused before anything is planned or written — the real sync and `--dry-run` exit 1 with `LiteLLM config is invalid: model_list is not a list in …`, and the `wt start`/`wt stop` route updates skip the write with that error as a warning (the start or stop itself still succeeds). A file with no `model_list`, or a bare `model_list:` (null), is fine. A file that is not valid YAML is refused the same way (`wt-model litellm sync` exits 1 and leaves it untouched).

**Preview first: `--dry-run`.** It prints the plan the real sync would carry out, plus the same warnings — probe warnings and any row LiteLLM would start its own `ollama serve` for (Gotchas) — and writes nothing. It lists an ollama row whose empty `api_base` the write would fill as `<id>: would set api_base`. Two differences from a real run: it does not report the `litellm_settings`/`general_settings`/bridge-param fixes a write would make, and it does not re-check removals against a fresh probe (the real sync re-verifies local removals under the lock, so a model that finished starting in between keeps its route and a `would unroute` line is not a commitment). Either way the plan is only as fresh as the probes it was built from, so a model that starts or stops between the two runs can still move the other way. Example (illustrative — your ids will differ):

```bash
wt-model litellm sync --dry-run
```

```text
openrouter/qwen/qwen3.8-27b: would route
ollama/qwen3.8:27b-mlx: would adopt
openrouter/qwen/qwen3.8-max: would rewrite
omlx/Ornith-1.5-35B-A3B-MLX-4bit: would unroute
warning: provider "mtplx" probe did not succeed (status "partial"); its model routes were left unchanged
```

(`would …` lines go to stdout; per-id errors and `warning:` lines to stderr. No output at all means config.yaml already matches.)

**Who runs sync.** You rarely need to:

- **`wt-model cloud-sync`** ends with one sync when a price or the set of models changed, or it pulled or removed an ollama tag, and with none when it only re-stamped prices that were already current (a sync can restart the proxy). Its sync lines are prefixed `routes:`, and a failed one is a `routes: warning:`, never a failed run — [wt/docs/wt-cloud-sync.md](../../wt/docs/wt-cloud-sync.md).
- **The model server's start and stop jobs** (behind `wt start`, `wt stop <id>`, a launch or `wt smoke` that needs a start) and the host's `wt-model stop <provider>` / `--all` write targeted route updates — the started model's row, under its registry id or its discovered id, marked like any other (§6 *Automatic routes*).
- **A launch through wt** writes no route itself: a session only talks to the model server. A running local model whose route the server knows is missing is listed `routed: false` in its catalog, and a launch or `wt smoke` on it then runs a start job on the server, which writes the route; a cloud row is kept current by `wt-model litellm sync`. It never removes a route — a stale one is left to the next start, stop or `wt-model litellm sync` — and never replaces a hand-written row whose name is not a registry id (one named like a registry id is adopted, as a sync does — see Gotchas).
- **By hand**: after hand-editing `registry.toml`, or after starting or stopping a server outside wt. A local model something else started has no route until a sync runs or wt launches it, so a client that reaches the proxy without wt gets `400 Invalid model name` ([08-maintenance-and-troubleshooting](08-maintenance-and-troubleshooting.md) §2 Step 10).

**Upgrading from a pre-#179 wt.** Rows an older wt wrote carry no marker, so until the first post-upgrade sync `wt-model litellm list` shows every one of them with OWNER `hand-written`. That first sync runs without a preview the first time a command that ends in a full sync runs: `wt-model model add|edit|rm`, `wt-model model init` when it adds a row, quitting the Models tab of `wt-model model` after a change, or `wt-model cloud-sync` when it changes a price or the set of models. (`wt start`, `wt stop` and a launch write only that model's own route and do not run it.) It routes **every** registry cloud model — including ones you never routed before — adopts each unmarked row named after a registry id (rebuilding `model`/`api_base`/`api_key`/`model_info`, carrying other `litellm_params` per the rule above), and removes unmarked rows named like a registry local model that is not running. Scripts that call `wt litellm expose|unexpose` now exit 1 with a pointer to `wt-model litellm sync`. So, right after upgrading wt and before the first `wt-model model add|edit|rm`, `wt-model model init` or `wt-model cloud-sync`:

```bash
cp ~/.config/litellm/config.yaml ~/.config/litellm/config.yaml.pre-179
wt-model litellm sync --dry-run   # read every "would adopt" and "would unroute" line before letting a real sync run
```

If a `would unroute` line names a row you want to keep, rename that row so its `model_name` is not a registry id (it then stays hand-written), or fix the registry; then run `wt-model litellm sync`.

**Upgrading to discovered local models (#179 Phase B).** Four things change:

- **Registry local models that are not on disk lose their picker row.** wt lists a local model only when a probe finds it on disk or running; pinning a missing one (`-M`, `wt start`, `wt smoke`) says `<id> is not on disk — pull or download it first`. Download it with the provider's own tool (guide 02 Step 5); `wt-model model list` still shows it, with STATUS `missing`.
- **The first sync adds routes.** It adds a marked route for every pulled ollama model that has no registry entry, and for every running omlx/mtplx model that has none — each under its discovered id `<family>/<artifact>`. The change is additive: the same `wt-model litellm sync --dry-run` lists these rows as `<id>: would route` (under `plan.add` with `--json`), nothing you wrote by hand is replaced (an unmarked row of the same name keeps the name), and a discovered route goes away on its own when the artifact does (`ollama rm`, then a sync) or the model stops. As above, the first `wt-model model add|edit|rm`, `wt-model model init` or `wt-model cloud-sync` that changes something triggers that sync, so run the dry run first if you want to read the list.
- **`wt start <artifact>` does not register the model or ask for a family.** The model runs without a registry entry: in wt it is a `new` row with no family or tags, which `-T`/`-F` hide. To give it a family and tags, register it with `wt-model model add <provider> <name> --family <family>`, or `enter` on its row in the Models tab of `wt-model model`; either keeps its discovered id (guide 02 Steps 1 and 3).
- **A model started outside wt has no route until a sync runs or wt launches it** — [08-maintenance-and-troubleshooting](08-maintenance-and-troubleshooting.md) §2 Step 10.

**Reading the result: `wt-model litellm list`.** A table `ID  STORE  OWNER`, one routed id per row: the `config.yaml` rows (STORE `file`) plus, when `wt-model` has the proxy pair, the wt routes in LiteLLM's database (STORE `db`, see *Database routes* below). OWNER is `wt` for a marked row and `hand-written` for the rest. The id is the first column, so `wt-model litellm list | awk '$1=="<id>"'` answers "is it routed?" (`--json` gives `rows` with `id`, `managed`, `store`; `jq` works on that). Illustrative:

```text
ID                           STORE  OWNER
openrouter/qwen/qwen3.8-27b  file   wt
ollama/qwen3.8:27b-mlx       db     wt
my-alias                     file   hand-written
```

If the database cannot be listed (the proxy is down), one `database routes not listed` warning goes to stderr and the `config.yaml` rows are still printed.

**Database routes (#598).** When `wt-model` has the proxy url and key (`wt-model litellm set`, guide 14 step 10) and `config.yaml` has `general_settings.store_model_in_db: true`, a local model's start and stop, and a cloud model's add, change or removal (an OpenRouter or ollama-cloud model, the keyless row of a Claude subscription model), go through LiteLLM's model API: no `config.yaml` rewrite and no proxy restart. Those rows carry `model_info.wt_managed: true` and the id `wt:<registry id>`; a cloud row stores its provider key, which LiteLLM keeps encrypted with `LITELLM_SALT_KEY` (never change that key once credentials are stored: the rows then vanish from the listing until the old key is back), and wt prints no row's parameters. Every setting and every row you wrote by hand stays in `config.yaml`. Otherwise the routes go to `config.yaml` with a restart, as before: with the url or key unset that is the whole path and nothing is said; when the model API fails (proxy unreachable, an add refused or not listed afterwards) one warning line says so, `database routes unavailable (<reason>); used config.yaml`. wt writes `store_model_in_db: true` only when the key is absent; an explicit `false` is the opt-out, which `wt-model litellm sync` and its dry run (never a start or stop) name in one line, `general_settings.store_model_in_db is not true; database routes are off and local routes stay in config.yaml with a restart per change`. When `general_settings` is one wt cannot read the way the proxy does (repeated merge keys), the warning says so instead (`general_settings is read through repeated merge keys (<<), so wt cannot tell whether the proxy has the database routes on`): wt writes nothing there and cannot vouch for either state. On an older config the first sync writes the key and restarts once (`database routes enabled; local routes move to the database on the next sync`); the next sync adds the marked local and cloud rows to the database, confirms them with a listing, then removes them from the file, one restart in all. A sync whose proxy does not answer the listing writes no cloud row to `config.yaml` (the database may already hold it) and says `not routed until the database answers: <ids>`; the next sync adds what is missing. `wt-model litellm sync --dry-run` previews it (`move`, `enable_db`, `restart`). `wt-model serve` runs one sync when it starts (waiting up to 90 s for the proxy), so a database that was wiped is repopulated then; a proxy restart keeps its database rows and triggers no sync. Behavior notes:

- With no LiteLLM key set, the start-up sync skips entirely and every route stays in `config.yaml`.
- A hand-written row whose name is a registry local id gets a warning and no database twin.
- Database rows an earlier build wrote get deleted and re-added once, because the parameter hash changed; this matters only if you seeded rows by hand.

Without a database route, no file records routing but `config.yaml`: the row there is the whole record. The one exception is an alias row (step 7), which lives only in the database.

On the proxy vs. **through** the proxy: `wt-model litellm sync` (and the automatic route updates) decide which models exist on :4000; every agent session reaches them through the model server (`wt-model serve`), whose gateway forwards to the proxy at the pair's url with its api key — the pair lives in the `~/.config/wt-model/` home, the `[litellm]` table of `config.toml` its read-only fallback ([wt-session.md](../../wt/docs/wt-session.md); the session itself never reads it). There is no routing toggle any more: `[litellm] enabled` is retired and ignored, and `wt litellm on|off` are hidden stubs that exit 1 and change nothing. `wt-model litellm set` (and its `wt litellm set` twin) never touches the proxy service (no restart).

**wt** restarts LiteLLM after a route change (`wt-model litellm sync`, and the automatic route updates of the model server's start and stop jobs and of the host's `wt-model stop <provider>`/`--all`), and the restart lets a request in flight finish: wt sends the proxy one SIGTERM, waits up to three minutes for it to exit, and launchd starts it again. An idle proxy is down for ~10–20 s. A proxy with a request in flight refuses every new connection until that request ends, then boots; after 2 s of waiting wt prints `wt: the LiteLLM proxy is finishing a request in flight; it restarts when the request ends (up to 3m0s)`. A request still running after three minutes is cut off: wt kills the proxy process, launchd starts it again, and wt prints `the LiteLLM proxy was still serving a request after 3m0s; it was restarted anyway and that request was cut off`. A command in `WT_LITELLM_RESTART_CMD` (legacy alias `MODELMAN_LITELLM_RESTART_CMD`) replaces all of this and is run as given. Every restart is then followed by a wait of up to 30 s for `/health/liveliness` — `wt-model litellm sync` and the commands that sync after a registry write (`wt-model cloud-sync`, `wt-model model add|edit|rm|init`, the Models tab of `wt-model model`) return only after it, and the automatic route updates (the model server's start and stop jobs, behind `wt start`, `wt stop <id>`, `wt smoke` and the picker; the host's `wt-model stop <provider>`/`--all`) make it before the job reports done or wt exits; a session itself writes no route and waits for no restart — but only when a LiteLLM URL is configured and a 1.5 s pre-probe before the restart was not refused; a proxy that does not answer in time is a warning (`LiteLLM proxy not ready at …`), and the routes stay written (the 30 s starts once the old proxy has exited; if the start fails, KeepAlive crash-loops it and `~/.litellm.err.log` is the tell). A failed restart is a non-fatal warning — restart manually per §5 (the manual `kickstart -k` is the forced restart: it cuts off a request in flight after 5 s).

### 3. Hand-editing

When to hand-edit vs wt:

| Edit | Tool |
|---|---|
| Which models are on the proxy | cloud: the registry (guide 02) + `wt-model litellm sync`; local: start or stop the model (ollama: pull or `ollama rm`, then a sync) — or no command at all, since `wt start`/`wt stop` keep the rows current |
| Price, base URL, credential or `model_info` of a wt row | the registry entry (`[models.cost]`, `[models.model_info]`, the provider's `auth`) — a hand-edit of these in `config.yaml` is overwritten by the next sync |
| Extra `litellm_params` on a wt row (`timeout`, rate limits, headers, …) | hand-edit — carried across every adopt/rewrite (§2) |
| A row wt has no registry entry for (an alias, an unmapped provider) | hand-edit, **without** `wt_managed` and under a `model_name` that is not a registry id — then wt never touches it |
| `general_settings` keys other than `cancel_on_disconnect`, logging, router/callback settings, any non-`model_list` section | hand-edit — wt never rewrites these, so the edits survive indefinitely |
| `general_settings.cancel_on_disconnect` | wt writes `true` when the key is absent (or an empty null); a hand-written value, including `false`, is kept — `false` is the one opt-out. A request cancelled this way is logged by LiteLLM as a failed `499` with no cost; that is the cancel working, not a fault |
| `litellm_settings` keys **other than** `drop_params`/`use_chat_completions_url_for_anthropic_messages` | hand-edit — survives indefinitely, same as above |
| `litellm_settings.drop_params`, `litellm_settings.use_chat_completions_url_for_anthropic_messages` | wt — value-enforced to `true` on every write (`wt/internal/litellm`); a hand-set `false` is silently reverted on the next write |

Hand-edit flow — always back up, edit, validate, then preview what wt would make of it, then restart:

<!-- UNVERIFIED — $EDITOR is interactive (not drivable here). The cp and the yaml-check line's equivalent form ran fine live (§1 count uses the same safe_load on the same file); rerun as a block when editing. -->

```bash
cp ~/.config/litellm/config.yaml ~/.config/litellm/config.yaml.bak
$EDITOR ~/.config/litellm/config.yaml
python3 -c "import yaml; yaml.safe_load(open('$HOME/.config/litellm/config.yaml')); print('YAML OK')"
wt-model litellm sync --dry-run   # would the next sync adopt, rewrite or remove what you just wrote?
wt-model litellm restart   # LiteLLM re-reads config.yaml only at start, and wt bounces it only when its own sync changed the file — so a row wt left alone needs this to take effect
```

```text
YAML OK
```

(Exit 0 with `YAML OK`. On a syntax error: a `yaml.YAMLError` traceback and exit 1; fix before restarting or the proxy dies on start — the plist's `StandardErrorPath` `~/.litellm.err.log` shows why. wt likewise refuses to write a config it cannot parse and leaves the file untouched; an unreadable config makes `wt-model litellm sync` and `list` exit 1 with an error. If the dry run lists your edited id as `would adopt` / `would unroute`, its `model_name` collides with a registry id — rename the row or change the registry instead.)

Never hand-edit under time pressure without the YAML check — a broken config takes the whole :4000 endpoint down on restart (KeepAlive then respawns a crash loop; `~/.litellm.err.log` is the tell).

### 4. Admin UI

The proxy ships a dashboard at port 4000's `/ui` path — 307 to login (verified in the Prerequisites pre-flight):

- **URL:** `http://localhost:4000/ui`
- **Login:** `UI_USERNAME` / `UI_PASSWORD` from `~/Library/LaunchAgents/local.litellm.proxy.plist` (`EnvironmentVariables` — names verified live; change the values there, then §5 restart).
- **Admin API key:** the same plist's `LITELLM_MASTER_KEY` (must start `sk-`); it is the `Authorization: Bearer` value for API calls and grants full admin.
- **Requires Postgres** (SQLite is unsupported and hangs the proxy at startup) **+ Redis** — see `general_settings` + plist `DATABASE_URL`/`LITELLM_SALT_KEY`; first-time Prisma client + schema push is in the reference doc.

The dashboard shows: monthly usage/spend with per-model and per-provider breakdowns, endpoint activity (counts, success/failure, tokens), request-level logs with live tail, virtual-key management (keys with rate limits, budgets, model access), and per-customer/team spend.

```bash
curl -s -o /dev/null -w "%{http_code}\n" http://localhost:4000/ui
```

```text
307
```

Full walk-through (Postgres install, Prisma client generation, Redis module warnings, plist template, troubleshooting): `docs/reference/litellm-admin-ui-setup.md`.

### 5. Restart via LaunchAgent

The proxy only re-reads `config.yaml` (and plist env) at start. Restart with the real label:

```bash
wt-model litellm restart
```

If wt's own restart cannot run, the fallback is `launchctl kickstart -k gui/$(id -u)/local.litellm.proxy`. The install, plist and restart reference is [14-litellm-install-and-configuration](14-litellm-install-and-configuration.md).

Measured recovery (of a `kickstart -k`, which does not wait for a request in flight, unlike `wt-model litellm restart`) (live, 2026-08-29): old PID `40191` → new PID `65475`; the port refused connections and answered 401 again after **9 s**. Guide 01's measurement on the same label was ~15 s down, 401 by the 20 s mark. Plan for a ~10–20 s dead window and confirm rather than assume:

```bash
for i in $(seq 1 60); do CODE=$(curl -s -o /dev/null -m 1 -w "%{http_code}" http://localhost:4000/v1/models); [ "$CODE" = "401" ] && { echo "401 after ${i}s"; break; }; sleep 1; done
launchctl list | awk '/local.litellm.proxy/{print "new PID:", $1}'
```

```text
401 after 9s
new PID: 65475
```

(401, not 000/200: the proxy is up and once again demanding the master key. `KeepAlive=true` in the plist means launchd respawns it if it dies — use `wt-model litellm restart` (or `kickstart -k`), not bare `stop`.) To bring up whatever part of the stack is down: `uv run --directory llmbench llmbench provider restore` (from the repo root) (see guide 01 §7).

### 7. Aliases and priority groups — `wt-model alias`

An alias is a registry id `alias/<name>` that a slot profile, pi or codex names like a model. It routes to one model, or to several in priority order (a group). `wt-model alias list` shows what exists, with each alias's targets, window, client sessions and whether LiteLLM has a row for it; `wt-model alias show alias/<name> [--json]` reviews one alias's targets (identity, tier, confidence, prices, pricing date and each target's window against the alias's); `wt-model alias set alias/<name> --target ID[:ORDER] [--target ...]` creates one or replaces its whole target list (start with `--dry-run`); `wt-model alias target add|rm|mv` adds, removes or re-orders one target without restating the rest; `wt-model alias set alias/<name> --from alias/<other> [--keep-first ID[:ORDER]] [--order-offset N]` gives it another alias's list, shifted after the kept targets, and the other alias's window (its own `context_window`, or none); `wt-model alias rename` gives one a new id; `wt-model alias rm alias/<name>` removes it. Flags, exit codes and JSON: [wt/docs/wt-model.md](../../wt/docs/wt-model.md#wt-model-alias).

On a terminal, the Aliases tab of `wt-model model` does the same: it reviews a group's targets (`t`: tier, prices, window per target; then `a` add, `x` remove, `m` move one) and syncs a group from another (`s`: pick the source, read the diff, `y`); [wt/docs/wt-model.md](../../wt/docs/wt-model.md#the-aliases-tab-wt-model-model). Every one of these writes is a dry run first (`--dry-run` prints the resulting targets, the window, the database rows and the change against the live list), asks before a window gets smaller and runs one route sync.

- **Rows.** Each alias becomes one LiteLLM **database** row per live target (a cloud target always, a local one while it runs), named by the alias id, with the target's own parameters and an `order` (lowest tried first). Alias rows are never written to `config.yaml`, so they cost no proxy restart; `wt-model litellm list` lists them as rows under the alias id with TARGET and ORDER filled in (those two columns appear only while an alias row is listed; the text table has no KIND column, and `--json` gives each row `"kind": "alias"`). They need the proxy pair (`wt-model litellm set`) and `store_model_in_db: true`.
- **Several local targets.** An alias may name several local models (for example two oMLX or two Ollama models); a start of the alias starts each in turn and a stop is per model. Two local targets of one exclusive family (mtplx runs one model per process) are refused by `alias set`, naming both ids. See `wt-model alias set --help`.
- **A re-point has no gap.** `alias set` adds the new rows, confirms them, and only then deletes the superseded ones. A start or stop of a local target adds or removes just that target's row.
- **Equal `order`.** Rows with the same order share the requests (measured on LiteLLM 1.109.1: two equal-order targets each served part of 30 requests, no even split promised); a lower order is tried first.
- **Cloud keys are stored in the database.** A cloud target's resolved key is written into its alias row, where LiteLLM stores it encrypted, as it already does for rec's key on a model row. wt prints no row's parameters.
- **Database unavailable.** The registry write still happens and exits 0, nothing goes to `config.yaml`, and one warning says `alias routes unavailable (<reason>); registry written, LiteLLM not updated; run 'wt-model litellm sync' when the proxy answers`. Rows already in the database keep routing. Run the sync once the proxy answers (or let serve's start-up sync do it). The exception: with no `config.yaml` at all (LiteLLM not set up on this machine) the write runs no sync and prints no warning.
- **Rename.** `wt-model alias rename alias/old alias/new` (add `--dry-run` first) creates `alias/new` with the same targets and keeps `alias/old` working as a redirect to it, so running sessions never lose their route. Then run `wt profile slots repoint alias/old alias/new` on each session machine, and `wt-model alias rm --finished` on the model-server host once `wt-model alias list` shows no client sessions on the redirect. Flags and rules: [wt/docs/wt-model.md](../../wt/docs/wt-model.md#wt-model-alias).
- **Install order.** An older `wt-model` refuses every registry write once `[[aliases]]` exists, and ignores alias rows (its start, stop and sync neither add nor remove them). Run `make install` and restart the `wt-model serve` LaunchAgent before the first `alias set`. Then run `wt-model restart` (it reloads the job when the plist was edited).
- **Hand edits.** Alias rows are compared by the hash wt stamped on them, so an edit in the admin UI that keeps the stamp is not noticed; a row that lost it is replaced. A row under `wta:alias/` without wt's marker is never deleted: remove it by hand.

- **Several aliases at once.** `wt-model alias apply <file>` creates or replaces every alias of a TOML file of `[[aliases]]` tables in one registry write and one route sync (only when something changed; add `--dry-run` first); it is all-or-nothing, a file that already matches is `no change`, it never removes an alias the file omits and it creates no models. `wt-model alias list --toml > groups.toml` captures a machine's aliases in exactly the shape `apply` reads, an alias's own `context_window` included, so the same file on another machine sets up the same windows. A sample is `docs/contracts/alias-apply.sample.toml`; the file format, flags and exit codes: [wt/docs/wt-model.md](../../wt/docs/wt-model.md#wt-model-alias).

#### Worked example: tiered groups with session affinity

A fallback group is an alias whose targets carry three tiers: the order is the tier, and targets that share an order are a pool the proxy picks from at random. This set uses the Claude subscription first, then a pool of Ollama cloud models, then a pool of OpenRouter models; the two `open-*` groups skip the subscription tier.

| Alias | order 1 | order 2 | order 3 |
|---|---|---|---|
| `alias/claude-fable`, `alias/claude-opus` | the subscription model for the slot | the "pro" Ollama pool | the "pro" OpenRouter pool |
| `alias/claude-sonnet`, `alias/claude-haiku` | the subscription model for the slot | the "flash" Ollama pool | the "flash" OpenRouter pool |
| `alias/open-pro` | the "pro" Ollama pool | the "pro" OpenRouter pool | none |
| `alias/open-flash` | the "flash" Ollama pool | the "flash" OpenRouter pool | none |

Which models make up each pool is your choice from `wt-model model list` (pick models that tool-call reliably and whose window matches; the alias window is the smallest of its targets). Give every `--target` an explicit `:ORDER`: left out, the order is the flag's position, which makes a pool a sequence instead of a random choice.

```bash
wt-model alias set alias/open-flash --dry-run \
  --target ollama/glm-5.3-flash:cloud:1 --target ollama/mimo-v2.6-flash:cloud:1 \
  --target openrouter/z-ai/glm-5.3-flash:2 --target openrouter/xiaomi--mimo-v2.6-flash:2
wt-model alias list            # TARGETS shows order:model, ROUTED shows yes
```

Build each claude group from its open group rather than restating the pools: `--from` copies the open group's tiers after the subscription model that `--keep-first` puts at order 1, and its window too (the open group's own `context_window`, or none; `--context-window` overrides it), and a later change to a pool is one `target` edit on the open group and the same `--from` again. Read the dry run's `changes:` block before running it without `--dry-run`, and review the result with `alias show`:

```bash
wt-model alias set alias/claude-sonnet --from alias/open-flash --keep-first <subscription-model-id> --dry-run
wt-model alias target rm alias/open-pro <model-id> --dry-run   # drop one model from a pool
wt-model alias show alias/claude-sonnet                        # identity, tier, prices and window per target
```

To use the four claude groups as one launch, give them a slot profile (guide 06, section 10; `wt/docs/wt-agents/slot-profiles.md`):

```bash
wt profile slots add claude-fallback --default sonnet \
  --slot fable=alias/claude-fable --slot opus=alias/claude-opus \
  --slot sonnet=alias/claude-sonnet --slot haiku=alias/claude-haiku
```

A claude slot group needs the subscription model registered first (`wt-model model add claude-subscription <id> --family claude --context-window 1000000`, section 2 of guide 02) and a proxy that passes the subscription hazard check (§2).

**Session affinity.** With the check on, requests that carry the same session id go to the same deployment of a group, and `session_affinity_repin_on_failover` moves the pin to the replacement after a failover, so a session that fell over to an Ollama model stays there instead of returning to the subscription on the next turn. The pin is per session id and per model group, so a session's main-slot and background-slot calls are pinned separately. wt writes this setting for you: every write of `config.yaml` (a sync, a `wt start` or `wt stop`) fills in whichever of the three keys below are absent in the top-level `router_settings` block (creating the block when it is missing), so this is what you get with no edit of yours:

```yaml
router_settings:
  optional_pre_call_checks: [session_affinity]
  deployment_affinity_ttl_seconds: 14400
  session_affinity_repin_on_failover: true
```

The first write on a machine that lacks the keys (whichever it is: a sync, a start or a stop) changes `config.yaml` and restarts the proxy once (`wt-model litellm sync --dry-run` says so in one text line); a machine that already has the block sees no change and no restart. To opt out or tune a key, write your own value in `config.yaml`: a value you wrote is never replaced, a `false` or a different number included, and an existing `optional_pre_call_checks` list is never extended. If that list has no `session_affinity`, a sync or a dry run warns that affinity is off. A scalar value is left alone. A `router_settings` block that carries the anchor itself (`router_settings: &rs …`, with other keys aliasing it) is an ordinary block: wt writes the missing keys into it and every alias of it sees them, as with `general_settings`. For these keys wt reads only `config.yaml`: a key in the file shadows a value kept in LiteLLM's database (settings made through its UI or API), so an opt-out must be written in the file.

A `router_settings` that is itself a YAML alias (`router_settings: *base`), or comes from a root `<<` merge key, is never written, so set the keys in that shared block by hand: a sync or a dry run warns while the shared block leaves any of the three keys unset (or is not a mapping wt can read), says nothing once all three are there (any value you wrote, `false` included, counts), and still warns that affinity is off when its checks list has no `session_affinity`. A shared block read through a mapping with more than one `<<` key counts as one wt cannot read (it warns, and says nothing about the checks list), because LiteLLM's YAML loader lets the last of those keys win where wt would take the first. The same two rules apply to a `router_settings` written in place: one that is not a mapping (a scalar or a list) or that has more than one `<<` key is left alone and warns (`is not a mapping`, `is read through repeated merge keys (<<)`); fold the merges into one list (`<<: [*a, *b]`) and wt fills the keys again (sound while LiteLLM's PyYAML reads a merge list first-source-first, as 6.0.3 does; on PyYAML 6.0.4 a key two sources of one list both carry resolves last-wins there, so keep a contested key such as `optional_pre_call_checks` in only one source). A merge whose value aliases a list of mappings (`<<: *overrides`) is read like an inline list. A hand edit applies only after a restart (`wt-model litellm restart`, §3): LiteLLM reads `config.yaml` only at start, and while the three keys are present wt's own writes no longer touch them, so no sync or start is guaranteed to bounce the proxy for your edit.

A pin beats `order`. The pin moves to the fallback only while the original deployment is in cooldown, and with `session_affinity_repin_on_failover` the session then stays on the fallback until the TTL runs out, even after the default 5 s cooldown ends. The TTL slides (each request renews it), and wt's 4 hours is longer than LiteLLM's own default of 1 hour. Whether pins survive a proxy restart (whether LiteLLM keeps pins in Redis or only in memory) is not known yet.

wt sets no session header; the client sends it, and the gateway forwards it unchanged (a test pins that). LiteLLM reads Claude Code's own `x-claude-code-session-id` header, `x-session-id`, and codex's `session-id` and `thread-id`, so claude, codex and opencode launched by wt need no extra header; pi sends none yet. A request with no session id gets a fresh generated one and is never pinned. Sending `x-litellm-session-id` pins a script's requests the same way.

Checks (illustrative, from 2026-11-27; counts differ per run): twelve requests to a group with no session id were answered by several models of its first pool and none from the next tier; six requests with one `x-litellm-session-id` were all answered by one model; a request to a Claude slot group sent without a Claude login (so the subscription row cannot answer) was answered by a model of the order 2 pool, and further requests with the same session id stayed on it. Read which model answered from LiteLLM's spend log (`session_id`, `model` and `model_group` columns of `LiteLLM_SpendLogs`; rows appear after about 30 seconds) or the admin UI's Logs page.

#### Setting up the groups on a fresh machine

To give a second machine the groups of the first, in this order (the models must exist before an alias can name them, and `apply` creates none):

1. On the machine that has the groups, capture them: `wt-model alias list --toml > groups.toml`. Copy the file over.
2. Register the models the groups name. Pool models one by one with `wt-model model add <provider> <name> --family <family>` (guide 02); a `claude-subscription` model also needs its window, `wt-model model add claude-subscription <id> --family claude --context-window N` (the command in the worked example above), and Ollama's cloud models with `wt-model cloud-sync` (start with `--dry-run`). `wt-model model list` shows what is registered.
3. Preview, then apply: `wt-model alias apply groups.toml --dry-run`, then `wt-model alias apply groups.toml`. A target that names no model refuses the whole file and nothing is changed, so the dry run names the first target still missing; repeat until the dry run passes. A second apply of the same file answers `no change` for every alias.
4. On each machine that launches the groups, add the slot profile (session side, `slot-profiles.toml`, a different file from the registry): the `wt profile slots add claude-fallback ...` command of the worked example above.
5. Check with the commands already in this section: `wt-model alias list` (TARGETS, ROUTED) and `wt-model litellm list` (the alias rows appear under the alias id).

An alias always has a window: its own `context_window` if the entry carries one (`wt-model alias set alias/<name> --context-window N`, which keeps an existing alias's targets, or with `--target ID` to create or re-point it, or a `context_window` in an `alias apply` file; `--context-window 0` removes it, and a set without the flag keeps it), else the smallest over its targets. An override above what the targets can hold is written, with a stderr note naming the limiting target. A target with no stated window, a fallback added later included, counts at the default 262144, and the alias reads `default` when that target sits at the minimum (`derived` when another target states a smaller window) (`*` in the picker's CTX column) until you state it with `wt-model model edit <id> --context-window N`; `wt-model alias list` shows the window (a `*` after it marks one resting on a default, and `--json` adds `context_source`: `set`, `derived` or `default`). A claude launch declares that window, so Claude Code compacts against the smallest target (a default target is a guess: a smaller real window makes Claude compact too late). Applying a file over groups, or setting an alias, asks once before it makes a window smaller (`--accept-smaller-window` answers yes).

## Verification

Auth is live and the routed model is in the served list:

```bash
LITELLM_MASTER_KEY=$(awk '/<key>LITELLM_MASTER_KEY<\/key>/{getline; sub(/.*<string>/,""); sub(/<\/string>.*/,""); print}' ~/Library/LaunchAgents/local.litellm.proxy.plist)
curl -s -H "Authorization: Bearer $LITELLM_MASTER_KEY" http://localhost:4000/v1/models | python3 -m json.tool | grep '"id"' | head -5
```

Example output — your ids will differ:

```text
            "id": "ollama/qwen3.8:27b-mlx",
            "id": "openrouter/qwen/qwen3.8-27b",
```

(Expect ≥1 `"id"` line, one per served model; `| grep -c '"id"'` instead of `| head -5` gives the total.)

Auth is actually enforced, and the row is on disk:

```bash
curl -s -o /dev/null -w "%{http_code}\n" http://localhost:4000/v1/models
grep -c 'model_name: <model-id>' ~/.config/litellm/config.yaml   # <model-id> = a model you routed
```

```text
401
1
```

(401 unauthenticated = master key required; `1` = exactly one `model_list` row for that id — `0` means it is not routed. `wt-model litellm list | awk '$1=="<model-id>"'` answers the same question for a wt row, whichever store holds it, without grepping YAML.)

### 6. `wt-model litellm` reference

wt owns all LiteLLM management (`wt-model litellm`, with `status` and `set` also under `wt litellm`). Commands:

| Command | What it does |
|---|---|
| `wt-model litellm sync [--json] [--dry-run]` | Reconcile `model_list` with the registry and the live providers (§2): route every registry cloud model and every running local model (an ollama model when pulled), registered or discovered — a discovered one under `<family>/<artifact>` — adopt unmarked rows named like the desired registry ids, rewrite wt rows that drifted from the registry, remove rows wt owns that are no longer desired; a hand-written row (no marker, and a `model_name` that is not a registry id) is never removed or rewritten — it does still get the §1 bridge params, and an ollama row with no `api_base` gets one — and a discovered route never replaces one. A local family whose probe ran and did not fully succeed is left alone, discovered routes included (with a warning), and so are models whose provider has no probe (retired llamacpp; no warning); a server that *refuses the connection* has its local routes removed. Restarts the proxy only when the file changed. `--dry-run` prints the plan and the same warnings the real sync reports (`warnings`: the probe warnings plus any row LiteLLM would start its own `ollama serve` for) and writes nothing (it does not report `litellm_settings` fixes) |
| `wt-model litellm list [--json]` | Routed ids as a table `ID  STORE  OWNER` (`--json`: `rows` with `store`); `config.yaml` rows plus wt's database rows, a hand-written row with OWNER `hand-written` — **the authoritative answer to "is this model routed?"** |
| `wt-model litellm providers [--json]` | Providers with a LiteLLM mapping (and whether each is cloud) |
| `wt litellm status [--json]` | The proxy pair as every reader resolves it (the `~/.config/wt-model/` home first, the `[litellm]` table a read-only fallback, with one note then); the url prints whole (a trailing `/` trimmed) unless it holds an `@`, which prints as a fixed placeholder (#640), and the key is masked — never printed whole; `--json` is `{"url": …, "api_key_set": …}` |
| `wt litellm set [--url U] [--api-key K]` | Write the proxy URL and/or key to the `~/.config/wt-model/` home the model server reaches the proxy with (the `wt-model litellm set` twin writes the same home; setup is `wt-model litellm set --url URL --api-key KEY`) |
| `wt-model litellm restart` | Restart the proxy the way `sync` does after a route change (§2): one SIGTERM, a wait of up to 3 minutes for a request in flight, launchd starts it again, then a wait of up to 30 s for it to answer; exit 1 on a failed restart or a proxy that does not answer. A `WT_LITELLM_RESTART_CMD` is run as given |

`wt litellm expose` / `unexpose` were removed in #179; they remain only as hidden stubs that exit 1 and point to `wt-model litellm sync`. `sync`, `list`, `providers` and `restart` moved from `wt litellm` to `wt-model litellm` in phase 4 stage 2; under `wt` they print a pointer and exit 1. `wt litellm on` / `off` were retired on 2026-11-15, when every session started routing through the model server: they remain as hidden stubs that change nothing and exit 1 with `litellm on is retired — every session routes through the model server; set url and token_file under [model-server] in config.toml; nothing was changed` (`off` likewise). The `wt-model litellm` subcommands (and their `wt litellm status`/`set` twins) are host commands: `sync` reads `registry.toml` and `config.yaml`, `list` only `config.yaml`, `providers` wt's provider table, `restart` the proxy pair, and `set`/`status` the `~/.config/wt-model/` home (`status` also its read-only fallback; `set` writes only the home, and one that creates the home's `[litellm]` table shadows the fallback pair), all on the machine that runs them — never the model server's — so run them where the model server runs ([wt-session.md](../../wt/docs/wt-session.md), "Host commands" and "Interim limits").

Exit code for `sync` (and `sync --dry-run`) is 0 when every desired row could be built, 1 when any could not (the per-id errors and the `--json` document are still printed; the healthy rows still apply) or the config could not be processed. `--json` shapes, pinned by [`docs/contracts/litellm-cli.sample.json`](../contracts/litellm-cli.sample.json):

| Command | Shape |
|---|---|
| `sync --json` | `{"outcomes":[{"id","action"} or {"id","error"}],"changed":bool,"warnings":[...]}` — `action` is `routed`, `adopted`, `rewritten`, `unrouted` or `api_base set`; `warnings` holds probe and proxy-restart warnings, and one per row LiteLLM starts its own `ollama serve` for that wt cannot repair (Gotchas) |
| `sync --dry-run --json` | `{"dry_run":true,"plan":{"add":[...],"adopt":[...],"rewrite":[...],"remove":[...],"repair":[...],"errors":[{"id","error"}]},"warnings":[...]}` — `adopt` and `rewrite` are subsets of `add`; `repair` never names a row the same plan adopts, rewrites or removes |
| `list --json` | `{"routed":[...],"rows":[{"id","managed":bool}]}` — `managed` is the `wt_managed` marker |
| `providers --json` | `{"providers":{"<id>":{"cloud":bool}}}` |
| `status --json` | `{"url":"...","api_key_set":bool}` |

**Automatic routes.** The model server's start and stop jobs (behind `wt start`, `wt stop <id>` and any session that needs a model started) and the host's `wt-model stop <provider>` / `--all` update routes after a successful start/stop (progress stage "updating LiteLLM routes"): the started model's row is added, with the marker — under its registry id when a registry entry matches it, else under its discovered id `<family>/<artifact>` (skipped when a hand-written row already has that name). mtplx serves one model per process, so a start also removes every other route of that family, and a stop removes them all: every wt-marked row of the family, discovered ones included, plus the rows of the family's registry models — never a hand-written row under another name. A failed replacement removes the old occupant's route too. omlx is a pool: a start adds only the started model's route and removes the routes of the models omlx unloaded to make room (also when the load then fails), and a model stop removes only that model's route; `wt-model stop omlx` halts the service and removes every omlx route. wt has no lifecycle backend for `mlx_lm_server` at all (`wt/CLAUDE.md`, "Local-model resolution"), so that family's routes move only when a `wt-model litellm sync` runs after llmbench has started or stopped the pairing (`uv run --directory llmbench llmbench provider isolate --solo mlx_lm_server …` or `… provider stop mlx_lm_server`), or when wt launches it. **Stopping an ollama model only unloads it**: a pulled model is still served on request, so its route stays. LiteLLM problems only warn; a missing `config.yaml` is silent. These updates happen only when wt itself starts or stops the model. A local model that is *already* running gets a narrower check, on the model server: its start job writes the model's route if it is missing (a session sees such a row as `routed: false` and asks for that start). Any write of `config.yaml` also fills an empty ollama `api_base` and restores wt's `litellm_settings`. The check never starts or stops another model, never removes a route (a stale one is left to the next start, stop or `wt-model litellm sync`), and never replaces a hand-written row whose name is not a registry id (one named like a registry id is adopted, as a sync does — see Gotchas). When it writes a route it restarts the proxy, which briefly interrupts any other session going through it, as a start, stop or sync that changes `config.yaml` already does. Run `wt-model litellm sync` after stopping a server outside wt, or after starting one that a client will reach without wt.

**Proxy url and key ownership.** The pair lives in the `wt-model` config home — `~/.config/wt-model/config.toml` (its `[litellm]` table: `url` and `key_file`) and the 0600 key file `key_file` names (`litellm.key` by default). It is set with `wt-model litellm set --url URL --api-key KEY` (the `wt litellm set` twin writes the same home) and shown with `wt litellm status`, and the model server reads it to reach the proxy (once, at startup — restart it after a set). The `[litellm]` table of wt's `~/.config/agent-wt/config.toml` is its read-only fallback (consulted only when the home holds no `[litellm]` table, never written again); while that table holds a key, or `[model-server]` an inline `token`, a save writes that file 0600, and no save loosens an existing stricter mode. Its `enabled` key is retired: ignored, and kept as written. Writes to config.toml are a locked read-modify-write, and `wt-model litellm set` writes only the home ([00-config-map](00-config-map.md)).

**Environment variables.** `WT_LITELLM_CONFIG` (legacy `MODELMAN_LITELLM_CONFIG`): config.yaml path. It is required whenever the registry is redirected (`WT_REGISTRY`, its legacy alias `MODELMAN_REGISTRY`, or an `XDG_CONFIG_HOME` other than `~/.config`): the config.yaml path follows none of them, and syncing a redirected registry onto the default config.yaml would remove every route that registry lacks, so `wt-model litellm sync` (dry run included) and the start/stop/launch route updates refuse with `LiteLLM routes not touched: the registry is … but config.yaml is the default …`. Setting it to the default path is a valid answer. `WT_LITELLM_RESTART_CMD` (legacy `MODELMAN_LITELLM_RESTART_CMD`): restart command, run as given; with neither set, wt's own restart, which lets a request in flight finish for up to three minutes and falls back to `launchctl kickstart -k gui/$(id -u)/local.litellm.proxy` (see "wt restarts LiteLLM" above). `WT_LITELLM_PLIST`: the proxy LaunchAgent plist wt reads to tell whether an `api_base: os.environ/VAR` row's variable is set for the proxy (the warning in the ollama `api_base` gotcha below); default `~/Library/LaunchAgents/local.litellm.proxy.plist`.

**Troubleshooting a `400 Invalid model name`.** The proxy answered but does not have that model.
1. `wt-model litellm list` — is the id routed? If not, `wt-model litellm sync --dry-run`: a per-id error names a row wt could not build (a `secret_ref` that resolves empty, an empty `model_name`). A `<id>: would route` line for a local model that is running means it was started outside wt and no sync has run since — `wt-model litellm sync` writes the row, and so does launching it through wt or `wt start <id>` (guide 08 §2 Step 10). If the id does not appear in the plan at all, it is not in the desired set — a cloud model not in `registry.toml`, a native model, a provider with no LiteLLM mapping (check `wt-model litellm providers`), a local model that is not running (for ollama: not pulled), or a local family whose probe failed (the `warning:` line says so). Fix that, then `wt-model litellm sync` (or start the local model).
2. If it is listed, the proxy has a stale model list (it reads `config.yaml` only at start): restart it per §5 and check `~/.litellm.err.log`. wt's own restart may have failed — that surfaces as a warning at the time of the change.
3. Check the proxy url and key wt holds: `wt litellm status`.
4. wt's picker shows no routing column — routing is derived, so there is nothing stored to display. `wt-model litellm list` is the only answer to "is it routed?".

## Gotchas

- **wt owns the rows it marked (plus a few enforced `litellm_settings`).** On a wt row, hand-edits to `model`, `api_base`, `api_key` and `model_info` are replaced by the next sync — including the automatic one after a `wt start`/`wt stop` — while any other `litellm_params` key you add is carried across (§2). Hand-edits to `general_settings` (wt adds `cancel_on_disconnect` only when it is absent — next entry) and any other section survive every wt write.
- **An abandoned non-streamed request is cancelled upstream — `cancel_on_disconnect`.** Measured on LiteLLM 1.105.1: with the default (off) a streamed request is cancelled when its client leaves, but a non-streamed one is not — the proxy has nothing watching for the client — so a local backend keeps generating for nobody until the request ends or the proxy restarts, and the memory it holds can crowd out the next request (oMLX refuses a prompt it can no longer fit). wt writes `general_settings.cancel_on_disconnect: true` when the key is absent, so such a request is cancelled when the client disconnects. LiteLLM logs it as a failed `499` with no cost; that is the cancel working. It applies to every route, cloud ones included. A hand-written `cancel_on_disconnect: false` is kept — the one opt-out. If `general_settings` is a whole-value YAML alias (`general_settings: *base`) or comes from a root-level merge key (`<<: *base`), wt does not write the key — that block is shared, and writing would change what else uses it — and `wt-model litellm sync` warns until that shared block sets the key, and while it is not a mapping wt can read (one read through a mapping with more than one `<<` key counts, because LiteLLM and wt would resolve that differently); set `cancel_on_disconnect: true` there yourself (any value you write there, `false` included, ends the warning). A `general_settings` written in place that is not a mapping, or that has more than one `<<` key, is left alone and warns the same way (`is not a mapping`, `is read through repeated merge keys (<<)`). The proxy-wide setting also means a cancelled cloud request is logged with no cost even when the provider still bills the tokens already generated, so LiteLLM's spend logs can undercount cloud spend. The first wt write to an existing config adds the key and restarts the proxy once; later writes leave it alone.
- **A Claude subscription route needs a clean proxy** (#597). `wt-model litellm sync` leaves every `claude-subscription` model unrouted while the proxy could bill or redirect a keyless `anthropic/` row (§2), and it reads `config.yaml` strictly for this check: anchors, aliases, merge keys, a root `include`, explicit tags, a duplicate key or nesting deeper than 64 levels are each a reason to leave the rows unrouted. A proxy that does not run from the default LaunchAgent plist (`WT_LITELLM_RESTART_CMD` set, or a plist wt cannot read) always fails this check: wt never uses its own environment in place of the proxy's. Settings stored in LiteLLM's database are not checked: look at them yourself before turning the gateway's subscription passthrough on.
- **Comments survive, whitespace changes.** wt edits the file with yaml.v3: comments (the `# ---- Ollama (local) ----` banners) are kept, but the first wt write normalizes list indentation and drops blank lines. Expect a one-time whitespace diff.
- **`config.yaml` carries literal api_key values.** OpenRouter entries hold the real `sk-or-v1-…` key inline — **not** `os.environ/OPENROUTER_API_KEY` indirection. wt resolves the provider's `auth.secret_ref` (env var, `exec:` helper, or literal) and writes the resulting key into `api_key` (`wt/internal/litellm/entry.go`), so the key surfaces in plaintext here. A `secret_ref` naming an env var that is unset in the shell running the sync is an error, not an empty key — the existing rows are kept. Treat `config.yaml` (and the plist) as secret material; redact before pasting anywhere.
- **Every ollama row needs an `api_base`, and wt fills in a missing one.** For each `model_list` row whose model is `ollama/…` or `ollama_chat/…` and has no `api_base`, LiteLLM runs `ollama serve` itself when the proxy starts. If Ollama is already running, the new server binds `127.0.0.1:11434` beside it, and from then on a client reaches one server or the other depending on whether `localhost` resolved to IPv4 or IPv6. A model gets loaded in both; `wt stop` unloads it in the one wt can see and reports `done`, while `ollama ps` (which asks `127.0.0.1`) still shows it loaded. Check with `pgrep -fl "ollama serve"`: more than one line is the problem. wt sets a missing `api_base` to the registry's ollama address — `http://localhost:11434` when the registry names none — whenever it writes `config.yaml`, on hand-written rows too, and never changes one that is set — including one a row inherits through a YAML merge key (`<<: *defaults`). A sync lists each repaired row; a `wt start`, `wt stop` or launch whose write makes the repair prints `wt: LiteLLM route for <id>: api_base set`. This assumes Ollama is already running: with an `api_base` on every row, LiteLLM no longer starts it for you. **LiteLLM's own test is wider than wt's repair**: it starts `ollama serve` for any row whose model merely contains the word `ollama` and has no `api_base` — `openai/ollama-proxy`, say. wt does not fill those in, because the ollama address would be wrong for them; `wt-model litellm sync` (and `--dry-run`) instead prints `warning: row "<name>" (model <model>) has no api_base: …` on every run until you give the row one. **An `api_base: os.environ/VAR` row is checked, not repaired.** LiteLLM resolves the reference before its test, and an unset variable becomes `None` — the value it starts a server for. So sync also warns `row "<name>" … has api_base os.environ/VAR, and VAR is not set in …` when the variable is not set **for the proxy**. That is the proxy LaunchAgent's `EnvironmentVariables` (`~/Library/LaunchAgents/local.litellm.proxy.plist`; `WT_LITELLM_PLIST` overrides the path), not the shell you run wt in: a variable exported only in your shell does not reach a launchd-started proxy. wt falls back to its own environment only when it cannot ask the plist — `WT_LITELLM_RESTART_CMD` (or its legacy alias) is set, so something else starts the proxy, or the plist is missing or unreadable — and the warning says which it used. wt never rewrites such a row, since the variable may point at another server on purpose: set the variable in the plist, or write the address itself. (Variables given to launchd with `launchctl setenv` are not consulted.) A bare `os.environ/` with no name after it gets its own warning (LiteLLM reads it as no address at all). **A row written through a YAML alias is checked, not repaired, as well** (`litellm_params: *params`, `model: *model`, `api_base: *base`): wt reads through the alias to check it, and never fills a missing `api_base` there, because writing through an alias would change the row that defines the anchor. The row that defines the anchor is left alone too when the anchor is on an empty or null `api_base` itself (`api_base: &base ""`): replacing that value would remove the anchor the other rows refer to, and `config.yaml` would no longer parse. Give such a row an address by hand; a null one is in the sync's `has no api_base` warnings until you do.
- **A hand-written row is yours to keep — if its name is not a registry id.** An unmarked row under a `model_name` wt does not manage (a provider wt has no policy for, an alias, a retired backend) is never removed or rewritten, and `wt-model litellm list` shows it with OWNER `hand-written`; it stays until you delete it (retired llama.cpp rows: see [provider-artifacts.md](../reference/provider-artifacts.md)). An unmarked row named like a registry id is adopted or removed by the next sync (§2); one named like a discovered model's id is left alone, and wt writes no row of its own for that model.
- **The route name is the registry `id`; the upstream model is the registry `model_name`.** (A local model with no registry entry has one name for both: the route is `<family>/<artifact>`, the upstream model the artifact.) When the two disagree (a stale suffix on the id, a typo), the route table shows the mismatch as-is: hand-correcting the row's `litellm_params.model` no longer masks it, because sync rebuilds `model` from the registry. Fix the registry entry (guide 02 Step 3).
- **4000 is the proxy; backends live elsewhere.** `api_base` targets are oMLX `:8000`, ollama `:11434` — never `:4000` (that loops back into LiteLLM). Also: an omlx row in `model_list` doesn't mean that quant variant is loaded on the oMLX server — see guide 01 Gotchas (`llmbench provider isolate`).
- **Syntax errors take the proxy down on restart.** Validate YAML before bouncing (§3 command); a dead start shows up as repeated respawns with errors in `~/.litellm.err.log`.
- **Postgres/Redis down ⇒ proxy fails to boot.** KeepAlive turns a dead dependency into a crash loop — respawns with connection errors in the plist's `StandardErrorPath` log (`~/.litellm.err.log`, per `~/Library/LaunchAgents/local.litellm.proxy.plist`). Pre-flight with guide 01 §6's `pg_isready -h localhost` and `redis-cli ping`.

## Going deeper

- Admin UI in depth — Postgres/Redis/Prisma setup, plist template, troubleshooting: [`../reference/litellm-admin-ui-setup.md`](../reference/litellm-admin-ui-setup.md)
- LiteLLM proxy deep-dive (prefixes, `ollama_chat/` vs `openai/`, security): [`../reference/LiteLLM%20Proxy%20on%20macOS_%20Unifying%20Ollama%2C%20llama_cpp%2C%20and%20OpenRouter.md`](../reference/LiteLLM%20Proxy%20on%20macOS_%20Unifying%20Ollama%2C%20llama_cpp%2C%20and%20OpenRouter.md)
- Route ownership and reconciliation design (current, #179): `docs/superpowers/specs/2026-10-02-configured-is-exposed-design.md`; wt-owned LiteLLM management: `docs/superpowers/specs/2026-09-21-wt-litellm-ownership-design.md` (the original per-model expose design, `docs/superpowers/modelman/specs/2026-08-28-modelman-litellm-exposure-design.md`, is historical — #179 removed that flag and its commands)
- Source of the writer/policies: the provider table `wt/internal/provider/table.go` (each provider's LiteLLM mapping) and `wt/internal/litellm/` (`policy.go`, `entry.go`, `configfile.go`, `restart.go`, `service.go`) and `wt/cmd/wt-model/litellm.go`
- Benchmarks through the proxy: [05-benchmarks](05-benchmarks.md)
- When :4000 misbehaves: [08-maintenance-and-troubleshooting](08-maintenance-and-troubleshooting.md)
