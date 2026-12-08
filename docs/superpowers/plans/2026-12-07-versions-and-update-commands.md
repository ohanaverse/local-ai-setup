# Versions and update commands Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stamp real build versions into `wt`/`wt-session` and `wt-model`, report the server's build in `/control/v1/ping`, warn on every session launch when client and server builds differ, and add `version` and `update` commands to both binaries.

**Architecture:** A new `internal/buildinfo` package holds the `-ldflags`-stamped values; `modelapi.Ping` gains optional fields the server fills from it; a small `internal/versioncheck` package compares a local build with a ping and words the result; `internal/selfupdate` drives `make install-all` (and `bin/update/wt --check`) on a checkout machine and the downloaded `install.sh` on a repo-less client. Everything is advisory except the existing `api_major`/`schema` gate.

**Tech Stack:** Go 1.26.7 (`wt/` module, cobra), GNU make, bash 3.2 (`install.sh`, `bin/update/*`).

**Spec:** `docs/superpowers/specs/2026-12-07-versions-and-update-commands-design.md`

## Global Constraints

- The only hard refusal on a mismatch stays `api_major`/`schema` in `modelping.CheckPing`. Nothing this plan adds refuses to run.
- `Ping` additions are optional fields (`omitempty`); an older client and an older server both keep working.
- `ClientServerEpoch` starts at `1`.
- Launch warning: at most one line, on stderr, never stdout; silent when builds match, in `local` mode with no server, and when the server reports no version; `WT_NO_VERSION_WARN=1` silences it.
- `update`: asks before it writes; `--yes` skips; no terminal and no `--yes` exits 3. Exits: 0 done or up to date, 1 could not start, 2 failed, 3 approval missing.
- `wt-model` is never installed by `install.sh`; `wt-model update` needs a checkout.
- Unknown build prints `unknown`, never `0.1.0`.
- `--version` keeps its current shape (`wt <version>`, `wt-model <version>`): `bin/update/wt` parses it.
- Wire types, `docs/wt-model-server.md` and `docs/contracts/model-api.sample.json` change in one commit (`wt/cmd/wt-model/CLAUDE.md`).
- Every `Test*` has a top-level comment saying what it tests and why (`wt/CLAUDE.md`). Tests use per-call seams, not package globals.
- No `git` is run by `internal/selfupdate` (keeps it out of the `gitenv` isolation rule); no secret or token appears in any output.
- Gate: `make pre-pr` before every PR; run it with `run_in_background` and read the log for the exit. Docs name commands, never live versions (guides rule).

## Review Focus

- An older server whose ping has no `version`: `wt version` says "server does not report a version", the launch is silent, nothing errors.
- Either side `unknown` (a tarball build with no commit): not comparable, so no launch warning; `wt version` says so.
- `--json` stdout stays valid JSON when the launch warning fires (stderr only), including with stderr not a terminal.
- Same commit, one side dirty: not a mismatch (compare `Commit`, not the version string).
- `update` with no terminal and no `--yes`: exits 3 and runs nothing; a stamped repo root that no longer exists falls through to the client path, not a crash.
- Ping failed or server unreachable: the launch warning adds no request and prints nothing; `wt version` reports the failure.

---

### Task 1: Stamped build identity

**Files:**
- Create: `wt/internal/buildinfo/buildinfo.go`, `wt/internal/buildinfo/buildinfo_test.go`
- Modify: `wt/Makefile` (`build`, `build-client`), `wt/cmd/wt-session/main.go` (`var version`, the `--version` print), `wt/cmd/wt-model/main.go` (`var version`, `Version:`), `install.sh` (`run_make`), `wt/docs/internals/packages.md`, the `depcheck` list if its test asks

**Interfaces:**
- Produces: package `buildinfo` with stamped vars `Version, Commit, Built, RepoRoot, Ref string` (default `""`), `type Info struct{ Version, Commit, Built, RepoRoot, Ref string }`, `func Current() Info` (empty `Version` becomes `"unknown"`), `func (Info) String() string` returning `"<Version> (<short commit>, <Built>)"` and just `Version` when commit and date are empty, `func (Info) Known() bool` (Version != "unknown").

