# Identity Catalog (Stage 1) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give wt-model an identity catalog that maps every registry row `(provider_id, model_name)` to a canonical `identity_name` and `identity_family`, readable with `wt-model identity …` and visible in `wt-model model list --json`.

**Architecture:** A new admin-side package `wt/internal/identity` holds the catalog types, strict parsing and validation, a shipped catalog (`go:embed`, mirrored byte for byte in `docs/contracts/`), a user overlay in the wt-model home, an overlay writer and a token-based suggester. `cmd/wt-model/identity.go` adds four commands over a `host` seam, and `model list --json` gains two keys. Nothing reads the catalog for scores yet; modeltiers is untouched.

**Tech Stack:** Go 1.26 (module `wt/`), `github.com/BurntSushi/toml`, cobra; Python only for fixtures checks (`make -C modeltiers test`).

**Spec:** `docs/superpowers/specs/2026-11-29-scoring-file-and-identity-catalog-design.md` (stage 1, §1 and §2). Stages 2 (host context windows) and 3 (the scoring-file cutover) get their own plans after this one merges.

## Global Constraints

- Keys are always spelled `identity_name` and `identity_family` (never bare `family`/`name`: the registry's free-form `family` keeps its meaning). Noun everywhere: **identity**.
- Both match `^[a-z0-9][a-z0-9.-]*$`. Catalog and overlay files carry `schema = 1`; the shipped file also a non-empty `version`.
- A valid entry has a non-empty `evidence` containing a `YYYY-MM-DD` date and `checked_on = "YYYY-MM-DD"` (a quoted string, not a TOML date). `identity_name`, `models_dev_key` and each `(provider_id, model_name)` pair are unique across the whole catalog; a row's `build` is optional printable text of at most 40 characters.
- Matching is exact: no case folding, no trimming, no normalization (normalization only feeds `identity suggest`, which applies nothing).
- **No registry key and no registry table is added.** The overlay is `<config.ModelHome()>/identity.toml`; with no config home there is no overlay and the shipped catalog still works.
- The catalog never fails a caller: a bad overlay, a bad overlay entry or a missing home is a note, not an error. A catalog miss is "unmatched", never fatal; `wt-model model add` is untouched.
- `internal/identity` is admin-side: add it to `adminBanned` in `wt/internal/depcheck/depcheck_test.go` in the task that creates it. `cmd/wt-session` and the session libraries must not import it.
- Seams are per-call values on `host` (`seams.go`), never package vars. Every `Test*` has a top-level `//` comment saying what it tests and why.
- Docs: write `/Users/user_name` for home paths; guides never embed live model state (show the command instead); a PR body says `Refs #N`, never a closing keyword.
- Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`. The gate is `make pre-pr` (CI is off), run with `run_in_background`; never push on red.

## Review Focus

Inputs and conditions the spec implies but no happy-path test would hit:

1. A registry row whose `model_name` contains slashes (`anthropic/claude-sonnet-5.5` under `openrouter`) and one differing from a catalog row only by case or a trailing space: `identity resolve` splits on the **first** `/` only, and the case/space variant is unmatched, not a crash (Tasks 1, 5).
2. An overlay that is unreadable, not TOML, has the wrong `schema`, or holds one bad entry among good ones: the shipped catalog and the good entries still load, with one note per problem (Task 3).
3. Two entries claiming one row, one `identity_name` or one `models_dev_key`, in the shipped data or the overlay: the first stays, the second is dropped with a problem; in the shipped data that is a test failure (Tasks 1, 3, 7).
4. `identity add` run twice, or for a pair another identity owns: idempotent (no second row, no second backup) and a refusal naming the owner (Task 4).
5. No config home (`HOME` and `XDG_CONFIG_HOME` unset): overlay path is empty, `identity list` and `model list --json` still work, `identity add` refuses with one line (Tasks 3, 4, 5).

## File Structure

| File | Responsibility |
|---|---|
| `wt/internal/identity/catalog.go` | `Row`, `Entry`, `Catalog`, `Problem`; `Resolve`, `ByName`, `Entries` |
| `wt/internal/identity/parse.go` | `ParseShipped`, `ParseOverlay`, validation, `Merge` |
| `wt/internal/identity/tokens.go` | `Tokens`, `Suggestion`, `Suggest` (port of `modeltiers/src/modeltiers/tokens.py`) |
| `wt/internal/identity/load.go` | embedded data, `Loaded`, `Load`, `DefaultOverlayPath`, `NoIdentity` |
| `wt/internal/identity/overlay.go` | `AddInput`, `AddResult`, `AddRow` (locked, backed-up overlay write) |
| `wt/internal/identity/data/identity.toml` | the shipped catalog (mirror: `docs/contracts/identity-catalog.toml`) |
| `wt/internal/config/gatewaywrite.go` | export `BackupHomeFile`, used by `backupHomeConfig` and `AddRow` |
| `wt/cmd/wt-model/identity.go` | `identity list|resolve|add|suggest`, `identityListJSON` |
| `wt/cmd/wt-model/{seams,model_list}.go` | host seam `identityLoad`; `identity_*` keys on `modelListRow` |
| `docs/contracts/{identity-list.sample.json,identity-catalog.toml,model-list.sample.json}` | fixtures |

---

### Task 1: Catalog types, parsing and validation

**Files:**
- Create: `wt/internal/identity/catalog.go`, `wt/internal/identity/parse.go`, `wt/internal/identity/parse_test.go`
- Modify: `wt/internal/depcheck/depcheck_test.go` (add `"internal/identity"` to `adminBanned`)

**Interfaces:**
- Produces:
  ```go
  const Schema = 1
  type Row struct { ProviderID string `toml:"provider_id"`; ModelName string `toml:"model_name"`; Build string `toml:"build,omitempty"` }
  type Entry struct {
      Name string `toml:"identity_name"`; Family string `toml:"identity_family"`
      Vendor string `toml:"vendor,omitempty"`; ModelsDevKey string `toml:"models_dev_key,omitempty"`
      Supersedes []string `toml:"supersedes,omitempty"`; CheckedOn string `toml:"checked_on"`
      Evidence string `toml:"evidence"`; Rows []Row `toml:"rows,omitempty"`
      Source string `toml:"-"` // "shipped", "overlay" or "shipped+overlay"; set by the parsers and Merge
  }
  type Problem struct { Entry string; Msg string } // Entry is the identity_name, "" for the file
  type Catalog struct { Version string /* unexported indexes */ }
  func (c *Catalog) Entries() []Entry                         // file order
  func (c *Catalog) Resolve(providerID, modelName string) (Entry, bool) // exact row match
  func (c *Catalog) ByName(name string) (Entry, bool)         // a name in some entry's Supersedes finds that entry
  func ParseShipped(data []byte) (Catalog, []Problem, error)  // error: not TOML, schema != 1, empty version
  func ParseOverlay(data []byte) (Catalog, []Problem, error)  // same, version optional
  ```
- Consumes: nothing.

- [ ] **Step 1: Write the failing tests in `parse_test.go`**

  - `TestParseAcceptsAValidCatalog`: a one-entry TOML (`identity_name = "qwen3.8-27b"`, `identity_family = "qwen3.8"`, `models_dev_key = "alibaba/qwen3.8-27b"`, `checked_on = "2026-11-29"`, `evidence = "ollama tag shares the base; read 2026-11-29"`, a row `omlx`/`Qwen3.8-27B-8bit` with `build = "8bit"`). Assert `Resolve("omlx","Qwen3.8-27B-8bit")` returns that entry, `ByName("qwen3.8-27b").Rows[0].Build == "8bit"`, no problems, `Version` set.
  - `TestParseDropsEachInvalidEntryWithOneProblem`: table of otherwise-valid entries each broken one way — uppercase name, empty family, empty evidence, evidence with no date, `checked_on = "29/11/2026"`, `build` with a control character, a row with an empty `provider_id`. Each yields `len(problems) == 1`, `problems[0].Entry` the entry's name, and `ByName` not finding it.
  - `TestParseKeepsTheFirstOfAClaimedName`: duplicate `identity_name`; duplicate `models_dev_key`; one `(provider_id, model_name)` pair under two entries; a `supersedes` that equals another entry's name — second entry dropped, first resolvable, one problem each.
  - `TestParseRefusesTheFile`: invalid TOML, `schema = 2`, missing `schema` → error; `ParseShipped` with no `version` → error; `ParseOverlay` with no `version` → no error.
  - `TestResolveIsExact`: `Resolve("OMLX", …)`, `Resolve("omlx", "Qwen3.8-27B-8bit ")` and `Resolve("omlx", "qwen3.8-27b-8bit")` all report no match.
  - `TestByNameFollowsSupersedes`: entry `glm-5.3` with `supersedes = ["zai-glm-5.3"]`; `ByName("zai-glm-5.3")` returns it.

- [ ] **Step 2: Run to verify failure**

  Run: `cd wt && go test ./internal/identity -run 'TestParse|TestResolve|TestByName'`
  Expected: FAIL (package does not compile: `undefined: ParseShipped`).

- [ ] **Step 3: Implement `catalog.go` and `parse.go`**

  Decode with `toml.Decode` into a private `file{ Schema int; Version string; Identity []Entry `toml:"identity"` }` (rows are `[[identity.rows]]`, a nested array of tables). Validate each entry in file order against the Global Constraints; an invalid entry becomes a `Problem` and is skipped, a later entry that collides with an earlier kept one is skipped with a problem. Build three maps (name, row pair, superseded name) for `Resolve`/`ByName`. `Source` is `"shipped"` from `ParseShipped` and `"overlay"` from `ParseOverlay`.

- [ ] **Step 4: Classify the package**

  Add `"internal/identity"` to `adminBanned` in `depcheck_test.go`. Run: `go test ./internal/identity ./internal/depcheck`. Expected: PASS.

- [ ] **Step 5: Commit** — `git add wt/internal/identity wt/internal/depcheck && git commit -m "feat(wt): identity catalog types, parsing and validation (stage 1)"`

---

### Task 2: Token normalization and the suggester

**Files:**
- Create: `wt/internal/identity/tokens.go`, `wt/internal/identity/tokens_test.go`

**Interfaces:**
- Consumes: `Catalog`, `Row` (Task 1).
- Produces:
  ```go
  func Tokens(name string) []string // port of modeltiers tokens.py: lower-case; drop through the first "/"; split on space - _ / : ( ); drop {cloud free batch latest it mlx 4bit 6bit 8bit nvfp4 fp4 fp8 fp16 bf16}; split a piece between a letter and a digit and at a "." between digits
  type Suggestion struct { ProviderID, ModelName, IdentityName string }
  func Suggest(c *Catalog, rows []Row) []Suggestion // a row gets a suggestion only when exactly one catalog identity_name has the same Tokens; applies nothing
  ```

- [ ] **Step 1: Write the failing tests**

  - `TestTokensMatchTheModeltiersFunction`: a table copied from `modeltiers/tests/test_tokens.py` (same inputs, same expected sequences), including `"Qwen3.8-27B-4bit"`, `"qwen3.8:27b-mlx"`, `"alibaba/qwen3.8-27b"` → `[qwen 3 8 27b]`; `"a/b/c"` → `[b c]`; `"DeepSeek V4 Pro (0813)"` → `[deepseek v 4 pro 0813]`; `"lfm-2.5-2.6b"` → `[lfm 2 5 2 6b]`; `""`, `"vendor/"`, `"mlx-4bit:latest"` → empty.
  - `TestSuggestProposesOnlyAUniqueTokenMatch`: catalog with `qwen3.8-27b`; rows `("omlx","mlx-community/Qwen3.8-27B-4bit")` → suggestion with that name; `("ollama","gemma4:cloud")` → none; two catalog names with equal tokens cannot both exist, so also assert a row matching nothing yields no suggestion.

- [ ] **Step 2: Run to verify failure** — `go test ./internal/identity -run 'TestTokens|TestSuggest'`; expected FAIL (undefined `Tokens`).

- [ ] **Step 3: Implement `Tokens` and `Suggest`** in `tokens.go` (regexp for separators and the inner split; index the catalog's names by `strings.Join(Tokens(name), "\x00")` once per call).

- [ ] **Step 4: Run to verify pass** — same command; expected PASS.

- [ ] **Step 5: Commit** — `git commit -m "feat(wt): identity token normalization and suggester"`

---

### Task 3: Shipped data, overlay loading and merge

**Files:**
- Create: `wt/internal/identity/load.go`, `wt/internal/identity/load_test.go`, `wt/internal/identity/data/identity.toml` (empty catalog: `schema = 1`, `version = "2026-11-29.0"`), `docs/contracts/identity-catalog.toml` (byte-identical copy)
- Modify: `wt/internal/identity/parse.go` (add `Merge`)

**Interfaces:**
- Consumes: `ParseShipped`, `ParseOverlay`, `Catalog` (Task 1); `config.ModelHome()` (exists, `internal/config/proxyhome.go`).
- Produces:
  ```go
  func Merge(shipped, overlay Catalog) (Catalog, []Problem) // rows are unioned by identity_name; shipped metadata wins; a new overlay name is added with Source "overlay"; an entry extended by the overlay has Source "shipped+overlay"
  type Loaded struct { Catalog Catalog; OverlayPath string; Notes []string }
  func Load(overlayPath string) Loaded        // embedded shipped data + the overlay file at overlayPath ("" = none); never fails
  func DefaultOverlayPath() string            // filepath.Join(config.ModelHome(), "identity.toml"), "" without a home
  func NoIdentity(providerID, modelName string) bool // rows that never have an identity: model_name "native", provider "claude" with model_name "opusplan" (confirm that spelling against `wt-model model list --json` when implementing)
  ```
  An unexported `loadFrom(shipped []byte, overlayPath string) Loaded` is what tests call.

- [ ] **Step 1: Write the failing tests in `load_test.go`**

  - `TestLoadUnionsOverlayRowsOntoAShippedEntry`: shipped has `qwen3.8-27b`; overlay holds the same name with one extra row → `Resolve` finds the new row, the entry's `Source == "shipped+overlay"`, the family and evidence are the shipped ones, no notes.
  - `TestLoadAddsAnOverlayOnlyIdentity`: new name → `Source == "overlay"`.
  - `TestLoadKeepsShippedWhenTheOverlayDisagrees`: overlay entry with the same name but another family → note naming both, shipped family kept; overlay row already owned by another shipped identity → row dropped with a note.
  - `TestLoadSurvivesABrokenOverlay`: unreadable path (a directory), invalid TOML, `schema = 2`, and a file with one bad entry among two good → shipped catalog intact, exactly one note per problem, the good entries kept. A missing file and an empty `overlayPath` give no note.
  - `TestEmbeddedCatalogParsesWithoutProblems`: `Load("")` has no notes and `Catalog.Version != ""`.
  - `TestContractMirrorEqualsTheEmbeddedData`: `os.ReadFile("../../../docs/contracts/identity-catalog.toml")` equals the embedded bytes (the `process-providers.toml` pattern).
  - `TestNoIdentityRows`: `("claude","native")`, `("agy","native")` and the opusplan row are true; `("omlx","Qwen3.8-27B-8bit")` false.

- [ ] **Step 2: Run to verify failure** — `go test ./internal/identity -run 'TestLoad|TestEmbedded|TestContract|TestNoIdentity'`; expected FAIL (undefined `Load`).

- [ ] **Step 3: Implement** `Merge`, `Load` (`//go:embed data/identity.toml`; any problem or error in either source becomes a `Notes` line prefixed `identity:`; the overlay is read with `os.ReadFile`, a not-exist error is silent), `DefaultOverlayPath`, `NoIdentity`; create both data files.

- [ ] **Step 4: Run to verify pass** — `go test ./internal/identity`; expected PASS.

- [ ] **Step 5: Commit** — `git commit -m "feat(wt): shipped identity catalog, overlay loading and merge"`

---

### Task 4: The overlay writer

**Files:**
- Create: `wt/internal/identity/overlay.go`, `wt/internal/identity/overlay_test.go`
- Modify: `wt/internal/config/gatewaywrite.go` (export the backup helper), its test file (one assertion)

**Interfaces:**
- Consumes: `Loaded`, `Catalog`, `ParseOverlay` (Tasks 1, 3); `config.WithFileLock`, `config.WriteFileAtomic` (exist).
- Produces:
  ```go
  // in package config: the dated copy backupHomeConfig made, generalised to any file under the wt-model home.
  func BackupHomeFile(src string, now time.Time) (string, error) // <ModelHome>/backups/<base(src)>.bak-<yyyymmdd-hhmmss>[-N], dir 0700, file 0600
  type AddInput struct { Name, Family, Evidence string; Row Row; Now time.Time }
  type AddResult struct { Path, Backup string; Changed, Created bool } // Created: a new identity, not just a new row
  func AddRow(overlayPath string, current *Catalog, in AddInput) (AddResult, error)
  ```
  `backupHomeConfig(src, now)` becomes a call to `BackupHomeFile`; its file-name behavior (`config.toml.bak-…`) must not change.

- [ ] **Step 1: Write the failing tests**

  - config: `TestBackupHomeFileKeepsTheConfigName` — backing up `<home>/config.toml` still yields `…/backups/config.toml.bak-<stamp>`, and a second backup in the same second gets `-2`. (Extend the existing gateway-write backup test rather than duplicating it.)
  - `TestAddRowCreatesAnOverlayIdentity`: empty overlay path under `t.TempDir()`, `Name: "clef"`, no family → written file parses with `ParseOverlay`, family `"clef"`, `checked_on` is `Now`'s date, evidence ends with `(added 2026-11-29)`, `Created && Changed`, `Backup == ""` (nothing existed).
  - `TestAddRowExtendsAnIdentityTheCatalogKnows`: `current` holds shipped `qwen3.8-27b`; adding a row under that name copies the shipped family into the overlay entry; passing a different `Family` is an error.
  - `TestAddRowIsIdempotentAndBacksUpOnChange`: the same input twice → the second returns `Changed == false`, no new backup; a different row afterward backs up the previous file (backup exists, 0600).
  - `TestAddRowRefusesAPairAnotherIdentityOwns`: error text contains `already belongs to identity "qwen3.8-27b"`; file unchanged.
  - `TestAddRowRefusesWithoutAHomeOrEvidence`: empty `overlayPath` → error mentioning no config home; empty `Evidence` or a name that fails the name rule → error; nothing written.

- [ ] **Step 2: Run to verify failure** — `go test ./internal/identity ./internal/config -run 'TestAddRow|TestBackupHome'`; expected FAIL.

- [ ] **Step 3: Implement** — export `BackupHomeFile` (move the body of `backupHomeConfig`, naming by `filepath.Base(src)`); `AddRow` takes `config.WithFileLock(overlayPath+".lock", …)`, re-reads and re-parses the overlay under the lock, re-checks the pair against `current` merged with that fresh overlay, appends the row (or a new entry), backs up the existing file with `config.BackupHomeFile`, and writes `schema = 1` plus a hand-edit header comment and the `toml.NewEncoder` output with `config.WriteFileAtomic(path, data, 0o644)`. Re-parse the bytes about to be written and refuse to write if they do not validate.

- [ ] **Step 4: Run to verify pass** — `go test ./internal/identity ./internal/config`; expected PASS.

- [ ] **Step 5: Commit** — `git commit -m "feat(wt): identity overlay writer and a general home backup helper"`

---

### Task 5: The `wt-model identity` commands

**Files:**
- Create: `wt/cmd/wt-model/identity.go`, `wt/cmd/wt-model/identity_test.go`, `wt/cmd/wt-model/identity_list_contract_test.go`, `docs/contracts/identity-list.sample.json`
- Modify: `wt/cmd/wt-model/seams.go` (field `identityLoad func() identity.Loaded`; `newHost` sets `func() identity.Loaded { return identity.Load(identity.DefaultOverlayPath()) }`), `wt/cmd/wt-model/helpers_test.go` (`testHost` sets it to `func() identity.Loaded { return identity.Loaded{} }`), `wt/cmd/wt-model/main.go` (register `identityCmd(h)`), `wt/cmd/wt-model/help_test.go` (`wtModelCommandFloor`: raise to the count the walk reports after this task; the failure message prints it)

**Interfaces:**
- Consumes: `identity.Load/Loaded/Catalog/AddRow/Suggest/NoIdentity` (Tasks 1–4); `modeladmin.Rows`, `h.hostConfig`, `h.probeInventory`; `exitcode.New`, `writeIndentedJSON` (as `usage.go` uses them).
- Produces: commands `identity list [--json]`, `identity resolve <provider_id>/<model_name> [--json]`, `identity add <provider_id>/<model_name> --name N [--family F] --evidence TEXT [--dry-run]`, `identity suggest [--json]`; and
  ```go
  type identityListJSON struct {
      Schema int `json:"schema"`; CatalogVersion string `json:"catalog_version"`; Overlay string `json:"overlay"`
      Identities []identityJSON `json:"identities"`; Notes []string `json:"notes"`
  }
  type identityJSON struct {
      IdentityName string `json:"identity_name"`; IdentityFamily string `json:"identity_family"`
      Vendor string `json:"vendor"`; ModelsDevKey string `json:"models_dev_key"`; Supersedes []string `json:"supersedes"`
      CheckedOn string `json:"checked_on"`; Evidence string `json:"evidence"`; Source string `json:"source"`
      Rows []identityRowJSON `json:"rows"`
  }
  type identityRowJSON struct { ProviderID string `json:"provider_id"`; ModelName string `json:"model_name"`; Build string `json:"build"` }
  ```
  All keys are always written (empty string or empty array when absent); `Overlay` is `""` without a home.

- [ ] **Step 1: Write the failing tests** (use `execWTModel(t, h, args...)` and a `testHost()` whose `identityLoad` returns a catalog parsed from a small TOML with `qwen3.8-27b`)

  - `TestIdentityListPrintsOneLinePerIdentity`: table output has NAME, FAMILY, ROWS and SOURCE columns; `--json` unmarshals into `identityListJSON` with `Schema == 1`.
  - `TestIdentityListJSONMatchesFixture` (contract test, like `alias_list_contract_test.go`): the output for a fixed two-identity catalog equals `docs/contracts/identity-list.sample.json` byte for byte (two-space indent); also `checkJSONShape` over `reflect.TypeFor[identityListJSON]()` for the fixture. The fixture shows one shipped and one `shipped+overlay` identity, a `build`, a `supersedes` and a note.
  - `TestIdentityResolveSplitsOnTheFirstSlash`: `openrouter/anthropic/claude-sonnet-5.5` resolves provider `openrouter`, model `anthropic/claude-sonnet-5.5`; a hit prints `qwen3.8-27b  qwen3.8` and exits 0; a miss exits 1 with one `wt-model:` line; `--json` prints `matched` true/false and the key pair on both.
  - `TestIdentityAddWritesTheOverlay`: with `identityLoad` reading a real overlay path under `t.TempDir()` (set the host seam to `identity.Load(path)`), `add omlx/Qwen3.8-27B-8bit --name qwen3.8-27b --evidence "…"` prints the path and a one-line summary; `--dry-run` writes nothing; no `--evidence` is a usage error; a pair another identity owns exits 1.
  - `TestIdentitySuggestListsUnmatchedRowsWithAProposal`: registry with two rows (one matching by tokens, one not) plus a `native` row → output names the first with its proposal, the second as `no proposal`, never the native row; applies nothing (overlay absent afterwards).
  - Run the existing help walk (`TestWtModelHelpNamesNoOldCommand`): new help text must not name `wt identity` (these commands exist only under `wt-model`; no pointer stub is registered under `wt`).

- [ ] **Step 2: Run to verify failure** — `go test ./cmd/wt-model -run 'TestIdentity'`; expected FAIL (`undefined: identityCmd`).

- [ ] **Step 3: Implement `identity.go`** — cobra group `identity` with the four subcommands, each with Short, Long (what it reads and writes, exit codes: 0 done, 1 not found/refused), Example; `list`/`suggest` read through `h.identityLoad()` and print `Loaded.Notes` on stderr; `suggest` takes rows from `modeladmin.Rows(cfg, h.probeInventory(cfg))`, skips `identity.NoIdentity` rows and rows that `Resolve`; text through `cli.RenderPlainTable` as `model_list.go` does; `add` calls `identity.AddRow(loaded.OverlayPath, &loaded.Catalog, …)`. Register in `rootCmdOver`.

- [ ] **Step 4: Run to verify pass** — `go test ./cmd/wt-model`; expected PASS (the whole package: the tree walks and `TestEveryRunnableCommandSilencesUsage` cover the new commands).

- [ ] **Step 5: Commit** — `git commit -m "feat(wt-model): identity list, resolve, add and suggest"`

---

### Task 6: Identity keys in `model list --json`

**Files:**
- Modify: `wt/cmd/wt-model/model_list.go`, `wt/cmd/wt-model/model_list_contract_test.go` (new assertions), `docs/contracts/model-list.sample.json`, `wt/cmd/wt-model/model_list_test.go`
- Test fixtures read by Python: `modeltiers/tests/conftest.py` reads `model-list.sample.json` (no code change; run its suite)

**Interfaces:**
- Consumes: `identity.Loaded`, `Catalog.Resolve`, `identity.NoIdentity` (Tasks 1, 3); `h.identityLoad` (Task 5).
- Produces: `modelListRow` gains `IdentityName string \`json:"identity_name"\`` and `IdentityFamily string \`json:"identity_family"\`` (always written, `""` when unmatched); `runModelList` keeps its signature and calls a new `runModelListWith(out, errOut io.Writer, probe …, cfg *config.Config, asJSON bool, width int, ids func(providerID, modelName string) (name, family string))` (nil `ids` = no catalog); the command passes `h.identityLoad`-backed lookup. After the text table, one stderr line `N models have no identity (wt-model identity suggest lists them)` when `N > 0` over rows that are not `NoIdentity`.

- [ ] **Step 1: Write the failing tests**

  - `TestModelListJSONCarriesIdentityKeys`: a catalog resolving one of two registry rows → that row has `identity_name == "qwen3.8-27b"` and `identity_family == "qwen3.8"`, the other `""` and `""`; both keys present on every row.
  - `TestModelListNotesRowsWithoutIdentity`: text output's stderr contains `1 model has no identity`; a registry holding only a `native` row prints no such line; `--json` prints no note.
  - The two existing contract tests (`TestModelListFixtureMatchesTheDocumentTypes`, `TestModelListJSONOutputMatchesTheFixture`) fail until the fixture rows carry both keys.

- [ ] **Step 2: Run to verify failure** — `go test ./cmd/wt-model -run 'TestModelList'`; expected FAIL.

- [ ] **Step 3: Implement** the two fields, `runModelListWith`, the unmatched-row note, and update `model-list.sample.json`: add both keys to **every** row (values: a plausible identity for rows that resolve in the shipped seed, `""` for `claude/native` and unmatched ones); keep the document otherwise identical. Update the `modelListCmd` Long text with one sentence on the two keys.

- [ ] **Step 4: Run to verify pass**

  Run: `go test ./cmd/wt-model` and `make -C modeltiers test`
  Expected: both PASS (modeltiers reads four keys of the same document, so extra keys must not move it).

- [ ] **Step 5: Commit** — `git commit -m "feat(wt-model): identity_name and identity_family in model list --json"`

---

### Task 7: Seed the shipped catalog

**Files:**
- Modify: `wt/internal/identity/data/identity.toml`, `docs/contracts/identity-catalog.toml` (byte-identical)
- Create: `wt/internal/identity/seed_test.go`
- Input (read-only, committed): `docs/superpowers/plans/2026-11-29-identity-seed-draft.toml`; live: `~/.config/local-ai/tiers.toml`, `wt-model model list --json`, `modeltiers/src/modeltiers/data/aliases.toml`

**Interfaces:**
- Consumes: the catalog format (Task 1), `Load`, `Resolve` (Task 3).
- Produces: a shipped catalog with `version = "2026-11-29.1"` and one `[[identity]]` per draft entry (43), each valid under Task 1's rules.

- [ ] **Step 1: Write the failing tests in `seed_test.go`**

  - `TestShippedCatalogHasNoProblems`: `Load("")` returns no notes and at least 40 entries.
  - `TestSeedDraftRowsResolveToTheDraftIdentities`: parse the draft file; every `rows` entry (`"provider/model_name"`, split on the first `/`) resolves, and its `identity_name` equals the draft's unless the pair is listed in a `seedDeviations` map in the test (each deviation carries a one-line reason; the map starts empty and every entry is a reviewed decision).
  - `TestEveryEntryWithAModelsDevKeyHasADatedEvidence`: guards the evidence rule on the seeded data.

- [ ] **Step 2: Run to verify failure** — `go test ./internal/identity -run 'TestShipped|TestSeed|TestEvery'`; expected FAIL (empty catalog).

- [ ] **Step 3: Generate the seed with a throwaway script** (python3 -I in the session scratchpad, **not committed**). For each draft entry write one `[[identity]]`: `identity_name`/`identity_family` from the draft; `models_dev_key` = the draft's `old_canonical` when it looks like a key (`vendor/model`), spelled as modeltiers stores it, else omitted; `vendor` = its prefix; `rows` = the draft's rows ∪ every live `tiers.toml` `[[models]]` pair whose `canonical` equals `old_canonical` (case-insensitive) ∪ registry rows from `wt-model model list --json` whose name token-matches (`Tokens`) the identity name and is not already claimed; `build` filled where the draft note or the row name states it (`4bit`, `8bit`, `nvfp4`, `2.75bpw`, `8bit+mtp`), else omitted; `checked_on = "2026-11-29"`. `evidence`: for a pair modeltiers resolved by an `[[alias]]` entry, that entry's `note` verbatim; by a models.dev host row, `modeltiers resolved this row through the models.dev <host> host row (<key>); read 2026-11-29 from tiers.toml`; by name normalization, `modeltiers resolved this row by name normalization (a unique token-sequence match to <key>) and it is on its review list; read 2026-11-29`; with no score today, `registered row with no score today; identity proposed in docs/superpowers/plans/2026-11-29-identity-seed-draft.toml; read 2026-11-29`. An identity with several methods joins the distinct sentences. Add `supersedes = ["claude-opus-5-5"]`-style entries for the Anthropic hyphen/dot pairs the draft names. Write the file to `wt/internal/identity/data/identity.toml` and `cp` it to `docs/contracts/identity-catalog.toml`.

- [ ] **Step 4: Run to verify pass** — `go test ./internal/identity ./cmd/wt-model`; expected PASS.

- [ ] **Step 5: Run the acceptance check on the live files**

  Build (`go build -o "$D/wt-model" ./cmd/wt-model` into a scratch dir) and run `"$D/wt-model" identity list --json` and `"$D/wt-model" model list --json`; then a throwaway `python3 -I` check that, for every `[[models]]` entry of `~/.config/local-ai/tiers.toml` that has a `canonical`, `model list --json` gives that `(provider_id, model_name)` a non-empty `identity_name` whose catalog `models_dev_key` equals the `canonical` ignoring case.
  Expected: `0 unresolved, 0 mismatched` over every scored row. Any miss is fixed in the seed (not by loosening the check).

- [ ] **Step 6: Commit** — `git commit -m "feat(wt): seed the shipped identity catalog from modeltiers' resolutions"`. The PR body lists every entry whose draft confidence was `guess` for the owner's review.

---

### Task 8: Documentation, naming rules and the gate

**Files:**
- Modify: `wt/docs/wt-model.md` (new `## wt-model identity` section after `## wt-model alias`: the four commands, the overlay path, exit codes, the evidence rule, "unmatched is not an error"), `wt/docs/internals/packages.md` (rows for `internal/identity/` and `cmd/wt-model/identity.go`; extend the `model_list.go` row), `wt/CLAUDE.md` (add `identity` to the Go-module package list and one bullet under "wt-model": admin-side package, overlay path, naming rule, no registry key), `../CLAUDE.md` (a Commands line for `wt-model identity …` and an Architecture mention), `docs/guides/00-config-map.md` (a row for `~/.config/wt-model/identity.toml`, owner `wt-model identity add` or you by hand, consumers `wt-model`; the shipped catalog is code, not config), `docs/guides/03-model-families.md` (a short section: registry `family` vs identity, the commands that reveal state, no live inventory), `wt/docs/style-guide.md` (N4: add `identity_family`, `identity_name`). The design doc's two corrections (quoted `checked_on`, no `wt` pointer stubs) are already made.

- [ ] **Step 1: Write the doc changes** with the command output shown only as clearly labeled illustrative examples; run `grep -rn identity docs wt/docs` for stale wording.

- [ ] **Step 2: Run the doc and fixture gates**

  Run: `make lint` (from the repo root) and `make -C modeltiers test`
  Expected: `ALL LINKS OK`; modeltiers tests PASS (they pin guide 00's example slice word for word and read `model-list.sample.json`).

- [ ] **Step 3: Commit** — `git commit -m "docs: wt-model identity, config map, naming rules"`

- [ ] **Step 4: Run the full gate in the background**

  Run: `make pre-pr` with `run_in_background`, then read its log for the final exit.
  Expected: exit 0. On red, fix and rerun; do not push. A red limited to `internal/modelclient` timing tests is load, not this change (rerun idle).

- [ ] **Step 5: Hand over** — report the gate result and the commits; the owner decides when to push and open the PR (`Refs #N`, no closing keyword).
