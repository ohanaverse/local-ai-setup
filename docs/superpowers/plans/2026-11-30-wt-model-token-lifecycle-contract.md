# CROSS-PR CONTRACT: wt-model token lifecycle and restart (Refs #790; never a closing keyword)

Module root `wt/`; all paths below are relative to the worktree root. The four PR branches are `feat/token-lifecycle-1-restart`, `feat/token-lifecycle-2-token-status-rotate`, `feat/token-lifecycle-3-client` and `feat/token-lifecycle-4-setup-rotate-key`, all made in the one shared worktree `.worktrees/token-lifecycle` (no per-PR worktree). Gate per PR: `make pre-pr` in the background, read the exit from the log, push only on green. No new Go package anywhere (depcheck `TestEveryInternalPackageIsClassified` needs no change). Every new test file starts with the repo's what/why comment. Never print a token: only `tokenfile.Fingerprint` output is ever shown; tokens travel as `modelmode.Secret` or as a local `string` that is never formatted.

## 0. Cross-cutting decisions (all four drafters obey)

Names (each is used under exactly this name everywhere):
- Restart engine = "service engine" in `internal/modelsetup`: types `ServiceOp`, `ServiceWant`, `ServiceState`, `ServicePlan`, `ServiceResult`; funcs `ObserveService`, `BuildServicePlan`, `ApplyService`. One plan type serves restart AND rotate (rotate = `OpRotate`).
- Shared endpoint builder = `servestate.Record.Endpoint(token string) (modelping.Endpoint, error)`. Fallback with no record = unexported `serviceEndpoint` in modelsetup.
- Shared non-TTY plan driver = `(*host).runServicePlan` in `cmd/wt-model/serviceplan.go`.
- Approval seam = ONE host seam `confirmChange func(question string) (bool, error)` (real: `h.realConfirmRemove`), used by restart, rotate and copy-to. Not three seams.
- Exit codes (C9) for restart and rotate: 0 done or dry-run; 1 could not start (refusal from BuildServicePlan, no agent, not macOS, bad flag); 2 a change was made (`ServiceResult.Changed`) but the new server did not answer; 3 approval missing or declined (`cli.NoTerminalRefusal(err, "--yes", ...)`, `cli.Declined`). Mapping in `runServicePlan`: `Err==nil` -> 0; `Err!=nil && Changed` -> `exitcode.New(2, err, false)`; `Err!=nil && !Changed` -> `exitcode.New(1, err, false)`.
- stderr lines: `wt-model: note: ...` / `wt-model: warning: ...` (N1/M4). Success line on stdout: `wt-model: restarted: pid N, listening ADDR`.
- Do NOT use `cleanup.OneLine` in `cmd/wt-model` (internal/cleanup is in `sessionBanned`). Use `modelping.Clean` plus a rune cap helper `capRunes(s string, n int) string` local to `cmd/wt-model/tokencopy.go` (n=200).
- `config.WriteFileAtomic` stays untouched (about 30 callers). New `config.WriteFileDurable`; `modelmode.RealFS.WriteAtomic` (the token / plist / config writer) switches to it. No `modelmode.FS` interface change.
- Reload (bootout then bootstrap) is the exception path; the default restart is `kickstart -k`. A single constant `defaultRestartKind = RestartKickstart` in `restart.go` is what flips if the live check disproves kickstart (see spec_corrections).
- Floors: `wtModelCommandFloor` (cmd/wt-model/help_test.go) 34 -> 35 (PR1) -> 38 (PR2: `token`, `token status`, `token rotate`) -> 39 (PR3: `token copy-to`). `sessionRunnableFloor` (cmd/wt-session/error_line_test.go) 31 -> 32 (PR3, `token import`). Drafters confirm by running the walk test.
- Recovery strings in `applyRun.recovery` (apply.go) and `restartNote()` are NOT changed (their tests stay pinned); they remain valid by-hand fallbacks.

## PR1: `wt-model restart`

### New / changed files
- `wt/internal/tokenfile/tokenfile.go` (+ test): add
  `func Parse(path string, perm os.FileMode, raw []byte) (string, error)` (loose -> `*Error{Kind: KindLoose, Detail: "%04o"}`, empty after trim -> `KindEmpty`, else trimmed token). `Load` is refactored to Stat, ReadFile, then `Parse` (behaviour and error text unchanged). Tests: `TestParseMatchesLoad`, `TestParseLooseAndEmpty`.
- `wt/internal/config/config.go` (+ `wt/internal/config/durable_test.go`): `func WriteFileDurable(path string, data []byte, perm os.FileMode) (err error)` = WriteFileAtomic plus `f.Sync()` before Close and an fsync of the parent dir after Rename (EINVAL/ENOTSUP on the dir fsync ignored). Tests: `TestWriteFileDurableWritesContentAndMode`, `TestWriteFileDurableLeavesNoTempFile`.
- `wt/internal/modelmode/env.go`: `RealFS.WriteAtomic` ends in `config.WriteFileDurable` (rest unchanged).
- `wt/internal/servestate/endpoint.go` (new, + `endpoint_test.go`):
  `func DialAddr(listen string) string`, `func DialURL(listen string) string`, `func DialURLTLS(listen string) string`, `func PidAlive(pid int) bool`, `func (r Record) Endpoint(token string) (modelping.Endpoint, error)` (http: `URL: DialURL(r.Listen)`; with `TLSCert`: `URL: DialURLTLS`, `CAFile: r.TLSCert`, `ServerName: tlsfile.DialName(leaf)`, `VerifyAt: r.Started`; leaf error wrapped as today: "the model server's certificate named in its runtime record: ..."). `sessions.go`: the unexported `dialAddr/dialURL/dialURLTLS/pidAlive` are renamed to the exported names and `sessions()` calls `r.Endpoint(tok)`; update `sessions_test.go` call sites (lines ~116, ~305). Tests: `TestRecordEndpointPlain`, `TestRecordEndpointTLS`, `TestRecordEndpointNeverHoldsTheTokenInErrors`. Existing `TestSessions*` stay green.
- `wt/internal/modelsetup/env.go`:
  - `LaunchdJob` gains `Arguments []string` (the loaded `arguments = { ... }` block of `launchctl print`, one string per line); `realLaunchd.Print` parses it (format verified live: lines between `arguments = {` and the closing `}`, tab-indented). No Arguments (parse failure) = unknown = never a reload reason.
  - `Env` gains optional fields (nil means the default named; `DefaultEnv` sets real ones, `newFakeEnv(t).Env()` sets fakes):
    `Record servestate.Store` (zero Store reads nothing);
    `Sessions func(ctx context.Context, r servestate.Record) (map[string]int, error)` (nil -> `servestate.Sessions`);
    `PidAlive func(pid int) bool` (nil -> `servestate.PidAlive`);
    `Shield func() (release func())` (nil -> no-op; real impl in `cmd/wt-model` `setupEnv`).