- [ ] **Step 1: Write the failing tests** in `buildinfo_test.go`: `TestCurrentUnstampedIsUnknown` (no ldflags: `Current().Version == "unknown"`, `Known()` false, and `String()` never contains `0.1.0`); `TestStringShape` (`Info{Version:"v-abc", Commit:"abcdef1234567890", Built:"2026-12-07"}.String() == "v-abc (abcdef1, 2026-12-07)"`); `TestStringVersionOnly`.
- [ ] **Step 2: Run** `cd wt && go test ./internal/buildinfo/` → FAIL (package missing).
- [ ] **Step 3: Implement** the package above in `buildinfo.go`.
- [ ] **Step 4: Run** the same command → PASS.
- [ ] **Step 5: Replace both mains' `var version`** with `buildinfo.Current().Version` (`wt --version` prints `wt <Info.String()>`; `root.Version` and the `wt-model {{.Version}}` template likewise). Keep the output prefix unchanged.
- [ ] **Step 6: Stamp in `wt/Makefile`.** One `LDFLAGS` variable passed to every `go build` in `build` and `build-client`, with `-X github.com/ohanaverse/local-ai-setup/wt/internal/buildinfo.{Version,Commit,Built,RepoRoot,Ref}`. Values: `Version` = `git describe --tags --always --dirty`, else `$(LOCAL_AI_COMMIT)` short, else empty; `Commit` = `git rev-parse HEAD`, else `$(LOCAL_AI_COMMIT)`; `Built` = `date -u +%Y-%m-%d`; `RepoRoot` = the repo root only when `git` answered (empty for a tarball); `Ref` = `$(LOCAL_AI_REF)`. The git calls tolerate no `.git` (`2>/dev/null || true`).
- [ ] **Step 7: `install.sh` `run_make`** exports `LOCAL_AI_COMMIT` (the sha it fetched; if it cannot learn it, leave empty) and `LOCAL_AI_REF=$LOCAL_AI_REF` to the `make` call. Learning the sha is the builder's call per the spec (codeload top-directory name, else one API call); a failure leaves it empty and must not fail the install.
- [ ] **Step 8: Verify.** `make -C wt build && wt/bin/wt --version && wt/bin/wt-model --version` print a commit-derived version, not `0.1.0`. Build from a copy without `.git` (`git archive HEAD | tar -x -C "$(mktemp -d)"`, then `make -C wt build-client`) prints `unknown`; with `LOCAL_AI_COMMIT=abc1234` it prints that. Add `bin/test-install-client` / `bin/test-install-sh` assertions for the tarball case if those scripts can host one.
- [ ] **Step 9: Run** `go vet ./... && go test ./internal/buildinfo ./internal/depcheck ./cmd/...` and add the package to `packages.md` and the depcheck layering as the tests demand. **Commit** `feat(wt): stamp a real build version into wt and wt-model`.

### Task 2: Build identity on the wire

**Files:**
- Modify: `wt/internal/modelapi/modelapi.go`, `wt/internal/modelserver/server.go` (`ping`, `Options`), `wt/cmd/wt-model/serve*.go` (where `modelserver.Options` is built), `docs/contracts/model-api.sample.json`, `wt/docs/wt-model-server.md`
- Test: `wt/internal/modelserver/catalog_test.go` (fixture ping test), `wt/internal/modelapi/modelapi_test.go`, `wt/internal/modelserver/e2e_test.go`

**Interfaces:**
- Consumes: `buildinfo.Current()` (Task 1).
- Produces: `const ClientServerEpoch = 1` in `modelapi`; `Ping` gains `Version string \`json:"version,omitempty"\``, `Commit string \`json:"commit,omitempty"\``, `Epoch int \`json:"epoch,omitempty"\``; `modelserver.Options.Build buildinfo.Info`; `ping` fills the three fields (`Version` empty when the build is unknown).

- [ ] **Step 1: Write the failing tests.** `TestPingReportsBuildAndEpoch` (server built with `Options.Build = Info{Version:"v-abc", Commit:"abcdef1..."}`; `GET /control/v1/ping` decodes to `Version:"v-abc"`, `Commit` set, `Epoch == modelapi.ClientServerEpoch`); `TestPingOmitsUnknownBuild` (unknown build → no `version`/`commit` keys, `epoch` still present); `TestOldPingStillDecodes` in `modelapi_test.go` (a ping JSON with none of the three decodes with zeros); update the fixture test's expected ping (the existing `got != fx.Ping` comparison needs the fixture to carry the new fields).
- [ ] **Step 2: Run** `go test ./internal/modelapi ./internal/modelserver -run 'Ping'` → FAIL.
- [ ] **Step 3: Add the type fields, constant and doc comment** (bump rule: `ClientServerEpoch` is raised by any change needing both sides updated that does not already raise `APIMajor` or `SchemaVersion`). Fill them in `server.go`'s `ping`; pass `buildinfo.Current()` from the `wt-model serve` command into `Options`.
- [ ] **Step 4: Update the fixture** `docs/contracts/model-api.sample.json` (`ping` member) and `wt/docs/wt-model-server.md` (the ping row and the epoch rule) in the same commit.
- [ ] **Step 5: Run** `go test ./internal/modelapi ./internal/modelserver ./internal/modelping ./internal/modelclient ./cmd/wt-model/...` → PASS. **Commit** `feat(wt-model): report the build and a compatibility epoch in the ping`.

