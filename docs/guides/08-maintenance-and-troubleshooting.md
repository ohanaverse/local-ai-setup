# Maintenance and troubleshooting — health check, restarts, log triage, upgrades

> Use this to: keep the running stack healthy day-to-day — one health-check block, per-service restart/repair, crash-loop triage, and safe upgrades.
>
> Verified against: wt 0.1.0, LiteLLM 1.98.0, Ollama 0.33.2 on 2026-08-29 · revised 2026-10 (commands checked against `wt --help` and `llmbench --help`, not re-run live; the Sushi entries quote messages from the code and were not reproduced against a running Sushi)

## Prerequisites

- Full stack installed and initially configured per [01-initial-setup](01-initial-setup.md) — the LaunchAgents exist and load (`~/Library/LaunchAgents/`: `local.litellm.proxy.plist`, `sh.brew.postgresql@16.plist`, `sh.brew.redis.plist`; **`sh.brew.omlx.plist` is optional since the 2026-09-30 rebuild** — wt's and llmbench's lifecycle backends run `omlx start` on demand, and the rebuild omits it; `brew services start omlx` restores it if you want oMLX always-on) — llama.cpp's plist was retired 2026-09-07 (see [provider-artifacts.md](../reference/provider-artifacts.md))
- This repo checked out — `llmbench` (the `provider isolate`/`provider restore` CLI, guide 05) lives at `llmbench/`.
- Every restart command below assumes your terminal user is the one whose launchd domain owns the agents (`gui/$(id -u)`), i.e. a normal logged-in session, not an SSH-into-a-different-user session.

## TL;DR

Full health check — every answer is read-only, safe to run any time. Run it after any change; the whole block ran live on 2026-08-29 and output below is verbatim:

```bash
curl -s -m 2 http://localhost:4000/v1/models -o /dev/null -w "4000(litellm):%{http_code}\n"   # 401 = proxy up, demanding key
curl -s -m 2 http://localhost:8000/health -o /dev/null -w "8000(omlx):%{http_code}\n"         # /health — plain / gives 404
curl -s -m 2 http://localhost:11434/api/tags -o /dev/null -w "11434(ollama):%{http_code}\n"
launchctl list | grep -E 'litellm|omlx|postgresql|redis|ollama'
pg_isready -h localhost
redis-cli ping
```

```text
4000(litellm):401
8000(omlx):200
11434(ollama):200
-	0	com.ollama.ollama
96295	-15	local.litellm.proxy
80374	0	sh.brew.postgresql@16
97297	0	sh.brew.omlx
88057	0	sh.brew.redis
17810	0	application.com.electron.ollama.2312009772.2312009778.64DD861F-BA99-4B1C-A478-2478B317DA0D
localhost:5432 - accepting connections
PONG
```

Reading it fast:

- 401 on `:4000` = healthy (proxy up, correctly refusing keyless requests); 200 elsewhere.
- `launchctl list` columns are PID / last-exit-status / label. Same two keys are `true` in all four remaining plists.
- `local.litellm.proxy` shows status `-15` here because it was SIGTERMed by a `kickstart -k` earlier that day (see Gotchas — `0`/`-15` are the only healthy readings for the middle column).
- Ollama row has no PID (`-`) and no LaunchAgent plist exists for it — the `com.ollama.ollama` login item (Ollama.app) owns the daemon; the `application.com.electron.ollama.*` row appears only while the app window is open.
- Any line that differs → §1 for restart mechanics, §3 for logs.
- Looking for a `modelman` command? §6 has the `wt` or `llmbench` command for each.
- Cleaning up after modelman? §7 lists the files it left and what to check first.
- Merged branches and worktrees piling up? §9 (`wt worktrees`, `wt remove`) shows which can go and why, and removes the ones you confirm.

## Steps

### 1. After a reboot: what auto-starts, what needs a kick

Read the plists, not memory. All four launchd jobs carry both keys (verified live on 2026-08-29):

```bash
grep -A1 'RunAtLoad\|KeepAlive' ~/Library/LaunchAgents/local.litellm.proxy.plist ~/Library/LaunchAgents/sh.brew.omlx.plist
```

```text
/Users/user_name/Library/LaunchAgents/local.litellm.proxy.plist:    <key>RunAtLoad</key>
/Users/user_name/Library/LaunchAgents/local.litellm.proxy.plist:    <true/>
/Users/user_name/Library/LaunchAgents/local.litellm.proxy.plist:    <key>KeepAlive</key>
/Users/user_name/Library/LaunchAgents/local.litellm.proxy.plist:    <true/>
/Users/user_name/Library/LaunchAgents/sh.brew.omlx.plist:	<key>RunAtLoad</key>
/Users/user_name/Library/LaunchAgents/sh.brew.omlx.plist:	<true/>
/Users/user_name/Library/LaunchAgents/sh.brew.omlx.plist:	<key>KeepAlive</key>
/Users/user_name/Library/LaunchAgents/sh.brew.omlx.plist:	<true/>
```

(`postgresql@16` and `redis` plists also carry `RunAtLoad`/`KeepAlive` `true` — verified by reading those two files directly; same shape, skipped above for brevity.)

So after login: LiteLLM (:4000), oMLX (:8000), Postgres, Redis all come up on their own. KeepAlive also means **if any of them crash, launchd restarts them automatically**; a service that stays down means it is crash-looping against KeepAlive, not waiting for you (go to §3).

Ollama is the exception: **no plist exists** — the daemon is owned by the Ollama.app login item (`com.ollama.ollama`), which starts at login only if the app is enabled as a login item and launches. When :11434 is dead after a reboot, open Ollama.app and wait a few seconds.

Run `brew services list` to see which of your jobs brew considers its own (this is the trio you manage via `brew services`; LiteLLM is a hand-rolled plist outside brew):

```bash
brew services list
```

```text
Name          Status User  File
omlx          started         keith ~/Library/LaunchAgents/sh.brew.omlx.plist
postgresql@16 started         keith ~/Library/LaunchAgents/sh.brew.postgresql@16.plist
redis         started         keith ~/Library/LaunchAgents/sh.brew.redis.plist
```

Per-backend reference — commands and log paths verified against the live plists (`StandardErrorPath`/`StandardOutPath` keys) and the brew service list; only the LiteLLM restart has a measured end-to-end run (§2). All restarts are disruptive — see the UNVERIFIED note before using them blind:

<!-- UNVERIFIED — restart column not exercised in this session except the LiteLLM kickstart (measured in Steps §2). Check/log columns verified from the live plists and `brew services list` above. -->

| Backend | Check (§TL;DR) | Restart | Logs |
|---------|----------------|---------|------|
| LiteLLM :4000 | `401` curl | `wt-model litellm restart` | `~/.litellm.err.log` (+ `~/.litellm.log`) |
| oMLX :8000 | `200` on `/health` | `omlx restart` or `brew services restart omlx` | `/opt/homebrew/var/log/omlx.log` |
| Ollama :11434 | `200` on `/api/tags` | relaunch Ollama.app (no plist — launchd does not own it) | `~/.ollama/logs/server.log` |
| Postgres 5432 | `pg_isready -h localhost` | `brew services restart postgresql@16` | `/opt/homebrew/var/log/postgresql@16.log` |
| Redis 6379 | `redis-cli ping` | `brew services restart redis` | `/opt/homebrew/var/log/redis.log` |

Whole stack in one shot (post-download, post-upgrade): `uv run --directory llmbench llmbench provider restore` (from the repo root) starts ollama, oMLX and the LiteLLM proxy when they are not answering, and stops mtplx and mlx_lm_server. It leaves a service that already answers alone, so to bounce one use its restart command from the table above.

### 2. "Model missing from LiteLLM" — ordered debug flow

Worked on a model you expect on `:4000` but don't see (or a client gets 404/`model not found` for). Substitute your model's id for `<model-id>` throughout. Steps (1–3, 5–7) ran live read-only on 2026-08-29 against a then-healthy model; the outputs below are trimmed, labeled examples of what clean looks like at each stage — your ids will differ; step 4 is mutating (not run; marked UNVERIFIED); step 8 restarts the proxy — the one mutating step run, measured below.

**Step 1 — is it in the proxy at all?** Without auth you learn nothing (`401`); pull the master key from the plist env (value stays un-printed) and list model ids:

```bash
LITELLM_MASTER_KEY=$(awk '/<key>LITELLM_MASTER_KEY<\/key>/{getline; sub(/.*<string>/,""); sub(/<\/string>.*/,""); print}' ~/Library/LaunchAgents/local.litellm.proxy.plist)
curl -s http://localhost:4000/v1/models -H "Authorization: Bearer $LITELLM_MASTER_KEY" | python3 -c 'import json,sys; [print(m["id"]) for m in json.load(sys.stdin)["data"]]'
```

Output is one model id per line. Example (illustrative — your ids will differ):

```text
ollama/qwen3.8:27b-mlx
openrouter/qwen/qwen3.8-27b
```

Local-model routes appear only while that model runs — wt writes the route on start and, for omlx/mtplx/mlx_lm_server, removes it on stop. **ollama is the exception**: a pulled ollama model stays routed whether or not it is loaded (stopping it only unloads it; ollama loads it again on the next request). Present in this list but not routeable? Skip to step 5 (backend down). Absent? Continue.

**Step 2 — does `model_list` in config.yaml carry it?** config.yaml is what the proxy routes from:

```bash
grep -n 'model_name:' ~/.config/litellm/config.yaml
```

Output is one `<line>:  - model_name: <id>` row per routed model. Example (illustrative — your ids and line numbers will differ):

```text
3:  - model_name: ollama/qwen3.8:27b-mlx
12:  - model_name: openrouter/qwen/qwen3.8-27b
```

`wt-model litellm list` shows the same routing from wt's side.

Present here but absent from `:4000`? config.yaml changed since the proxy last started → jump to step 7 (restart). Absent here too? Continue.

**Step 3 — is the model on disk and running?** Ask wt's live inventory:

```bash
wt-model model list
```

Read the row for the id. STATUS `ok` means on disk, `missing` means the registry names it and no probe finds it, `new` means on disk with no registry entry (`unknown`: the provider could not be asked). RUNNING `run` or `load` means the model is serving (`load`: omlx is still loading it), which is what a local model's route depends on. Routing itself is recorded nowhere but `config.yaml` and, for local routes when database routes are on, LiteLLM's database; `wt-model litellm list` reads both back. What to do, by kind of model:

