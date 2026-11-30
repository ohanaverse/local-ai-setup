# Test fixtures

Every file here is a trimmed copy of a public download made on 2026-10-12, cut down to the rows the tests name, or a hand-made broken variant of one. None is a complete or current copy of its source, and no score here should be read as that source's present value.

| Files | Source | Licence and credit |
|---|---|---|
| `modelsdev.json`, `modelsdev_too_few.json`, `modelsdev_malformed.json` | models.dev, `https://models.dev/api.json` | MIT. models.dev, `https://github.com/anomalyco/models.dev` |
| `openrouter.json`, `openrouter_too_few.json`, `openrouter_malformed.json` | OpenRouter models API, `https://openrouter.ai/api/v1/models` | Source: Artificial Analysis (artificialanalysis.ai) via OpenRouter (openrouter.ai/rankings). |
| `arena_page1.json`, `arena_page2.json`, `arena_too_few.json`, `arena_malformed.json`, `arena_error.json` | Arena agent leaderboard, Hugging Face dataset `lmarena-ai/leaderboard-dataset`, config `agent`, split `latest`, read through the dataset viewer's rows API | CC BY 4.0. Arena (arena.ai), dataset lmarena-ai/leaderboard-dataset |
| `eci_scores.csv`, `eci_scores_too_few.csv`, `eci_scores_malformed.csv` | Epoch AI benchmark data, `https://epoch.ai/data/benchmark_data.zip`, member `epoch_capabilities_index/eci_scores.csv` | CC BY 4.0. Epoch AI, 'Capabilities & benchmarking', https://epoch.ai/benchmarks |
| `inventory.json` (moved) | `wt-model model list --json` on the owner's machine | This repository. No longer in this directory: it is `docs/contracts/model-list.sample.json`, at the repo root, which wt's tests read too (`wt/cmd/wt-model/model_list_contract_test.go`). The tests here read it through `INVENTORY` in `tests/conftest.py`. The registry path is made up; `size_bytes` and `path` are nulled. |
| `catalog.json` | Hand-written for the tests | This repository. A `wt-model identity list --json` document aligned with the golden inventory `docs/contracts/model-list.sample.json`: every inventory row that names an identity is a row of that identity, and `ollama/gemma4:31b-mlx` stays unmatched (`identity_name` `""`). Its `medgemma-27b` key `google/medgemma-27b` is on purpose a key `modelsdev.json` lacks — the keyed-but-unscored case. Read through `CATALOG` in `tests/conftest.py`. |
| `catalog_calibrated.json` | Hand-written for the tests | This repository. `catalog.json` after the owner added an identity for the unmatched row: `gemma4-31b`, keyed `google/gemma-4-31b-it` (a key `modelsdev.json` has and nothing scores), `catalog_version` `fixture-2`. Read only by `tests/test_calibration.py`, which edits the golden inventory in memory so the `gemma4:31b-mlx` row names it. |
| `vendors.toml` | Hand-written for the tests | This repository. The same shape as `src/modeltiers/data/vendors.toml`, with one lab at a made-up address. |
| `aliases.toml` | Hand-written for the tests | This repository. The same shape as `src/modeltiers/data/aliases.toml`; its entries are chosen for the tests and are not calibration. |
| `aliases_calibrated.toml` | Hand-written for the tests | This repository. `aliases.toml` after one calibration pass: one more alias, a declared key marked `candidate = true` because no fixture-catalog identity carries it. Read only by `tests/test_calibration.py`. |
| `contracts.toml` | Hand-written for the tests | This repository. The same shape as `src/modeltiers/data/contracts.toml`, with four sentinels that the golden fixtures satisfy. Its floors are not kept in step with the committed file's. |

Changes made to the copies:

- **Rows removed.** Each file keeps between one and twelve rows.
- **Fields removed.** models.dev rows keep `id`, `name`, `tool_call`, `open_weights`, `limit` and `canonical_model_id`. OpenRouter rows keep `id`, `name`, `context_length` and `benchmarks.artificial_analysis`; `hugging_face_id` was added by hand to three rows (two with an id, one empty) for the card-link tests. Arena rows keep `model_name`, `organization`, `score`, `score_ci_lower`, `score_ci_upper`, `rank` and `category`, and the page's `features` list is dropped. The Epoch CSV keeps every column.
- **Page counts rewritten.** `num_rows_total` in the Arena pages is the fixture's own row count (6, or 1 in `arena_too_few.json`), and `row_idx` is renumbered.
- **Broken on purpose.** The `*_malformed.*` files are in a shape the parser must refuse. `arena_error.json` is the error body the rows API returned during design, unchanged.

The Epoch fixtures are CSV text so they can be read and diffed; the `epoch_zip` fixture in `tests/conftest.py` puts one in a ZIP archive in memory.

`docs/contracts/scores.sample.toml`, at the repo root, is what `modeltiers run` writes from the golden fixtures here and the inventory in `docs/contracts/model-list.sample.json`, with `catalog.json`, `aliases.toml` and `contracts.toml` (not with the calibrated variants), with no `scorer_version` line. A change to any of them changes that file; `tests/test_output.py` and `tests/test_cli.py` compare against it apart from timestamps and `scorer_version`, `tests/test_scores_contract.py` checks it against the scores contract's rules, and wt's `internal/scores/contract_test.go` asserts its entries' values.