### Task 3: The comparison

**Files:**
- Create: `wt/internal/versioncheck/versioncheck.go`, `wt/internal/versioncheck/versioncheck_test.go`

**Interfaces:**
- Consumes: `buildinfo.Info`, `modelapi.Ping`, `modelapi.ClientServerEpoch`.
- Produces: `type Kind int` with `Match, BuildsDiffer, EpochDiffers, NotReported, Unknown`; `type Result struct{ Kind Kind; Server buildinfo.Info; ServerEpoch int }`; `func Compare(local buildinfo.Info, p modelapi.Ping) Result`; `func (Result) Warning() string` (one line, empty for `Match`, `NotReported`, `Unknown`; names `wt update` and `wt-model update`); `func (Result) Describe() string` (the full `wt version` line for every kind).

- [ ] **Step 1: Write failing tests** (table): same commit → `Match`; same commit, local version ends `-dirty` → `Match`; different commit → `BuildsDiffer`; `p.Epoch` ≠ `ClientServerEpoch` (and nonzero) → `EpochDiffers` even with equal commits; `p.Version == ""` → `NotReported`; local `Version == "unknown"` or ping commit empty with version set → `Unknown`; `Warning()` is empty for the three quiet kinds and a single line (no `\n`) for the other two, the epoch line stronger than the builds line; `Describe()` is non-empty for all five.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement** `Compare` (epoch first, then commit equality on the first 12 characters) and the two wording methods. **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `feat(wt): compare the client build with the server's`.

### Task 4: `version` commands

**Files:**
- Create: `wt/cmd/wt-session/version.go`, `wt/cmd/wt-session/version_test.go`, `wt/cmd/wt-model/version.go`, `wt/cmd/wt-model/version_test.go`
- Modify: the two root command builders to add the commands; `wt/docs/wt-session.md`, `wt/docs/wt-model.md`

**Interfaces:**
- Consumes: `buildinfo`, `versioncheck.Compare`, the app's cached ping (`a.buildModels` then `ms.client.Ping`; the same call `openModels` uses).
- Produces: `wt version [--json]`, `wt-model version [--json]`. JSON shape: `{"version":1,"client":{version,commit,built},"server":{version,commit,epoch}|null,"result":"match|builds_differ|epoch_differs|not_reported|unknown|no_server|unreachable","message":"…"}` for `wt`; `{"version":1,"build":{…},"epoch":N}` for `wt-model`. Exit 0, except 1 when a configured server cannot be asked.

- [ ] **Step 1: Write failing tests** against a fake model server (`cmd/wt-session/boundary_test.go` shows the pattern): matching builds print `matches`; older server ping without `version` prints "does not report a version" and exits 0; no server configured (native mode) prints only the client line, exit 0; unreachable server exits 1 and names the reason; `--json` output parses and carries the `result` value; `wt-model version` prints its own build and the epoch.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement** both commands; `wt version` must not start a client session or open the first-run Mode gate (ask the server through `buildModels` and a ping only; an unset mode behaves as "no server configured"). **Step 4: Run** → PASS.
- [ ] **Step 5: Docs** (the command entries) and **commit** `feat(wt,wt-model): add the version command`.

### Task 5: The launch warning

**Files:**
- Modify: `wt/cmd/wt-session/models.go` (next to `noteTLSOff`), `wt/cmd/wt-session/subscription_guard.go`, `wt/internal/tui/models_client.go` (every place the TLS note is said)
- Test: `wt/cmd/wt-session/version_warn_test.go`

**Interfaces:**
- Consumes: `versioncheck.Compare`, `Result.Warning`.
- Produces: `func (ms *modelSession) noteVersion(w io.Writer, p modelapi.Ping)`, once per session (mirror `noteTLSOff`), silent when `WT_NO_VERSION_WARN` is non-empty.

- [ ] **Step 1: Write failing tests**: differing commits → exactly one stderr line containing `wt update`, on a second call none; epoch differs → the stronger line; match, `NotReported`, `Unknown` → nothing; `WT_NO_VERSION_WARN=1` → nothing; a `--json` command's stdout is still valid JSON when the line fires; a failed ping prints no version line and makes no extra request.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement** `noteVersion` and call it at every call site of `noteTLSOff` (grep for them: `openModels`, the subscription guard, the TUI path), so every launch route is covered. **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** `feat(wt): warn when the client and server builds differ`.

### Task 6: `update` on a checkout machine