- **Local model** (omlx/mtplx/mlx_lm_server): its route exists only while it runs, so an on-disk model with no route is simply a stopped model. Start it — the route appears: `wt start <model-id>` (an `mlx_lm_server` pairing: Step 9). A model that is running with no route was started outside wt: launching it through wt, or `wt start <model-id>`, writes the route (Step 10). A model *missing from wt's picker* is a different question: wt lists only what its live probes of ollama/omlx/mtplx find — plus a running `mlx_lm_server` pairing, which has no artifact scan (a stopped one is not listed) — so a local model that is not on disk is not listed at all — download it with the provider's own tool (`ollama pull`, `hf download` into omlx's model directory, `mtplx pull` — [02-providers-and-models](02-providers-and-models.md) Step 5). Run `wt -A <agent>` and read the STATUS/RUNNING columns: a non-running local model on disk is a start row, and a model with no registry entry is listed as `new` (hidden while `-T`/`-F` is set).
- **Ollama model**: routed while it is *pulled* — `ollama list` must show it (and the daemon must be answering, or `wt-model litellm sync` leaves ollama's routes alone with a warning; a daemon that refuses the connection gets its local routes removed). A pulled ollama model with no route usually means no sync has run since the pull: run `wt-model litellm sync`. Launching the model through wt, or `wt start <model-id>`, also writes the route once the model is running (Step 10); `wt-model litellm sync` stays the fix for a client that reaches the proxy without wt.
- **Cloud model** (openrouter, or `location = "cloud"`): there is nothing to download or start — wt routes a cloud model whenever `registry.toml` configures it, so a missing route means no sync has run since it was added (a hand edit of `registry.toml`; `wt-model model add` syncs for itself) or the last sync could not build its row. `wt-model litellm sync --dry-run` tells them apart: `<model-id>: would route` for the first, a per-id error for the second (a `secret_ref` that `resolved empty`, or an empty `model_name`). If the id is not in the plan at all, its provider has no LiteLLM mapping (check `wt-model litellm providers`) — such a model is never routed.

**Step 4 — give it a route.** There is no per-model routing command (`wt litellm expose` was removed in #179). A route comes from the registry plus the model's live state, so the two moves are a start and a sync:

```bash
wt start <model-id>                     # local model: load it; the start writes its route
wt-model litellm sync --dry-run         # any model: what the next sync would route, and any per-id error
wt-model litellm sync                   # write it (restarts the proxy only if config.yaml changed)
```

```text
wt: <model-id> is running
```

A *cloud* model that is not in `registry.toml` cannot be routed by wt at all — add it first (guide 02). A *local* model needs no registry entry: one that is on disk is started by its discovered id `<family>/<artifact>` (`wt-model model list` shows them as `new`), and is routed under that id — only an `mlx_lm_server` pairing must be registered. For a local model, starting it is the durable fix: the next sync removes a stopped omlx/mtplx/mlx_lm_server model's route again.

Bad ids refuse instead — `wt: unknown model "<id>"` on stderr, exit 1 — meaning the id from Steps 1–3 never existed; fix the id, not the config.

**Step 5 — backend port actually up?** The `api_base` in the model's row points at a backend; probe the one that owns your model (both ran live, 2026-08-29):

```bash
curl -s -m 2 http://localhost:11434/api/tags -o /dev/null -w "11434(ollama):%{http_code}\n"
curl -s -m 2 http://localhost:8000/health -o /dev/null -w "8000(omlx):%{http_code}\n"
```

```text
11434(ollama):200
8000(omlx):200
```

A dead backend is a §1/§3 problem, not a config problem — fix the backend first.

**Step 6 — api_base right?** The row must point the proxy at the right port:

```bash
grep -A3 'model_name: <model-id>' ~/.config/litellm/config.yaml
```

Example (illustrative — an ollama-served row):

```text
  - model_name: ollama/qwen3.8:27b-mlx
    litellm_params:
      model: ollama_chat/qwen3.8:27b-mlx
      api_base: http://localhost:11434
```

OpenAI-compatible local backends (omlx, omlx-6bit, mtplx, mlx_lm_server) must have `api_base` ending in `/v1`, because LiteLLM's `openai/` provider appends only `/chat/completions`. Without it, oMLX answers `404 {'detail': 'Not Found'}` even though the model is loaded and `wt start`'s warmup passed. wt has written `<origin>/v1` since #168 (PR #173); a row written by an older wt is repaired by `wt-model litellm sync`.

(OpenRouter rows use `api_base: https://openrouter.ai/api/v1` and carry the key resolved from the provider's `secret_ref` — guide 04 §1.)

**Step 7 — config.yaml still valid YAML?** A hand-edit typo keeps the proxy in a crash loop (it re-reads only at start):

```bash
python3 -c "import yaml;d=yaml.safe_load(open('$HOME/.config/litellm/config.yaml'));print('model_list entries:',len(d['model_list']))"
```

Output is one line, `model_list entries: <N>`. A traceback instead means a parse error → fix it by hand (wt refuses to write a file it cannot parse, so `wt-model litellm sync` cannot repair it); once it parses, `wt-model litellm sync` rebuilds any wt row you deleted (wt does atomic, comment-preserving writes, guide 04 §1). `<N>` is however many rows `config.yaml` carries — compare it with the number of ids Step 1's authenticated `/v1/models` call returns (pipe that command into `wc -l`); after a restart (Step 8) the two should match.

**Step 8 — restart, then re-check Step 1.** The proxy reads config.yaml only at start:

```bash
wt-model litellm restart
```

If wt's own restart cannot run, the fallback is `launchctl kickstart -k gui/$(id -u)/local.litellm.proxy` ([14-litellm-install-and-configuration](14-litellm-install-and-configuration.md) section 9).

Measured live 2026-08-29 (this session): old PID `65475` → new PID `96295`; the port refused connections and answered `401` again after **7 s**. Guides 01/04 measured 9–15 s on earlier runs — plan for a ~10–20 s dead window and confirm with the Step 1 curl rather than assuming. Everything else uses the mechanics in the §1 table.

**Step 9 — omlx/mtplx/mlx_lm_server route dropped by `wt-model litellm sync`? Start the model.** (Observed 2026-09-30, rebuild session; updated for #179.) `wt-model litellm sync` has no ready gate and routes exactly the local models that are *running* at that moment — plus, for ollama, every model that is *pulled*, registered or not — and every other local model wt owns a row for loses it (sync prints a `<model-id>: unrouted` line for each; preview with `wt-model litellm sync --dry-run`). "Running" is a live probe (`wt/internal/localmodels/sources.go`); "pulled" is ollama's `/api/tags`, with the daemon fully answering (`wt/internal/litellm/syncinputs.go` `desiredLocalIDs`). Downloading an omlx/mtplx artifact does not route it. The durable fix is to start the model:

```bash
wt start <model-id>   # omlx, mtplx (and ollama); the start writes the route
# an mlx_lm_server pairing — wt has no backend for one:
uv run --directory llmbench llmbench provider isolate --solo mlx_lm_server <target> --draft <draft>
wt-model litellm sync
```

A model that is already running — one you started by hand — gets its route back from `wt start <model-id>` or from the next launch through wt (Step 10).

A model with no registry entry is routed the same way, under its discovered id `<family>/<artifact>` (`wt-model litellm sync --dry-run` lists it as `<id>: would route`). A row with OWNER `hand-written` in `wt-model litellm list` whose name equals a discovered model's id (an alias you wrote before #179, say) keeps serving that name: wt never replaces it, so delete the row from `config.yaml` if you want wt's marked row, then run `wt-model litellm sync`.

**Step 10 — the model is running, but something else started it? wt writes the route when you launch it; a client that skips wt needs `wt-model litellm sync`.** (A known gap in #179 Phase B, closed by #192.) A route is written when *wt* starts a model, or by a sync. A local model — registered or discovered — that something else started (an omlx or mtplx model you loaded by hand with the provider's own CLI, say) with no sync since is `run` in wt's picker but has no row yet. The model server checks for that: its catalog marks such a running model `routed: false` when it can ask the proxy, and a launch through wt — a `-M` pin, a launch with no pin, the picker — or `wt smoke` on it then runs a start job on the server, which writes the model's route and waits for the proxy restart before the launch goes on (a model whose routing the server could not ask about is launched as it is, never started). The check only adds that one route: it never starts or stops a model, never removes a route (a stale one is left to the next start, stop or `wt-model litellm sync`), never replaces a hand-written row whose name is not a registry model id (one named like a registry id is adopted as wt's own row, as a sync does — [04-litellm-config](04-litellm-config.md) Gotchas), and never fails the launch. A client that reaches the proxy without wt gets no such check, and until a route is written it gets the proxy's `400 Invalid model name`:

```bash
wt-model litellm list | awk '$1=="<model-id>"'   # no line = no route
wt-model litellm sync --dry-run                # expect: <model-id>: would route
wt-model litellm sync                          # writes the row and restarts the proxy; give it ~10–20 s
```

`wt start <model-id>` asks the server for the same start job. If a launch through wt still ends in `Invalid model name`, the start job's failure (on stderr, or the picker's status line) says why the route was not written; the model server's own log has the route lines. Also check `wt-model litellm list` for a `hand-written` row under that name: wt leaves it in place when the name is a discovered model's id (Step 9), and adopts it as its own row when the name is a registry model id ([04-litellm-config](04-litellm-config.md) Gotchas). One case the check cannot see: the row is listed in `wt-model litellm list` but the proxy is stale, because a restart failed or was interrupted — restart the proxy (Step 8).

### 3. Log triage

Log homes (all from live plists / on-disk checks, 2026-08-29):

| Service | Log file(s) | Notes |
|---------|-------------|-------|
| LiteLLM | `~/.litellm.err.log`, `~/.litellm.log` | two files (stderr/stdout); launchd appends — the file only grows |
| oMLX | `/opt/homebrew/var/log/omlx.log` | single file, both streams; `omlx diagnose` for install/runtime issues |
| Postgres | `/opt/homebrew/var/log/postgresql@16.log` | single file |
| Redis | `/opt/homebrew/var/log/redis.log` | single file |
| Ollama | `~/.ollama/logs/server.log`, `app.log` | app-managed; rotated as `server-1.log` … `server-5.log` |
| rec | `/tmp/local-ai-setup-rec.log` (next to `WT_REC_PIDFILE` when set) | written while wt runs `rec serve`; also `~/.local/share/rec/state/launch-server.log` for rec's own launches |
| Sushi | `/tmp/local-ai-setup-sushi.log` (next to `WT_SUSHI_PIDFILE` when set) | written while wt or llmbench runs `sushi serve` (they share the file); Sushi's own logs are under `~/.sushi/logs` |

Crash-loop recognition — with `KeepAlive = true`, a service that dies on startup is relaunched by launchd immediately, forever. Look for the signature in `launchctl list`:

```bash
launchctl list | grep -E 'litellm|omlx|postgresql|redis'
```

```text
96295	-15	local.litellm.proxy
80374	0	sh.brew.postgresql@16
97297	0	sh.brew.omlx
88057	0	sh.brew.redis
```

- **Healthy running:** a PID + `0` (or `-15` right after a kickstart — see Gotchas). E.g. the `local.litellm.proxy` row above (live).
- **Died and launchd gave up / between retries:** `-` PID with a **non-zero** status. Then:
- **Crash loop you can't see in the middle column:** a PID present but changing every time you look, with the port still dead. Tells: watch the PID (`launchctl list | grep <label>` twice a minute), or a fast-growing err log — `ls -la` the StandardErrorPath twice and compare mtime/size.

Then read the actual error:

```bash
tail -50 ~/.litellm.err.log
```

Most tail traffic on this machine is benign — e.g. the traceback shape below is what an unauthenticated scan/probe produces (every 401 in the health check lands here too) and is *not* a fault:

```text
Traceback (most recent call last):
  File "/Users/user_name/.local/share/uv/tools/litellm/lib/python3.13/site-packages/litellm/proxy/auth/user_api_key_auth.py", line 1489, in _user_api_key_auth_builder
    raise Exception("No api key passed in.")
Exception: No api key passed in.
```

Startup-fault lines worth reacting to: repeated `Error loading config`, YAML parse errors, database-connection errors (Postgres down — check `pg_isready`), or the same traceback re-printed every few seconds (looping). For the brew trio the log file is shared stdout+stderr, so `tail -50` those directly.

**`wt start rec/flint` fails?** rec has no LaunchAgent; wt spawns `rec serve` and waits on `rec status`. Check rec itself first:

```bash
rec status; echo "exit=$?"                       # one JSON line ("ready", "model", "endpoint"), exit 0; exit 1 = no instance at all
rec auth token > /dev/null; echo "exit=$?"       # the key wt reads (the row's secret_ref); never print the key itself
rec doctor                                       # rec's own hardware and installation check
tail -50 /tmp/local-ai-setup-rec.log             # what the last wt-started rec printed
```

- `rec auth token` fails: wt stops the start before spawning anything, and `wt-model model list` shows rec `partial` rather than down. wt cannot start rec until that command works (a fresh install without a key is the likely case); fix it with rec's own tools (`rec doctor`), then retry.
- `rec status` says ready with another `endpoint` than `http://127.0.0.1:11500/v1`, or with a model other than `flint`: another rec owns the machine (one instance per machine); `wt start` asks before replacing it (`--replace` answers yes), or stop it with `rec stop`.
- The start sits on "waiting for the model to load": loading takes some seconds with the port closed; the start fails with the log's tail if `rec serve` exits during the load.

**`wt start sushi/…` fails?** Sushi has no LaunchAgent; wt spawns one model-less `sushi serve` on port 12345, waits for `GET /health` to answer 200, checks the pack id against `/v1/models`, then sends a 1-token warmup request that performs the cold load (10 to 115 s; wt waits up to 400 s). Check, in this order:

```bash
sysctl -n iogpu.wired_limit_mb                  # the GPU wired-memory limit; needs >= 51934 for the shipped pack (0 means the macOS default, 75% of RAM)
curl -s http://127.0.0.1:12345/health           # 200 once a server is up, before any pack is loaded
curl -s http://127.0.0.1:12345/v1/models        # every pack Sushi can serve; "loaded": true on the one in memory
tail -50 /tmp/local-ai-setup-sushi.log          # what the last wt-started Sushi printed
ls ~/.sushi/models/beamster/                    # the pack directory on disk
```

<!-- UNVERIFIED — these commands were not run for this guide (no Sushi was started). The `/health` and `/v1/models` shapes are from the design's measurements of Sushi; the refusal and not-listed/not-loaded messages below are quoted from wt's and llmbench's code, while `503 No default model configured` and `400 exceeds ctx_size` are Sushi's own responses, taken from the design's measurements of the real server. -->

- **`iogpu.wired_limit_mb is <n> MiB but <pack> needs about <n> MiB resident; raise it with: sudo sysctl iogpu.wired_limit_mb=59000 (resets on reboot)`.** The macOS default (75% of RAM, 49,152 MiB on a 64 GB Mac) is below the 51,934 MiB the shipped pack needs. Run the `sudo sysctl` yourself; wt and llmbench only read the limit and never set it. It resets on every reboot, so run it again after one. `llmbench provider isolate sushi` refuses before it stops anything too, in its own words: `sushi: the GPU wired limit is <n> MiB but <pack> needs about <n> MiB (1.1 x its safetensors); raise the GPU wired limit with `sudo sysctl iogpu.wired_limit_mb=59000` (resets on reboot)`.
- **`port 12345 is in use by another process — stop it before starting this model`** (`PortBusyError`): something holds the port and wt cannot tell it is a Sushi it started. Also what a second `wt start` meets while the first is still loading the pack: until the pack is listed loaded, Sushi is not Running although its port is open. Wait for the first start to finish.
- **`sushi at port 12345 was not started by wt; stop it yourself`** (from `wt-model stop sushi`): a Sushi that answers on the port has no pidfile wt can verify, i.e. you started it by hand. wt signals nothing it cannot identify; stop it yourself. wt also cannot see a hand-started server's flags, so with the pack loaded `wt start` is a no-op that warns that a long prompt may be refused or truncated, and `llmbench provider isolate sushi` refuses it. `llmbench provider stop sushi` of such a server says `sushi: a server answers on port 12345 that was not started by llmbench or wt (no verified pidfile at /tmp/local-ai-setup-sushi.pid); stop it yourself` and leaves it running.
- **`<model> is not listed by sushi at <url> (it lists: <ids>); register the pack's exact id as model_name`**: the registry's `model_name` is not an id Sushi serves. Copy one of the listed ids (`beamster/Qwen3.8-Flash-Next-Sushi-STQ-2.75bpw`) into `model_name`, or `wt-model model rm` and `wt-model model add sushi <org>/<dir> --family <family>` again. A request with an unknown id that reaches Sushi anyway is answered `503 No default model configured`, not a 404.
- **`/v1/models does not list <model> as loaded`** (the end of the start): Sushi answered the warmup but the pack is not loaded, so the load failed. Read `tail -50 /tmp/local-ai-setup-sushi.log` and Sushi's own logs in `~/.sushi/logs`.
- **A failed warmup that reads like a memory refusal** (the error or the log tail mentions `out of memory`, `not enough memory`, `failed to allocate`, `wired limit`, `iogpu` and a few similar phrases) gets the wired-limit fix appended. wt adds a new line with `sudo sysctl iogpu.wired_limit_mb=59000 (resets on reboot)`; llmbench appends `; raise the GPU wired limit with `sudo sysctl iogpu.wired_limit_mb=59000` (resets on reboot)`. Check `sysctl -n iogpu.wired_limit_mb` first, then that no other large model is still resident.
- **`wt: skipping the memory check (<why>)`**: wt could not measure (pack directory unreadable, no `*.safetensors`, sysctl unreadable) and went on without the check. It is not an error; if the start then fails in the warmup, the memory-refusal hint above applies.
- **The start waits a long time in the warmup.** A cold load is 10 to 115 s, and wt waits up to 400 s before it gives up and kills the server it spawned (and only that one). Watch `tail -f /tmp/local-ai-setup-sushi.log`.
- **A prompt longer than the context gets `400 exceeds ctx_size`.** wt starts Sushi with `--ctx-size 131072`. A Sushi you started by hand may run at its own, much smaller default (4096), and wt cannot see it.
- **`sushi update` or `brew upgrade sushi` replaces the binary under a running server.** Stop it first (`wt-model stop sushi`), upgrade, start again; `bin/update/sushi` does the upgrade and refuses while a server runs. wt starts Sushi with `--no-update-check`. For a Homebrew install use `brew upgrade sushi`, not `sushi update`, which would replace the file inside brew's keg. <!-- UNVERIFIED: what an upgrade does to a running server was not tested; this is the conservative order -->

**Redaction rule:** err logs can echo API keys, `Authorization` headers, and request bodies. Before pasting any log excerpt into an issue, a repo, or an agent transcript: strip anything `sk-…`, `Bearer …`, or base64-ish that isn't obviously a path. The LiteLLM plist env values themselves never appear in these logs, but never quote plist contents either — its `EnvironmentVariables` block is the secret store (guide 01 §7).

### 4. Upgrades — one script per tool, then verify

Ten tools, one script each, under `bin/update/`: `wt`, `litellm`, `ollama`, `omlx`, `mlx-lm-server`, `mtplx`, `rec`, `sushi`, `postgresql`, `redis`. `bin/update-tools` (also `make update-tools`) runs them in dependency order — the LiteLLM store and cache first, then the model backends, then litellm which depends on those, and wt last — prints the plan, asks before touching anything (`--yes` to skip, and required when stdin is not a terminal), and ends with a summary. Every script:

- takes **`--check`** (report what is installed and whether an update is available; change no tool — `bin/update/omlx --check` does run `brew update` first, because omlx comes from a third-party tap whose answer is only as fresh as its last fetch) and **`--dry-run`** (print the exact commands; run nothing);
- prints one trailer line — `[update:omlx] updated — 0.7.0 -> 0.8.0` — which is what the umbrella's summary reads back, so a script run by hand and the sweep can never disagree. Its status is `updated` (a new version is installed), `restarted` (the version stood still but the running service was replaced with what is on disk — the normal outcome for litellm, whose proxy holds the code it imported at boot), `current` (nothing to do), `stale` (an update is available and was not applied), `delegated`, `dry-run`, `manual`, `not-installed`, or `failed` — which is also what a service that was restarted and did not answer again within 60 seconds reports, whatever the upgrade itself did;
- exits **0** for `updated`, `restarted`, `current`, `stale`, `delegated` and `dry-run`; **1** for `failed`; **3** for `manual` and `not-installed` ("nothing attempted, a human should act" — an app-managed tool, or one that is not installed). Only an exit 1 fails a `bin/update-tools` run.

Start with the two modes that change no tool:

<!-- run live, 2026-10-11; the versions printed are whatever is installed at the time, not a fixed inventory -->
```bash
bin/update-tools --check      # what is installed, and whether anything is newer
bin/update-tools --dry-run    # exactly what a real run would execute
```

**wt** — `bin/update/wt`. Rebuilds and reinstalls over the PATH copy (`~/.local/bin/wt`) through `make -C wt install`, which is not just a `go build`: it builds `wt/bin/wt-session`, `wt/bin/wt` (the same binary under two names) and `wt/bin/wt-model`, re-seals each ad-hoc code signature, copies `bin/*` into `~/.local/bin`, and **re-seals each copy again**. An install that predates the `wt-model`/`wt-session` split (only `~/.local/bin/wt` exists there) gains `wt-session` and `wt-model` with one `make -C wt install`; until then `bin/update/wt --check` reads it as stale and names each missing binary, `wt-model` included (modeltiers reads its inventory through `wt-model model list --json`, so an install without it is not current). Both seals matter — a stale or drifted signature is rejected by AMFI with "Taskgated Invalid Signature" and the binary is SIGKILLed on launch (exit 137), and a copied binary needs its own seal because `cp` does not reproduce one AMFI accepts. The script deliberately does **not** `git pull`: this checkout is shared with wt's own worktrees, and an unattended pull that moves `main` under a working tree is not something an update script should spring. Pass `--pull` to opt in.

```bash
bin/update/wt --check    # installed version, and whether any source file is newer
bin/update/wt            # rebuild + reinstall from the current checkout
```

The binaries can also update themselves: `wt update [--check] [--yes]` and `wt-model update [--check] [--yes]` run `make install-all` from the checkout they were built in (`wt-model update` then offers `wt-model restart`), and on a client installed by `install.sh` `wt update` runs that ref's installer instead. `wt version` and `wt-model version` show what is installed (and, for `wt`, how it compares with the model server). Reference: `wt/docs/wt-update.md`.

A `wt-model serve` that was running keeps the old build until `wt-model restart`.

Upgrading wt across #179 (the `wt_managed` route marker)? Read [04-litellm-config](04-litellm-config.md) §2 *Upgrading from a pre-#179 wt* and *Upgrading to discovered local models (#179 Phase B)*, and run `wt-model litellm sync --dry-run` before the first `wt-model model add|edit|rm`, `wt-model model init` or `wt-model cloud-sync` triggers the first real sync.

**Gotcha (verified on the author's machine, 2026-08-29):** `go env GOPATH` was `$HOME/.asdf/installs/golang/1.26.7/packages` (asdf-managed), so a fresh binary built without `-o` lands in `…/packages/bin/wt` — but `which -a wt` resolves **only** to `~/.local/bin/wt` (the repeated identical lines in `which -a wt` output are PATH repeats of the same binary, not four installs), because `~/.local/bin` comes first in PATH and the asdf packages `bin` dir carries no `wt` at all (checked: `ls "$(go env GOPATH)/bin/wt"` → `No such file or directory`). A binary built into GOPATH therefore leaves the stale `~/.local/bin/wt` answering `wt` — exactly what guide 06's "the installed binary is STALE" caveat describes, and why `bin/update/wt` goes through `make install` (which copies over the shadowing file) rather than a bare `go build`. If you build by hand instead, build straight over the shadowing copy or delete the stale one, then re-check `which wt`, `wt --version` **and** `ls -la` the file mtime.

Verify — `wt --version` ran live, 2026-08-29:

```bash
wt --version
```

```text
wt 0.1.0
```

**LiteLLM** — `bin/update/litellm`. Three steps, because LiteLLM's env holds more than the package: upgrade the tool, regenerate the Prisma client, kick the proxy. The script reads `~/.local/share/uv/tools/litellm/uv-receipt.toml` first — `uv tool upgrade` changes the env in place, keeping the venv, extras and Python the receipt records and removing any package added by hand — and if that receipt does not name `proxy`, `extra-proxy` and Python 3.11 it takes the reinstall form instead (`--reinstall` forces that path when the receipt looks fine but you want it rebuilt anyway). It honours `WT_LITELLM_RESTART_CMD` (legacy `MODELMAN_LITELLM_RESTART_CMD`) for the restart, else runs `wt-model litellm restart`, falling back to the launchd `kickstart -k` only when no `wt-model` on PATH has that command (it asks `wt-model litellm --help`; the restart moved there from `wt litellm` in phase 4 stage 2); `--no-restart` leaves the proxy alone. The command runs with its output captured and printed afterwards, not attached to the terminal, so one that leaves the proxy running in the background cannot hold the sweep open. A proxy that does not answer within 60 seconds of the restart ends the script in `failed`. It finds the Prisma schema by globbing the tool env (`lib/python3.*/site-packages/litellm/proxy/schema.prisma`) instead of assuming a Python version — `uv tool upgrade` mutates that venv in place, and the interpreter there has been 3.11, 3.13 and 3.14 on this machine. Because the proxy holds the code it imported at boot, an upgrade you ran from another terminal is not live until this script kicks it: that case reports `restarted` — the version stood still, the process did not — where `--no-restart` reports `current`.

```bash
bin/update/litellm --check      # installed version, plus whether uv sees an update
bin/update/litellm --dry-run    # the upgrade, the prisma generate, the restart
```

```bash
litellm --version
curl -s -m 2 http://localhost:4000/v1/models -o /dev/null -w "%{http_code}\n"   # 401 = proxy alive
```

```text
LiteLLM: Current Version = 1.105.0
401
```

Two things upgrade can break (guide 01 §6/§7):

1. **Prisma can be removed or left stale** — a reinstall re-creates the env outright, and an in-place `uv tool upgrade` replaces each package whose version changes (run against a scratch tool on uv 0.12.21, 2026-10-10; not against LiteLLM). The proxy needs `prisma` + `prisma-client-py` (verified present in `~/.local/share/uv/tools/litellm/bin/`) and the client generated from LiteLLM's schema for the Postgres-backed Admin UI. After any `uv tool upgrade` **or** `uv tool install --force --reinstall --python 3.11 'litellm[proxy,extra-proxy]'` (the nuclear fallback, with the extras and Python of guide 01 §1: bare `litellm[proxy]` drops Prisma; `--force`/`--reinstall` flags verified via `uv tool install --help`), re-check:

   ```bash
   ls ~/.local/share/uv/tools/litellm/bin/ | grep prisma
   ```

   ```text
   prisma
   prisma-client-py
   ```

   Both names listed is not the whole check: the generated client lives inside the tool env too, and it is built from the schema of the LiteLLM that was installed when it ran, so re-run guide 01 §6's `prisma generate` after any upgrade or reinstall, then kickstart the proxy. Empty → Prisma was not installed through the `extra-proxy` extra (an upgrade removes a hand-installed copy); reinstall with the command above first. `bin/update/litellm` does all three — upgrade, `prisma generate`, restart — and repairs a missing Prisma by falling back to the reinstall form on its own.

2. **The proxy must be restarted after upgrade + any config change** — `wt-model litellm restart`, which lets a request in flight finish before the proxy goes down and — when a LiteLLM url is configured — waits for it to answer again, or the forced `launchctl kickstart -k gui/$(id -u)/local.litellm.proxy`, which cuts that request off after 5 seconds (§2 step 8 for the measured recovery). An upgrade with no restart leaves the proxy serving the old code from the new env; `bin/update/litellm` restarts by default for exactly that reason, with `wt-model litellm restart` (the forced form only when no `wt-model` on PATH has it).

**Ollama** — `bin/update/ollama`. It is the app (`/Applications/Ollama.app`, a `com.ollama.ollama` login item), not a brew service and not a plist, and it has **no CLI update path** — `ollama --help` lists `serve`, `create`, `show`, `run`, `stop`, `pull`, `push`, `signin`, `signout`, `list`, `ps`, `cp`, `rm`, `launch` and nothing else. So the script cannot upgrade it; what it does is answer whether opening the app is worth your time: it prints the installed version, the app bundle's version, whether `/usr/local/bin/ollama` is still a symlink into the bundle, whether the daemon answers, and the latest published release (best-effort — `--no-network` skips that, and an unreachable network reports `latest: unknown` rather than failing). Update through Ollama.app's own flow, or re-download from ollama.com, then re-run it.

The symlink check is the one real trap, and it is the same failure as wt's in a different costume: `ollama` is a symlink into the app bundle, so the CLI version always tracks the app — but if that link is ever replaced by a copied binary, the CLI keeps answering with the old version while the app updates underneath it.

```bash
ollama --version
curl -s -m 2 http://localhost:11434/api/tags -o /dev/null -w "%{http_code}\n"
```

```text
ollama version is 0.40.3
200
```

**MTPLX** — `bin/update/mtplx`. Also an app (`/Applications/MTPLX.app`), for the same reason and with the same shape of answer, except that MTPLX publishes a Sparkle appcast (`SUFeedURL` in its `Info.plist`), so the script reads the released version straight from that feed instead of guessing. `mtplx --help` has no update subcommand, and the `mtplx` on PATH is a shim that execs the venv the app maintains under `~/Library/Application Support/MTPLX/runtime-venv` — update by opening the app. Note that mtplx bundles its own `mlx_lm`, and that one is **not** what this stack serves with (see below).

**rec** — `bin/update/rec`. rec is one self-updating binary (`~/.local/bin/rec`), so the script reports the installed version (`rec --version`) and the latest GitHub release of `recursive-oss/rec` (best-effort; `--no-network` skips the lookup and ends in `manual`), and when a newer one exists runs `rec update -y`, then reads the version again (`updated`, `failed` if it did not move, or `manual` if either version cannot be read). It refuses to replace rec under a running server: when `rec status` reports `"ready":true` it ends in `manual`, telling you to stop rec first (`wt-model stop rec`) and rerun, and changes nothing. `--check` reports `current`, or `stale` when a newer release exists (a running server does not matter to it, since it changes nothing; `manual` only when the latest release or the installed version cannot be read); `--dry-run` prints `rec update -y`. Not installed (`rec` not on PATH) is `not-installed`. The weights and the key under `~/.local/share/rec` are rec's to manage; the script never touches them.

```bash
bin/update/rec --check     # installed version, and whether a newer release exists
wt-model stop rec                # if a rec server is running
bin/update/rec             # rec update -y
```

**Sushi** — `bin/update/sushi`. Sushi is one binary, and the script picks the update path from how it was installed. A Homebrew install (`brew list --formula sushi` succeeds; this machine's `sushi` links into the Cellar) is upgraded with `brew upgrade sushi`; `beamivalice/tap` is a third-party tap, so `--check` runs `brew update` first, as `bin/update/omlx` does. A standalone binary uses `sushi update` (checks the SHA-256 and code signature, keeps the old install as `<install>.previous`). Either way it refuses to replace sushi under a running server: with a `sushi serve` running it ends in `manual`, telling you to `wt-model stop sushi` and rerun, and changes nothing; Sushi's own `--force` is not used. There is no service to restart, since wt starts Sushi on demand, and the packs under `~/.sushi/models` are not touched. `--check` reports `current` or `stale`; `--dry-run` prints the command; `--no-network` ends in `manual`. Not installed is `not-installed`. <!-- UNVERIFIED: the `--check`/`--dry-run` paths and the current/stale/updated/manual outcomes were run on this machine (sushi 1.4.1, which was current), and the update itself with a fake `sushi` and `brew` on PATH, not a real upgrade. The wording of `sushi update --check` for an out-of-date install has not been seen, so the standalone path treats any answer other than "up to date" as an available update. -->

```bash
bin/update/sushi --check    # installed version, and whether a newer release exists
wt-model stop sushi               # if a sushi server is running
bin/update/sushi            # brew upgrade sushi (or sushi update when not brew-installed)
```

**mlx_lm_server** — `bin/update/mlx-lm-server`. There is nothing to upgrade here: mlx_lm is not a dependency of this repo, no `mlx_lm.*` console script is on PATH, and the only working copy belongs to the versioned omlx keg (`/opt/homebrew/Cellar/omlx/<version>/libexec/bin/mlx_lm.server`), built against that keg's pinned Python and mlx versions. `bin/lib/mlx-lm-resolve.sh` is the one place that knows how to find it, and it deliberately does not fall back to a bare `command -v`, because nothing else on the system is guaranteed to work. So `brew upgrade omlx` is what moves mlx_lm, and this script's job is to make that visible and to catch a resolution that has broken before an llmbench isolation fails somewhere less legible. It reports the resolved binary, the keg and version it came from, and the `mlx-lm` distribution inside it — then exits `delegated`, because `bin/update/omlx` already ran in the same sweep.

**brew-managed tools** — `bin/update/omlx`, `bin/update/postgresql`, `bin/update/redis`: upgrade the formula, then restart the affected service if anything was upgraded. `brew upgrade` does not restart services it was not asked about, so the restart is explicit in each script — and skipped when brew had nothing to install, so a run over a current machine does not bounce postgres, redis and omlx (unloading every model in its pool) for nothing. `--no-restart` skips it always; `--restart` forces it, which is how to put a keg you upgraded by hand into service. Do not skip that after a hand upgrade: a `brew upgrade omlx` run on its own leaves the running server on the code it started with, now with its files replaced underneath it. A restarted service that does not answer within 60 seconds ends the script in `failed`. Verify after with the versions command; new numbers should appear, the TL;DR block must be green again, and `brew services list` should still read `started` for omlx/postgresql@16/redis.

**Every request answers HTTP 400 after an upgrade?** Restart the server before looking at the models. Observed 2026-10-26: omlx was upgraded by hand to 0.7.2 while the previous day's server kept running, and every chat request, for every model, answered `Chat template error: unicode-escape` within milliseconds of the model loading; `bin/update/omlx --restart` cleared it. `llmbench provider isolate` now stops such a warmup after ten identical 400s instead of polling for 600 s ([05-benchmarks](05-benchmarks.md)).

```bash
brew list --versions omlx postgresql@16 redis
```

```text
omlx 0.7.0
postgresql@16 16.15_1
redis 8.10.2_1
```

Three things each script encodes:

- **redis builds from source by default.** The redis bottle pour fails on `redisearch.so` on this machine (`Errno::EPERM` reading the Mach-O), so `bin/update/redis` runs `brew upgrade --build-from-source redis`. Pass `--bottle` for the fast path once the bottle is known good again.
- **postgresql@16 only ever moves within major version 16** — a Homebrew data directory is only readable by the major version that created it, so a jump to 17 is a manual `pg_upgrade` with the service stopped, which is exactly why no script here will do it silently.
- **omlx carries mlx_lm.** Upgrading the keg moves the `mlx_lm.*` tools that `bin/mlx-quantize` and the `mlx_lm_server` provider resolve (guide 10), so an omlx upgrade is also a quantization-tooling upgrade.

### 5. Benchmark leftovers — restore the stack, recognize residue

After any benchmark work (guide 05), make sure the stack was restored. `llmbench run` isolates and restores internally (in a `finally`), so a completed clean run leaves nothing behind — manual restore is needed when you called `llmbench provider isolate` by hand, or the run was hard-killed (SIGKILL/SIGTERM; Ctrl-C still restores):

<!-- UNVERIFIED — restarting live services; not run in this session (this host currently has omlx down on an unrelated Xcode-CLT license gate, which would make a live restore hang/fail for reasons unrelated to this doc). Output below is read from the CLI's source (`src/llmbench/providers/lifecycle/cli.py::restore_cmd`), not captured from a live run: -->

```bash
# from: ~/github/ohanaverse/local-ai-setup/llmbench
uv run llmbench provider restore
```

```text
restored providers
```

(`--json` instead prints the `{"provider": "restore", "model": "", "direct_url": "", "ok": ..., "error": ...}` envelope.) It restarts ollama, omlx and the LiteLLM proxy in parallel, skips the ones already answering, and exits 1 if any fails to come back. It also stops a running mtplx model and a running mlx_lm_server pairing: neither is part of the standing baseline, and a stop that fails is only a warning.

**Isolation residue fingerprint:** after a benchmark (or a hard-killed run), the two local backend ports answer — `4000(litellm):401` still answers, :11434 always answers 200 (the ollama daemon stays up; `ollama ps` is header-only unless an ollama isolation loaded a model), and the isolated target is whichever of :11434/:8000 is alive; only the non-isolated one goes dark. For an `ollama` isolation: :11434 answers with a loaded row in `ollama ps` (that's the residue) while :8000 refuses — the healthy stack's `ollama ps` prints the bare header only (run live, 2026-08-29). For an `omlx` isolation: :8000 answers while `ollama ps` is header-only. Cure: `uv run llmbench provider restore`, then re-run the TL;DR block.

<!-- UNVERIFIED — the residue states above were not induced in this session (inducing them means stopping live backends); the detection commands and the loaded-header `ollama ps` output are the same ones verified live in the healthy state (header only, no rows). -->

### 6. Where modelman's commands went

modelman, the Python model manager this repo used to ship, was retired into
`wt` and deleted. `uv run --directory modelman modelman` fails because the
directory is gone; that is expected. Each thing it did:

| modelman | Now |
|---|---|
| TUI (`a`, `e`, `d` keys) | `wt-model model` (the Models tab), or `wt-model model add\|edit\|rm` |
| `start` with no argument | `wt-model model list` |
| `start <id>`, `stop <id>` | `wt start <id>`, `wt stop <id>` |
| `stop --all` | `wt-model stop --all`, and for a running `mlx_lm_server` pairing, which wt does not stop, `uv run --directory llmbench llmbench provider stop mlx_lm_server` |
| `start <mlx_lm_server pairing>` | `uv run --directory llmbench llmbench provider isolate --solo mlx_lm_server <target> --draft <draft>`, then `wt-model litellm sync` to route it |
| `stop <mlx_lm_server pairing>` | `uv run --directory llmbench llmbench provider stop mlx_lm_server`, then `wt-model litellm sync` to drop its route |
| `sync` | `wt-model model init` for provider rows; nothing for state — wt probes disk and servers each time |
| `refresh-prices`, `ollama-catalog sync` | `wt-model cloud-sync` |
| `usage report` | `wt usage` (was `wt stats` until 2026-11-28, now retired) |
| `usage report --days N`, the Markdown report, its Reconciliation sections and "Last wt launch" line | dropped — `wt usage --since DUR`, `wt usage --json` report spend by alias and served model instead ([07-usage-and-spend](07-usage-and-spend.md)) |
| `litellm …` | `wt-model litellm …` (`status` and `set` also as `wt litellm …`) |
| `benchmark …`, `provider …` | `uv run --directory llmbench llmbench …`, `… llmbench provider …` |
| `migrate`, `delete-family`, TUI `r` (download, delete), `l`, `s` | dropped — download with the provider's own tool (guide 02 Step 5); `wt start` and `wt stop` cover `l` and `s` (`wt litellm on\|off`, which covered routing, are retired stubs since 2026-11-15: every session routes through the model server) |

**Where each command runs.** Host commands are `wt-model`'s: `wt-model model …`, `wt-model cloud-sync`, `wt-model litellm …`, `wt-model served|warm`, `wt-model stop <provider>|--all`, `wt-model restart`, `wt-model setup`, and the Models tab of `wt-model model`. They read and write `registry.toml` and LiteLLM's `config.yaml` on the machine they run on; run them where `wt-model serve` runs ([13-deployment-use-cases](13-deployment-use-cases.md)). Everything else is a session command (`wt`) and runs anywhere a model server is configured under `[model-server]`: a launch, `wt start`/`wt stop <model>`, `wt job`, `wt smoke`, `wt model list --server`, `wt usage` and the cleanup commands ([wt-session.md](../../wt/docs/wt-session.md), "Moved to wt-model"). Under `wt`, the moved names (`model init|add|edit|rm`, `served`, `warm`, `cloud-sync`, `litellm sync|list|providers|restart`, `stop <provider>|--all`) only point at `wt-model` and exit 1; `wt litellm status|set` stay as twins of `wt-model litellm status|set`. The proxy url/key is the `~/.config/wt-model/` home's (set with `wt-model litellm set --url URL --api-key KEY`), the `[litellm]` table of `config.toml` its read-only fallback.

llmbench is not installed on `PATH`. Where wt prints a command that starts
with `llmbench provider …` (the start hint of a stopped pairing, the text of
`wt-model stop --help`), run it from the repo root with
`uv run --directory llmbench` in front, as in the table.

`MODELMAN_REGISTRY`, `MODELMAN_LITELLM_CONFIG`, `MODELMAN_LITELLM_RESTART_CMD`
and `MODELMAN_LITELLM_DATABASE_URL` still work: wt reads each after its `WT_`
name. `MODELMAN_BENCHMARK_WORKLOAD` and `MODELMAN_AGENT_DEBUG` still work in
llmbench, after `LLMBENCH_WORKLOAD` and `LLMBENCH_AGENT_DEBUG`. No other
`MODELMAN_*` variable is read by anything.

### 7. Files modelman left behind

Nothing reads these any more: neither `wt` nor `llmbench` opens any of them,
and wt never deletes them. Remove them by hand when you are ready. **Some of
them hold a secret:** do not `cat` them in a shared terminal or paste them
into an issue.

| File | Holds a secret? | What it was |
|---|---|---|
| `~/.config/local-ai/modelman.toml` | **Yes** — its `[litellm]` table has the LiteLLM API key | modelman's per-machine state |
| copies of it that you or an old runbook made (`modelman.toml.bak-*`, or any other name) | **Yes**, the same key | hand-made backups; modelman never wrote one, so check each name before deleting |
| `.modelman.toml.*.tmp` (the name starts with a dot) | **Yes**, the same key | left by a modelman write that crashed; usually absent |
| `~/.config/local-ai/config.yaml` — modelman's legacy file, **not** LiteLLM's `~/.config/litellm/config.yaml` | Check: `grep -c -i 'api_key\|secret' ~/.config/local-ai/config.yaml` (a number above 0 means treat it as one) | provider types from before `registry.toml` |
| `~/.config/local-ai/settings.yaml` | No | the TUI's theme |
| `~/.config/local-ai/families/` | No | per-family variants and download markers from before `registry.toml` |
| `.registry.toml.*.tmp` (the name starts with a dot) | No | left by a modelman write of the registry that crashed; usually absent |

**Leave these alone**, in the same directory, because they are in use:

- `registry.toml` — the model list wt and llmbench read.
- `registry.toml.lock` — the lock wt takes before it writes the registry.
- `registry.toml.<random>.tmp`, with **no** leading dot — a wt write in
  progress.
- `benchmarks/` and everything in it, `benchmarks/latest.toml` included —
  llmbench's results and its latest-run pointers.

**Where the files are.** The paths above are the defaults. If you ran
modelman with `XDG_CONFIG_HOME` set, `modelman.toml` (and `registry.toml`)
are under `$XDG_CONFIG_HOME/local-ai/` instead, while `settings.yaml`,
`config.yaml`, `families/` and `benchmarks/` stay under `~/.config/local-ai/`.
A `MODELMAN_STATE` export in your shell profile named yet another place for
`modelman.toml`: look there too, then delete the export. Nothing reads that
variable now, llmbench included.

Before deleting anything, three checks:

```bash
ls ~/.config/local-ai/registry.toml             # the model list wt uses
wt litellm status                               # the proxy url/key wt holds (the ~/.config/wt-model/ home)
ls ~/.config/local-ai/benchmarks/latest.toml    # llmbench's latest-run pointers
```

- **No `registry.toml`** (a machine that never ran `modelman migrate`):
  modelman's `config.yaml` and `families/` are the only record of your
  models, and nothing imports them any more. Read the model names out of
  them and add each with `wt-model model add`
  ([02-providers-and-models](02-providers-and-models.md) Step 1) before you
  delete the two.
- **`wt litellm status` prints `url: (unset)` and you do route through
  LiteLLM:** wt has no copy of the proxy's url and key. wt used to read the
  `[litellm]` table of `modelman.toml` as a fallback, and copied it into
  `~/.config/agent-wt/config.toml` the first time it ran, on or after
  2026-09-21, with a `config.toml` that had no `[litellm]` table. A machine
  with no `config.toml`, or one where wt has not run since that date, never
  got the copy, and wt no longer reads the old file. Until you restore it,
  the model server (`wt-model serve`, which reads that pair on its machine)
  cannot reach the proxy. Take the URL and key from the `[litellm]` table of
  `modelman.toml` and run `wt-model litellm set --url URL --api-key KEY` on
  the machine that runs the model server. It writes
  `~/.config/wt-model/config.toml` and the 0600 `litellm.key` beside it,
  creating them if they do not exist; run `wt litellm status` again to see the
  url and `api_key: ***` with the key's last four characters. There is no
  routing switch to turn on: every session routes through the model server
  ([wt-session.md](../../wt/docs/wt-session.md)), and `wt litellm on` is a
  retired stub that exits 1. The key is on the command
  line, the only form wt offers, so it lands in your shell history: start
  the line with a space if your shell is set to skip such lines
  (`HISTCONTROL=ignorespace` in bash, `setopt HIST_IGNORE_SPACE` in zsh), or
  remove the line from the history file afterwards.
- **No `latest.toml`, and you want `--latest` to keep finding a run you made
  through modelman:** llmbench no longer falls back to `modelman.toml`, so
  `--latest` answers `error: no latest run recorded` (or `… agent run …`,
  `… eval run …`). Copy the four keys of the old file's `[benchmarks]` table
  (`last_run`, `last_run_dir`, `agent_last_run`, `eval_last_run`) into
  `latest.toml` as top-level keys. The results themselves are untouched
  either way, and a new run writes the file by itself.

Then:

```bash
ls -la ~/.config/local-ai/        # see what is there first
# modelman.toml moves with XDG_CONFIG_HOME — see "Where the files are" above
rm "${XDG_CONFIG_HOME:-$HOME/.config}/local-ai/modelman.toml"   # the one holding the key
rm ~/.config/local-ai/settings.yaml
rm -r ~/.config/local-ai/families
rm ~/.config/local-ai/config.yaml       # modelman's legacy file, after the check above
```

Delete each backup copy and each dot-prefixed `.tmp` file by its own name
once you have read the listing; do not use a wildcard in this directory,
which also holds `registry.toml`.

In each checkout of this repo, `git pull` removes modelman's tracked files
and leaves the untracked ones (`modelman/.venv`, caches). If
`git ls-files modelman | wc -l` prints `0`, remove the directory:
`rm -r modelman`.

### 8. Keeping slot profiles current

Slot profiles (`~/.config/wt-model/slot-profiles.toml` on the model host, [06 §10](06-wt-agents-and-models.md)) go stale: a model leaves the registry, a profile stops being launched, a better model appears. The project skill `wt-manage-slot-profiles` (`.claude/skills/wt-manage-slot-profiles/`) walks through it in Claude Code: it refreshes modeltiers when stale, offers to remove unused profiles, proposes better models per profile and confirms every write. Ask Claude to "manage my slot profiles" from this repo.

The skill needs the model host: the writes are `wt-model profile slots` commands, which run there (a session's `wt profile slots add|set|rm|repoint` only points to them). The commands it runs, which you can also run yourself:

```bash
wt profile slots usage                       # launches per profile over 1/7/30 days, last launch, comment
wt profile slots candidates [--near <model-id>]   # registry models ranked by score and price
wt-model profile slots set <name> --slot <slot>=<model-id>   # on the host
wt-model profile slots rm <name>                             # on the host
wt smoke                                     # prove a changed profile's models answer
```

Each write keeps a backup in `~/.config/wt-model/backups/` (the newest 20) and is validated before it replaces the file; `wt-model profile list` shows the result on the host and `wt profile list` the served copy on a session. Candidate scores are only as current as `scores.toml`: refresh with `uv run --directory modeltiers modeltiers run` ([12-model-tiers](12-model-tiers.md)). Full reference: [wt/docs/wt-agents/slot-profiles.md](../../wt/docs/wt-agents/slot-profiles.md#managing-the-file).

### 9. Cleaning up worktrees and branches

After a few PRs merge, run `wt worktrees` (`wt worktree` is the same command) from anywhere inside the repository to see which worktrees, local branches and remote branches can go, and why:

```bash
wt worktrees                   # tick list on a terminal; text through a pipe or with --plain
wt worktrees --fetch           # fetch every remote first (the terminal list does not fetch when it opens)
wt worktrees --no-fetch        # skip the `git fetch --prune` that --json, --plain and a pipe run on every remote first
wt worktrees --json            # one JSON document (docs/contracts/cleanup-list.schema.json; read its `notes` too)
wt worktrees --min-age 30m     # how old a branch at or behind main must be to count as merged (default 10m)
```

wt puts a worktree at `<repo>/.worktrees/<branch name with / and other path characters flattened to ->` (`feature/x` gets `.worktrees/feature-x`), so that is the path `wt remove` and `wt rescue` take; the branch name works as a target too. On a terminal the list has no headings: the root comes first, then the local worktrees and branches together by name, then the remote branches. The primary checkout, the default branch and held worktrees are rows too. A row's line carries only the badges that warn (`dirty`, `unpushed`, `upstream gone` on a row that is not proven; a root off the default `origin/HEAD` names, or detached, carries a drift badge), and everything else about the row is on its detail screen — press `i` on it for the full path, the branch, the PR's number and state, the session holding it, its age, the commits and files only it holds, and why the verdict is what it is. A remote ref folds into a local row only when it is that branch's own upstream (or `origin/<name>` when the branch has no upstream): the terminal list shows it as that row's upstream, not twice, while `upstream/foo` beside a local `foo` that tracks `origin/foo` stays its own row. On a terminal the list does not fetch when it opens — `--fetch` fetches every remote first and the list's `F` fetches while it is open — and it shows every remote's branches; `--plain`, `--json` and a pipe fetch first (each unless `--no-fetch`). Every row's verdict is one of the four below (`--plain` groups by them; the default branch's own rows — local and `origin/<default>` — sit in a separate `THE DEFAULT BRANCH` group ahead of the four, apart from the removal verdicts), each saying why:

On a terminal each row is one table line: a session digit (how many running wt sessions hold that worktree; the session doing the selecting never counts itself), then the columns `WORKTREE BRANCH PR# DIFF IGN STATUS VERDICT`, with the row's warning badges after the verdict. `PR#` holds the PR and its state (`#383 merged`; `?` when the lookup could not answer; blank when there is no PR; `-` while the row is pending). `VERDICT` is one short word: `safe` (proven merged), `check` (less sure), `work` (work that exists nowhere else) or `locked` (nothing can be done with it — its detail screen says why), `-` while the row is still being read. `DIFF` is the uncommitted change counted diffstat-style (`+99/-55`: staged and unstaged lines plus non-ignored untracked files; `+0/-0` for a clean worktree, `-` when it could not be read, is over the caps or includes a binary, unreadable or non-regular file, whose lines cannot be counted; git-ignored files never count), `IGN` the ignored entries (a wholly ignored directory counts once), and `STATUS` is `clean`, `dirty`, `in main` (the whole uncommitted change-set is already in `origin/<default>`), `conflicted`, or `-` (unreadable, or no worktree to read). A narrow terminal takes the table down a ladder, each step only when the one before does not fit: `IGN`, `STATUS`, `DIFF` and `VERDICT` drop, in that order; then the PR cell loses its state word (`#383`, not `#383 merged`); then `WORKTREE` and `BRANCH` merge into one `NAME` column showing the worktree (the branch for a row with none); then `NAME` is cut with a trailing `…`, never the PR number. The detail block under the list names, for the highlighted row, whatever the table does not draw: `+N/-N · N ignored` (or `N ignored` alone), `status …`, `verdict …`, `PR #3 open` (or `PR lookup unknown`) and, once merged, `branch …` (plus `name …` when `NAME` is cut, since the rule line above the detail is cut at the same width). The list paints its names from the cheap git calls at once and fills the verdicts, counts and PR lookups behind the first paint — while that runs the removal keys (`enter`, `x`, `d`, `o`, `r`, `R`) are unavailable and come back with the fill (launching, the filter, `n`, `F` and `q` work throughout). The key footer sits on the terminal's last line, and a single step up or down past either end of the row list wraps onto the other (paging still stops at the ends).

- **PROVEN MERGED**: its content is in `origin/<default>` (same commit, ancestor, matching trees, a merge that adds nothing, a change-set that reverse-applies onto it — evidence `changes-in-base`, how a squash merge reads as merged after the default branch later edited the same file, and why a later revert never proves — or a merged PR at that tip) and nothing else holds it, or a clean worktree whose commits a `wt rescue` record keeps (evidence `rescued`, reason `preserved`; see below). Only these start ticked.
- **LOOKS MERGED, LESS SURE**: a hint without a proof (patch-equivalent commits only, a PR state `gh` could not answer), or a proof plus a soft issue such as ignored files that would be lost (`.env`, `.venv`), a branch younger than `--min-age`, or a never-pushed branch whose commits undo each other (it matches the base only because it changes nothing overall, and its commits exist nowhere else).
- **HAS WORK THAT EXISTS NOWHERE ELSE**: unpushed commits, uncommitted or untracked files, detached commits, or an open PR. Unpushed or detached commits that a `wt rescue` record keeps do not put a clean worktree here; uncommitted or untracked files do too, unless a record holds them exactly (then the row is less sure, see below).
- **IN USE / LOCKED**: cannot be removed: the primary checkout, the directory you are in (remove that worktree from the repository root or any other directory: the refusal says so), a locked worktree, one that contains another worktree, a rebase or merge in progress, a registered model artifact under it, or an open PR on an `origin` branch or one that targets it (a hard stop; `hard_stop` in the JSON). A local branch or worktree with an open PR is not here: it is unique work (above), removable with `--accept-loss` and `-D`. A held session (another wt launch in that checkout) and the default branch are floors, not hard stops: the row reads less sure and `wt remove` needs `--accept-loss` (and `-D` for a branch not proven merged).

An unknown pull-request state (`gh` missing, signed out or offline) is also a floor: the row's `PR#` column shows `?` and the row is at best less sure, because a merged PR is part of the proof. A repository whose `origin` is not on GitHub is exempt, and so is one wt does not recognise as github.com (an ssh host alias, an `insteadOf` short form, GitHub Enterprise): it counts as having no pull requests, so no PR state floors its rows. In the JSON a folded remote ref appears as the local row's `upstream` and is still listed as its own row. `--json` and `--plain` list `origin`'s branches and those of remotes a local branch tracks; the terminal list shows every remote's branches.

On `--json`, `--plain` and a pipe the fetch runs `git fetch --prune` for every remote (`origin` first, the others at the same time) and never prompts: git's prompts are off and ssh runs in `BatchMode` (unless you set `GIT_SSH_COMMAND` or `core.sshCommand`, which wt leaves alone). A remote that would ask for a passphrase or a password therefore fails at once instead of waiting; the header names the failed fetch, the list is still produced and the rows are judged as of the last fetch (load the key into `ssh-agent`, or fetch by hand, and run it again). The terminal list's own fetches (`--fetch`, the `F` key) run the same per-remote fetch (`origin` 120s, the others 30s) at the repository's root, and the header names each remote's result. Details: [wt/docs/wt-cleanup.md](../../wt/docs/wt-cleanup.md).

Listing removes nothing: apart from the fetch, which updates and prunes the remotes' remote-tracking refs (`--no-fetch` skips it; the header says how it went), it writes no ref, index or working file (the merge-adds-nothing proof may leave unreachable tree objects that `git gc` collects). One deliberate exception: stale session claims (a wt that died without releasing its claim) are deleted by any run that fetches first (`--json`, `--plain`, a pipe, `--fetch`) and on the list's `F` refresh — never on the list's open and never with `--no-fetch`.

A row wt could not judge (a git error, no `gh` where a proof needs it) shows the cause and is never proven. An old branch whose reflog expired reads as new for 10 minutes after anything rewrites `packed-refs` (a clone, `git gc`, a fetch that prunes a packed ref); re-run later or with `--no-fetch`.

**Keys in the list.** Every row is shown, the root and the default branch included, and nothing in wt cleans up for you: nothing is asked when an agent exits, no worktree is removed and the root is never switched on its own, and a launch only warns. What leaves the repository is what you ask for here (or with `wt remove`, `wt rescue` and `wt restore-root`). The keys:

| Key | Does |
|---|---|
| `space` / `a` | tick or untick the highlighted row / tick every proven local row |
| `enter` | remove the **ticked** rows, after a confirmation |
| `i` | open the highlighted row's **detail screen**: everything wt knows about it, and only the actions that apply to it |
| `x` | open that screen on the row, then remove the **selected** (highlighted) row alone; the ticks play no part. On the screen, `x` again is the action |
| `d` | as `x`, and also delete the worktree's branch when it is not proven merged (the confirm opens with that choice already on) |
| `o` | delete only the selected row's `origin` branch, never its worktree or local branch (needs the typed `delete origin`) |
| `r` | `wt rescue` the selected row; the list comes back with a fresh read and a status line when it is done, when you decline at its prompt, or when it is refused before anything was created |
| `R` | `wt restore-root` for the root row; the same: back to a fresh read (without a second fetch, and with the cursor still on the row) with a status line after it is done, declined or refused (a move that fails midway ends the session instead, so its recovery text is the last thing printed) |
| `F` | fetch every remote and refresh the rows (the rows are re-read either way; a failed fetch is not an error: the header says `fetch: FAILED (...)` and the rows are judged as of the last fetch) |
| `q` | quit (`esc` on the detail screen goes back to the list, `esc` on the list quits) |

`i`, `x`, `d`, `o`, `r` and `R` all open the same screen; only the second press, on the screen, acts — so a row key never removes or hands off anything on the way in. The screen lists the actions that apply to the row and nothing else (the reason a key is missing is the Verdict line), and a key it does not list still answers with the refusal on its status line.

The confirmation says "ticked" for `enter` and "selected" for `x`, `d` and `o`. A confirmation for one row shows that row's detail screen block above the prompt (the same lines `i` showed), and `esc` there goes back to the detail screen rather than the list; a batch confirmation keeps its compact per-entry list and `esc` goes back to the list. When every entry is proven `y` confirms; anything else needs the typed word `delete`, an `origin` branch needs `delete origin`, and a row held by another wt session names it (`held by session <id>`) and needs the typed word. `R` offers the move only for a root checked out on a named branch that is not the default; for any other row, a bare repository, a root with no commit, a detached root that no local or remote-tracking branch holds (the line names `wt restore-root --branch NAME`), a root with no default branch to return to, a root already on the default, a root with an operation in progress or unreadable state, the status line says why and nothing runs. A root another live wt session holds is moved only after you approve it at the move's own `Move? [y/N]` prompt, which prints the `root_held` warning (`--yes --accept-loss` without a terminal). The same row keys work in the launch picker (below).

**What locks a row, and what only lowers it.** A *hard stop* locks a row: its verdict reads `locked` (the list's tick box is `[-]`), it cannot be ticked, its detail screen's Verdict line says why, and `enter`, `x` and `d` refuse it with that reason. `o` is the exception — it deletes the row's `origin` ref, so it judges that ref's lock rather than the local row's; `r` and `R` copy or move work instead of removing the row. The hard stops (every `in_use` row) are the primary checkout, the directory you are in, a locked worktree, a rebase or merge in progress, a nested repository (a worktree that contains another) and a worktree whose directory is gone (also a registered model artifact, and an open PR on an `origin` branch or one that targets it); a remote row that is not a proven `origin` branch (a less-sure `origin` row, or another remote's) is locked too. A *floor* never locks a worktree or local branch: the default branch, a row another session holds, a root that sits off the default branch and a repository with no default branch to compare against lower the verdict to "less sure", so you can tick the row, and removal then asks for the typed `delete` (`--accept-loss` on the command line).

**Removing.** In the list, tick rows with space (`a` ticks every proven local row; only proven local rows start ticked — an origin row is never ticked for you, so space each one yourself) and press enter. A confirmation lists every ticked entry with what it would lose (uncommitted changes, ignored files such as `.venv`, commits that exist only on this machine) and any process running in it. When every entry is proven, `y` removes them; otherwise type `delete` and press enter, and any other key cancels. An entry whose worktree branch is unmerged offers `[ ] also delete unmerged branch <name>`: `tab` toggles it for that entry only, and it is off by default, so the branch is kept. When nothing fetched this run the list's `origin` rows read less sure and cannot be ticked (only a proven, or fully read and less sure, `origin` row can be) — on a GitHub-recognised origin (the exempt class above reads `not_checked`, "origin is not on GitHub, so no pull request is checked", and never this wording) with no fetch flags the reason says "origin was not refreshed in this list" (it names no flag, since you passed none), with `--no-fetch` it names the flag ("origin was not fetched this run (--no-fetch)"); `--fetch` or the list's `F` fetches first and can prove one — a proven `origin` row you ticked is then removed only by typing `delete origin` in the confirmation, never by `y` or the plain `delete`. `wt remove origin/<name> --remote` removes one by name instead, fetching first and needing its own approval.

From a script or another terminal, `wt remove` takes the same targets by name and uses the same engine:

```bash
wt remove .worktrees/topic --dry-run       # what would happen, with each loss; changes nothing
wt remove topic                            # a worktree path or a local branch name; asks y/N on a terminal
wt remove topic --yes                      # no prompt: removes it only if it is proven
wt remove topic --yes --accept-loss        # also an item that is not proven or loses ignored files or local commits
wt remove topic --yes --accept-loss --force   # also lose uncommitted changes (or a detached HEAD's commits)
wt remove old-spike --yes --accept-loss -D    # also delete a branch that is not proven merged
wt remove origin/merged-topic --remote --yes  # delete a proven branch ON origin (public; needs --remote, nothing else grants it; a less-sure one also needs --accept-loss)
```

What each approval means, and nothing more: `--yes` (or `y`) only skips the question, and alone covers proven items; `--accept-loss` (the list's typed `delete`) says you read the losses `--dry-run` printed; `--force` covers uncommitted changes; `-D` (the list's per-entry toggle) covers deleting an unmerged branch; `--remote` covers deleting a proven branch on `origin`, only that, and only when this run fetched `origin` (`--no-fetch` refuses it, and a terminal list that fetched nothing — no `--fetch` and no `F` — never proves an `origin` row). An `origin` delete is a lease push on the exact commit you were shown, so a branch pushed to since is left alone, and its commit id and restore command (`git push origin <sha>:refs/heads/<name>`) are printed. Details: [wt/docs/wt-cleanup.md](../../wt/docs/wt-cleanup.md#deleting-an-origin-branch). A missing approval refuses that item and the rest go on. Nothing overrides a hard blocker: the primary checkout, the directory you are in (run `wt remove <path>` from the repository root or another directory instead), a locked worktree, a rebase in progress, a registered model artifact, an open PR on an `origin` branch (or one that targets it). A held session, the default branch and an unknown PR state are floors that `--accept-loss` approves. Each item is re-checked right before it is touched and skipped if it changed since you saw it. A deleted branch's upstream settings are removed with it (as `git branch -D` does) and a restore does not bring them back. Every deleted branch's commit id is printed with a restore command (`git branch <name> <sha>`, or the create-only `git update-ref refs/heads/<name> <sha> ""` for a name starting with `-`), good until `git gc` prunes the commit. Always refused: a dirty worktree holding submodules, including an embedded repository or a leftover `modules/` directory in its git dir (`--force` would delete their repositories), a branch beside one whose name differs only in case (kept; delete it by hand), and a worktree whose directory is gone (`git worktree prune` clears it). Exit codes and the JSON result: [wt/docs/wt-cleanup.md](../../wt/docs/wt-cleanup.md#wt-remove-arguments-output-and-exit-codes).

**Keeping work before you remove it.** A row under HAS WORK THAT EXISTS NOWHERE ELSE is the one `wt remove` makes you approve. To keep that work first, copy it into a new branch and worktree (the original is only read):

```bash
wt rescue .worktrees/spike --dry-run   # what would be copied, and what is left behind (ignored files); changes nothing
wt rescue spike                        # asks y/N; the new branch is rescued/spike under .worktrees/
```

In the list, press `r` on the row (the first `r` opens its detail screen, where the second one rescues it). The new branch starts at the original's exact HEAD, so every commit comes with it, and staged, unstaged and untracked files are carried and checked against the original before it says they moved. It refuses (and creates nothing) for a rebase or merge in progress, a file both staged and modified, a nested git repository and the other cases in [wt/docs/wt-cleanup.md](../../wt/docs/wt-cleanup.md#wt-rescue-keep-work-before-it-is-lost). The rescue never removes the original, but it leaves a record (`refs/wt/rescued/<id>`, printed as a `record:` line) that holds its commits and the working state, and `wt worktrees` reads it. A *clean* original (no staged, unstaged or untracked changes) whose commits the record keeps lists as proven with evidence `rescued` and the reason `preserved`, and `wt remove <path> --yes` removes it and its own branch with no other approval. An original with uncommitted changes whose index and working tree still equal the record lists as less sure with the same reason, and `wt remove <path> --accept-loss` removes it (no `--force`; it is re-checked right before removal, and the preview says where the changes are kept). Edit it after the rescue and it lists as having work that exists nowhere else again. Not kept even then: ignored files, file modes beyond the executable bit and empty directories. Ignored files, an open or unknown PR and a branch based on a local default keep their usual effect. To see how a worktree reads right now, run `wt worktrees --plain` (or `--json`) and look at its group, evidence and reasons. If a rescue fails after the new worktree exists, that worktree is kept and its path printed. A copy of 100 or more untracked files prints `copying untracked files: N of M` lines on stderr (`wt restore-root` does the same).

**Work that started in the repository root.** `wt rescue` does not take the primary checkout. When the root itself is on a branch other than the default, `wt restore-root` moves that same branch and its uncommitted work into a worktree under `.worktrees/` and puts the root back on the default branch:

```bash
wt restore-root --dry-run   # what would move and what stays in the root; changes nothing, fetches nothing
wt restore-root             # asks y/N; --yes when there is no terminal
```

It verifies a copy and writes a rescue record before the root is reset, and a failure part-way says where the root, the new worktree and the work are. A root on a detached HEAD moves too: when a local or remote-tracking branch already holds its commit, the work goes into a worktree left detached at that commit (no branch is created or named), and a clean such root only goes back to the default branch; when no branch holds its commits, `wt restore-root --branch NAME` creates `NAME` at that commit in the new worktree before the root is released (without the flag it refuses and names it). It refuses a repository that does not ignore `.worktrees/`, among other cases. A root held by another live `wt` session refuses nothing: one `root_held: ` warning line names the holder, and the move goes on once confirmed (nothing checks the claims again). Reference, refusal codes and recovery: [wt/docs/wt-cleanup.md](../../wt/docs/wt-cleanup.md#wt-restore-root-move-the-roots-branch-into-a-worktree).

**In the launch picker.** The picker `wt` shows when you launch answers `x`, `d`, `o`, `r` and `R` on the highlighted row, through the same removal flow as the list; `enter` still launches the row, and nothing there removes anything unless you press one of those keys. While the `/` filter box is open it takes every key you type, so the action keys act only with it closed. `r` and `R` end the picker once their action has run (run `wt` again); `wt worktrees` comes back to its list after them instead. In the picker ctrl+c cancels a confirmation and waits while a removal runs (only a list at rest quits); an operating-system signal (SIGINT, SIGTERM or SIGHUP) during a run still ends wt, so a deleted branch's restore line can then be missing. The removal log prints each outcome exactly once: before a rescue or restore-root asks its question (ctrl+c there ends wt) and, for the rest, when the session ends. A launch into the root, a held row or the default branch is warned about, never refused.

**Rescue records.** Each `wt rescue` and `wt restore-root` leaves a record ref under `refs/wt/rescued/` that keeps the rescued commits alive. `wt worktrees --plain` lists them under "Rescue records" with the id each one is called by; `wt remove --record <id> --dry-run` shows what pruning one would do, and `wt remove --record <id> --yes` does it. A record a worktree still matches is refused, and one under a week old needs `--accept-loss`. The result prints the command that puts the ref back until git's gc.

**Letting an agent drive it.** The `wt-repo-cleanup` skill (`.claude/skills/wt-repo-cleanup/`) runs this same cleanup in Claude Code, Pi or Codex (ask your agent to run `wt-repo-cleanup`; how a host invokes a skill by name differs): it reads `wt worktrees --json` (which fetches every remote first), asks you per item whether to keep, move (`wt rescue`) or discard it, offers `wt restore-root` when the main checkout sits off the default branch, and applies each decision through `wt remove` with only the approval flags you gave for that item. It never switches the root on its own. It needs a `wt` that knows the `worktrees` subcommand (`wt worktrees --help` prints the list's own help; an older `wt` prints the launcher's help); `gh` is optional, and without it an origin branch cannot be proven merged and is never removable. Unlike the repo-local `wt-*` skills it is meant for any repository, so install it globally with `make install-skill-claude`, `make install-skill-pi` or `make install-skill-codex` (each replaces an older `repo-cleanup` copy); `make uninstall-skill-claude|pi|codex` removes it for one agent, and `make uninstall-skills` for all three whether or not they are on `PATH`. Inside this repo the installed copy and the project copy share a name, and in Claude Code the personal one wins: after editing `.claude/skills/wt-repo-cleanup/SKILL.md`, reinstall to see the change. `make install-all` (repo root) runs `make install` and then installs the skill for each of Claude Code, Pi and Codex found on `PATH`, skipping the rest; `make install-skills` is the skill half alone; the per-agent targets `make install-skill-claude`, `install-skill-pi` and `install-skill-codex` do one agent regardless of `PATH`. On a machine without this repo, `install.sh` installs `wt` and this skill for each agent found on `PATH` and upgrades them on a re-run: [install the wt client without the repo](13-deployment-use-cases.md#install-the-wt-client-without-the-repo). All of these write to the default config dirs (`~/.claude`, `~/.agents`, `~/.codex`): they do not follow `CLAUDE_CONFIG_DIR` or `CODEX_HOME`, so an agent that relocates its config will not see the skill until you copy it there by hand.

## Verification

Everything this guide promises reduces to the TL;DR block being green — no destructive simulation is needed to verify it, and none was used. On the healthy 2026-08-29 stack, the block's verbatim output is pasted in TL;DR above; re-running it must reproduce: `401` on :4000, `200` on the two backend ports, five launchd rows with live PIDs (Ollama's row legitimately shows `-`), `accepting connections`, `PONG`.

Two non-block checks this guide also ran live and are worth repeating after maintenance:

```bash
launchctl list | grep litellm   # PID present; middle column 0 (or -15 post-kickstart)
```

```text
96295	-15	local.litellm.proxy
```

```bash
python3 -c "import yaml;d=yaml.safe_load(open('$HOME/.config/litellm/config.yaml'));print('model_list entries:',len(d['model_list']))"
```

Expect `model_list entries: <N>`, with `<N>` equal to the number of ids the auth'd `/v1/models` list returns (Steps §2 step 1 piped into `wc -l`) once the proxy has restarted since the last config change.

## Gotchas

- **KeepAlive turns "it crashed" into "it loops".** Every service here has `KeepAlive=true`, so after a config typo launchd respawns the failing job immediately and indefinitely — the port never comes up and `launchctl list` may even look normal (fresh PID). Check the logs (§3), not just the ports.
- **Restart LiteLLM with `wt-model litellm restart`; for any other LaunchAgent use `launchctl kickstart -k gui/$(id -u)/<label>`.** With `KeepAlive=true`, bare `launchctl stop` (or killing the PID) just gets the job relaunched — you cannot hold a service down that way, and it does not re-read anything in a controlled way. `kickstart -k` is the verified, one-shot kill+restart, and the forced fallback when wt's own restart cannot run (it cuts off a request in flight after 5 s); for the brew trio use `brew services restart <name>`.
- **The `launchctl list` middle column reads `0` or `-15` here — both healthy.** `0` = last exit was clean; `-15` = last exit was from SIGTERM, i.e. normal residue after a `kickstart -k` (live example above). What's *not* healthy: `-` PID with a non-zero status, or a PID that changes while the port stays dead (§3).
- **A model still loaded after wt stopped it means two Ollama servers.** `wt stop` (or the stop prompt on exit) prints `done`, yet `ollama ps` still lists the model and the memory is not freed: run `pgrep -fl "ollama serve"`. Two lines means LiteLLM started a second server beside the app's, which it does at proxy startup for any ollama row in `config.yaml` with no `api_base` ([04-litellm-config](04-litellm-config.md) Gotchas). wt fills that field in on its next write; to clear it at once, kill the extra `ollama serve` (the one that is not under `Ollama.app`) and restart the proxy (§2 Step 8). Left alone, the stray copy unloads after Ollama's keep-alive, five minutes by default, which makes this look intermittent.
- **An omlx model is running only when omlx has it loaded.** The omlx service lists every model in its directory on `/v1/models` whether or not it is loaded, so that list is not "what is running"; wt asks omlx what is loaded instead (`curl -s http://localhost:8000/health` shows the pool's `model_count` and `loaded_count`). When some omlx models are loaded and others are not, only omlx's key-protected status endpoint says which: if the server has an API key, set `auth.secret_ref` on the registry's omlx provider, or `wt-model litellm sync` warns that the omlx probe did not succeed and leaves its routes unchanged, and a start asks before replacing.
- **There is no Ollama LaunchAgent.** `launchctl list | grep ollama` shows `-	0	com.ollama.ollama` because the row comes from the app's login item — you cannot `kickstart` Ollama back; relaunch Ollama.app. (The `application.com.electron.ollama.*` row appears only while the app window lives — don't grep for it in scripts.)
- **`wt`'s GOPATH build vs PATH binary.** A GOPATH build writes `$(go env GOPATH)/bin/wt`, but PATH may resolve `wt` to `~/.local/bin/wt` first (`which -a wt` shows the order), so rebuilding into GOPATH leaves the older binary in charge. Build over `~/.local/bin/wt` (`make install`, or evict it) and re-verify `which wt` before trusting a post-build `wt`. If `wt --help` lacks a flag or command a guide names, the binary on PATH is older than the guide: rebuild (guide 06's stale-binary gotcha is the same story from the model-catalog side).
- **A LiteLLM upgrade or reinstall leaves Prisma to redo** — `uv tool upgrade litellm` keeps the env with the receipt's extras and Python; a `--force` reinstall re-creates it, so always give it the full form, `uv tool install --force --python 3.11 'litellm[proxy,extra-proxy]'`. After either, re-run `prisma generate` (guide 01 §1/§6; §4 above), or the Postgres-backed UI/auth features die on the next kickstart with one of: `ModuleNotFoundError: No module named 'prisma'` (Prisma ships in the `extra-proxy` extra on LiteLLM ≥1.98, not `[proxy]`) or `Unable to find Prisma binaries. Please run 'prisma generate' first.` (unpinned Python — uv picked 3.14 on the 2026-09-30 rebuild, where the engines are missing; 3.11 is known-good). Both symptoms verified 2026-09-30.
- **Redis crash-loops on `redisearch.so` on this machine (2026-09-30).** The module file is unreadable system-wide (`dlopen ... errno=1` in `/opt/homebrew/var/log/redis.log`), even source-built; the bottle pour itself can also `EPERM` on it during `brew install`/`upgrade`, so use `--build-from-source`. Fix applied in `/opt/homebrew/etc/redis.conf`: only the `redisearch.so` `loadmodule` line is commented out (RedisBloom/ReJSON/Timeseries load fine; original at `redis.conf.bak-original`). LiteLLM needs plain Redis only.
- **`Registry file not found` from llmbench with `XDG_CONFIG_HOME` set.** With that variable set, llmbench used to fall back to a registry at `~/.config/local-ai/registry.toml`. It now looks only at `$XDG_CONFIG_HOME/local-ai/registry.toml`, the file wt names in that case, and says `Registry file not found: <that path>` when it is missing. Move the file there, or name it with `WT_REGISTRY`.
- **`sh.brew.omlx.plist` is optional (2026-09-30 rebuild omitted it).** wt's and llmbench's lifecycle backends run `omlx start` on demand when an omlx model starts, and wt's live probes keep `omlx/*` routes out of `config.yaml` while it's down — `omlx none` in `brew services list` is the *healthy* state now, not something to fix. `brew services start omlx` only if you want oMLX always-on; remember KeepAlive then fights `omlx stop` during benchmark isolation.

## Going deeper

- Full install, plist templates, and the secret-redaction rules (plist `EnvironmentVariables`, config.yaml `api_key`s): [01-initial-setup](01-initial-setup.md)
- config.yaml anatomy, how `wt-model litellm sync` decides the routes, and the same kickstart with measured recovery: [04-litellm-config](04-litellm-config.md)
- Benchmark isolation/restore contracts behind §5, and what a clean restore guarantees: [05-benchmarks](05-benchmarks.md)
- The actual source of truth for everything §1 asserts (start-at-load, keep-alive, log paths, env keys): `~/Library/LaunchAgents/` — read the plist before guessing about any service
