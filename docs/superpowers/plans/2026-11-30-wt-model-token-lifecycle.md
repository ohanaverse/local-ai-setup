# wt-model Token Lifecycle Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One shared wt-model token with first-class tooling: `wt-model restart`, `wt-model token status|rotate|copy-to`, `wt token import`, clearer 401 messages, and docs that stop telling readers to restart or rotate by hand (Refs #790).

**Architecture:** A kickstart-default restart engine (hardened bootout/bootstrap reload only when the plist changed) in `internal/modelsetup`, shared by `wt-model restart`, `wt-model token rotate` and the Setup tab; a pure plan/apply split with a new non-TTY plan driver in `cmd/wt-model`; the client half reuses `internal/modelmode`'s remote plan. Four stacked PRs.

**Tech Stack:** Go 1.26 (module `wt/`), cobra, bubbletea (Setup tab), launchd via the `Launchd` seam, ssh via new host seams.

**Spec:** `docs/superpowers/specs/2026-11-30-wt-model-token-lifecycle-design.md` (approved 2026-11-30). Cross-PR names and signatures: `docs/superpowers/plans/2026-11-30-wt-model-token-lifecycle-contract.md` (every task's Produces/Consumes obeys it; where a part and the contract disagree the part's Interfaces block, written after verification against the code, wins and the implementer fixes the later task rather than inventing a third name).

## Global Constraints