- `wt/internal/modelsetup/agent.go`: `AgentPlist.Args []string` (the full ProgramArguments), set by `ParseAgentPlist`; `observe.go`: `AgentState.Args []string` copied from it.
- `wt/internal/modelsetup/service.go` (new): the state, plan and result types and `ObserveService`.
- `wt/internal/modelsetup/serviceplan.go` (new): `BuildServicePlan`, `Format`, step kinds.
- `wt/internal/modelsetup/serviceapply.go` (new): `ApplyService`, wait, reload tail, `restart-last.txt`.
- `wt/internal/modelsetup/apply.go`: `Control(ctx, env, ControlRestart)` now = `ObserveService` + `BuildServicePlan(st, ServiceWant{Op: OpRestart})` + `ApplyService`, returning `res.Err` (the refusal error when the plan refuses). `ControlStart/ControlStop` unchanged. `stepLabel` gains the new kinds.
- `wt/cmd/wt-model/restart.go`, `serviceplan.go` (new); `seams.go`, `main.go`, `setup.go`, `gateway.go`, `helpers_test.go`, `help_test.go` edited; `wt/cmd/wt-session/models.go` `pingHint`.

### Exported identifiers (modelsetup), exact
```go
const ServiceLabel = AgentLabel // alias for readability only; do not add another label

type ServiceOp string
const ( OpRestart ServiceOp = "restart"; OpRotate ServiceOp = "rotate" )

type RestartKind string
const (
	RestartNone      RestartKind = ""          // rotate --no-restart only
	RestartKickstart RestartKind = "kickstart" // launchctl kickstart -k, one atomic step
	RestartReload    RestartKind = "reload"    // bootout, poll, bootstrap (the only unloaded window)
	RestartBootstrap RestartKind = "bootstrap" // agent not loaded: a start
)
const defaultRestartKind = RestartKickstart // unexported

// New step kinds / actions beside the existing ones in plan.go
const StepRotateToken StepKind = "rotate-token"
const ActionRotateToken StepAction = "rotate-token"
const ActionWaitNewServer StepAction = "wait-new-server"
// stepLabel: StepRotateToken -> "replace the token file"; StepWait+ActionWaitNewServer -> "wait for the new wt-model"

type ServiceWant struct{ Op ServiceOp; Reload, NoRestart bool }

type SessionsOutcome int
const ( SessionsNoServer SessionsOutcome = iota; SessionsStale; SessionsCounted; SessionsRefused; SessionsUnread )
type SessionsState struct {
	Outcome SessionsOutcome
	Total   int
	Models  map[string]int
	Reason  string // cleaned, only for SessionsUnread
}

type RecordState struct{ Seen bool; Record servestate.Record; Err string; Alive bool }

type TokenFileState struct { // filled by readTokenFile(env Env, path string) TokenFileState (through env.FS only)
	Path        string
	Exists      bool
	Problem     string        // one clean line incl. way out ("" = serve would load it)
	Kind        tokenfile.Kind
	HasKind     bool
	Perm        os.FileMode
	ModTime     time.Time
	Fingerprint string        // "" until PR2 provides tokenfile.Fingerprint; PR1 leaves it ""
	Short       bool
	// PR2 adds: Symlink bool; LinkTarget string; IsDir, Dangling, NotOwned bool
}

type ServiceState struct {
	Platform  Platform
	Agent     AgentState  // existing type; Args and Job.Arguments set
	Record    RecordState
	Token     TokenFileState // the plist's --token-file (agent managed or not); else the record's; else DefaultLocalTokenPath
	Sessions  SessionsState
	InSession bool         // insideServerSession(getenv, listen): WT_MODEL_URL, ANTHROPIC_BASE_URL, OPENAI_BASE_URL, OPENAI_API_BASE naming the server's dial address; warning only
	Home, ConfigHome string
}
type ServiceObserve struct{} // PR 1: empty, reserved; PR 2 Task 2.6 adds SkipSessions bool (no env.Sessions call; read-only commands set it, as do status and PR 3's copy-to token lookup)
func ObserveService(ctx context.Context, env Env, o ServiceObserve) ServiceState

type Advice struct{ Warning bool; Text string } // cmd prints "wt-model: warning|note: "+Text on stderr before the plan

type ServicePlan struct {
	Op        ServiceOp
	Steps     []Step      // modelmode.Step
	Notes     []string    // printed by Format under "left alone and notes:"
	Advice    []Advice
	Question  string      // `<clause>; <verb> anyway?` from the ONE builder serviceQuestion(clause, verb): verb `restart` for OpRestart, `replace the token and restart` for OpRotate; no [y/N] suffix (names live client sessions and that in-flight requests are cut)
	Restart   RestartKind
	reload    bool       // PR4 final review: explicit --reload only; an automatic RestartReload leaves it false
	TokenFile string
	Listen    string
	PlistPath string
	Before    struct{ PID int; Started time.Time } // record when planned
	LockPath  string      // SetupLockPath(configHome)
	LastPath  string      // RestartLastPath(configHome)
}
func BuildServicePlan(st ServiceState, want ServiceWant) (ServicePlan, error) // error is *RefusalError (reason(fact, wayOut))
func (p ServicePlan) Format() string // "restart wt-model in N step(s):" / "rotate the wt-model token in N step(s):"; ASCII, deterministic, same notes block shape as modelmode.Plan.Format
func RestartLastPath(configHome string) string // <configHome>/wt-model/restart-last.txt (0600, no secrets)
func ServeCommand(listen, tokenFile string) string // "wt-model serve --listen ADDR --token-file PATH"

type ServiceResult struct {
	Done        []Step
	Failed      *Step
	Err         error
	Warnings, Notes []string
	Recovery    string
	Changed     bool   // true once the token write completed or a launchd change was issued
	// PR4 final review adds: Uncertain bool // failed durable write may already have replaced the file; Changed stays false
	PID         int    // new server pid
	Listen      string
	Started     time.Time
	// PR2 adds: NewFingerprint string; Stale StaleReport
}
func ApplyService(ctx context.Context, env Env, p ServicePlan, progress func(string)) ServiceResult

var ( RestartTimeout = 120 * time.Second; RestartPoll = 500 * time.Millisecond
      BootstrapRetryWindow = 45 * time.Second; BootstrapRetryEvery = time.Second ) // tests shrink them like ReadyTimeout
```
Plan rules (BuildServicePlan, op restart):
1. Not darwin / no launchctl: refuse; if `Record.Seen && Alive` the reason carries `ServeCommand(record.Listen, record.TokenFile)`; else points at `wt-model setup`.
2. No plist: same refusal. Plist unreadable (`Agent.Err`): refuse.
3. `Record.Seen && Alive && (Clean(Record.TokenFile) != Clean(Agent.TokenFile) || Record.Listen != Agent.Listen)`: refuse naming both.
4. `Token.Problem != ""`: refuse with its way out (`chmod 600 PATH` for loose) BEFORE any step.
5. Kind: not loaded -> `RestartBootstrap`; managed, loaded, `len(Job.Arguments)>0 && !equal(Job.Arguments, Agent.Args)` or `want.Reload` -> `RestartReload`; hand-written plist (not Managed), loaded -> `RestartKickstart` plus a note that the plist is not re-read, and `want.Reload` on a hand-written plist is a refusal; else `defaultRestartKind`.
6. Steps: Kickstart: `[StepKickstart(Detail), StepWait(ActionWaitNewServer)]`; Reload: `[StepBootout, StepBootstrap(Path plist), StepWait]` plus Advice warning "run this from a plain terminal"; Bootstrap: `[StepBootstrap, StepWait]`.
7. Advice: `Sessions.Outcome==SessionsRefused` -> note `the running server refuses the token in TOKEN_FILE — it was started before the file changed; restarting makes it read the new one`; `SessionsUnread` -> question uses the "possibly in use" wording of `wt-model stop`; `InSession` -> warning `this command is running inside a session that uses this server; its model requests fail until the server answers again — run it from a plain terminal` (never a refusal).
ApplyService: takes `env.FS.WithLock(p.LockPath, ...)`; PR4 final review revalidates the confirmed plan under that lock with `ObserveService(SkipSessions)` and the original op/no-restart/scan intent plus only explicit --reload (an automatic RestartReload is rechecked, not forced), refusing a fresh refusal or changed TokenFile/PlistPath/Restart/Listen before any step and adopting the fresh Before wait baseline; Kickstart step `env.Launchd.Kickstart(ctx, AgentLabel, true)` and NO bootout; Reload path calls `release := env.Shield()` before the bootout (reusing the existing unexported `bootout`), runs the bootstrap under `context.WithoutCancel(ctx)` with retries (`BootstrapRetryEvery` for `BootstrapRetryWindow`), calls `release()` after the bootstrap is accepted or recovery was written, and always writes `p.LastPath` (final state + by-hand `launchctl` recovery, 0600, no secrets). Wait step: poll `env.Record.Read()` until `rec.PID != Before.PID || rec.Started.After(Before.Started)`, `env.PidAlive(rec.PID)`, then ping with the token file's CURRENT content via `rec.Endpoint(tok)` and `env.Net.Ping`, classify with `modelping.Classify`: unauthorized, TLS trust failure and no answer are three different error texts. Timeout while the old pid is alive: text says the old process is still shutting down, nothing was lost, wait then `wt-model token status`; new process exited at once: last line of `<home>/.wt-model.err.log`, cleaned.

