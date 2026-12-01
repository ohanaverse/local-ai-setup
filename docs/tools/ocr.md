# OCR (Open Code Review) — install + wt-model cheatsheet

> An external tool that is part of this setup but has no code in this repo.
> It reads git diffs (or scans files) and sends them to a configurable LLM
> service to produce line-level review comments. On this machine it is wired to
> **wt-model's gateway**, so it reviews with the same models every `wt` session
> uses — and, because it goes through the gateway, it can run in a VM sandbox
> against the host's models.
>
> Verified against `open-code-review v1.14.5` on 2026-11-30. Every command was
> run or checked against `ocr <cmd> --help`; ✅ = exercised end-to-end on this
> machine (same host, through the gateway). Upstream: <https://github.com/alibaba/open-code-review>.

Related: [wt-model server + gateway](../../wt/docs/wt-model-server.md) ·
[deployment use cases (VM, two machines)](../guides/13-deployment-use-cases.md) ·
[config-file ownership](../guides/00-config-map.md) ·
[maintenance / log triage](../guides/08-maintenance-and-troubleshooting.md).

---

## 1. Install & update

OCR is the npm package `@alibaba-group/open-code-review`; installing it puts the
`ocr` command on your `PATH`. It carries no LLM credentials of its own — the
model and auth come from its config (below) or, in the "delegate" flow, from
your host agent.

```bash
npm install -g @alibaba-group/open-code-review     # → the `ocr` command
ocr version                                        # open-code-review v1.14.5 (…); confirm it ran
```

- **On this machine** the package lives under mise's node
  (`~/.local/share/mise/installs/node/latest/bin/ocr` → the package's
  `bin/ocr.js`); `npm install -g` under mise is what placed it there. No mise
  config in the repo tracks it.