- Work only in worktrees under `.worktrees/` (never the primary checkout, never commit there). The four PR branches stack: `feat/token-lifecycle-1-restart` (branches from the current `docs/token-lifecycle-design` HEAD, so PR 1 carries the design commit and this plan), then `feat/token-lifecycle-2-token-status-rotate`, `feat/token-lifecycle-3-client`, `feat/token-lifecycle-4-setup-rotate-key` (names as in each part; each stacks on the previous). All four branches are made in the ONE shared worktree `.worktrees/token-lifecycle` (`git switch -c <name>` from the previous PR's branch, after that PR is pushed); no task, gate task included, creates another worktree.
- `make pre-pr` (run with `run_in_background`, read `GATE_EXIT` from the log, never an inner `&`) must be green before any PR is pushed; GitHub CI is disabled. A red run only in `internal/modelclient` 30ms/3s timing tests is load: rerun idle, never push on red.
- Every PR body is written to a file and passed with `gh pr create --body-file`; bodies say `Refs #790` and contain no `close|fix|resolve` followed by `#N`. Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`; PR bodies end with `🤖 Generated with [Claude Code](https://claude.com/claude-code)`. Merging needs `gh pr merge --squash --admin`; **never merge a PR without the owner's say-so.**
- A token value appears nowhere an agent or log can capture it: stdout, stderr, argv, env, plan lines, errors (including ones that quote their input), backups, the runtime record. Only a domain-separated fingerprint (`SHA-256("wt-model-token-fp-v1\0" + token)`, first 8 hex) is ever shown. No backup of the old token.
- Exit codes: 0 done or `--dry-run`; 1 could not start / refused; 2 a change was issued but the outcome is not confirmed; 3 approval missing or declined (`approval missing: pass --yes`). stderr shape `wt-model: note:` / `warning:` (`wt:` in `wt`).
- No new package; the depcheck ratchet is unchanged (`cmd/wt-session` links no admin-only package; `modelsetup` is admin-banned for sessions; `tokenfile` stays a classified leaf). Hooks are `host` seam fields, never package variables.
- Every Go test carries the repo's top-level what/why comment; scratch homes redirect `HOME`, `WT_REGISTRY`, `WT_LITELLM_CONFIG`; `go test` runs from `wt/`; tests get stdin `/dev/null`; a package whose tests wait or sleep joins `SINGLE_P_PKGS`.
- Docs rules: guides never embed live model state; home-path placeholder is `/Users/user_name`; a user-visible message change is a CHANGELOG `Changed` entry marked **Breaking:** where scripts may match it.
- Live checks run only on a scratch launchd label (`local.wt-model.scratch`, a free port, scratch `HOME`), never the real `local.wt-model.serve` or the real config home. **The owner, not an agent, rotates the real server's token** (the restart cuts every live session).

## Review Focus

Input classes the spec implies, most likely to bite first; each has its pinning test in the owning task (see the PR parts' own Review Focus lists in the tasks):

1. A token file that is a dotfiles symlink, loose-mode (0644), empty or dangling: `restart` and `rotate` refuse before any launchctl call or write, naming the way out (PR 1, PR 2).
2. `restart --yes` killed or its terminal closed after the stop: the default kickstart has no unloaded window; on the reload path SIGINT/SIGHUP/SIGPIPE and closed stdout/stderr still reach the bootstrap, and `restart-last.txt` holds the recovery (PR 1).
3. A remote that is not the importer (old `wt`, shell startup eating stdin, forced pty echo): `copy-to` sends zero bytes unless the ready line came first, and the token never reaches argv/env/output (PR 3).
4. Truncated, over-long, CR/NUL/space-bearing or non-ASCII import input: refused with a message that quotes no input byte, and an existing token file stays byte-for-byte (PR 3).
5. A rotation whose restart cannot finish: the new fingerprint and `wt-model restart` / `wt-model token status` recovery are named, exit is 2, nothing leaks (PR 2).

---

## PR 1: wt-model restart

This PR delivers `wt-model restart [--dry-run] [--yes] [--reload]`: one restart engine in `internal/modelsetup` (the "service engine": observe, plan, apply), a non-TTY plan driver in `cmd/wt-model`, the Setup tab's `R` key rewired onto the same engine, one shared endpoint builder (`servestate.Record.Endpoint`), a durable (fsync) token/plist writer, and every doc line that told a reader to restart serve with `launchctl bootout`/`bootstrap` or "never kickstart" now saying `wt-model restart`. Branch: `feat/token-lifecycle-1-restart`. It stacks on `main` plus ONE earlier commit that is not on `main` yet: `59b4f33f docs: design for wt-model token lifecycle` (verified: `git log main..HEAD` in the worktree lists only it, on the local branch `docs/token-lifecycle-design`). Before Task 1.1, from the worktree, `git switch -c feat/token-lifecycle-1-restart` (the new branch keeps that commit, so the PR carries the spec that `wt/docs/wt-restart.md` and the CHANGELOG link to; without it `bin/check-links` fails on the `Design:` link). PR 2 stacks on this branch. Every PR carries `Refs #790`, never a closing keyword.

Conventions for every task below. Run Go commands from `wt/` (module `github.com/ohanaverse/local-ai-setup/wt`, go 1.26.7). Every new `_test.go` file starts with the repo's top-level what/why comment (what the file pins, and why). Tests that touch config use a scratch home: `t.Setenv("HOME", t.TempDir())`, `t.Setenv("WT_REGISTRY", ...)`, `t.Setenv("WT_LITELLM_CONFIG", ...)` (modelsetup tests get this for free from `newFakeEnv(t)`; `cmd/wt-model` tests from `testHost()`). Never print or record a token: tokens are local strings that are never formatted, and the tests use the sentinel `SENTINEL-TOKEN-do-not-leak-0123456789abcdef` only as file content and as the expected bearer. Commit messages end with the line `Co-Authored-By: Claude Code <noreply@anthropic.com>`. Work in the `token-lifecycle` worktree; never commit in the primary checkout.

Cross-task names (used under exactly these names in every task): `servestate.Record.Endpoint`, `servestate.DialAddr|DialURL|DialURLTLS|PidAlive`; `modelsetup.ServiceOp` (`OpRestart`, `OpRotate`), `RestartKind` (`RestartNone`, `RestartKickstart`, `RestartReload`, `RestartBootstrap`), `defaultRestartKind`, `ServiceWant`, `SessionsOutcome` (`SessionsNoServer`, `SessionsStale`, `SessionsCounted`, `SessionsRefused`, `SessionsUnread`), `SessionsState`, `RecordState`, `TokenFileState`, `ServiceState`, `ServiceObserve`, `Advice`, `ServicePlan`, `ServiceResult`, `ObserveService`, `BuildServicePlan`, `ApplyService`, `RestartLastPath`, `ServeCommand`, `RestartTimeout`, `RestartPoll`, `BootstrapRetryWindow`, `BootstrapRetryEvery`, `StepRotateToken`, `ActionRotateToken`, `ActionWaitNewServer`; `tokenfile.CheckMode`, `tokenfile.Parse`; `config.WriteFileDurable`; `modelmode.ConfigHome`; `modelsetup.observePlatform`, `observeAgent` (extracted from `Observe`, Task 1.4), `parseLaunchdPrint`; `cmd/wt-model`: `confirmChange`, `serviceEnv`, `serviceRun`, `(*host).runServicePlan`, `restartCmd`, and the test double `serviceFakes` / `newServiceFakes(t)` (Task 1.9, `service_fakes_test.go`).

A fact the whole plan rests on, checked against the code on 2026-11-30: the `fakeEnv` in `wt/internal/modelsetup/fakes_test.go` is unexported and lives in `_test.go` files of package `modelsetup`, so `cmd/wt-model` tests CANNOT use it. Tasks 1.4-1.8 extend it for the modelsetup tests; Task 1.9 builds its own small double. Also checked: `modelping.Classify` has no TLS kind (its kinds are `KindUnreachable`, `KindUnauthorized`, `KindNotWtModel`, `KindSkew`, `KindSchema`); a TLS failure arrives as `*modelping.TLSTrustError` (fields `Addr`, `Hint`, `Err`) and classifies as `KindUnreachable`, so the wait tells the three cases apart with `errors.As` on `*modelping.UnauthorizedError` and `*modelping.TLSTrustError` first and `Classify` only for the rest. `modelmode.Plan.Format`'s count line is `N step` / `N steps` through the unexported `plural`; the service plan's `Format` does the same (`1 step`, `2 steps`), never `step(s)`. Errors returned from a cobra command are NOT printed by `execWTModel` (`cmd/wt-model/helpers_test.go`): command tests assert `exitcode.Of(err)` and `err.Error()` for a failure, and stderr only for what the command itself writes (notes, warnings, progress, recovery).

---

### Task 1.0: Live check on a scratch launchd label (gates Tasks 1.10 and 1.11)

This settles the one claim the design rests on: that a plain `kickstart -k` makes serve re-read the token file and `config.toml` (`[gateway]`). The repo currently documents the opposite for `[gateway]` (#693: `restartHint`, `gatewayRestartText`, `TestGatewayRestartHintIsBootoutAndBootstrap`), so no wording changes until this passes. It never touches the real `local.wt-model.serve` agent or port 8787, and it is an agent-run task only because it uses a scratch label, a free port and a scratch home. The real rotation of the owner's server is NOT part of this plan.

**Files:**
- Create: `$SCRATCHPAD/live-check.sh` (the session scratchpad directory, outside the repo; not committed)
- Modify: none (evidence goes in the PR body written in Task 1.12)

**Interfaces:**
- Consumes: a built `wt-model` (`make -C wt build` or `go build -o $SCRATCH/wt-model ./cmd/wt-model` from `wt/`).
- Produces: a pass/fail verdict per row below. If row 4 fails, change `defaultRestartKind` in Task 1.6 to `RestartReload` and keep all wording about reload; nothing else in the plan changes except the doc sentences in Task 1.10/1.11 (they then say "reload", not "kickstart").

- [ ] **Step 1: Prepare the scratch environment.** `SCRATCH=$(mktemp -d)`; scratch `HOME=$SCRATCH/home` and `XDG_CONFIG_HOME=$SCRATCH/home/.config`; pick a free port (`python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])'`), never 8787. In the scratch home run `wt-model litellm set --url http://127.0.0.1:1 --api-key x` (serve refuses an unconfigured LiteLLM). Write token A to `$SCRATCH/home/.config/wt-model/server.token` with `umask 077; head -c 32 /dev/urandom | base64 > FILE`; keep B in a second file. Never `cat`, `echo` or print either value; read them into shell variables only inside a `curl -H @-` header read from stdin (`printf 'Authorization: Bearer %s\n' "$A" | curl -sS -o /dev/null -w '%{http_code}' -H @- URL/control/v1/ping`).
- [ ] **Step 2: Write a scratch plist** at `$SCRATCH/local.wt-model.scratch.plist`: Label `local.wt-model.scratch`, ProgramArguments `[$SCRATCH/wt-model, serve, --listen, 127.0.0.1:PORT, --token-file, FILE]`, `EnvironmentVariables` HOME and XDG_CONFIG_HOME pointing at the scratch home, `KeepAlive` true, stdout/stderr to `$SCRATCH/serve.log`. `launchctl bootstrap gui/$(id -u) PLIST`.
- [ ] **Step 3: Run the matrix and record each row as pass/fail with the HTTP codes (no token values):**
  1. ping with A is 200;
  2. overwrite the file with B: A still 200, B 401 (the token is read once);
  3. `launchctl bootout` + poll `launchctl print` until the label is gone + `launchctl bootstrap`: B 200, A 401, and no `Input/output error` from the bootstrap;
  4. overwrite with A again, then **plain `launchctl kickstart -k gui/$(id -u)/local.wt-model.scratch`** (no bootout): A 200, B 401. This is the row that decides `defaultRestartKind`;
  5. add `[gateway]` `subscription_passthrough = true` to the scratch `config.toml`, `kickstart -k`, and confirm the new process reads it: the ping body's `subscription_passthrough` field (`modelapi.Ping`; it is omitted when off) turns from absent to `true`. Do NOT use `wt-model gateway` / `gateway subscription` for this: they read the file (`runGatewayShow` uses `config.GatewaySettings`), not the running server, so they would pass whatever serve loaded. The body holds no secret; read it with the stdin-header curl of Step 1 and print only whether the field is present. This settles the #693 claim;
  6. close stdout mid-reload: run the bootout+bootstrap sequence in a subshell whose stdout is a closed pipe (`( ...; ) | true`-style, so the writes get SIGPIPE) and confirm the label is loaded again at the end;
  7. file at mode 0644, then empty: `kickstart -k` and observe the KeepAlive crash loop in `$SCRATCH/serve.log` (this is why Task 1.5 refuses before any step). Restore 0600 afterwards.
- [ ] **Step 4: Clean up.** `launchctl bootout gui/$(id -u)/local.wt-model.scratch`; `rm -rf $SCRATCH`; confirm `launchctl print gui/$(id -u)/local.wt-model.serve` is unchanged from before (the real agent was never touched).
- [ ] **Step 5: Decide.** All rows pass: keep `defaultRestartKind = RestartKickstart`. Row 4 or 5 fails: record it, set `defaultRestartKind = RestartReload` in Task 1.6, and use "reload" wording in Tasks 1.10/1.11. Keep the pass/fail table (no secrets) for the PR body. No commit in this task.

---

### Task 1.1: `tokenfile.CheckMode` and `tokenfile.Parse`, with `Load` refactored onto them

The service engine must validate a token file through the `modelsetup.FS` seam (tests cannot use `os.Stat`), so the validation moves out of `Load` into a pure function over `(path, perm, raw)`.

**Files:**
- Modify: `wt/internal/tokenfile/tokenfile.go` (the `Load` function; `Kind`, `Error` unchanged)
- Test: `wt/internal/tokenfile/tokenfile_test.go`

**Interfaces:**
- Consumes: existing `Kind` (`KindStat`, `KindRead`, `KindEmpty`, `KindLoose`), `Error{Path, Kind, Detail, Err}`.
- Produces: two pure functions.
  - `func CheckMode(path string, perm os.FileMode) error`: `nil`, or `*Error{Path: path, Kind: KindLoose, Detail: fmt.Sprintf("%04o", perm&0o777)}` when `perm&0o077 != 0` (the exact check and detail `Load` has today at `tokenfile.go:67`).
  - `func Parse(path string, perm os.FileMode, raw []byte) (string, error)`: `CheckMode` first, then the trimmed token, or `*Error{Path: path, Kind: KindEmpty}` when `strings.TrimSpace(string(raw))` is empty. Order is `CheckMode`, then empty, so a loose empty file reports loose.
  - Why two: today `Load` is `Stat`, loose check, and only THEN `ReadFile`: a group- or other-accessible file is never read, and a loose file the owner cannot read reports `KindLoose`, not `KindRead`. A `Load` that read first and checked after would change both. So `Load` becomes `Stat` (-> `KindStat`), `CheckMode`, `ReadFile` (-> `KindRead`), `Parse`; and the service engine does the same sequence through the `FS` seam (`Stat`, `tokenfile.CheckMode`, `ReadFile`, `tokenfile.Parse`). Read the current `Load` and keep every error text and its order byte-for-byte. Note: `Load` makes its `CheckMode` call once, ahead of `ReadFile` (that placement is what keeps a loose file unread); `Parse` then repeats the same check on the same `(path, perm)`, which cannot disagree. Add no guard, flag or second code path for that repeat.

- [ ] **Step 1: Write the failing tests** in `tokenfile_test.go`:
  - `TestParseMatchesLoad`: for a table of files written with `os.WriteFile` in `t.TempDir()` (0600 with `"tok\n"`, 0600 with `"  \n"`, 0644 with `"tok"`, 0640 empty), call `Load(path)` and `Parse(path, perm, raw)` with the same bytes and `perm` from `os.Stat`; assert the token strings are equal and the errors are both nil or both `errors.As(*Error)` with equal `Kind`, `Detail` and `Error()` text.
  - `TestParseLooseAndEmpty`: `Parse("/x/server.token", 0o644, []byte("tok"))` is `KindLoose` with `Detail == "0644"`; `Parse("/x/server.token", 0o600, []byte(" \n"))` is `KindEmpty`; `Parse("/x/server.token", 0o600, []byte("  abc \n"))` returns `"abc"` and nil; `Parse(..., 0o640, []byte(" "))` is `KindLoose` (loose wins); `CheckMode("/x", 0o600)` is nil and `CheckMode("/x", 0o604)` is `KindLoose` with `Detail == "0604"`.
  - `TestLoadNeverReadsALooseFile`: write a file with `os.WriteFile` and `os.Chmod(path, 0o204)` (loose, and the owner has no read bit); skip when `os.Geteuid() == 0`; `Load` returns an `*Error` of `KindLoose`, not `KindRead`. This pins that the refactor keeps the check before the read.
- [ ] **Step 2: Run to fail.** `go test ./internal/tokenfile -run 'TestParse(MatchesLoad|LooseAndEmpty)|TestLoadNeverReadsALooseFile'`. Expected: build failure `undefined: Parse` / `undefined: CheckMode`.
- [ ] **Step 3: Implement.** Add `CheckMode` and `Parse` with the signatures above in `tokenfile.go`; rewrite `Load` as `Stat` (error -> `KindStat`), `CheckMode`, `ReadFile` (error -> `KindRead`), then `return Parse(path, info.Mode().Perm(), raw)`. No behaviour or message change.
- [ ] **Step 4: Run to pass.** `go test ./internal/tokenfile` (the existing `TestTokenFileKindsAndLooseSentence` and `TestLoadStatErrorsKeepTheMissingDistinction` stay green) and the packages that call `tokenfile.Load`: `go test ./internal/modelserver ./internal/modelclient ./internal/servestate ./internal/modelmode ./internal/config`.
- [ ] **Step 5: Commit.** `git add wt/internal/tokenfile/tokenfile.go wt/internal/tokenfile/tokenfile_test.go`; message `refactor(tokenfile): CheckMode and Parse validate a token file from its mode and bytes (#790)` followed by the `Co-Authored-By: Claude Code <noreply@anthropic.com>` line.

---

### Task 1.2: `config.WriteFileDurable`, used by `modelmode.RealFS.WriteAtomic`

`config.WriteFileAtomic` has about 30 callers and no fsync; it stays untouched. The token, plist and config writer (`modelmode.RealFS.WriteAtomic`) must survive a power cut between the rename and the data reaching disk, because PR 2's rotation overwrites the only copy of the token.

**Files:**
- Modify: `wt/internal/config/config.go` (add beside `WriteFileAtomic`)
- Create: `wt/internal/config/durable_test.go`
- Modify: `wt/internal/modelmode/env.go` (`RealFS.WriteAtomic`)

**Interfaces:**
- Consumes: the existing `WriteFileAtomic` temp-file-then-rename shape (read it and mirror its temp naming, mode handling and cleanup).
- Produces: `func WriteFileDurable(path string, data []byte, perm os.FileMode) (err error)`: `WriteFileAtomic` plus `f.Sync()` before `Close`, and an fsync of the parent directory after `Rename` whose `EINVAL`/`ENOTSUP` errors are ignored (any other error is returned). No `modelmode.FS` interface change.

- [ ] **Step 1: Write the failing tests** in `durable_test.go`:
  - `TestWriteFileDurableWritesContentAndMode`: write `[]byte("v1\n")` with `0o600` into `t.TempDir()/sub/file` (the parent exists), read it back, assert content and `Mode().Perm() == 0o600`; write again with `0o644` content `v2` over it and assert both changed; a pre-existing file at 0644 written with perm 0600 ends at 0600.
  - `TestWriteFileDurableLeavesNoTempFile`: after a successful write, `os.ReadDir` of the parent shows only the target; after a failing one, it shows only what was there before. The failure is made by passing a path whose target is an existing DIRECTORY (`os.Mkdir(filepath.Join(dir, "target"))`, then `WriteFileDurable(that, ...)`: the final `Rename` of a file over a non-empty directory fails). Do not remove the parent first: like `WriteFileAtomic` (`config.go:1422`, which starts with `MkdirAll`), `WriteFileDurable` recreates a missing parent, so that setup cannot fail. Put a file inside the directory so the rename fails on every platform.
  - `TestWriteFileDurableMatchesWriteFileAtomicOnTheSameInput`: the same bytes, mode and a missing parent (`dir/a/b/file`) written through both end identical (content, `Mode().Perm()`, parent created), so the swap in `RealFS.WriteAtomic` changes durability only.
  - No test asserts the fsync call itself: it is not observable without a fault-injecting filesystem, and the plan does not fake one. The commit message says so. `go test ./internal/modelmode` (the existing `RealFS` write tests) must stay green with the writer swapped.
- [ ] **Step 2: Run to fail.** `go test ./internal/config -run TestWriteFileDurable`. Expected: `undefined: WriteFileDurable`.
- [ ] **Step 3: Implement** `WriteFileDurable` in `config.go` and change the last line of `RealFS.WriteAtomic` in `modelmode/env.go` to call it. Keep the rest of `RealFS.WriteAtomic` (it writes through symlinks; the symlink refusal is a plan-side check in PR 2, not a writer property).
- [ ] **Step 4: Run to pass.** `go test ./internal/config ./internal/modelmode ./internal/modelsetup ./internal/modeleditor` (the last two write through `RealFS` in their fake-free paths only; they must not change).
- [ ] **Step 5: Commit.** `git add wt/internal/config/config.go wt/internal/config/durable_test.go wt/internal/modelmode/env.go`; message `feat(config): WriteFileDurable fsyncs the file and its directory; the token writer uses it (#790)` plus the trailer line.

---

### Task 1.3: One shared endpoint builder, `servestate.Record.Endpoint`

Three places build a ping endpoint from a runtime record and they disagree. The restart wait (this PR), `token status` (PR 2) and the sessions reader share this one.

**Files:**
- Create: `wt/internal/servestate/endpoint.go`
- Create: `wt/internal/servestate/endpoint_test.go`
- Modify: `wt/internal/servestate/sessions.go` (the unexported `dialAddr` (line 82), `dialURL`, `dialURLTLS`, `pidAlive` (line 98) and the inline endpoint in `sessions()`, lines 45-56; `Sessions` keeps calling `sessions(ctx, r, PidAlive)`, and `sessions` keeps its `alive` parameter: `sessions_test.go` calls it at lines 223-344)
- Modify: `wt/internal/servestate/sessions_test.go` (call sites at lines 116 and 305)

**Interfaces:**
- Consumes: `servestate.Record` (`PID`, `Listen`, `TokenFile`, `Started`, `TLSCert`), `modelping.Endpoint`, `tlsfile.DialName`.
- Produces: `func DialAddr(listen string) string`, `func DialURL(listen string) string`, `func DialURLTLS(listen string) string`, `func PidAlive(pid int) bool` (the current unexported bodies, renamed and moved), and `func (r Record) Endpoint(token string) (modelping.Endpoint, error)`: plain http gives `Endpoint{URL: DialURL(r.Listen), Token: token}` (copy the field names from the current inline builder in `sessions()`); with `r.TLSCert != ""` it gives `URL: DialURLTLS(r.Listen)`, `CAFile: r.TLSCert`, `ServerName: tlsfile.DialName(leaf)`, `VerifyAt: r.Started`, and a leaf-parse failure is wrapped as today: `the model server's certificate named in its runtime record: ...`.

- [ ] **Step 1: Write the failing tests** in `endpoint_test.go`:
  - `TestRecordEndpointPlain`: `Record{Listen: "0.0.0.0:8787"}.Endpoint("tok")` has URL `http://127.0.0.1:8787` (the existing wildcard-to-loopback rule of `DialURL`) and no CA; `Record{Listen: "[::]:9000"}` and `Record{Listen: "127.0.0.1:8787"}` likewise.
  - `TestRecordEndpointTLS`: `cert, _ := tlstest.Gen(t, t.TempDir(), tlstest.Opts{})` (`wt/internal/tlstest`, the helper `sessions_test.go` already imports; the zero `Opts` names 127.0.0.1 and localhost), `Record{Listen: "127.0.0.1:8787", TLSCert: cert, Started: now}`: URL has scheme `https`, `CAFile == cert`, `ServerName` equals `tlsfile.DialName` of `tlsfile.LeafOf(cert)`, `VerifyAt` equals `Started`.
  - `TestRecordEndpointDialHelpers`: the existing wildcard table of `sessions_test.go` (`dialURL`, line 116; `dialURLTLS`, line 305) moves here under the exported names, so the rename loses no case.
  - `TestRecordEndpointNeverHoldsTheTokenInErrors`: `Record{TLSCert: "/nonexistent/cert.pem"}.Endpoint("SENTINEL-TOKEN-do-not-leak-0123456789abcdef")` errors, the error text contains `named in its runtime record` and does not contain the sentinel; same for a garbage PEM (a file of `not a pem` written to `t.TempDir()`).
- [ ] **Step 2: Run to fail.** `go test ./internal/servestate -run TestRecordEndpoint`. Expected: `undefined: ...Endpoint`.
- [ ] **Step 3: Implement.** Move the four helpers to `endpoint.go` under their exported names, add `Record.Endpoint`, make `sessions()` call `r.Endpoint(tok)`, and update `sessions_test.go` call sites to the new names. No behaviour change in `Sessions`.
- [ ] **Step 4: Run to pass.** `go test ./internal/servestate` (the existing `TestSessions*` must stay green unchanged in behaviour), then `go build ./...` from `wt/` to catch other callers of the old unexported names (there are none outside the package; if the compiler names one, rename it).
- [ ] **Step 5: Commit.** `git add wt/internal/servestate/endpoint.go wt/internal/servestate/endpoint_test.go wt/internal/servestate/sessions.go wt/internal/servestate/sessions_test.go`; message `refactor(servestate): one Record.Endpoint builder shared by sessions and the restart wait (#790)` plus the trailer line.

---

### Task 1.4: modelsetup seams: loaded arguments, plist arguments, record, sessions, pid liveness, signal shield

The engine needs to compare what launchd has loaded with what the plist now says, read the runtime record and the live client sessions, and shield itself during a reload. All are optional fields on `Env`, so existing tests and callers keep working.

**Files:**
- Modify: `wt/internal/modelsetup/env.go` (`LaunchdJob`, `realLaunchd.Print`, `Env`, `DefaultEnv`)
- Modify: `wt/internal/modelsetup/agent.go` (`AgentPlist`, `ParseAgentPlist`)
- Modify: `wt/internal/modelsetup/observe.go` (`AgentState`; extract `observePlatform` and `observeAgent` out of `Observe`, below)
- Modify: `wt/internal/modelmode/observe.go` (export `ConfigHome`, below)
- Modify: `wt/internal/modelsetup/fakes_test.go` (new fake knobs), tests in `env_test.go`, `agent_test.go`, `observe_test.go` (the existing `Observe` tests stay green unchanged), `wt/internal/modelmode/observe_test.go` (no existing test names `configHome`; the new `TestConfigHome` goes there)

**Interfaces:**
- Consumes: `servestate.Store`, `servestate.Record`, `servestate.Sessions`, `servestate.PidAlive` (Task 1.3). Today `Env` (`env.go`) has the fields FS, Launchd, Config, Net, Host, LiteLLM, Gateway, SetGateway, DesiredRoutes, TLSPair and the method `Mode()`; it has NO record, sessions, pid or shield seam, `LaunchdJob` is `{Loaded, Running, PID}` and `realLaunchd.Print` parses only `pid =`, and `AgentPlist` is `{Managed, Label, Binary, Listen, TokenFile}` (`ParseAgentPlist` builds its `ProgramArguments` slice internally and drops it). `Observe` (`observe.go`) reads the platform and the agent inline.
- Produces:
  - `LaunchdJob.Arguments []string`; `realLaunchd.Print` fills it through the new unexported `parseLaunchdPrint(out string) LaunchdJob` from the tab-indented `arguments = {` ... `}` block of `launchctl print gui/UID/LABEL` (one string per line between the braces, whitespace-trimmed; a parse failure or a missing block leaves it nil, which means unknown and is never a reason to reload). The existing `pid =`/`state =` parsing moves into `parseLaunchdPrint` unchanged.
  - `AgentPlist.Args []string` (the full `ProgramArguments`, set by `ParseAgentPlist`) and `AgentState.Args []string` copied from it.
  - `func observePlatform(env Env) Platform` and `func observeAgent(ctx context.Context, env Env, platform Platform) AgentState`, both lifted out of `Observe` with no behaviour change (platform: the `switch` on `GOOS`/`Launchd.Available`; agent: the plist read, `ParseAgentPlist`, the dangling-link check and the `Launchd.Print` job). `Observe` calls them and keeps everything else, including its own `env.Host.Home()` call for the tools block. `ObserveService` (Task 1.5) calls the same two, so the two observers cannot disagree.
  - `func ConfigHome(xdg, home string, herr error) string` in `modelmode` (an exported wrapper of the unexported `configHome`, `observe.go:284`: XDG_CONFIG_HOME with `~` expanded, else `~/.config`, else ""), with a test that `ConfigHome("", "/h", nil) == "/h/.config"`, `ConfigHome("/x", "/h", nil) == "/x"`, `ConfigHome("", "", errors.New("e")) == ""`. `ObserveService` and `SetupLockPath` then share the one rule.
  - `Env` fields (all optional; a nil one has the stated default so every existing caller and test keeps working): `Record servestate.Store` (a zero `Store` reads nothing); `Sessions func(ctx context.Context, r servestate.Record) (map[string]int, error)` (nil means `servestate.Sessions`: it reads the token itself from `r.TokenFile` through `tokenfile.Load` and dials with `Record.Endpoint`, so the engine passes no token into this seam, and the fake substitutes the whole call); `PidAlive func(pid int) bool` (nil means `servestate.PidAlive`); `Shield func() (release func())` (nil means a no-op shield). `DefaultEnv` sets `Record: servestate.Default()` and leaves the other three nil; `cmd/wt-model` sets `Shield` in Task 1.9.
  - fake knobs on `fakeEnv` (so Tasks 1.5-1.8 can set them; all in `fakes_test.go`):
    - `jobArgs map[string][]string`, copied into `fakeLaunchd.Print`'s `Arguments`.
    - `record servestate.Record` and `recordSeen bool`: `Env()` points `Env.Record` at a `servestate.Store{Path: filepath.Join(t.TempDir(), "serve.json")}` and writes the record there when `recordSeen` (a real file in a temp dir: `Store` is file-based and is not an interface). `f.setRecord(r servestate.Record)` rewrites it.
    - `onKickstart`/`onBootstrap func(f *fakeEnv)`, called after a successful `Launchd.Kickstart`/`Launchd.Bootstrap` is recorded: the restart tests use them to `setRecord` a record with a new pid and later `Started`, which is how "the new server started" is simulated.
    - `bootstrapFailFirst int`: the first N `Bootstrap` calls return an error (next to the existing `bootstrapErr`, which fails every call), for the retry test.
    - `sessionsReply map[string]int`, `sessionsErr error`, `sessionsCalls int` (wired into `Env.Sessions`), `pidsAlive map[int]bool` (wired into `Env.PidAlive`; a pid not in the map is alive), `shieldCalls`/`releaseCalls int` (wired into `Env.Shield`, each call also recorded in `f.calls` as `Shield` / `Shield.release` so order against `Launchd.Bootstrap` is assertable).
    - `files map[string][]byte`, `modes map[string]os.FileMode` and `modTimes` already exist and are what the existing tests set directly; add one helper `f.putFile(path string, content string, mode os.FileMode)` that sets all three, and use it in the new tests to place the token file, the managed plist (content from `RenderAgentPlist`) and `<home>/.wt-model.err.log`. Existing fake facts the new tests rely on: `Host.Sleep` advances `f.now` (the clock is `f.now`, `Host.Now()` is not recorded), `Net.Ping` records `Net.Ping <origin>` and appends each token to `pingTokens`, and `FS.WithLock` records `FS.Lock begin PATH` / `FS.Lock end PATH`.
    - `launchctlPrint` (a const holding the captured `launchctl print` fragment) for the parser test.
    - the fake `Sessions` (the `Env.Sessions` wiring above) appends the literal `Sessions` to `f.calls` on every call (and bumps `sessionsCalls`), so a test can compare its index with `FS.WriteAtomic`'s. `pingTokens` holds ONLY apply-time pings (`Net.Ping` from `ApplyService`'s wait and `ObserveTokenStatus`): `ObserveService` pings nothing and the `Sessions` seam takes no token, so a sessions read never adds an entry there.
    - Fake knob names, one each, used by every later task (Tasks 1.5-1.8 and 2.5 use exactly these; do not invent synonyms): existing and reused as they stand are `pingErr` (every `Net.Ping` fails with it), `pingErrs []error` (consumed one per ping before `pingErr` applies), `pingTokens`, `writeErr map[string]error`, `bootstrapErr`, `bootoutErr`, `loadedAfterBootout`, `onCall`, `dangling`, `rand` and `fileNames()`; new in this task are `jobArgs`, `record`/`recordSeen`/`setRecord`, `onKickstart`, `onBootstrap`, `bootstrapFailFirst`, `sessionsReply`, `sessionsErr`, `sessionsCalls`, `pidsAlive`, `shieldCalls`, `releaseCalls`, `putFile`. The retry test in Task 1.8 uses `bootstrapFailFirst` (a count), never a second counter knob.

- [ ] **Step 1: Write the failing tests.**
  - `env_test.go` `TestParseLaunchdArguments`: feed the real parser a captured `launchctl print` fragment (tab-indented, with `state = running`, `pid = 4242`, then `\targuments = {\n\t\t/usr/local/bin/wt-model\n\t\tserve\n\t\t--listen\n\t\t127.0.0.1:8787\n\t\t--token-file\n\t\t/h/.config/wt-model/server.token\n\t}`) and assert `Arguments` equals those six strings in order, `PID == 4242`, `Running`; a fragment with no `arguments` block gives nil `Arguments`. (Extract the parse into an unexported `parseLaunchdPrint(out string) LaunchdJob` so the test needs no launchctl.)
  - `agent_test.go` `TestParseAgentPlistKeepsProgramArguments`: a managed plist produced by the existing renderer parses with `Args` equal to its `ProgramArguments`, and `AgentState.Args` equals it after `Observe` with the fake env.
  - `observe_test.go` `TestObservePlatformAndAgentMatchObserve`: with the fake env in three states (darwin with a managed plist and a loaded job; non-darwin; darwin with no plist), `observePlatform(env)` and `observeAgent(ctx, env, platform)` return exactly `Observe(...).Platform` and `.Agent` (`reflect.DeepEqual`), which is what keeps `ObserveService` and `Observe` from drifting.
  - `modelmode` `TestConfigHome` (the three rows in Interfaces).
- [ ] **Step 2: Run to fail.** `go test ./internal/modelsetup -run 'TestParseLaunchdArguments|TestParseAgentPlistKeepsProgramArguments|TestObservePlatformAndAgentMatchObserve'` and `go test ./internal/modelmode -run TestConfigHome`. Expected: `undefined: parseLaunchdPrint`, `AgentPlist has no field Args`, `undefined: observePlatform`, `undefined: ConfigHome`.
- [ ] **Step 3: Implement** the fields, the two extractions, `ConfigHome` and the parser exactly as listed in Interfaces. Do not change `waitReady`, `Observe`'s other output or the Setup flow.
- [ ] **Step 4: Run to pass.** `go test ./internal/modelsetup ./internal/modelmode` (the whole packages: nothing existing may change; if a test pins the number of `Host.Home` calls, keep `Observe`'s own call and let `observeAgent` make one more, then fix the pin).
- [ ] **Step 5: Commit.** `git add wt/internal/modelsetup/env.go wt/internal/modelsetup/agent.go wt/internal/modelsetup/observe.go wt/internal/modelsetup/observe_test.go wt/internal/modelsetup/fakes_test.go wt/internal/modelsetup/env_test.go wt/internal/modelsetup/agent_test.go wt/internal/modelmode/observe.go wt/internal/modelmode/observe_test.go`; message `feat(modelsetup): loaded launchd arguments, record, sessions and shield seams (#790)` plus the trailer line.

---

### Task 1.5: `ServiceState` and `ObserveService`

Everything the plan needs, read once and with no side effect: the agent, the record, the token file as serve will load it, the live client sessions, and whether this process runs inside a session that uses this server.

**Files:**
- Create: `wt/internal/modelsetup/service.go`
- Create: `wt/internal/modelsetup/service_test.go`

**Interfaces:**
- Consumes: `observePlatform`/`observeAgent` (`AgentState`, `Platform`, Task 1.4), `modelmode.ConfigHome` (Task 1.4), `tokenfile.Parse` (Task 1.1), `Env.Record/Sessions/PidAlive` (Task 1.4), `servestate.Record`, `servestate.StaleError`, `modelping.UnauthorizedError`, `modelping.Clean`, `modelsetup.DefaultLocalTokenPath(configHome)` (`observe.go:390`).
- Produces: the types `ServiceOp`, `ServiceWant{Op, Reload, NoRestart}`, `SessionsOutcome`, `SessionsState{Outcome, Total, Models, Reason}`, `RecordState{Seen, Record, Err, Alive}`, `TokenFileState{Path, Exists, Problem, Kind, HasKind, Perm, ModTime, Fingerprint, Short}` (PR 1 leaves `Fingerprint` empty and `Short` false), `ServiceState{Platform, Agent, Record, Token, Sessions, InSession, Home, ConfigHome}`, `ServiceObserve struct{}`, `const ServiceLabel = AgentLabel`, `func ObserveService(ctx context.Context, env Env, o ServiceObserve) ServiceState`, unexported `readTokenFile(env Env, path string) TokenFileState` and `insideServerSession(getenv func(string) string, listen string) bool`.
  - `readTokenFile` reads only through `env.FS`, in `tokenfile.Load`'s order: `Stat` (error -> `KindStat`; a missing file sets `Exists = false`), `tokenfile.CheckMode(path, info.Mode().Perm())` (loose: the file is NOT read), `ReadFile` (error -> `KindRead`), `tokenfile.Parse` (empty -> `KindEmpty`). The token value is parsed, checked and dropped: it is never stored in the state, in `Problem` or in any error. `Problem` is one line with its way out: loose -> the `tokenfile` error's own text (`token file PATH is accessible by group or other (mode 0644); run 'chmod 600 PATH'`, which already holds the way out); empty -> `token file PATH is empty; run wt-model setup`; missing or unreadable -> `token file PATH does not exist; run wt-model setup` / `token file PATH: REASON; run wt-model setup` (the `tokenfile` text plus the way out; `wt-model setup` is what creates the local token today). `Perm` and `ModTime` come from the `Stat`.
  - `Token.Path` is the plist's `--token-file` (`Agent.TokenFile`, managed or not), else the record's `TokenFile`, else `DefaultLocalTokenPath`.
  - `RecordState.Alive` is `env.PidAlive(record.PID)` (nil `PidAlive` means `servestate.PidAlive`) and is false when no record was read.
  - Sessions outcome: no record read -> `SessionsNoServer`; a record whose pid is not alive -> `SessionsStale`; otherwise one call `env.Sessions(ctx, record)` (nil means `servestate.Sessions`, which reads the token from `record.TokenFile` itself through `tokenfile.Load`, dials with `Record.Endpoint`, and returns `*servestate.StaleError` for a dead pid): success -> `SessionsCounted` with `Total` (the sum) and `Models` (the map's keys, sorted); `errors.As(err, *servestate.StaleError)` -> `SessionsStale`; `errors.As(err, *modelping.UnauthorizedError)` -> `SessionsRefused` (the usual state after a hand rotation: the file changed, the running server still holds the old token); any other error (a dial or TLS failure, a timeout, a record token file that is loose or missing) -> `SessionsUnread` with `Reason` passed through `modelping.Clean` (one line, no control characters). The read happens inside `ObserveService`, before any change is possible; it is the only reader (`ApplyService` never reads sessions). `ObserveService` itself never holds the token: the seam owns it. (When the plist's and the record's token files differ and the server is alive, the plan refuses before any question, Task 1.6 rule 3, so the sessions reader's file and the plist's file are the same file whenever a question is asked.)
  - `InSession` is true when any of `WT_MODEL_URL`, `ANTHROPIC_BASE_URL`, `OPENAI_BASE_URL`, `OPENAI_API_BASE` (read via `env.Host.Getenv`) names the server's dial address: parse the value as a URL and compare its host:port with `servestate.DialAddr(listen)` and with the literal listen (so `http://127.0.0.1:8787`, `http://localhost:8787/v1` and `http://0.0.0.0:8787` count; a different port or host does not).

- [ ] **Step 1: Write the failing tests** in `service_test.go` (every case builds from `newFakeEnv(t)` and its new knobs). Every assertion on the fake's call record in this task is membership (a named call is present or absent) or the relative order of two named calls; none pins the whole call list, a call count or an index, so `ObserveService` may make an unrelated read later without breaking a test:
  - `TestServiceSessionsReadBeforeAnyChange`: with a managed loaded agent, a live record, `sessionsReply{"omlx/a": 2}`: `ObserveService` returns `SessionsCounted`, `Total 2`, and the fake's call record contains no `Launchd.Bootout`, `Launchd.Kickstart`, `Launchd.Bootstrap` or `FS.WriteAtomic` entries (observation is read-only).
  - `TestObserveServiceSessionsOutcomes`: table: `sessionsErr` a 401 (build it with `&modelping.UnauthorizedError{Addr: "x"}`) -> `SessionsRefused`; a dial error -> `SessionsUnread` with a non-empty one-line `Reason`; no record file -> `SessionsNoServer`; record present with `pidsAlive[pid]=false` -> `SessionsStale`.
  - `TestObserveServiceTokenFileProblems`: 0600 good file -> `Problem == ""`; 0644 -> `Problem` contains `chmod 600` and the path and `Kind == tokenfile.KindLoose` (and the fake's call record shows no `FS.ReadFile` of that path: a loose file is not read); missing -> `Exists == false` and a non-empty `Problem`; empty content -> `KindEmpty`.
  - `TestObserveServiceTokenPathPrecedence`: plist `--token-file` wins over the record's, which wins over the default.
  - `TestInsideServerSession`: table over the four variables and `127.0.0.1:8787`/`0.0.0.0:8787`/`[::]:8787` listens (matching and mismatching ports).
  - `TestServiceNeverPrintsTheToken` (sentinel, first half): put the sentinel in the fake token file, run `ObserveService`, and assert `fmt.Sprintf("%+v %#v", st, st)` does not contain it and no entry of the fake's call record contains it; `ObserveService` makes no ping (`pingTokens` is empty) and the token reaches only the fake file store, because the sessions seam (`Env.Sessions`) takes no token. The plan and apply halves of this test are extended in Tasks 1.6 and 1.7.
- [ ] **Step 2: Run to fail.** `go test ./internal/modelsetup -run 'TestServiceSessionsReadBeforeAnyChange|TestObserveService|TestInsideServerSession|TestServiceNeverPrintsTheToken'`. Expected: `undefined: ObserveService`.
- [ ] **Step 3: Implement** `service.go` per Interfaces. Use `env.Sessions` if non-nil, else `servestate.Sessions`; use `env.PidAlive` if non-nil, else `servestate.PidAlive`; `Platform` and `Agent` come from `observePlatform(env)` and `observeAgent(ctx, env, platform)` (Task 1.4); `Home` is `env.Host.Home()`; `ConfigHome` is `modelmode.ConfigHome(env.Host.Getenv("XDG_CONFIG_HOME"), home, herr)`, the rule `SetupLockPath`'s caller uses; `Record` comes from `env.Record.Read()` (`(Record, bool, error)`; a read error is stored in `RecordState.Err`).
- [ ] **Step 4: Run to pass.** `go test ./internal/modelsetup`.
- [ ] **Step 5: Commit.** `git add wt/internal/modelsetup/service.go wt/internal/modelsetup/service_test.go`; message `feat(modelsetup): ObserveService reads the agent, record, token file and client sessions (#790)` plus the trailer line.

---

### Task 1.6: `BuildServicePlan` (restart), `ServicePlan.Format`, new step kinds, goldens

A pure function of `ServiceState`; no I/O. Refusals are `*RefusalError` built with the existing `reason(fact, wayOut)`.

**Files:**
- Create: `wt/internal/modelsetup/serviceplan.go`
- Modify: `wt/internal/modelsetup/plan.go` (add `StepRotateToken`, `ActionRotateToken`, `ActionWaitNewServer`)
- Modify: `wt/internal/modelsetup/apply.go` (`stepLabel` only)
- Modify: `wt/internal/modelsetup/steplabel_test.go` (two assertions)
- Create: `wt/internal/modelsetup/serviceplan_test.go`, `wt/internal/modelsetup/testdata/service_restart_kickstart.golden`, `service_restart_reload.golden`, `service_restart_bootstrap.golden`

**Interfaces:**
- Consumes: `ServiceState` (Task 1.5), `modelmode.Step`, `modelmode.Plan.Format`'s "left alone and notes:" block shape, `reason`, `RefusalError`, `SetupLockPath`, `Platform`.
- Produces: `RestartKind` and its four constants, `const defaultRestartKind = RestartKickstart` (flip per Task 1.0 row 4), `Advice{Warning bool; Text string}`, `ServicePlan{Op, Steps, Notes, Advice, Question, Restart, TokenFile, Listen, PlistPath, Before struct{PID int; Started time.Time}, LockPath, LastPath}`, `func BuildServicePlan(st ServiceState, want ServiceWant) (ServicePlan, error)`, `func (p ServicePlan) Format() string`, `func serviceQuestion(clause, verb string) string` (unexported; the one question builder), `func RestartLastPath(configHome string) string` (`<configHome>/wt-model/restart-last.txt`), `func ServeCommand(listen, tokenFile string) string` (`wt-model serve --listen ADDR --token-file PATH`), `StepRotateToken` (`"rotate-token"`), `ActionRotateToken`, `ActionWaitNewServer` (`"wait-new-server"`); `stepLabel` maps `StepRotateToken` to `replace the token file` and `StepWait` with `ActionWaitNewServer` to `wait for the new wt-model`.
  - Fields `BuildServicePlan` fills: `Op` from `want`; `Listen` and `TokenFile` from `st.Agent` (the plist is authoritative for the next start); `PlistPath` from `st.Agent.PlistPath`; `Before` from `st.Record.Record` (`PID`, `Started`; zero when no record was seen); `LockPath` from `SetupLockPath(st.ConfigHome)`; `LastPath` from `RestartLastPath(st.ConfigHome)`. `want.NoRestart` is declared for PR 2's rotate and ignored by `OpRestart`; `want.Op == OpRotate` returns `*RefusalError` `rotate is not available yet` in PR 1 (PR 2 replaces that branch), so a `ServicePlan` for an op nothing builds yet cannot be applied.
  - Rules for `Op == OpRestart`, in this order (each refusal happens before any step exists):
    1. not darwin or no launchctl (`st.Platform`): refuse; when `Record.Seen && Record.Alive` the way out is `ServeCommand(record.Listen, record.TokenFile)`, else `wt-model setup`;
    2. no plist -> the same refusal; `Agent.Err != ""` (plist unreadable) -> refuse naming it;
    3. `Record.Seen && Record.Alive && (filepath.Clean(Record.Record.TokenFile) != filepath.Clean(Agent.TokenFile) || Record.Record.Listen != Agent.Listen)` -> refuse naming both pairs (`the running server was not started by the LaunchAgent: it uses LISTEN with TOKENFILE, the plist names LISTEN2 with TOKENFILE2`);
    4. `Token.Problem != ""` -> refuse with its way out;
    5. kind: not loaded -> `RestartBootstrap`; managed, loaded, and `(len(Job.Arguments) > 0 && !equal(Job.Arguments, Agent.Args)) || want.Reload` -> `RestartReload`; hand-written (`!Agent.Managed`), loaded -> `RestartKickstart` with a note `the plist is not managed by wt, so it is not re-read; only the running job is restarted`, and `want.Reload` on it is a refusal (`wt never boots out and bootstraps a plist it did not write`; way out: drop --reload); else `defaultRestartKind`;
    6. steps: Kickstart -> `[{Kind: StepKickstart, Detail: "restart the running job (launchctl kickstart -k)"}, {Kind: StepWait, Action: ActionWaitNewServer}]`; Reload -> `[StepBootout, {StepBootstrap, Path: plist}, wait]` plus `Advice{Warning: true, Text: "run this from a plain terminal; the server is unloaded for a moment"}`; Bootstrap -> `[{StepBootstrap, Path: plist}, wait]`;
    7. advice: `Sessions.Outcome == SessionsRefused` -> `Advice{Text: "the running server refuses the token in TOKENFILE — it was started before the file changed; restarting makes it read the new one"}`; `InSession` -> `Advice{Warning: true, Text: "this command is running inside a session that uses this server; its model requests fail until the server answers again — run it from a plain terminal"}` (never a refusal).
    8. `Question`, built by ONE unexported builder `serviceQuestion(clause, verb string) string` = `clause + "; " + verb + " anyway?"` that restart and rotate (Task 2.3) both call; restart passes the verb `restart`, rotate passes `replace the token and restart`, so only the verb differs between the two ops. Restart's sentences below are the exact outputs (no `[y/N]` suffix: `cli.AskOnTTY` appends ` [y/N] ` itself, as `wt-model stop`'s questions show): counted with N >= 1 -> clause `N client session(s) use wt-model and requests in flight are cut`, so `N client session(s) use wt-model and requests in flight are cut; restart anyway?`; counted with N == 0 -> clause `no client session uses wt-model; requests in flight are cut`, so `no client session uses wt-model; requests in flight are cut; restart anyway?`; `SessionsUnread` or `SessionsRefused` -> clause `wt-model is possibly in use: the running model server's client sessions could not be read`, so `wt-model is possibly in use: the running model server's client sessions could not be read; restart anyway?` (the wording of `wt-model stop`'s question at `cmd/wt-model/stop.go:515`, `<what> possibly in use: the running model server's client sessions could not be read%s; stop anyway?`, with the verb changed and the sessions named per style N7); `SessionsNoServer` or `SessionsStale` -> clause `no running wt-model server was found`, so `no running wt-model server was found; restart anyway?`. The clause is what Task 2.3's `restartShape.Clause` holds (the question without its `; VERB anyway?` tail). The reason for an unread count is not in the question (it is in the plan's advice line), so the question stays one line.
  - `Format` output: first line `restart wt-model in N steps:` (`1 step` when one; the same `plural(n, "step", "steps")` rule `modelmode.Plan.Format` uses at `modelmode/plan.go:107`: kickstart has 2 steps, reload 3, bootstrap 2), then one numbered line per step `  N. DETAIL` (the step's `Detail`, as `modelmode.Plan.Format` prints `s.Detail`), then the `left alone and notes:` block with `  - ` bullets in `modelmode.Plan.Format`'s shape (the advice texts and the hand-written-plist note, in plan order); ASCII only, deterministic (no map iteration, no time), no line starting upper-case (the golden harness's rule). The plan holds the plist path, listen and token-file path, never a token.

- [ ] **Step 1: Write the failing tests** in `serviceplan_test.go` (each builds a `ServiceState` literal; no env needed). One helper `baseServiceState()` returns the healthy base: `Platform{OK: true}`, `Agent` as `baseState().Agent` in `plan_test.go:54` (the constants `plAgentPath`, `plBinary`, `plLocalTok`, `plHome`, `plConfigHome`, `plSpec()` and `DefaultListen` are in that file and usable here, same package) with `Args` set to the six `ProgramArguments` `RenderAgentPlist(plSpec())` writes (`plBinary serve --listen DefaultListen --token-file plLocalTok`) and `Job{Loaded: true, Running: true, PID: 4123, Arguments: the same six}`, `Record` seen and alive with `Listen: DefaultListen` and `TokenFile: plLocalTok`, `Token{Path: plLocalTok, Exists: true}` with no `Problem`, `Sessions{Outcome: SessionsCounted, Total: 2}`, `ConfigHome: plConfigHome`; each test changes only what it is about.
  - `TestBuildServicePlanRestartKickstartWhenLoadedAndArgsMatch`: managed, loaded, `Job.Arguments == Agent.Args` -> `Restart == RestartKickstart`, steps are exactly kickstart then wait, no `StepBootout` anywhere.
  - `TestBuildServicePlanRestartReloadWhenPlistArgsDiffer`: loaded args differ -> `RestartReload`, steps bootout, bootstrap, wait, one warning advice containing `plain terminal`; `want.Reload` with equal args gives the same; empty `Job.Arguments` with `Reload` false stays kickstart (unknown never forces a reload).
  - `TestBuildServicePlanRestartBootstrapWhenNotLoaded`.
  - `TestBuildServicePlanRestartHandWrittenPlistKickstartOnlyWithNote`: unmanaged, loaded -> kickstart plus the note; `Reload: true` returns `*RefusalError`.
  - `TestBuildServicePlanRestartRefusesRecordPlistDisagreement`: record token file or listen differs -> refusal text names both, `Steps` empty.
  - `TestBuildServicePlanRestartRefusesLooseOrMissingTokenFileBeforeAnyStep`: `Token.Problem` set -> refusal text contains `chmod 600`, zero steps.
  - `TestBuildServicePlanRestartRefusesWithoutPlist`: no plist with a live record -> refusal text contains `wt-model serve --listen 127.0.0.1:8787 --token-file /h/.config/wt-model/server.token` (from the record); with no record it points at `wt-model setup`; not darwin likewise.
  - `TestBuildServicePlanRestartAdvice`: `SessionsRefused` -> the note text exactly as above with the token file path; `InSession` -> the warning text exactly as above and `err == nil`; `SessionsUnread` and `SessionsRefused` -> `Question` equals the `possibly in use` sentence above exactly; `SessionsCounted` with Total 3 -> `Question` equals `3 client session(s) use wt-model and requests in flight are cut; restart anyway?`; Total 0 and no server give their sentences; none of the five ends in `[y/N]`. Add `TestServiceQuestionJoinsClauseAndVerb`: `serviceQuestion("3 client session(s) use wt-model and requests in flight are cut", "restart")` equals the sentence above, and with the verb `replace the token and restart` it equals `3 client session(s) use wt-model and requests in flight are cut; replace the token and restart anyway?`.
  - `TestBuildServicePlanRotateIsNotPlannedYet` (interim: Task 2.3 deletes it when OpRotate becomes plannable): `ServiceWant{Op: OpRotate}` returns a `*RefusalError` whose text contains `rotate is not available yet` and no steps.
  - `TestServicePlanFormatMatchesTheGoldens`: for kickstart, reload and bootstrap, compare `Format()` with `testdata/service_restart_*.golden`. There is no shared golden helper: `plan_test.go` inlines the `os.Getenv("UPDATE_GOLDEN") != ""` rewrite in its own test (its map `goldenPlans` is at line 422, the rewrite at line 442). Write this test the same way, with its own `servicePlans(t)` map of name to plan, so `UPDATE_GOLDEN=1 go test ./internal/modelsetup -run TestServicePlanFormatMatchesTheGoldens` rewrites the three files. Check the three files in and read them: the first lines must be exactly `restart wt-model in 2 steps:` (kickstart), `restart wt-model in 3 steps:` (reload) and `restart wt-model in 2 steps:` (bootstrap).
  - `TestServicePlanFormatIsDeterministic`: format the same plan 20 times, one string; assert ASCII (`for _, r := range s { if r > 127 {...} }`) and that no line starts with an upper-case letter.
  - Extend `TestServiceNeverPrintsTheToken`: with the sentinel as the token file content, `Format()` and every `Steps[].Detail/Path/Value`, `Notes`, `Advice`, `Question` and the refusal error text contain no sentinel.
- [ ] **Step 2: Run to fail.** `go test ./internal/modelsetup -run 'TestBuildServicePlanRestart|TestServicePlanFormat|TestServiceNeverPrintsTheToken'`. Expected: `undefined: BuildServicePlan`.
- [ ] **Step 3: Implement** `serviceplan.go`, the three constants in `plan.go`, and the two `stepLabel` cases in `apply.go` (the existing `StepKickstart` label `restart the LaunchAgent` and the default wait label `wait for wt-model` are pinned by `TestStepLabelNamesWhatAWaitWaitsFor` and stay as they are; `ActionWaitNewServer` is a third case checked before the default). Add to `steplabel_test.go` one assertion each for `StepRotateToken` (`replace the token file`) and `ActionWaitNewServer` (`wait for the new wt-model`), and run `grep -rn 'StepKickstartLiteLLM\|StepKind' internal --include='*_test.go'` to confirm no existing test enumerates every step kind (none was found when this plan was written; if one appears, extend it). Generate the goldens with `UPDATE_GOLDEN=1 go test ./internal/modelsetup -run TestServicePlanFormatMatchesTheGoldens`, then read them before committing.
- [ ] **Step 4: Run to pass.** `go test ./internal/modelsetup` (the existing plan goldens and step-label tests must not change).
- [ ] **Step 5: Commit.** `git add wt/internal/modelsetup/serviceplan.go wt/internal/modelsetup/plan.go wt/internal/modelsetup/apply.go wt/internal/modelsetup/steplabel_test.go wt/internal/modelsetup/serviceplan_test.go wt/internal/modelsetup/testdata/service_restart_kickstart.golden wt/internal/modelsetup/testdata/service_restart_reload.golden wt/internal/modelsetup/testdata/service_restart_bootstrap.golden`; message `feat(modelsetup): BuildServicePlan for restart, with goldens (#790)` plus the trailer line.

---

### Task 1.7: `ApplyService` kickstart and bootstrap paths, and the new-server wait

**Files:**
- Create: `wt/internal/modelsetup/serviceapply.go`
- Create: `wt/internal/modelsetup/serviceapply_test.go`

**Interfaces:**
- Consumes: `ServicePlan` (Task 1.6), `Env.Launchd`, `Env.FS.WithLock`, `Env.Record`, `Env.PidAlive`, `Env.Net.Ping`, `servestate.Record.Endpoint` (Task 1.3) with the fallback below, `modelping.Classify`/`Clean`.
- Produces: `ServiceResult{Done []Step; Failed *Step; Err error; Warnings, Notes []string; Recovery string; Changed bool; PID int; Listen string; Started time.Time}`, `func ApplyService(ctx context.Context, env Env, p ServicePlan, progress func(string)) ServiceResult`, the tunables `var RestartTimeout = 120 * time.Second`, `RestartPoll = 500 * time.Millisecond`, `BootstrapRetryWindow = 45 * time.Second`, `BootstrapRetryEvery = time.Second`, and unexported `serviceEndpoint(listen string, token string) modelping.Endpoint` (the plain-http fallback used when the record cannot be read: `DialURL(listen)`; a zero `Env.Record` store reads nothing).
  - Algorithm that the tests do not fix (give it as the body): `env.FS.WithLock(p.LockPath, func)`; for each step in order, call `progress(stepLabel(step))` then run it. `StepKickstart`: `env.Launchd.Kickstart(ctx, AgentLabel, true)` and NO bootout; `Changed = true` the moment the call is issued, whether or not it returns an error. `StepBootstrap` (bootstrap path only; the reload path is Task 1.8): `env.Launchd.Bootstrap(ctx, step.Path)`. `StepWait` with `ActionWaitNewServer`: loop at `RestartPoll` (via `env.Host.Sleep`, so tests with the fake clock never really wait) until `RestartTimeout` passes on `env.Host.Now()`: read `env.Record.Read()` (`(Record, bool, error)`; a not-yet-written or unreadable record just means keep polling); the new server is seen when `rec.PID != p.Before.PID || rec.Started.After(p.Before.Started)`, and `env.PidAlive(rec.PID)` is true; then read the token file's CURRENT content through `env.FS` (a local string, never formatted), build `rec.Endpoint(tok)` (falling back to `serviceEndpoint(p.Listen, tok)` if `Endpoint` errors or no record), call `env.Net.Ping(ctx, ep)` (the `modelmode.Net` seam: it returns `(modelapi.Ping, modelping.Kind, string, error)`, and the fake records each token in `pingTokens`), and decide with the returned `error`. A healthy ping sets `PID`, `Listen`, `Started` on the result and returns success. Failures are three different texts, told apart in this order: `errors.As(err, *modelping.UnauthorizedError)` -> `the new wt-model answers but refuses the token in PATH`; `errors.As(err, *modelping.TLSTrustError)` -> `the new wt-model answers over TLS but its certificate is not trusted`; anything else (`modelping.Classify` reads it as `KindUnreachable`) -> `the new wt-model has not answered at ADDR`. `modelping.Classify` alone cannot make the TLS split: it has no TLS kind, and a `*TLSTrustError` classifies as `KindUnreachable`. The texts keep the `modelping.Clean`ed cause after a `: `. Poll again on every failure until the timeout; only the last failure's text is reported. At the timeout, if `rec.PID == p.Before.PID` and `env.PidAlive(p.Before.PID)`: `the old wt-model (pid N) is still shutting down and no new server has started; nothing was lost: wait, then run wt-model token status`; if a new pid exists but is not alive: `the new wt-model (pid M) exited at once` plus the last non-empty line of `<Home>/.wt-model.err.log` read through `env.FS` at `errLogPath(env, plan)`'s rule (`apply.go:424`: `<home>/.wt-model.err.log`; the plan carries no `Plan`, so call the same logic with `env.Host.Home()`), passed through `modelping.Clean` and capped at 200 runes; a missing or unreadable log adds nothing. Every error path sets `Err` and `Recovery`. The by-hand recovery strings are NOT reusable as they stand: `applyRun.recovery` (`apply.go:796`) is LiteLLM-plan state and `restartNote()` words a Setup apply. `ApplyService` builds its own two one-line recoveries from the plan: `to start it by hand: launchctl bootstrap gui/UID PLISTPATH` (not loaded) and `to restart it by hand: launchctl kickstart -k gui/UID/local.wt-model.serve` (loaded), UID from `env.Host.UID()` and the path from `p.PlistPath`; neither holds a token.

- [ ] **Step 1: Write the failing tests** in `serviceapply_test.go` (fake env; `RestartTimeout`/`RestartPoll` shrunk with `t.Cleanup` restore, like `ReadyTimeout` in the existing tests; the fake host `Sleep` advances the fake clock):
  - `TestApplyServiceKickstartIssuesOneKickstartAndNoBootout`: plan from a kickstart `ServiceState`; `f.onKickstart` calls `f.setRecord` with a new pid and a later `Started` (Task 1.4 knob); assert the fake call record has exactly one `Launchd.Kickstart` with `kill == true` and no `Launchd.Bootout`/`Launchd.Bootstrap`; `res.Err == nil`, `res.Changed`, `res.PID` equals the new pid.
  - `TestApplyServiceBootstrapPathStartsTheJob`: not-loaded plan issues one `Launchd.Bootstrap` of the plist path and waits.
  - `TestApplyServiceWaitNamesOldProcessStillShuttingDown`: the record never changes and the old pid stays alive: `res.Err` text contains `still shutting down` and `nothing was lost`, `res.Changed` is true.
  - `TestApplyServiceWaitNamesANewProcessThatExitedAtOnce`: the record changes but `pidsAlive[new] = false`, the fake err.log (`f.putFile(filepath.Join(f.home, ".wt-model.err.log"), "first\npanic: bad flag \x1b[31m\n\n", 0o644)`): `Err` contains `exited at once` and `panic: bad flag`, with control characters stripped.
  - `TestApplyServiceWaitClassifiesUnauthorizedTLSAndDown`: three subcases through the fake `Net.Ping` (`pingErrs`): an `UnauthorizedError` -> text contains `refuses the token`; `&modelping.TLSTrustError{Addr: "127.0.0.1:8787", Hint: "hint", Err: x509.UnknownAuthorityError{}}` -> `certificate is not trusted`; a dial error -> `has not answered`; the three texts are pairwise different.
  - `TestApplyServicePingUsesTheFilesCurrentToken`: fake token file content is the sentinel; assert `fake.pingTokens` has the sentinel (the seam receives it) and that `res`, `res.Err`, `res.Notes`, `res.Warnings`, `res.Recovery`, every `progress` line and every call-record entry other than `pingTokens`/the file store do not contain it. This is the apply half of the `TestServiceNeverPrintsTheToken` sentinel invariant.
  - `TestApplyServiceNeverReadsSessions`: `f.sessionsCalls` stays 0 through `ApplyService`; apply makes none (sessions are read once, in `ObserveService`).
- [ ] **Step 2: Run to fail.** `go test ./internal/modelsetup -run 'TestApplyService'`. Expected: `undefined: ApplyService`.
- [ ] **Step 3: Implement** `serviceapply.go` (kickstart, bootstrap and wait; the reload branch returns an explicit `not yet` error that Task 1.8 replaces, covered by no test in this task).
- [ ] **Step 4: Run to pass.** `go test ./internal/modelsetup`.
- [ ] **Step 5: Commit.** `git add wt/internal/modelsetup/serviceapply.go wt/internal/modelsetup/serviceapply_test.go`; message `feat(modelsetup): ApplyService kickstart, bootstrap and the new-server wait (#790)` plus the trailer line.

---

### Task 1.8: The hardened reload tail and `Control(ControlRestart)` on the engine

**Files:**
- Modify: `wt/internal/modelsetup/serviceapply.go` (the reload branch)
- Modify: `wt/internal/modelsetup/apply.go` (`Control`, `ControlRestart` case; `bootout()` is reused unchanged)
- Test: `wt/internal/modelsetup/serviceapply_test.go`, `wt/internal/modelsetup/apply_test.go` (`TestControlStartStopRestart`, around line 416)
- Test: `wt/internal/modeleditor/setup_tab_test.go` (only if a restart dep-call assertion changes)

**Interfaces:**
- Consumes: `Env.Shield`, the existing unexported `bootout(ctx, env, label)` (polls `launchctl print` until the label is gone, `BootoutTimeout`), `RestartLastPath`, `BootstrapRetryWindow`, `BootstrapRetryEvery`.
- Produces: the reload branch of `ApplyService` and `Control(ctx, env, ControlRestart)` reimplemented as `ObserveService` + `BuildServicePlan(st, ServiceWant{Op: OpRestart})` + `ApplyService(ctx, env, plan, nil)`, returning `res.Err` (or the refusal error when the plan refuses). `ControlStart` and `ControlStop` are unchanged. `R` keeps its one-keystroke UX and its `setupControlBlocked()` gate (it asks no question; the Setup tab's confirm flow does not run).
  - Reload algorithm (the order is the deliverable). `release := shield(env)` where `shield` is `env.Shield` or a no-op; `defer release()` is NOT used for the success path (see below), but `release` is called exactly once on every return path. Check `ctx.Err()` once, before anything changes (a cancelled `ctx` then refuses with nothing done). From here until the bootstrap is accepted or the window ends, EVERYTHING runs under `ctx2 := context.WithoutCancel(ctx)`: the `restart-last.txt` write, `bootout(ctx2, env, AgentLabel)` (its `Launchd.Print` polls and `Host.Sleep` take `ctx2`: with the caller's `ctx` a Ctrl-C during the poll would end the bootout early and strand the server unloaded) and the bootstrap retries. Steps: write `p.LastPath` with `state: bootout starting`; `bootout`; then bootstrap `env.Launchd.Bootstrap(ctx2, p.PlistPath)` every `BootstrapRetryEvery` (`env.Host.Sleep(ctx2, ...)`) until `BootstrapRetryWindow` passes on `env.Host.Now()`, any error being retryable until the window ends; on acceptance write `p.LastPath` with `state: bootstrapped, waiting for the new server`, call `release()`, and run the ordinary wait under the caller's `ctx`; if the window ends, write `p.LastPath` with the final state and the by-hand recovery (`launchctl bootstrap gui/UID PLIST`), set `Err`, `Recovery`, `Changed = true`, call `progress(Recovery)` so the recovery text is out BEFORE the shield drops (the spec lets a second Ctrl-C escape only once the recovery has been printed), then `release()`. If the bootout itself fails (`bootout` returns an error, which its own code returns only while launchd still lists the job or after the listing timeout), nothing was unloaded as far as is known: write `p.LastPath`, set `Err` and `Recovery` (`launchctl print gui/UID/local.wt-model.serve`, then the by-hand `bootstrap` line if it is gone), leave `Changed = false` (the driver exits 1: the server was not stopped) and `release()`; a bootout that timed out after being issued is the same case, because the job is still listed. `progress` is a plain `func(string)`, so a write error inside it cannot change the control flow here; the driver's `progress` swallows write errors (Task 1.9). `restart-last.txt` is written with `env.FS.WriteAtomic(p.LastPath, data, 0o600)` and holds only the state line, the plist path, the listen address and the recovery commands: no token, no environment.

- [ ] **Step 1: Write the failing tests** in `serviceapply_test.go`:
  - `TestApplyServiceReloadFinishesWhenContextCancelled`: reload plan with `f.loadedAfterBootout = 2` (Print reports the label loaded twice after the bootout, so the poll calls `Host.Sleep`); `f.onCall` cancels the context when it sees `Launchd.Bootout local.wt-model.serve`; assert the call record still contains `Host.Sleep` (the poll was not cut short), then `Launchd.Bootstrap` after the bootout, `res.Changed`, and `res.Err == nil` after the wait. A second subcase cancels BEFORE `ApplyService` is called: it changes nothing (no `Launchd.*` mutation in the call record) and `res.Err` is the context error.
  - `TestApplyServiceReloadFinishesWhenShieldedStdoutClosed`: pass a `progress` that writes each line to a closed `io.Pipe` and ignores the error (as the driver's does); assert bootstrap still happens, `shieldCalls == 1` and `releaseCalls == 1`, and `Shield.release` is recorded after `Launchd.Bootstrap` in the call record. Also: a cancelled-context-free run with a nil `Env.Shield` works (the no-op shield).
  - `TestApplyServiceReloadRetriesBootstrapThenWritesRestartLast`: `bootstrapFailFirst = 3` (the first three `Bootstrap` calls fail), `BootstrapRetryEvery`/`BootstrapRetryWindow` shrunk: assert 4 `Launchd.Bootstrap` calls and success; second subtest, `bootstrapErr` always set: after the window `res.Err != nil`, `res.Recovery` contains `launchctl bootstrap`, `FS` holds `RestartLastPath(configHome)` at mode 0600 whose content contains the recovery command and does not contain the sentinel token or `Authorization`, and a `progress` line containing `launchctl bootstrap` arrives BEFORE `Shield.release` in the recorded order (collect progress lines into the call record through a test `progress` that calls `f.rec`). Third subtest, the bootout itself fails (`bootoutErr` set and the job still loaded): `res.Err != nil`, no `Launchd.Bootstrap` attempted, `restart-last.txt` written, `Changed == false`.
  - `TestApplyServiceReloadWritesRestartLastOnSuccessToo`: the file exists after a good reload.
  - `TestControlRestartUsesTheServiceEngine`: with a managed loaded plist in the fake (the existing `TestControlStartStopRestart` fixture has none, so give it one: `f.putFile(plAgentPath, string(RenderAgentPlist(plSpec())), 0o644)`, a loaded `f.jobs[AgentLabel]` whose `Arguments` equal the plist's, a 0600 token file at `plLocalTok`, and a live record written with `f.setRecord`; note `plAgentPath` is the wt-model agent's plist, not the LiteLLM `f.plistPath`), `Control(ctx, env, ControlRestart)` issues one `Launchd.Kickstart` and no `Launchd.Bootout`; with no plist it returns an error that is a `*RefusalError`. Remove the bare-kickstart restart assertion from `TestControlStartStopRestart` and keep its start and stop cases.
- [ ] **Step 2: Run to fail.** `go test ./internal/modelsetup -run 'TestApplyServiceReload|TestControlRestartUsesTheServiceEngine'`. Expected: the reload tests fail on the `not yet` error; `TestControlRestartUsesTheServiceEngine` fails because `Control` still kickstarts bare.
- [ ] **Step 3: Implement** the reload branch and the `Control` rewiring as in Interfaces; update `Control`'s doc comment (`apply.go:454-457`, "Restart is kickstart -k") and `TestControlStartStopRestart`'s comment (`apply_test.go:415`) to say restart goes through the service engine. The Setup tab's `Env` leaves `Shield` nil (a TUI cannot hold a signal shield: its keys, not signals, are its input), so the reload there relies on `context.WithoutCancel` alone; the doc line in Task 1.11 says to run a reload from a plain terminal. If `modeleditor/setup_tab_test.go` asserts the exact `Control(ControlRestart)` call sequence it keeps passing (the dep seam is unchanged); run it to see.
- [ ] **Step 4: Run to pass.** `go test ./internal/modelsetup ./internal/modeleditor`.
- [ ] **Step 5: Commit.** `git add wt/internal/modelsetup/serviceapply.go wt/internal/modelsetup/apply.go wt/internal/modelsetup/serviceapply_test.go wt/internal/modelsetup/apply_test.go wt/internal/modeleditor/setup_tab_test.go`; message `feat(modelsetup): hardened reload tail; the Setup tab's R restarts through the engine (#790)` plus the trailer line.

---

### Task 1.9: `wt-model restart`, the non-TTY plan driver and its seams

**Files:**
- Modify: `wt/cmd/wt-model/seams.go` (the `host` seam struct and `newHost`)
- Modify: `wt/cmd/wt-model/setup.go` (`setupEnv`)
- Create: `wt/cmd/wt-model/serviceplan.go`
- Create: `wt/cmd/wt-model/restart.go`
- Modify: `wt/cmd/wt-model/main.go` (`rootCmdOver`, next to `stopCmd`)
- Modify: `wt/cmd/wt-model/helpers_test.go` (`testHost`)
- Create: `wt/cmd/wt-model/service_fakes_test.go` (the cmd-level double, below)
- Modify: `wt/cmd/wt-model/help_test.go` (`wtModelCommandFloor` 34 -> 35)
- Create: `wt/cmd/wt-model/restart_test.go`

**Interfaces:**
- Consumes: `modelsetup.ObserveService/BuildServicePlan/ApplyService/ServiceWant/ServiceResult` (Tasks 1.5-1.8), `servestate.Store`, `cli.NoTerminalRefusal(err, "--yes", ...)`, `cli.Declined(...)`, `exitcode.New(code, err, false)`, `h.realConfirmRemove`, `h.setupEnv`, the `stopCmd`/`confirmStop` shape in `stop.go` as the template for flags, `Long` and `Example`.
- Produces:
  - seams `confirmChange func(question string) (bool, error)` (real: `h.realConfirmRemove`, which asks on `/dev/tty` through `cli.AskOnTTY`, appends ` [y/N] ` itself and returns `cli.ErrNoTerminal` with no terminal) and `serviceEnv func() modelsetup.Env` (real: `h.setupEnv`), one approval seam shared by restart now and by rotate/copy-to later. Both are set in `newHost()` (`seams.go:183`) and replaced in `testHost()`: `confirmChange` returns `false, errors.New("confirmChange not stubbed in this test")`; `serviceEnv = h.setupEnv` (it fails closed under tests already: `DefaultEnv`'s launchctl seam refuses in a test binary).
  - the cmd test double, `service_fakes_test.go`. The `fakeEnv` of `internal/modelsetup/fakes_test.go` is unexported and in `_test.go` files, so `cmd/wt-model` tests cannot use it; and `rootCmdWith` (what `execWTModel` uses) passes the ZERO `serveRuntime`, whose empty `servestate.Store` reads and writes nothing. So the double is its own, small, and mostly real: `type serviceFakes struct`, built by `newServiceFakes(t *testing.T) *serviceFakes`, which
    - makes `f.home := t.TempDir()` and under it writes REAL files: a managed plist at `f.home/Library/LaunchAgents/local.wt-model.serve.plist` from `modelsetup.RenderAgentPlist(modelsetup.AgentSpec{Binary: f.home + "/bin/wt-model", Listen: modelsetup.DefaultListen, TokenFile: f.tokenFile, Path: "/usr/bin", Home: f.home})`, a token file at `f.home/.config/wt-model/server.token` holding the sentinel `SENTINEL-TOKEN-do-not-leak-0123456789abcdef` at mode 0600, and a live `serve.json` through `f.store := servestate.Store{Path: f.home + "/.config/wt-model/serve.json"}` (`PID: 4242`, `Listen: DefaultListen`, `TokenFile: f.tokenFile`, `Started: f.now`);
    - builds `f.Env() modelsetup.Env` as `base := modelsetup.DefaultEnv()` with `FS` left real (`modelsetup.realFS` guards only its MUTATING calls: they refuse any path outside `os.TempDir()` in a test binary, which `f.home` is inside; its reads, `ReadFile`, `Stat`, `Lstat` and, from Task 2.2, `Readlink`, are unguarded). So every cmd-level test, here and in Task 2.7, builds its fixtures as real files under `f.home` (`t.TempDir()`), symlinks included (`os.Symlink`); there is no fake FS in `cmd/wt-model`. Task 2.7 adds the `Scan` override to this double, and overrides by embedding the real value and shadowing methods: `Launchd` (all five methods; `Available` true, `Print` returns `LaunchdJob{Loaded: true, Running: true, PID: <current record pid>, Arguments: the six ProgramArguments}`, `Kickstart`/`Bootstrap`/`Bootout` append `Launchd.Kickstart kill=true` / `Launchd.Bootstrap PLIST` / `Launchd.Bootout` to `f.calls` and a successful `Kickstart`/`Bootstrap` runs `f.onStart()`, which by default writes a new record into `f.store` with `PID: 4243` and `Started: f.now.Add(time.Second)`), `Net` (only `Ping`: it appends `ep.Token` to `f.pingTokens` and returns `f.pingErr` or a healthy `modelapi.Ping`), `Host` (`Home`, `Getenv` from the map `f.env` (so a test sets `WT_MODEL_URL`), `GOOS` "darwin", `UID` 501, `Now` and `Sleep` on the fake clock `f.now`, as `fakeHost` does), and the function fields `Sessions` (returns `f.sessions`/`f.sessionsErr`), `PidAlive` (from `f.pidsAlive`, default alive) and `Shield` (counts `f.shieldCalls`/`f.releaseCalls`, recording `Shield` and `Shield.release` in `f.calls`);
    - sets the four shrunk tunables (`modelsetup.RestartTimeout`, `RestartPoll`, `BootstrapRetryWindow`, `BootstrapRetryEvery`) with `t.Cleanup` restores;
    - offers `f.use(h *host)`, which sets `h.serviceEnv = f.Env` and `h.confirmChange` to a recorder (`f.questions`, answered from `f.answer`/`f.answerErr`), and `f.exec(t, h, args...) (stdout, stderr string, err error)` and `f.execStderr(t, h, errOut io.Writer, args...)`, which mirror `execWTModel` (`helpers_test.go:123`) but build the tree with `rootCmdOver(fakeDeps, h, serveRuntime{Record: f.store})` so the record store is the double's. Exit codes are read with `exitcode.Of(err)` and a returned error's text with `err.Error()`: `execWTModel` does not print the returned error to stderr, so no test asserts a returned error on stderr.
  - `setupEnv` also sets `env.Shield` (real: `signal.Notify` on a buffered channel drained by a goroutine for SIGINT, SIGTERM, SIGHUP and SIGPIPE; `release` is `signal.Stop` plus closing the goroutine) and `env.Record = servestate.Default()` only when unset.
  - ```go
    type serviceRun struct {
    	Want    modelsetup.ServiceWant
    	DryRun  bool
    	Yes     bool
    	Success func(out io.Writer, r modelsetup.ServiceResult)
    }
    func (h *host) runServicePlan(cmd *cobra.Command, rec servestate.Store, run serviceRun) error
    ```
    Flow: `env := h.serviceEnv(); env.Record = rec` (the store the command was registered with: `rt.Record`); `st := ObserveService`; `plan, err := BuildServicePlan` (refusal -> `exitcode.New(1, err, false)`); print each `Advice` on stderr as `wt-model: warning: TEXT` or `wt-model: note: TEXT` (N1/M4), each through the same write-error-swallowing writer as the progress lines; print `plan.Format()` on stdout; `DryRun` returns nil having changed nothing; unless `Yes`: `ok, err := h.confirmChange(plan.Question)`; an error goes through `cli.NoTerminalRefusal(err, "--yes", "nothing was changed")` (exit 3), `!ok` is `cli.Declined("nothing was changed")` (exit 3); `ApplyService` with a `progress` that writes `wt-model: ...` lines to stderr through a writer that swallows write errors (a closed pipe must not stop the reload); map: `Err == nil` -> nil then `run.Success`; `Err != nil && Changed` -> `exitcode.New(2, ..., false)`; `Err != nil && !Changed` -> `exitcode.New(1, ..., false)`; a non-empty `Recovery` is printed on stderr as `wt-model: note: RECOVERY` before the error is returned (never after: the returned error is what main reports as the one `wt-model:` line, `exitcode.Report`).
  - `func restartCmd(h *host, rec servestate.Store) *cobra.Command`: `Use: "restart"`, `Args: cobra.NoArgs`, a `Short`, `Long` that says what it does, that the default is one `launchctl kickstart -k` (no unloaded window) and that `--reload` and a changed plist take the bootout/bootstrap path (run it from a plain terminal), plus an exit table: `0 restarted and answering (or --dry-run)`, `1 could not start (no agent, not macOS, the running server is not the agent's, a bad token file, a bad flag)`, `2 the restart was issued but the new server did not answer in time`, `3 approval missing or declined`; `Example` with `wt-model restart --dry-run` first and then `wt-model restart --yes`; flags `--dry-run`, `--yes`, `--reload` (kebab-case, each with a `Usage`). `Success` prints `wt-model: restarted: pid N, listening ADDR` on stdout. Registered in `main.go` beside `stopCmd`.

- [ ] **Step 1: Write the failing tests** in `restart_test.go`, every one over `f := newServiceFakes(t); h := testHost(); f.use(h)` and `f.exec(t, h, "restart", ...)`. A returned error is asserted through `exitcode.Of(err)` and `err.Error()`; stdout and stderr only for what the command itself writes:
  - `TestRestartDryRunChangesNothing`: `restart --dry-run`: `err == nil`, stdout starts with `restart wt-model in 2 steps:`, `f.calls` holds no `Launchd.Kickstart`, `Launchd.Bootout` or `Launchd.Bootstrap`, the token file and plist bytes are unchanged, `f.questions` is empty.
  - `TestRestartYesSkipsTheQuestion`: `restart --yes`: `err == nil`, `f.questions` empty, `f.calls` has exactly one `Launchd.Kickstart kill=true` and no `Launchd.Bootout`, stdout ends with `wt-model: restarted: pid 4243, listening 127.0.0.1:8787`.
  - `TestRestartAsksThenActs`: no `--yes`, `f.answer = true`: the one recorded question is `2 client session(s) use wt-model and requests in flight are cut; restart anyway?` (with `f.sessions = {"omlx/a": 2}`) and the kickstart follows it in `f.calls` order (record the question into `f.calls` too).
  - `TestRestartNoTerminalIsExit3`: `f.answerErr = cli.ErrNoTerminal`: `exitcode.Of(err) == 3`, `err.Error()` contains `approval missing: pass --yes (there is no terminal to ask); nothing was changed`, `f.calls` has no launchd mutation.
  - `TestRestartDeclinedIsExit3`: `f.answer = false`: `exitcode.Of(err) == 3`, `err.Error()` equals `approval missing: declined; nothing was changed`.
  - `TestRestartExit2WhenNewServerNeverAnswers`: `f.onStart = func() {}` (the record never changes), `modelsetup.RestartTimeout` shrunk: `exitcode.Of(err) == 2`, `err.Error()` contains `still shutting down`, stderr contains `wt-model: note: ` followed by the by-hand restart line, and no sentinel.
  - `TestRestartExit1OnRefusal`: remove the plist file: `exitcode.Of(err) == 1`, `err.Error()` contains `wt-model serve --listen` (the record is live, so the reproducing command is named) and `f.calls` is empty.
  - `TestRestartWarnsInsideASession`: `f.env["WT_MODEL_URL"] = "http://127.0.0.1:8787"`: stderr contains `wt-model: warning: this command is running inside a session that uses this server`; with `--dry-run` it still returns nil (a warning never refuses).
  - `TestRestartRefusedTokenIsANoteNotAnError`: `f.sessionsErr = &modelping.UnauthorizedError{Addr: "127.0.0.1:8787"}`: stderr contains `wt-model: note: the running server refuses the token in ` plus the token file path plus ` — it was started before the file changed; restarting makes it read the new one`, and the run still succeeds with `--yes`.
  - `TestRestartStopsAtAClosedStderr`: `f.execStderr(t, h, errOut, "restart", "--yes")` with `pr, pw := io.Pipe(); pr.Close()` and `errOut = pw` (every stderr write fails): `err == nil` and the kickstart still happened (the writer swallows errors).
  - `TestRestartNeverPrintsTheToken`: the sentinel is the token file content; stdout and stderr of a successful `--yes` run, a refused run (plist removed), an exit 2 run and a dry run contain no sentinel, nor does any `err.Error()`, any `f.calls` entry or `f.questions`; `f.pingTokens` holds it (the seam receives it) and nothing else does.
  - `TestRestartErrorsReportAsOneLine`: for the refused and the exit 2 runs, `exitcode.Report("wt-model", err, &buf)` writes exactly one line starting `wt-model: ` (the error; notes and warnings printed before it use `wt-model: note:`/`warning:` on stderr and are not counted), no `Error:` and no `Usage:`, and returns the code.
  - `TestRealShieldSwallowsHupAndPipeUntilReleased` (in `restart_test.go`, no fakes): `release := realShield()` (the function `setupEnv` installs as `env.Shield`); `syscall.Kill(os.Getpid(), syscall.SIGHUP)` and the same with `SIGPIPE`; the test is still running afterwards (a default-action SIGHUP would end the test binary); `release()` twice does not panic. SIGINT and SIGTERM go through the same `signal.Notify` call and are not sent: `go test` and the sharding runner (`bin/go-test-sharded`) use them on the test process.
  - `TestRestartHelp`: `restart --help` contains `--dry-run`, `--yes`, `--reload`, the four exit codes (`0`, `1`, `2`, `3` lines) and `plain terminal`; `help_test.go`'s `wtModelCommandFloor` is 35 (34 + `restart`), and `TestWtModelHelpNamesNoOldCommand`'s walk (`staleNameRE`) passes over it.
- [ ] **Step 2: Run to fail.** `go test ./cmd/wt-model -run 'TestRestart'`. Expected: `unknown command "restart"` / `undefined: restartCmd`.
- [ ] **Step 3: Implement** the seams, `setupEnv` additions, `serviceplan.go`, `restart.go`, the `main.go` registration, the `testHost` stubs and the floor bump. The help walk in `help_test.go` (`staleNameRE`, `staleHelpHits`) covers the new command's `Long` and `Example`: they must not name an old `wt <admin command>` spelling. Define `realShield() func()` (a function value in `setup.go`, returned release-once-safe with `sync.Once`) so the signal test can call it without building an `Env`.
- [ ] **Step 4: Run to pass.** `go test ./cmd/wt-model` (the full package) and `go test ./internal/depcheck` (the new command adds no import of `internal/modelclient` or `internal/cleanup`).
- [ ] **Step 5: Commit.** `git add wt/cmd/wt-model/seams.go wt/cmd/wt-model/setup.go wt/cmd/wt-model/serviceplan.go wt/cmd/wt-model/restart.go wt/cmd/wt-model/main.go wt/cmd/wt-model/helpers_test.go wt/cmd/wt-model/help_test.go wt/cmd/wt-model/service_fakes_test.go wt/cmd/wt-model/restart_test.go`; message `feat(wt-model): restart, one atomic kickstart with a plan, a question and a wait (#790)` plus the trailer line.

---

### Task 1.10: Move the user-facing restart hints to `wt-model restart` (only after Task 1.0 passes)

If Task 1.0 row 4 or 5 failed, this task keeps "reload" wording and says `wt-model restart --reload` where it would say `wt-model restart`; the plan otherwise stands. Row 5 is the one that matters here: the old hints said a kickstart does not make serve re-read `[gateway]` (#693), and `wt-model restart` is a kickstart by default, so these texts are true only if the live check showed the new process answers with the switched `subscription_passthrough`.

**Files:**
- Modify: `wt/cmd/wt-model/gateway.go`: `restartHint` (line 98) and its doc comment (lines 92-97, which still say "A kickstart is not offered"), and the two `Long` strings (lines 28-32 `gateway`, lines 50-54 `gateway subscription`)
- Modify: `wt/cmd/wt-model/gateway_test.go`: replace `TestGatewayRestartHintIsBootoutAndBootstrap` (line 151) and delete its helper `noKickstartAdvice` (line 182; used nowhere else)
- Modify: `wt/internal/modeleditor/setup_tab.go` (`gatewayRestartText` and its comment, lines 608-618), `wt/internal/modeleditor/setup_view.go` (`gatewayRestartAfter`, `gatewayRestartPrompt`, lines 202-217; their one caller of the prompt is line 414)
- Modify (tests that pin the old text): `wt/internal/modeleditor/setup_gateway_advice_test.go` (`TestGatewayRestartAdviceFollowsMode`) and `wt/internal/modeleditor/setup_tab_test.go` line 1766 (`TestSetupTabGatewayKeyTogglesTheSwitch` requires the status to contain `"bootout", "bootstrap"` and not `kickstart`; its comment at lines 1734-1735 says "bootout/bootstrap ... (never kickstart)")
- Modify: `wt/cmd/wt-session/models.go` (`pingHint`, line 258, and its doc comment, lines 250-254, which say "a kickstart of local.wt-model.serve"); `os` stays imported (`os.Getenv` at lines 200 and 230)
- Test: `wt/cmd/wt-session/models_test.go` (`TestUnreachableLocalServerNamesTheFix`, line 749, its comment at 741-744 and the `want` at line 753)
- Left alone on purpose: `wt/internal/modelsetup/apply.go` `applyRun.recovery` (lines ~802-839) and `restartNote()` (their tests, `apply_test.go:693,1030,1148`, pin the by-hand `launchctl` fallbacks, which stay correct when `wt-model` itself is what failed), and `wt/internal/modeleditor/setup_litellm_test.go:384` (a fake `Recovery` string)

**Interfaces:**
- Consumes: the `restart` command (Task 1.9) and the engine's `Control(ControlRestart)` behind the Setup tab's `R` key (`setup_tab.go:885`; Task 1.8 makes `R` the same kickstart-or-reload).
- Produces (exact new texts):
  - `restartHint()` returns `restart wt-model serve for it to take effect: run 'wt-model restart'` (no uid, no label, no plist path: `restartHint` is the only user of `os` and `modelsetup` in `gateway.go` (lines 99-101), so drop both imports and run `go build ./cmd/wt-model`).
  - `gateway` `Long`, lines 28-32, becomes: `...so a change takes effect when wt-model serve is restarted: run 'wt-model restart'.` (the sentences "bootout, then bootstrap ('wt-model setup', x then s; or the launchctl commands 'wt-model gateway' prints)" and "A kickstart does not do it." are deleted). `gateway subscription` `Long`, lines 50-54, becomes: `serve must be restarted for the change to take effect: run 'wt-model restart' (or press R in 'wt-model setup'). The Setup tab's g key writes the same switch.` (re-wrapped at the file's width; "a bootout then a bootstrap ... not a kickstart" is deleted). Neither names `launchctl`, `bootout` or `kickstart`, and `help_test.go`'s `staleNameRE` walk still passes (`wt-model restart` is not an old `wt` spelling).
  - `gatewayRestartText(modelmode.ModeLocal)` returns `serve must be restarted: press R (or run wt-model restart)`; for `ModeRemote` and `ModeNative` it returns `serve must be restarted: run wt-model restart on the host`. `R` and `x`/`s` work only in local mode, so the non-local wording names the command and not the keys (it says no `launchctl`). Update the function's comment (it says "bootout and a bootstrap (x then s here), never a kickstart (#693)").
  - `gatewayRestartAfter`: local `restart serve after (R, or wt-model restart)`; non-local `restart serve after (wt-model restart on the host)`. `gatewayRestartPrompt`: local `R here, or wt-model restart`; non-local `wt-model restart on the host; R works only in local mode`. The status row built at `setup_view.go:229` and the prompt at `:414` must still fit 80 columns at 24 rows (the existing width check in `TestSetupTabGatewayKeyTogglesTheSwitch` pins it; the longest new text is the non-local prompt).
  - `pingHint` local text: `local mode: start it with wt-model setup or run wt-model restart`; its doc comment says "`wt-model setup` or `wt-model restart`" instead of "a kickstart of local.wt-model.serve for this user".

- [ ] **Step 1: Write the failing tests.**
  - `cmd/wt-model/gateway_test.go`: replace the old test with `TestGatewayRestartHintNamesWtModelRestart`. It reads the same four outputs as the old one (`gateway` show, `gateway subscription on` write, `gateway --help`, `gateway subscription --help`). Each of the four must contain `wt-model restart` and none may contain `bootout`, `bootstrap`, `kickstart`, `launchctl` or `x then s`; show and write must contain exactly the `restartHint()` string; `restartHint()` equals `restart wt-model serve for it to take effect: run 'wt-model restart'`.
  - `setup_gateway_advice_test.go`: local `gatewayRestartText`, `gatewayRestartAfter` and `gatewayRestartPrompt` contain `R` and `wt-model restart`; for remote and native each of the three contains `wt-model restart` and does not contain `press R`, `x then s`, `launchctl`, `bootout` or `bootstrap` (the prompt may say `R works only in local mode`: assert on `press R` and on `R here`, not on a bare `R`); update the file's comment (it says "x then s is advised only where those keys work").
  - `setup_tab_test.go:1766`: the status words become `"subscription passthrough " + word, "was " + was, "/h/backups/b1", "wt-model restart"` (the word `R` is a local-mode key and `fullState()` is local), and the following `kickstart` negative stays; edit the comment at 1734-1735 to say "the `wt-model restart` advice".
  - `cmd/wt-session/models_test.go:753`: `want := "run wt-model restart"` (no uid any more, so the `fmt.Sprintf` goes; `os` has 24 other uses in that test file and stays); also assert `msg` does not contain `launchctl`.
- [ ] **Step 2: Run to fail.** `go test ./cmd/wt-model -run TestGatewayRestartHint`; `go test ./internal/modeleditor -run 'TestGatewayRestartAdvice|TestSetupTabGatewayKeyTogglesTheSwitch'`; `go test ./cmd/wt-session -run TestUnreachableLocalServerNamesTheFix`. Expected: assertion failures on the old texts (the first command first fails to compile if `noKickstartAdvice` is deleted before the old test is: delete both in the same edit).
- [ ] **Step 3: Implement** the text changes above and nothing else.
- [ ] **Step 4: Run to pass.** `go test ./cmd/wt-model ./internal/modeleditor ./cmd/wt-session` and `go test ./internal/modelsetup` (its pinned recovery texts must be untouched).
- [ ] **Step 5: Commit.** `git add wt/cmd/wt-model/gateway.go wt/cmd/wt-model/gateway_test.go wt/internal/modeleditor/setup_tab.go wt/internal/modeleditor/setup_view.go wt/internal/modeleditor/setup_gateway_advice_test.go wt/internal/modeleditor/setup_tab_test.go wt/cmd/wt-session/models.go wt/cmd/wt-session/models_test.go`; message `fix(wt-model): restart hints name wt-model restart (#790)` plus the trailer line.

---

### Task 1.11: Docs: unify the restart lines, add `restart` to the command lists (only after Task 1.0 passes)

One new reference page, `wt/docs/wt-restart.md`, in the shape of `wt/docs/wt-job.md` (verified: `# `wt job``, an opening paragraph, a fenced example block, `## Flags` table, `## Exit codes` table, `## Failure and recovery` bullets, a final `Design:` link). Guides never embed live model state: show the command, not a snapshot. Docs say `wt-model restart` wherever a reader was told to `launchctl bootout` + `bootstrap` serve, or "never kickstart" it; the LiteLLM lines (`local.litellm.proxy`) and the `wt-agents/*.md` kickstart lines (they are all LiteLLM's) are untouched, as are the historical `wt/CHANGELOG.md` entries and everything under `docs/archive` and `docs/superpowers`. A line that says only that a restart is needed (`wt-model-server.md` 213, 247, 334, 345-349, 365, 478-481, 514-530, 541, 596, 614, 620, 1173, 1180) is not changed: only a line that says how is.

**Files:**
- Create: `wt/docs/wt-restart.md`: opening paragraph (what it restarts: the `local.wt-model.serve` LaunchAgent only; it needs macOS and a managed or hand-written plist); example block (`wt-model restart --dry-run`, `wt-model restart`, `wt-model restart --yes`); `## Flags` (`--dry-run`, `--yes`, `--reload`); `## Exit codes` (0/1/2/3 with the exact meanings in Task 1.9); the three paths (kickstart, reload, bootstrap) and the hand-written-plist rule (kicked, never reloaded); the in-session warning; `restart-last.txt` at `<wt-model home>/restart-last.txt` (0600; what it holds is the interrupted-reload recovery text, never the token); `## Failure and recovery` including the `wt-model serve --listen ADDR --token-file PATH` command printed when there is no plist; a `Design:` link to `../../docs/superpowers/specs/2026-11-30-wt-model-token-lifecycle-design.md`. The plan's "no token value in any output" invariant is stated once, in one sentence.
- Modify: `wt/docs/wt-model-server.md`:
  - the Commands table (header at line 32, rows 34-43): add after the `wt-model stop` row `| `wt-model restart [--dry-run] [--yes] [--reload]` | Restart the serve LaunchAgent: one atomic kickstart, or a reload when the plist changed; asks first when client sessions are live | [wt-restart.md](wt-restart.md) |`;
  - line 161 ("To rotate, write a new file ..., restart `wt-model serve`"): append "(`wt-model restart` does it)";
  - lines 391-392 (`wt-model setup` does it): "(`wt-model setup` or `wt-model restart` does it)";
  - "Renewal and rotation", step 2 (lines 461-472): replace the two `launchctl` lines and the closing "Do not use `launchctl kickstart -k` for it ..." sentence with `wt-model restart` (a fenced one-liner), and keep the advice to run it from a terminal that does not depend on the gateway; add one sentence that `wt-model restart` reloads (bootout, bootstrap) by itself when the plist's arguments differ from the loaded job's;
  - the Setup plans paragraph (lines 755-762): after "(`launchctl kickstart -k`, `bootout`)" nothing changes in meaning, add one sentence "The same restart, without the rest of the plan, is [`wt-model restart`](wt-restart.md)."; the hand-written rule on lines 761-762 stays.
- Modify: `wt/docs/wt-model.md`:
  - line 753 (the upgrade-order paragraph): replace "restart the serve LaunchAgent before the first `alias set`; edit the plist if its program changed, then `launchctl bootout` and `bootstrap` it: a `kickstart` alone keeps the old loaded definition" with "run `wt-model restart` before the first `alias set` (it reloads the job itself when the plist's arguments changed, which a `kickstart` alone would not pick up)";
  - lines 959-966 (the `[gateway]` paragraph): "A change takes effect when serve is restarted: run `wt-model restart` (or press `R` in `wt-model setup`); the command says so." and delete the `kickstart` is not offered / `R` is that restart sentences;
  - NOT line ~578: that area is the alias text; the session-side hint sentence is in `wt-session.md`.
- Modify: `wt/docs/wt-session.md` line 120: `run launchctl kickstart -k gui/<uid>/local.wt-model.serve` becomes `run wt-model restart`.
- Modify: `docs/guides/04-litellm-config.md` line 321 ("Install order": `After editing its plist, `launchctl bootout` then `bootstrap` the job: a `kickstart` alone keeps the old loaded definition` becomes `Then run `wt-model restart` (it reloads the job when the plist was edited)`); `docs/guides/08-maintenance-and-troubleshooting.md` line 498 ("Where each command runs": add `wt-model restart` to the host-commands list; read the whole sentence first), and section 4's **wt** paragraph (lines 346-353, which says nothing about restarting a running `wt-model serve` after `bin/update/wt`): add after the `bin/update/wt` code block one sentence, "A `wt-model serve` that was running keeps the old build until `wt-model restart`", with no snapshot of versions (line 737 is the generic LaunchAgent rule and stays); `docs/guides/14-litellm-install-and-configuration.md` line 228 ("restart it afterwards": add `` (`wt-model restart`)``) and line 266 (step 5, "restart wt-model so it reads the new pair": add the same); lines 265 and 269 stay (LiteLLM's reload; the plan's own `kickstart -k` of wt-model is what the rotate plan runs); `docs/guides/02-providers-and-models.md` line 149 ("run `make install` (and restart serve)": add `` (`wt-model restart`)``); `docs/tools/ocr.md` lines 227-230 (the two `launchctl` lines become the one line `wt-model restart`, with the sentence before it saying it reloads the job because the plist's arguments changed).
- Modify: `wt/cmd/wt-model/CLAUDE.md`: in the long first paragraph, after "`stop.go` `wt-model stop <provider>|--all`" add "`restart.go` `wt-model restart` (the driver `serviceplan.go`'s `runServicePlan` over `internal/modelsetup`'s service engine, `service*.go`: observe, plan, apply; one `confirmChange` approval seam, one `serviceEnv` seam; exit codes 0/1/2/3; the default is `defaultRestartKind`, a kickstart)"; a short bullet on the no-secret invariant (the token is read into the expected bearer and never printed: `TestRestartNeverPrintsTheToken`). Also rewrite the stale clause in the "Header mode and native TLS (#597)" bullet (line 10): "a change needs serve started afresh: bootout then bootstrap (`x` then `s` in setup), never a kickstart (`restartHint`)" becomes "a change needs serve restarted: `wt-model restart` (or `R` in setup; `restartHint`)" (Task 1.10 changed `restartHint`, the Setup tab and `pingHint` to name `wt-model restart`, so the old clause is now false).
- Modify: `wt/README.md` line 110 (`wt-model …` row: "registry, routes, cloud sync, provider stop, restart, local setup"); root `CLAUDE.md`: the `wt-model` Architecture bullet's host-command list (`model`, `alias`, ... `stop`, `setup`) gains `restart`, and the Commands list gains one line after the `wt start` / `wt stop` / `wt job` entries: `wt-model restart [--dry-run] [--yes] [--reload]` — restart the serve LaunchAgent (one kickstart, or a reload when the plist changed), asks when client sessions are live; exit 0/1/2/3; `wt/docs/wt-restart.md`; `wt/docs/internals/packages.md`: after the `cmd/wt-model/stop.go` row (line 19) rows for `cmd/wt-model/restart.go` and `cmd/wt-model/serviceplan.go`, and the `internal/modelsetup/` row (line 96) extended with the `service*.go` files, `internal/tokenfile/` with `CheckMode`/`Parse`, `internal/servestate/` (line 102) with `Endpoint`.
- Modify: `wt/CHANGELOG.md`, under `## Unreleased` (`### Added` at line 34): `` - `wt-model restart [--dry-run] [--yes] [--reload]` restarts the serve LaunchAgent: one atomic `launchctl kickstart -k`, or a reload when the plist's arguments changed; it asks first when client sessions use the server and never prints the token. `` and under the first `### Changed` (line 5): the Setup tab's `R` and the restart hints (`wt-model gateway`, the Setup tab's gateway row, `wt`'s unreachable-server hint) now name `wt-model restart`. That Changed entry is marked **Breaking:** (scripts may match the old texts): `**Breaking:** the restart hints changed. `wt-model gateway` and `wt-model gateway subscription on|off` (their output and `--help`) now end with `restart wt-model serve for it to take effect: run 'wt-model restart'` in place of the bootout/bootstrap and launchctl recipe (a kickstart is now enough, `wt-model restart` reloads when the plist changed); the Setup tab's gateway row, `g` prompt and after-write status say `press R (or run wt-model restart)` in local mode and `run wt-model restart on the host` otherwise; `wt`'s unreachable-local-server hint says `run wt-model restart` in place of `launchctl kickstart -k gui/<uid>/local.wt-model.serve`. Scripts that match the old texts move to the substring `wt-model restart`.`

- [ ] **Step 1: Record the starting state.** From the repo root: `bin/check-links; echo $?` (expect 0) and `grep -rn "local.wt-model.serve" wt/docs docs | grep -i "bootout\|kickstart" | grep -v "docs/archive\|docs/superpowers\|CHANGELOG"`: this is the list of lines still to unify (the "failing" state; expect hits in `wt-model-server.md` 464-470 and 756-762, `wt-model.md` 753 and 960, `wt-session.md` 120, `ocr.md` 229, `guides/04` 321).
- [ ] **Step 2: Write `wt/docs/wt-restart.md` first** and run `bin/check-links` (it must pass with the page unlinked; it fails afterwards for any link that does not resolve).
- [ ] **Step 3: Implement** the edits above. Keep the guides state-independent. Every new link target exists (`wt-restart.md` is created in Step 2).
- [ ] **Step 4: Run to pass.** The Step 1 grep returns only: `wt-model-server.md` 756-762 (the Setup plan's own `kickstart -k`/`bootout` description) and the by-hand text the code still prints; none in `ocr.md`, `wt-session.md`, the Renewal and rotation section, or `guides/04`. `bin/check-links` exits 0. `go test ./cmd/wt-model -run 'Help'` passes (nothing in `help_test.go` reads docs; this only re-runs the help walk). `make lint` from the repo root passes (shell, skills, links).
- [ ] **Step 5: Commit.** `git add wt/docs/wt-restart.md wt/docs/wt-model-server.md wt/docs/wt-model.md wt/docs/wt-session.md docs/guides/04-litellm-config.md docs/guides/08-maintenance-and-troubleshooting.md docs/guides/14-litellm-install-and-configuration.md docs/guides/02-providers-and-models.md docs/tools/ocr.md wt/cmd/wt-model/CLAUDE.md wt/README.md CLAUDE.md wt/docs/internals/packages.md wt/CHANGELOG.md`; message `docs: wt-model restart replaces the by-hand launchctl restart lines (#790)` plus the trailer line.

---

### Task 1.12: Gate and PR

**Files:** none (repo-wide checks; the PR body is a scratch file outside the repo).

- [ ] **Step 0: Scratch directory.** Task 1.0's `SCRATCH=$(mktemp -d)` is deleted by its Step 4, so for this task `SCRATCH` is the session scratchpad directory (outside the repo; the logs and the PR body live there).
- [ ] **Step 1: Run the gate in the background.** From the worktree root: `run_in_background` with a single command (no inner `&`): `make pre-pr > $SCRATCH/pre-pr-1.log 2>&1; echo "GATE_EXIT=$?" >> $SCRATCH/pre-pr-1.log`. It takes about 5 minutes and sets `HOME` to a fresh empty directory itself. GitHub CI is disabled; this is the only gate.
- [ ] **Step 2: Read the exit from the log, not from the notification** (the notification's exit is the wrapper's): `grep GATE_EXIT $SCRATCH/pre-pr-1.log`. A red run in only `internal/modelclient` 30 ms or 3 s timing tests is load: rerun idle. Any other failure: fix it (a pinned test that names the old restart wording, a depcheck rule, `bin/check-config-dirs-untouched` after a test touched the real config home), re-run Step 1, and never push on red.
- [ ] **Step 3: Write the PR body** to `$SCRATCH/pr-1-body.md` and create the PR with, first, `git push -u origin feat/token-lifecycle-1-restart` (only on a green `GATE_EXIT=0`; never `--force`; re-check `git status` and `git log origin/main..HEAD` for commits other than this plan's first) and then `gh pr create --base main --title "feat(wt-model): restart (token lifecycle 1/4)" --body-file $SCRATCH/pr-1-body.md` (a body file, not a quoted body: the worktree guard refuses commands whose prose quotes git mutations). The body has: what changed, the Task 1.0 live-check table (pass/fail rows and HTTP codes only, no token values), the exit-code table, how to try it (`wt-model restart --dry-run`), `Refs #790` (no closing keyword anywhere, including "then close #790"), and the line `🤖 Generated with [Claude Code](https://claude.com/claude-code)`.
- [ ] **Step 4: Confirm** `gh pr view --json number,state,headRefName` shows an open PR on `feat/token-lifecycle-1-restart` and that the body contains `Refs #790` and no `close`/`fix`/`resolve` followed by `#`. After merge, `make install` from a root that is on `main`; the owner restarts the real server (not an agent task).
## PR 2: wt-model token status and rotate

This PR adds `wt-model token status` (read-only: is the file sound, does the running server hold it, which copies match) and `wt-model token rotate` (one plan: write a new token, restart, verify, report the stale copies by name), the domain-separated `tokenfile.Fingerprint`, the stale-copy scan and the Setup tab's token-check line. It is branch `feat/token-lifecycle-2-token-status-rotate` (made in the shared worktree `.worktrees/token-lifecycle` with `git switch -c` from PR 1's pushed branch; no new worktree) and stacks on PR 1 (`feat/token-lifecycle-1-restart`, `wt-model restart`): it consumes PR 1's service engine (`ServiceState`, `ObserveService`, `BuildServicePlan`, `ApplyService`, `ServiceResult`, `RestartKind`, `defaultRestartKind`), `tokenfile.Parse`, `config.WriteFileDurable`, `servestate.Record.Endpoint`, `Env.Record/Sessions/PidAlive/Shield`, and `(*host).runServicePlan` with `confirmChange`/`serviceEnv`. Every command runs from `wt/`; every test uses the fake seams, so nothing here touches launchd, the real config home or a real token. The real rotation of the live server (#790) is run by the owner, not by an agent task.

Invariants this PR must hold in every task: a token value never appears in argv, env, stdout, stderr, an error, a plan, a golden, the runtime record or a backup (there is **no backup**); the only thing ever shown is `tokenfile.Fingerprint` output; `ScanStale` and `TokenStatus` report file names only.

Exit codes for `rotate` are PR 1's: 0 done or dry-run, 1 could not start (a refusal, no agent, bad flag), 2 the file was written but the new server did not answer, 3 approval missing or declined. `status` exits 0 when it printed and 1 when it could not (no readable token file).

### Task 2.1: tokenfile.Fingerprint, MinLength, Short

**Files:**
- Modify: `wt/internal/tokenfile/tokenfile.go`
- Test: `wt/internal/tokenfile/tokenfile_test.go`

**Interfaces:**
- Consumes: nothing new.
- Produces:
  ```go
  const FingerprintDomain = "wt-model-token-fp-v1\x00"
  const MinLength = 32
  func Fingerprint(token string) string // first 8 lowercase hex of SHA-256(FingerprintDomain + token)
  func Short(token string) bool         // len(token) < MinLength
  ```

- [ ] **Step 1: Write the failing tests** (each with the repo's what/why comment):
  ```go
  // TestFingerprintIsDomainSeparated pins that the fingerprint is not the
  // plain SHA-256 of the token: a fingerprint of this system must match no
  // other system's hash of the same string (spec section 2).
  func TestFingerprintIsDomainSeparated(t *testing.T) {
  	plain := sha256.Sum256([]byte("abc"))
  	if got := Fingerprint("abc"); got == hex.EncodeToString(plain[:4]) { // "ba7816bf"
  		t.Fatalf("fingerprint %q is the undomained hash", got)
  	}
  	want := sha256.Sum256([]byte("wt-model-token-fp-v1\x00abc"))
  	if got := Fingerprint("abc"); got != hex.EncodeToString(want[:4]) {
  		t.Errorf("Fingerprint(abc) = %q, want %q", got, hex.EncodeToString(want[:4]))
  	}
  }
  // TestFingerprintIs8Hex: always 8 lowercase hex characters, stable, and two tokens differ.
  func TestFingerprintIs8Hex(t *testing.T) { /* regexp ^[0-9a-f]{8}$ over "", "a", a 44-char token; Fingerprint("a") != Fingerprint("b"); repeat call equal */ }
  // TestShort: 31 characters is short, 32 is not, "" is short.
  func TestShort(t *testing.T) { /* strings.Repeat("x", 31/32) */ }
  ```
- [ ] **Step 2: Run and see it fail.** `cd wt && go test ./internal/tokenfile -run 'TestFingerprint|TestShort'`. Expected: build failure `undefined: Fingerprint`.
- [ ] **Step 3: Implement** the four identifiers above (`crypto/sha256`, `encoding/hex`, first 4 bytes). The doc comment on `Fingerprint` says it is for comparing copies, not a secret, and not safe for a short or human-chosen token.
- [ ] **Step 4: Run and see it pass.** Same command, expect `ok`; also `go test ./internal/tokenfile` whole.
- [ ] **Step 5: Commit.**
  ```
  git add wt/internal/tokenfile/tokenfile.go wt/internal/tokenfile/tokenfile_test.go
  git commit -m "feat(tokenfile): domain-separated Fingerprint and the short-token threshold (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.2: The Readlink seam, token-file facts and the shared newToken

**Files:**
- Modify: `wt/internal/modelsetup/env.go` (the `FS` interface and `realFS`: add `Readlink`), `wt/internal/modelsetup/service.go` (`TokenFileState`, `readTokenFile`, a new `fileOwner`), `wt/internal/modelsetup/apply.go` (`applyToken` at line 309 uses the new helper; the `tokenBytes` const at line 40 stays)
- Test: `wt/internal/modelsetup/fakes_test.go` (fake `links`, `dirs`, `owners`; `fakeInfo.IsDir`/`Sys`), `wt/internal/modelsetup/service_test.go`
- Every other implementer of `modelsetup.FS`: today only `fakeFS` and `realFS` exist (`grep -rn "WriteNew(" wt --include='*.go'`). PR 1's cmd-level double (`wt/cmd/wt-model/service_fakes_test.go`) has NO fake FS: it leaves `Env.FS` as the real `realFS`, so it gets `Readlink` from `realFS` and needs no edit here. `realFS.Readlink` is `os.Readlink` and follows the rule `realFS` already applies to its other reads (`ReadFile`, `Stat`, `Lstat` are not guarded; only the mutating calls refuse paths outside `os.TempDir()` in a test binary), so it needs no guard of its own; Step 2 pins that it reads a link under `t.TempDir()`.

**Interfaces:**
- Consumes: PR 1's `readTokenFile(env Env, path string) TokenFileState` (it already fills `Path, Exists, Problem, Kind, HasKind, Perm, ModTime`), `tokenfile.Parse`, and Task 2.1's `Fingerprint`/`Short`.
- Produces:
  ```go
  // FS gains: Readlink(path string) (string, error)   // realFS: os.Readlink (a read: unguarded like ReadFile/Stat/Lstat)
  type TokenFileState struct { /* PR 1's fields, plus: */
  	Symlink    bool
  	LinkTarget string // Readlink of Path when Symlink, cleaned with modelping.Clean
  	IsDir      bool   // Path (followed) is a directory
  	Dangling   bool   // Path is a symlink whose target does not exist
  	NotOwned   bool   // owner uid differs from env.Host.UID(); unknown owner (the fake) is owned
  	// Fingerprint and Short are now filled when the file was read and parses (Problem == ""). A loose file is NOT read (PR 1's rule), so it has no Fingerprint.
  }
  func newToken(env Env) (string, error) // 32 bytes from env.Host.RandRead, base64.StdEncoding, NO trailing newline
  ```
  `applyToken` keeps its exact bytes (token + "\n", 0600) by calling `newToken`; its tests stay unchanged.

- [ ] **Step 1: Extend the fakes** (test-side, no new test yet). `fakeInfo` is built with positional literals in three places (`Stat`, `Lstat`, and any PR 1 added): switch them to keyed literals first. `fakeEnv` gets `links map[string]string` (path to target), `dirs map[string]bool`, `owners map[string]int`. `fakeFS.Lstat` reports `os.ModeSymlink|0o777` for a link; `Stat`/`ReadFile` follow a link to `files[target]` (absent when the target is not in `files`, which is how a dangling link already behaves through `dangling`); `fakeFS.Readlink` records `FS.Readlink path` and returns the target or `fs.ErrInvalid`; `fakeInfo.IsDir` reads a `dir bool` set from `dirs`; `fakeInfo.Sys` returns `&syscall.Stat_t{Uid: uint32(owner)}` only when `owners[p]` was set, else `nil`. `Readlink` is recorded like the other calls (`FS.Readlink PATH`). 
- [ ] **Step 2: Write the failing tests** in `service_test.go` (what/why comments; call `readTokenFile(f.Env(), path)` directly, `f.home` = `/Users/user_name`, token path `/Users/user_name/.config/wt-model/server.token`):
  - `TestReadTokenFileReportsSymlinkDirDanglingAndOwner`: a link to a real file gives `Symlink && LinkTarget == target && !Dangling`; `f.dangling[path]=true` gives `Symlink && Dangling` (and `Exists` true: Lstat saw it); `f.dirs[path]=true` gives `IsDir`; `f.owners[path]=502` with uid 501 gives `NotOwned`, no owner entry gives `!NotOwned`.
  - `TestReadTokenFileFingerprintsAGoodFileAndNeverStoresTheToken`: file `"tok-for-the-test-xxxxxxxxxxxxxxxxxxxxxxxxx\n"` mode 0600 gives `Fingerprint == tokenfile.Fingerprint(<trimmed>)`, `Short == false`; a 5-character token gives `Short == true`; a 0644 file gives `Kind == tokenfile.KindLoose`, an empty `Fingerprint` and `Short == false`, and the fake's call record shows no `FS.ReadFile` of it (a loose file is not read, so it has no fingerprint); an empty file has `Fingerprint == ""`; `fmt.Sprintf("%+v", state)` contains neither token.
  - `TestRealFSReadlinkReadsASymlinkUnderTempDir` (real `realFS{}`, in `t.TempDir()`): `os.Symlink(target, link)`, then `Readlink(link)` returns `target`, and `Readlink` of a regular file returns an error.
  - `TestNewTokenIsBase64OfRandReadWithoutNewline`: with `f.rand = 7`, `newToken` equals `base64.StdEncoding.EncodeToString(bytes.Repeat...)` of the fake's incrementing fill (compute it with a second `RandRead` on a fresh fake), and `applyToken` still writes it plus `"\n"` at `0600` (the existing apply tests stay green).
- [ ] **Step 3: Run and see them fail.** `cd wt && go test ./internal/modelsetup -run 'TestReadTokenFile|TestNewToken'`. Expected: build failure (`Readlink` missing on `FS`, unknown fields).
- [ ] **Step 4: Implement.** Decisions that are not obvious: `readTokenFile` does `Lstat` first; a symlink reads `Readlink` and then `Stat`; `Stat` failing with `fs.ErrNotExist` on a symlink sets `Dangling` and leaves `Exists` true (rotate refuses it; status says the link is dangling). `fileOwner(info fs.FileInfo) (uid int, known bool)` asserts `info.Sys().(*syscall.Stat_t)`; compare to `env.Host.UID()` only when known. `Fingerprint` and `Short` come from `strings.TrimSpace(string(raw))` of the bytes `readTokenFile` already read through `env.FS.ReadFile` for `tokenfile.Parse` (real `tokenfile.Error` carries no token field and `Parse` returns no token for an empty file, so do not take it from Parse); set them only when that trimmed string is non-empty, and never store the string on the state. A loose file is never read (PR 1's `readTokenFile` keeps `CheckMode` before `ReadFile`; do not change that), so it gets no `Fingerprint` and no `Short`; `Format` and the plan show nothing for it.
- [ ] **Step 5: Run and see them pass,** then the whole package: `go test ./internal/modelsetup`. Expected `ok` (the `-run` set above, then everything: no existing test may change). Then `go build ./... && go vet ./cmd/wt-model ./internal/modelsetup` from `wt/`: a clean vet proves no `modelsetup.FS` implementer was missed.
- [ ] **Step 6: Commit.**
  ```
  git add wt/internal/modelsetup/env.go wt/internal/modelsetup/service.go wt/internal/modelsetup/apply.go wt/internal/modelsetup/fakes_test.go wt/internal/modelsetup/service_test.go
  git commit -m "feat(modelsetup): symlink, directory and owner facts for the token file, and a shared newToken (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.3: The rotate plan (OpRotate in BuildServicePlan)

**Files:**
- Create: `wt/internal/modelsetup/tokenrotate.go`
- Modify: `wt/internal/modelsetup/serviceplan.go` (extract the restart half of `BuildServicePlan`; dispatch `OpRotate`), `wt/internal/modelsetup/plan.go` (`StepRotateToken`, `ActionRotateToken` if PR 1 has not already added them; `stepLabel` in `apply.go` gets `StepRotateToken` -> `replace the token file`)
- Test: `wt/internal/modelsetup/tokenrotate_test.go`, `wt/internal/modelsetup/serviceplan_test.go` (delete `TestBuildServicePlanRotateIsNotPlannedYet`; the restart tests there stay as they are), goldens `wt/internal/modelsetup/testdata/service_rotate.golden`, `service_rotate_no_restart.golden`

**Interfaces:**
- Consumes: PR 1's `ServiceState`, `ServiceWant{Op, Reload, NoRestart}`, `ServicePlan`, `Advice`, `reason(fact, wayOut)`, `RefusalError`, `ServeCommand(listen, tokenFile)`, `SetupLockPath`, `RestartLastPath`, the restart rules 1 to 7, and Task 2.2's `TokenFileState` facts.
- Produces:
  ```go
  // Extracted from PR 1's restart branch so restart and rotate cannot drift:
  func checkRecordMatchesPlist(st ServiceState) (fact string, disagree bool) // rule 3
  type restartShape struct { Kind RestartKind; Steps []Step; Notes []string; Advice []Advice; Clause string } // Clause: the question without its `; VERB anyway?` tail
  func planRestartShape(st ServiceState, want ServiceWant) (restartShape, error) // PR 1 contract rules 1, 2, 4 (token file), 5, 6, 7
  func buildRotatePlan(st ServiceState, want ServiceWant) (ServicePlan, error)   // called by BuildServicePlan for OpRotate
  ```
  `Clause` is the part of PR 1's `Question` before its `; restart anyway?` tail (the live client sessions and the in-flight cut, in PR 1's words, e.g. `2 client session(s) use wt-model and requests in flight are cut`). The extraction moves PR 1's clause selection into `planRestartShape` and leaves the ONE builder `serviceQuestion(clause, verb)` (`clause + "; " + verb + " anyway?"`, Task 1.6) as it is: restart calls it with the verb `restart`, so its text stays byte-identical (PR 1's tests pin it), and rotate calls it with `replace the token and restart`.
  `planRestartShape` skips its token-file validation (contract rule 4) when `want.Op == OpRotate`: the write fixes a missing, empty or loose file, and rotate's own target checks (below) decide what still refuses. This is the one behavioural difference from restart and it needs its own test (below).
  This task also adds `ServiceWant.ScanTranscripts bool` and, to `ServicePlan`, `ScanTranscripts bool`, `Home, ConfigHome string` (copied from the state by `buildRotatePlan`): `ApplyService` takes only the plan, and the stale scan (Task 2.5) needs the home, the config home and the token path (`TokenFile`) from it.
  A rotate `ServicePlan` has `Op == OpRotate`, `TokenFile == st.Token.Path` (PR 1 already resolves plist, else record, else `modelmode.DefaultLocalTokenPath(configHome)`), `Steps[0].Kind == StepRotateToken` with `Steps[0].Path == TokenFile`, then the restart steps; the plan carries no token and no fingerprint.

Behaviour to implement and pin (the order is the spec's section 3; every refusal is `reason(fact, wayOut)` and nothing has been written):
1. `checkRecordMatchesPlist` refuses, also with `NoRestart` (the spec's rotate step 1 has no exception), naming both paths or listen addresses.
2. No restartable agent (not darwin, no plist, plist unreadable) without `NoRestart` refuses with way out ``run `wt-model setup`, or pass --no-restart to write the file only and restart by hand``. With `NoRestart`, PR 1's contract rules 1, 2, 5 and 6 (the restart refusals, the kind and the steps) do not apply; this list's items 1, 3 and 5 still do.
3. Target checks, in this order: `Symlink && Dangling` (dangling link), `Symlink` (names `LinkTarget`; way out: set the token file to that target or replace the link with a file), `IsDir`, `NotOwned`, a read or stat error on an existing file (`Kind` `KindRead`/`KindStat` with `Exists`). A loose file adds the note `the token file is mode MMMM; the write tightens it to 0600`, an empty file the note `the token file is empty; the write replaces it`, a missing file the note `the token file does not exist; this creates it` (plan says it creates). None of those three refuse.
4. Steps: `[StepRotateToken, ...shape.Steps]`; with `NoRestart` only the first, `Restart == RestartNone`, and the notes say `the server keeps the old token until it restarts: run wt-model restart` and, when a listen is known, `or by hand: ` + `ServeCommand(listen, tokenFile)`.
5. Notes always: `the old token is not kept: no backup is written`; `running agent sessions hold the old token: relaunch them after the restart`; `remote clients hold the old token: copy the new one with wt token import on the client` (this PR ships exactly that wording; Task 3.5 in PR 3 rewords it to name `wt-model token copy-to HOST` and moves the goldens with it, as it does the same line of `ScanStale`'s reminders). A `Token.Short` current token adds the Advice note (not warning) `the current token is shorter than 32 characters; rotate replaces it with a generated one`. The restart rules' Advice carry over (sessions count, in-flight cut, in-session warning).
6. `Question` for rotate: `serviceQuestion(shape.Clause, "replace the token and restart")`, i.e. `<clause>; replace the token and restart anyway?` (the same builder as restart's, only the verb differs); with `NoRestart` (no server is cut) `replace the wt-model token (the server is not restarted)` with no clause. No `[y/N]` suffix, as for restart (`confirmChange`'s real seam appends it).

- [ ] **Step 1: Write the failing tests** (what/why comments). Start from a helper `healthyServiceState()` returning the managed, loaded, token-ok, 0 sessions, record-matches state that PR 1's `TestBuildServicePlanRestartKickstartWhenLoadedAndArgsMatch` builds (extract it from that test if PR 1 left it inline). Cases:
  - `TestBuildServicePlanRotateOrdersWriteBeforeRestart`: `Steps` kinds are exactly `[StepRotateToken, StepKickstart, StepWait]`, `Steps[2].Action == ActionWaitNewServer`, `TokenFile == st.Token.Path`, `Op == OpRotate`; on the reload fixture (Arguments differ) the kinds are `[StepRotateToken, StepBootout, StepBootstrap, StepWait]`.
  - `TestBuildServicePlanRotateRefuses`, table, each case through PR 1's refusal helper for `ServicePlan` (read `serviceplan_test.go`; the existing `mustRefuse(t, p Plan, ...)` takes the setup `Plan`, so if PR 1 did not add a `ServicePlan` variant, add `mustRefuseService(t, p ServicePlan, err error, subs ...string)` in `tokenrotate_test.go`): the `RefusalError`'s reasons contain every substring and the plan is the zero value: symlink (`LinkTarget` named), directory, dangling link, `NotOwned`, record vs plist disagree (both token paths named, also with `NoRestart: true`), not darwin without `NoRestart`, no plist without `NoRestart`, plist unreadable without `NoRestart`, `KindRead` on an existing file.
  - `TestBuildServicePlanRotateNoRestartIsLegalWithoutAnAgent`: no plist, record seen: plan has one step, `Restart == RestartNone`, a note contains `ServeCommand(record.Listen, tokenFile)`.
  - `TestBuildServicePlanRotateCreatesWhenMissing`: no record, no plist, `NoRestart`: `TokenFile == modelmode.DefaultLocalTokenPath(st.ConfigHome)` and a note says it creates the file.
  - `TestBuildServicePlanRotateLooseIsTightenedNotRefused` (note names `0644`), `...EmptyFileIsReplaced`, `...MissingFileIsCreatedUnderAManagedAgent`: all three on the managed, loaded fixture (not `NoRestart`), where restart itself would refuse before any step on a loose, empty or missing token file: they prove `planRestartShape` skips that check for rotate. Add the mirror pin that `OpRestart` on the same three states still refuses.
  - `TestBuildServicePlanRotateCarriesTheRestartAdvice`: `SessionsRefused`, `SessionsUnread` and `InSession` produce the same advice texts as the restart plan (compare against `BuildServicePlan` with `OpRestart` on the same state), and the rotate `Question` equals `serviceQuestion(clause, "replace the token and restart")` where `clause` is the restart `Question` minus its `; restart anyway?` tail (so the two differ only in the verb).
  - `TestBuildServicePlanRotateCarriesWhatApplyNeeds`: `Home`, `ConfigHome`, `TokenFile` and `ScanTranscripts` (from `ServiceWant`) are on the plan.
  - `TestBuildServicePlanRotateHoldsNoSecret`: `fmt.Sprintf("%+v %#v", plan)` and `plan.Format()` contain neither the sentinel old token (planted in the fixture's file content) nor any fingerprint.
  - `TestServicePlanFormatMatchesTheGoldens` (PR 1's golden test, extended with the two rotate fixtures) and `TestServicePlanFormatIsDeterministic`: header `rotate the wt-model token in 3 steps:`, step 1 line `replace the token file /Users/user_name/.config/wt-model/server.token with a generated token (mode 0600, no backup)`, then the restart lines, then `left alone and notes:` and the three notes above. Regenerate with `UPDATE_GOLDEN=1`, then read the two files and check they are ASCII with no line leading upper-case.
- [ ] **Step 2: Run and see them fail.** `cd wt && go test ./internal/modelsetup -run 'TestBuildServicePlanRotate|TestServicePlanFormat'`. Expected: build failure on `buildRotatePlan`, then (once it compiles) `unsupported op "rotate"`-style failures.
- [ ] **Step 3: Delete the interim test.** Remove `TestBuildServicePlanRotateIsNotPlannedYet` from `wt/internal/modelsetup/serviceplan_test.go` (Task 1.6 added it to pin `rotate is not available yet`; once `BuildServicePlan` dispatches `OpRotate` it would fail, and the `TestBuildServicePlanRotate*` tests in `tokenrotate_test.go` replace it). Nothing else in `serviceplan_test.go` changes.
- [ ] **Step 4: Implement** the extraction first (PR 1's restart tests and goldens must stay green and unchanged: `go test ./internal/modelsetup -run 'TestBuildServicePlanRestart|TestServicePlanFormat'`), then `buildRotatePlan`. Keep `Format`'s title switch on `Op`.
- [ ] **Step 5: Run and see them pass.** Regenerate once with `UPDATE_GOLDEN=1 go test ./internal/modelsetup -run TestServicePlanFormatMatchesTheGoldens`, review the two new golden files by eye, rerun without the variable, then `go test ./internal/modelsetup`.
- [ ] **Step 6: Commit.**
  ```
  git add wt/internal/modelsetup/tokenrotate.go wt/internal/modelsetup/serviceplan.go wt/internal/modelsetup/plan.go wt/internal/modelsetup/apply.go wt/internal/modelsetup/tokenrotate_test.go wt/internal/modelsetup/serviceplan_test.go wt/internal/modelsetup/testdata/service_rotate.golden wt/internal/modelsetup/testdata/service_rotate_no_restart.golden
  git commit -m "feat(modelsetup): the token-rotate plan refuses before it writes (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.4: The stale-copy scan

**Files:**
- Create: `wt/internal/modelsetup/stalecopies.go`
- Modify: `wt/internal/modelsetup/env.go` (`Env.Scan ScanFS`, `osScan`, `realScan`, `DefaultEnv`)
- Test: `wt/internal/modelsetup/stalecopies_test.go`, `wt/internal/modelsetup/fakes_test.go` (`fakeScan`)

**Interfaces:**
- Consumes: `ServiceState.Home/ConfigHome/Token.Path` (Task 2.5 builds a `ServiceState` holding just those three from the plan's `Home`, `ConfigHome` and `TokenFile`), `modelmode.RemoteTokenPath(configHome)`, `env.Config.Read().Table.TokenFile` (the `[model-server]` `token_file`; a nil `Table` is none; expand a leading `~` with `config.ExpandHome(path) (string, error)`, keeping the raw path when it errors), `profiles.SlotPath()` only in a test.
- Produces (contract names exactly; two additions marked):
  ```go
  type ScanStatus int // ScanRead, ScanAbsent, ScanSkipped, ScanFailed
  type ScanFS interface {
  	ReadCapped(path string, max int64) (data []byte, st ScanStatus, err error)
  	Walk(root string, visit func(path string) error) error
  }
  const ScanMaxFileBytes = 4 << 20
  const ScanMaxTranscriptFiles = 2000
  var ScanTranscriptBudget = 20 * time.Second
  type ScanOptions struct {
  	Transcripts bool
  	Skip        []string // ADDED: paths left out (status lists them itself)
  }
  type StaleReport struct {
  	Holding, Skipped, Reminders []string // names only
  	Orphan                      string   // ~/.config/agent-wt/model-server.token when present
  	Checked                     []string // ADDED: every location looked at, for the plan text and tests
  }
  func ScanStale(ctx context.Context, env Env, st ServiceState, token string, o ScanOptions) StaleReport
  ```
  `Env.Scan` nil means a scan that reads nothing and reports every location as skipped (`scan not available`). `realScan` refuses under `testing.Testing()` (like `errUnderTest`) and delegates to `osScan` otherwise; `osScan` is the unguarded implementation, tested directly in a `t.TempDir()`. `DefaultEnv` sets `Scan: realScan{}`; the test fake wires `Scan: fakeScan{f}` into `fakeEnv.Env()` (the plan's other tasks rely on it).

Fixed list (shell profiles stay off in v1): the `[model-server]` `token_file` when it is a different path than `st.Token.Path`; `modelmode.RemoteTokenPath(st.ConfigHome)`; `<Home>/.pi/agent/models.json`; `<ConfigHome>/agent-wt/slot-profiles.toml`; `<ConfigHome>/agent-wt/config.toml`; with `Transcripts`: `<Home>/.claude/projects` and `<Home>/.pi/agent/sessions` (walked). `<ConfigHome>/agent-wt/model-server.token` sets `Orphan` when it exists (never read). `st.Token.Path` itself is never scanned. Matching is `bytes.Contains(data, []byte(token))` and only when `token != ""`; a hit appends the **path** to `Holding`; no line or byte of the file is ever kept. Reminders (always): `running agent sessions hold the old token in their environment: relaunch them` and `remote clients hold their own copy: copy the new token with wt token import on the client`. (this PR ships that wording; Task 3.5 in PR 3 amends the second line to name `wt-model token copy-to HOST`.)

- [ ] **Step 1: Write the failing tests** (what/why comments; `fakeScan` holds `map[string]scanFile{data []byte; st ScanStatus}` and a sorted `Walk`, and records `Scan.ReadCapped path` calls, never data):
  - `TestScanStaleNamesOnlyAndSkipsTheTokenFile`: the sentinel old token planted in `models.json` and `slot-profiles.toml` gives `Holding` equal to those two paths in list order; the token file path is absent from `Checked`; `fmt.Sprintf("%+v", report)` does not contain the sentinel.
  - `TestScanStaleEmptyTokenMatchesNothing`: `token == ""` over files that contain anything gives an empty `Holding`.
  - `TestScanStaleOversizeIsPartialAndSkipped`: a fake status `ScanSkipped` with the first bytes containing the token puts the path in both `Holding` and `Skipped`; one without the token only in `Skipped`.
  - `TestScanStaleTranscriptsOnlyWhenAsked`: without `Transcripts` no `.claude/projects` path is in `Checked`; with it the walked files are read; more than `ScanMaxTranscriptFiles` files stops the walk and adds one `Skipped` line naming the root and the cap.
  - `TestScanStaleCancelledContextStopsTheTranscriptWalk`: a cancelled `ctx` yields a `Skipped` line for each transcript root and no `Holding` from them; the fixed-list files still read (they are cheap and bounded).
  - `TestScanStaleTranscriptBudgetStopsTheWalk`: `ScanTranscriptBudget` set to `time.Nanosecond` for the test (restore it in `t.Cleanup`; the test is not parallel) and a fake `Walk` of many files: the walk stops at the first `visit` that sees the expired context, and one `Skipped` line names the root and the time bound (the spec's "a time bound").
  - `TestScanStaleReadsTheModelServerTokenFileWhenItDiffers`: `Config.Table.TokenFile` a different path than `Token.Path` is checked (and listed in `Checked`); the same path is not.
  - `TestScanStaleSkipOptionAndOrphan`: `Skip` removes a path from `Checked`; the orphan file existing sets `Orphan` without a `ReadCapped` call on it.
  - `TestScanStaleSlotProfilesPathMatchesTheProfilesPackage`: for a scratch `HOME`/config home, the list's slot-profiles path equals `profiles.SlotPath()` (same scratch-home redirects as the other tests of that package).
  - `TestOsScanRefusesFifoDeviceAndSymlinkToOne` (real `osScan{}` in `t.TempDir()`): `syscall.Mkfifo`; `ReadCapped` on it returns `ScanFailed` without blocking (use a 2 s test timeout guard), a symlink to the FIFO is refused the same way, a regular file over `max` returns exactly `max` bytes with `ScanSkipped`, a missing path `ScanAbsent`, a directory `ScanFailed`.
  - `TestRealScanRefusesUnderTest`: `realScan{}.ReadCapped` returns an error, `Walk` too.
- [ ] **Step 2: Run and see them fail.** `cd wt && go test ./internal/modelsetup -run 'TestScanStale|TestOsScan|TestRealScan'`. Expected: build failure (`ScanFS`, `ScanStale` undefined).
- [ ] **Step 3: Implement.** Non-obvious: `osScan.ReadCapped` does `os.Lstat`; a symlink is followed once with `os.Stat` and refused unless the target is regular; open with `O_RDONLY|O_NONBLOCK`; `io.ReadAll(io.LimitReader(f, max))` and then one more byte read to decide `ScanSkipped`. `Walk` uses `filepath.WalkDir`, visits regular files only, never follows symlinks. The transcript walk runs under `context.WithTimeout(ctx, ScanTranscriptBudget)`; a deadline reached mid-walk is a `Skipped` line, not a failure. `modelsetup`'s `TestMain` only isolates the config home (there is no sweep of real seams to join), so it needs no change: `realScan`'s own `testing.Testing()` refusal is the guard.
- [ ] **Step 4: Run and see them pass,** then `go test ./internal/modelsetup`. `go vet ./internal/modelsetup`.
- [ ] **Step 5: Commit.**
  ```
  git add wt/internal/modelsetup/stalecopies.go wt/internal/modelsetup/env.go wt/internal/modelsetup/stalecopies_test.go wt/internal/modelsetup/fakes_test.go
  git commit -m "feat(modelsetup): a bounded, names-only scan for copies of an old token (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.5: ApplyService writes the token, verifies, reports (and the sentinel test)

**Files:**
- Modify: `wt/internal/modelsetup/serviceapply.go` (the `StepRotateToken` case, `ServiceResult.NewFingerprint` and `.Stale`), `wt/internal/modelsetup/service.go` (the `ServiceResult` type, if PR 1 defined it there)
- Test: `wt/internal/modelsetup/serviceapply_test.go`

**Interfaces:**
- Consumes: PR 1's `ApplyService`, its wait step, `ServiceResult.Changed`, `RestartLastPath`; Task 2.2 `newToken`; Task 2.3 plan; Task 2.4 `ScanStale`; `tokenfile.Fingerprint`.
- Produces: `ServiceResult` gains `NewFingerprint string` and `Stale StaleReport`; the rotate recovery text in `ServiceResult.Recovery`.

Behaviour: inside PR 1's `WithLock`, for `StepRotateToken`: read the old file with `env.FS.ReadFile` and keep `strings.TrimSpace` of it in a local string only (a read error or empty file is an empty old token, which matches nothing); `newToken(env)`; `env.FS.WriteAtomic(step.Path, []byte(tok+"\n"), 0o600)` (PR 1 made that durable). On error: `Failed = &step`, `Err` wraps the error text only, **`Changed` stays false**, nothing else runs, the old file is untouched. On success: `Changed = true`, `NewFingerprint = tokenfile.Fingerprint(tok)`, no `FS.Backup`, no second file. The restart and wait steps are PR 1's (the wait reads the file's current content, so it pings with the new token). After the last step (success or a failed wait) `Stale = ScanStale(ctx, env, ServiceState{Home: p.Home, ConfigHome: p.ConfigHome, Token: TokenFileState{Path: p.TokenFile}}, old, ScanOptions{Transcripts: p.ScanTranscripts})`: `ApplyService` gets only the plan, so Task 2.3 put `Home`, `ConfigHome` and `ScanTranscripts` on `ServicePlan`. Recovery after a write plus a failed restart: `the new token is in PATH (fingerprint FP) but the server may still hold the old one: run wt-model restart, then wt-model token status`. `--no-restart` result notes: `the server still holds the old token: run wt-model restart`.


- [ ] **Step 1: Write the failing tests** (what/why comments; fixtures from PR 1's apply tests: managed, loaded agent, record, `f.rand` set, the fake `Sessions` of Task 1.4 (it records `Sessions` in `f.calls`), `RestartPoll` shrunk like PR 1's tests; knob names are exactly Task 1.4's list: `pingErr`, `pingErrs`, `pingTokens`, `writeErr`, `bootstrapFailFirst`, `rand`, `fileNames()`):
  - `TestApplyServiceRotateWritesThenRestartsThenVerifies`: `f.calls` order is `FS.Lock begin`, `FS.WriteAtomic <the token file's path> 0600`, `Launchd.Kickstart`, then the wait's `Net.Ping` (the fake's `f.pingTokens` holds the file's new content, not the old, for the wait's ping), `FS.Lock end`; `res.Changed`, `res.Err == nil`, `res.NewFingerprint == tokenfile.Fingerprint(newToken)`.
  - `TestApplyServiceRotateReadsSessionsFirst`: run `ObserveService` + `BuildServicePlan` + `ApplyService` against one fake; the index of the first `Sessions` entry in `f.calls` is lower than the index of the `FS.WriteAtomic` entry for the token path (a relative-order assertion only; the fake `Sessions` seam takes no token and `pingTokens` holds only apply-time pings, so nothing here asserts which token the sessions read used).
  - `TestApplyServiceRotateRefusalLeavesOldFileByteForByte`: for each Task 2.3 refusal fixture (symlink, directory, dangling, not owned, no agent, disagreement, `KindRead`): `ObserveService` then `BuildServicePlan` error out, and the test (skipping `ApplyService`, which cannot be handed a refused plan) asserts `f.files[path]` equals its bytes before, and that `f.calls` holds no `FS.WriteAtomic`, `FS.Chmod`, `FS.Remove`, `FS.WriteNew`, `FS.Backup` or `Launchd.Bootstrap|Bootout|Kickstart` call: observing and planning are read-only, which is what "refuses before it writes" means.
  - `TestApplyServiceRotateWriteFailureIsNotChanged`: `f.writeErr[path] = errors.New("disk full")`: `Changed == false`, `Failed != nil`, no `Launchd.` call, the old bytes intact, `Err` mentions `disk full`.
  - `TestApplyServiceRotateWrittenButNeverAnswersIsChanged`: `f.pingErr` set (every `Net.Ping` fails): `Changed == true`, `Err != nil`, `Recovery` contains `wt-model restart` and `res.NewFingerprint != ""`.
  - `TestApplyServiceRotateWritesNoBackup`: no call starts with `FS.Backup`, `f.fileNames()` after the run equals before plus nothing (the token file already existed) and the old bytes appear in no other file.
  - `TestApplyServiceRotateNoRestartWritesOnly`: plan with `NoRestart`: only the write, no `Launchd.` call, `res.Notes` contains `wt-model restart`.
  - `TestApplyServiceRotateReportsStaleCopiesByName`: the old token planted in a fake scan `models.json`: `res.Stale.Holding` equals `[that path]`, and the reminders are present.
  - `TestRotateNeverPrintsTheToken` (the sentinel): old token `"SENTINEL-OLD-" + 32 filler chars`, new token derived from `f.rand`; run observe, plan, `plan.Format()`, `ApplyService` with a collecting `progress`; join `plan.Format()`, every progress line, `fmt.Sprintf("%+v %#v %v", plan, res, res.Err)`, `res.Recovery`, `strings.Join(res.Notes, "\n")`, `fmt.Sprintf("%+v", res.Stale)` and `strings.Join(f.calls, "\n")`. Neither token may occur in it; the new token occurs exactly in `f.files[path]` and `f.pingTokens`, the old only as the pre-run file content (no apply-time ping uses it: the wait pings with the new file's content). Run it again with the write-failure and written-but-never-answers fixtures.
- [ ] **Step 2: Run and see them fail.** `cd wt && go test ./internal/modelsetup -run 'TestApplyServiceRotate|TestRotateNeverPrintsTheToken'`. Expected: failures such as `unknown step kind "rotate-token"` and missing `NewFingerprint`.
- [ ] **Step 3: Implement** as described; the old token never leaves `ApplyService`'s frame (not on `ServiceResult`, not in an error, not in `progress`).
- [ ] **Step 4: Run and see them pass,** then `go test ./internal/modelsetup` and `go test ./internal/modelsetup -run TestApplyService` with `GOMAXPROCS=1`.
- [ ] **Step 5: Commit.**
  ```
  git add wt/internal/modelsetup/serviceapply.go wt/internal/modelsetup/service.go wt/internal/modelsetup/serviceapply_test.go wt/internal/modelsetup/fakes_test.go
  git commit -m "feat(modelsetup): rotate writes the new token, restarts, verifies and names the stale copies (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.6: Token status (ObserveTokenStatus and Format)

**Files:**
- Create: `wt/internal/modelsetup/tokenstatus.go`
- Modify: `wt/internal/modelsetup/service.go` (`ServiceObserve` gains `SkipSessions bool`: PR 1 reserved the empty struct)
- Test: `wt/internal/modelsetup/tokenstatus_test.go`, goldens `wt/internal/modelsetup/testdata/token_status_holds.golden`, `token_status_stale.golden`, `token_status_unreachable.golden`

**Interfaces:**
- Consumes: `ObserveService(ctx, env, ServiceObserve{SkipSessions: true})` (this task adds the field: when set, `ObserveService` does not call `env.Sessions`, so a read-only command asks no session endpoint and `Sessions.Outcome` stays `SessionsNoServer`), `readTokenFile`, `servestate.Record.Endpoint(token string) (modelping.Endpoint, error)`, PR 1's unexported `serviceEndpoint` for no record (read its real signature in `serviceapply.go` and call it as is), `Env.Net.Ping` (returns `(modelapi.Ping, modelping.Kind, string, error)`: use its returned `Kind` and the error text, not a second `Classify`), `modelping.Clean`, `ScanStale`, `modelmode.RemoteTokenPath`, `env.Config.Read().ParseErr`.
- Produces (contract names):
  ```go
  type HoldsState int // HoldsYes, HoldsNo, HoldsUnreachable
  type CopyState string // "same" | "differs" | "absent"
  type TokenStatus struct {
  	File        TokenFileState
  	Record      RecordState
  	Holds       HoldsState
  	HoldsReason string // cleaned; the sentence after "no — " or the reason in "not reachable (...)"
  	Copies      []struct{ Path string; State CopyState }
  	Holders     []string // scan Holding, names only
  	Orphan      string
  	ConfigErr   string // cleaned text of config.toml's parse error; "" when it read (spec: exit 1 when config is unreadable)
  }
  type TokenStatusWant struct{ ScanTranscripts bool }
  func ObserveTokenStatus(ctx context.Context, env Env, w TokenStatusWant) TokenStatus
  func (s TokenStatus) Format() string
  ```
  Holds: ping `Record.Record.Endpoint(tok)` when `Record.Seen`, else `serviceEndpoint` (the plist's `--listen`), with the file's token: a nil error is `HoldsYes`; a returned `Kind == modelping.KindUnauthorized` is `HoldsNo`, with reason ``started before the file changed; run `wt-model restart` `` when `Record.Seen && File.ModTime.After(Record.Record.Started)`, else ``the server holds a different token; run `wt-model restart` `` (without a record there is no start time to compare, so the first wording is never used then); any other failure (no answer, TLS trust, a wrong kind of server) is `HoldsUnreachable` with `modelping.Clean(message)`. No readable file (`!File.Exists`, `KindRead`, `KindStat`, `KindEmpty`): no ping, `Holds` unreachable with reason `no token to check`. A loose file is not pinged either (serve would refuse to load it): `Holds` unreachable with reason ``the token file is loose; run `chmod 600 PATH` ``, and `Format` prints `fingerprint  not read (the file is loose)`: a loose file is never read (PR 1's rule, Task 2.2), so the state holds no fingerprint for it. `ConfigErr` is `modelping.Clean(env.Config.Read().ParseErr.Error())` when set.
  Copies: one entry for `modelmode.RemoteTokenPath(configHome)`: `same` when its trimmed content equals the token, `differs`, or `absent`; comparison happens in memory, nothing printed. `Holders` come from `ScanStale(..., ScanOptions{Transcripts: w.ScanTranscripts, Skip: [remote copy path]})`.

`Format()` is the spec block, one line per row, and uses the spec's exact strings, including its `—` (the style guide's V5 allows it in prose; this is output, not a plan golden, so the plan goldens' ASCII rule does not apply to it). Times are formatted in the value's own location, never `.Local()`, so a golden does not depend on the machine's zone (fixtures use UTC): `token file   PATH`, `mode         0600 (ok)` or `0644 (loose: chmod 600 PATH)`, `modified     2026-11-20 10:09:22`, `fingerprint  3fa91c07` (when `Short`: second line `warning     the token is shorter than 32 characters; wt-model token rotate replaces it with a generated one`), `server       pid 4242, listening 127.0.0.1:8787, started 2026-11-30 18:38:00` (or `server       no runtime record`), `server holds this token   yes` / `no — REASON` / `not reachable (REASON)`, and when `ConfigErr` is set a line `config       cannot be read: REASON` before the server rows, then `client copies on this machine`, the copy lines indented two spaces with a padded state, then `  files holding the current value: A, B` (or `none`), and `  orphan: PATH (not read by wt; delete it)` when set.

- [ ] **Step 1: Write the failing tests** (what/why comments; fixtures use the fake env with a record `pid 4242`, listen `127.0.0.1:8787`, `Started` 2026-11-30 18:38:00 UTC):
  - `TestTokenStatusHoldsYesWhenThePingAccepts`, `...HoldsNoStartedBeforeTheFileChanged` (file mtime after `Started`; fake ping unauthorized), `...HoldsNoDifferentTokenWhenFileIsOlder`, `...HoldsUnreachableWithTheReason` (fake ping error `connection refused`).
  - `TestTokenStatusPingsWithTheFilesToken`: `f.pingTokens == [the file's token]`.
  - `TestTokenStatusWithoutARecordNeverClaimsStartedBeforeTheFileChanged`: no record, unauthorized ping: reason is the `different token` wording.
  - `TestTokenStatusReadsNoSessionsAndWritesNothing`: `f.calls` holds no `Sessions` call and no `FS.WriteAtomic`, `FS.Chmod`, `FS.Remove`, `FS.WriteNew`, `FS.Backup` or `Launchd.Bootstrap|Bootout|Kickstart` call (the read-only promise, and that `SkipSessions` is honoured).
  - `TestTokenStatusCarriesAConfigParseError`: `f.configFile.ParseErr` set: `ConfigErr` is non-empty and `Format` says it.
  - `TestTokenStatusUnreadableFilesNeverPing`: missing, empty, `KindRead` and loose files make no `Net.Ping` call and set `Holds == HoldsUnreachable`; the missing and empty cases are what the command turns into exit 1 (Task 2.7).
  - `TestTokenStatusCopiesSameDiffersAbsent` (remote client file equals, differs, missing).
  - `TestTokenStatusShortTokenWarnsAndFormatNeverShowsIt`: a 5-character token: the warning line is in `Format()`, the token is not.
  - `TestTokenStatusFormatMatchesTheGoldens` (three goldens via `UPDATE_GOLDEN=1`) and `TestTokenStatusFormatIsDeterministic`; the golden for the stale case contains exactly ``server holds this token   no — started before the file changed; run `wt-model restart` ``.
  - `TestTokenStatusNeverPrintsTheToken` (sentinel): the sentinel appears in none of `Format()`, `%+v` of the status, or `f.calls`; it is in `f.pingTokens` only.
- [ ] **Step 2: Run and see them fail.** `cd wt && go test ./internal/modelsetup -run TestTokenStatus`. Expected: build failure (`ObserveTokenStatus` undefined).
- [ ] **Step 3: Implement.** `ObserveTokenStatus` is read-only: it never calls `Launchd` mutators, `WriteAtomic`, `Chmod` or `Remove` (assert that in a test by checking `f.calls` has no such prefix).
- [ ] **Step 4: Run and see them pass,** then `go test ./internal/modelsetup`.
- [ ] **Step 5: Commit.**
  ```
  git add wt/internal/modelsetup/tokenstatus.go wt/internal/modelsetup/tokenstatus_test.go wt/internal/modelsetup/testdata/token_status_holds.golden wt/internal/modelsetup/testdata/token_status_stale.golden wt/internal/modelsetup/testdata/token_status_unreachable.golden
  git commit -m "feat(modelsetup): token status asks the server whether it holds the file's token (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.7: The wt-model token commands

**Files:**
- Create: `wt/cmd/wt-model/token.go`
- Modify: `wt/cmd/wt-model/main.go` (`rootCmdOver` AddCommand at ~61: add `tokenCmd(h, rt.Record)` after `stopCmd`), `wt/cmd/wt-model/help_test.go` (`wtModelCommandFloor` 35 to 38)
- Test: `wt/cmd/wt-model/token_test.go`, `wt/cmd/wt-model/service_fakes_test.go` (the `Scan` override, below)

**Interfaces:**
- Consumes: PR 1's `(*host).runServicePlan(cmd, rec, serviceRun{Want, DryRun, Yes, Success})`, `h.serviceEnv`, `h.confirmChange`; Task 2.5 `ServiceWant.ScanTranscripts`; Task 2.6 `ObserveTokenStatus`; `cli.NoTerminalRefusal`, `exitcode.New`.
- Produces: `func tokenCmd(h *host, rec servestate.Store) *cobra.Command` (group `token`, `Args: cobra.NoArgs`, no `RunE`), with `status` (`--scan-transcripts`) and `rotate` (`--dry-run --yes --no-restart --scan-transcripts`). Both have `Short`, a `Long` that ends in the exit-code table, and an `Example` with `--dry-run` first then `--yes` (rotate) (style guide C1 to C9, N1 to N7). `rotate`'s `Success` prints on stdout `wt-model: token rotated: fingerprint XXXXXXXX` (or `wt-model: token written: fingerprint XXXXXXXX (server not restarted)` with `--no-restart`), then the stale report: `files still holding the old token: A, B` or `no known file holds the old token`, the `Skipped` lines, then each reminder, one per line, all on stdout. `status` prints `Format()`, and a short-token warning on stderr as `wt-model: warning: the token is shorter than 32 characters; run 'wt-model token rotate' to replace it with a generated one`. The one local helper `capRunes` is PR 3's, not needed here.

Exit codes: rotate's come from `runServicePlan` (0, 1, 2, 3); `status` prints its block first, then returns `exitcode.New(1, err, false)` (main prints the `wt-model: ` prefix) with text `no readable token file at PATH: <reason and way out>` when `File` is missing, unreadable or empty, or `config.toml cannot be read: REASON` when `ConfigErr` is set (the spec's "could not": no readable token file, unreadable config), else nil. A loose file prints and exits 0.

- [ ] **Step 1: Write the failing tests** (what/why comments), over PR 1's cmd-level double `serviceFakes` (`service_fakes_test.go`; `modelsetup`'s own `fakeEnv` lives in a `_test.go` file and cannot be imported). That double has no fake FS: these tests use REAL files under `f.home` (`t.TempDir()`), symlinks included (`os.Symlink` for the symlink and dangling-link cases, `os.Mkdir` for the directory case; the real `realFS` already has `Readlink` from Task 2.2 and guards only its mutating calls, so reads of these fixtures need nothing more). A not-owned token file cannot be made without `chown`, so the cmd tests do not cover `NotOwned`; Task 2.5's modelsetup tests do. Add one thing to the double in this task: `f.scan`, a small `ScanFS` (a `map[string][]byte` of path to content plus a `scanAsked []string` that records every `ReadCapped`/`Walk` path) that `f.Env()` installs as `Env.Scan`, so a stale-copy scan never sees the real `~` (the real `realScan` refuses under `testing.Testing()`, so an uninstalled fake would make every scan skip instead of read); list the file in the commit:
  - `TestTokenRotateDryRunChangesNothing`: `--dry-run` prints the plan (contains `replace the token file`), exit 0, no `WriteAtomic`, no `Kickstart`, no `confirmChange` call.
  - `TestTokenRotateYesSkipsTheQuestionAndPrintsTheFingerprint`: `--yes`: stdout contains `wt-model: token rotated: fingerprint ` plus 8 hex, the file changed, one kickstart.
  - `TestTokenRotateNoTerminalIsExit3` (`confirmChange` returns `cli.ErrNoTerminal`-wrapped), `TestTokenRotateDeclinedIsExit3`: `exitcode.Of(err) == 3` and the old file is byte-for-byte intact.
  - `TestTokenRotateRefusalIsExit1`: a symlinked token file gives exit 1, the message names the link target, nothing written.
  - `TestTokenRotateExit2WhenTheNewServerNeverAnswers`: written, ping fails: exit 2, stderr names `wt-model restart`.
  - `TestTokenRotateNoRestartPrintsTheServeCommandAndRestartsNothing`.
  - `TestTokenRotateWarnsInsideASession`: PR 1's in-session fixture gives `wt-model: warning: ` on stderr and no refusal.
  - `TestTokenRotateScanTranscriptsFlagReachesTheScan`: with `--scan-transcripts` the fake `ScanFS` is asked for the `.claude/projects` root, without it never.
  - `TestTokenCommandsRejectArguments`: `status extra` and `rotate extra` are usage errors (`Args: cobra.NoArgs`), exit 1, nothing changed.
  - `TestTokenStatusPrintsTheBlockAndExits0`, `TestTokenStatusExit1WhenThereIsNoTokenFile`, `TestTokenStatusExit1WhenConfigCannotBeRead`, `TestTokenStatusLooseFileIsExit0WithFingerprintNotRead`, `TestTokenStatusShortTokenWarnsOnStderr` (stderr, not stdout).
  - `TestTokenCommandsNeverPrintTheToken` (sentinel): run status and rotate (success, dry-run, refusal, exit 2) with a sentinel token; stdout, stderr and the returned error text contain neither the old nor the new token.
  - `TestTokenHelpIsComplete`: `status` and `rotate` `Long` contain `Exit codes` and the numbers 0 to 3 (rotate), `Example` has `--dry-run` before `--yes`; the existing help walk (`TestWtModelHelpNamesNoOldCommand`, which holds `wtModelCommandFloor`) must pass with the floor raised, and `TestOneErrorLineThroughTheWtModelTree` (error_line_test.go) walks the same tree.
- [ ] **Step 2: Run and see them fail.** `cd wt && go test ./cmd/wt-model -run 'TestToken'`. Expected: `unknown command "token"` or build failure (`tokenCmd` undefined).
- [ ] **Step 3: Implement** the command: `status` builds the env from `h.serviceEnv()`, sets `env.Record = rec`, calls `ObserveTokenStatus(ctx, env, w)`; `rotate` is `h.runServicePlan(cmd, rec, serviceRun{Want: modelsetup.ServiceWant{Op: modelsetup.OpRotate, NoRestart: noRestart, ScanTranscripts: scan}, DryRun: dry, Yes: yes, Success: ...})`. Raise `wtModelCommandFloor` (35 after PR 1) to 38 (`token`, `token status`, `token rotate`) and confirm: `go test ./cmd/wt-model -run 'TestWtModelHelpNamesNoOldCommand|TestOneErrorLineThroughTheWtModelTree'`.
- [ ] **Step 4: Run and see them pass,** then the whole package: `go test ./cmd/wt-model` and the single-P pass `GOMAXPROCS=1 go test ./cmd/wt-model`. Also `go test ./internal/depcheck` (no banned import was added).
- [ ] **Step 5: Commit.**
  ```
  git add wt/cmd/wt-model/token.go wt/cmd/wt-model/main.go wt/cmd/wt-model/token_test.go wt/cmd/wt-model/service_fakes_test.go wt/cmd/wt-model/help_test.go
  git commit -m "feat(wt-model): token status and token rotate commands (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.8: The Setup tab's token-check line

**Files:**
- Modify: `wt/internal/modelsetup/observe.go` (`State.TokenCheck`, filled by `Observe` in local mode), `wt/internal/modeleditor/setup_view.go` (`setupStatusLines(st, home)` at ~236 gains a `restartKey bool` parameter; its caller `setupBody` passes `setupControlBlocked() == ""`)
- Test: `wt/internal/modelsetup/observe_test.go`, `wt/internal/modeleditor/setup_tab_test.go`

**Interfaces:**
- Consumes: Task 2.2's `readTokenFile(env, path)` (reads through `env.FS` only, fills `Problem` and `Fingerprint`), Task 2.6 `HoldsState`, the server check `Observe` already ran (`State.Server`: `Checked`, `OK`, `Kind`, `URL`) and `State.Token` (`modelmode.TokenState`: `Path`, `Exists`, `Loose`, `Empty`, `Err`), `setupControlBlocked()` (line 785 of `setup_tab.go`: what R's gate already uses).
- Produces:
  ```go
  type TokenCheck struct {
  	Checked     bool       // a sound token file was read this Observe
  	Fingerprint string
  	Holds       HoldsState // from the server check Observe already ran: Server.OK -> HoldsYes, Server.Kind == modelmode.KindUnauthorized -> HoldsNo, anything else -> HoldsUnreachable
  }
  // State gains: TokenCheck TokenCheck
  func setupStatusLines(st modelsetup.State, home string, restartKey bool) []editorkit.Line
  ```
  `modeview.TokenLine` is NOT touched (the session Mode tab shares it). `Observe` makes no new ping: after `modelmode.Observe` it calls `readTokenFile(env, st.Token.Path)` once and derives `Holds` from `st.Server`. `Checked` is true only when all of these hold, because the ping must have been made with that file's token to a server that is the local one: `st.Resolution.Mode == modelmode.ModeLocal`; `st.Token.Path != ""` and the file reads with no `Problem`; `st.Server.Checked`; and neither `WT_MODEL_TOKEN` (a literal beats the file), nor `WT_MODEL_URL` (it points the ping elsewhere), is set in `env.Host.Getenv` (an env token file is already what `Token.Path` names).

Line: an unlabelled `editorkit.Line` (it continues the `token` group, so it drops with it and needs no `statusDropOrder` entry) right after the `modeview.TokenLine`, text `ok (3fa91c07); server holds it`, `ok (3fa91c07); restart needed (press R)` (HoldsNo **and** `restartKey`), `ok (3fa91c07); server does not hold it` (HoldsNo, R cannot act), nothing at all for `HoldsUnreachable` or `!Checked` (the server-check row already says why). Remote and native modes: no line.

- [ ] **Step 1: Write the failing tests:**
  - `TestObserveFillsTokenCheckInLocalMode` (modelsetup; reuse `obsConfigured`, `obsTokenPath`, `obsFakeToken`, and call `Observe(context.Background(), f.Env(), ObserveOptions{})` as its neighbours do): accepted ping (`f.ping` set, as `TestObserveReportsAParseErrorAndStillFillsTheRest` does) gives `Checked`, `Fingerprint == tokenfile.Fingerprint(obsFakeToken)`, `Holds == HoldsYes`; `f.pingErr = &modelping.UnauthorizedError{...}` gives `HoldsNo`; a refused-for-another-reason ping gives `HoldsUnreachable`; a loose (`f.modes` 0644) or missing file gives `Checked == false`; remote and native give the zero `TokenCheck`; `fmt.Sprintf("%+v", st.TokenCheck)` has no token.
  - `TestObserveLeavesTokenCheckUncheckedWhenAnEnvOverrideChangedThePing`: `WT_MODEL_TOKEN` set, and separately `WT_MODEL_URL` set, in `f.env`: `Checked == false`, so the row never claims what the file holds when the ping did not use it.
  - `TestSetupTabTokenRowSaysServerHoldsIt` and `TestSetupTabTokenRowSaysRestartNeeded` (modeleditor): the rendered body contains `restart needed (press R)` only when R is not blocked, and `server does not hold it` when it is (block R with the mode choice: observed state local but `st.want.Mode` moved to native, which `setupControlBlocked` reports as "choose local first"), and never prints a token (extend `TestSetupTabNeverShowsASecret` with the sentinel and the new state).
  - Existing guards run unchanged and must stay green: `TestSetupTabFitsTheTerminalInEveryPhase` (add one fixture phase with `HoldsNo` so the extra line is measured at 80x24) and `TestSetupTabHintsNameOnlyKeysThatAct` (the hints name `R` only when it acts: no change expected; add an assertion that the status line and the hint agree).
- [ ] **Step 2: Run and see them fail.** `cd wt && go test ./internal/modelsetup -run TestObserveFillsTokenCheck && go test ./internal/modeleditor -run 'TestSetupTabTokenRow'`. Expected: unknown field `TokenCheck` / missing text.
- [ ] **Step 3: Implement.** The `Holds` mapping reuses the server-check classification already in `State` (read its field names there, do not add a ping).
- [ ] **Step 4: Run and see them pass,** then `go test ./internal/modelsetup ./internal/modeleditor` and `GOMAXPROCS=1 go test ./internal/modeleditor`. Look at the real screen at 80x24 through the pty driver in the TUI-screens memory note if the fit test needed a change.
- [ ] **Step 5: Commit.**
  ```
  git add wt/internal/modelsetup/observe.go wt/internal/modelsetup/observe_test.go wt/internal/modeleditor/setup_view.go wt/internal/modeleditor/setup_tab_test.go
  git commit -m "feat(modeleditor): the Setup tab says whether the server holds the token file's token (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.9: Docs and CHANGELOG for status and rotate

**Files:**
- Modify: `wt/docs/wt-model-server.md` (Commands table at ~29: rows for `token status` and `token rotate`; the rotation bullet under "The token file" at ~161-163), `wt/docs/wt-model.md` (a `## wt-model token` section beside `wt-model alias`/`identity`/`usage`: what each prints, the exit table, the stale-copy list, the `--scan-transcripts` limits; linked from the Commands table), `docs/guides/13-deployment-use-cases.md` (the rotation sentence at ~42), `wt/docs/wt-session.md` (the token-file layout at ~47-65: the fingerprint and the two commands), `docs/guides/00-config-map.md` (rows at lines 23 and 26: writers gain `wt-model token rotate`), `wt/cmd/wt-model/CLAUDE.md` (a bullet: rotate refuses before it writes; no backup; names only; the sentinel tests), root `CLAUDE.md` (line 48, the `wt-model` bullet that lists the host-admin commands `model`, `alias`, `identity`, `gateway`, `served`, `warm`, `cloud-sync`, `litellm`, `stop`, `setup`: add `token` (and `restart`, if PR 1 did not), so the list stays true), `wt/CHANGELOG.md` (`Unreleased` > `Added`: the two commands, `tokenfile.Fingerprint`, the Setup tab line)
- Not touched here (PR 3): guide 13's scp step at ~71 and its curl at ~140, the 401 wording, `ocr.md`.

**Interfaces:** none (prose only). Rules: the by-hand recipe (`umask 077; head -c 32 /dev/urandom | base64 > FILE`) stays, described as what `wt-model token rotate` does and as the fallback; no live model counts or snapshots in guides (the guides-are-state-independent rule: show the command); the home path is written `/Users/user_name`; the stale-copy reminder about remote clients says `wt token import` and leaves `copy-to` to PR 3; every command shown says what it prints and its exit codes. The `modelserver/auth.go` `tokenCreateCmd` text stays (its tests are pinned).

- [ ] **Step 1: Write the doc edits** above. Grep first for every place that tells a reader to rotate by hand: `grep -rn "head -c 32\|server.token" docs/guides wt/docs CLAUDE.md | cut -c1-160` (from the repo root), and update only those that describe rotation (not the creation path `wt-model setup` makes).
- [ ] **Step 2: Check the docs.** `cd <repo root> && bin/check-links` (it lists `git ls-files '*.md'` relative to the current directory, so run it from the root; expect exit 0; the new files, if any, must be `git add`ed first); if a Go test reads these pages (`cd wt && grep -rln "wt-model-server.md" . --include='*_test.go'` names any), run it; and a final `grep -rn "wt-model token" wt/docs docs/guides | wc -l` to see the new pages are linked.
- [ ] **Step 3: Commit.**
  ```
  git add wt/docs/wt-model-server.md wt/docs/wt-model.md docs/guides/13-deployment-use-cases.md wt/docs/wt-session.md docs/guides/00-config-map.md wt/cmd/wt-model/CLAUDE.md CLAUDE.md wt/CHANGELOG.md
  git commit -m "docs: wt-model token status and rotate (Refs #790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

### Task 2.10: Gate, live check on a scratch label, and the pull request

**Files:** none new. `/tmp` scratch only for the PR body.

- [ ] **Step 1: Run the gate in the background.** Use the Bash tool with `run_in_background: true` and no inner `&`:
  ```
  cd /Users/keith/github/ohanaverse/local-ai-setup/.worktrees/token-lifecycle && make pre-pr > "$TMPDIR/pre-pr-2.log" 2>&1; echo "GATE_EXIT=$?" >> "$TMPDIR/pre-pr-2.log"
  ```
  The completion notice's exit status is the wrapper's; read the real result with `tail -5 "$TMPDIR/pre-pr-2.log"` and look for `GATE_EXIT=0`. It takes about 5 minutes. If it is red only in `internal/modelclient` 30 ms or 3 s timing tests, rerun idle and run that test alone before believing it; never push on red.
- [ ] **Step 2: Fix until green.** For each failing step the log names, run just that package (`cd wt && go test ./internal/<pkg> -run <Test>`), fix, commit the fix with exact `git add <paths>` and `Co-Authored-By: Claude Code <noreply@anthropic.com>`, and rerun the gate. A `bin/check-config-dirs-untouched` failure means a test reached the real config home: find the test that skipped the `HOME`/`WT_REGISTRY`/`WT_LITELLM_CONFIG` redirects.
- [ ] **Step 3: Live check on a scratch label (agent-runnable, never the real agent).** This is the spec's Testing "live check" and reuses PR 1's T1.0 scratch harness (label `local.wt-model.scratch`, a free port that is not 8787, scratch `HOME`/`XDG_CONFIG_HOME` in the plist, `wt-model litellm set --url http://127.0.0.1:DEAD --api-key x` into the scratch home, binaries built into `$(mktemp -d)`). Against that scratch server, with the real `wt-model token rotate --yes` and `wt-model token status`: confirm status says the server holds the token, rotate ends with a new fingerprint different from the old one, status says it holds the new token and the old token gets 401 (checked by `wt-model token status` before and after, never by printing a token or putting one in argv), and `ls` of the scratch config home shows no backup file. Then boot out the scratch label and delete the scratch directory. Record the fingerprints (8 hex each) and the exit codes in the PR body as evidence.
  **Not an agent task:** the real rotation of the live server (and any `wt-model token rotate` against the real `local.wt-model.serve`-style agent or the real `~/.config/wt-model/server.token`). The owner runs it from a plain terminal after merge and `make install`, per the spec's rollout section.
- [ ] **Step 4: Open the PR.** Write the body to a file (the worktree guard refuses commands whose prose quotes git mutations) and create the PR with `--body-file`, stacked on PR 1's branch:
  ```
  gh pr create --base feat/token-lifecycle-1-restart --head feat/token-lifecycle-2-token-status-rotate --title "wt-model token status and rotate (Refs #790)" --body-file "$TMPDIR/pr2-body.md"
  ```
  The body has: what the PR adds (the two commands, Fingerprint, the scan, the Setup line), the exit-code table, the scratch live-check evidence from Step 3, the owner's rollout steps, the line `Refs #790` (never `close`, `fix` or `resolve` followed by `#790`, and no "then close #790" anywhere), and ends with `🤖 Generated with [Claude Code](https://claude.com/claude-code)`.
- [ ] **Step 5: Push only on a green gate,** after re-checking that the branch is still based on PR 1's head (`git fetch` then `git log --oneline origin/feat/token-lifecycle-1-restart..HEAD` shows only this PR's commits). Never force-push.
## PR 3: client side: wt token import, wt-model token copy-to, messages, docs

This PR gives a client machine a way to receive a rotated token and makes the client's 401 say where its token came from. It adds `wt token import` (framed stdin input, a server check, the Mode tab's remote plan underneath), `wt-model token copy-to HOST` (ssh to `wt token import --handshake`, token on stdin only after a ready line), the `UnauthorizedError` source wording with its pinned tests, hidden `wt token rotate|status|copy-to` pointer stubs, the TLS hint and heartbeat note, and the docs. Branch `feat/token-lifecycle-3-client`, stacked on PR 2: in the shared worktree `.worktrees/token-lifecycle` (no new worktree), with `feat/token-lifecycle-2-token-status-rotate` checked out and pushed, run `git switch -c feat/token-lifecycle-3-client`, then work there. Every `go test` below runs from `.worktrees/token-lifecycle/wt` under the scratch environment `export S=$(mktemp -d); export TESTENV="HOME=$S XDG_CONFIG_HOME=$S/xdg WT_REGISTRY=$S/registry.toml WT_LITELLM_CONFIG=$S/litellm.yaml"` and is written `env $TESTENV go test ...`. A token value is never printed, put in argv or env, or written to a failure message: tests use sentinels and assert on their absence, never print them with `%q`/`%v`.

Depends on PR 1 and PR 2 (their commits are already in this branch's history, because the branches stack in the one shared worktree; they are not on `main` until they merge): `confirmChange` seam, `tokenCmd(h, rec)` in `cmd/wt-model/token.go`, `tokenfile.Fingerprint/Short/MinLength`, `modelsetup.ObserveService`.

### Task 3.1: import input framing

**Files:**
- Create: `wt/internal/modelmode/tokenimport.go`, `wt/internal/modelmode/tokenimport_test.go`

**Interfaces:**
- Consumes: `modelmode.Secret`.
- Produces: `const ImportHandshakeLine = "wt-token-import v1 ready"`, `const ImportMaxBytes = 4096`, `type ImportInputError struct{ Rule string }` (`Error()` = `"the token input was refused: " + Rule`), `func ReadImportToken(r io.Reader) (Secret, error)`, and the rule constants, whose values are fixed here because tests and `wt token import`'s output quote them and none may contain an input byte:

```go
const (
	ImportRuleEmpty     = "the input is empty"
	ImportRuleNoNewline = "the input does not end in a newline (it may be cut short)"
	ImportRuleOneLine   = "the input must be exactly one line"
	ImportRuleChars     = "the token may hold only printable ASCII with no spaces"
	ImportRuleLong      = "the input is longer than 4096 bytes"
)
```

- [ ] **Step 1: Write the failing tests**

```go
package modelmode

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// TestReadImportTokenAcceptsOneLine pins the accepted shape: exactly one
// newline-terminated line of printable ASCII, up to ImportMaxBytes in all.
// Why: the importer is fed by another machine's ssh, so anything looser lets
// a truncated or concatenated token become a stored one.
func TestReadImportTokenAcceptsOneLine(t *testing.T) {
	for _, in := range []string{"abcDEF0123-_=+/.\n", strings.Repeat("A", ImportMaxBytes-1) + "\n"} {
		got, err := ReadImportToken(strings.NewReader(in))
		if err != nil || got.Reveal() != strings.TrimSuffix(in, "\n") {
			t.Fatalf("len %d: err = %v, token length %d", len(in), err, len(got.Reveal()))
		}
	}
}

// TestReadImportTokenRefusesBadFraming pins each refusal by rule and that no
// input byte reaches the error text (a sentinel in every input).
// Why: a validation error that quotes its input would print a token.
func TestReadImportTokenRefusesBadFraming(t *testing.T) {
	cases := []struct{ name, in, rule string }{
		{"empty input", "", ImportRuleEmpty},
		{"empty line", "\n", ImportRuleEmpty},
		{"truncated, no newline", "SENTINELtoken", ImportRuleNoNewline},
		{"two lines", "SENTINELone\nSENTINELtwo\n", ImportRuleOneLine},
		{"line then blank line", "SENTINELone\n\n", ImportRuleOneLine},
		{"space", "SENTINEL one\n", ImportRuleChars},
		{"tab", "SENTINEL\tone\n", ImportRuleChars},
		{"carriage return", "SENTINELone\r\n", ImportRuleChars},
		{"non-ASCII", "SENTINEL\xc3\xa9\n", ImportRuleChars},
		{"NUL", "SENTINEL\x00\n", ImportRuleChars},
		{"over long", "SENTINEL" + strings.Repeat("A", ImportMaxBytes) + "\n", ImportRuleLong},
	}
	for _, c := range cases {
		got, err := ReadImportToken(strings.NewReader(c.in))
		var ie *ImportInputError
		if !errors.As(err, &ie) || ie.Rule != c.rule {
			t.Errorf("%s: err = %v, want rule %q", c.name, err, c.rule)
			continue
		}
		if got != "" {
			t.Errorf("%s: a token came back with the refusal", c.name)
		}
		for _, bad := range []string{"SENTINEL", "\xc3", "\x00", "\t", "\r"} {
			if strings.Contains(err.Error(), bad) {
				t.Errorf("%s: the error quotes input (%q)", c.name, bad)
			}
		}
	}
}

// endless is a reader of 'A' that counts what was taken from it.
type endless struct{ n int }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'A'
	}
	e.n += len(p)
	return len(p), nil
}

var _ io.Reader = (*endless)(nil)

// TestReadImportTokenReadsAtMostTheLimit pins the 4 KiB bound on a stream that
// never ends. Why: stdin is another machine's ssh; an unbounded read is a
// memory and hang risk.
func TestReadImportTokenReadsAtMostTheLimit(t *testing.T) {
	e := &endless{}
	if _, err := ReadImportToken(e); err == nil {
		t.Fatal("an endless stream was accepted")
	}
	if e.n > ImportMaxBytes+1 {
		t.Errorf("read %d bytes, limit %d", e.n, ImportMaxBytes+1)
	}
}
```

- [ ] **Step 2: Run, expect failure**

Run: `env $TESTENV go test ./internal/modelmode -run 'TestReadImportToken' -count=1`
Expected: FAIL, `undefined: ReadImportToken` (build failure).

- [ ] **Step 3: Implement**

```go
// ReadImportToken reads the one-line token `wt token import` accepts. It reads
// at most ImportMaxBytes+1 bytes (io.LimitReader). Checks, in order: longer
// than ImportMaxBytes (Long); no newline (empty input is Empty, else
// NoNewline); bytes after the first newline (OneLine); an empty line (Empty);
// any byte outside 0x21-0x7e (Chars). The error is &ImportInputError{Rule: ...}
// carrying one of the ImportRule constants, so it names the rule only. A
// refusal returns the empty Secret. The test row "over long" is the input
// "SENTINEL" + 4096 'A' + "\n" (4105 bytes); the row at ImportMaxBytes-1
// letters plus the newline is exactly 4096 bytes and is accepted, so the
// limit is "at most 4096 bytes including the newline".
func ReadImportToken(r io.Reader) (Secret, error)
```

- [ ] **Step 4: Run, expect pass**

Run: `env $TESTENV go test ./internal/modelmode -run 'TestReadImportToken' -count=1` then `env $TESTENV go vet ./internal/modelmode`
Expected: ok.

- [ ] **Step 5: Commit**

```bash
git add wt/internal/modelmode/tokenimport.go wt/internal/modelmode/tokenimport_test.go
git commit -m "feat(modelmode): frame the token a client imports (#790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

### Task 3.2: the 401 names where the token came from

**Files:**
- Modify: `wt/internal/modelping/endpoint.go`, `errors.go`, `ping.go`, `classify.go`; `wt/internal/modelclient/endpoint.go`, `client.go`, `session.go`; `wt/internal/modelmode/observe.go`; `wt/cmd/wt-session/models.go`
- Test: `wt/internal/modelping/errors_test.go`, `ping_test.go`, `classify_test.go`; `wt/internal/modelclient/endpoint_test.go`, `client_test.go`, `session_test.go`; `wt/internal/modelmode/observe_test.go`, `fakes_test.go`; `wt/cmd/wt-session/native_test.go`

**Interfaces:**
- Consumes: `modelping.Clean`, `Addr`, `modelapi.MsgUnauthorized`.
- Produces: `type TokenSource string` with `TokenSourceConfig = "config"`, `TokenSourceEnvFile = "env-file"`, `TokenSourceEnvLiteral = "env"`; `Endpoint.TokenFile string`, `Endpoint.TokenSource TokenSource`, `Endpoint.Local bool`; `UnauthorizedError{Addr, TokenFile string; Source TokenSource; Local bool}`; `func (e Endpoint) Unauthorized() *UnauthorizedError`; `func (e Endpoint) WithTokenSource(err error) error` (fills source and local mode on a `*UnauthorizedError` found by `errors.As`, passes everything else and nil through). `CheckPing(addr, r)` is unchanged. Local file-backed 401s name `wt-model token status` and `wt-model restart` (import is refused there); remote ones keep copy-to/import.

- [ ] **Step 1: Write the failing tests**

`wt/internal/modelping/errors_test.go`, a new test beside the unchanged exact-string rows (the empty-Source row stays as is):

```go
// TestUnauthorizedErrorWordsTheSource pins the four texts of a 401: with no
// source the old text byte for byte (host callers), and with a source the
// file and where it came from, the rotation way out, and for the literal
// variable the way to stop using it. Why: a rotated token is the usual cause
// and the old text sent the reader to a config key that was fine.
func TestUnauthorizedErrorWordsTheSource(t *testing.T) {
	head := "model server at 127.0.0.1:8787 refused the token (" + modelapi.MsgUnauthorized + ")"
	rot := " — if the server's token was rotated, get the new one: on the server host run `wt-model token copy-to THIS-HOST`, or here `wt token import`; if not, "
	cases := []struct {
		name string
		e    UnauthorizedError
		want string
	}{
		{"config", UnauthorizedError{Addr: "127.0.0.1:8787", TokenFile: "/h/remote-model-server.token", Source: TokenSourceConfig},
			head + " from /h/remote-model-server.token (config token_file)" + rot + "check token_file under [model-server] in config.toml and that the server was started with the same token"},
		{"env file", UnauthorizedError{Addr: "127.0.0.1:8787", TokenFile: "/h/t", Source: TokenSourceEnvFile},
			head + " from /h/t (WT_MODEL_TOKEN_FILE)" + rot + "check the file WT_MODEL_TOKEN_FILE names and that the server was started with the same token"},
		{"literal", UnauthorizedError{Addr: "127.0.0.1:8787", Source: TokenSourceEnvLiteral},
			head + " from WT_MODEL_TOKEN — unset it to use the token file under [model-server], or set it to the server's current token"},
		{"no source keeps the old text", UnauthorizedError{Addr: "127.0.0.1:8787"},
			head + " — check token_file under [model-server] in config.toml and that the server was started with the same token"},
		{"a file source without a file keeps the old text", UnauthorizedError{Addr: "127.0.0.1:8787", Source: TokenSourceConfig},
			head + " — check token_file under [model-server] in config.toml and that the server was started with the same token"},
	}
	for _, c := range cases {
		if got := c.e.Error(); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	dirty := UnauthorizedError{Addr: "h:1", TokenFile: "/p\x1b[31m\nx", Source: TokenSourceConfig}
	if strings.ContainsAny(dirty.Error(), "\x1b\n") {
		t.Errorf("control characters survived: %q", dirty.Error())
	}
}
```

`wt/internal/modelping/ping_test.go` (a 401 server; `ep` carries the fields):

```go
// TestPingAndGetJSONFillTheTokenSource pins that the typed 401 from Ping and
// from GetJSON (after a good ping) carries the endpoint's token file and
// source. Why: CheckPing has no Endpoint, so the fill is the callers' job.
func TestPingAndGetJSONFillTheTokenSource(t *testing.T) {
	for _, onPath := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if onPath && r.URL.Path == "/control/v1/ping" {
				_, _ = w.Write(pingBody(modelapi.APIMajor, modelapi.SchemaVersion, ServerName)) // the file's own helper (ping_test.go:18); the file imports no encoding/json
				return
			}
			w.WriteHeader(401)
		}))
		ep := Endpoint{URL: srv.URL, Token: "x", TokenFile: "/f", TokenSource: TokenSourceEnvFile}
		var err error
		if onPath {
			err = GetJSON(context.Background(), ep, "/control/v1/catalog", nil)
		} else {
			_, err = Ping(context.Background(), ep)
		}
		srv.Close()
		var ue *UnauthorizedError
		if !errors.As(err, &ue) || ue.TokenFile != "/f" || ue.Source != TokenSourceEnvFile {
			t.Errorf("onPath=%v: err = %v, want the source filled", onPath, err)
		}
	}
}
```

`wt/internal/modelping/classify_test.go`: change the positional literals at lines 40 and 44 to `&UnauthorizedError{Addr: "a"}`; change the pin at line ~207 to `...unencrypted to 192.0.2.7:8787; rotate the token on the host (wt-model token rotate)`.

`wt/internal/modelclient/endpoint_test.go`:

```go
// TestResolveEndpointReportsTheTokenSource pins which source ResolveEndpoint
// records, in the precedence it already has. Why: the 401 text is only as
// right as this label.
func TestResolveEndpointReportsTheTokenSource(t *testing.T) {
	cfg := tokenFileWith(t, "cfg", "filetok\n", 0o600)
	env := tokenFileWith(t, "env", "envtok\n", 0o600)
	cases := []struct {
		name string
		file string
		e    map[string]string
		src  modelping.TokenSource
		path string
	}{
		{"config", cfg, nil, modelping.TokenSourceConfig, cfg},
		{"env file wins over config", cfg, map[string]string{"WT_MODEL_TOKEN_FILE": env}, modelping.TokenSourceEnvFile, env},
		{"env file with no config file", "", map[string]string{"WT_MODEL_TOKEN_FILE": env}, modelping.TokenSourceEnvFile, env},
		{"literal", "", map[string]string{"WT_MODEL_TOKEN": "lit"}, modelping.TokenSourceEnvLiteral, ""},
		{"literal beats config file", cfg, map[string]string{"WT_MODEL_TOKEN": "lit"}, modelping.TokenSourceEnvLiteral, ""},
	}
	for _, c := range cases {
		e := map[string]string{"WT_MODEL_URL": "http://h:1"}
		for k, v := range c.e {
			e[k] = v
		}
		ep, err := ResolveEndpoint("", c.file, "", envOf(e))
		if err != nil || ep.TokenSource != c.src || ep.TokenFile != c.path {
			t.Errorf("%s: %+v, %v; want source %q file %q", c.name, ep, err, c.src, c.path)
		}
	}
}
```

`wt/internal/modelclient/client_test.go`: edit `TestUnauthorizedIsTyped` (line ~208) so its endpoint is `Endpoint{URL: s.URL, Token: tok, TokenFile: "/f", TokenSource: modelping.TokenSourceConfig}` and `want` is the config text from `TestUnauthorizedErrorWordsTheSource` with the server's `host:port` as the address and `/f` as the file (its `Why` comment gains "and the source"). Then add, in the same file, the second path (`statusErr` reached through `do`, not through `Ping`):

```go
// TestStatusErrFillsTheTokenSource pins that a 401 on an ordinary call (the
// catalog, through do and statusErr) carries the endpoint's token file and
// source, like the one from Ping. Why: the two paths are separate code; only
// one of them was filled before.
func TestStatusErrFillsTheTokenSource(t *testing.T) {
	f := newFixture(t)
	f.mux.HandleFunc("GET /control/v1/catalog", func(w http.ResponseWriter, _ *http.Request) {
		apiErr(w, 401, modelapi.CodeUnauthorized, modelapi.MsgUnauthorized)
	})
	_, err := New(Endpoint{URL: f.URL, Token: tok, TokenFile: "/f", TokenSource: modelping.TokenSourceEnvFile}).Catalog(ctx())
	var ue *modelping.UnauthorizedError
	if !errors.As(err, &ue) || ue.TokenFile != "/f" || ue.Source != modelping.TokenSourceEnvFile {
		t.Fatalf("err = %v, want a *UnauthorizedError carrying /f and the env-file source", err)
	}
}
```

(`modelclient.UnauthorizedError` is an alias of `modelping.UnauthorizedError`, `errors.go:20`, so either spelling is the same type. `newFixture` routes a good ping on its mux, so the catalog route is the only addition. The heartbeat note is a fixed string at `session.go:199`, not built from `UnauthorizedError`, which is why it is edited separately.) Heartbeat: in `session_test.go` ~292 add `|| !strings.Contains(ns[0], "wt token import")` to the failing condition.

`wt/internal/modelmode/fakes_test.go`: `fakeEnv` gains `pingEndpoints []modelping.Endpoint`, appended in `fakeNet.Ping`. `observe_test.go`:

```go
// TestObserveNamesTheTokenSource pins the endpoint Observe pings: the file and
// source a session would report, none for an entered check token or the local
// fallback. Why: the Mode tab's check text is the same 401 text.
func TestObserveNamesTheTokenSource(t *testing.T) {
	f := obsConfigured(t)
	Observe(context.Background(), f.Env(), ObserveOptions{})
	if ep := f.pingEndpoints[0]; ep.TokenFile != obsTokenPath || ep.TokenSource != modelping.TokenSourceConfig {
		t.Errorf("config: %+v", ep)
	}
	f = obsConfigured(t)
	f.env["WT_MODEL_TOKEN_FILE"] = obsTokenPath
	Observe(context.Background(), f.Env(), ObserveOptions{})
	if ep := f.pingEndpoints[0]; ep.TokenSource != modelping.TokenSourceEnvFile {
		t.Errorf("env file: %+v", ep)
	}
	f = obsConfigured(t)
	f.env["WT_MODEL_TOKEN"] = "literal"
	Observe(context.Background(), f.Env(), ObserveOptions{})
	if ep := f.pingEndpoints[0]; ep.TokenSource != modelping.TokenSourceEnvLiteral || ep.TokenFile != "" {
		t.Errorf("literal: %+v", ep)
	}
	f = obsConfigured(t)
	Observe(context.Background(), f.Env(), ObserveOptions{CheckURL: "http://h:1", CheckToken: Secret("tok-ENTERED")})
	if ep := f.pingEndpoints[0]; ep.TokenSource != "" || ep.TokenFile != "" {
		t.Errorf("entered token: %+v, want no source", ep)
	}
}
```

- [ ] **Step 2: Run, expect failure**

Run: `env $TESTENV go test ./internal/modelping ./internal/modelclient ./internal/modelmode -count=1`
Expected: build FAIL (`undefined: TokenSourceConfig`, unknown field `TokenFile`).

- [ ] **Step 3: Implement**

`endpoint.go` (modelping): the type, the three constants, the two `Endpoint` fields (doc: set by `modelclient.ResolveEndpoint`; empty means unknown), and

```go
// Unauthorized is the typed 401 for this endpoint, with its token source.
func (e Endpoint) Unauthorized() *UnauthorizedError
// WithTokenSource fills the source of a *UnauthorizedError found in err
// (errors.As) and returns err; nil and every other error pass through.
func (e Endpoint) WithTokenSource(err error) error
```

`errors.go`: `UnauthorizedError{Addr, TokenFile string; Source TokenSource; Local bool}`; `Error()` builds `head` and switches on `Source` with the three texts in the test above, every field through `Clean`, and selects local status/restart recovery when `Local` is set (remote copy-to/import otherwise); `TokenSourceConfig`/`EnvFile` with an empty `TokenFile`, and any unknown source, return the old text. `endpoint.go`'s `Unauthorized` and `WithTokenSource` propagate `Local` with the source. `ping.go`: `pingOn` returns `p, ep.WithTokenSource(err)` from `CheckPing`; `GetJSON`'s 401 case returns `ep.Unauthorized()`. `classify.go`: `httpToTLSHint` ends `(wt-model token rotate)`. `modelclient/client.go`: `Client.Ping` wraps `CheckPing`'s error with `c.ep.WithTokenSource`; `statusErr` returns `c.ep.Unauthorized()`. `modelclient/endpoint.go`: a `src` variable set in each switch arm (env-file arm: `TokenSourceEnvFile`; the fallthrough arm sets `src = TokenSourceConfig` only when `!fromEnv`; literal arm: `TokenSourceEnvLiteral`), and `ep := Endpoint{URL: url, Token: tok, TokenSource: src, TokenFile: <the path loaded, "" for the literal>}`. `cmd/wt-session/models.go` sets `ep.Local = res.Mode == modelclient.ModeLocal`. `session.go`: the heartbeat note keeps "token_file under [model-server]", "rotated", "client session", "restart wt" and "auto-stop"; its remote way out is `wt token import`, its local way out `wt-model token status` then `wt-model restart` if the file is newer. `modelmode/observe.go`: `tokSrc`/`tokFile` set beside `token` in the three file/literal arms (the local fallback leaves them empty), cleared in the `CheckURL` block, and copied into the `PingServer` endpoint; `Local` is the resolved local mode only when no explicit `CheckURL` is being checked.

- [ ] **Step 4: Run, expect pass, then find every other site**

Run: `env $TESTENV go test ./internal/modelping ./internal/modelclient ./internal/modelmode ./internal/modelsetup ./internal/tui ./internal/sessioneditor -count=1`, then `env $TESTENV go test ./cmd/wt-session -run 'Remote|Unauthorized|Token' -count=1` (the pin `token_file under [model-server]` at `launch_remote_test.go:446` must stay green), then `grep -rn --include='*.go' 'UnauthorizedError{\|CheckPing(' . | grep -v _test`. Every site either holds an `Endpoint` and is filled through the two helpers or is a host-side caller left on the old text on purpose.
Expected: ok.

- [ ] **Step 5: Commit**

```bash
git add wt/internal/modelping wt/internal/modelclient wt/internal/modelmode/observe.go wt/internal/modelmode/observe_test.go wt/internal/modelmode/fakes_test.go
git commit -m "feat(wt): the 401 names the token file and its source, and the way to a rotated token (#790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

### Task 3.3: `wt token import`, the group and the pointer stubs

**Files:**
- Create: `wt/cmd/wt-session/token.go`, `wt/cmd/wt-session/token_test.go`
- Modify: `wt/cmd/wt-session/main.go` (the `cmd.AddCommand(...)` list at ~655, before `addMovedStubs`), `wt/cmd/wt-session/moved.go`, `wt/cmd/wt-session/moved_test.go`, `wt/cmd/wt-session/error_line_test.go` (`sessionRunnableFloor`)

**Interfaces:**
- Consumes: `modelmode.ReadImportToken`, `ImportHandshakeLine`, `Observe`, `ObserveOptions{CheckURL, CheckToken}`, `Desired`, `BuildPlanWith`, `Apply`, `ServerFailure`, `ResolveMode`; `tokenfile.Fingerprint`, `Short`; `modelping.Addr`, `KindUnauthorized`; `stdinTTY`; `modelclient.Still`; existing test helpers `fakeModelServer`/`newFakeModelServer`, `testHooks`, `stubStdinTTY`, `mustRead`, `runWT`.
- Produces: `tokenCmd(a *app) *cobra.Command` (group `token`, only `import` live) and `tokenImportCmd(a *app) *cobra.Command` with `--url`, `--from-file` (`-` = stdin), `--no-check`, `--handshake`; hidden stubs `token rotate|status|copy-to`; `sessionRunnableFloor = 32` (`error_line_test.go:88`, now 31; `token import` is the one runnable command added: the group `token` has no `RunE` and the three stubs are hidden).

Decisions the tests pin. The server check always pings the pasted token (`CheckURL` + `CheckToken`), including with `--no-check`. A refused token and another API stop before any write even with `--no-check`; only an unreachable or unmade check may be saved unverified with that flag (`SaveUnchecked` then true). A stored `local` mode refuses regardless of environment overrides, and `WT_MODEL_MODE=local` refuses too. A legacy inline token refuses before the handshake and stdin read. Every pre-apply refusal leaves `config.toml` and the token file byte for byte unchanged; an apply failure may leave the token written with the old config, and the exit help says so. Exit 0 on success, 1 on any refusal or failure.

- [ ] **Step 1: Write the failing tests**

```go
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/exitcode"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelmode"
	"github.com/ohanaverse/local-ai-setup/wt/internal/tokenfile"
)

// These tests run `wt token import` in-process over a scratch HOME/XDG and the
// fake model server. They pin the framing, the check order, what a refusal
// leaves behind and that the token value reaches no output. Why: a leak here
// prints a secret into an agent's captured terminal (#790's anti-goal).

const impTok = "import-token-0123456789-abcdefghijklmnop" // 40 chars, a valid token

// importRig makes a remote-mode client: config.toml names a fake server that
// accepts serverTok and the token file holds an old token. It returns the
// fake, the token file's path and config.toml's path.
func importRig(t *testing.T, serverTok string) (*fakeModelServer, string, string) {
	t.Helper()
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("HOME", xdg)
	f := newFakeModelServer(t)
	f.Token = serverTok
	tokPath := filepath.Join(xdg, "agent-wt", "remote-model-server.token")
	cfgPath := filepath.Join(xdg, "agent-wt", "config.toml")
	if err := os.MkdirAll(filepath.Dir(tokPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokPath, []byte("old-token-0123456789-abcdefghijklmnopqrs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("[model-server]\nmode = \"remote\"\nurl = %q\ntoken_file = %q\n", f.URL, tokPath)
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return f, tokPath, cfgPath
}

// runImport runs `wt token import args...` with the given stdin and no terminal.
func runImport(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	stubStdinTTY(t, false)
	var buf bytes.Buffer
	root := rootCmdWith(testHooks())
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(append([]string{"token", "import"}, args...))
	err := root.Execute()
	return buf.String(), err
}

// TestTokenImportWritesAnAcceptedToken: the server accepts the piped token;
// the file holds it at 0600, config.toml stays remote with the same url, and
// the output shows the fingerprint, never the token.
func TestTokenImportWritesAnAcceptedToken(t *testing.T) {
	f, tokPath, cfgPath := importRig(t, impTok)
	out, err := runImport(t, impTok+"\n")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if mustRead(t, tokPath) != impTok+"\n" {
		t.Errorf("the token file does not hold the imported token")
	}
	if fi, _ := os.Stat(tokPath); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
	if cfg := mustRead(t, cfgPath); !strings.Contains(cfg, `mode = "remote"`) || !strings.Contains(cfg, f.URL) {
		t.Errorf("config.toml lost its mode or url")
	}
	if !strings.Contains(out, tokenfile.Fingerprint(impTok)) || strings.Contains(out, impTok) {
		t.Errorf("the output must show the fingerprint and not the token:\n%s", out)
	}
	if f.count("GET /control/v1/ping") == 0 {
		t.Errorf("the server was never asked")
	}
}

// TestTokenImportRefusalsChangeNothing: each refusal exits 1, names its way
// out, and leaves the token file and config.toml byte for byte as they were.
func TestTokenImportRefusalsChangeNothing(t *testing.T) {
	const wrong = "wrong-token-0123456789-abcdefghijklmnopqr"
	cases := []struct {
		name  string
		stdin string
		setup func(f *fakeModelServer)
		env   map[string]string
		want  []string
	}{
		{"refused token", wrong + "\n", nil, nil,
			[]string{"refused this token", tokenfile.Fingerprint(wrong), "nothing was changed", "wt-model token status"}},
		{"unreachable server", impTok + "\n", func(f *fakeModelServer) { f.Close() }, nil,
			[]string{"did not answer", "--no-check", "nothing was changed"}},
		{"truncated input", impTok, nil, nil, []string{modelmode.ImportRuleNoNewline, "nothing was changed"}},
		{"two lines", impTok + "\n" + impTok + "\n", nil, nil, []string{modelmode.ImportRuleOneLine, "nothing was changed"}},
		{"WT_MODEL_MODE local", impTok + "\n", nil, map[string]string{"WT_MODEL_MODE": "local"}, []string{"local", "wt-model token rotate", "nothing was changed"}},
			{"API skew", impTok + "\n", func(f *fakeModelServer) { f.APIMajor++ }, nil, []string{"the check of", "nothing was changed"}},
	}
	for _, c := range cases {
		f, tokPath, cfgPath := importRig(t, impTok)
		for k, v := range c.env {
			t.Setenv(k, v)
		}
		if c.setup != nil {
			c.setup(f)
		}
		tokBefore, cfgBefore := mustRead(t, tokPath), mustRead(t, cfgPath)
		out, err := runImport(t, c.stdin)
		if err == nil || exitcode.Of(err) != 1 {
			t.Errorf("%s: err = %v, want exit 1", c.name, err)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(out+err.Error(), w) {
				t.Errorf("%s: output lacks %q:\n%s%v", c.name, w, out, err)
			}
		}
		if c.name == "API skew" && strings.Contains(out+err.Error(), "--no-check") {
			t.Errorf("%s: a server that is not this one is offered --no-check:\n%s%v", c.name, out, err)
		}
		if mustRead(t, tokPath) != tokBefore || mustRead(t, cfgPath) != cfgBefore {
			t.Errorf("%s: a refusal changed a file", c.name)
		}
	}
}

// TestTokenImportRefusesLocalMode: a machine whose stored mode is local holds
// the server's own token file; importing over it would break the server.
func TestTokenImportRefusesLocalMode(t *testing.T) {
	_, tokPath, cfgPath := importRig(t, impTok)
	body := strings.Replace(mustRead(t, cfgPath), `mode = "remote"`, `mode = "local"`, 1)
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	before := mustRead(t, tokPath)
	out, err := runImport(t, impTok+"\n")
	if err == nil || exitcode.Of(err) != 1 || !strings.Contains(out+err.Error(), "wt-model token rotate") || mustRead(t, tokPath) != before {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// failReader fails the test when read.
type failReader struct{ t *testing.T }

func (r failReader) Read([]byte) (int, error) {
	r.t.Error("stdin was read")
	return 0, io.EOF
}

// TestTokenImportRefusesATerminalStdin: bare stdin and --from-file - both
// refuse a terminal before anything is read (a typed token would echo).
func TestTokenImportRefusesATerminalStdin(t *testing.T) {
	_, tokPath, _ := importRig(t, impTok)
	before := mustRead(t, tokPath)
	stubStdinTTY(t, true)
	root := rootCmdWith(testHooks())
	root.SetIn(failReader{t})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"token", "import"})
	err := root.Execute()
	if err == nil || exitcode.Of(err) != 1 || !strings.Contains(err.Error(), "--from-file") || mustRead(t, tokPath) != before {
		t.Fatalf("err = %v", err)
	}
}

// TestTokenImportNoCheck: --no-check saves a token whose server cannot answer
// and says so; the same run without it is refused (above).
func TestTokenImportNoCheck(t *testing.T) {
	f, tokPath, _ := importRig(t, impTok)
	f.Close()
	out, err := runImport(t, impTok+"\n", "--no-check")
	if err != nil || mustRead(t, tokPath) != impTok+"\n" || !strings.Contains(out, "did not answer") || !strings.Contains(out, "unverified") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// TestTokenImportIsIdempotent: the same token twice leaves both files as the
// first run left them and exits 0 both times.
func TestTokenImportIsIdempotent(t *testing.T) {
	_, tokPath, cfgPath := importRig(t, impTok)
	if _, err := runImport(t, impTok+"\n"); err != nil {
		t.Fatal(err)
	}
	tok1, cfg1 := mustRead(t, tokPath), mustRead(t, cfgPath)
	if _, err := runImport(t, impTok+"\n"); err != nil || mustRead(t, tokPath) != tok1 || mustRead(t, cfgPath) != cfg1 {
		t.Fatalf("the second import changed something (err %v)", err)
	}
}

// TestTokenImportNotesAnEnvOverride: WT_MODEL_TOKEN_FILE or WT_MODEL_TOKEN set
// in this shell wins over the stored file, so the import will not take effect
// here; one `wt: note:` line says so.
func TestTokenImportNotesAnEnvOverride(t *testing.T) {
	for _, name := range []string{"WT_MODEL_TOKEN_FILE", "WT_MODEL_TOKEN"} {
		importRig(t, impTok)
		t.Setenv(name, "x")
		out, err := runImport(t, impTok+"\n")
		if err != nil || !strings.Contains(out, "wt: note: "+name+" is set") {
			t.Errorf("%s: err = %v\n%s", name, err, out)
		}
		t.Setenv(name, "")
	}
}

// TestTokenImportNeedsAUrlBeforeWriting: no stored url and no --url refuses
// before any file exists; with --url it writes a remote-mode config.
func TestTokenImportNeedsAUrlBeforeWriting(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("HOME", xdg)
	f := newFakeModelServer(t)
	f.Token = impTok
	out, err := runImport(t, impTok+"\n")
	if err == nil || exitcode.Of(err) != 1 || !strings.Contains(out+err.Error(), "no model server url is stored here; pass --url") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if _, serr := os.Stat(filepath.Join(xdg, "agent-wt")); serr == nil {
		t.Errorf("a refusal created the config directory")
	}
	out, err = runImport(t, impTok+"\n", "--url", f.URL)
	if err != nil || !strings.Contains(mustRead(t, filepath.Join(xdg, "agent-wt", "config.toml")), `mode = "remote"`) {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// TestTokenImportHandshakePrintsTheLineFirst: --handshake prints the ready
// line before reading stdin, so it is the first stdout line even when the
// input is then refused.
func TestTokenImportHandshakePrintsTheLineFirst(t *testing.T) {
	importRig(t, impTok)
	for _, in := range []string{impTok + "\n", "truncated"} {
		out, _ := runImport(t, in, "--handshake")
		if !strings.HasPrefix(out, modelmode.ImportHandshakeLine+"\n") {
			t.Errorf("input of %d bytes: output starts %q", len(in), strings.SplitN(out, "\n", 2)[0])
		}
	}
}

// TestTokenImportRewritesACustomTokenFile: a config whose token_file names
// another path is re-pointed at the remote token path, the old file is left
// alone, and a note says so.
func TestTokenImportRewritesACustomTokenFile(t *testing.T) {
	_, tokPath, cfgPath := importRig(t, impTok)
	other := filepath.Join(filepath.Dir(tokPath), "elsewhere.token")
	if err := os.WriteFile(other, []byte("custom-token-0123456789-abcdefghijklmnop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(mustRead(t, cfgPath), tokPath, other, 1)
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	otherBefore := mustRead(t, other)
	out, err := runImport(t, impTok+"\n")
	if err != nil || mustRead(t, other) != otherBefore || !strings.Contains(mustRead(t, cfgPath), tokPath) ||
		!strings.Contains(out, "wt: note: token_file under [model-server] now names") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// TestTokenImportReadsAFile: --from-file PATH reads that file.
func TestTokenImportReadsAFile(t *testing.T) {
	_, tokPath, _ := importRig(t, impTok)
	src := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(src, []byte(impTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runImport(t, "", "--from-file", src); err != nil || mustRead(t, tokPath) != impTok+"\n" {
		t.Fatalf("err = %v", err)
	}
}

// TestTokenImportNeverPrintsTheToken: across success, a refused token, an
// unreachable server, a short token (which warns), a framing error and an
// unreadable --from-file, no output or error holds the sentinel token or an
// input byte. Why: #790's anti-goal; an agent captures this terminal.
func TestTokenImportNeverPrintsTheToken(t *testing.T) {
	const sent = "SENTINEL-0123456789-abcdefghijklmnopqrstuvw"
	const short = "SENTINELshort"
	runs := []struct {
		name, stdin, serverTok string
		down                   bool
		args                   []string
	}{
		{"accepted", sent + "\n", sent, false, nil},
		{"refused", sent + "\n", "other-0123456789-abcdefghijklmnopqrstuv", false, nil},
		{"unreachable", sent + "\n", sent, true, nil},
		{"short but accepted", short + "\n", short, false, nil},
		{"truncated", sent, sent, false, nil},
		{"space", "SENTINEL bad\n", sent, false, nil},
		{"unreadable from-file", "", sent, false, []string{"--from-file", filepath.Join(t.TempDir(), "SENTINEL-nofile")}},
	}
	for _, r := range runs {
		f, _, _ := importRig(t, r.serverTok)
		if r.down {
			f.Close()
		}
		out, err := runImport(t, r.stdin, r.args...)
		text := out
		if err != nil {
			text += err.Error()
		}
		if strings.Contains(text, "SENTINEL") {
			t.Errorf("%s: a token, input byte or input path appears in the output", r.name)
		}
		if r.name == "short but accepted" && !strings.Contains(text, "shorter than") {
			t.Errorf("a short token drew no warning:\n%s", text)
		}
	}
}
```

The `--from-file` read error is worded from the `*fs.PathError`'s `Err` only (`cannot read the --from-file path: no such file or directory`), never its path, because a path typed wrongly can hold a token.

`moved_test.go` already holds the table tests (`TestMovedCommandsPointAtWtModel` runs every `movedCommands` row through the real tree with `runRoot`, asserts the exact `wt: OLD moved to wt-model — run 'wt-model NEW'; nothing was changed\n` and exit 1, and checks registry.toml and config.toml are unchanged; `TestMovedStubsAreHiddenAndAnnotated` checks each `wantMoved` row is a hidden, flag-parsing-off, annotated stub), so this task adds rows, not a new test. Append `{"token rotate", "token rotate"}, {"token status", "token status"}, {"token copy-to", "token copy-to"}` to `wantMoved`, and to `explicitMoves` the rows with real-looking arguments (a bare `wt token rotate` must not run anything and a group with no `Run` would otherwise print help and exit 0, which would read as success for a rotation that never ran):

```go
	{[]string{"token", "rotate"}, "token rotate", "token rotate"},
	{[]string{"token", "status"}, "token status", "token status"},
	{[]string{"token", "copy-to", "client.example"}, "token copy-to", "token copy-to"},
	{[]string{"token", "rotate", "--dry-run", "--yes"}, "token rotate", "token rotate"},
```

The live `token import` must not be shadowed: `TestTokenImport*` (above) run it through the same root, and `addMovedStubs` panics if a stub's name is still registered, so registering `tokenCmd(a)` before `addMovedStubs` is also what keeps `token` a live group the stubs attach to.

- [ ] **Step 2: Run, expect failure**

Run: `env $TESTENV go test ./cmd/wt-session -run 'TestTokenImport|TestMoved' -count=1`
Expected: FAIL, `unknown command "token"` for the import tests, and `TestMovedStubsAreHiddenAndAnnotated` reporting `movedCommands lacks {token rotate token rotate}` (the `wantMoved` rows are in, the production rows are not yet).

- [ ] **Step 3: Implement**

```go
type importOpts struct {
	url, fromFile      string
	noCheck, handshake bool
}

// tokenCmd is `wt token`: a group whose only live command is import.
func tokenCmd(a *app) *cobra.Command

// tokenImportCmd is `wt token import`. Long: what it does, each flag, the exit
// paragraph (0 imported, 1 refused or failed). Example: `wt token import < FILE`
// and `wt token import --from-file FILE --url http://HOST:8787`.
func tokenImportCmd(a *app) *cobra.Command

func runTokenImport(cmd *cobra.Command, o importOpts) error
```

`runTokenImport` order, each step returning before the next on failure:

1. Read the stored table first: a non-empty inline `token` refuses before the handshake or stdin read (its value is never shown). Then `--handshake` writes `modelmode.ImportHandshakeLine` and a newline to stdout.
2. Input: `--from-file PATH` opens that file; `-` or no flag uses `cmd.InOrStdin()`; either stdin form with `stdinTTY()` true is refused (`stdin is a terminal, where a typed token would echo — redirect a file into it (wt token import < FILE) or pass --from-file FILE; nothing was changed`). After opening a real PATH, `term.IsTerminal(f.Fd())` applies the same no-read refusal to `/dev/stdin`, `/dev/fd/0`, `/dev/tty` and every other terminal (`the --from-file path is a terminal ...`); `/dev/null` and pipes pass the ioctl. A positional argument gets a fixed non-echoing `Args` refusal, not `cobra.NoArgs`. `ReadImportToken` errors become `the token input was refused: RULE; nothing was changed`.
3. `env := modelmode.DefaultEnv()`, `file := env.Config.Read()` was done before the handshake. `file.Table` is a `*config.ModelServerState` and is nil when config.toml is absent or its table did not decode, so read the stored mode, url and token file through a local `stored := config.ModelServerState{}; if file.Table != nil { stored = *file.Table }` (a nil dereference here would panic on a first-run machine; `TestTokenImportNeedsAUrlBeforeWriting` is that machine). Refuse a parsed stored `ModeLocal` regardless of `WT_MODEL_MODE` or the endpoint environment, and separately refuse `WT_MODEL_MODE=local`; do not use `ResolveMode` for this guard. A stored `native` or an unset mode is not refused (the import turns the machine remote, as the Mode tab's remote plan does); the spec refuses `local` only. This is the ONE place that states the refusal scope (stored `local` or `WT_MODEL_MODE=local`, nothing else); the test rows, the CHANGELOG entry ("refuses local mode") and the docs elsewhere in this plan refer to it and add no wider rule. The url is `--url`, else `stored.URL`, else `no model server url is stored here; pass --url URL; nothing was changed`; a `--url` that `urlrule` rejects is the plan's own refusal in step 5.
4. Always call `modelmode.Observe` with `CheckURL`/`CheckToken`, including with `--no-check`. An unchecked observation refuses without the flag, naming its fixed reason; with the flag it sets `SaveUnchecked`. A checked-and-failed server is told apart by `st.Server.Kind`: `KindUnauthorized` always gives `the server at ADDR refused this token (fingerprint F); nothing was changed — check it is the server's current token (on the server host: wt-model token status)`; `KindUnreachable` refuses without `--no-check` as `the server at ADDR did not answer the check (ServerFailure(st.Server)); nothing was changed — start it or fix --url, or pass --no-check to save the token unverified`, and with the flag sets `SaveUnchecked`; any other kind (`KindNotWtModel`, `KindSkew`, `KindSchema`) always gives `the check of ADDR failed (ServerFailure(st.Server)); nothing was changed` and no `--no-check` hint, since saving a token for a server that is not this one is not a way out. `ADDR` is `modelping.Addr(url)`. The "refused token" and "unreachable" rows of `TestTokenImportRefusalsChangeNothing` pin the first two and its "API skew" row (`f.APIMajor++` on `fakeModelServer`, `models_test.go:28`) pins the third; `TestTokenImportNoCheckStillRefusesAReachableUnauthorized` holds the flag's limit and `TestTokenImportRefusesAnUncheckedServer` the unmade-check refusal.
5. `Desired{Mode: ModeRemote, URL: url, PastedToken: tok, SaveUnchecked: saveUnchecked}`, `BuildPlanWith` (a `*RefusalError` is the refusal: reasons joined by `; `, then `nothing was changed`), `Apply` (a failed result is `modelclient.Still(res.Err, "the token file may already hold the new token while [model-server] is unchanged; run the import again")`).
6. Stderr notes: `wt: note: NAME is set in this shell, so a session started here keeps using that token, not the one just imported` for each of `WT_MODEL_TOKEN_FILE` and `WT_MODEL_TOKEN` that is set; `wt: note: the token is shorter than 32 characters (fingerprint F); wt-model token rotate makes longer ones` when `tokenfile.Short`; only when an unreachable or unmade check was saved unverified, `wt: note: the server did not answer (--no-check); the token is saved unverified` or `wt: note: the server was not checked (--no-check); the token is saved unverified`. `planRemote` always writes a pasted token to `modelmode.RemoteTokenPath(configHome)` and points `token_file` there, so when `stored.TokenFile` (after `~` expansion) names a different file, add `wt: note: token_file under [model-server] now names PATH (it named OLD); the old file is left in place`. `TestTokenImportRewritesACustomTokenFile` pins it: the rig's config names `<xdg>/elsewhere.token`; after the import `config.toml` names the remote path, the old file is byte for byte unchanged, and the note is on stderr. (The spec does not say the import re-points `token_file`; it follows from reusing the Mode tab's plan, and this note is what keeps it from being silent.)
7. Stdout: `wt: token imported: fingerprint F, saved to PATH, server URL`.

The token is a `modelmode.Secret` from `ReadImportToken` into `Desired` and is passed to `tokenfile.Fingerprint` as a string only; no format verb receives it. Register `tokenCmd(a)` in `main.go` before `addMovedStubs`; add the three rows to `movedCommands`. Set `sessionRunnableFloor` to 32 in `error_line_test.go`. The walk test does not print its count when it passes, so confirm the floor is tight by temporarily setting it to 33, running `env $TESTENV go test ./cmd/wt-session -run 'TestEveryRunnableCommandSilencesUsage|TestEvery' -count=1` (read the test names with `grep -n 'sessionRunnableFloor' cmd/wt-session/*_test.go`), reading the failure message's "walked N" (N must be 32), and putting 32 back. If N is not 32, set the floor to N and say why in the commit body.

- [ ] **Step 4: Run, expect pass**

Run: `env $TESTENV go test ./cmd/wt-session -count=1 -run 'TestTokenImport|TestMoved|TestEvery|TestNoWtCommandIsHidden'` then `env $TESTENV go test ./internal/depcheck -count=1`
Expected: ok, and `cmd/wt-session` still links no admin-only package.

- [ ] **Step 5: Commit**

```bash
git add wt/cmd/wt-session/token.go wt/cmd/wt-session/token_test.go wt/cmd/wt-session/main.go wt/cmd/wt-session/moved.go wt/cmd/wt-session/moved_test.go wt/cmd/wt-session/error_line_test.go
git commit -m "feat(wt): wt token import and the token pointers (#790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

### Task 3.4: `wt-model token copy-to`

**Files:**
- Create: `wt/cmd/wt-model/tokencopy.go`, `wt/cmd/wt-model/tokencopy_test.go`
- Modify: `wt/cmd/wt-model/seams.go` (new seams and their real implementations), `wt/cmd/wt-model/token.go` (one `AddCommand`), `wt/cmd/wt-model/helpers_test.go` (`testHost` stubs), `wt/cmd/wt-model/help_test.go` (`wtModelCommandFloor` 38 to 39)

**Interfaces:**
- Consumes: PR 2's `tokenCmd(h, rec)`; `h.confirmChange`, `h.openTTY`; `modelmode.ImportHandshakeLine`; `modelsetup.ObserveService` (inside the real `serverToken` seam only); `tokenfile.Load`, `Fingerprint`, `Short`; `modelping.Clean`; `cli.NoTerminalRefusal`, `cli.Declined`; `exitcode.New`.
- Produces, as fields of `seams` (never package vars; the real implementations return an error under `testing.Testing()`, and `testHost` replaces each with a stub that fails closed):

```go
type sshTarget struct{ HostName, User, Port string }
type sshSession interface {
	Stdin() io.WriteCloser // the remote command's stdin
	Stdout() io.Reader     // its stdout AND stderr, merged (cmd.Stdout and cmd.Stderr share one pipe)
	Kill()
	Wait() error
}
type serverTokenInfo struct{ Path, Listen string; TLS bool } // token file, listen address and whether the rerun must use https

sshStart            func(ctx context.Context, argv, env []string) (sshSession, error) // argv[0] == "ssh"; explicit token-scrubbed child env; streams
sshResolve          func(ctx context.Context, host string) (sshTarget, error)      // ssh -G
sshKnownHost        func(ctx context.Context, host string) (bool, error)           // ssh-keygen -F
sshHandshakeTimeout time.Duration                                                   // real: 60s
serverToken         func(ctx context.Context, rec servestate.Store) (serverTokenInfo, error) // real: ObserveService's Token.Path and Record.Listen, over the command's own record store `rec`
```

`serverToken` is a seam so these tests need none of PR 1's service fakes; its real implementation refuses with the service state's own problem text when the file is missing or unusable.

Behaviour fixed by the tests below. `copy-to HOST [--url URL] [--remote-wt PATH] [--dry-run] [--yes]`: exit 0 sent and imported; 1 could not start (bad host, unknown host and no terminal, ssh missing, no usable token file, bad `--url`/`--remote-wt`); 2 the handshake never came or the remote import failed; 3 approval missing. Host allowlist `^(?:[A-Za-z0-9._-]+@)?(?:[A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])$` with no leading `-` on either part; `--remote-wt` characters `[A-Za-z0-9._/~-]`; `--url` characters `[A-Za-z0-9:/._\[\]-]`. The exact argv is `ssh -T -o RequestTTY=no -o RemoteCommand=none -o ClearAllForwardings=yes -o PermitLocalCommand=no -- HOST "<wt|--remote-wt> token import --handshake[ --url 'URL']"` (the URL alone is single-quoted, so IPv6 brackets are not a zsh glob and `~` in the program still expands). `sshStart` also receives `os.Environ()` with every entry whose value contains the token removed, and the fake records and asserts that child environment. A host not in `known_hosts` needs a terminal for ssh's own prompt (`h.openTTY` opens one); `--yes` never overrides that. The token is written to ssh's stdin only after a stdout line equal to `ImportHandshakeLine`; lines before it are skipped (a banner), at most `h.sshHandshakeTimeout` in all; none, a different line, EOF or the timeout means `Kill()`, nothing sent, exit 2 with the cleaned text of what was seen and the hint `is wt installed on HOST, on the PATH a non-login ssh command gets? pass --remote-wt PATH`. Remote output (after the ready line, and what was seen before it) is relayed through `redactRemote(s, token string) string`: the token becomes `[redacted]` in the whole text first, then each line goes through `modelping.Clean` and `capRunes(line, 200)`, at most 4 lines, at most 64 KiB read. A server listening on loopback only draws `wt-model: warning:` before anything is sent. A remote failure with no `--url` adds the exact rerun `wt-model token copy-to --url SCHEME://THIS-HOST:PORT HOST`, where SCHEME is `https` when the runtime record names a TLS certificate (or the record-less `[gateway]` pair is currently on), otherwise `http`; TLS adds the client's `ca_file`/`WT_MODEL_CA_FILE` trust step. Never import `internal/modelclient` or `internal/cleanup`.

- [ ] **Step 1: Write the failing tests**

```go
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ohanaverse/local-ai-setup/wt/internal/cli"
	"github.com/ohanaverse/local-ai-setup/wt/internal/exitcode"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelmode"
	"github.com/ohanaverse/local-ai-setup/wt/internal/servestate"
	"github.com/ohanaverse/local-ai-setup/wt/internal/tokenfile"
)

// These tests run `wt-model token copy-to` over a fake ssh seam: the token is
// written only after the ready line, never reaches argv, env or any output,
// and every other refusal sends nothing. Why: the token goes to a program on
// another machine; sending it early, to the wrong program or into a log is the
// failure #790 exists to prevent.

const copyTok = "COPYTOKEN-0123456789-abcdefghijklmnopqrstuv" // 43 chars

// recordedStdin is what the fake remote's stdin received.
type recordedStdin struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	closed chan struct{}
	once   sync.Once
}

func newRecordedStdin() *recordedStdin { return &recordedStdin{closed: make(chan struct{})} }
func (r *recordedStdin) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}
func (r *recordedStdin) Close() error { r.once.Do(func() { close(r.closed) }); return nil }
func (r *recordedStdin) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// remoteScript plays the remote end: out is what ssh's stdout yields, in what
// its stdin received.
type remoteScript func(out io.Writer, in *recordedStdin)

// importsAfterReady prints banner lines, the ready line, waits for stdin to
// close, then prints result lines and exits.
func importsAfterReady(banner []string, result ...string) remoteScript {
	return func(out io.Writer, in *recordedStdin) {
		for _, b := range banner {
			fmt.Fprintln(out, b)
		}
		fmt.Fprintln(out, modelmode.ImportHandshakeLine)
		<-in.closed
		for _, r := range result {
			fmt.Fprintln(out, r)
		}
	}
}

type fakeSSH struct {
	mu      sync.Mutex
	argvs   [][]string
	envs    [][]string
	in      *recordedStdin
	killed  bool
	script  remoteScript
	waitErr error
	target  sshTarget
	known   bool
	started int
}

type fakeSession struct {
	f    *fakeSSH
	out  *io.PipeReader
	done chan struct{}
}

func (s *fakeSession) Stdin() io.WriteCloser { return s.f.in }
func (s *fakeSession) Stdout() io.Reader      { return s.out }
func (s *fakeSession) Kill()                  { s.f.mu.Lock(); s.f.killed = true; s.f.mu.Unlock(); s.out.Close(); s.f.in.Close() }
func (s *fakeSession) Wait() error            { <-s.done; return s.f.waitErr }

// copyHost is a host wired to a fake ssh and a token file holding copyTok.
func copyHost(t *testing.T, f *fakeSSH, listen string) *host {
	t.Helper()
	h := testHost()
	tokPath := filepath.Join(t.TempDir(), "server.token")
	if err := os.WriteFile(tokPath, []byte(copyTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.in = newRecordedStdin()
	if f.target == (sshTarget{}) {
		f.target = sshTarget{HostName: "client.example", User: "me", Port: "22"}
	}
	h.serverToken = func(context.Context, servestate.Store) (serverTokenInfo, error) { return serverTokenInfo{Path: tokPath, Listen: listen}, nil }
	h.sshResolve = func(context.Context, string) (sshTarget, error) { return f.target, nil }
	h.sshKnownHost = func(context.Context, string) (bool, error) { return f.known, nil }
	h.sshHandshakeTimeout = 2 * time.Second
	h.sshStart = func(_ context.Context, argv, env []string) (sshSession, error) {
		f.mu.Lock()
		f.argvs = append(f.argvs, append([]string(nil), argv...))
		f.envs = append(f.envs, append([]string(nil), env...))
		f.started++
		f.mu.Unlock()
		pr, pw := io.Pipe()
		s := &fakeSession{f: f, out: pr, done: make(chan struct{})}
		go func() { f.script(pw, f.in); pw.Close(); close(s.done) }()
		return s, nil
	}
	h.confirmChange = func(string) (bool, error) { return true, nil }
	h.openTTY = func() (*os.File, error) { return os.Open(os.DevNull) }
	return h
}

func TestCopyToWritesTheTokenOnlyAfterTheReadyLine(t *testing.T) {
	f := &fakeSSH{known: true, script: importsAfterReady([]string{"Last login: Mon", "Warning: banner"}, "wt: token imported: fingerprint 11111111")}
	out, errOut, err := execWTModel(t, copyHost(t, f, "0.0.0.0:8787"), "token", "copy-to", "--yes", "me@client.example")
	if err != nil {
		t.Fatalf("err = %v\n%s%s", err, out, errOut)
	}
	if got := f.in.String(); got != copyTok+"\n" {
		t.Errorf("the remote's stdin did not receive exactly the token and a newline")
	}
	if !strings.Contains(out, tokenfile.Fingerprint(copyTok)) || !strings.Contains(out, "wt: token imported") {
		t.Errorf("stdout lacks the fingerprint or the remote's result:\n%s", out)
	}
}

// TestCopyToSendsNothingUnlessTheRemoteSaysReady: a remote that never prints
// the line, prints another one, closes at once, or only echoes what it is sent
// gets nothing, ssh is killed, and the exit is 2 naming what was seen.
func TestCopyToSendsNothingUnlessTheRemoteSaysReady(t *testing.T) {
	scripts := map[string]remoteScript{
		"silent": func(out io.Writer, in *recordedStdin) { <-in.closed },
		"another line": func(out io.Writer, in *recordedStdin) {
			fmt.Fprintln(out, "bash: wt: command not found")
			<-in.closed
		},
		"exits at once": func(io.Writer, *recordedStdin) {},
		"echoes stdin":  func(out io.Writer, in *recordedStdin) { <-in.closed; fmt.Fprintln(out, in.String()) },
	}
	for name, s := range scripts {
		f := &fakeSSH{known: true, script: s}
		h := copyHost(t, f, "0.0.0.0:8787")
		h.sshHandshakeTimeout = 100 * time.Millisecond
		out, errOut, err := execWTModel(t, h, "token", "copy-to", "--yes", "client.example")
		if got := f.in.String(); got != "" {
			t.Errorf("%s: %d bytes were sent before the ready line", name, len(got))
		}
		if err == nil || exitcode.Of(err) != 2 {
			t.Errorf("%s: err = %v, want exit 2", name, err)
			continue // the checks below read err.Error()
		}
		if !f.killed && name != "exits at once" {
			t.Errorf("%s: ssh was not killed", name)
		}
		if name == "another line" && !strings.Contains(err.Error()+out+errOut, "command not found") {
			t.Errorf("what the remote said was not relayed")
		}
		if !strings.Contains(err.Error(), "--remote-wt") {
			t.Errorf("%s: no hint to pass --remote-wt", name)
		}
	}
}

// TestCopyToHostAllowlist: hosts outside the allowlist, a leading dash, and
// bad --remote-wt/--url characters are refused (exit 1) before ssh is started.
func TestCopyToHostAllowlist(t *testing.T) {
	bad := [][]string{
		{"-oProxyCommand=x"}, {"me@-evil"}, {"host name"}, {"host;rm"}, {"host$(x)"}, {"a@b@c"}, {"[::1"}, {"host\nx"},
		{"--", "-oProxyCommand=x"}, {"--", "-evil@host"}, // past cobra's flag parsing: only validHost can refuse these
		{"--remote-wt", "wt; rm", "host"}, {"--remote-wt", "w t", "host"}, {"--url", "http://u:p@h:1", "host"}, {"--url", "http://h:1/$(x)", "host"},
	}
	for _, a := range bad {
		f := &fakeSSH{known: true, script: importsAfterReady(nil)}
		_, _, err := execWTModel(t, copyHost(t, f, "0.0.0.0:8787"), append([]string{"token", "copy-to", "--yes"}, a...)...)
		if err == nil || exitcode.Of(err) != 1 || f.started != 0 {
			t.Errorf("%q: err = %v, started = %d, want exit 1 and no ssh", a, err, f.started)
		}
	}
	for _, ok := range []string{"host", "me@host.example", "10.0.0.5", "me@[fe80::1]"} {
		f := &fakeSSH{known: true, script: importsAfterReady(nil, "done")}
		if _, _, err := execWTModel(t, copyHost(t, f, "0.0.0.0:8787"), "token", "copy-to", "--yes", ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
}

// TestCopyToUnknownHostWithYesIsRefused: an unknown host needs a terminal for
// ssh's own prompt; --yes never overrides that. With a terminal it proceeds.
func TestCopyToUnknownHostWithYesIsRefused(t *testing.T) {
	f := &fakeSSH{known: false, script: importsAfterReady(nil, "done")}
	h := copyHost(t, f, "0.0.0.0:8787")
	h.openTTY = func() (*os.File, error) { return nil, errors.New("no tty") }
	_, _, err := execWTModel(t, h, "token", "copy-to", "--yes", "newhost")
	if err == nil || exitcode.Of(err) != 1 || f.started != 0 || !strings.Contains(err.Error(), "known_hosts") {
		t.Fatalf("err = %v, started = %d", err, f.started)
	}
	f2 := &fakeSSH{known: false, script: importsAfterReady(nil, "done")}
	if _, _, err := execWTModel(t, copyHost(t, f2, "0.0.0.0:8787"), "token", "copy-to", "--yes", "newhost"); err != nil {
		t.Errorf("with a terminal: %v", err)
	}
}

// TestCopyToFixedOptionList pins the whole argv: the fixed option list, the
// separator, the host, one remote command string, and the remote command for
// --remote-wt and --url.
func TestCopyToFixedOptionList(t *testing.T) {
	f := &fakeSSH{known: true, script: importsAfterReady(nil, "done")}
	_, _, err := execWTModel(t, copyHost(t, f, "0.0.0.0:8787"), "token", "copy-to", "--yes",
		"--remote-wt", "~/.local/bin/wt", "--url", "http://server.example:8787", "me@client.example")
	want := []string{"ssh", "-T", "-o", "RequestTTY=no", "-o", "RemoteCommand=none", "-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no", "--",
		"me@client.example", "~/.local/bin/wt token import --handshake --url 'http://server.example:8787'"}
	if err != nil || len(f.argvs) != 1 || !slices.Equal(f.argvs[0], want) {
		t.Fatalf("err = %v\nargv = %q\nwant %q", err, f.argvs, want)
	}
}

// TestCopyToRedactsRemoteOutput: a remote that echoes the token, in a line of
// its own or inside a longer one, and a long or control-laden line, is relayed
// with the token as [redacted], one flattened line each, at most 4 lines.
func TestCopyToRedactsRemoteOutput(t *testing.T) {
	f := &fakeSSH{known: true, waitErr: errors.New("exit status 1"), script: func(out io.Writer, in *recordedStdin) {
		fmt.Fprintln(out, modelmode.ImportHandshakeLine)
		<-in.closed
		fmt.Fprintln(out, "bad: "+in.String())
		fmt.Fprintln(out, "\x1b[31mred\x1b[0m "+strings.Repeat("x", 500))
		for i := 0; i < 8; i++ {
			fmt.Fprintf(out, "line %d\n", i)
		}
	}}
	out, errOut, err := execWTModel(t, copyHost(t, f, "0.0.0.0:8787"), "token", "copy-to", "--yes", "client.example")
	text := out + errOut
	if err != nil {
		text += err.Error()
	}
	if err == nil || exitcode.Of(err) != 2 || strings.Contains(text, copyTok) || strings.Contains(text, "\x1b") || !strings.Contains(text, "[redacted]") {
		t.Fatalf("err = %v\n%s", err, text)
	}
	if strings.Contains(text, "line 7") || strings.Contains(text, strings.Repeat("x", 300)) {
		t.Errorf("the relay is not bounded:\n%s", text)
	}
}

// TestCopyToNeverPutsTheTokenInArgvOrEnv: the argv ssh is started with, the
// resolve/known-host calls and this process's environment never hold the token.
func TestCopyToNeverPutsTheTokenInArgvOrEnv(t *testing.T) {
	f := &fakeSSH{known: true, script: importsAfterReady(nil, "done")}
	if _, _, err := execWTModel(t, copyHost(t, f, "0.0.0.0:8787"), "token", "copy-to", "--yes", "client.example"); err != nil {
		t.Fatal(err)
	}
	for _, a := range f.argvs {
		for _, s := range a {
			if strings.Contains(s, copyTok) {
				t.Errorf("the token is in ssh's argv")
			}
		}
	}
	for _, env := range f.envs {
		for _, e := range env {
			if strings.Contains(e, copyTok) {
				t.Errorf("the token is in ssh's child environment")
			}
		}
	}
}

// TestCopyToPlanApprovalAndDryRun: --dry-run prints the plan (destination
// resolved by ssh -G, remote program, fingerprint, url) and starts no ssh; a
// no-terminal run without --yes is exit 3; a declined question is exit 3; a
// loopback-only listen draws a warning before anything is sent.
func TestCopyToPlanApprovalAndDryRun(t *testing.T) {
	f := &fakeSSH{known: true, script: importsAfterReady(nil, "done")}
	out, _, err := execWTModel(t, copyHost(t, f, "127.0.0.1:8787"), "token", "copy-to", "--dry-run", "alias-host")
	for _, w := range []string{"me@client.example", "wt token import --handshake", tokenfile.Fingerprint(copyTok)} {
		if err != nil || !strings.Contains(out, w) {
			t.Errorf("dry run: err = %v, output lacks %q:\n%s", err, w, out)
		}
	}
	if f.started != 0 || strings.Contains(out, copyTok) {
		t.Errorf("a dry run started ssh or printed the token")
	}
	h := copyHost(t, f, "127.0.0.1:8787")
	h.confirmChange = func(string) (bool, error) { return false, cli.ErrNoTerminal }
	_, errOut, err := execWTModel(t, h, "token", "copy-to", "alias-host")
	if exitcode.Of(err) != 3 || f.started != 0 || !strings.Contains(errOut, "wt-model: warning:") {
		t.Errorf("no terminal: err = %v, started = %d, stderr = %q", err, f.started, errOut)
	}
	h.confirmChange = func(string) (bool, error) { return false, nil }
	if _, _, err := execWTModel(t, h, "token", "copy-to", "alias-host"); exitcode.Of(err) != 3 || f.started != 0 {
		t.Errorf("declined: err = %v, started = %d", err, f.started)
	}
}

// TestCopyToLoopbackWarning: a server that listens on loopback only draws the
// warning (a client on another machine cannot reach it), and one that listens
// on a wildcard or a LAN address draws none. A dry run keeps ssh out of it.
func TestCopyToLoopbackWarning(t *testing.T) {
	for listen, warn := range map[string]bool{
		"127.0.0.1:8787": true, "localhost:8787": true, "[::1]:8787": true,
		"0.0.0.0:8787": false, "[::]:8787": false, "192.0.2.7:8787": false,
	} {
		f := &fakeSSH{known: true, script: importsAfterReady(nil)}
		_, errOut, err := execWTModel(t, copyHost(t, f, listen), "token", "copy-to", "--dry-run", "client.example")
		got := strings.Contains(errOut, "wt-model: warning:")
		if err != nil || got != warn {
			t.Errorf("listen %s: err = %v, warning = %v, want %v\n%s", listen, err, got, warn, errOut)
		}
	}
}

// TestCopyToRemoteFailureWithoutUrlNamesTheRerun: the remote said it has no
// stored url; copy-to ends in exit 2 with the exact command to rerun.
func TestCopyToRemoteFailureWithoutUrlNamesTheRerun(t *testing.T) {
	f := &fakeSSH{known: true, waitErr: errors.New("exit status 1"), script: importsAfterReady(nil, "wt: no model server url is stored here; pass --url URL; nothing was changed")}
	_, _, err := execWTModel(t, copyHost(t, f, "0.0.0.0:8787"), "token", "copy-to", "--yes", "client.example")
	if err == nil || exitcode.Of(err) != 2 || !strings.Contains(err.Error(), "wt-model token copy-to --url http://THIS-HOST:8787 client.example") {
		t.Fatalf("err = %v", err)
	}
}
```

`help_test.go`: `wtModelCommandFloor` 38 to 39. `helpers_test.go`'s `testHost` gains fail-closed stubs: `sshStart`, `sshResolve`, `sshKnownHost` return `errors.New("<name> not stubbed in this test")`, `serverToken` the same, `sshHandshakeTimeout = time.Second`.

- [ ] **Step 2: Run, expect failure**

Run: `env $TESTENV go test ./cmd/wt-model -run 'TestCopyTo' -count=1`
Expected: build FAIL (`h.serverToken undefined`, `sshTarget undefined`).

- [ ] **Step 3: Implement**

```go
var hostRE = regexp.MustCompile(`^(?:[A-Za-z0-9._-]+@)?(?:[A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])$`)

// validHost: the allowlist and no leading '-' on the user or the host part.
func validHost(s string) bool
// remoteCommand is "<wt>" + " token import --handshake" + optional " --url 'URL'";
// both arguments were checked against their character classes by the caller;
// only the URL is quoted (the program's ~ must expand).
func remoteCommand(remoteWt, url string) string
// sshArgv is the fixed list, then "--", host and the one command string.
func sshArgv(host, command string) []string
// redactRemote replaces token with [redacted] in all of s, then flattens each
// line with modelping.Clean, caps it with capRunes(line, 200) and keeps at most
// 4 lines ("(N more lines)" after them).
func redactRemote(s, token string) string
func capRunes(s string, n int) string
// loopbackOnly reports whether listen (host:port) binds only a loopback
// address: net.SplitHostPort, then "localhost" or a netip.Addr whose
// IsLoopback is true; the wildcards 0.0.0.0 and [::] and any other address are
// not. An unparsable listen is not loopback-only (no warning from a guess).
func loopbackOnly(listen string) bool
// remoteURLRerun is "wt-model token copy-to --url SCHEME://THIS-HOST:PORT HOST"
// with PORT taken from listen (8787 when listen has none), SCHEME from TLS,
// and the client's CA trust step appended for TLS.
func remoteURLRerun(listen, host string) string

func tokenCopyToCmd(h *host) *cobra.Command // registered in tokenCmd's AddCommand
func runCopyTo(cmd *cobra.Command, h *host, host string, o copyOpts) error
```

`runCopyTo` order: validate host, `--remote-wt`, `--url` (exit 1); `h.serverToken(ctx, rec)` (`rec` is the store `tokenCmd(h, rec)` was registered with), `tokenfile.Load(info.Path)` into a local string (exit 1, the error is the tokenfile's own path-and-reason text), `fp := tokenfile.Fingerprint(token)`; `h.sshResolve`, `h.sshKnownHost` (the entry name is `HostName`, or `[HostName]:Port` when the port is not 22); unknown host with no terminal (`h.openTTY` fails) is exit 1 naming `known_hosts` and `ssh HOST` once by hand; warnings on stderr (`wt-model: warning:` for a loopback-only listen, and `wt-model: note:` when `tokenfile.Short`); print the plan to stdout; `--dry-run` returns; `h.confirmChange(question)` unless `--yes` through `cli.NoTerminalRefusal(err, "--yes", "nothing was sent")` and `cli.Declined("nothing was sent")`; `h.sshStart`; a goroutine feeds `bufio.Scanner` lines from `Stdout()` to a channel; the handshake loop selects on the channel, `h.sshHandshakeTimeout` and `ctx.Done()`; on the ready line write `token+"\n"` to `Stdin()` and close it, read the rest (bounded), `Wait()`, relay through `redactRemote`; remote failure is `exitcode.New(2, ..., false)`.

Real seams (in `seams.go`, each starts with `if testing.Testing() { return ..., errors.New("... refuses to run in a test binary") }`): `realSSHStart` runs `exec.CommandContext(ctx, argv[0], argv[1:]...)` with `cmd.Env = env` (the explicit token-scrubbed child environment), an `os.Pipe` as both `Stdout` and `Stderr` (parent closes its write end after `Start`), `Stdin` from `StdinPipe`, `Kill` = `Process.Kill`; `realSSHResolve` runs `ssh -G -- HOST` and parses the `hostname`, `user` and `port` lines (output never shown whole); `realSSHKnownHost` runs `ssh-keygen -F HOST` (exit 0 = known, exit 1 = unknown, other = error); `realServerToken` builds `env := h.serviceEnv(); env.Record = rec` (the store `tokenCmd(h, rec)` was registered with, as `runServicePlan` does, so the command's own record is read, not the default store) and calls `modelsetup.ObserveService(ctx, env, modelsetup.ServiceObserve{SkipSessions: true})` (no client-session read: `copy-to` needs only the token path and the listen), read for `Token.Path`, `Token.Problem` (a non-empty problem is the error), `Record.Record.Listen` (else the default listen), and TLS from `Record.Record.TLSCert` (else, with no record, `env.Config.LocalTLS().On`). In `newHost`, `sshHandshakeTimeout = 60 * time.Second`.

- [ ] **Step 4: Run, expect pass**

Run: `env $TESTENV go test ./cmd/wt-model -run 'TestCopyTo|TestWtModelHelpNamesNoOldCommand|TestEveryInternalPackage' -count=1` then `env $TESTENV go test ./cmd/wt-model ./internal/depcheck -count=1`
Expected: ok.

- [ ] **Step 5: Commit**

```bash
git add wt/cmd/wt-model/tokencopy.go wt/cmd/wt-model/tokencopy_test.go wt/cmd/wt-model/seams.go wt/cmd/wt-model/token.go wt/cmd/wt-model/helpers_test.go wt/cmd/wt-model/help_test.go
git commit -m "feat(wt-model): token copy-to sends the token to a verified importer over ssh (#790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

### Task 3.5: cross-command sentinel test and docs

**Files:**
- Create: `wt/cmd/wt-model/token_sentinel_test.go`
- Modify (PR 2's wording, step 3): `wt/internal/modelsetup/tokenrotate.go` (the rotate note), `wt/internal/modelsetup/stalecopies.go` (the `ScanStale` reminder), `wt/internal/modelsetup/tokenrotate_test.go`, `wt/internal/modelsetup/stalecopies_test.go`, `wt/internal/modelsetup/testdata/service_rotate.golden`, `wt/internal/modelsetup/testdata/service_rotate_no_restart.golden`, and `wt/cmd/wt-model/token_test.go` only if one of its assertions quotes the old line
- Modify: `wt/CHANGELOG.md`, `wt/docs/style-guide.md` (W3 row), `wt/docs/wt-session.md`, `wt/docs/wt-model-server.md`, `wt/docs/wt-model.md`, `docs/guides/13-deployment-use-cases.md`, `docs/tools/ocr.md`, `docs/guides/00-config-map.md`, `wt/cmd/wt-model/CLAUDE.md`

**Interfaces:**
- Consumes: `copyHost`, `fakeSSH`, `importsAfterReady`, `copyTok` (Task 3.4); PR 2's cmd/wt-model test helper that gives a host a service environment with a chosen token file (the one `TestTokenStatus*`/`TestTokenRotate*` use; read `token_test.go` for its name) for `token status` and `token rotate --dry-run`.
- Produces: `TestTokenSentinelNeverLeaksAcrossAllTokenCommands`; the doc edits below.

- [ ] **Step 1: Write the failing test**

```go
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ohanaverse/local-ai-setup/wt/internal/modelmode"
	"github.com/ohanaverse/local-ai-setup/wt/internal/tokenfile"
)

// TestTokenSentinelNeverLeaksAcrossAllTokenCommands runs every wt-model token
// command, in success and failure shapes, with one recognisable token and
// asserts that value is in no stdout, stderr, error, or recorded ssh argv or
// environment; it is found only on the fake remote's stdin. Why: this is the
// central invariant of #790 (only a fingerprint is ever shown); each command
// has its own test, this one catches a command that starts echoing a value.
// The wt side (`wt token import`) is pinned in cmd/wt-session
// (TestTokenImportNeverPrintsTheToken).
func TestTokenSentinelNeverLeaksAcrossAllTokenCommands(t *testing.T) {
	type run struct {
		name   string
		script remoteScript
		args   []string
		wait   error
	}
	echo := func(out io.Writer, in *recordedStdin) {
		fmt.Fprintln(out, modelmode.ImportHandshakeLine)
		<-in.closed
		fmt.Fprintln(out, "got "+in.String())
	}
	runs := []run{
		{"copy-to ok", importsAfterReady(nil, "wt: token imported: fingerprint 1"), []string{"--yes"}, nil},
		{"copy-to remote echoes the token", echo, []string{"--yes"}, errors.New("exit status 1")},
		{"copy-to remote prints the token in a banner", importsAfterReady([]string{"banner " + copyTok}, "done"), []string{"--yes"}, nil},
		{"copy-to dry run", importsAfterReady(nil), []string{"--dry-run"}, nil},
		{"copy-to never ready, token in what it said", func(out io.Writer, in *recordedStdin) { fmt.Fprintln(out, "no "+copyTok); <-in.closed }, []string{"--yes"}, nil},
	}
	for _, r := range runs {
		f := &fakeSSH{known: true, script: r.script, waitErr: r.wait}
		h := copyHost(t, f, "127.0.0.1:8787")
		h.sshHandshakeTimeout = 100 * time.Millisecond
		out, errOut, err := execWTModel(t, h, append([]string{"token", "copy-to"}, append(r.args, "client.example")...)...)
		text := out + errOut
		if err != nil {
			text += err.Error()
		}
		for _, a := range f.argvs {
			text += strings.Join(a, " ")
		}
		if strings.Contains(text, copyTok) {
			t.Errorf("%s: the token appears in stdout, stderr, the error or ssh's argv", r.name)
		}
	}
}

// TestTokenSentinelStatusAndRotateShowOnlyAFingerprint is the other half: PR 2's
// `token status` and `token rotate --dry-run` over a token file that holds
// copyTok print the fingerprint and never the token.
func TestTokenSentinelStatusAndRotateShowOnlyAFingerprint(t *testing.T) {
	for _, args := range [][]string{
		{"token", "status"},
		{"token", "status", "--scan-transcripts"},
		{"token", "rotate", "--dry-run"},
	} {
		h, tokPath := tokenServiceHost(t, copyTok) // BIND: the PR 2 helper, see below
		out, errOut, err := execWTModel(t, h, args...)
		text := out + errOut
		if err != nil {
			text += err.Error()
		}
		if strings.Contains(text, copyTok) {
			t.Errorf("%v: the token appears in the output", args)
		}
		if args[1] == "status" && !strings.Contains(text, tokenfile.Fingerprint(copyTok)) {
			t.Errorf("%v: no fingerprint:\n%s", args, text)
		}
		if got, _ := os.ReadFile(tokPath); string(got) != copyTok+"\n" {
			t.Errorf("%v: the token file changed (a dry run and a status write nothing)", args)
		}
	}
}
```

`tokenServiceHost(t, token) (*host, string)` is not written here: it is the one name to bind to PR 2's `cmd/wt-model/token_test.go`. Before writing this test, run `grep -n '^func ' wt/cmd/wt-model/token_test.go` on PR 2's branch and take the helper that `TestTokenStatus*` and `TestTokenRotate*` use to build a host over fake service state with a token file. If it has a different shape, write `tokenServiceHost` as a short adapter in this file that returns the host and the token file's path with `copyTok+"\n"` written at mode 0600, and do not change PR 2's helper. If PR 2 has no such helper (its tests build the host inline), copy those lines into the adapter. The banner and never-ready rows of the first test put the token in what the remote said before the ready line; the relay of that text on the failure path (Task 3.4) must redact it too.

- [ ] **Step 2: Run, expect pass or fix**

Run: `env $TESTENV go test ./cmd/wt-model -run 'TestTokenSentinel' -count=1`
Expected: ok. A failure is a real leak in Task 3.4's relay (for example, a banner line relayed in a success path without `redactRemote`); fix it there, not here.

- [ ] **Step 3: Reword PR 2's rotate note and `ScanStale` reminder to name `wt-model token copy-to HOST`**

PR 2 ships both lines naming `wt token import` (Task 2.3 item 5, Task 2.4 reminders); `copy-to` exists only from Task 3.4, so this PR changes them. (a) In `wt/internal/modelsetup/tokenrotate.go` the rotate plan note `remote clients hold the old token: copy the new one with wt token import on the client` becomes `remote clients hold the old token: send the new one with wt-model token copy-to HOST`. (b) In `wt/internal/modelsetup/stalecopies.go` the second always-present reminder `remote clients hold their own copy: copy the new token with wt token import on the client` becomes `remote clients hold their own copy: send the new token with wt-model token copy-to HOST`. (c) Update the assertions that quote either line in `tokenrotate_test.go` and `stalecopies_test.go` (`grep -n 'wt token import' wt/internal/modelsetup/*_test.go wt/cmd/wt-model/*_test.go`), regenerate the two rotate goldens with `env $TESTENV UPDATE_GOLDEN=1 go test ./internal/modelsetup -run TestServicePlanFormatMatchesTheGoldens`, and read the diff: only that one note line changes in `service_rotate.golden` and `service_rotate_no_restart.golden`. (d) Run `env $TESTENV go test ./internal/modelsetup ./cmd/wt-model -count=1`; expected ok.

- [ ] **Step 4: Docs (edit by the quoted anchors; line numbers drift after PR 1 and PR 2)**

1. `wt/CHANGELOG.md`, under `## Unreleased` `### Changed`, one entry: `**Breaking:** the model server's 401 text changed. With the token read from a file it now says which file and where the path came from, then the way to a rotated token: model server at ADDR refused the token (missing or wrong bearer token) from PATH (config token_file) — if the server's token was rotated, get the new one: on the server host run wt-model token copy-to THIS-HOST, or here wt token import; if not, check token_file under [model-server] in config.toml and that the server was started with the same token (WT_MODEL_TOKEN_FILE: check the file WT_MODEL_TOKEN_FILE names; WT_MODEL_TOKEN: ...from WT_MODEL_TOKEN — unset it to use the token file under [model-server], or set it to the server's current token). Host commands, which know no source, keep the old text. The http-to-TLS hint ends rotate the token on the host (wt-model token rotate) in place of (wt-model setup), and the heartbeat note names wt token import for remote and wt-model token status/restart for local. Local file-backed 401s likewise use status/restart, not the refused import. Scripts that match the old text move to the substring token_file under [model-server], which the config wording keeps.` Under `### Added`: `wt token import [--url URL] [--from-file PATH] [--no-check] [--handshake]` (framed input, server check, refuses local mode), `wt-model token copy-to [--url URL] [--remote-wt PATH] [--dry-run] [--yes] HOST` (ssh to the importer, token on stdin after a ready line), and hidden `wt token rotate|status|copy-to` pointers (exit 1).
2. `wt/docs/style-guide.md` W3 row: replace `the scores-file lines and the width note) | — |` with `the scores-file lines and the width note); **and 2026-11-30 (#790):** the model server's 401 (UnauthorizedError) names the token file and its source and the rotation way out (remote copy-to/import, local status/restart), the TLS hint says wt-model token rotate) | — |`.
3. `wt/docs/wt-session.md`: the TLS table row for `http://` to a TLS server ends `plus ; rotate the token on the host (wt-model token rotate) when the host is not loopback`; in "The refusals" the bullet `A server that does not answer, refuses the token, or speaks another API version` gains one sentence quoting the new 401 text and naming `wt token import`; a new section `## wt token import` before `## Moved to wt-model` (usage, the framing rules, the check order, exit codes 0 and 1, `--handshake` is what `copy-to` passes, refused on local mode, the env-override note); the moved list gains `token rotate`, `token status`, `token copy-to`.
4. `wt/docs/wt-model-server.md`: in "The token file", after PR 2's rotation bullet, add `give every client the new token with wt-model token copy-to HOST (ssh runs wt token import on HOST; the token goes on stdin only after HOST prints wt-token-import v1 ready)`; the Commands table gains `token copy-to`; add a short "Copying the token to a client" subsection with the host allowlist, the fixed ssh options, `known_hosts` rule (`--yes` never overrides an unknown host), the redaction of remote output and the exit codes 0/1/2/3. `wt/docs/wt-model.md`: a `wt-model token copy-to` entry beside PR 2's `token` entries, same content, with `Example` lines (`--dry-run` first, then the `--yes` form).
5. `docs/guides/13-deployment-use-cases.md` (the file is `13-deployment-use-cases.md`): the VM block's `scp ~/.config/wt-model/server.token <vm>:~/.config/agent-wt/remote-model-server.token` (line 71) becomes `wt-model token copy-to --url http://<host>:8787 <vm>` with the sentence that the VM needs `wt` on its non-login `PATH` (or `--remote-wt`); the Verification block's `curl -s -H "Authorization: Bearer $(cat ~/.config/wt-model/server.token)" \` line and its continuation `http://127.0.0.1:8787/control/v1/ping   # ...` (lines 140-141) are replaced by `wt-model token status               # the token file, its fingerprint, and whether the running server holds it` (the curl line expands the token into a process listing; the schema-skew note on the old comment moves into the sentence under the block). PR 2 edits section 1's sentence at line 42 (`put a copy of the server's token at ...`); this PR adds to it, after PR 2's wording, `or send it with \`wt-model token copy-to HOST\` (which runs \`wt token import\` there)`.
6. `docs/tools/ocr.md`, in `#### 401 inside Claude Code` (line ~154), after the `- **Seeing it for yourself.**` bullet and before the paragraph that begins `The gateway is \`wt-model serve\``: a bullet `- **Is the token stale?** No: the 401 above carries a valid token. To tell a stale token file from a good one without printing either, run \`wt-model token status\` on the server host (it compares fingerprints).` (The section already says rotating changes nothing.)
7. `docs/guides/00-config-map.md`: the `remote-model-server.token` row's writers cell becomes `the wt config Mode tab (remote mode, a pasted token), wt token import (a token piped in, or sent by wt-model token copy-to HOST), or you by hand; wt never deletes it`.
8. `wt/cmd/wt-model/CLAUDE.md`: one bullet `**copy-to sends the token only to a verified importer** (#790): the ssh seams are fields of host (sshStart, sshResolve, sshKnownHost, serverToken, sshHandshakeTimeout), the token goes to stdin only after the line modelmode.ImportHandshakeLine, remote output is relayed through redactRemote, and no secret is in argv, env or any output; TestTokenSentinelNeverLeaksAcrossAllTokenCommands holds it.` (`wt/cmd/wt-session` has no `CLAUDE.md`; nothing to edit there.)

- [ ] **Step 5: Check the docs**

Run: `bin/check-links` from the repo root, then `env $TESTENV go test ./cmd/wt-session ./cmd/wt-model -run 'Doc|Help|Moved' -count=1`
Expected: no broken links; ok.

- [ ] **Step 6: Commit**

```bash
git add wt/internal/modelsetup/tokenrotate.go wt/internal/modelsetup/stalecopies.go wt/internal/modelsetup/tokenrotate_test.go wt/internal/modelsetup/stalecopies_test.go wt/internal/modelsetup/testdata/service_rotate.golden wt/internal/modelsetup/testdata/service_rotate_no_restart.golden wt/cmd/wt-model/token_sentinel_test.go wt/CHANGELOG.md wt/docs/style-guide.md wt/docs/wt-session.md wt/docs/wt-model-server.md wt/docs/wt-model.md docs/guides/13-deployment-use-cases.md docs/tools/ocr.md docs/guides/00-config-map.md wt/cmd/wt-model/CLAUDE.md
git commit -m "docs(wt): token copy-to and import, the 401 wording, and the sentinel test (#790)" -m "Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

### Task 3.6: gate and pull request

**Files:** none (the PR body goes in a scratch file outside the repo).

- [ ] **Step 1: Run the gate in the background**

Run, with `run_in_background`: `make pre-pr > $S/pre-pr-3.log 2>&1; echo GATE_EXIT=$? >> $S/pre-pr-3.log` from the worktree root (no inner `&`). Wait for the notification, then `tail -n 30 $S/pre-pr-3.log` and read `GATE_EXIT=`. The notification's own exit code is the wrapper's, not the gate's.

- [ ] **Step 2: Fix until `GATE_EXIT=0`**

A red step is named in the log. Fix the cause and rerun the whole gate. A red only in `internal/modelclient` 30 ms/3 s timing tests is load: rerun idle and run that test alone before pushing, never push on red. Reminder: the `GOMAXPROCS=1` pass runs. `./cmd/wt-model` and `./cmd/wt-session` are already in `SINGLE_P_PKGS` (`wt/Makefile:85`), so the fake-ssh tests (goroutines, pipes, a 100 ms handshake timeout) run single-P too; if one hangs only there, the cause is a goroutine that waits on a channel the test side never feeds, not a Makefile change (`internal/gitenv/singlep_test.go`'s `TestEveryGoroutineWaitingPackageIsInTheSingleP` needs no edit).

- [ ] **Step 3: Push and open the PR**

Write the body to `$S/pr3-body.md` (what the PR adds, the exit codes, the tests that pin the invariants, the live check not run here, the line `Refs #790` and no closing keyword anywhere in it, "then close" included, and a last line `🤖 Generated with [Claude Code](https://claude.com/claude-code)`), then: `git push -u origin feat/token-lifecycle-3-client` and `gh pr create --base feat/token-lifecycle-2-token-status-rotate --head feat/token-lifecycle-3-client --title "feat(wt): client side of the token lifecycle: wt token import, wt-model token copy-to, 401 wording" --body-file $S/pr3-body.md`.
Expected: a PR URL; the body is not passed on the command line.

- [ ] **Step 4: Owner's actions, not agent tasks**

The real rotation, `wt-model token copy-to` to a real client and the merge are the owner's; the live check of `copy-to` and `import` uses a scratch label and scratch `HOME` only and is listed in the PR body as pending.
## PR 4: optional Setup tab rotate key

This PR adds the `T` key to the Setup tab of `wt-model setup`. It starts the same plan `wt-model token rotate` builds (`modelsetup.ServicePlan`, `OpRotate`): the tab shows that plan's `Format()` and its one question on the existing confirm screen, applies it on `y`, then shows the new fingerprint and the stale-copy report. The final review adds the engine's explicit uncertain-write result bit and lock-time plan revalidation, but changes no wire shape or CLI exit mapping, and the tab never holds, reads or shows a token: it only handles a `ServicePlan` and a `ServiceResult`, which carry none. It is the last, droppable stage: PRs 1 to 3 stand without it. Branch `feat/token-lifecycle-4-setup-rotate-key` (made in the shared worktree `.worktrees/token-lifecycle` with `git switch -c` from `feat/token-lifecycle-3-client`; no new worktree), stacked on PR 3's branch (it uses PR 1's `ObserveService`, `BuildServicePlan` and `ApplyService`, and PR 2's `OpRotate`, `StepRotateToken`, `ServiceResult.NewFingerprint` and `ServiceResult.Stale`). Every command below runs from `wt/` unless it says otherwise (module root `wt/`, package `internal/modeleditor`; the package is already in `SINGLE_P_PKGS`, so no Makefile change).

Facts the tasks rest on (checked against the code at the base of PR 1; PR 1 and PR 2 add the `modelsetup` names):

- `SetupDeps` is in `wt/internal/modeleditor/tabs.go:122`. `SetupDepsFromEnv(env modelsetup.Env) SetupDeps` is at `:137` and `withDefaults()` at `:158`; both are built from `modelsetup.DefaultEnv()` defaults.
- The Setup tab is `wt/internal/modeleditor/setup_tab.go` (key handler `updateSetup`, `case "R"` at about `:885`; confirm handler `updateSetupConfirm`; `finishSetupWrite`) and `wt/internal/modeleditor/setup_view.go` (`setupHints` at `:25`, `setupPromptView` at `:~400`). Messages from commands are dispatched in `wt/internal/modeleditor/editor.go:~130-145`.
- A command never calls a dep from `Update`: each dep is captured in `m.setup...` before the `tea.Cmd` is built (the existing `setupPlanCmd`, `setupApplyCmd`, `setupControlCmd` are the pattern; `TestSetupTabCallsApplyAndControlOnlyFromCommands` pins it).
- The two predicates every key reads (T5): `setupWriteBlocked()` (not loaded, config.toml unreadable, busy) and `setupControlBlocked()` (adds: mode is not local, platform not OK). Their messages name `s, x and R`, so `T` gets its own wording.
- The existing confirm prompts are `setupPrompt` constants (`promptApply` ... `promptGateway`); the view draws a plan with `editorkit.PlanPromptView(bar, text, question, hints, width, height, dim)`; the question text carries no `[y/N]` (the view adds it, as `cli.AskOnTTY` does).
- `editorkit.NewResultScreen(recovery string, notes []string, text string) *ResultScreen` is nil when there are no notes and no recovery; the stale-copy report always has reminders, so a rotation always gets a result screen.
- The full hint tier of a local machine at the base of this PR is 116 characters (`left/right mode · down fields · a apply · g gateway · k key · c check · r re-read · s/x/R server · tab next · q quit`, counted in runes, which is what `editorkit.FitHints` compares with the width). Adding ` · T rotate token` makes it 133, so at width 120 the second (bare-key) tier is drawn and the existing tests that read full-tier labels at width 120 (`TestSetupTabHintsNameOnlyKeysThatAct`, `TestSetupTabGatewayKeyIsBlockedLikeEveryWrite`) move to width 140 (Task 4.3). The tests at width 200 (`setup_litellm_test.go`) and the ones that read only `quit` are unaffected.
- The launchd label is the constant `modelsetup.AgentLabel` (`local.wt-model.serve`, `wt/internal/modelsetup/env.go:33`) and the engine passes it to every `launchctl` call; the real `Launchd` seam addresses `gui/<uid>/<label>`, which a scratch `HOME` does not change. So a scratch home cannot give the tab a scratch label: pressing `y` on `T` with the real agent loaded would `kickstart -k` the REAL server. Task 4.4 therefore never presses `y` outside the fake-seam tests.
- `wt/internal/modeleditor/setup_tab_test.go`'s `TestSetupTabSourceNeverFormatsAPlanWithV` fails the build if `setup_tab.go`, `setup_view.go` or `setup_litellm.go` holds a `%v`, `%+v` or `%#v`: the new code formats with `%s`/`%d` and string concatenation only.
- Names from the earlier PRs this part consumes, exactly as the cross-PR contract fixes them: `modelsetup.ServicePlan` (fields `Op`, `Steps []Step`, `Notes`, `Advice []Advice`, `Question`, `Restart RestartKind`), `modelsetup.Advice{Warning bool; Text string}`, `(ServicePlan).Format() string`, `modelsetup.ServiceResult` (fields `Done`, `Failed`, `Err`, `Warnings`, `Notes`, `Recovery`, `Changed`, `Uncertain`, `PID`, `Listen`, `Started`, `NewFingerprint string`, `Stale StaleReport`), `modelsetup.StaleReport{Holding, Skipped, Reminders []string; Orphan string; NoToken bool}`, `modelsetup.ObserveService(ctx, env, ServiceObserve{})`, `modelsetup.BuildServicePlan(st ServiceState, want ServiceWant) (ServicePlan, error)` (a refusal is `*modelsetup.RefusalError`), `modelsetup.ApplyService(ctx, env, p ServicePlan, progress func(string)) ServiceResult`, `modelsetup.OpRotate`, `modelsetup.StepRotateToken`, `modelsetup.StepKickstart`, `modelsetup.StepWait`, `modelsetup.ActionWaitNewServer`, `modelsetup.RestartKickstart`. The question is always non-empty (PR 2's `TestBuildServicePlanRotate*`).

### Task 4.1: SetupDeps RotatePlan and RotateApply

**Files:**
- Modify: `wt/internal/modeleditor/tabs.go:122-176` (`SetupDeps`, `SetupDepsFromEnv`, `withDefaults`)
- Modify: `wt/internal/modeleditor/setup_tab_test.go:63-137` (the `setupMachine` fake and its `deps()`), `:436-448` (`TestSetupDepsWithDefaultsFillsOnlyNilFuncs`)
- Test: `wt/internal/modeleditor/setup_tab_test.go` (new `TestSetupDepsFromEnvRotatePlanRefusesWithoutLaunchd`)

**Interfaces:**
- Consumes: `modelsetup.ObserveService`, `modelsetup.BuildServicePlan`, `modelsetup.ApplyService`, `modelsetup.ServiceObserve`, `modelsetup.ServiceWant`, `modelsetup.OpRotate`, `modelsetup.ServicePlan`, `modelsetup.ServiceResult` (PR 1 and PR 2).
- Produces (Task 4.2 uses these exact names):
  ```go
  // in SetupDeps
  RotatePlan  func(ctx context.Context) (modelsetup.ServicePlan, error)
  RotateApply func(ctx context.Context, p modelsetup.ServicePlan, progress func(string)) modelsetup.ServiceResult
  ```
  and in the test fake, fields on `setupMachine`: `rotatePlans, rotateApplies int`, `rotatePlan modelsetup.ServicePlan`, `rotateErr error`, `rotateResult modelsetup.ServiceResult`, `rotateProgress []string`, `rotateApplied []modelsetup.ServicePlan`; `deps()` records `"rotate-plan"` and `"rotate-apply"` in `sm.seq`; helper `rotatePlanFixture() modelsetup.ServicePlan` and `rotateResultFixture() modelsetup.ServiceResult` (below).

- [ ] **Step 1: Write the failing tests and extend the fake.** In `setup_tab_test.go` extend `setupMachine` (struct at `:63`, `deps()` at `:90`; the fake never touches a file or a token) with the fields named under Produces and these two entries in the `SetupDeps` literal `deps()` returns (`rotatePlans` counts before it returns, so a test can tell a call from a refusal; a refusal carries no plan):

  ```go
  RotatePlan: func(context.Context) (modelsetup.ServicePlan, error) {
  	sm.rotatePlans++
  	sm.seq = append(sm.seq, "rotate-plan")
  	if sm.rotateErr != nil {
  		return modelsetup.ServicePlan{}, sm.rotateErr
  	}
  	return sm.rotatePlan, nil
  },
  RotateApply: func(_ context.Context, p modelsetup.ServicePlan, progress func(string)) modelsetup.ServiceResult {
  	sm.rotateApplies++
  	sm.seq = append(sm.seq, "rotate-apply")
  	sm.rotateApplied = append(sm.rotateApplied, p)
  	for _, line := range sm.rotateProgress {
  		progress(line)
  	}
  	return sm.rotateResult
  },
  ```

  Add the two fixtures, extend the nil-check of the existing test, and add the wiring test. Test comments follow the repo's what/why convention.

  ```go
  // rotatePlanFixture is the plan BuildServicePlan(OpRotate) makes for a
  // managed, loaded agent: write the token, restart onto it, wait for it.
  func rotatePlanFixture() modelsetup.ServicePlan {
  	return modelsetup.ServicePlan{
  		Op: modelsetup.OpRotate,
  		Steps: []modelsetup.Step{
  			{Kind: modelsetup.StepRotateToken, Path: "/Users/dev/.config/wt-model/server.token"},
  			{Kind: modelsetup.StepKickstart, Detail: "restart wt-model (launchctl kickstart -k)"},
  			{Kind: modelsetup.StepWait, Action: modelsetup.ActionWaitNewServer},
  		},
  		Advice:    []modelsetup.Advice{{Warning: true, Text: "run this from a plain terminal"}},
  		Question:  "2 client session(s) use wt-model and requests in flight are cut; replace the token and restart anyway?",
  		Restart:   modelsetup.RestartKickstart,
  		TokenFile: "/Users/dev/.config/wt-model/server.token",
  	}
  }

  // rotateResultFixture is what ApplyService returns after a rotation that
  // worked: a new fingerprint and a stale-copy report (names only).
  func rotateResultFixture() modelsetup.ServiceResult {
  	return modelsetup.ServiceResult{
  		Done: rotatePlanFixture().Steps, Changed: true, PID: 4242, Listen: "127.0.0.1:8787",
  		NewFingerprint: "3fa91c07",
  		Stale: modelsetup.StaleReport{
  			Holding:   []string{"~/.pi/agent/models.json"},
  			Reminders: []string{"running agent sessions hold the old token: relaunch them"},
  			Orphan:    "~/.config/agent-wt/model-server.token",
  		},
  	}
  }
  ```

  In `TestSetupDepsWithDefaultsFillsOnlyNilFuncs` add `d.RotatePlan == nil || d.RotateApply == nil` to the nil check. Add:

  ```go
  // TestSetupDepsFromEnvRotatePlanRefusesWithoutLaunchd pins that the
  // production RotatePlan is ObserveService plus BuildServicePlan(OpRotate)
  // over the Env it was built from: on a host with no launchd the plan is a
  // refusal in the engine's own type, no step is planned, and nothing is
  // written to the home (a refused rotation leaves the machine untouched).
  func TestSetupDepsFromEnvRotatePlanRefusesWithoutLaunchd(t *testing.T) {
  	dir := t.TempDir()
  	scratchConfigHome(t)
  	var pings, gets []string
  	env := modelsetup.DefaultEnv()
  	env.Net, env.Host, env.Launchd, env.LiteLLM = recNet{&pings, &gets}, tmpHost{home: dir}, noLaunchd{}, noLiteLLM{dir: dir}
  	plan, err := SetupDepsFromEnv(env).RotatePlan(context.Background())
  	var ref *modelsetup.RefusalError
  	if !errors.As(err, &ref) || len(plan.Steps) != 0 {
  		t.Fatalf("RotatePlan = %+v, %v; want a *RefusalError and no steps", plan, err)
  	}
  	if left, _ := os.ReadDir(dir); len(left) != 0 || len(pings) != 0 {
  		t.Errorf("a refused rotation touched the machine: %d files, pings %v", len(left), pings)
  	}
  }
  ```
- [ ] **Step 2: Run and see it fail.**
  `go test ./internal/modeleditor -run 'TestSetupDeps' -count=1`
  Expected: a compile failure, `unknown field RotatePlan in struct literal of type SetupDeps` / `d.RotatePlan undefined`.
- [ ] **Step 3: Implement.** In `tabs.go` add the two fields to `SetupDeps` (doc comment: "RotatePlan plans the token rotation `T` offers; RotateApply runs it"), fill them in `SetupDepsFromEnv` (`RotatePlan`: `st := modelsetup.ObserveService(ctx, env, modelsetup.ServiceObserve{})` then `return modelsetup.BuildServicePlan(st, modelsetup.ServiceWant{Op: modelsetup.OpRotate})`; `RotateApply`: `return modelsetup.ApplyService(ctx, env, p, progress)`), and default both in `withDefaults()` like the others. The tab offers no `NoRestart` and no transcript scan.
- [ ] **Step 4: Run and see it pass.**
  `go test ./internal/modeleditor -run 'TestSetupDeps' -count=1` then `go build ./... && go vet ./internal/modeleditor ./cmd/wt-model`
  (`cmd/wt-model` builds `SetupDepsFromEnv(h.setupEnv())` at `cmd/wt-model/model_tui.go:52`, so its `Shield` and `Record` come from PR 1's `setupEnv` with no change here.)
- [ ] **Step 5: Commit.**
  `git add wt/internal/modeleditor/tabs.go wt/internal/modeleditor/setup_tab_test.go`
  Message: `feat(wt-model): Setup tab deps for a token rotation (Refs #790)` with a body line and the final line `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

### Task 4.2: the T key: plan, confirm, apply, result

**Files:**
- Modify: `wt/internal/modeleditor/setup_tab.go` (prompt constant after `promptGateway` at `:61`; `setupTab` fields after `gatewayOn` at `:148`; messages near `setupGatewayMsg` at `:222`; `case "T"` in `updateSetup` next to `case "R"` at `:885`; `esc`, `y` and `n` branches of `updateSetupConfirm` at `:1011-1075`; new functions after `applySetupGateway` at `:651`)
- Modify: `wt/internal/modeleditor/setup_view.go` (`setupPromptView`, `case promptRotate`; `setupHints` confirm tier for the prompt)
- Modify: `wt/internal/modeleditor/editor.go:~135-145` (dispatch the two new messages)
- Test: `wt/internal/modeleditor/setup_tab_test.go`

**Interfaces:**
- Consumes: `SetupDeps.RotatePlan` and `SetupDeps.RotateApply`, `rotatePlanFixture()` and `rotateResultFixture()`, the `setupMachine` fields (Task 4.1); `editorkit.Scrub(s string) string`, `editorkit.NewResultScreen(recovery string, notes []string, text string) *editorkit.ResultScreen`, `editorkit.PlanPromptView(bar, planText, question string, hints []string, width, height int, dim lipgloss.Style) string`; `modelsetup.ServicePlan.Format()`; `modelsetup.RefusalError` (an alias of `modelmode.RefusalError{Reasons []string}`, `plan.go:162`); the existing test helpers `setupEditor`, `keys`, `send`, `flat`, `plain`, `keyMsg`, `fullState`, `offMacState`, `parseErrState`, `scratchConfigHome`, `recNet`, `tmpHost`, `noLaunchd`, `noLiteLLM`.
- Produces (Task 4.3 uses `setupRotateBlocked`):
  ```go
  const promptRotate setupPrompt            // after promptGateway
  // setupTab fields
  rotate     modelsetup.ServicePlan         // the plan the confirm is about
  rotateText string                         // its confirm text
  type setupRotatePlannedMsg struct{ gen int; plan modelsetup.ServicePlan; err error }
  type setupRotatedMsg struct{ res modelsetup.ServiceResult; progress []string }
  func (m *model) setupRotateBlocked() string
  func (m *model) startRotate() tea.Cmd
  func (m *model) applySetupRotatePlanned(msg setupRotatePlannedMsg)
  func (m *model) setupRotateApplyCmd() tea.Cmd
  func (m *model) applySetupRotated(msg setupRotatedMsg) tea.Cmd
  func setupRotateText(p modelsetup.ServicePlan) string
  func setupRotateResult(res modelsetup.ServiceResult, progress []string) (text string, notes []string)
  ```

- [ ] **Step 1: Write the failing tests.** Add to `setup_tab_test.go`; each test has the what/why comment.

  ```go
  // TestSetupTabRotateKeyShowsPlanThenApplies pins the whole T flow: the key
  // hands planning to a command (Update calls no dep), the confirm screen
  // shows the plan's own Format, any advice and the plan's question with
  // [y/N], nothing is applied before y, y runs RotateApply with that exact
  // plan, and the result says the new fingerprint and names the stale copies
  // (names only) on a result screen, after which the machine is read again.
  func TestSetupTabRotateKeyShowsPlanThenApplies(t *testing.T) {
  	sm := &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture(), rotateResult: rotateResultFixture(),
  		rotateProgress: []string{"replaced the token file"}}
  	m := setupEditor(t, sm, 140, 40)
  	next, cmd := m.Update(keyMsg("T"))
  	m = next.(*model)
  	if cmd == nil || sm.rotatePlans != 0 {
  		t.Fatalf("T: cmd = %v rotatePlans = %d, want the plan handed to a command", cmd != nil, sm.rotatePlans)
  	}
  	m = send(t, m, cmd())
  	if m.setup.phase != setupConfirm || m.setup.prompt != promptRotate || sm.rotateApplies != 0 {
  		t.Fatalf("after the plan: phase %v prompt %v applies %d, want the rotate confirm and nothing applied", m.setup.phase, m.setup.prompt, sm.rotateApplies)
  	}
  	v := flat(plain(m))
  	for _, want := range []string{
  		flat(strings.SplitN(rotatePlanFixture().Format(), "\n", 2)[0]),
  		flat("warning: run this from a plain terminal"),
  		flat(rotatePlanFixture().Question + " [y/N]"),
  	} {
  		if !strings.Contains(v, want) {
  			t.Errorf("the confirm lacks %q:\n%s", want, plain(m))
  		}
  	}
  	m = keys(t, m, "y")
  	if got := strings.Join(sm.seq, ","); got != "observe,rotate-plan,rotate-apply,observe" {
  		t.Errorf("dep calls = %s", got)
  	}
  	if len(sm.rotateApplied) != 1 || sm.rotateApplied[0].Op != modelsetup.OpRotate || len(sm.rotateApplied[0].Steps) != 3 {
  		t.Errorf("applied plans = %+v, want the one shown", sm.rotateApplied)
  	}
  	if !strings.Contains(m.setup.status, "token rotated: fingerprint 3fa91c07") || !strings.Contains(m.setup.status, "replaced the token file") {
  		t.Errorf("status %q does not say the new fingerprint after the progress line", m.setup.status)
  	}
  	r := m.setup.result
  	if r == nil {
  		t.Fatal("no result screen, want the stale-copy report on one")
  	}
  	all := flat(strings.Join(r.Notes, "\n"))
  	for _, want := range []string{"still holding the old token: ~/.pi/agent/models.json", "relaunch them",
  		"orphaned token file, nothing reads it: ~/.config/agent-wt/model-server.token"} {
  		if !strings.Contains(all, flat(want)) {
  			t.Errorf("the notes lack %q: %q", want, r.Notes)
  		}
  	}
  }

  // TestSetupTabRotateDeclineAndEscApplyNothing pins P1 for T: n, esc and any
  // other key than y leave the file alone, say so, and never reach RotateApply.
  func TestSetupTabRotateDeclineAndEscApplyNothing(t *testing.T) {
  	for _, k := range []string{"n", "esc"} {
  		sm := &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture()}
  		m := keys(t, setupEditor(t, sm, 120, 40), "T", k)
  		if m.setup.phase != setupView || sm.rotateApplies != 0 || !strings.Contains(m.setup.status, "token not rotated; nothing was changed") {
  			t.Errorf("%s: phase %v applies %d status %q", k, m.setup.phase, sm.rotateApplies, m.setup.status)
  		}
  	}
  	sm := &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture()}
  	m := keys(t, setupEditor(t, sm, 120, 40), "T", "x", "enter")
  	if m.setup.prompt != promptRotate || m.setup.phase != setupConfirm || sm.rotateApplies != 0 {
  		t.Errorf("a stray key answered the question: phase %v applies %d", m.setup.phase, sm.rotateApplies)
  	}
  }

  // TestSetupTabRotateRefusalIsShownInItsOwnWords pins that a plan the engine
  // refuses (a symlinked token file, a record that disagrees with the plist)
  // shows the refusal's reasons on the status line, opens no confirm and
  // applies nothing; an error that is not a refusal says nothing was changed.
  func TestSetupTabRotateRefusalIsShownInItsOwnWords(t *testing.T) {
  	refusal := &modelsetup.RefusalError{Reasons: []string{"the token file is a symlink to /Users/dev/dotfiles/server.token; name that target as the token file; nothing was changed"}}
  	sm := &setupMachine{states: []modelsetup.State{fullState()}, rotateErr: refusal}
  	m := keys(t, setupEditor(t, sm, 140, 40), "T")
  	if m.setup.phase != setupView || !strings.Contains(m.setup.status, "is a symlink to /Users/dev/dotfiles/server.token") || sm.rotateApplies != 0 {
  		t.Errorf("refusal: phase %v applies %d status %q", m.setup.phase, sm.rotateApplies, m.setup.status)
  	}
  	sm = &setupMachine{states: []modelsetup.State{fullState()}, rotateErr: errors.New("disk on fire")}
  	m = keys(t, setupEditor(t, sm, 140, 40), "T")
  	if !strings.Contains(m.setup.status, "no plan: disk on fire; nothing was changed") {
  		t.Errorf("plain error: status %q", m.setup.status)
  	}
  }

  // TestSetupTabRotateBlockedSaysWhy pins that T does nothing, in words that
  // name T and the way out, when a rotation cannot run: before the first read,
  // on a config.toml that does not parse, while busy, outside local mode, off
  // macOS, and with no token file to rotate. Nothing is planned in any case.
  func TestSetupTabRotateBlockedSaysWhy(t *testing.T) {
  	native := fullState()
  	native.Resolution.Mode = modelmode.ModeNative
  	noTok := fullState()
  	noTok.Token.Exists = false
  	off := offMacState()
  	off.Resolution = modelmode.Resolution{Mode: modelmode.ModeLocal, Source: modelmode.SourceStored}
  	cases := []struct{ name string; st modelsetup.State; want string }{
  		{"parse error", parseErrState(), "does not parse"},
  		{"native", native, "T rotates the local model server's token: choose local first"},
  		{"off macOS", off, "the local model server cannot run here, so T does nothing"},
  		{"no token file", noTok, "there is no token file to rotate: press a to create one; nothing was changed"},
  	}
  	for _, c := range cases {
  		sm := &setupMachine{states: []modelsetup.State{c.st}, rotatePlan: rotatePlanFixture()}
  		m := keys(t, setupEditor(t, sm, 140, 40), "T")
  		if !strings.Contains(m.setup.status, c.want) || sm.rotatePlans != 0 || m.setup.phase != setupView {
  			t.Errorf("%s: status %q plans %d phase %v, want %q", c.name, m.setup.status, sm.rotatePlans, m.setup.phase, c.want)
  		}
  	}
  	sm := &setupMachine{states: []modelsetup.State{fullState()}}
  	m := setupEditor(t, sm, 140, 40)
  	m.setup.busy = true
  	if m = keys(t, m, "T"); !strings.Contains(m.setup.status, "wait") || sm.rotatePlans != 0 {
  		t.Errorf("busy: status %q plans %d", m.setup.status, sm.rotatePlans)
  	}
  }

  // TestSetupTabRotateFailureNamesWhatChanged pins the two failure words: a
  // rotation that failed before any change says nothing was changed; one that
  // failed after the file or the server changed says so and points at
  // `wt-model token status`; the engine's recovery text reaches the result
  // screen either way.
  func TestSetupTabRotateFailureNamesWhatChanged(t *testing.T) {
  	for _, c := range []struct{ changed bool; want string }{
  		{false, "token not rotated: the new server never answered; nothing was changed"},
  		{true, "token rotation did not finish: the new server never answered; the token file or the server may already have changed: wt-model token status says which"},
  	} {
  		res := modelsetup.ServiceResult{Err: errors.New("the new server never answered"), Changed: c.changed, Recovery: "wt-model restart"}
  		sm := &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture(), rotateResult: res}
  		m := keys(t, setupEditor(t, sm, 140, 40), "T", "y")
  		if m.setup.result == nil || m.setup.result.Recovery != "wt-model restart" || !strings.Contains(m.setup.result.Text, c.want) {
  			t.Errorf("changed=%v: result %+v, want text %q and the recovery", c.changed, m.setup.result, c.want)
  		}
  	}
  }

  // TestSetupTabQuitWaitsForARotationInFlight pins that a quit asked for while
  // a rotation is out is held until its result is in: leaving between the
  // token write and the restart would hide the one result that says whether
  // the server holds the new token.
  func TestSetupTabQuitWaitsForARotationInFlight(t *testing.T) {
  	sm := &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture(), rotateResult: rotateResultFixture()}
  	m := keys(t, setupEditor(t, sm, 120, 40), "T")
  	next, apply := m.Update(keyMsg("y"))
  	m = next.(*model)
  	if apply == nil || sm.rotateApplies != 0 || !m.setup.writing {
  		t.Fatalf("y: cmd = %v applies = %d writing = %v, want the apply handed to a command", apply != nil, sm.rotateApplies, m.setup.writing)
  	}
  	next, cmd := m.Update(keyMsg("q"))
  	m = next.(*model)
  	if cmd != nil || !m.quitPending {
  		t.Fatalf("q during the rotation: cmd = %v quitPending = %v, want the quit held", cmd != nil, m.quitPending)
  	}
  	m = send(t, m, apply())
  	if m.setup.result == nil || !strings.Contains(m.setup.result.Text, "3fa91c07") {
  		t.Errorf("the held quit lost the result: %+v", m.setup.result)
  	}
  }
  ```
  Two more tests. First, in `setup_tab_test.go`, one that pins the repo's carry-forward 8 for the two new deps (each dep is captured when its command is made):

  ```go
  // TestSetupTabRotateDepsAreCapturedWithTheCommand pins that T and y hand the
  // plan and the apply to commands that took the deps when they were made:
  // Update calls neither, and swapping the deps afterwards changes nothing the
  // commands do (the same rule as TestSetupTabCallsApplyAndControlOnlyFromCommands).
  func TestSetupTabRotateDepsAreCapturedWithTheCommand(t *testing.T) {
  	sm := &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture(), rotateResult: rotateResultFixture()}
  	other := &setupMachine{}
  	m := setupEditor(t, sm, 140, 40)
  	next, plan := m.Update(keyMsg("T"))
  	m = next.(*model)
  	m.opts.Setup = other.deps()
  	m = send(t, m, plan())
  	m.opts.Setup = sm.deps()
  	next, apply := m.Update(keyMsg("y"))
  	m = next.(*model)
  	if plan == nil || apply == nil || sm.rotateApplies != 0 {
  		t.Fatalf("Update ran a dep: plan %v apply %v applies %d", plan != nil, apply != nil, sm.rotateApplies)
  	}
  	m.opts.Setup = other.deps()
  	apply()
  	if sm.rotatePlans != 1 || sm.rotateApplies != 1 || other.rotatePlans != 0 || other.rotateApplies != 0 {
  		t.Errorf("the commands did not use the deps captured with them: %d/%d here, %d/%d swapped in", sm.rotatePlans, sm.rotateApplies, other.rotatePlans, other.rotateApplies)
  	}
  }
  ```

  Second, the no-secret invariant, pinned over the production engine and not over a fake (a fake that is never handed a token cannot leak one, so a test over it proves nothing). New file `wt/internal/modeleditor/setup_rotate_engine_test.go`, with the repo's what/why comment on every test and these seams, all fakes: the real `Launchd` refuses in a test binary, so no `launchctl` ever runs, and every path is under `t.TempDir()`:

  ```go
  // rotateHost is tmpHost on macOS, with the test user's uid (the engine
  // refuses a token file the user does not own) and real entropy.
  type rotateHost struct{ tmpHost }

  func (rotateHost) GOOS() string { return "darwin" }
  func (rotateHost) UID() int     { return os.Getuid() }
  // tmpHost.Executable errors; the plist above names this binary, and a
  // rotation that re-renders or compares the agent's arguments needs it.
  func (rotateHost) Executable() (string, error) { return "/usr/local/bin/wt-model", nil }
  func (rotateHost) RandRead(b []byte) error {
  	_, err := rand.Read(b) // crypto/rand
  	return err
  }

  // loadedLaunchd is a launchd with the agent loaded and running. It records
  // every call as a string and runs onKick on a kickstart, which is where the
  // test starts the "new server" by writing a newer serve.json.
  type loadedLaunchd struct {
  	calls  *[]string
  	onKick func()
  }

  func (loadedLaunchd) Available() bool { return true }
  func (loadedLaunchd) Print(context.Context, string) (modelsetup.LaunchdJob, error) {
  	return modelsetup.LaunchdJob{Loaded: true, Running: true, PID: 4242}, nil
  }
  func (l loadedLaunchd) Bootstrap(_ context.Context, p string) error {
  	*l.calls = append(*l.calls, "bootstrap "+p)
  	return nil
  }
  func (l loadedLaunchd) Bootout(_ context.Context, label string) error {
  	*l.calls = append(*l.calls, "bootout "+label)
  	return nil
  }
  func (l loadedLaunchd) Kickstart(_ context.Context, label string, kill bool) error {
  	*l.calls = append(*l.calls, "kickstart "+label+" kill="+strconv.FormatBool(kill))
  	l.onKick()
  	return nil
  }

  // acceptNet is recNet whose Ping answers cleanly and keeps the token each
  // ping carried, in a slice the test only searches, never prints.
  type acceptNet struct {
  	recNet
  	tokens *[]string
  }

  func (n acceptNet) Ping(_ context.Context, ep modelping.Endpoint) (modelapi.Ping, modelping.Kind, string, error) {
  	*n.tokens = append(*n.tokens, ep.Token)
  	return modelapi.Ping{}, modelping.KindNone, "", nil
  }
  ```

  ```go
  // TestSetupTabRotateOverTheRealEngineNeverShowsTheToken drives T, then y,
  // through the production RotatePlan and RotateApply (PR 1's service engine
  // with PR 2's rotation) over the seams above: a temp home holding a managed
  // plist and a 0600 token file with a recognisable old value, a serve.json
  // that a kickstart replaces with a newer one, a Net that accepts every ping.
  // At a wide and a 40x12 terminal it scans the plan screen, the screen while
  // the apply is out, the result screen, the status, the result's text, notes
  // and recovery, and every launchd call and ping url, for the old and the
  // new token: none holds either. It also pins what the engine did through
  // the tab: the file now differs and is 0600, exactly one `kickstart -k` and
  // no bootout were issued, the one ping that carried a token carried the new
  // one, and the status names tokenfile.Fingerprint of the new value.
  func TestSetupTabRotateOverTheRealEngineNeverShowsTheToken(t *testing.T) {
  	const oldTok = "OLD-SENTINEL-0123456789abcdef0123456789abcdef"
  	for _, size := range [][2]int{{140, 50}, {40, 12}} {
  		dir := t.TempDir()
  		t.Setenv("HOME", dir)
  		scratchConfigHome(t)
  		tokPath := filepath.Join(dir, "wt-model", "server.token")
  		plistPath := filepath.Join(dir, "Library", "LaunchAgents", modelsetup.AgentLabel+".plist")
  		record := servestate.Store{Path: filepath.Join(dir, "serve.json")}
  		for _, d := range []string{filepath.Dir(tokPath), filepath.Dir(plistPath)} {
  			if err := os.MkdirAll(d, 0o700); err != nil {
  				t.Fatal(err)
  			}
  		}
  		plist := modelsetup.RenderAgentPlist(modelsetup.AgentSpec{Binary: "/usr/local/bin/wt-model", Listen: "127.0.0.1:8787", TokenFile: tokPath, Path: "/usr/bin:/bin", Home: dir})
  		if err := os.WriteFile(tokPath, []byte(oldTok+"\n"), 0o600); err != nil {
  			t.Fatal(err)
  		}
  		if err := os.WriteFile(plistPath, plist, 0o600); err != nil {
  			t.Fatal(err)
  		}
  		rec := servestate.Record{PID: 4242, Listen: "127.0.0.1:8787", TokenFile: tokPath, Started: time.Now().Add(-time.Hour)}
  		if err := record.Write(rec); err != nil {
  			t.Fatal(err)
  		}

  		var calls, pings, gets, pingTokens []string
  		env := modelsetup.DefaultEnv()
  		env.Host = rotateHost{tmpHost{home: dir}}
  		env.Launchd = loadedLaunchd{calls: &calls, onKick: func() {
  			rec.PID, rec.Started = 4243, time.Now()
  			if err := record.Write(rec); err != nil {
  				t.Error(err)
  			}
  		}}
  		env.Net = acceptNet{recNet{&pings, &gets}, &pingTokens}
  		env.LiteLLM = noLiteLLM{dir: dir}
  		env.Record = record
  		env.PidAlive = func(int) bool { return true }
  		env.Sessions = func(context.Context, servestate.Record) (map[string]int, error) { return map[string]int{}, nil }

  		sm := &setupMachine{states: []modelsetup.State{fullState()}}
  		m := setupEditor(t, sm, size[0], size[1])
  		prod := SetupDepsFromEnv(env)
  		m.opts.Setup.RotatePlan, m.opts.Setup.RotateApply = prod.RotatePlan, prod.RotateApply

  		m = keys(t, m, "T")
  		if m.setup.phase != setupConfirm || m.setup.prompt != promptRotate {
  			t.Fatalf("%dx%d: T did not reach the rotate confirm: phase %v, status %q", size[0], size[1], m.setup.phase, m.setup.status)
  		}
  		screens := []string{plain(m), m.setup.status, m.setup.rotateText, m.setup.rotate.Question}
  		if size[0] == 140 && !strings.Contains(flat(plain(m)), flat("replace the token file")) {
  			t.Errorf("the plan screen does not list the token step:\n%s", plain(m))
  		}
  		next, apply := m.Update(keyMsg("y"))
  		m = next.(*model)
  		screens = append(screens, plain(m), m.setup.status)
  		m = send(t, m, apply())
  		if m.setup.result == nil {
  			t.Fatalf("%dx%d: no result screen after the rotation; status %q", size[0], size[1], m.setup.status)
  		}
  		screens = append(screens, plain(m), m.setup.status, m.setup.result.Text, strings.Join(m.setup.result.Notes, "\n"), m.setup.result.Recovery)

  		raw, err := os.ReadFile(tokPath)
  		if err != nil {
  			t.Fatal(err)
  		}
  		newTok := strings.TrimSpace(string(raw))
  		if newTok == "" || newTok == oldTok {
  			t.Fatalf("%dx%d: the token file was not replaced", size[0], size[1])
  		}
  		if fi, err := os.Stat(tokPath); err != nil || fi.Mode().Perm() != 0o600 {
  			t.Errorf("%dx%d: token file is not 0600 (stat error %v)", size[0], size[1], err)
  		}
  		for _, s := range append(append(screens, calls...), append(pings, gets...)...) {
  			if strings.Contains(s, oldTok) || strings.Contains(s, newTok) || strings.Contains(s, "SENTINEL") {
  				t.Errorf("%dx%d: a token reached the screen or a seam call:\n%s", size[0], size[1], s)
  			}
  		}
  		if len(calls) != 1 || calls[0] != "kickstart "+modelsetup.AgentLabel+" kill=true" {
  			t.Errorf("%dx%d: launchd calls = %q, want exactly one kickstart -k and no bootout", size[0], size[1], calls)
  		}
  		if !slices.Contains(pingTokens, newTok) || slices.Contains(pingTokens, oldTok) {
  			t.Errorf("%dx%d: the verifying ping did not carry the new token alone (%d pings with a token)", size[0], size[1], len(pingTokens))
  		}
  		if want := "token rotated: fingerprint " + tokenfile.Fingerprint(newTok); !strings.Contains(m.setup.status, want) {
  			t.Errorf("%dx%d: status %q lacks %q", size[0], size[1], m.setup.status, want)
  		}
  	}
  }
  ```

  `acceptNet{recNet{&pings, &gets}, &pingTokens}` keeps `recNet`'s non-nil slice pointers (its `Get` appends to them). The test names `Env.Record`, `Env.Sessions` and `Env.PidAlive`, which the cross-PR contract adds in PR 1: if PR 1 or PR 2 ended up with other names, change only this fixture. The imports of the file: `context`, `crypto/rand`, `os`, `path/filepath`, `slices`, `strconv`, `strings`, `testing`, `time`, and the module's `modelapi`, `modelping`, `modelsetup`, `servestate`, `tokenfile`. `modeleditor` is an admin screen, so linking `servestate` (a test import here, and already in `modelsetup`'s closure) needs no depcheck change.
- [ ] **Step 2: Run and see them fail.**
  `go test ./internal/modeleditor -run 'TestSetupTabRotate|TestSetupTabQuitWaitsForARotation' -count=1`
  Expected: a compile failure (`undefined: promptRotate`, `m.setup.rotate undefined`, `m.setup.rotateText undefined`); after the fake compiles but before the handler exists, `TestSetupTabRotateKeyShowsPlanThenApplies` fails with `T: cmd = false` (the key does nothing).
- [ ] **Step 3: Implement.** Use exactly the names in Produces. The non-obvious decisions:
  - Final-review amendment: `setupRotateBlocked() string` runs `setupWriteBlocked()` first (its text is reused), then the local-mode and platform checks with their existing words, then refuses `!st.state.Agent.Present` with the no-local-agent/`wt-model setup` way out, then checks `st.state.ServedToken.Path != "" && st.state.ServedToken.Exists`. `ServedToken` is filled by `modelsetup.Observe` through the same `serviceTokenPath` precedence as `ObserveService` (managed plist, a hand-written loaded job, the runtime record, then the local default), so a session's `WT_MODEL_TOKEN`, `WT_MODEL_TOKEN_FILE` or stored client copy cannot hide or enable `T` for a different file. A dangling or symlinked served file is left to the engine's refusal.
  - `startRotate()`: if blocked, set `st.status = why` and return nil; else `st.gen++`, `st.phase, st.busy, st.status, st.pending = setupView, true, "planning the token rotation…", true`, `st.planOut = true` (so `c` and `r` say `planning cancelled` and the stale plan is dropped by its generation), capture `plan := m.opts.Setup.RotatePlan` and `gen := st.gen`, return a command producing `setupRotatePlannedMsg{gen, plan, err}`. It does not re-observe: `RotatePlan` observes the service itself.
  - `applySetupRotatePlanned`: drop when `msg.gen != st.gen`; clear `planOut, busy, status, pending`; on `msg.err` set the status exactly as `applySetupPlanned` does (a `*modelsetup.RefusalError` is its own text through `editorkit.Scrub`; any other error is `"no plan: " + Scrub(err) + "; nothing was changed"`); else store `st.rotate, st.rotateText = msg.plan, setupRotateText(msg.plan)` and set `st.phase, st.prompt = setupConfirm, promptRotate`.
  - `setupRotateText(p)`: one line per `p.Advice` entry (`"warning: "` or `"note: "` plus the text), a blank line, then `p.Format()`, all through `editorkit.Scrub`. The question is not part of it (the view draws `p.Question + " [y/N]"` under it).
  - `setupRotateApplyCmd()`: re-check `setupRotateBlocked()` (on a block set `st.phase, st.status = setupView, why`), then like `setupApplyCmd`: `st.phase, st.busy, st.writing, st.status, st.pending = setupApplying, true, true, "rotating the token…", false`, take `apply := m.opts.Setup.RotateApply` and the plan, clear `st.rotate, st.rotateText`, and return a command that collects progress lines in its own slice and returns `setupRotatedMsg`. Final-review amendment: this cached-state check is only UX; the load-bearing check is in `ApplyService`, under the setup lock and shared with the CLI. It re-observes with `SkipSessions`, rebuilds with the original rotate/restart, no-restart and transcript-scan intent plus only an explicit `--reload` (recorded separately from an automatic `RestartReload`), refuses a fresh refusal or changed `TokenFile`, `PlistPath`, `Restart` or `Listen` before any step, and adopts only the fresh plan's `Before` as the wait baseline.
  - Final-review amendment: `setupRotateResult(res, progress)` keeps the success and progress wording above, but failures are three-way: `Changed` says the token file or server may already have changed; `!Changed && Uncertain` says no restart was issued but the durable write may already have replaced the file; only both false says `nothing was changed` (without repeating that clause when `Err` already carries it). All failure forms point at `wt-model token status` where the outcome is uncertain, and the engine's recovery reaches the result screen. `notes` starts with `res.Warnings` and `res.Notes`, then **whenever `res.Changed`** renders `Stale.NoToken` (`no scan was made`), else non-empty `Holding`, else the explicit clean-scan line, plus `Skipped`, `Orphan` and every reminder. The fixed transcript note says a later rotation cannot recover the old-token scan after a completed write (and conditionally so for an uncertain write); only a certain pre-write failure may suggest `wt-model token rotate --scan-transcripts`. All names pass through `editorkit.Scrub`; no token is formatted.
  - `applySetupRotated`: `st.status, notes := setupRotateResult(...)`; `st.result = editorkit.NewResultScreen(res.Recovery, notes, st.status)`; `return m.finishSetupWrite(ok)` where `ok = res.Err == nil && res.Failed == nil`. No settle wait: `ApplyService` already waited for the new server.
  - `updateSetupConfirm`: `esc` resets `st.rotate, st.rotateText` and, for `promptRotate`, sets the status `"token not rotated; nothing was changed"`; in the `switch st.prompt` add `case promptRotate:` with `y` -> `return m, m.setupRotateApplyCmd()`, else `st.phase = setupView`, the same status, reset the plan.
  - `setupPromptView`: `case promptRotate: return editorkit.PlanPromptView(bar, st.rotateText, st.rotate.Question+" [y/N]", m.setupHints(), m.width, m.height, dim)`. In `setupHints` the confirm tier for `promptRotate` is the default `y apply · n/esc cancel` one: add it to the `promptGateway`-style branch list as `[]string{"y rotate · n/esc cancel · ctrl+c quit", "y · n/esc · ctrl+c quit"}`.
  - `editor.go`: `case setupRotatePlannedMsg: m.applySetupRotatePlanned(msg); return m, nil` and `case setupRotatedMsg: return m, m.applySetupRotated(msg)`.
  - `updateSetup`: `case "T": return m, m.startRotate()`.
- [ ] **Step 4: Run and see them pass.**
  `go test ./internal/modeleditor -run 'TestSetupTabRotate|TestSetupTabQuitWaitsForARotation|TestSetupDeps' -count=1` then the whole package `go test ./internal/modeleditor -count=1`.
  Expected: the new tests pass; `TestSetupTabHintsNameOnlyKeysThatAct`, `TestSetupTabGatewayKeyIsBlockedLikeEveryWrite` still pass here because the hint is not added yet (Task 4.3).
- [ ] **Step 5: Commit.**
  `git add wt/internal/modeleditor/setup_tab.go wt/internal/modeleditor/setup_view.go wt/internal/modeleditor/editor.go wt/internal/modeleditor/setup_tab_test.go`
  Message: `feat(wt-model): Setup tab T key rotates the server token (Refs #790)` with a body line and the final line `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

### Task 4.3: hints (T5), drop-order check and docs

**Files:**
- Modify: `wt/internal/modeleditor/setup_view.go:25-100` (`setupHints`)
- Modify: `wt/internal/modeleditor/setup_tab_test.go` (`TestSetupTabHintsNameOnlyKeysThatAct` at `:1122`, `TestSetupTabGatewayKeyIsBlockedLikeEveryWrite` at `:1807`, plus any other test the run names)
- Modify: `wt/docs/wt-model-server.md` (the Setup-tab key list, a bullet continuation: insert after the two lines `Every other plan, and a rotate with that agent not loaded, still refuses to` / `touch it.` (the sentence wraps, so anchor on `touch it.`, about `:768-769`) and before the line starting `One apply runs at a time on a machine`; keep the list's two-space indent). That file's own "a rotate" means a LiteLLM master-key rotation; the new paragraph says "token" every time so the two never blur
- Modify: `wt/CHANGELOG.md` (the first `### Added` under `## Unreleased`, at about `:34` (the file has a later `### Added` for older releases); first bullet of that list)
- Test: `wt/internal/modeleditor/setup_tab_test.go`

**Interfaces:**
- Consumes: `(*model).setupRotateBlocked() string` (Task 4.2).
- Produces: the hint `T rotate token` in the first tier and `T` in the second, absent from the third; `statusDropOrder` (`setup_view.go:322`) is unchanged (no row is added by this PR).

- [ ] **Step 1: Write the failing tests.** In `TestSetupTabHintsNameOnlyKeysThatAct` (`setup_tab_test.go:1122`) change the width of every `setupEditor(..., 120, 24)` in the cases loop and the native check to `140` (the full tier is 133 runes with `T`, so at 120 the hints fall to the bare-key tier and every label assertion fails), and extend the cases. Do not give `remoteState()` a `T` expectation as a "has": it has no token file (`Token` is the zero value), so `T` is correctly absent there and the case belongs in `not`. Concretely, build `noTok := fullState(); noTok.Token.Exists = false` before the cases and use:

  ```go
  {"local", fullState(), []string{"left/right", "a apply", "s/x/R", "down", "T rotate token"}, nil},
  // A remote machine's choice starts on local, whose keys act; it has no token file, so T does not.
  {"remote", remoteState(), []string{"a apply", "down", "s/x/R"}, []string{"T rotate"}},
  {"parse error", parseErrState(), []string{"r re-read"}, []string{"a apply", "s/x/R", "T rotate"}},
  {"no token file", noTok, []string{"a apply"}, []string{"T rotate"}},
  ```
  and in the native check (`native.Resolution.Mode = modelmode.ModeNative`) also assert `!strings.Contains(h, "T rotate")`. Add:

  ```go
  // TestSetupTabRotateHintIsInTheFirstTwoTiersOnly pins the T5 rule for T and
  // the tier rule it shares with g: the key is named, with its label, in the
  // fullest tier, as a bare key in the second, and not at all in the
  // narrowest (a 40-column terminal), and it is never named while it is
  // blocked (busy, no token file).
  func TestSetupTabRotateHintIsInTheFirstTwoTiersOnly(t *testing.T) {
  	m := setupEditor(t, &setupMachine{states: []modelsetup.State{fullState()}}, 140, 24)
  	tiers := m.setupHints()
  	// The tiers are joined with " · ", so the bare key is " T " in the second.
  	if len(tiers) != 3 || !strings.Contains(tiers[0], "T rotate token") || !strings.Contains(tiers[1], " T ") || strings.Contains(tiers[1], "T rotate") || strings.Contains(tiers[2], "T") {
  		t.Fatalf("tiers = %q", tiers)
  	}
  	m.setup.busy = true
  	if h := strings.Join(m.setupHints(), "|"); strings.Contains(h, "T") {
  		t.Errorf("busy hints name T: %q", h)
  	}
  }
  ```
  In `TestSetupTabGatewayKeyIsBlockedLikeEveryWrite` (`:1807`) change the second `setupEditor(t, sm, 120, 30)` (the one after `sm = &setupMachine{states: []modelsetup.State{fullState()}}`, which reads `"g gateway"`) to `140`, since the full tier no longer fits 120; the first (parse error) one can stay. Extend `TestSetupTabFitsTheTerminalInEveryPhase` (`:929`): the `phases` map and the `reached` map are keyed by the same names, so add the same two keys to both, the loop over sizes then covers them:

  ```go
  // in phases:
  "rotate confirm": func(t *testing.T, w, h int) *model {
  	return keys(t, setupEditor(t, &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture()}, w, h), "T")
  },
  "rotate result": func(t *testing.T, w, h int) *model {
  	sm := &setupMachine{states: []modelsetup.State{fullState()}, rotatePlan: rotatePlanFixture(), rotateResult: rotateResultFixture(), rotateProgress: progress}
  	return keys(t, setupEditor(t, sm, w, h), "T", "y")
  },
  // in reached:
  "rotate confirm": func(m *model) bool { return m.setup.phase == setupConfirm && m.setup.prompt == promptRotate },
  "rotate result":  func(m *model) bool { return m.setup.result != nil && strings.Contains(m.setup.status, "token rotated") },
  ```
  (read the loop first: if it also checks a per-phase hint-line expectation, give the two new phases the same one, a last line that is the hints.) The expected result: nothing taller or wider than the terminal at any size, hints on the last line.
- [ ] **Step 2: Run and see them fail.**
  `go test ./internal/modeleditor -run 'TestSetupTabHintsNameOnlyKeysThatAct|TestSetupTabRotateHint|TestSetupTabGatewayKey|TestSetupTabFitsTheTerminal' -count=1`
  Expected: `hints "...c check..." lack "T rotate token"` and `tiers[0]` lacks `T rotate token`.
- [ ] **Step 3: Implement.** In `setupHints`, after `g`, append `hint{"T", "rotate token"}` to `keys` only when `m.setupRotateBlocked() == ""` (so, like `g`, it is in the first two tiers and never in `least`). The same predicate the key reads, per T5. Run the whole package: any other test that fails with a missing full-tier label at width 120 (the tests that read `a apply`, `g gateway` or `t tighten` there) takes `setupEditor(..., 140, ...)`; do not shorten the new label or reorder the others.
  Docs, exact text (indent each line of the paragraph by two spaces to sit inside the list). In `wt/docs/wt-model-server.md`, new paragraph in the Setup-tab key list:
  ```
  `T` rotates the local server's token through the same plan as `wt-model token
  rotate`, keyed to the server's resolved token file rather than a session
  override, and requires local mode, a local LaunchAgent and that file present.
  The apply revalidates the plan under the setup lock before any write or
  restart and refreshes the wait baseline. The result distinguishes a completed
  change, an uncertain durable write and a truly pre-write failure. The
  stale-copy report appears whenever the token write completed, including a
  failed restart or verification, with explicit no-old-token and clean-scan
  outcomes. The tab never shows a token, only the fingerprint. It has no
  `--no-restart` and does not scan agent transcripts; those CLI options must be
  chosen instead of `T`, not in a later scan for the token already replaced.
  Run it from a plain terminal, not from a session that reaches its model
  through this server: the restart cuts that session's next request.
  ```
  In `wt/CHANGELOG.md` under Added, the `T` bullet names the server-file gate, lock-time revalidation, three-way failure wording and the stale-copy report whenever the write completed (Refs #790).
- [ ] **Step 4: Run and see them pass.**
  `go test ./internal/modeleditor -count=1`, then `go vet ./internal/modeleditor` and `make check` (gofmt and the shell checks; both from `wt/`).
- [ ] **Step 5: Commit.**
  `git add wt/internal/modeleditor/setup_view.go wt/internal/modeleditor/setup_tab_test.go wt/docs/wt-model-server.md wt/CHANGELOG.md`
  Message: `docs(wt-model): hint and document the Setup tab T key (Refs #790)` with a body line and the final line `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

### Task 4.4: gate, scratch live check and PR

**Files:**
- No source change (fix-ups go into the task that owns the failing test; a gate fix is its own commit with the same trailer).

**Interfaces:**
- Consumes: the three commits above; `make pre-pr` (root `Makefile`, `bin/pre-pr`).

- [ ] **Step 1: Run the gate in the background.** From the worktree root, with `run_in_background` and no inner `&`:
  `(make pre-pr; echo "GATE_EXIT=$?") > "$TMPDIR/pre-pr-pr4.log" 2>&1`
  It takes about 5 minutes. The notification's exit is the wrapper's, so read the result from the log: `grep GATE_EXIT "$TMPDIR/pre-pr-pr4.log"` must print `GATE_EXIT=0`. A red run names the failed step in the log. If the only red is a timing test in `internal/modelclient` (30 ms or 3 s), rerun idle and run that test alone; never push on red. Fix until green, one commit per fix.
- [ ] **Step 2: Scratch screen check (pty, read-only: `T` then `n`, never `y`).** The agent label is the constant `modelsetup.AgentLabel` (`local.wt-model.serve`, `env.go:33`) and launchd is addressed as `gui/<uid>/<label>`, so a scratch `HOME` does not isolate it: any `y` in a built `wt-model setup` kickstarts the real server, and there is no scratch label to give it (no plan in this series adds one). So this step only looks. Build to a temp dir (`D=$(mktemp -d); go build -o "$D/wt-model" ./cmd/wt-model` from `wt/`; note it as built in `D`, not installed) and run `"$D/wt-model" setup` under a scratch `HOME`, `XDG_CONFIG_HOME`, `WT_REGISTRY` and `WT_LITELLM_CONFIG` (see wt/CLAUDE.md's redirected-environment block) with a stored mode of `local` and a token file under the scratch home, from a pty driver that answers the OSC 11 query (the repo's pty-screens note), at 80x24 and 120x40. The only launchd contact is the read-only `launchctl print` of the real label that `Observe` and `RotatePlan` make. Press `T`: confirm the plan, the advice lines and the `[y/N]` question are on screen, nothing is cut at either size, and the hint line is the last line; press `n`: the status says `token not rotated; nothing was changed` and the token file's bytes and mtime are unchanged (compare `shasum` and `stat` before and after, never print the file). Then `T`, `esc`: same. With a mode of `native` or no token file, `T` says why in the status line and nothing is planned. The real end-to-end rotation (a `y` against the real server) is the owner's, in a plain terminal, per the spec's "Rollout for #790"; what this plan runs of it is the engine test `TestSetupTabRotateOverTheRealEngineNeverShowsTheToken` over fake seams. Never press `y` in this step.
- [ ] **Step 3: Open the PR.** Write the body to `"$TMPDIR/pr4-body.md"` (a file, not inline: the worktree guard refuses commands whose prose quotes git mutations): what the key does, that it reuses PR 1 and PR 2's engine unchanged, the tests by name (`TestSetupTabRotateKeyShowsPlanThenApplies`, `TestSetupTabRotateBlockedSaysWhy`, `TestSetupTabRotateDepsAreCapturedWithTheCommand`, `TestSetupTabRotateOverTheRealEngineNeverShowsTheToken`, `TestSetupTabRotateHintIsInTheFirstTwoTiersOnly`, `TestSetupTabHintsNameOnlyKeysThatAct`), the read-only screen check result (`T` then `n`), and that it is droppable. End it with `Refs #790` (never a closing keyword, and no `close`/`fix`/`resolve` plus `#N` anywhere in the body) and the line `🤖 Generated with [Claude Code](https://claude.com/claude-code)`. Then, with the gate green:
  `git push -u origin feat/token-lifecycle-4-setup-rotate-key` (the current branch of the shared worktree `.worktrees/token-lifecycle`; this task creates no worktree; check the root is on `main` and the remote branch is yours first, never force)
  `gh pr create --base feat/token-lifecycle-3-client --head feat/token-lifecycle-4-setup-rotate-key --title "Setup tab: T rotates the server token" --body-file "$TMPDIR/pr4-body.md"`
  `feat/token-lifecycle-3-client` is the head branch of the PR 3 pull request (confirm with `gh pr view <PR 3 number> --json headRefName`); when PR 3 has merged, use `main` and rebase this branch onto it first. Expected: the PR URL on stdout.