### cmd/wt-model (PR1)
- `seams.go`: add `confirmChange func(question string) (bool, error)` and `serviceEnv func() modelsetup.Env`; `newHost`: `confirmChange = h.realConfirmRemove`, `serviceEnv = h.setupEnv`. `testHost()` (helpers_test.go): `confirmChange` returns `false, errors.New("confirmChange not stubbed in this test")`; `serviceEnv` = `h.setupEnv` (already fails closed under tests).
- `setup.go` `setupEnv`: also sets `env.Shield` (real: `signal.Notify` on a drained channel for SIGINT, SIGTERM, SIGHUP, SIGPIPE, release = `signal.Stop`) and `env.Record = servestate.Default()` only when unset (the command overrides it).
- `serviceplan.go`: 
  ```go
  type serviceRun struct { Want modelsetup.ServiceWant; DryRun, Yes bool; Success func(out io.Writer, r modelsetup.ServiceResult) }
  func (h *host) runServicePlan(cmd *cobra.Command, rec servestate.Store, run serviceRun) error
  ```
  Flow: env := h.serviceEnv(); env.Record = rec; `ObserveService`; `BuildServicePlan` (refusal -> exit 1); print Advice (stderr), `plan.Format()` (stdout); `DryRun` -> return nil; unless `Yes`: `h.confirmChange(plan.Question)` with `cli.NoTerminalRefusal(err, "--yes", "nothing was changed")` and `cli.Declined("nothing was changed")`; `ApplyService` with progress lines on stderr via a writer that swallows write errors; map exit codes as above; `Success` prints the result.
- `restart.go`: `func restartCmd(h *host, rec servestate.Store) *cobra.Command`; `Use: "restart"`, flags `--dry-run`, `--yes`, `--reload` (kebab-case), `Long` with the exit table, `Example` with `--dry-run` first then `--yes`. Registered in `main.go` `rootCmdOver` beside `stopCmd`.
- `gateway.go` `restartHint()` now returns `restart wt-model serve for it to take effect: run 'wt-model restart'` (only after the live check passes; see spec_corrections); the Long strings "A kickstart does not do it" updated. `internal/modeleditor/setup_tab.go` `gatewayRestartText` -> "serve must be restarted: press R (or run wt-model restart)". `cmd/wt-session/models.go` `pingHint`: `local mode: start it with wt-model setup or run wt-model restart`.

### Tests PR1 (names)
modelsetup: `TestBuildServicePlanRestartKickstartWhenLoadedAndArgsMatch`, `...ReloadWhenPlistArgsDiffer`, `...BootstrapWhenNotLoaded`, `...HandWrittenPlistKickstartOnlyWithNote`, `...RefusesRecordPlistDisagreement`, `...RefusesLooseOrMissingTokenFileBeforeAnyStep`, `...RefusesWithoutPlist` (serve command named from the record), `TestServicePlanFormatMatchesTheGoldens` (+ `TestServicePlanFormatIsDeterministic`, goldens `testdata/service_restart_kickstart.golden`, `service_restart_reload.golden`, `service_restart_bootstrap.golden`, UPDATE_GOLDEN=1), `TestApplyServiceKickstartIssuesOneKickstartAndNoBootout`, `TestApplyServiceReloadFinishesWhenContextCancelled`, `...WhenShieldedStdoutClosed`, `...RetriesBootstrapThenWritesRestartLast`, `TestApplyServiceWaitNamesOldProcessStillShuttingDown`, `TestApplyServiceWaitClassifiesUnauthorizedTLSAndDown`, `TestServiceSessionsReadBeforeAnyChange`, `TestServiceNeverPrintsTheToken` (sentinel), `TestControlRestartUsesTheServiceEngine` (replaces the kickstart pin in `TestControlStartStopRestart` ~apply_test.go:416). cmd/wt-model: `TestRestartDryRunChangesNothing`, `TestRestartYesSkipsTheQuestion`, `TestRestartNoTerminalIsExit3`, `TestRestartDeclinedIsExit3`, `TestRestartExit2WhenNewServerNeverAnswers`, `TestRestartWarnsInsideASession`. Amend: `TestGatewayRestartHintIsBootoutAndBootstrap` (gateway_test.go:151) -> `TestGatewayRestartHintNamesWtModelRestart`; `TestUnreachableLocalServerNamesTheFix` (cmd/wt-session/models_test.go ~743); help_test floor.

