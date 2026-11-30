# Registry context-window audit (2026-11-30)

A dated record, not a guide: it describes one machine's registry on 2026-11-30. The method and the rule are what carry forward; the numbers will age. Follow-up design: `docs/superpowers/specs/2026-11-30-context-window-range-design.md`.

## Why

Stage 2 (`docs/superpowers/specs/2026-11-29-registry-context-windows-design.md`) made the registry's `context_window` the only source of a model's served window, importing `tiers.toml`'s host windows verbatim. It deferred an accuracy pass over values that looked wrong and a decision on which OpenRouter field counts as the served window. This is that pass.

## Method

Read-only, then a reviewed write:

1. Registry rows from `registry.toml`, and the catalog sessions see (`wt model list --server --json`) as the before/after snapshot.
2. Ollama cloud rows: the local daemon's `POST /api/show`, the `*.context_length` key (daemon 0.40.19).
3. OpenRouter rows: the public `GET /api/v1/models` (`context_length` and `top_provider.context_length`) and, per row, `GET /api/v1/models/{id}/endpoints` (each provider's own window).
4. Fifteen agents researched the eight disputed or empty rows (vendor cards, ollama.com library pages, OpenRouter pages), a second agent per row tried to refute each answer, and one agent read how wt sends OpenRouter requests.

Of 46 cloud rows compared, 38 agreed with every source, 4 disagreed and 4 had no window although a source had one.

## Findings

- **The 976,000 was a misread.** The ollama.com library page prints a size as value÷1024, truncated, so 1,000,000 shows as "976K" (`minimax-m3.1-flash` is exactly 1,000,000 in the daemon and prints "976K"; the 1,048,576 rows print "1M"). `tiers.toml` carried "976K" as 976 × 1000 and stage 2 imported it. Of the other ollama windows, every one equals the daemon's figure except `glm-5.3-flash:cloud`, left at 1,000,000 (daemon 1,048,576; see Not changed). The label alone does not explain `glm-5.2:cloud`, whose daemon figure is 1,048,576, not 1,000,000: the page and the daemon disagree for that row, and 1,000,000 is the owner's conservative pick between them.
- **OpenRouter has no single window per model.** It routes each request across providers whose windows differ (`z-ai/glm-5.3-flash` spans 32,768 to 1,048,576 over 41 endpoints), and wt pins no provider: `litellm_params` carries only `model`, `api_base` and `api_key` (`wt/internal/litellm/entry.go`), and a registry row cannot set `extra_body`. Any one number is a choice of risk. Before this audit every windowed OpenRouter row held the maximum across endpoints (`context_length`), which is the bug-#470 pattern: a best case written as a served window. Only `minimax-m3` and `qwen3.8-27b` also differed from `top_provider.context_length`.
- **Qwen3.8-27B's native window is 262,144.** 1,000,000 needs a YaRN opt-in; of 25 endpoints, 21 serve 262,144 and three serve 1,000,000 or more.
- **`clef:cloud`'s 65,536 is a real cap**: the library lists the local tags at 256K and the cloud tags at 64K. clef is a decision model reached through `/v1/systemone`, so a window may be of little use if it cannot be called through the chat gateway.
- **One researcher quoted a vendor "guaranteed minimum of 512K" for MiniMax-M3 that the model card does not contain.** The skeptic caught it and it is not used anywhere.

## The rule applied

Owner's preference, 2026-11-30: prefer the conservative window, the minimum across a model's providers, but not below 262,144.

- An **OpenRouter row**: the smallest `context_length` over all of the model's listed endpoints (down ones included, so an outage does not move the number), raised to at least 262,144, and never above the model's own maximum (`context_length` in the listing).
- An **ollama row**: one host, so the daemon's figure for that row; no floor (the `clef:cloud` cap is below it and real). Exception: the two rows whose daemon figure is 1,048,576 (`glm-5.2:cloud`, `glm-5.3-flash:cloud`) are held at 1,000,000, a deliberate round-down.
- A **fill** only for a row with no window; the model's maximum is not a served window.

The floor over-states a window for the few endpoints below it (for example 32,768 on one `glm-5.3-flash` provider); that is the accepted trade.

## What changed

Applied with `wt-model model edit <id> --context-window N` (a dated backup and a route sync each; no proxy restart):

| Row | Before | After | Why |
|---|---:|---:|---|
| `ollama/clef:cloud` | unknown | 65,536 | fill: a real cloud cap (64K; the local weights get 256K). clef is a decision model served through /v1/systemone |
| `ollama/gemma4:cloud` | unknown | 262,144 | fill: the daemon, the library page ("256K") and OpenRouter agree |
| `ollama/glm-5.2:cloud` | 976,000 | 1,000,000 | misread of the ollama.com label "976K" (the page prints value/1024, truncated); the daemon says 1,048,576, so 1,000,000 is the safe value |
| `openrouter/deepseek--deepseek-v4-flash-0731` | 1,048,576 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/deepseek--deepseek-v4-pro-0813` | 1,048,576 | 1,000,000 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/minimax--minimax-m3.1-flash` | 1,048,576 | 1,000,000 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/minimax--minimax-m3:free` | 1,048,576 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/moonshotai--kimi-k3` | 1,048,576 | 1,000,000 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/qwen--qwen3.8-27b` | 1,024,000 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/qwen--qwen3.8-flash` | 1,000,000 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/recursive--flint-v1.0:free` | unknown | 262,144 | fill: one OpenRouter endpoint, at 262,144 |
| `openrouter/xiaomi--mimo-v2.6-flash` | 1,048,576 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/z-ai--glm-5.2` | 1,048,576 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/z-ai--glm-5.3` | 1,048,576 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/z-ai/glm-5.3-flash` | 1,048,576 | 262,144 | min across OpenRouter's listed endpoints, floored at 262,144 and capped at the model's own maximum |
| `openrouter/nex-agi--nex-n2.5-pro:free` | unknown | removed | not on openrouter.ai/api/v1/models; no alias used it |

The OpenRouter fan-out the rule read (smallest and largest endpoint window, and the value now in the registry):

| OpenRouter model | Endpoints | Smallest | Largest | Window now |
|---|---:|---:|---:|---:|
| `z-ai/glm-5.3-flash` | 41 | 32,768 | 1,048,576 | 262,144 |
| `deepseek/deepseek-v4-flash-0731` | 25 | 262,144 | 1,048,576 | 262,144 |
| `deepseek/deepseek-v4-pro-0813` | 22 | 1,000,000 | 1,048,576 | 1,000,000 |
| `google/gemma-4-31b-it` | 17 | 131,072 | 262,144 | 262,144 |
| `z-ai/glm-5.2` | 26 | 262,144 | 1,048,576 | 262,144 |
| `z-ai/glm-5.3` | 50 | 262,144 | 1,048,576 | 262,144 |
| `moonshotai/kimi-k2.7-code` | 7 | 256,000 | 262,144 | 262,144 |
| `moonshotai/kimi-k3` | 28 | 1,000,000 | 1,048,576 | 1,000,000 |
| `minimax/minimax-m3` | 6 | 262,144 | 1,048,576 | 262,144 |
| `qwen/qwen3.5-397b-a17b` | 7 | 128,000 | 262,144 | 262,144 |
| `qwen/qwen3.8-flash` | 3 | 262,144 | 1,000,000 | 262,144 |
| `minimax/minimax-m2.7` | 1 | 196,608 | 196,608 | 196,608 |
| `qwen/qwen3.8-27b` | 25 | 65,536 | 1,024,000 | 262,144 |
| `qwen/qwen3.6-35b-a3b` | 12 | 256,000 | 262,144 | 262,144 |
| `anthropic/claude-haiku-5.5` | 5 | 1,000,000 | 1,000,000 | 1,000,000 |
| `reflection/beam-1.0-501b-a23b` | 5 | 1,048,576 | 1,048,576 | 1,048,576 |
| `recursive/flint-v1.0:free` | 1 | 262,144 | 262,144 | 262,144 |
| `minimax/minimax-m3.1-flash` | 11 | 1,000,000 | 1,048,576 | 1,000,000 |
| `anthropic/claude-opus-5.5` | 6 | 1,000,000 | 1,000,000 | 1,000,000 |
| `anthropic/claude-sonnet-5.5` | 5 | 1,000,000 | 1,000,000 | 1,000,000 |
| `anthropic/claude-fable-5.1` | 3 | 1,000,000 | 1,000,000 | 1,000,000 |
| `xiaomi/mimo-v2.6-pro` | 3 | 1,048,576 | 1,048,576 | 1,048,576 |
| `xiaomi/mimo-v2.6-flash` | 8 | 65,536 | 1,048,576 | 262,144 |

### Effect on the aliases

An alias window is the minimum over its targets, so the OpenRouter fallbacks (`z-ai/glm-5.3`, `z-ai/glm-5.3-flash`, `xiaomi/mimo-v2.6-flash`) now set every alias window, including the Claude slots:

| Alias | Before | After |
|---|---:|---:|
| `alias/claude-fable` | 1,000,000 | 262,144 |
| `alias/claude-haiku` | 1,000,000 | 262,144 |
| `alias/claude-opus` | 1,000,000 | 262,144 |
| `alias/claude-sonnet` | 1,000,000 | 262,144 |
| `alias/open-flash` | 1,000,000 | 262,144 |
| `alias/open-pro` | 1,048,576 | 262,144 |

Claude Code sessions on those slots compact at about 262k where they compacted at about 1M. Raising them again means raising those three rows, which the rule does not allow.

### The two OpenRouter MiniMax models, in the aliases

Added later the same day, at the owner's request: neither `minimax/minimax-m3` nor `minimax/minimax-m3.1-flash` is free, and both belong in the alias groups.

- The registry id of the m3 row was `openrouter/minimax--minimax-m3:free` although its model name is the paid `minimax/minimax-m3` and its prices are the paid ones ($0.30 in, $0.06 cached, $1.20 out per million tokens). An id cannot be edited, so the row was removed and added again as `openrouter/minimax--minimax-m3` with the same prices, family, curated source and a 262,144 window. Nothing but a stale survey line named the old id. The `m3:free` rows in the tables above and in the rollback block are that old row.
- `openrouter/minimax--minimax-m3` joined `alias/open-pro` (order 2), `alias/claude-fable` and `alias/claude-opus` (order 3). `openrouter/minimax--minimax-m3.1-flash` joined `alias/open-flash` (order 2), `alias/claude-sonnet` and `alias/claude-haiku` (order 3). Each sits at the order of the alias's other OpenRouter rows. One `wt-model alias apply` set all six; its dry run showed every alias window staying at 262,144.

## Not changed

- `ollama/glm-5.3-flash:cloud` stays at 1,000,000. The daemon says 1,048,576, but the conservative preference and a 4.6% gain do not justify moving it.
- `wt-model cloud-sync --only openrouter` also proposed two price updates (`z-ai/glm-5.3-flash`, `moonshotai/kimi-k2.7-code`); not applied, only the removal was.

## Not verified

- Whether OpenRouter skips providers whose window is smaller than the prompt. Its provider-routing page does not say. If it does, the larger windows were partly reachable.
- Whether ollama cloud enforces the daemon's `context_length` for each row; for most rows it is the manifest figure, and no ollama source states a cloud limit.
- Endpoint lists change by the hour; these were read once.

## Rollback

Windows before the audit's edits (the removed `nex-agi` row would be re-added with `wt-model model add`; the `m3:free` row is not listed because it was replaced, see above, and its old window was 1,048,576):

```sh
wt-model model edit ollama/clef:cloud --context-window 0
wt-model model edit ollama/gemma4:cloud --context-window 0
wt-model model edit ollama/glm-5.2:cloud --context-window 976000
wt-model model edit openrouter/deepseek--deepseek-v4-flash-0731 --context-window 1048576
wt-model model edit openrouter/deepseek--deepseek-v4-pro-0813 --context-window 1048576
wt-model model edit openrouter/minimax--minimax-m3.1-flash --context-window 1048576
wt-model model edit openrouter/moonshotai--kimi-k3 --context-window 1048576
wt-model model edit openrouter/qwen--qwen3.8-27b --context-window 1024000
wt-model model edit openrouter/qwen--qwen3.8-flash --context-window 1000000
wt-model model edit openrouter/recursive--flint-v1.0:free --context-window 0
wt-model model edit openrouter/xiaomi--mimo-v2.6-flash --context-window 1048576
wt-model model edit openrouter/z-ai--glm-5.2 --context-window 1048576
wt-model model edit openrouter/z-ai--glm-5.3 --context-window 1048576
wt-model model edit openrouter/z-ai/glm-5.3-flash --context-window 1048576
```
