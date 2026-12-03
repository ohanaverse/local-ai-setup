# local-ai-setup

Entry point for running local and routed LLMs on macOS. One monorepo, four
components — install steps for the client and the server are in [Install](#install);
a fresh full-stack install starts at
[docs/guides/01-initial-setup.md](docs/guides/01-initial-setup.md).

| Component | Role |
|---|---|
| Root (`bin/`, `benchmarks/`, `docs/`, `litellm-session-logs/`) | backends (LiteLLM proxy, Ollama, oMLX) + LaunchAgents + benchmarks + user guides + session-log extraction |
| `llmbench/` | benchmarks (throughput, agent, eval) and the provider isolation they need (`llmbench` CLI) |
| `agent-utilities/` | read-only stdlib-Python helpers for specific coding agents (`claude-utilities/`: transcript and OTel speed estimates); run manually |
| `modeltiers/` | advisory capability tiers for the models wt lists, from public benchmark sources (`modeltiers` CLI) |
| `wt/` | worktree agent launcher with a model picker (`wt` binary + `*-wt` shims); `wt worktrees`, `wt remove` and `wt rescue` retire worktrees and branches, and `wt restore-root` moves the root's branch into a worktree ([reference](wt/docs/wt-cleanup.md), [guide 08 §9](docs/guides/08-maintenance-and-troubleshooting.md)) |

## Install

Two roles: a **session machine** runs `wt` and the coding agents, and the **model host** runs
`wt-model serve` and the LiteLLM proxy. One machine can be both ([guide 13](docs/guides/13-deployment-use-cases.md)
covers one machine, a VM sandbox and two machines).

### Client (session machine, no checkout needed)

```bash
curl -fsSL https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh | bash
```

Installs `wt`, `wt-session`, the `*-wt` shims and the `wt-repo-cleanup` skill for each agent found
on `PATH`; never `wt-model`, LiteLLM or any backend. It needs no `sudo` and never prompts, and
running it again upgrades in place. Then point the session at the model host: run `wt config`, open
the Mode tab and choose `remote`, and import the host's token (on the host,
`wt-model token copy-to --url http://<host>:8787 <this machine>`, or copy its token file, mode 0600,
to `~/.config/agent-wt/remote-model-server.token`). Flags, pinning a commit and the Go toolchain:
[guide 13](docs/guides/13-deployment-use-cases.md#install-the-wt-client-without-the-repo).

### Server (model host, from a checkout)

```bash
make install                                   # wt, wt-session, wt-model (+ llmbench, modeltiers venvs); needs Go
# install LiteLLM and PostgreSQL 16 (and Redis): guides 14 and 01 §6
wt-model model init                            # create registry.toml (never changes a row that exists)
wt-model litellm set --url URL --api-key KEY   # point wt-model at the proxy (`wt-model setup` can also take the plist's key)
wt-model setup                                 # token file and LaunchAgent for `wt-model serve`
```

`make install-all` also installs the `wt-repo-cleanup` skill for each of claude, pi and codex on
`PATH`. A fresh macOS box starts at [guide 01](docs/guides/01-initial-setup.md).

| Component | Status | Guide |
|---|---|---|
| `wt`, `wt-model` (`make install`) | required | [01 prerequisites](docs/guides/01-initial-setup.md), [13](docs/guides/13-deployment-use-cases.md) |
| LiteLLM proxy | required | [14](docs/guides/14-litellm-install-and-configuration.md) |
| PostgreSQL 16 | required | [14 §2](docs/guides/14-litellm-install-and-configuration.md), [01 §6](docs/guides/01-initial-setup.md) |
| `wt-model setup` (token, LaunchAgent) | required | [13](docs/guides/13-deployment-use-cases.md), [wt-model-server](wt/docs/wt-model-server.md) |
| Redis | recommended (LiteLLM warns at startup without it) | [01 §6](docs/guides/01-initial-setup.md), [litellm-admin-ui-setup](docs/reference/litellm-admin-ui-setup.md) |
| Local backends: Ollama, oMLX, mtplx, rec, sushi, mlx_lm_server | optional | [01 §2, §4](docs/guides/01-initial-setup.md), [02](docs/guides/02-providers-and-models.md), [10](docs/guides/10-mlx-lm-quantization.md) |
| `llmbench` (benchmarks) | optional | [05](docs/guides/05-benchmarks.md), [09](docs/guides/09-agent-benchmarks.md), [11](docs/guides/11-capability-eval-benchmark.md) |
| `modeltiers` (advisory tiers) | optional | [12](docs/guides/12-model-tiers.md) |
| `litellm-session-logs`, `agent-utilities` | optional | [litellm-session-logs](litellm-session-logs/CLAUDE.md), [agent-utilities](agent-utilities/CLAUDE.md) |
| `bin/update-tools` | optional | [08 §4](docs/guides/08-maintenance-and-troubleshooting.md) |

`make install` installs the `llmbench` and `modeltiers` environments too; they are optional to use,
not optional to install. With no local backend, the model host still serves the cloud models you add
(`wt-model model add`, `wt-model cloud-sync`) through LiteLLM.

## User guides (docs/guides/)

The how-to lives in the guides now; this README is just the index. Read
[00-config-map.md](docs/guides/00-config-map.md) first for config-file ownership.

| Guide | Use when |
|---|---|
| [`00-config-map.md`](docs/guides/00-config-map.md) | which tool owns, writes, reads each config file |
| [`01-initial-setup.md`](docs/guides/01-initial-setup.md) | fresh-machine install; smoke-test the stack |
| [`02-providers-and-models.md`](docs/guides/02-providers-and-models.md) | register and download providers and models — a configured cloud model is routed, a local model while it runs |
| [`03-model-families.md`](docs/guides/03-model-families.md) | families, tags, and how wt's picker uses them |
| [`04-litellm-config.md`](docs/guides/04-litellm-config.md) | audit proxy config, `wt-model litellm sync` routing, admin UI |
| [`05-benchmarks.md`](docs/guides/05-benchmarks.md) | safe isolated llmbench runs |
| [`06-wt-agents-and-models.md`](docs/guides/06-wt-agents-and-models.md) | pick worktree/agent/model, then launch |
| [`07-usage-and-spend.md`](docs/guides/07-usage-and-spend.md) | usage by gateway alias and served model (`wt usage`) |
| [`08-maintenance-and-troubleshooting.md`](docs/guides/08-maintenance-and-troubleshooting.md) | health checks, restarts, log triage, upgrades, cleaning up worktrees and branches (`wt worktrees`, `wt remove`, `wt rescue`, `wt restore-root`, §9) |
| [`09-agent-benchmarks.md`](docs/guides/09-agent-benchmarks.md) | agentic coding benchmark (`llmbench agent`) |
| [`10-mlx-lm-quantization.md`](docs/guides/10-mlx-lm-quantization.md) | local mlx-lm quantization + `mlx_lm_server` speculative decoding |
| [`11-capability-eval-benchmark.md`](docs/guides/11-capability-eval-benchmark.md) | cross-category capability benchmark (`llmbench eval`) |
| [`12-model-tiers.md`](docs/guides/12-model-tiers.md) | which models suit which work: advisory tiers (`modeltiers`), aliases, re-calibration |
| [`13-deployment-use-cases.md`](docs/guides/13-deployment-use-cases.md) | one `wt-model` server and `wt` sessions on one machine, a VM sandbox, or two machines |
| [`14-litellm-install-and-configuration.md`](docs/guides/14-litellm-install-and-configuration.md) | install and configure LiteLLM: Postgres, Prisma, the LaunchAgent plist, linking to wt-model |

## 60-second health check

From [08-maintenance-and-troubleshooting.md](docs/guides/08-maintenance-and-troubleshooting.md)
TL;DR — all read-only, safe to run any time:

```bash
curl -s -m 2 http://localhost:4000/v1/models -o /dev/null -w "4000(litellm):%{http_code}\n"   # 401 = proxy up, demanding key
curl -s -m 2 http://localhost:8000/health -o /dev/null -w "8000(omlx):%{http_code}\n"         # /health — plain / gives 404
curl -s -m 2 http://localhost:11434/api/tags -o /dev/null -w "11434(ollama):%{http_code}\n"
launchctl list | grep -E 'litellm|omlx|postgresql|redis|ollama'
pg_isready -h localhost
redis-cli ping
```

Expected: `401` on :4000 = proxy up (correctly demanding a key); `200` on the
other two. `launchctl list` columns are PID / last-exit-status / label —
`0` or `-15` in the middle column is healthy.

Any line that differs → [08-maintenance-and-troubleshooting.md](docs/guides/08-maintenance-and-troubleshooting.md)
§1 (restarts) / §3 (logs).

## Reference docs (docs/reference/)

- [litellm-admin-ui-setup.md](docs/reference/litellm-admin-ui-setup.md) — admin dashboard install
- [LiteLLM Proxy on macOS_ Unifying Ollama, llama_cpp, and OpenRouter](docs/reference/LiteLLM%20Proxy%20on%20macOS_%20Unifying%20Ollama%2C%20llama_cpp%2C%20and%20OpenRouter.md)
- [Adding MLX (Apple Silicon) as a Fourth Backend to Your LiteLLM macOS Proxy](docs/reference/Adding%20MLX%20%28Apple%20Silicon%29%20as%20a%20Fourth%20Backend%20to%20Your%20LiteLLM%20macOS%20Proxy.md)
- [oMLX Download and Run](docs/reference/oMLX%20Download%20and%20Run.md)
- [Downloading and Managing Hugging Face Models on macOS for Local LLM Inference (2026)](docs/reference/Downloading%20and%20Managing%20Hugging%20Face%20Models%20on%20macOS%20for%20Local%20LLM%20Inference%20%282026%29.md)
- [provider-artifacts.md](docs/reference/provider-artifacts.md) — captured provider artifacts (LiteLLM, oMLX, mlx_lm_server, rec, Sushi) + llama.cpp (retired) re-enable procedure
- [worktrunk-comparison.md](docs/reference/worktrunk-comparison.md) — wt compared with worktrunk
- [glm-5.3-flash-openrouter.md](docs/reference/glm-5.3-flash-openrouter.md) — GLM-5.3-Flash via OpenRouter and ollama cloud
- `docs/reference/artifacts/` — captured provider config files (litellm, llamacpp, omlx, registry)

Research notes: [`docs/minimal-agent-harnesses/`](docs/minimal-agent-harnesses/) (local-model engines and coding agents) and [`docs/benchmarking-tools-for-apple-silicon/`](docs/benchmarking-tools-for-apple-silicon/).

## External tools (docs/tools/)

Tools that are part of the setup but have no code in this repo.

- [`ocr.md`](docs/tools/ocr.md) — Open Code Review (`ocr`): install + how it reviews through wt-model's gateway, including running it in a VM against the host's models

## Legacy

One-off benchmark write-ups (legacy ad hoc scripts): [ornith-1.5](benchmarks/ornith-1.5-benchmark.md),
[qwen3.8](benchmarks/qwen3.8-benchmark.md). Archived full-setup doc, superseded by the guides:
[Local AI Setup 2026-08-25.md](docs/archive/Local%20AI%20Setup%202026-08-25.md).

## Repo layout

```
.
├── bin/                # check-links, mlx-quantize, update-tools + update/<tool> (+ lib/), check-config-dirs-untouched (monorepo-wide utilities; provider isolation moved to llmbench's `provider` CLI)
├── agent-utilities/    # read-only helper scripts for specific coding agents (claude-utilities/) — has its own CLAUDE.md
├── benchmarks/         # legacy benchmark scripts + write-ups
│   └── results/        # benchmark output artifacts
├── litellm-session-logs/ # pull one LiteLLM session's request/response logs from Postgres, rebuild transcripts — has its own CLAUDE.md
├── docs/
│   ├── guides/         # user playbooks — index above
│   ├── reference/      # backend-specific guides
│   ├── minimal-agent-harnesses/, benchmarking-tools-for-apple-silicon/  # research notes
│   ├── tools/          # external tools that are part of the setup but aren't code here (OCR)
│   ├── contracts/      # cross-language config-format fixtures (read by wt Go and llmbench Python tests) + modeltiers' output sample
│   ├── archive/        # superseded docs
│   └── superpowers/    # plans + specs
├── llmbench/           # benchmarks + provider isolation (Python/uv) — has its own CLAUDE.md
├── modeltiers/         # advisory capability tiers from public sources (Python/uv) — has its own CLAUDE.md
├── wt/                 # worktree agent launcher (Go) — has its own CLAUDE.md
├── .github/workflows/ # CI: shell-ci, wt-ci, llmbench-ci, modeltiers-ci
├── CLAUDE.md           # agent entry point
├── Makefile            # make lint (shellcheck), make check-links, make test-all, make install, make install-all, make install-client, make update-tools
└── README.md           # this file — index only
```

> LiteLLM proxy config and the four LaunchAgent plists (LiteLLM, Redis,
> Postgres and the optional oMLX one) live outside the repo
> (`~/.config/litellm/config.yaml`, `~/Library/LaunchAgents/*.plist`) — who
> owns what: [00-config-map.md](docs/guides/00-config-map.md).

## Status

All three model-management consolidation sub-projects are merged (shared model
registry, benchmark tooling, usage/spend tracking). The cross-component drift signal
is now automatic: the shared-format fixtures in
[docs/contracts/](docs/contracts) are read by contract tests on both sides
(`wt` Go tests, `llmbench` Python tests), replacing the hand-maintained
cross-component tracker doc.

Follow-up items from the guide-set review: [issues.md](issues.md).