### Docs PR1
`wt/docs/wt-model-server.md` (Renewal and rotation restart step; Setup plans ~756-762; Commands table adds `restart`), `wt/docs/wt-model.md` (:753, :960-964; R no longer "a kickstart" alone), `wt/docs/wt-session.md:120`, `docs/guides/04`, `08` section 4, `14` (:264/:269), `02`, `docs/tools/ocr.md` :227-230, `wt/cmd/wt-model/CLAUDE.md`, `wt/README.md`, root `CLAUDE.md` Architecture host-command list, new `wt/docs/wt-restart.md` (reference page, exit table) or a section in wt-model.md (drafter chooses one, links from the Commands table).

## PR2: `token status`, `token rotate`, Fingerprint, scan, Setup row

New/changed:
- `wt/internal/tokenfile/tokenfile.go`: `const FingerprintDomain = "wt-model-token-fp-v1\x00"`, `const MinLength = 32`, `func Fingerprint(token string) string` (first 8 lowercase hex of SHA-256 over `FingerprintDomain+token`), `func Short(token string) bool` (`len(token) < MinLength`). Tests `TestFingerprintIsDomainSeparated`, `TestFingerprintIs8Hex`, `TestShort`.
- `modelsetup.FS` gains `Readlink(path string) (string, error)` (realFS: `os.Readlink`; fakeFS: `links map[string]string`). `TokenFileState` gains `Symlink bool; LinkTarget string; IsDir, Dangling, NotOwned bool` (owner via `info.Sys().(*syscall.Stat_t).Uid == env.Host.UID()`; unknown (fake) = owned); `readTokenFile` fills `Fingerprint`/`Short`.
- `modelsetup/tokenrotate.go` (new): rotate branch of `BuildServicePlan` (`OpRotate`). Refusals before any write: no managed/kickstartable agent without `NoRestart` (way out `wt-model setup` or `--no-restart`), record vs plist disagreement, symlink (names `LinkTarget`), directory, dangling link, not owned, token file problem other than loose/missing. Target resolution: managed plist `--token-file`, else record's, else `modelmode.DefaultLocalTokenPath(configHome)` (plan says it creates). Loose-mode file is tightened by the write (note, not refusal). Steps: `[StepRotateToken(Path)]` + restart steps from PR1 (none with `NoRestart`; a note says the server still holds the old token and names `wt-model restart`; `ServeCommand` printed). Plan holds no secret. `ApplyService` handles `StepRotateToken`: reads the OLD token into a local string, generates via new `newToken(env Env) (string, error)` (shared with `applyToken`; 32 bytes `env.Host.RandRead`, base64+"\n"), `env.FS.WriteAtomic(path, ..., 0o600)`, sets `Changed=true`, NO backup; after the wait pings with the new token, sets `ServiceResult.NewFingerprint`, then runs the stale scan with the old token.
- `modelsetup/stalecopies.go` (new): 
  ```go
  type ScanStatus int  // ScanRead, ScanAbsent, ScanSkipped, ScanFailed
  type ScanFS interface {
  	ReadCapped(path string, max int64) (data []byte, st ScanStatus, err error) // lstat, O_NONBLOCK, regular files only, refuses FIFO/device/symlink-to-those
  	Walk(root string, visit func(path string) error) error
  }
  const ScanMaxFileBytes = 4 << 20
  const ScanMaxTranscriptFiles = 2000
  var ScanTranscriptBudget = 20 * time.Second
  type ScanOptions struct{ Transcripts bool }
  type StaleReport struct { Holding, Skipped, Reminders []string; Orphan string } // names only; Orphan = ~/.config/agent-wt/model-server.token when present
  func ScanStale(ctx context.Context, env Env, st ServiceState, token string, o ScanOptions) StaleReport
  ```
  `Env.Scan ScanFS` (nil -> refusing). Fixed list: `[model-server]` token_file when a different path; `modelmode.RemoteTokenPath(configHome)`; `<home>/.pi/agent/models.json` (re-derived; `agents.piModelsPath` is unreachable); `<configHome>/agent-wt/slot-profiles.toml` (a test compares with `profiles.SlotPath()`); `<configHome>/agent-wt/config.toml`; with `Transcripts`: `~/.claude/projects`, `~/.pi/agent/sessions`; shell profiles OFF in v1. Raw byte match; names only, never a line. Reminders always: running agent sessions hold the old token (relaunch); remote clients (`wt-model token copy-to HOST`, PR3 delivers it; PR2 wording says "copy it with `wt token import` on the client" and PR3 amends).
- `modelsetup/tokenstatus.go` (new): 
  ```go
  type HoldsState int // HoldsYes, HoldsNo, HoldsUnreachable
  type CopyState string // "same" | "differs" | "absent"
  type TokenStatus struct { File TokenFileState; Record RecordState; Holds HoldsState; HoldsReason string; Copies []struct{Path string; State CopyState}; Holders []string; Orphan string }
  type TokenStatusWant struct{ ScanTranscripts bool }
  func ObserveTokenStatus(ctx context.Context, env Env, w TokenStatusWant) TokenStatus
  func (s TokenStatus) Format() string // the spec block; fingerprint line warns when Short
  ```
  Holds: ping with the file's token via `Record.Endpoint`; none -> yes; unauthorized -> `no — started before the file changed; run 'wt-model restart'` when `File.ModTime.After(Record.Started)` else `no — the server holds a different token; run 'wt-model restart'`; else unreachable with cleaned reason. Exit 0 when printed, 1 when no readable token file / unreadable config.