- **Update:** there is no `ocr update` subcommand in v1.14.5. Reinstall from npm
  (`npm install -g @alibaba-group/open-code-review@latest`), or use one of the
  upstream methods (install script, GitHub Release binary, from source —
  <https://open-codereview.ai/docs/installation>). The package ships a
  postinstall that fetches a per-platform binary from the GitHub Release
  (`ocrConfig.urlPattern`), so a fresh install also pulls that binary.
- **Agent skills (optional):** two skills ship at `skills/` in the GitHub repo —
  not in the npm package. `npx skills add alibaba/open-code-review` installs
  interactively; the folders can also be copied into an agent's skill directory
  by hand (both still require the `ocr` CLI and Git >= 2.41):
  - `open-code-review` — *native* mode: drives `ocr review` correctly
    (`--audience agent` output handling, synthesized `--background`, resume,
    troubleshooting). What it adds beyond the CLI: **GitHub PR mode** — a bare
    PR number via `scripts/review_pr.py` (fork-aware, snapshot worktree,
    reviewed at the PR's exact SHAs, artifacts kept, consent-gated cleanup),
    which the CLI itself lacks (see §4), and a verify-before-reporting step
    that treats OCR's comments as claims for the host agent to check.
  - `open-code-review-delegate` — *delegation* mode: the host coding agent
    itself reviews, using its own model and auth; OCR stays LLM-free
    (`ocr delegate preview`/`rule` emit the review spec, the skill's checklist
    enforces coverage). Trade-off per upstream: OCR's native review agent,
    positioning and reflection do not run in this mode.

  On this machine the native skill is installed **for pi and claude**
  (2026-11-30): `~/.pi/agent/skills/open-code-review/` copied from the repo
  (`git clone --depth 1 --filter=blob:none --sparse` + `sparse-checkout set
  skills/open-code-review`), then `cp -R` of that folder to
  `~/.claude/skills/open-code-review/` (the two copies are identical; the
  skill has no agent-specific content). Each agent discovers its own
  `<agent dir>/skills/`; the shared `~/.agents/skills/` was deliberately not
  used so codex doesn't pick it up. codex can get it later with the same copy
  or `npx skills add`. The delegate skill is not installed anywhere (native
  mode already has the wt-model gateway as its provider).

  **Patch the skill after every install or update.** Upstream's skill runs
  `ocr` with the caller's environment, and inside a Claude Code session that
  makes the gateway answer `401` (§2, "401 inside Claude Code").
  [`open-code-review-skill-claude-code.patch`](open-code-review-skill-claude-code.patch)
  fixes it: `scripts/review_pr.py` drops `ANTHROPIC_CUSTOM_HEADERS` from the
  `ocr` child's environment, and `SKILL.md` says to prefix direct `ocr` calls
  with `env -u ANTHROPIC_CUSTOM_HEADERS` (it writes the prefix into its command
  table and first example, so a copied row works). It is made against
  upstream's `skills/open-code-review` at commit `de86a3b8` (release v1.14.5,
  the same commit `ocr version` prints): both files' git blob hashes match that
  commit's, so a failed hunk later means upstream changed those lines, not that
  the patch was wrong. From the repo root:

  ```bash
  for d in ~/.claude/skills/open-code-review ~/.pi/agent/skills/open-code-review; do
    [ -d "$d" ] || continue
    if grep -q ANTHROPIC_CUSTOM_HEADERS "$d/scripts/review_pr.py" &&
       grep -q ANTHROPIC_CUSTOM_HEADERS "$d/SKILL.md"; then
      echo "$d: already patched"
    else
      patch -N -p1 -d "$d" < docs/tools/open-code-review-skill-claude-code.patch
    fi
  done
  ```

  A fresh `npx skills add` or copy brings back the unpatched files, so rerun
  the loop afterwards; it skips a copy whose two files are both patched, and
  `-N` makes `patch` skip a hunk it finds already applied (saved as a `.rej`)
  instead of asking to reverse it. A failed hunk
  (`1 out of 1 hunks failed`) means upstream changed those lines. `patch`
  still applied the other file's hunks and left `*.rej` and `*.orig` beside
  the file, so delete those, make the same two edits by hand (the patch is
  short), and regenerate the patch file from the result with `diff -u`
  against a fresh upstream copy. Check it with a PR review run from
  inside Claude Code (the skill's `review_pr.py <number>`); it reaches the
  gateway, and `ocr llm test` there still needs the `env -u` prefix, since
  only the script strips the variable.

### Where OCR keeps its state

| Path | Owner | Contents |
|---|---|---|
| `~/.opencodereview/config.json` | you / `ocr config set` | the active provider, model and `custom_providers` (the wt gateway, §2) |
| `~/.opencodereview/sessions/<repo-path>/` | `ocr` | every run's session (metadata, items, findings); see §6 |
| `~/.opencodereview/last-update-check` | `ocr` | the self-update timestamp |

The wt side it talks to is owned by wt-model, not OCR: the gateway
(`wt-model serve`, the `local.wt-model.serve` LaunchAgent), its token
(`~/.config/wt-model/server.token`), and — for a remote/VM client — the token
copy `~/.config/agent-wt/remote-model-server.token`. See
[00-config-map.md](../guides/00-config-map.md) for who owns each.

---

## 2. Connection: OCR → wt-model gateway

OCR reaches its models **through wt-model's gateway** — the model server
`wt-model serve` runs — which forwards to the LiteLLM proxy. OCR is a custom
provider named `wt`, Anthropic protocol (→ `/v1/messages`), and its "API key"
is wt-model's **shared bearer token**: the gateway swaps it for the host's
LiteLLM key upstream, so OCR never sees that key. This is the same path a VM
uses (OCR → `wt-model` on the host → LiteLLM).

Same-host config (in `~/.opencodereview/config.json` — only needed if you
rebuild). The `url` is the gateway's listen address; the `api_key_cmd` reads
wt-model's **token** (a 0600 file), never the LiteLLM key:

```bash
ocr config set custom_providers.wt.url http://127.0.0.1:8787
ocr config set custom_providers.wt.protocol anthropic
ocr config set custom_providers.wt.api_key_cmd 'cat ~/.config/wt-model/server.token'
ocr config set custom_providers.wt.models '["alias/open-pro","alias/open-flash"]'
ocr config set custom_providers.wt.timeout_sec 600
ocr config set provider wt
ocr config set model alias/open-pro        # active model
```

Quick health check (connects + does a real tool-call round trip):

```bash
ocr llm test                                # ✅ through the gateway, 127.0.0.1:8787
```

#### 401 inside Claude Code: `env -u ANTHROPIC_CUSTOM_HEADERS`

Run from a plain terminal the check passes; run from inside a Claude Code
session it can fail with

```text
Error: llm request failed: POST "http://127.0.0.1:8787/v1/messages": 401 Unauthorized {"error":{"message":"missing or wrong bearer token", …}}
```

although the token, the server and `api_key_cmd` are all fine (found 2026-11-30;
`curl` with the same token returns 200).

- **Cause.** Claude Code exports `ANTHROPIC_CUSTOM_HEADERS` to its children,
  and when a session reaches the gateway in header mode (#597) it holds
  `X-Wt-Model-Token: <the wt token>`. `ocr`'s Anthropic SDK sends that
  variable's headers on every request, beside the `Authorization: Bearer
  <wt token>` that `api_key_cmd` builds. A request carrying `X-Wt-Model-Token`
  is checked as header mode, which refuses an `Authorization` that is the wt
  token (`authenticated` in `wt/internal/modelgateway/gateway.go`, so a
  client's own login cannot be mistaken for it). The two credentials together
  are a 401, worded as the plain "missing or wrong bearer token" and naming
  neither header. The token in the header is the same, valid one; nothing is
  stale, and rotating it changes nothing.
- **Fix.** Unset that one variable for the `ocr` call:

  ```bash
  env -u ANTHROPIC_CUSTOM_HEADERS ocr llm test
  env -u ANTHROPIC_CUSTOM_HEADERS ocr review --from main
  ```

  Leave `ANTHROPIC_API_KEY` and `ANTHROPIC_BASE_URL` alone: the captured
  request carried no header from either.
- **The skill.** Upstream's `open-code-review` skill does not do this; the
  patch in §1 makes `scripts/review_pr.py` strip the variable for its `ocr`
  child, and tells an agent to prefix a direct `ocr` call.
- **Seeing it for yourself.** Point a scratch copy of `config.json` (a scratch
  `HOME`, a fake `server.token`, `url` at a local listener that prints request
  headers) at it: the request carries both `Authorization` and
  `X-Wt-Model-Token`. Never print the real token's value.
- **Is the token stale?** No: the 401 above carries a valid token. To tell a
  stale token file from a good one without printing either, run
  `wt-model token status` on the server host (it compares fingerprints).

The gateway is `wt-model serve`, kept up by the LaunchAgent
`local.wt-model.serve`; `cat ~/.config/wt-model/serve.json` shows its pid and
the address it bound. How the token, the gateway and the LiteLLM key relate:
[wt-model-server.md](../../wt/docs/wt-model-server.md).

### Running OCR in a VM (models on the host)

OCR in a VM can't reach the host's LiteLLM on `localhost:4000` — `localhost` is
the VM. Reach the host through the gateway instead. OCR uses the gateway's
**token swap** (`x-api-key` carries the wt token), which a non-loopback peer
may use over plain `http://`; only claude *subscription passthrough* (header
mode) needs TLS or a tunnel off-loopback, and OCR's `open-pro`/`open-flash`
aliases don't use it. The general VM/two-machine layout is
[13-deployment-use-cases.md](../guides/13-deployment-use-cases.md).

1. **Host — make the gateway reachable.** The default bind is loopback-only
   (`127.0.0.1:8787`), unreachable from a VM. A non-loopback bind is an
   explicit act outside the managed LaunchAgent — the same hand-run recipe
   guide 13's VM use case gives (if the managed serve already holds 8787, use
   another port, e.g. 8790, and put that in step 3's url):
   ```bash
   wt-model serve --listen 0.0.0.0:8787 --token-file ~/.config/wt-model/server.token
   ```
   Nothing manages this run: it does not survive a reboot and needs its own
   terminal/tmux or a launchd job of your own that wt does not own. While it
   runs on the port, `wt-model setup`'s port check reports
   `port 8787 is in use by pid N, which is not wt's LaunchAgent` —
   pre-existing, temporary friction that ends when the hand-run serve stops.

   Editing the managed `local.wt-model.serve` plist's `--listen` instead is a
   **temporary test only** — wt owns that plist and keeps it loopback-only:
   - the edit is inert until the job is reloaded (a loaded job serves its old
     arguments). `wt-model restart` reloads the job because the plist's
     arguments changed:
     ```bash
     wt-model restart
     ```
   - while the plist holds a non-loopback address, every `wt-model setup`
     local-mode run refuses with `listen address <addr> is not loopback`
     (way-out `use 127.0.0.1:<port>`), because the Setup tab prefills the
     listen from the managed plist;
   - entering the suggested `127.0.0.1:<port>` there still applies, and the
     plan's **overwrite** of wt's plist silently restores loopback — dropping
     the VM bind. Put the loopback address back and run `wt-model restart`
     once the test is done, or expect setup to rewrite it on the next local
     apply.
2. **VM — get the token onto the VM.** The canonical spot is
   `~/.config/agent-wt/remote-model-server.token` (0600), which `wt config`'s
   Mode tab → `remote` writes when it pings a remote server and saves a pasted
   token. If `wt` isn't in the VM, just copy the host's
   `~/.config/wt-model/server.token` there yourself.
3. **VM — point OCR at the host.** In the VM's `~/.opencodereview/config.json`:
   ```bash
   ocr config set custom_providers.wt.url http://<host-vm-ip>:8787    # e.g. http://192.168.130.123:8787
   ocr config set custom_providers.wt.protocol anthropic
   ocr config set custom_providers.wt.api_key_cmd 'cat ~/.config/agent-wt/remote-model-server.token'
   ocr llm test                                                        # connectivity
   ```
   `models`, `timeout_sec` and `provider` are unchanged from the host config.

> **Not yet exercised from a real VM on this machine:** the host's serve is
> bound to loopback (`127.0.0.1:8787`), so step 1's bind change and the VM hop
> are the setup, not a live test. Same-host through the gateway is verified
> (the ✅ above).

### Alternative: straight to LiteLLM (same host only)

OCR can also talk to the LiteLLM proxy directly —
`url http://localhost:4000` with
`api_key_cmd 'cat ~/.config/wt-model/litellm.key'`. It bypasses wt-model, works
on the same host, but a VM can't reach `localhost:4000`, so it does nothing for
the VM case. Prefer the gateway above.

Useful wt-model side commands (run on the **host**; from a VM the models,
routes and aliases all live there):

```bash
wt-model litellm status                 # proxy url + whether the LiteLLM key is set
wt-model alias list                     # what open-pro / open-flash point at
cat ~/.config/wt-model/serve.json       # is the gateway up: pid + bound address
```

---

## 3. Choosing the model: `alias/open-pro` vs `alias/open-flash`

**Active model** lives in config (persist across runs):

```bash
ocr config set model alias/open-pro         # the "pro" tier
ocr config set model alias/open-flash       # the fast/cheap tier
ocr config model                            # interactive picker (shows wt's models list)
```

**Per-run override** — no config change, both aliases are in the provider's
`models` allow-list:

```bash
ocr review --from main --model alias/open-flash   # ✅
ocr scan    --model alias/open-pro
```

⚠️ **Gotchas (verified):**

- `OCR_LLM_MODEL=... ocr ...` does **nothing** once a provider is configured —
  the provider path wins. Use `--model` or `ocr config set model`.
- Your aliases are **priority groups**, not single models: order-1 targets are
  ollama `*:cloud` models (Kimi/GLM/MIMO/DeepSeek, load-balanced among equal
  order), order-2 are OpenRouter fallbacks. Different runs can land on different
  members with different tool-calling reliability. For a deterministic review,
  pin a single route: `ocr config set model openrouter/moonshotai--kimi-k3`.
  (Composition checked 2026-11-30; `wt-model alias list` shows the current
  targets.)
- The registry's bare `claude-*` routes were broken on 2026-11-30 (LiteLLM
  lacked an `ANTHROPIC_API_KEY`) — re-check before switching to one.

---

## 4. Reviewing a PR / branch / worktree (current directory)

OCR has **no PR flag** — you give it git refs (merge-base mode). Works in a
worktree exactly like a normal repo, since a worktree is a full git repo.

### Get the PR into your working copy

The `open-code-review` agent skill (§1) covers PRs directly: its
`scripts/review_pr.py` takes a bare PR number and runs the review in a snapshot
worktree at the PR's exact revisions. Without the skill:

```bash
gh pr checkout 123                          # GitHub CLI (installed at /opt/homebrew/bin/gh)
# or without gh:
git fetch origin pull/123/head:pr-123 && git checkout pr-123
```

### Review it ✅

```bash
ocr review --from main                      # current branch vs merge-base with main (--to defaults to HEAD)
ocr review --from main --to origin/main     # explicit range (merge-base mode)
ocr review --from main --to feature-branch  # review a branch without checking it out
ocr review --commit HEAD                    # just the last commit, vs its parent
ocr review --commit abc123                  # a specific commit (-c)
```

### Typical PR loop

```bash
ocr review --preview --from main            # ✅ dry run: which files would be reviewed (no LLM)
ocr review --from main                      # full review (text output)
ocr review --from main --effort high        # low | medium (default) | high — high = 3 review rounds
ocr review --from main --background "Adding rate limiting to the login API"   # business context → better findings
ocr review --commit HEAD --analysis         # + Behavior/Impact/maintainer-decision report (commit/range only)
```

---

## 5. Reviewing an entire repo (no diff)

```bash
ocr scan                                    # ✅ whole repository (no git history needed)
ocr scan --path internal/agent              # a directory
ocr scan --path a.go,b.go                   # specific files (comma-separated, repo-relative)
ocr scan --path src --exclude '**/testdata/*,**/generated/*'
ocr scan --preview                          # ✅ see what would be scanned, no LLM
ocr scan --batch by-language                # batching: none | by-language | by-directory
ocr scan --model alias/open-flash           # cheaper pass over a big tree
```

`scan` pipeline flags (skip stages to save tokens/time):

```bash
ocr scan --no-plan                          # skip per-file PLAN_TASK pre-pass
ocr scan --no-dedup                         # skip per-batch DEDUP_TASK
ocr scan --no-summary                       # skip post-run PROJECT_SUMMARY_TASK
```

---

## 6. Other useful flows

### Output formats / CI

```bash
ocr review --format json -o result.json     # machine-readable (recommended for agent consumption)
ocr review --format json --audience agent   # summary only, no progress lines (for scripts)
ocr review --format sarif -o results.sarif  # SARIF for code-scanning upload
ocr scan -f json -o scan.json
```

### Cost / time control

```bash
ocr review --max-tokens-budget 200000       # hard cap on total input+output tokens
ocr review --timeout 30                     # whole-task budget in minutes (review: 15×effort = 15/30/45)
ocr review --concurrency 4                  # fewer parallel sub-agents (default 8)
ocr llm test                                # ✅ sanity-check connectivity before a big run
```

⚠️ Budget is checked against a *pre-run estimate*: if the estimate exceeds the
budget, groups are skipped before any token is spent (observed: a 1-file review
estimated 22K, so `--max-tokens-budget 6000` skipped everything and exited 1).
Pick budgets with headroom, or leave it unlimited.

### Exclusions & custom rules

```bash
ocr review --exclude '**/generated/*,**/testdata/*'
ocr review --rule ./my-rules.json           # custom system review rules (JSON)
ocr rules check src/main/java/Foo.java      # ✅ which rule applies to a file, and its full text
ocr rules check --rule custom.json path/to/file
```

### Sessions (every run is saved)

```bash
ocr session list                            # ✅ ids, mode, range, status (--branch, --limit, --json)
ocr session show <id>                       # metadata + per-file items
ocr session comments <id>                   # ✅ re-print that run's findings
ocr session compare <before-id> <after-id>  # persisting / resolved / new / not-reviewed findings
ocr session export -o review.html           # ✅ self-contained offline HTML (newest session by default)
ocr session export <id> -o review.html
ocr session rm <id>
ocr viewer                                  # browser WebUI for session history (default localhost:5483)
```

Resume an interrupted run (same mode/range required):

```bash
ocr review --from main --to feature --resume <session-id>
ocr scan --resume <session-id>
```

### Machine-readable for agents/scripts

```bash
ocr review --from main -f json -o out.json --audience agent
ocr session compare --json <a> <b>
ocr session list --json
ocr delegate preview --from main            # ✅ reviewable files + mode/ref metadata as Markdown
ocr delegate rule src/main.go               # resolved review rules grouped by content
```

### Misc

```bash
ocr completion bash                         # shell completion (also zsh/fish/powershell)
ocr config provider                         # interactive provider TUI
ocr rules check --repo /path/to/repo file   # inspect rules from anywhere
ocr --version
```

**Not applicable with wt-model:** `ocr auth login/logout/status` is only for
"Sign in with ChatGPT" as an OCR provider — irrelevant since `provider = wt`.

---

## 7. Gotchas cheat-sheet

| Fact | What to do |
|---|---|
| `OCR_LLM_MODEL` env ignored | use `--model` or `ocr config set model` |
| Aliases hop between models per run | pin a single route for reproducible reviews |
| No PR-number flag | `gh pr checkout N` then `ocr review --from main` — or the `open-code-review` skill's PR mode (bare number, no checkout needed) |
| `--from` implies `--to HEAD` | `ocr review --from main` is enough |
| `--preview` = no LLM cost | always preview big/ambiguous ranges first |
| `--analysis` only for commit/range | not workspace mode |
| `--format sarif` unsupported with `--preview` | pick one |
| Budget skips groups *before* dispatch | leave unlimited or pad generously |
| Sessions stored under `~/.opencodereview/sessions/<repo-path>` | macOS `/tmp` symlink → run from the resolved path (`/private/tmp/...`) or pass `--repo` |
| Per-request timeout 600s (provider `timeout_sec`) vs task budget 15×effort min | independent knobs; slow cloud models may need `--timeout` raised |
| `ocr` gets `401 missing or wrong bearer token` only inside Claude Code, though the token is right | Claude Code's `ANTHROPIC_CUSTOM_HEADERS` carries `X-Wt-Model-Token`, which `ocr` sends beside its own `Authorization`, and the gateway refuses the pair: run `env -u ANTHROPIC_CUSTOM_HEADERS ocr …` (§2); patch the skill (§1) |
| OCR's "api key" is the wt-model **token**, not the LiteLLM key | `api_key_cmd` reads `server.token` (host) or `remote-model-server.token` (VM); the gateway swaps it upstream |
| A VM can't reach `localhost:4000` | point OCR at the host's gateway `http://<host-ip>:8787`; `localhost` is the VM |
| Host serve binds loopback by default | VM-facing bind is a hand-run `wt-model serve --listen 0.0.0.0:8787`; in the managed plist it is a temporary test only — `wt-model setup` refuses non-loopback there (`is not loopback`) and its overwrite restores loopback (§2 step 1) |
| Plain HTTP is fine for OCR off-host | OCR uses the token swap; only claude subscription passthrough needs TLS / a tunnel |
| The token is the only gate | anyone holding it can spend the host's LiteLLM key — keep the reach on a network you trust |

---

## 8. One-screen quick reference

```bash
# gateway (same host): url http://127.0.0.1:8787, token ~/.config/wt-model/server.token
# from a VM:           url http://<host-ip>:8787, token ~/.config/agent-wt/remote-model-server.token
ocr llm test                     # connectivity ✅ (inside Claude Code: env -u ANTHROPIC_CUSTOM_HEADERS ocr llm test)
ocr config set model alias/open-flash      # switch active model
ocr review --preview --from main           # dry run
ocr review --from main                      # review branch vs main ✅
ocr review --commit HEAD --analysis         # last commit + behavior/impact
ocr scan --path src                         # audit a directory
ocr scan                                    # audit whole repo
ocr session list / comments / export / compare
ocr viewer                                  # session history in browser
ocr review -f json -o out.json --audience agent   # for scripts
```
