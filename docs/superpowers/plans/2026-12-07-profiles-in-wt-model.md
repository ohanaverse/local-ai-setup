# Profiles in wt-model Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The wt-model host owns `profiles.toml` and `slot-profiles.toml`; sessions with a model server fetch them at launch; `wt-model model` edits them in two new tabs.

**Architecture:** Raw TOML text of both files is served at `GET /control/v1/profiles` (own `profiles_version`, no schema bump). Sessions parse it with today's parsers through one seam, cache the last good copy keyed by server URL, and read local files only in native mode or on a 404. Host edits reuse `slotedit` (moved to the model home) plus a new comment-preserving editor for `[[profiles]]`.

**Tech Stack:** Go (`wt/` module), bubbletea TUI (`internal/modeleditor`, `editorkit`), cobra, TOML via `tomlw`/`slotedit`.

**Spec:** `docs/superpowers/specs/2026-12-07-profiles-in-wt-model-design.md`. Paths below are relative to `wt/` unless they start with `docs/`.

## Global Constraints

- No `SchemaVersion` bump; the document carries `profiles_version: 1`.
- Wire bodies are raw TOML text, byte-exact; `clean*` sanitizes only note/row strings (`Problems`), never launch values.
- `internal/profiles` and `internal/catalog` must not import `internal/agents` (#418); validation stays on the session.
- Fetch: always first, one per command, 2s timeout, no TTL. Cache `~/.config/agent-wt/profiles-cache.json`, atomic, keyed by server URL.
- Fallback set is `serverGone()`'s (`cmd/wt-session/smoke.go:222`); a 404 reads local files once with a note.
- Native mode: local files, unchanged. Missing-file semantics kept: no automatic file = `Enabled: true`; no slot file = no rows.
- Host files in `config.ModelHome()`, each with `<file>.lock`; writes under `WithFileLock` + `WriteFileAtomic`; backups via `config.BackupHomeFile`, newest 20 kept.
- Wire change = `modelapi` + `docs/wt-model-server.md` + `docs/contracts/model-api.sample.json` in one commit (`cmd/wt-model/CLAUDE.md`).
- Every new package is classified in `internal/depcheck/depcheck_test.go`. Never commit in the primary checkout; gate is `make pre-pr`; guides embed no live state.

## Review Focus

- Host file missing: endpoint returns empty text, session sees no profiles (not an error).
- Host file malformed TOML: served as text plus a `Problems` entry; session warns, launches unprofiled.
- Server returns a doc with `profiles_version` > 1: session treats it as skew, uses cache/unprofiled with a note.
- Cache from server A while pointed at server B: ignored.
- Edit made on the host between form load and save: refused (mtime check), nothing written.
- `WT_PROFILES=off`: automatic profiles skipped, slot profiles still listed.
- Local files exist while a server answers: one note, files not read.

---

### Task 1: Host store (`internal/profilehome`)

**Files:** Create `internal/profilehome/{profilehome.go,profilehome_test.go}`; Modify `internal/depcheck/depcheck_test.go`.

**Interfaces:**
- Produces: `AutoPath() string`, `SlotPath() string` (in `config.ModelHome()`); `type Doc struct{ Automatic, Slots string; Problems []string }`; `Read() Doc`; `Backup(path string) error` (calls `config.BackupHomeFile`, then prunes to the newest 20 for that name).

- [ ] **Step 1: Tests** (`XDG_CONFIG_HOME` redirected): `TestReadMissingFilesIsEmptyNoProblems`; `TestReadMalformedTOMLKeepsTextAndReportsProblem` (text equals file bytes, `Problems` has one entry naming the file); `TestBackupKeepsNewest20` (25 backups, 20 remain, oldest gone).
- [ ] **Step 2:** Run `go test ./internal/profilehome/ -run 'TestRead|TestBackup' -v`; expect FAIL (undefined).
- [ ] **Step 3:** Implement as above. `Read` takes `config.WithFileLockShared(path+".lock", ...)` per file; malformed check uses a plain TOML decode, not the session parsers. Classify the package in `depcheck` (host-side `otherPackages`).
- [ ] **Step 4:** Rerun; expect PASS; run `go test ./internal/depcheck/`.
- [ ] **Step 5:** Commit `feat(profilehome): host-side profile files`.

### Task 2: Wire type, endpoint, client, fixture, docs

**Files:** Modify `internal/modelapi/modelapi.go`, `internal/modelserver/{server.go,deps.go}`, `internal/modelclient/client.go`, `docs/contracts/model-api.sample.json`, `wt/docs/wt-model-server.md`, `CHANGELOG.md`; Create `internal/modelserver/profiles.go` + `profiles_test.go`.

**Interfaces:**
- Consumes: `profilehome.Read`.
- Produces: `modelapi.ProfilesVersion = 1`; `type ProfileFile struct{ Text string }`; `type ProfileDoc struct{ ProfilesVersion int; Automatic, Slots ProfileFile; Problems []string }` (JSON `profiles_version`, `automatic`, `slots`, `problems`; `Problems` never null); `Deps.Profiles func() modelapi.ProfileDoc` (default wraps `profilehome.Read`, keeps last good on read error); `(*modelclient.Client).Profiles(ctx context.Context) (modelapi.ProfileDoc, error)`.

- [ ] **Step 1: Tests:** `TestProfilesEndpointRequiresToken`; `TestProfilesEndpointServesRawText` (bytes round-trip including comments and non-ASCII); `TestProfilesEndpointMissingFiles` (200, empty texts, `problems: []`); `TestCatalogDecodesTheFixture` gains a `profiles` assertion; client test `TestProfilesCleansProblemsNotText` (control chars stripped from `Problems`, kept in `Text`); `TestProfilesOldServer404IsNotFound` (`IsCode(err, CodeNotFound)`). Extend the reflect "every string cleaned" walker to skip only `ProfileFile.Text`, explicitly.
- [ ] **Step 2:** Run `go test ./internal/modelapi/ ./internal/modelserver/ ./internal/modelclient/`; expect FAIL.
- [ ] **Step 3:** Register `GET /control/v1/profiles` next to `candidates`; handler in `profiles.go`; add the `Deps` field to `DefaultDeps`; add the `profiles` fixture key and the endpoints-table row; CHANGELOG entry.
- [ ] **Step 4:** Rerun; expect PASS. Also `go test ./cmd/wt-model/` (contract tests).
- [ ] **Step 5:** Commit `feat(wt-model): serve profiles at /control/v1/profiles`.

### Task 3: Session source seam, cache, `WT_PROFILES`

**Files:** Create `internal/profiles/cache.go`, `cmd/wt-session/profilesource.go` (+ tests); Modify `internal/profiles/{profiles.go,slot.go}`, `cmd/wt-session/{app.go,launch.go,smoke.go,subscription_guard.go,main.go,profile.go,profile_slots.go,slot_launch.go}`.

**Interfaces:**
- Produces: `profiles.ParseStore(b []byte) (Store, error)` (`Load` becomes read-file + `ParseStore`); `type profiles.Cache struct{ URL, Automatic, Slots string }`, `profiles.CachePath() string`, `profiles.ReadCache(url string) (Cache, bool)`, `profiles.WriteCache(Cache) error`; `type profileSource struct{ Auto, Slots []byte; Origin string /* "server"|"cache"|"local"|"none" */; Stale bool; Notes []string }`; `(*app).profileSource(ctx context.Context) profileSource` (fetches once per command, memoized); `(*app).slotState()` beside `profileState()`, both built from it.

- [ ] **Step 1: Tests** (fake client via the existing `buildModels` seam): `TestSourceServerWins_LocalFilesUnread` (+ one note naming `wt-model profile import` when local files exist); `TestSourceFallsBackToCacheWhenUnreachable_Stale`; `TestSourceIgnoresCacheForOtherURL`; `TestSource404ReadsLocalOnce`; `TestSourceNativeReadsLocal`; `TestSourceNoCacheNoServerIsUnprofiledWithWarning`; `TestSourceVersionSkewTreatedAsGone` (`profiles_version` 2); `TestWTProfilesOffSkipsAutomatic`; `TestMissingFileSemanticsKept` (empty automatic text means `Enabled` true; empty slots means no rows); `TestProblemsPrintedAsWarnings`. Keep `TestSlotFlowParity` green.
- [ ] **Step 2:** Run `go test ./cmd/wt-session/ ./internal/profiles/ -run 'TestSource|TestWTProfiles|TestMissingFile|TestProblems'`; expect FAIL.
- [ ] **Step 3:** Implement. Replace the two loads in `newApp` and the `loadProfileStore`/`loadSlotStore` seams with `profileSource`; fetch uses a 2s context and `serverGone()`; write the cache on every successful fetch. Error texts naming `profiles.toml` now name `source.Origin`. `wt profile list|show` print the stale label and origin.
- [ ] **Step 4:** Rerun the package tests fully; expect PASS.
- [ ] **Step 5:** Commit `feat(wt): sessions pull profiles from the model server`.

### Task 4: Host edit core

**Files:** Modify `internal/slotedit/apply.go`; Create `internal/slotedit/auto.go`, `auto_test.go`; extend `apply_test.go`.

**Interfaces:**
- Produces: `slotedit.Options` gains `ExpectMTime time.Time` (zero = no check); `Apply` refuses with `ErrChanged` when the file's mtime differs, under the lock, and calls `profilehome.Backup` for model-home paths; `AddAuto(src []byte, p AutoProfile) ([]byte, error)`, `SetAuto(src []byte, index int, patch AutoPatch) ([]byte, error)`, `RemoveAuto(src []byte, index int) ([]byte, error)`, `SetEnabled(src []byte, on bool) ([]byte, error)` — line-level, comment-preserving, like `Add/Set/Remove`; `AutoProfile`/`AutoPatch` mirror `profiles.Profile` fields.

- [ ] **Step 1: Tests:** `TestApplyRefusesWhenMTimeChanged`; `TestApplyKeepsComments` for each Auto edit (golden in `testdata/`); `TestAddAutoRejectsUnknownMechanismViaCheck`; `TestSetEnabledAddsLineWhenAbsent`.
- [ ] **Step 2:** Run `go test ./internal/slotedit/`; expect FAIL.
- [ ] **Step 3:** Implement; every result is re-parsed with `profiles.ParseStore` before writing.
- [ ] **Step 4:** Rerun; expect PASS.
- [ ] **Step 5:** Commit `feat(slotedit): mtime guard and automatic-profile edits`.

### Task 5: `wt-model profile` commands and import

**Files:** Create `cmd/wt-model/profile.go` (+ test); Modify `cmd/wt-model/main.go`, `docs/contracts/` only if a JSON shape is added.

**Interfaces:**
- Consumes: Task 4 edits; `agents.SlotDrivers()`; host registry for model ids.
- Produces: `wt-model profile slots add|set|rm|repoint` (flags as `wt profile slots` has today), `wt-model profile list|on|off`, `wt-model profile import [--from DIR] [--dry-run] [--yes] [--force]`.

- [ ] **Step 1: Tests:** `TestImportRefusesExistingTarget`; `TestImportForceBacksUp`; `TestImportDryRunWritesNothing`; `TestImportWithoutYesExits3`; `TestImportRejectsUnparseableTOML`; `TestSlotsAddValidatesModelIDsAgainstHostRegistry`; `TestSlotsAddWritesBackupAndKeepsComments`.
- [ ] **Step 2:** Run `go test ./cmd/wt-model/ -run 'TestImport|TestSlots'`; expect FAIL.
- [ ] **Step 3:** Implement; move `slotEditOptions` logic out of `cmd/wt-session/profile_slots_manage.go` into a shared package function used here. Exit codes: 0 done, 1 refused/failed, 3 approval missing.
- [ ] **Step 4:** Rerun; expect PASS.
- [ ] **Step 5:** Commit `feat(wt-model): profile commands and import`.

### Task 6: Profiles and Slot profiles tabs

**Files:** Create `internal/modeleditor/{profiles_tab.go,slotprofiles_tab.go}` + tests; Modify `tabs.go`, `editor.go`, `setup_tab.go` (`switchTab`), `internal/depcheck/depcheck_test.go`.

**Interfaces:**
- Consumes: Task 4/5 edit functions through `Deps` fields `Profiles ProfilesDeps` and `SlotProfiles SlotProfilesDeps` (each with `Load`, `Save`; `withDefaults()` fills real ones).
- Produces: `TabProfiles`, `TabSlotProfiles` after `TabAliases` (`tabNames` becomes Models, Aliases, Profiles, Slot profiles, Setup).

- [ ] **Step 1: Tests** (fake deps): `TestProfilesTabListsRows`; `TestProfilesTabSaveRefusedWhenChanged` (shows the refusal, reloads, nothing written); `TestSlotProfilesTabAddFormValidatesModelID`; `TestTabQuitHeldDuringWrite`; `TestNextTabOrder`; 80x24 render check for both tabs.
- [ ] **Step 2:** Run `go test ./internal/modeleditor/ -run 'TestProfilesTab|TestSlotProfilesTab|TestNextTab'`; expect FAIL.
- [ ] **Step 3:** Copy the Aliases tab's phase/busy/Cmd/msg structure and `editorkit` widgets; lazy load on first visit; no `RegistryChanged`.
- [ ] **Step 4:** Rerun the package; expect PASS.
- [ ] **Step 5:** Commit `feat(wt-model): Profiles and Slot profiles tabs`.

### Task 7: Session cutover: pointers

**Files:** Modify `cmd/wt-session/{moved.go,profile.go,profile_slots_manage.go}`, `internal/slotedit` callers.

- [ ] **Step 1: Tests:** `TestMovedCommandsPointAtWtModel` gains `profile slots add|set|rm|repoint` and `profile on|off`; each prints a one-line pointer to the `wt-model profile ...` equivalent and exits 1, writing nothing.
- [ ] **Step 2:** Run `go test ./cmd/wt-session/ -run TestMovedCommands`; expect FAIL.
- [ ] **Step 3:** Register the pointers; remove the session-side write paths; keep `list|show|status|slots usage|candidates`.
- [ ] **Step 4:** Rerun; expect PASS; run `go test ./cmd/wt-session/`.
- [ ] **Step 5:** Commit `feat(wt): profile writes move to wt-model`.

### Task 8: Docs and skill

**Files:** Modify `docs/guides/00-config-map.md` (rows 32-33, 188-194, 274-303, 353), root `CLAUDE.md` (`wt profile slots` line, `wt/` entry), `wt/docs/wt-agents/{profiles,slot-profiles}.md`, `docs/guides/06` §9-10, `docs/guides/08` §8, `wt/internal/profiles/CLAUDE.md`, `wt/CLAUDE.md`, `wt/docs/wt-model.md`, `.claude/skills/wt-manage-slot-profiles/`; Create `docs/contracts/` sample only if one is added.

- [ ] **Step 1:** Update each file to the new source, commands and cache behavior; the skill's steps use `wt-model profile slots ...`; run `make lint-skills` and `bin/check-links`.
- [ ] **Step 2:** Expect both to exit 0.
- [ ] **Step 3:** Commit `docs: profiles live in wt-model`.

### Task 9: Gate

- [ ] **Step 1:** Run `make pre-pr` with `run_in_background`; read the exit from the log.
- [ ] **Step 2:** Expect exit 0. A red limited to `internal/modelclient` timing tests is load: rerun idle before pushing. Never push on red.

## Suggested PRs

1) Tasks 1-2. 2) Task 3. 3) Tasks 4-5. 4) Task 6. 5) Tasks 7-8 (the cutover; install `wt-model` and restart serve first). Merge in order; each PR runs its own gate.