**Files:**
- Create: `wt/internal/selfupdate/selfupdate.go`, `wt/internal/selfupdate/selfupdate_test.go`, `wt/cmd/wt-session/update.go`, `wt/cmd/wt-model/update.go` and tests beside each
- Modify: the two root builders; `wt/docs/wt-update.md` (new), `wt/docs/wt-model.md`

**Interfaces:**
- Consumes: `buildinfo.Current().RepoRoot`; the `confirmChange` approval seam style (`cmd/wt-model/serviceplan.go`); `wt-model restart`'s driver.
- Produces: `type Env struct{ Run func(ctx, dir string, name string, args ...string) (stdout string, exit int, err error); Stat func(string)(bool); Confirm func(question string) (bool, error); Interactive bool }`, `func CheckoutScript(root string, env Env) (script string, ok bool)` (true when `<root>/bin/update/wt` exists and is executable and `<root>/Makefile` exists), `func RunCheckout(ctx, root string, check bool, env Env) (exitCode int, err error)`; commands `wt update [--check] [--yes]` and `wt-model update [--check] [--yes]`.

- [ ] **Step 1: Write failing tests** (fake `Env`, no real process): `--check` runs `bin/update/wt --check` and changes nothing; an update asks first (naming `make install-all` and the root) and `--yes` skips the question, then runs `make -C <root> install-all`; no terminal and no `--yes` → exit 3, nothing run; `make` exit non-zero → exit 2; `CheckoutScript` is false for an empty or missing root (falls to Task 7's path, never panics); `wt-model update` after a successful update offers `wt-model restart` (and asks, since serve keeps the old binary).
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** `--check` calls `bin/update/wt --check` and maps its trailer/exit contract (`[update:wt] <status> — <detail>`; exit 0 ok, 1 failed, 3 manual step) onto this command's exits; the update itself calls `make -C <root> install-all` (the user's decision; it also refreshes the `wt-repo-cleanup` skill for each agent on `PATH`). No rebuild logic here. `RunCheckout`'s `Env.Run` therefore runs two different commands (the script for `--check`, `make` for the update): test both.
- [ ] **Step 4: Run** → PASS. **Step 5: Docs, commit** `feat(wt,wt-model): add update for a checkout machine`.

### Task 7: `update` on a repo-less client

**Files:**
- Modify: `wt/internal/selfupdate/selfupdate.go`, `wt/cmd/wt-session/update.go`, `wt/cmd/wt-model/update.go` (a clear refusal), the tests beside each; `docs/guides/13-deployment-use-cases.md`, `docs/guides/08-maintenance-and-troubleshooting.md` §4, `CLAUDE.md` Commands list, `wt/CLAUDE.md`/`cmd/wt-model/CLAUDE.md` notes, `docs/contracts` not needed

**Interfaces:**
- Consumes: `buildinfo.Current().Ref`/`Commit`; Task 6's `Env`, extended with `Fetch func(ctx, url string) ([]byte, error)`.
- Produces: `func RunClient(ctx, ref string, check, yes bool, env Env) (exitCode int, err error)`; `wt update --ref REF` (default: the stamped `Ref`, else `HEAD`); the installer URL is `https://raw.githubusercontent.com/ohanaverse/local-ai-setup/<ref>/install.sh`, overridable like `LOCAL_AI_TARBALL_URL` (a `LOCAL_AI_INSTALL_URL` for tests).

- [ ] **Step 1: Write failing tests** (fake `Fetch`/`Run`): `--check` compares the installed commit with the ref's head and runs nothing; head unreachable → "could not check", exit 1; an update downloads the script, prints its source URL and size, asks, runs it with `bash` and stdin from `/dev/null` and `LOCAL_AI_REF` set; no terminal and no `--yes` → exit 3 and nothing downloaded-and-run; a stamped repo root that no longer exists reaches this path; `wt-model update` on a machine with no checkout refuses with a message saying `wt-model` is not installed by `install.sh` (exit 1).
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement** (the ref's head for `--check` comes from the GitHub API's sha media type; an unauthenticated rate-limit failure is the "could not check" case). **Step 4: Run** → PASS.
- [ ] **Step 5: Docs** (guides, root `CLAUDE.md` Commands entry for `wt version|update` and `wt-model version|update`, package notes), then `make -C wt check` and `make pre-pr` (background; read the log for the exit). **Commit** `feat(wt,wt-model): add update for a repo-less client`.

---

## Suggested PR split

1. Tasks 1–2 (stamping and wire) — merges first; every later task reads these.
2. Tasks 3–5 (comparison, `version`, launch warning).
3. Tasks 6–7 (`update`).

After each PR merges: `make install` on the host, restart `wt-model serve` (`wt-model restart`), and run `wt update` on the VM to exercise the real pair.