- Setup tab: `modelsetup.State` gains `TokenCheck TokenCheck{Checked bool; Fingerprint string; Holds HoldsState}` filled in `Observe` (local mode) from the existing `st.Server` ping and a re-read of `st.Token.Path`; `modeleditor/setup_view.go` `setupStatusLines` adds an unlabelled line right after the `modeview.TokenLine` (`ok (3fa91c07); server holds it` / `...; restart needed (press R)` only when `setupControlBlocked()==""`); it continues the `token` group, so it drops with it and `statusDropOrder` is UNCHANGED by every PR (the plan's Task 2.8 Interfaces block and Task 4.3 are authoritative). `modeview.TokenLine` is NOT changed (shared with the session Mode tab).
- `cmd/wt-model/token.go` (new): `func tokenCmd(h *host, rec servestate.Store) *cobra.Command` with `status` (`--scan-transcripts`) and `rotate` (`--dry-run --yes --no-restart --scan-transcripts`), registered in `main.go`. `rotate` uses `runServicePlan` with `Want{Op: OpRotate, NoRestart: ...}` and a `Success` that prints `wt-model: token rotated: fingerprint XXXXXXXX` plus the stale report. Floor 38.
- Docs PR2: `wt/docs/wt-model-server.md` "The token file" (rotation bullet ~161-163; recipe stays as by-hand fallback described as what rotate does), `docs/guides/13` section 1 (:42 sentence), `wt/docs/wt-session.md` layout, `docs/guides/00-config-map.md` rows (:23, :26), `wt/docs/wt-model.md`, `wt/cmd/wt-model/CLAUDE.md`, `wt/CHANGELOG.md` Added, `modelserver/auth.go` `tokenCreateCmd` text stays (decision: leave; tests `auth_test.go:56`, `server_test.go:341` pinned).
- Tests PR2: `TestFingerprint*`; `TestBuildServicePlanRotate*` (OrdersWriteBeforeRestart, RefusesSymlink/Dir/Dangling/NotOwned/NoAgent/RecordDisagrees, LooseIsTightened, NoRestartPrintsServeCommand, CreatesWhenMissing) with goldens `service_rotate.golden`, `service_rotate_no_restart.golden`; `TestApplyServiceRotateReadsSessionsFirst`, `...RefusalLeavesOldFileByteForByte`, `...WritesNoBackup`, `TestRotateNeverPrintsTheToken` (sentinel across plan, Format, progress, result, call records), `TestScanStale*` (FIFO, symlink, oversize, names only), `TestTokenStatus*`, setup tab `TestSetupTabTokenRowSaysRestartNeeded`, T5 hint test adjusted; cmd/wt-model `TestTokenRotate*`, `TestTokenStatus*`.

## PR3: client side

- `wt/internal/modelping`: `type TokenSource string`; consts `TokenSourceConfig = "config"`, `TokenSourceEnvFile = "env-file"`, `TokenSourceEnvLiteral = "env"`; `Endpoint` gains `TokenFile string` and `TokenSource TokenSource`; `UnauthorizedError{Addr string; TokenFile string; Source TokenSource}`. `CheckPing(addr string, r *Response)` signature UNCHANGED; `Ping` and `GetJSON` (which hold the Endpoint) copy `ep.TokenFile/TokenSource` onto the returned `*UnauthorizedError`; `modelclient.statusErr` fills from `c.ep`. Text, with Source empty: the old text byte-for-byte (host callers and existing exact tests unchanged). Source set:
  - config: `model server at %s refused the token (missing or wrong bearer token) from %s (config token_file) — if the server's token was rotated, get the new one: on the server host run `+"`wt-model token copy-to THIS-HOST`"+`, or here `+"`wt token import`"+`; if not, check token_file under [model-server] in config.toml and that the server was started with the same token`
  - env file: `... from %s (WT_MODEL_TOKEN_FILE) — ...; if not, check the file WT_MODEL_TOKEN_FILE names and that the server was started with the same token`
  - literal: `... refused the token (missing or wrong bearer token) from WT_MODEL_TOKEN — unset it to use the token file under [model-server], or set it to the server's current token`
  All fields passed through `Clean`. Keep substring `token_file under [model-server]` in the config wording (launch_remote_test.go:446). `modelclient.ResolveEndpoint` sets the two fields (precedence unchanged: `WT_MODEL_TOKEN_FILE` > config `token_file` when `WT_MODEL_TOKEN` empty > literal). `modelmode.Observe`'s own endpoint sets them where the path is known. `classify_test.go:40,44` positional literals become keyed. `httpToTLSHint` ends `; rotate the token on the host (wt-model token rotate)` (classify.go:163, test :207, `wt-session.md:186`). Heartbeat note (session.go:199) keeps "client session" and "rotated" and gains `wt token import`.
- `wt/internal/modelmode/tokenimport.go` (new, session leaf, shared by both binaries): `const ImportHandshakeLine = "wt-token-import v1 ready"`, `const ImportMaxBytes = 4096`, `type ImportInputError struct{ Rule string }` (text names the rule, never a byte), `func ReadImportToken(r io.Reader) (Secret, error)` (exactly one newline-terminated line; EOF without newline = truncation; at most 4 KiB read; printable ASCII 0x21-0x7e, no spaces).
- `wt/cmd/wt-session/token.go` (new): `func tokenCmd(a *app) *cobra.Command` (group, only `import` live) and `tokenImportCmd(a *app)`; `wt token import [--url URL] [--from-file PATH] [--no-check] [--handshake]` (`--from-file -` = stdin). Order: `--handshake` prints `modelmode.ImportHandshakeLine` first; bare TTY stdin without `--from-file` refused (`stdinTTY()`); `ReadImportToken`; refuse a local mode, stored or via `WT_MODEL_MODE=local`, and nothing else (way out: `wt-model token rotate`; the plan's Task 3.3 step 3 is the one place that states this rule); URL = `--url` else stored else refuse `no model server url is stored here; pass --url` before any write; `modelmode.Observe` with `CheckURL` set unless `--no-check` (NEVER set `SaveUnchecked`: it would also save a refused token); `Desired{Mode: ModeRemote, URL, PastedToken}`; `BuildPlanWith` + `Apply`; `wt: note:` when `WT_MODEL_TOKEN`/`WT_MODEL_TOKEN_FILE` is set; short-token warning via `tokenfile.Short`; idempotent. Exit 0 imported or unchanged, 1 refused or failed. Registered in `main.go` (cmd.AddCommand list ~655) BEFORE `addMovedStubs`. `moved.go` `movedCommands` gains `{"token rotate","token rotate"}`, `{"token status","token status"}`, `{"token copy-to","token copy-to"}`; `moved_test.go` `wantMoved` updated. Floor 32.
- `wt/cmd/wt-model/tokencopy.go` (new): `wt-model token copy-to [--url URL] [--remote-wt PATH] [--dry-run] [--yes] HOST` added to `tokenCmd`. Seams on `seams` (fail-closed in `testHost`, refuse under `testing.Testing()` in the real impls):
  ```go
  type sshSession interface { Stdin() io.WriteCloser; Stdout() io.Reader; Kill(); Wait() error }
  sshStart     func(ctx context.Context, argv []string) (sshSession, error)          // argv[0]=="ssh"; streams stdout
  sshResolve   func(ctx context.Context, host string) (sshTarget, error)               // ssh -G
  sshKnownHost func(ctx context.Context, host string) (known bool, err error)          // ssh-keygen -F
  sshHandshakeTimeout time.Duration                                                     // real 60s
  type sshTarget struct{ HostName, User, Port string }
  ```
  Allowlist `^(?:[A-Za-z0-9._-]+@)?(?:[A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])$`, no leading `-`; fixed argv `ssh -T -o RequestTTY=no -o RemoteCommand=none -o ClearAllForwardings=yes -o PermitLocalCommand=no -- HOST REMOTECMD` with `REMOTECMD = "<remote-wt|wt> token import --handshake[ --url URL]"` (`--remote-wt` chars `[A-Za-z0-9._/~-]`, URL chars `[A-Za-z0-9:/._\[\]-]`). Unknown host: needs a terminal (`h.openTTY` opens) for ssh's own prompt, `--yes` never overrides, else exit 1. Token read from the server's token file (`tokenfile.Load` of the plist/record file), written to ssh stdin ONLY after a stdout line equal to `ImportHandshakeLine` (lines before it, e.g. banners, are skipped within the timeout); no match/timeout/EOF -> Kill, nothing sent, exit 2 with the cleaned text of what was seen. Remote output relayed through `redactRemote(s, token string) string` (token -> `[redacted]`, then `modelping.Clean`, `capRunes(s, 200)`, at most 4 lines). Loopback-only listen: warning before sending. Plan prints destination, `sshTarget`, remote program, fingerprint, url; `confirmChange` unless `--yes`. Exit 0/1/2/3 as in the spec. Floor 39. No import of `internal/modelclient` or `internal/cleanup`.
- Tests: `TestUnauthorizedErrorWordsTheSource` (3 sources + empty fallback), `TestResolveEndpointReportsTheTokenSource`, edit `modelping/errors_test.go:30-31`, `modelclient/client_test.go:208-224`, `classify_test.go:207`, `launch_remote_test.go:446` (still passes), `session_test.go:292`; `TestReadImportToken*` (truncated, over-long, non-ASCII, space; no input byte in the error); `TestTokenImport*` (refused check leaves file untouched, unreachable refuses without `--no-check`, `--no-check` saves and says unverified, local mode refused, TTY refused, idempotent, env note, no url refused before write, handshake line first); `TestMovedCommandsPointAtWtModel`; copy-to: `TestCopyToWritesTokenOnlyAfterReadyLine`, `...SendsNothingWhenRemoteNeverPrintsIt/PrintsSomethingElse/EchoesStdin`, `...UnknownHostWithYesRefused`, `...HostAllowlist`, `...FixedOptionList`, `...RedactsRemoteOutput`, `...NeverPutsTheTokenInArgvOrEnv`; sentinel `TestTokenSentinelNeverLeaksAcrossAllTokenCommands`.
- Docs PR3: `wt/CHANGELOG.md` (`Changed`, **Breaking:** 401 wording and TLS hint; `Added`), style-guide W3 row, `wt/docs/wt-session.md:186`, `wt/docs/wt-model-server.md`, `docs/guides/13` (copy step :71, curl at :140 -> `wt-model token status` or stdin header), `docs/tools/ocr.md` 401 section pointer, `wt/cmd/wt-session/CLAUDE.md` if it lists commands, `docs/guides/00-config-map.md`.

## PR4 (optional): Setup tab rotate key `T`
- `SetupDeps` gains `RotatePlan func(ctx context.Context) (modelsetup.ServicePlan, error)` and `RotateApply func(ctx context.Context, p modelsetup.ServicePlan, progress func(string)) modelsetup.ServiceResult`; `SetupDepsFromEnv` fills them (`ObserveService` + `BuildServicePlan(OpRotate)`; `ApplyService`) and `withDefaults` defaults them.
- `setup_tab.go`: `case "T"` -> `m.startRotate()`, blocked by `setupRotateBlocked()` (the setup write/mode/platform checks, a local LaunchAgent, and `State.ServedToken` — the same served-path precedence as `ObserveService`, never the session token choice); shows `plan.Format()` and `plan.Question` in the existing confirm phase; hints (three tiers, first two only like `g`) name `T rotate token` only when `setupRotateBlocked()==""`; `statusDropOrder` unchanged. Results use `ServiceResult.Uncertain` for a possible post-rename write failure and show `Stale` whenever Changed, including a later failure. Tests: `TestSetupTabRotateKeyShowsPlanThenApplies`, `TestSetupTabRotateBlockedSaysWhy`, `TestSetupTabRotateKeyFollowsTheServedToken`, `TestSetupTabRotateFailureNamesWhatChanged`, `TestSetupTabRotateStaleReportAfterAnyTokenWrite`, T5 `TestSetupTabHintsNameOnlyKeysThatAct` extended, never-shows-a-secret test extended.

## Dependency map (Produces consumed)
PR1 T(tokenfile.Parse) -> readTokenFile; T(WriteFileDurable) -> RotateToken write (PR2) and import write (PR3); T(servestate.Record.Endpoint, PidAlive) -> ObserveService/ApplyService wait, PR2 status, PR3 none; T(Env fields, LaunchdJob.Arguments) -> ObserveService; ObserveService/BuildServicePlan/ApplyService -> Control, runServicePlan, PR2 rotate, PR4; runServicePlan + confirmChange -> restart, rotate, copy-to; PR2 tokenfile.Fingerprint/Short -> status, rotate, copy-to plan, import warning; PR2 FS.Readlink + stale scan -> PR3 reminder text; PR3 modelmode.ImportHandshakeLine/ReadImportToken -> wt token import and copy-to.


## Spec corrections
- Spec says R and Control(ControlRestart) 'call this same engine' as if R were a plan; in the code R is one keystroke calling deps.Control(ControlRestart), a bare Launchd.Kickstart. Resolution: keep R's one-keystroke UX and its G2 gate; Control(ControlRestart) is re-implemented as ObserveService + BuildServicePlan(OpRestart) + ApplyService with no question, so SetupDeps and the existing dep-call-sequence tests stay.
- Spec says wt-model alias set|rm is the approval template; alias.go uses modeladmin and no plan engine. Template is stop.go (confirmStop, cli.NoTerminalRefusal(err, "--yes", ...), cli.Declined). No non-TTY plan driver exists; runServicePlan is new, with one new seam confirmChange.
- Spec's 'compare plist arguments with the arguments launchd has loaded' has no support: LaunchdJob is {Loaded, Running, PID}. Resolution: add LaunchdJob.Arguments (parsed from the arguments block of launchctl print, format verified live) and AgentPlist.Args/AgentState.Args; an empty Arguments means unknown and never forces a reload.
- modelsetup.ServeState originally kept {Seen, PID, TLS}; PR4 final review adds TokenFile so Observe can resolve State.ServedToken by the service engine's precedence. The three endpoint builders still disagree. Resolution for that issue: the service engine reads servestate.Store directly (Env.Record) and one builder, servestate.Record.Endpoint, replaces the inline one in Sessions; waitReady and the Setup flow are not refactored (only the new engine uses it, fallback serviceEndpoint when no record).
- Spec says tokenfile gains only Fingerprint; the engine must validate a token file through the Env.FS seam (tests cannot use os.Stat), so tokenfile also gains Parse(path, perm, raw) and Load is refactored onto it (PR1).
- Spec calls for 'the same fsync-then-rename write' for rotate and import, but config.WriteFileAtomic (about 30 callers) has no fsync. Resolution: new config.WriteFileDurable, used by modelmode.RealFS.WriteAtomic; WriteFileAtomic is unchanged. RealFS.WriteAtomic writes THROUGH symlinks, so the spec's symlink refusal for rotate is a plan-side check (new FS.Readlink plus Lstat), not a writer property.
- Spec says token status/rotate use cleanup.OneLine for relayed text; internal/cleanup is in depcheck sessionBanned for cmd/wt-model. Resolution: modelping.Clean plus a local capRunes(200).
- Spec assumes the live check precedes any doc that says kickstart re-reads the token and config.toml, but the repo documents the opposite for [gateway] (#693, restartHint, gatewayRestartText, TestGatewayRestartHintIsBootoutAndBootstrap). Resolution: T1.0 live check gates T1.10/T1.11; if kickstart -k does not re-read, flip the single constant defaultRestartKind to RestartReload and keep all wording about reload; only the doc sentences change.
- Spec says import is a thin front for the Mode tab's remote plan with --no-check for an unreachable server. planRemote refuses ANY failed check unless Desired.SaveUnchecked, and SaveUnchecked would also save a refused token. Resolution: --no-check omits ObserveOptions.CheckURL (server reads as not checked) and SaveUnchecked is never set. The local-mode refusal is new code in the command (planRemote never refuses a stored local mode). planRemote rewrites token_file to RemoteTokenPath; documented, not changed.
- Spec says UnauthorizedError grows file and source via Endpoint. CheckPing(addr string, r *Response) has no Endpoint and has callers/tests passing 'h:1'. Resolution: CheckPing unchanged; Ping and GetJSON (which hold ep) and modelclient.statusErr fill the new optional fields; Source empty keeps the old text byte-for-byte so host-side callers and existing exact tests stay valid, and the exact-string tests gain new cases. classify_test.go positional literals become keyed.
- Spec cites an ssh seam as if one existed; cmd/wt-model has only ollamaCLI (buffered, no stdin). Resolution: three new host seams (sshStart streaming, sshResolve, sshKnownHost) plus sshHandshakeTimeout, fail-closed in testHost and refusing under testing.Testing().
- Spec says a depcheck test must assert cmd/wt-session links no admin package; it already exists (TestSessionBinaryStaysOffTheAdminPackages, empty allow-list), and tokenfile/modelping/modelmode are session-safe. No depcheck change; no new package.
- Spec's pi models.json scan: agents.piModelsPath is unexported and internal/agents is banned from cmd/wt-model and its closure. Resolution: the scan re-derives <home>/.pi/agent/models.json and the slot-profiles path from the config home (a test compares it with profiles.SlotPath()); the Setup tab token row is added as a new unlabelled status line (no new `statusDropOrder` key), not by changing modeview.TokenLine, which the session Mode tab shares.
- Spec says token status is exact because the ping uses the file's token; modelmode.TokenState holds no fingerprint. Resolution: the Setup tab reads State.TokenCheck from modelsetup.Observe (existing ping result plus one re-read of the token path); status uses its own ObserveTokenStatus.
- Spec says 'kickstart -k is one atomic step'; recovery strings in applyRun.recovery and restartNote still say kickstart/bootout by hand and are pinned by many tests. Resolution: left unchanged (valid by-hand fallbacks); only user-facing hints (restartHint, gatewayRestartText, pingHint, http-to-TLS hint) move to wt-model restart / wt-model token rotate.
- help_test.go enforces wtModelCommandFloor and cmd/wt-session enforces sessionRunnableFloor; both are raised in the PR that adds commands (35, 38, 39 and 32), and moved stubs for wt token rotate|status|copy-to need the live token group registered with import before addMovedStubs runs (it panics if a stub name equals a live subcommand).

## Task outline
- PR1: T1.0 Live check on a scratch launchd label (not the real agent): token A/B read-once, plain kickstart -k re-reads token file and config.toml, reload has no I/O error, closed stdout, 0644 and empty file crash-loop. Evidence goes in the PR body; docs tasks and defaultRestartKind depend on the result []
- PR1: T1.1 tokenfile.Parse and Load refactor [wt/internal/tokenfile/tokenfile.go, wt/internal/tokenfile/tokenfile_test.go]
- PR1: T1.2 config.WriteFileDurable and RealFS.WriteAtomic uses it [wt/internal/config/config.go, wt/internal/config/durable_test.go, wt/internal/modelmode/env.go]
- PR1: T1.3 servestate exported Dial*/PidAlive and Record.Endpoint; Sessions uses it [wt/internal/servestate/endpoint.go, wt/internal/servestate/endpoint_test.go, wt/internal/servestate/sessions.go, wt/internal/servestate/sessions_test.go]
- PR1: T1.4 modelsetup seams: LaunchdJob.Arguments + real Print parse, AgentPlist.Args/AgentState.Args, Env.Record/Sessions/PidAlive/Shield, fakeEnv support [wt/internal/modelsetup/env.go, wt/internal/modelsetup/agent.go, wt/internal/modelsetup/observe.go, wt/internal/modelsetup/fakes_test.go, wt/internal/modelsetup/env_test.go, wt/internal/modelsetup/agent_test.go]
- PR1: T1.5 ServiceState types, readTokenFile, ObserveService (record, sessions outcome, in-session detection) [wt/internal/modelsetup/service.go, wt/internal/modelsetup/service_test.go]
- PR1: T1.6 BuildServicePlan (OpRestart), ServicePlan.Format, step kinds and labels, goldens [wt/internal/modelsetup/serviceplan.go, wt/internal/modelsetup/plan.go, wt/internal/modelsetup/apply.go, wt/internal/modelsetup/serviceplan_test.go, wt/internal/modelsetup/testdata/service_restart_kickstart.golden, wt/internal/modelsetup/testdata/service_restart_reload.golden, wt/internal/modelsetup/testdata/service_restart_bootstrap.golden]
- PR1: T1.7 ApplyService kickstart and bootstrap paths, new-server wait, classified failures [wt/internal/modelsetup/serviceapply.go, wt/internal/modelsetup/serviceapply_test.go]
- PR1: T1.8 Hardened reload tail (Shield, WithoutCancel bootstrap retries, restart-last.txt) and Control(ControlRestart) rewiring; update TestControlStartStopRestart and Setup tab tests [wt/internal/modelsetup/serviceapply.go, wt/internal/modelsetup/apply.go, wt/internal/modelsetup/apply_test.go, wt/internal/modeleditor/setup_tab_test.go]
- PR1: T1.9 cmd/wt-model: confirmChange and serviceEnv seams, runServicePlan driver, restart command, registration, help floor 35, testHost stubs, Shield in setupEnv [wt/cmd/wt-model/seams.go, wt/cmd/wt-model/setup.go, wt/cmd/wt-model/serviceplan.go, wt/cmd/wt-model/restart.go, wt/cmd/wt-model/main.go, wt/cmd/wt-model/helpers_test.go, wt/cmd/wt-model/help_test.go, wt/cmd/wt-model/restart_test.go]
- PR1: T1.10 Unify restart wording in code: restartHint, gatewayRestartText, pingHint, and their pinned tests (only after T1.0 passes) [wt/cmd/wt-model/gateway.go, wt/cmd/wt-model/gateway_test.go, wt/internal/modeleditor/setup_tab.go, wt/cmd/wt-session/models.go, wt/cmd/wt-session/models_test.go]
- PR1: T1.11 Docs: restart doc lines unified, restart added to command lists [wt/docs/wt-model-server.md, wt/docs/wt-model.md, wt/docs/wt-session.md, docs/guides/04-litellm-config.md, docs/guides/08-maintenance-and-troubleshooting.md, docs/guides/14-litellm-install-and-configuration.md, docs/guides/01-initial-setup.md, docs/tools/ocr.md, wt/cmd/wt-model/CLAUDE.md, wt/README.md, CLAUDE.md]
- PR2: T2.1 tokenfile.Fingerprint, MinLength, Short [wt/internal/tokenfile/tokenfile.go, wt/internal/tokenfile/tokenfile_test.go]
- PR2: T2.2 FS.Readlink seam, TokenFileState symlink/dir/dangling/owner facts, Fingerprint fields, newToken helper shared with applyToken [wt/internal/modelsetup/env.go, wt/internal/modelsetup/service.go, wt/internal/modelsetup/apply.go, wt/internal/modelsetup/fakes_test.go, wt/internal/modelsetup/service_test.go]
- PR2: T2.3 BuildServicePlan OpRotate (refusals before any write, steps, notes) with goldens [wt/internal/modelsetup/tokenrotate.go, wt/internal/modelsetup/serviceplan.go, wt/internal/modelsetup/tokenrotate_test.go, wt/internal/modelsetup/serviceplan_test.go (deletes the interim TestBuildServicePlanRotateIsNotPlannedYet), wt/internal/modelsetup/testdata/service_rotate.golden, wt/internal/modelsetup/testdata/service_rotate_no_restart.golden]
- PR2: T2.4 ScanFS seam, real impl, ScanStale and StaleReport [wt/internal/modelsetup/stalecopies.go, wt/internal/modelsetup/env.go, wt/internal/modelsetup/stalecopies_test.go, wt/internal/modelsetup/fakes_test.go]
- PR2: T2.5 ApplyService StepRotateToken (old token in memory, durable write, no backup, new fingerprint, stale report) and sentinel test [wt/internal/modelsetup/serviceapply.go, wt/internal/modelsetup/serviceapply_test.go]
- PR2: T2.6 ObserveTokenStatus and TokenStatus.Format [wt/internal/modelsetup/tokenstatus.go, wt/internal/modelsetup/tokenstatus_test.go]
- PR2: T2.7 cmd/wt-model token group: status and rotate commands, registration, floor 38 [wt/cmd/wt-model/token.go, wt/cmd/wt-model/main.go, wt/cmd/wt-model/token_test.go, wt/cmd/wt-model/service_fakes_test.go, wt/cmd/wt-model/help_test.go]
- PR2: T2.8 Setup tab token row (State.TokenCheck, an unlabelled status line in the token group; statusDropOrder unchanged) [wt/internal/modelsetup/observe.go, wt/internal/modeleditor/setup_view.go, wt/internal/modeleditor/setup_tab_test.go]
- PR2: T2.9 Docs and CHANGELOG for status and rotate [wt/docs/wt-model-server.md, wt/docs/wt-model.md, wt/docs/wt-session.md, docs/guides/13-deployment-use-cases.md, docs/guides/00-config-map.md, wt/cmd/wt-model/CLAUDE.md, wt/CHANGELOG.md]
- PR3: T3.1 modelmode import framing: ReadImportToken, ImportHandshakeLine, ImportInputError [wt/internal/modelmode/tokenimport.go, wt/internal/modelmode/tokenimport_test.go]
- PR3: T3.2 UnauthorizedError source and token file: Endpoint fields, ResolveEndpoint, Ping/GetJSON/statusErr fill, wording, keyed literals, TLS hint, heartbeat note, pinned tests [wt/internal/modelping/endpoint.go, wt/internal/modelping/errors.go, wt/internal/modelping/ping.go, wt/internal/modelping/classify.go, wt/internal/modelclient/endpoint.go, wt/internal/modelclient/client.go, wt/internal/modelclient/session.go, wt/internal/modelmode/observe.go, wt/internal/modelping/errors_test.go, wt/internal/modelping/classify_test.go, wt/internal/modelclient/client_test.go, wt/internal/modelclient/endpoint_test.go, wt/internal/modelclient/session_test.go]
- PR3: T3.3 wt token import command, registration, moved stubs, floor 32 [wt/cmd/wt-session/token.go, wt/cmd/wt-session/main.go, wt/cmd/wt-session/moved.go, wt/cmd/wt-session/moved_test.go, wt/cmd/wt-session/token_test.go, wt/cmd/wt-session/error_line_test.go]
- PR3: T3.4 wt-model ssh seams, fake ssh, copy-to command with handshake, allowlist, fixed options, redaction, floor 39 [wt/cmd/wt-model/seams.go, wt/cmd/wt-model/tokencopy.go, wt/cmd/wt-model/token.go, wt/cmd/wt-model/helpers_test.go, wt/cmd/wt-model/tokencopy_test.go, wt/cmd/wt-model/help_test.go]
- PR3: T3.5 Cross-command sentinel test and docs (CHANGELOG Breaking, W3 row, wt-session.md:186, guide 13, ocr.md pointer, wt-model-server.md) [wt/cmd/wt-model/token_sentinel_test.go, wt/CHANGELOG.md, wt/docs/wt-session.md, wt/docs/wt-model-server.md, docs/guides/13-deployment-use-cases.md, docs/tools/ocr.md, docs/guides/00-config-map.md; plus the PR 2 wording it rewords to name `wt-model token copy-to HOST`: wt/internal/modelsetup/tokenrotate.go, wt/internal/modelsetup/stalecopies.go, their tests and testdata/service_rotate.golden, service_rotate_no_restart.golden]
- PR4: T4.1 SetupDeps RotatePlan/RotateApply and SetupDepsFromEnv wiring [wt/internal/modeleditor/tabs.go]
- PR4: T4.2 Setup tab T key, blocked predicate, hints in the first two tiers, tests including T5 [wt/internal/modeleditor/setup_tab.go, wt/internal/modeleditor/setup_view.go, wt/internal/modeleditor/setup_tab_test.go]
