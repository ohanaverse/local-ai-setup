# Usage by served model Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `wt usage` and `wt-model usage` show, for every alias, which concrete model served its requests (the four `alias/claude-*` slot aliases first), then every served model, over a variable window; then retire `wt stats`.

**Architecture:** A new host-side builder (`internal/usagereport`) joins registry alias chains with a new `(model_group, model)` spend query and answers one wire document, `modelapi.UsageReport`, from a new `GET /control/v1/usage?since=SECONDS`. A session-safe renderer (`internal/usageview`) prints it. `wt usage` asks the model server; `wt-model usage` calls the builder in process. PR 2 replaces `wt stats` with a retired stub and deletes what only it used.

**Tech Stack:** Go 1.26.7 (module `wt/`), cobra, `psql` through `internal/spend`, `docs/contracts/` JSON fixtures.

**Spec:** `docs/superpowers/specs/2026-11-28-usage-by-served-model-design.md` (read its "Amendments after recon" section too).

## Global Constraints

Every task's requirements include this section. Paths are from the repo root; Go commands run in `wt/`.

- Work only in the linked worktree; never commit in the primary checkout. Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`; PR bodies end with `🤖 Generated with [Claude Code](https://claude.com/claude-code)` and use `Refs #N`, never a closing keyword.
- GitHub CI is off: before each PR run `make pre-pr` with `run_in_background`, read `GATE_EXIT` from its log (no inner `&`), and push only on green. A red only in `internal/modelclient` 30 ms/3 s tests is load: rerun idle.
- The window is `(as_of - since, as_of]`, exclusive at the start, inclusive at the end (`spend.InWindow`); `startTime` is zone-less UTC (`PGTZ=UTC`, UTC `timestamp '…'` literals).
- `since`: Go duration or `<N>d`, minimum 1 minute, maximum 90 days, default `1h`. Wire carries whole seconds as `since`. The server computes the window from its own clock.
- No `modelapi.SchemaVersion` bump (a bump locks out old pairs). An old server's 404 `not_found` is the "predates usage" signal.
- `modelapi` payload lists are `[]`, never `null`; enums are constants in `modelapi`; JSON keys snake_case, times RFC 3339 UTC, two-space indent, one document (style guide J1–J7).
- Stderr lines start `wt:` / `wt-model:`; notes are `wt: note: …`; errors are one lower-case line without `error:` (style guide N1, M3, M4, M6). Text from outside (model ids, groups, served strings) goes through `cli.VisibleID` before printing, and the client `clean()`s every decoded string.
- The database address and any secret never appear in output or errors (existing `internal/spend` rules).
- `internal/depcheck` rules: session code may not link `litellm`, `spend`, `modelserver`, `modeladmin` and the rest of `adminBanned`; every new package is classified in `internal/depcheck/depcheck_test.go`.
- Guides never embed live model state; examples are labelled illustrative and dated. Docs use `/Users/user_name`, never a real home directory.
- Installing: after PR 1 merges, `make install` on both machines and restart `wt-model serve` on the host before `wt usage` works against it.

## Review Focus

Input classes the spec implies and no happy-path test exercises; each has a test in the owning task.

1. `--since` of `0`, `-1h`, `30s`, `91d`, `1.5h`, `2d`, `abc` and the empty string (Task 7, 9, 10).
2. Two chain targets of one alias that produce the same route string (`openai/<name>` from omlx and mtplx): flagged ambiguous, never guessed (Task 4).
3. An alias with no live traffic, a redirect alias with and without traffic, and an alias deleted from the registry that still has logged traffic (Task 4).
4. Hostile or odd text in `model_group` / `model` (control characters, bidi marks, very long ids) reaching the terminal (Tasks 6, 8, 9).
5. Usage data unreadable or an empty window: chains still print, lists are `[]`, exit 1 only when unreadable; a zero-request alias never divides by zero (Tasks 4, 8, 9).
6. 80-column terminals: the alias block and the model table stay readable (Task 8).

---

## PR 1: the report

Branch: `worktree-usage-by-model` (the worktree `.claude/worktrees/usage-by-model`).

### Task 1: A secret-free route string shared with `BuildEntry`

**Files:**
- Modify: `wt/internal/provider/provider.go` (next to `Policy` and `PolicyFor`)
- Modify: `wt/internal/litellm/entry.go:107-110` (use it)
- Test: `wt/internal/provider/route_model_test.go`, `wt/internal/litellm/entry_test.go`

**Interfaces:**
- Produces: `func RouteModel(p Policy, modelName string) string` (`p.Prefix` when `p.FixedModel`, else `p.Prefix + modelName`) and `func RouteModelFor(providerID, modelName string) (string, bool)` (false when `PolicyFor` says the provider is not routed through LiteLLM, and when the policy is not `FixedModel` and `modelName` is empty).

- [ ] **Step 1: Write the failing tests.** `TestRouteModelPerProvider`: ollama + `glm-5.3-flash:cloud` → `ollama_chat/glm-5.3-flash:cloud`; omlx `Qwen3.6-27B-4bit` → `openai/Qwen3.6-27B-4bit`; rec `flint` → `openai/flint`; openrouter `qwen/qwen3.8-flash` → `openrouter/qwen/qwen3.8-flash`; claude-subscription `claude-sonnet-5-5` → `anthropic/claude-sonnet-5-5`; llamacpp `anything` → `openai/local-model`. `TestRouteModelForRefusals`: unknown provider id → `("", false)`; a native provider → `("", false)`; ollama with `""` → `("", false)`. `TestRouteModelCoversEveryPolicy` loops `provider.Policies()` and asserts every id either yields a non-empty string or is a documented refusal. In `entry_test.go` add `TestBuildEntryModelEqualsRouteModelFor`: for each routed provider, `BuildEntry`'s `litellm_params.model` equals `RouteModelFor` for the same model.
- [ ] **Step 2: Run** `cd wt && go test ./internal/provider ./internal/litellm -run 'RouteModel|BuildEntryModelEquals' -count=1` — expect FAIL (undefined).
- [ ] **Step 3: Implement** both functions in `provider.go`; replace the four-line block at `entry.go:107-110` (`model := pol.Prefix` through its closing brace) with `model := provider.RouteModel(pol, m.ModelName)` and add the `internal/provider` import to `entry.go` (only `policy.go` imports it today); keep `PolicyFor` and the later `V1Base`/`SecretRef` uses.
- [ ] **Step 4: Run** the same command plus `go test ./internal/litellm ./cmd/wt-model -count=1` — expect PASS (existing `TestBuildEntry*`, `TestPoliciesPinned` unchanged).
- [ ] **Step 5: Commit** `refactor(wt): one secret-free route string shared by BuildEntry and reports`.

### Task 2: The served-model spend query

**Files:**
- Modify: `wt/internal/spend/spend.go`
- Test: `wt/internal/spend/served_test.go` (new), extend `conn_test.go`

**Interfaces:**
- Produces: `type ServedRow struct { ModelGroup, Model string; Requests, Errors, PromptTokens, CompletionTokens int64; Spend float64; LastSeen time.Time }` and `func QueryServed(ctx context.Context, dsn string, start, end time.Time) ([]ServedRow, error)`. Errors are the existing `ErrNoPsql`, `ErrUnreachable`, `ErrQuery`, `ErrNoConnectionString`, `ErrConnectionString`; rows come back ordered by group then model; `LastSeen` is UTC.
- Internal: `runQuery(ctx, dsn, sql string) ([]byte, error)` extracted from `Query` (blank-dsn check, `connEnv`, `lookPath`, 10 s deadline, `runPsql`, the failure `switch`); `windowPredicate(start, end time.Time) string` shared by both SQL builders; `servedSQL(start, end time.Time) string`.

- [ ] **Step 1: Write failing tests** (use `stubPsql`, `winStart`, `winEnd`): `TestQueryServedParsesRows` (stub stdout with two rows, one `last_seen` `"2026-11-29T00:45:12.062Z"`; assert fields and `LastSeen == time.Date(2026,11,29,0,45,12,62e6,time.UTC)`); `TestQueryServedEmptyWindowIsEmptySlice` (`[]` → non-nil empty slice); `TestQueryServedKeepsOddIdsWhole` (group `alias/ünï "q"`); `TestServedSQL` (whole-string golden: selects `coalesce(model_group,'')`, `coalesce(model,'')`, `count(*) FILTER (WHERE coalesce(status,'') <> 'success') AS errors`, sums, `to_char(max("startTime"),'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') AS last_seen`, `GROUP BY 1,2 ORDER BY 1,2`); `TestServedSQLWindowIsInWindow` (reuse the `sqlWindowBound` regexp from `TestQuerySQLWindowIsInWindow` over `servedSQL`); `TestQueryServedKeepsTheConnectionOutOfArgv` (same argv/env assertions as the `Query` test, with `servedSQL`); error-mapping cases mirroring `Query`'s (blank dsn, psql missing, exit 2 → unreachable, other exit → query). Existing `Query` tests must still pass unchanged.
- [ ] **Step 2: Run** `cd wt && go test ./internal/spend -count=1` — FAIL (undefined).
- [ ] **Step 3: Implement** `runQuery` (refactor, no behaviour change to `Query`), `windowPredicate`, `servedSQL`, `QueryServed`; parse `last_seen` as RFC 3339 and fail the row set with `ErrQuery` when it does not parse.
- [ ] **Step 4: Run** `go test ./internal/spend -count=1` — PASS.
- [ ] **Step 5: Commit** `feat(wt): spend query grouped by requested and served model`.

### Task 3: The wire types, fixture and contract tests

**Files:**
- Modify: `wt/internal/modelapi/modelapi.go`, `wt/internal/modelapi/modelapi_test.go`
- Modify: `docs/contracts/model-api.sample.json`
- Modify: `wt/internal/modelclient/client_test.go` (fixture-decode test only; the method comes in Task 6)

**Interfaces:**
- Produces (flat structs, no embedding; json tags exactly as shown):
  - `UsageStatusOK = "ok"`, `UsageNotConfigured = "not_configured"`, `UsageUnavailable = "unavailable"`; `UsageVersion = 1`; `MaxUsageSince = 90 * 24 * time.Hour`, `MinUsageSince = time.Minute`.
  - `type UsageReport struct { Version int "version"; AsOf string "as_of"; SinceSeconds int64 "since_seconds"; UsageStatus string "usage_status"; UsageReason string "usage_reason,omitempty"; Aliases []UsageAlias "aliases"; Models []UsageModel "models" }`
  - `type UsageAlias struct { ID string "id"; Slot bool "slot"; RedirectTo string "redirect_to,omitempty"; Requests int64 "requests"; Errors int64 "errors"; Targets []UsageTarget "targets" }` (`Requests`/`Errors` total every logged row of the alias, matched or not)
  - `type UsageTarget struct { ID string "id,omitempty"; Served string "served,omitempty"; Order int "order"; ProviderID string "provider_id,omitempty"; Location string "location,omitempty"; InChain bool "in_chain"; Ambiguous bool "ambiguous,omitempty"; Subscription bool "subscription,omitempty"; Requests, Errors, PromptTokens, CompletionTokens int64; Spend float64; LastSeen string "last_seen,omitempty" }` (tags: `requests`, `errors`, `prompt_tokens`, `completion_tokens`, `spend`)
  - `type UsageModel struct { Model string "model"; ID string "id,omitempty"; Via []string "via"; Subscription bool "subscription,omitempty"; Requests, Errors, PromptTokens, CompletionTokens int64; Spend float64; LastSeen string "last_seen,omitempty" }`

- [ ] **Step 1: Write failing tests.** In `modelapi_test.go` add `"usage": &UsageReport{}` to the `members` map of `TestFixtureMatchesTypes`; add `TestUsageReportListsAreNeverNull` (marshal a zero `UsageReport` built through a constructor-free literal with empty slices → `"aliases":[]`, `"models":[]`, and `Via` `[]`). In `client_test.go` extend the fixture mux (`serve("/control/v1/usage","usage")`) as a no-op until Task 6.
- [ ] **Step 2: Add the `usage` member to `model-api.sample.json`**: a report with `usage_status` `ok` that contains every optional key at least once: a slot alias with two targets (one served and `subscription`, one never served), a redirect alias with traffic (`redirect_to` set), an alias with two targets sharing one route string (`ambiguous` true, 0 requests) plus the extra row (`in_chain` false, `ambiguous` true), an out-of-chain target, and model rows including one with `via` of two entries, one `subscription` row and a `(no model group)` row. `usage_reason` appears in `usage-report.unavailable.sample.json` (Task 9), which gets its own strict decode into `modelapi.UsageReport`. Use dated, illustrative numbers.
- [ ] **Step 3: Run** `go test ./internal/modelapi ./internal/modelserver ./internal/modelclient -count=1` — FAIL until the types exist; add them with doc comments; PASS after.
- [ ] **Step 4: Commit** `feat(wt): modelapi.UsageReport wire types and fixture`.

### Task 4: The join (`internal/usagereport`)

**Files:**
- Create: `wt/internal/usagereport/usagereport.go`, `wt/internal/usagereport/usagereport_test.go`
- Modify: `wt/internal/depcheck/depcheck_test.go` (classify the new package as unrestricted/`otherPackages`)

**Interfaces:**
- Consumes: `config.Config` (`Aliases`, `Models`, `Providers`, `AliasTargets`, `AliasByID`, `ResolveLocation`, `IndexModelByID`, `AliasIDPrefix`), `config.IsSubscriptionProvider`, `provider.RouteModelFor` (Task 1), `spend.ServedRow` and the spend sentinel errors (Task 2), `litellm.ErrNoDatabase`, `modelapi.Usage*` (Task 3).
- Produces: `var SlotAliasIDs = []string{"alias/claude-fable", "alias/claude-opus", "alias/claude-sonnet", "alias/claude-haiku"}` and `type Input struct { Cfg *config.Config; AsOf time.Time; Since time.Duration; Rows []spend.ServedRow; Err error }` and `func Build(in Input) modelapi.UsageReport`. `Err != nil` yields `usage_status` `not_configured` for `litellm.ErrNoDatabase` / `spend.ErrNoConnectionString` and `unavailable` (reason = `Err.Error()`) otherwise, with chains and zero stats and `Models` `[]`.

Rules (each is a test below):
- Aliases: registry aliases whose id has `alias/`; the `SlotAliasIDs` that exist first in that order, then the rest in registry order. Targets in `order` (zero order means position+1), ties in registry order. A target's route string is `provider.RouteModelFor(provider id, model_name)`; a target whose model is missing from the registry or has no route string is listed with empty `served` and no stats.
- A served row `(group, model)` with `group` an alias matches the target of that alias whose route string equals `model`. Several targets with the same route string are all `Ambiguous` with zero stats, and one extra `InChain:false, Ambiguous:true` row carries the stats. No match: an extra `InChain:false` row (`Order` 0, `ID` empty). Extra rows come last, by requests descending. `UsageAlias.Requests/Errors` total every row of the group.
- Redirect alias: shown (with `RedirectTo`) only when it has traffic; its chain is `cfg.AliasTargets(a)`.
- A group that is not a registry alias (deleted alias, typo) gets no block; its traffic appears only in `Models`.
- Models: one row per distinct served string (`Model`), `ID` set when exactly one registry model has that route string, `Via` the sorted distinct groups, stats summed; every group-empty row collapses into one row named `(no model group)`; a non-empty group with empty model is `(none)`. Order: requests descending, `Model` ascending, `(no model group)` last. `Subscription` is true when `ID` resolves to a subscription provider, and for a target when its provider is; extra and ambiguous rows are never marked. An extra target row whose served `model` is empty has `Served` `(none)`.
- `LastSeen` is the max, RFC 3339 UTC; omitted when never served.

- [ ] **Step 1: Write failing tests** against a fixture registry (providers `claude-subscription`, `ollama`, `openrouter`, `omlx`, `mtplx`; models `claude-sonnet-5-5`, `ollama/glm-5.3-flash:cloud`, `ollama/mimo-v2.6-flash:cloud`, `ollama/inkling-2-small:cloud`, `openrouter/qwen--qwen3.8-flash` with `model_name` `qwen/qwen3.8-flash`, `omlx/a` and `mtplx/b` both with `model_name` `x`; aliases `alias/claude-sonnet` (sonnet order 1, glm order 2), `alias/open-flash` (glm and mimo both order 1), `alias/dup` (omlx/a and mtplx/b, order 1), `alias/old` redirecting to `alias/open-flash`). Rows are the dated live examples (2026-11-28, 24 h, illustrative): sonnet 2332 req / 2 err / 554,020,928 in / 1,694,901 out / $104.38; mimo via `alias/open-flash` 218; glm via `alias/open-flash` 23; direct inkling 380; direct qwen 33. Tests: `TestSlotAliasesComeFirstAndChainsAreWhole` (order `claude-sonnet`, then `open-flash`, `dup`; sonnet's second target has `Requests` 0 and empty `LastSeen`); `TestServedRowLandsOnItsTarget` (sonnet #1 `Requests` 2332, `Errors` 2, `Subscription` true, alias total 2332); `TestEqualOrderTargetsShareTraffic`; `TestServedRowOutsideTheChainIsKept` (row `alias/claude-sonnet|ollama_chat/zzz:cloud|3` → extra target `InChain` false, `Served` `ollama_chat/zzz:cloud`, `Order` 0, not `Subscription`; alias total includes it; a row `("alias/claude-sonnet","",1)` gives an extra target with `Served` `(none)`); `TestDuplicateRouteStringsAreAmbiguous` (row `alias/dup|openai/x|4` → both chain targets `Ambiguous`, 0 requests, plus one extra row with 4 that is not `Subscription`; the `Models` row `openai/x` has an empty `ID` because two registry models share the string); `TestRedirectBlockOnlyWithTraffic` (no traffic → no `alias/old` block; row `alias/old|ollama_chat/glm-5.3-flash:cloud|2` → block with `RedirectTo` `alias/open-flash`, glm target 2); `TestUnconfiguredGroupOnlyInModels` (group `alias/sonnet-main` → no block, `Via` contains it); `TestModelsViaAndIDs` (mimo reached via `alias/open-flash` and directly: `Via` `["alias/open-flash","ollama/mimo-v2.6-flash:cloud"]`, requests summed, `ID` `ollama/mimo-v2.6-flash:cloud`; qwen `Model` `openrouter/qwen/qwen3.8-flash`, `ID` `openrouter/qwen--qwen3.8-flash`); `TestEmptyGroupRowsCollapse` (rows `("", "unknown-model", 5 req, 5 err)`, `("", "", 52, 52)` → one `(no model group)` row of 57/57, last in `Models`; `("alias/x","")` → `(none)`); `TestUnreadableUsageKeepsChains` (`Err` = `spend.ErrNoConnectionString` → `not_configured`; `fmt.Errorf("%w: boom", spend.ErrUnreachable)` → `unavailable` with `boom` in `UsageReason`; chains present, `Models` `[]` non-nil, `Targets` never nil); `TestAliasWithNoTargetsIsListed` (`Targets` `[]`); `TestNeverNullLists` (marshal a report from an empty registry: `"aliases":[]`).
- [ ] **Step 2: Run** `cd wt && go test ./internal/usagereport ./internal/depcheck -count=1` — FAIL.
- [ ] **Step 3: Implement** `Build` (index route strings once: per alias for matching, globally for `Models.ID`) and classify the package in `depcheck_test.go`.
- [ ] **Step 4: Run** the same — PASS.
- [ ] **Step 5: Commit** `feat(wt): usagereport joins alias chains with served-model usage`.

### Task 5: `GET /control/v1/usage`

**Files:**
- Modify: `wt/internal/modelserver/deps.go` (seam + real func), `wt/internal/modelserver/server.go` (route, next to `GET /control/v1/spend`), `wt/internal/modelserver/support.go` (handler)
- Test: `wt/internal/modelserver/support_test.go`, `wt/internal/modelserver/catalog_test.go` (fixture-keys test)

**Interfaces:**
- Consumes: `usagereport.Build`, `spend.QueryServed`, `litellm.DatabaseURL`.
- Produces: `Deps.Served func(ctx context.Context, start, end time.Time) ([]spend.ServedRow, error)`; `realQueryServed` (mirror of `realQuerySpend`); handler `func (s *Server) usage(w http.ResponseWriter, r *http.Request)`. Query parameter `since` (whole seconds, required); outside `[MinUsageSince, MaxUsageSince]`, missing or malformed answers 400 `bad_request` naming the allowed range. Always 200 otherwise, with `usage_status` carrying the database state. `Served == nil` is `not_configured`. `as_of` is `s.d.Now().UTC()`; the window is `(as_of - since, as_of]`.

- [ ] **Step 1: Write failing tests** (pattern: `newSupportTS`, `call`, `wantAPIError`, test `Deps.Config` returning a cfg with aliases): `TestUsageReturnsChainsAndRows` (fake `d.Served` records `(start,end)`; assert `end == testNow`, `start == testNow - 6h`, body decodes into `UsageReport` with the alias block and a model row); `TestUsageSinceIsValidated` (`since` missing, `abc`, `59`, `7776001`, `-5` → 400 `CodeBadRequest`; `60` and `7776000` accepted); `TestUsageDatabaseStates` (`Served` returning `litellm.ErrNoDatabase` and `spend.ErrNoConnectionString` → 200 + `not_configured`; an unreachable error → 200 + `unavailable`, reason present, chains present; `d.Served = nil` → `not_configured`); `TestUsageJSONMatchesFixture` (the union of keys over all aliases, targets and models of the marshalled answer, built from a registry and rows that exercise every optional key, equals the union in the fixture's `usage` member, as `TestCatalogJSONMatchesFixture` does); the generic unauthorised and unknown-path tests still pass; `TestWriteErrorCodesAreConstants` still passes (use `modelapi.CodeBadRequest`).
- [ ] **Step 2: Run** `cd wt && go test ./internal/modelserver -count=1` — FAIL.
- [ ] **Step 3: Implement** seam, real func, route, handler. No new error code.
- [ ] **Step 4: Run** the same — PASS.
- [ ] **Step 5: Commit** `feat(wt): GET /control/v1/usage on the model server`.

### Task 6: `modelclient.Client.Usage`

**Files:**
- Modify: `wt/internal/modelclient/client.go` (next to `Spend`), `wt/internal/modelclient/errors.go` only if a helper is needed
- Test: `wt/internal/modelclient/client_test.go`

**Interfaces:**
- Produces: `func (c *Client) Usage(ctx context.Context, since time.Duration) (modelapi.UsageReport, error)`: `GET /control/v1/usage` with `since` in whole seconds through `c.checked`, then `clean()` on EVERY string field of the returned report, with no exceptions: `AsOf`, `UsageStatus`, `UsageReason`; each alias `ID` and `RedirectTo`; each target `ID`, `Served`, `ProviderID`, `Location` and `LastSeen`; each model `Model`, `ID`, every `Via[]` element and `LastSeen`. `TestEveryDecodedStringIsCleaned` walks them all by reflection, so a string field added later must be cleaned too. An old server surfaces as a `*modelapi.ResponseError` with code `not_found`; callers test `modelclient.IsCode(err, modelapi.CodeNotFound)`.

- [ ] **Step 1: Write failing tests**: `TestUsageSendsSecondsAndDecodes`; `TestUsageOldServerIsNotFound` (`apiErr(w, 404, modelapi.CodeNotFound, modelapi.MsgNotFound)` → `IsCode` true); add `c.Usage` to `TestEveryCallSendsTheBearerToken`'s `calls` and `/usage` to its handler switch; add `UsageReport` to `TestEveryDecodedStringIsCleaned` via the `filled`/`fillStrings` helpers; `TestServerTextCannotForgeLines` gets a hostile `model_group` containing `\n` and ESC; finish the fixture-decode case from Task 3.
- [ ] **Step 2: Run** `cd wt && go test ./internal/modelclient -count=1` — FAIL. **Step 3: Implement.** **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat(wt): modelclient.Usage`.

### Task 7: `--since` parsing

**Files:**
- Create: `wt/internal/cli/since.go`, `wt/internal/cli/since_test.go`

**Interfaces:**
- Produces: `func ParseSince(s string) (time.Duration, error)` — accepts `time.ParseDuration` forms and `<N>d` (N a positive integer, `N*24h`); `""` → `1h`; rejects below `modelapi.MinUsageSince` and above `modelapi.MaxUsageSince` (compare N with `MaxUsageSince/(24*time.Hour)` on the integer before multiplying; an integer overflow is `not a duration`); errors are `--since %q is not a duration (use 90m, 6h or 2d)` and `--since %q is outside 1m to 90d` (style guide M6; the quoted value passes through `VisibleID`).

- [ ] **Step 1: Write failing table test** `TestParseSince`: `""`→1h; `90m`; `6h`; `1.5h`→90m (valid); `2d`→48h; `1d`→24h; `90d` ok; `91d`, `0`, `-1h`, `30s`, `1.5d`, `d`, `0d`, `-1d`, `abc`, `1d12h` → error with the right wording; `213504d` and `9223372036854775807d` → the `outside 1m to 90d` error (they must not wrap `time.Duration`); `99999999999999999999d` → the `not a duration` error; `59s` error, `60s` ok.
- [ ] **Step 2: Run** `cd wt && go test ./internal/cli -run ParseSince -count=1` — FAIL. **Step 3: Implement.** **Step 4: Run** — PASS. **Step 5: Commit** `feat(wt): shared --since parser`.

### Task 8: The renderer (`internal/usageview`)

**Files:**
- Create: `wt/internal/usageview/usageview.go`, `wt/internal/usageview/usageview_test.go`, `wt/internal/usageview/testdata/report.golden`, `wt/internal/usageview/testdata/report.80.golden`
- Modify: `wt/internal/depcheck/depcheck_test.go` (add `internal/usageview` to `sessionLibraries`, so the ratchet holds it off the admin packages; it imports only `modelapi` and `cli`)

**Interfaces:**
- Produces: `func Render(rep modelapi.UsageReport, width int) string`; helpers `Tokens(n int64) string` (`0`→`0`, `999`→`999`, `1500`→`1.5k`, `277_875_875`→`277.9M`, `1_107_080`→`1.1M`, thousands step 1000, one decimal, `k`/`M`/`B`); `Age(lastSeen string, asOf time.Time) string` (`never` when empty, else `<1m`, `4m ago`, `2h ago`, `3d ago`); `Money(v float64, subscription bool) string` (`$58.50`, trailing `*` when subscription, `$0.0000`-free: two decimals, `$0.00` for zero).
- Layout: per alias a header line `alias/claude-sonnet   since 6h` (a redirect: `alias/old -> alias/new`), then target lines `#<order> <name> <provider/location> <req> <share>% <err> <in> <out> <spend> <age>`; a target not in the chain prints `?` for its order and `(not in chain)`; an ambiguous one `(ambiguous)`; a zero-request alias prints shares as `-`. Then a blank line and the model table (`cli.RenderPlainTable`, columns `MODEL VIA REQ ERR IN OUT SPEND LAST`, `VIA` joined by `,` and cut to fit), then footnotes: `* list-price estimate for a subscription model, not a bill` (only when any marked row is shown) and, when the `(no model group)` row is shown, `(no model group) is mostly /v1/models listing and auth failures`. `usage_status != ok` prints the chains only and no model table. All ids pass through `cli.VisibleID`. A row both out of the chain and ambiguous prints `(ambiguous)`, not `(not in chain)`; a target with an empty `served` prints `(none)`.

- [ ] **Step 1: Write failing tests**: `TestTokens` table (above values plus `999_999`→`1.0M`, `0`→`0`, negative treated as `0`); `TestAge`; `TestMoney`; `TestRenderGolden` (a fixed report equal to the Task 3 fixture's `usage` member rendered at width 120 against `report.golden`); `TestRenderNarrow` (width 80 against `report.80.golden`; no line exceeds 80 cells; the key column is never truncated); `TestRenderZeroRequestAliasHasNoShare`; `TestRenderUnavailableShowsChainsOnly`; `TestRenderHostileIdsAreEscaped` (an id with ESC and a bidi mark prints escaped); `TestRenderRedirectHeader` (`alias/old -> alias/new`); `TestRenderAmbiguousAndNotInChainRows`; `TestRenderFootnotes` (the `*` footnote only when a marked row is shown, the `(no model group)` footnote only with that row); `TestRenderEmptyServedNamesNone`.
- [ ] **Step 2: Run** `cd wt && go test ./internal/usageview ./internal/depcheck -count=1` — FAIL. **Step 3: Implement**; gate regeneration in the tests on `os.Getenv("UPDATE_GOLDEN") != ""` (the convention of `internal/modelmode` and `internal/modelsetup`), write the goldens once, then read both and confirm they match the sketch in the spec before committing. The golden report is built to exercise the redirect header, an ambiguous row, an out-of-chain row, a subscription row and the `(no model group)` row. **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat(wt): usage report renderer`.

### Task 9: `wt-model usage`

**Files:**
- Create: `wt/cmd/wt-model/usage.go`, `wt/cmd/wt-model/usage_test.go`, `wt/cmd/wt-model/usage_contract_test.go`
- Modify: `wt/cmd/wt-model/main.go` (append `usageCmd(h)` to `root.AddCommand`), `wt/cmd/wt-model/seams.go` (`usageQuery`, `usageNow` seams; fail-closed stubs in `testHost()`), `wt/cmd/wt-model/help_test.go` (`wtModelCommandFloor` 24 → 25), `wt/cmd/wt-model/host_test.go` (`TestHostCommandsStillLoadTheRegistry` row)
- Create: `docs/contracts/usage-report.sample.json`, `docs/contracts/usage-report.unavailable.sample.json`

**Interfaces:**
- Consumes: `h.hostConfig()`, `usagereport.Build`, `usageview.Render`, `cli.ParseSince`, `spend.QueryServed` + `litellm.DatabaseURL` (real seam), `exitcode.New`, `writeIndentedJSON`.
- Produces: `func usageCmd(h *host) *cobra.Command` — `Use: "usage"`, `Short: "Show usage by alias and served model"` (no period), flags `--since DURATION` (default `1h`), `--json` (`print one JSON document (docs/contracts/usage-report.sample.json)`), `Long` and `Example` with the exit codes. Works with `serve` stopped. The render width comes from `h.stdoutWidth()` (`testHost()` pins it to 0). Exit 0 report printed; 1 when `usage_status` is not `ok` (report still printed first, then one stderr line `wt-model: usage unavailable: <reason>` or `wt-model: usage not configured: no LiteLLM database is named — run 'wt-model litellm set --url URL --api-key KEY'` (style guide M6: the setup command is quoted whole); with `--json` the exit is `exitcode.New(1, err, true)` after the document); 1 plain error for a bad `--since` (usage error, nothing queried).

- [ ] **Step 1: Write failing tests** (`testHost`, `execWTModel`, `modelHome`/`aliasEnv`): `TestUsagePrintsAliasBlocksThenModels` (seam returns the Task 4 rows; stdout contains the slot alias block before the model table); `TestUsageJSONMatchesFixture` (byte-for-byte against `usage-report.sample.json` with a pinned clock; generate the fixtures once with `UPDATE_GOLDEN=1`, implemented in the test, then review them against `modelapi.UsageReport`; a second test strict-decodes both `usage-report*.sample.json` files into `modelapi.UsageReport` with `DisallowUnknownFields`); `TestUsageUnavailableStillPrintsChainsAndExits1` (stderr one line, stdout has the chains, `exitcode.Of(err) == 1`; matching `usage-report.unavailable.sample.json` under `--json`); `TestUsageBadSinceNeverQueries` (seam must not be called; error wording from Task 7); `TestUsageHostileIdsAreEscaped` (a `model_group` holding ESC and U+202E reaches stdout spelled out, since the host path never passes through the client's `clean()`); `TestUsageEmptyWindowExitsZero` (seam returns no rows and no error: status `ok`, chains print, `models` `[]`, exit 0); `TestUsageNeedsNoRunningServer` (no `serve`, scratch registry).
- [ ] **Step 2: Run** `cd wt && go test ./cmd/wt-model -count=1` — FAIL. **Step 3: Implement.** **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat(wt): wt-model usage`.

### Task 10: `wt usage`

**Files:**
- Create: `wt/cmd/wt-session/usage.go`, `wt/cmd/wt-session/usage_test.go`
- Modify: `wt/cmd/wt-session/main.go` (register `usageCmd(a)` in the `cmd.AddCommand(...)` list), `wt/cmd/wt-session/main_test.go` (`TestRootHelpListsModelSubcommands` gains `"usage"`), `wt/cmd/wt-session/models_test.go` (`fakeModelServer` gains a `Usage` field and a `/control/v1/usage` handler), `wt/cmd/wt-session/flip_test.go` (`TestEachModelNeedingPathRefuses` gains the row `{"usage", []string{"usage"}, false, "usage is not shown"}`), `wt/cmd/wt-session/mode_gate_test.go` (the one-shot table gains `usage`), `wt/cmd/wt-session/native_test.go` (a native-mode refusal case for `wt usage`)

**Interfaces:**
- Consumes: `a.openModels(ctx, "usage is not shown")`, `ms.client.Usage`, `cli.ParseSince`, `usageview.Render`, `stdoutWidth`, `modelclient.IsCode`.
- Produces: `func usageCmd(a *app) *cobra.Command` with the same flags, help, JSON help and exit rules as Task 9 (stderr prefix `wt:`). An old server prints `wt: this model server predates usage — update wt-model and restart wt-model serve` and exits 1 with nothing on stdout. A server that cannot be opened prints the `openModels` error as is (it already carries its own tail) and exits 1.

- [ ] **Step 1: Write failing tests**: `TestUsagePrintsLikeTheHost` (the fake server returns the document in `docs/contracts/usage-report.sample.json`, not the `usage` member of `model-api.sample.json`; stdout of `wt usage --json` is byte-identical to that file, which proves host and client agree); `TestUsageTextMatchesTheHost` (the same report renders to identical stdout from `wt usage` and `wt-model usage` at width 0); `TestUsageEmptyWindowExitsZero`; `TestUsageTextShowsSlotAliasesFirst`; `TestUsageOldServerSaysSo` (404 `not_found`); `TestUsageUnavailableExits1WithChains`; `TestUsageBadSinceNeverCallsTheServer`; `TestUsageHostileGroupIsEscaped`; `TestUsageNoServerConfiguredExits1`. Update `TestNoWtCommandIsHidden`-style lists only if they enumerate names (`usage` is visible); raise `sessionRunnableFloor` in `error_line_test.go` by 1.
- [ ] **Step 2: Run** `cd wt && go test ./cmd/wt-session -count=1` — FAIL. **Step 3: Implement.** **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat(wt): wt usage`.

### Task 11: Docs, indexes and the PR 1 gate

**Files:**
- Create: `wt/docs/wt-usage.md` (reference page: flags, exit codes, JSON, the `*` rule, what `(no model group)` means, old-server behaviour, the install-both-machines note)
- Modify: `wt/docs/wt-model-server.md` (endpoint row after the `spend` row at `:789`, commands table `:33-43`), `docs/guides/07-usage-and-spend.md` (new first section "Usage by alias and served model" with a dated illustrative example; keep the `wt stats` text until PR 2), `wt/docs/internals/testing.md` (verification block gains `wt usage --since 6h` and `wt-model usage --json`), `wt/docs/internals/packages.md` (two new packages, `usagereport` and `usageview`, and the new `cli/since.go`, `spend.QueryServed`, `provider.RouteModel` and the two commands), `wt/CLAUDE.md` (line 318's wire rule mentions the new fixture member; package list), root `CLAUDE.md` Commands (one `wt usage` / `wt-model usage` line), `wt/CHANGELOG.md`
- Check: `make check-links`

- [ ] **Step 1:** write the docs from the shipped behaviour (read the final `--help` of both commands; copy exit codes verbatim); `wt/docs/wt-usage.md` says plainly that, unlike `wt stats`, `wt usage` needs a configured model server and exits 1 without one.
- [ ] **Step 2: Run** `make check-links` — PASS.
- [ ] **Step 3: Gate.** `make pre-pr` with `run_in_background`; read `GATE_EXIT` from the log. Fix and rerun until 0.
- [ ] **Step 4: Live check on this machine** after `make install` and a `wt-model serve` restart: `wt-model usage --since 24h` and `wt usage --since 6h`; confirm the four slot aliases come first and a fallback target appears. Record the result in the PR body.
- [ ] **Step 5: Commit** `docs(wt): wt usage reference, endpoint row and guide section`; push the branch and open PR 1 (`Refs` only).

---

## PR 2: retire `wt stats`

Branch: a new worktree (`wt -W retire-wt-stats`) stacked on PR 1's branch; retarget to `main` once PR 1 merges (stacked-PR squash-merge playbook: `-X ours` plus a loss check, gate before push). The launch log (`usage.jsonl`), `survey.jsonl` writers and the survey prompt stay.

### Task 12: Move what `wt stats` happens to host

**Files:**
- Modify: `wt/cmd/wt-session/stats_usage.go` (remove `stdoutWidth` from here), create `wt/cmd/wt-session/term.go` (`var stdoutWidth = cli.StdoutWidth`, used by `model_list_server.go` and `usage.go`; `testmain_test.go:72` keeps overriding it)
- Create: `wt/cmd/wt-session/price_notice_test.go` (move `TestPriceNoticeFromCatalog`, `TestPriceNoticeUsesServerClock`, `TestRemoteLaunchPrintsThePriceNoticeAfterTheSummary` and their helpers `statsRig`, `remotePriceNote` out of `stats_remote_test.go`; rename `statsRig` to `launchRig`)
- Check helpers `boolPtr`/`intPtr` (`stats_test.go:28-29`): keep any a surviving test uses, in a surviving file

- [ ] **Step 1:** move, build, and run `cd wt && go test ./cmd/wt-session -count=1` — PASS (pure move; no behaviour change). **Step 2: Commit** `refactor(wt): move shared helpers out of the stats files`.

### Task 13: Replace `wt stats` with a retired stub and delete its code

**Files:**
- Delete: `wt/cmd/wt-session/stats.go`, `stats_json.go`, `stats_usage.go`, `stats_usage_table.go` and the six `stats*_test.go` files
- Modify: `wt/cmd/wt-session/commands.go` (add `removedStatsCmd()` beside `removedRotateCmd`), `main.go:655` (`statsCmd(a)` → `removedStatsCmd()`)
- Modify tests: `main_test.go:1062` (drop `"stats"`), `error_line_test.go` (`sessionRunnableFloor` −1 from the Task 10 value), `boundary_test.go:148,158-164,177-178` (remove the `stats.go:spendFromServer:.hostConfig` allowlist entry; "four exceptions" → "three"), `flip_test.go` (delete only the `stats` case at `:244-247` and `TestStatsFamilyNoNoteWithoutARegistry` at `:437-457`; keep the table and its comment minus the word `stats`), `mode_gate_test.go` (delete only the `stats` row at `:347` and the word in the comment; keep `TestSoftOneShotCommandsNeverOpenTheEditor` and its `profile slots` rows), `native_test.go` (**keep** `TestStoredNativeIgnoresAStrayInlineToken`, the only test of the stray-token note; delete only its tail from `a, err := newApp()` through the `runStats`/`spendNotConfigured` assertion and the `wt stats reads not_configured` clause of its comment), `load_error_hint_test.go` (delete the whole file: everything in it served the one stats test), `testmain_test.go:69`, `text_lint_test.go:63` (delete the stats rows), `app.go:243` (comment)
- Create: `wt/cmd/wt-session/stats_removed_test.go`

**Interfaces:**
- Produces: `func removedStatsCmd() *cobra.Command` — `Use: "stats"`, `Hidden: true`, `DisableFlagParsing: true`, `SilenceUsage: true`, `Args: cobra.ArbitraryArgs`, annotation `removedCmdAnnotation: "2026-11-28 (wt stats retired; use wt usage)"` as a date constant (style guide C5). It returns `exitcode.New(1, errors.New("stats was removed: run 'wt usage' for LiteLLM usage by alias and served model; nothing was changed"), false)`.

- [ ] **Step 1: Write the failing test** `TestWtStatsIsARetiredStub` (model it on `moved_test.go:255-290`): `wt stats --window 7d --json --model x --agent y --family z` exits 1 with exactly that one `wt:` line, nothing on stdout, no config home written; the command is hidden and annotated; `wt --help` does not list it.
- [ ] **Step 2: Run** `go test ./cmd/wt-session -run 'TestWtStatsIsARetiredStub' -count=1` — FAIL.
- [ ] **Step 3:** add the stub, delete the files, update the listed tests, then `go build ./... && go vet ./...` and fix every dangling symbol (`registryFamilies`, `registryNote`, spend status constants, `spendFromServer`, `collectUsage*`). `noRegistry` and `hostConfig` stay.
- [ ] **Step 4: Run** `go test ./cmd/wt-session ./internal/depcheck -count=1` — PASS. **Step 5: Commit** `feat(wt): retire wt stats (use wt usage)`.

### Task 14: Delete the library code only `wt stats` used

**Files:**
- Modify: `wt/internal/usage/usage.go` (delete `AllCounts`; **port** `TestAllCountsScopesToOneAgent`, `TestAllCountsSkipsALineWithNoModelID`, `TestAllCountsAgentFilterAndFutureDatedLines` and `TestAllCountsWindowIsOpenAtItsStartAndClosedAtItsEnd` to call `AllActivity` (its first return is the counts) instead of deleting them, because they are the only tests of the window, future-dated and empty-id rules `AllActivity` shares through `scan`; reword the doc comments at `:41,104,189,192,206,230,235` to state the rules directly; keep `Counts*`, `RecordLaunch`, `LastPicked`)
- Modify: `wt/internal/survey/stats.go` (delete `ComboRow`, `AllAgentModelStats`, and their tests; keep `ModelStats`, `AgentModelStats`, `Window*`, `Events`)
- Modify: `wt/internal/modelclient/client.go` (delete `Spend`) and its tests, removing only the `Spend` entries and assertions: rename `TestCandidateAndSpendQueries` to `TestCandidateQueries` and drop its spend handler and assertion; in `TestEveryDecodedStringIsCleaned` drop `sp`, `err6`, `gotSp`, its serve line and its `walkStrings` call; in `TestEveryCallSendsTheBearerToken` drop the `c.Spend` call and the `/control/v1/spend` case; drop the `serve("/control/v1/spend","spend")` line from the fixture mux. **Keep** the `spend` member of `model-api.sample.json` and of `TestFixtureMatchesTypes` (the server still answers it); `wt/cmd/wt-session/models_test.go` (`fakeModelServer.Spend*` fields and the `/control/v1/spend` case)
- Modify every Go comment that names `wt stats` (find them with `git grep -n 'wt stats' -- '*.go'`): reword each to name `wt usage` or the surviving caller (the model server's `GET /control/v1/spend`), or drop the clause. Known sites: `internal/spend/spend.go:45,52,91`, `spend_test.go:200,259`, `internal/survey/prompt.go:35`, `internal/survey/stats.go:116`, `internal/cli/plaintable.go:1`, `internal/modelserver/deps.go:66` (also fix its `[start, end)` to `(start, end]`)

- [ ] **Step 1:** delete, then `cd wt && go build ./... && go vet ./...` — expect no dangling references. **Step 2: Run** `go test ./... -count=1` (no `-race` needed here) — PASS. **Step 3: Confirm** `GET /control/v1/spend`, `spend.Query` and `modelapi.SpendReport` are untouched: `go test ./internal/modelserver ./internal/spend -count=1` — PASS. **Step 4: Commit** `refactor(wt): drop library code only wt stats used`.

### Task 15: Docs for PR 2 and the PR 2 gate

**Files:**
- Delete: `wt/docs/wt-stats.md`
- Rewrite: `docs/guides/07-usage-and-spend.md` around `wt usage` (drop the survey table, the `usage.jsonl` launch-count section and the "What modelman had" section; the `usage.jsonl` description moves to guide 06 where its writers live)
- Edit: `docs/guides/00-config-map.md:29,33,145,230-234` (`usage.jsonl` consumers become the picker and `wt profile slots usage`; `survey.jsonl` has no reader; the spend-database line names `wt usage`), `docs/guides/06-wt-agents-and-models.md`, `08-maintenance-and-troubleshooting.md:492-493`, `13-deployment-use-cases.md:58`, `wt/CLAUDE.md:63,169,205,242,341`, root `CLAUDE.md` (the usage.jsonl mention), `wt/README.md`, `wt/docs/wt-session.md`, `wt/docs/wt-agents/slot-profiles.md`, `wt/docs/wt-agents/README.md`, `wt/docs/wt-cloud-sync.md`, `wt/docs/style-guide.md`, `wt/docs/configuration.md:116`, `wt/docs/internals/config-and-registry.md:21`, `wt/docs/wt-model-server.md:789` (the `spend` row's consumer text: no `wt` client calls it after PR 2; the row stays), `wt/CLAUDE.md:113`, root `README.md:29`, `wt/docs/internals/{launch-flow,packages,testing,local-models,litellm-routes,tui}.md`, `litellm-session-logs/CLAUDE.md:124`, root `CLAUDE.md`'s Quick test example (`-run TestStats` → `-run TestUsage`), `wt/CHANGELOG.md` (new entry: "wt stats retired; use wt usage")
- Leave alone: `docs/archive/`, `docs/superpowers/{plans,specs,modelman}/`, `wt/docs/superpowers/` (dated records), old CHANGELOG entries

- [ ] **Step 1:** edit; then `grep -rn "wt stats" --include='*.md' --include='*.go' .` outside the leave-alone paths returns only the stub, its test, the CHANGELOG entry, the retired-notice wording and the leave-alone paths above (`git grep -n 'wt stats'` makes the check precise).
- [ ] **Step 2: Run** `make check-links` — PASS.
- [ ] **Step 3: Gate.** `make pre-pr` in the background; `GATE_EXIT` 0 from the log.
- [ ] **Step 4: Commit** `docs(wt): wt stats is retired; guide 07 is about wt usage`; push; open PR 2 stacked on PR 1 (`Refs` only).
