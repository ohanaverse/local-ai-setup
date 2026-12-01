package modelsetup

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/servestate"
)

// baseServiceState is the healthy base every restart test starts from: a
// managed, loaded agent whose plist equals the loaded job, a live record of
// that same server, a 0600 token file and two client sessions.
func baseServiceState() ServiceState {
	args := []string{plBinary, "serve", "--listen", DefaultListen, "--token-file", plLocalTok}
	st := baseState()
	return ServiceState{
		Platform: Platform{OK: true},
		Agent: AgentState{
			PlistPath: plAgentPath, Present: true, Managed: true,
			Job:    LaunchdJob{Loaded: true, Running: true, PID: 4123, Arguments: append([]string(nil), args...)},
			Listen: DefaultListen, Binary: plBinary, TokenFile: plLocalTok,
			Args:    append([]string(nil), args...),
			Content: st.Agent.Content,
		},
		Record: RecordState{Seen: true, Alive: true, Record: servestate.Record{
			PID: 4123, Listen: DefaultListen, TokenFile: plLocalTok,
		}},
		Token:      TokenFileState{Path: plLocalTok, Exists: true},
		Sessions:   SessionsState{Outcome: SessionsCounted, Total: 2},
		ConfigHome: plConfigHome,
		Home:       plHome,
	}
}

func restartWant() ServiceWant { return ServiceWant{Op: OpRestart} }

func mustServicePlan(t *testing.T, st ServiceState, want ServiceWant) ServicePlan {
	t.Helper()
	p, err := BuildServicePlan(st, want)
	if err != nil {
		t.Fatalf("BuildServicePlan: %v", err)
	}
	return p
}

func mustRefuseService(t *testing.T, p ServicePlan, err error, wants ...string) {
	t.Helper()
	var re *RefusalError
	if !errors.As(err, &re) {
		t.Fatalf("err = %v, want *RefusalError", err)
	}
	if len(p.Steps) != 0 {
		t.Errorf("refused plan has steps: %v", serviceKinds(p))
	}
	for _, w := range wants {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("refusal %q does not contain %q", err.Error(), w)
		}
	}
}

func serviceKinds(p ServicePlan) []StepKind {
	var k []StepKind
	for _, s := range p.Steps {
		k = append(k, s.Kind)
	}
	return k
}

// TestBuildServicePlanRestartKickstartWhenLoadedAndArgsMatch pins the default
// restart: it matters because a plain kickstart -k never unloads the label,
// so a loaded agent whose job already runs the plist's arguments must never
// be booted out.
func TestBuildServicePlanRestartKickstartWhenLoadedAndArgsMatch(t *testing.T) {
	p := mustServicePlan(t, baseServiceState(), restartWant())
	if p.Restart != RestartKickstart {
		t.Errorf("Restart = %q, want kickstart", p.Restart)
	}
	if !sameKinds(serviceKinds(p), StepKickstart, StepWait) {
		t.Errorf("steps = %v, want kickstart, wait", serviceKinds(p))
	}
	if p.Steps[1].Action != ActionWaitNewServer {
		t.Errorf("wait action = %q, want %q", p.Steps[1].Action, ActionWaitNewServer)
	}
	if p.Op != OpRestart || p.Listen != DefaultListen || p.TokenFile != plLocalTok || p.PlistPath != plAgentPath {
		t.Errorf("plan fields = %+v", p)
	}
	if p.Before.PID != 4123 {
		t.Errorf("Before.PID = %d, want 4123", p.Before.PID)
	}
	if p.LockPath != SetupLockPath(plConfigHome) || p.LastPath != plConfigHome+"/wt-model/restart-last.txt" {
		t.Errorf("LockPath = %q, LastPath = %q", p.LockPath, p.LastPath)
	}
}

// TestBuildServicePlanRestartReloadWhenPlistArgsDiffer pins when a restart
// becomes a bootout and bootstrap: it matters because that is the only path
// with an unloaded window, so it must happen only for a changed plist or an
// explicit --reload, never because launchd's arguments are unknown.
func TestBuildServicePlanRestartReloadWhenPlistArgsDiffer(t *testing.T) {
	st := baseServiceState()
	st.Agent.Job.Arguments = []string{plBinary, "serve", "--listen", "127.0.0.1:9999", "--token-file", plLocalTok}
	p := mustServicePlan(t, st, restartWant())
	if p.Restart != RestartReload || !sameKinds(serviceKinds(p), StepBootout, StepBootstrap, StepWait) {
		t.Errorf("Restart = %q, steps = %v, want reload with bootout, bootstrap, wait", p.Restart, serviceKinds(p))
	}
	if p.Steps[1].Path != plAgentPath {
		t.Errorf("bootstrap path = %q, want the plist", p.Steps[1].Path)
	}
	if len(p.Advice) != 1 || !p.Advice[0].Warning || !strings.Contains(p.Advice[0].Text, "plain terminal") {
		t.Errorf("Advice = %+v, want one plain-terminal warning", p.Advice)
	}

	p = mustServicePlan(t, baseServiceState(), ServiceWant{Op: OpRestart, Reload: true})
	if p.Restart != RestartReload || !sameKinds(serviceKinds(p), StepBootout, StepBootstrap, StepWait) {
		t.Errorf("--reload with equal args: Restart = %q, steps = %v", p.Restart, serviceKinds(p))
	}

	st = baseServiceState()
	st.Agent.Job.Arguments = nil
	p = mustServicePlan(t, st, restartWant())
	if p.Restart != RestartKickstart {
		t.Errorf("unknown loaded arguments: Restart = %q, want kickstart", p.Restart)
	}
}

// TestBuildServicePlanRestartBootstrapWhenNotLoaded pins that a restart of an
// unloaded agent is a start: it matters because kickstart of a label launchd
// does not know fails.
func TestBuildServicePlanRestartBootstrapWhenNotLoaded(t *testing.T) {
	st := baseServiceState()
	st.Agent.Job = LaunchdJob{}
	p := mustServicePlan(t, st, restartWant())
	if p.Restart != RestartBootstrap || !sameKinds(serviceKinds(p), StepBootstrap, StepWait) {
		t.Errorf("Restart = %q, steps = %v, want bootstrap, wait", p.Restart, serviceKinds(p))
	}
	if p.Steps[0].Path != plAgentPath {
		t.Errorf("bootstrap path = %q", p.Steps[0].Path)
	}
}

// TestBuildServicePlanRestartHandWrittenPlistKickstartOnlyWithNote pins that a
// plist wt did not write is only kickstarted and never booted out: it matters
// because wt must not unload and reload a file it does not own.
func TestBuildServicePlanRestartHandWrittenPlistKickstartOnlyWithNote(t *testing.T) {
	st := baseServiceState()
	st.Agent.Managed = false
	st.Agent.Job.Arguments = []string{"/other", "serve"}
	p := mustServicePlan(t, st, restartWant())
	if p.Restart != RestartKickstart || !sameKinds(serviceKinds(p), StepKickstart, StepWait) {
		t.Errorf("Restart = %q, steps = %v, want kickstart, wait", p.Restart, serviceKinds(p))
	}
	if len(p.Notes) != 1 || p.Notes[0] != "the plist is not managed by wt, so it is not re-read; only the running job is restarted" {
		t.Errorf("Notes = %q", p.Notes)
	}
	q, err := BuildServicePlan(st, ServiceWant{Op: OpRestart, Reload: true})
	mustRefuseService(t, q, err, "wt never boots out and bootstraps a plist it did not write", "drop --reload")
}

// TestBuildServicePlanRestartRefusesRecordPlistDisagreement pins that a live
// server the LaunchAgent did not start is refused with both pairs named: it
// matters because restarting the agent would start a second server beside it
// or leave the one the user runs holding the old token.
func TestBuildServicePlanRestartRefusesRecordPlistDisagreement(t *testing.T) {
	st := baseServiceState()
	st.Record.Record.TokenFile = "/r/record.token"
	st.Record.Record.Listen = "0.0.0.0:9000"
	p, err := BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err,
		"the running server was not started by the LaunchAgent: it uses 0.0.0.0:9000 with /r/record.token, the plist names "+DefaultListen+" with "+plLocalTok)

	st = baseServiceState()
	st.Record.Record.Listen = "0.0.0.0:9000"
	p, err = BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "was not started by the LaunchAgent")

	// A dead record is not a running server: no disagreement.
	st.Record.Alive = false
	if _, err := BuildServicePlan(st, restartWant()); err != nil {
		t.Errorf("a stale record refused the plan: %v", err)
	}
}

// TestBuildServicePlanRestartPlistWithoutFlagsComparesOnlyWhatItNames pins
// that a plist whose arguments carry no --listen or --token-file (a form
// ParseAgentPlist leaves empty, e.g. --listen=ADDR) is not refused as
// disagreeing with the live server, and that the plan's token file is the
// one the token check read: it matters because ObserveService leaves
// Agent.Listen and Agent.TokenFile empty then, and an empty string must not
// read as a different server or print as an empty path in the advice.
func TestBuildServicePlanRestartPlistWithoutFlagsComparesOnlyWhatItNames(t *testing.T) {
	st := baseServiceState()
	st.Agent.Listen, st.Agent.TokenFile = "", ""
	st.Sessions = SessionsState{Outcome: SessionsRefused}
	p := mustServicePlan(t, st, restartWant())
	if p.TokenFile != plLocalTok {
		t.Errorf("TokenFile = %q, want the checked token path %q", p.TokenFile, plLocalTok)
	}
	if !strings.Contains(p.Format(), "the running server refuses the token in "+plLocalTok+" ") {
		t.Errorf("advice lost the token path:\n%s", p.Format())
	}

	// A name the plist does give is still compared.
	st = baseServiceState()
	st.Agent.Listen = ""
	st.Record.Record.TokenFile = "/r/record.token"
	p, err := BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "was not started by the LaunchAgent")
}

// TestBuildServicePlanRestartRefusesLooseOrMissingTokenFileBeforeAnyStep pins
// that a token file serve would not load stops the plan before any step: it
// matters because a restart onto it would crash-loop under KeepAlive.
func TestBuildServicePlanRestartRefusesLooseOrMissingTokenFileBeforeAnyStep(t *testing.T) {
	st := baseServiceState()
	st.Token.Problem = "token file " + plLocalTok + " is accessible by group or other (mode 0644); run 'chmod 600 " + plLocalTok + "'"
	p, err := BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "chmod 600", "nothing was changed")

	st.Token.Problem = "token file " + plLocalTok + " does not exist; run wt-model setup"
	p, err = BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "does not exist", "run wt-model setup", "nothing was changed")
}

// TestBuildServicePlanRestartRefusesWithoutPlist pins the refusals for a host
// the LaunchAgent cannot serve: it matters because the way out must be the
// live server's own command when one runs, and wt-model setup otherwise.
func TestBuildServicePlanRestartRefusesWithoutPlist(t *testing.T) {
	const cmd = "wt-model serve --listen 127.0.0.1:8787 --token-file /h/.config/wt-model/server.token"
	st := baseServiceState()
	st.Agent = AgentState{PlistPath: plAgentPath}
	st.Record.Record.Listen, st.Record.Record.TokenFile = "127.0.0.1:8787", "/h/.config/wt-model/server.token"
	p, err := BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, cmd)

	st.Record = RecordState{}
	p, err = BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "wt-model setup")
	if strings.Contains(err.Error(), "wt-model serve") {
		t.Errorf("no record, yet the refusal names a serve command: %v", err)
	}

	st = baseServiceState()
	st.Platform = Platform{Reason: "the local model server runs as a macOS LaunchAgent; this is linux"}
	p, err = BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "linux", "wt-model serve --listen "+DefaultListen+" --token-file "+plLocalTok)
	st.Record = RecordState{}
	p, err = BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "linux", "wt-model setup")

	st = baseServiceState()
	st.Agent.Err = "binary plist is not supported"
	p, err = BuildServicePlan(st, restartWant())
	mustRefuseService(t, p, err, "binary plist is not supported")
}

// TestBuildServicePlanRestartAdvice pins the advice lines and the question's
// five sentences: it matters because the question is what the user answers
// before requests in flight are cut, and it must say what could not be read
// rather than claim nobody uses the server.
func TestBuildServicePlanRestartAdvice(t *testing.T) {
	st := baseServiceState()
	st.Sessions = SessionsState{Outcome: SessionsRefused}
	p := mustServicePlan(t, st, restartWant())
	wantNote := "the running server refuses the token in " + plLocalTok + " \u2014 it was started before the file changed; restarting makes it read the new one"
	if len(p.Advice) != 1 || p.Advice[0].Warning || p.Advice[0].Text != wantNote {
		t.Errorf("Advice = %+v, want one note %q", p.Advice, wantNote)
	}

	st = baseServiceState()
	st.InSession = true
	p, err := BuildServicePlan(st, restartWant())
	if err != nil {
		t.Fatalf("InSession refused the plan: %v", err)
	}
	wantWarn := "this command is running inside a session that uses this server; its model requests fail until the server answers again \u2014 run it from a plain terminal"
	if len(p.Advice) != 1 || !p.Advice[0].Warning || p.Advice[0].Text != wantWarn {
		t.Errorf("Advice = %+v, want one warning %q", p.Advice, wantWarn)
	}

	const unread = "wt-model is possibly in use: the running model server's client sessions could not be read; restart anyway?"
	cases := []struct {
		name string
		s    SessionsState
		want string
	}{
		{"unread", SessionsState{Outcome: SessionsUnread, Reason: "connection refused"}, unread},
		{"refused", SessionsState{Outcome: SessionsRefused}, unread},
		{"three", SessionsState{Outcome: SessionsCounted, Total: 3}, "3 client session(s) use wt-model and requests in flight are cut; restart anyway?"},
		{"one", SessionsState{Outcome: SessionsCounted, Total: 1}, "1 client session(s) use wt-model and requests in flight are cut; restart anyway?"},
		{"none", SessionsState{Outcome: SessionsCounted}, "no client session uses wt-model; requests in flight are cut; restart anyway?"},
		{"no server", SessionsState{Outcome: SessionsNoServer}, "no running wt-model server was found; restart anyway?"},
		{"stale", SessionsState{Outcome: SessionsStale}, "no running wt-model server was found; restart anyway?"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := baseServiceState()
			st.Sessions = c.s
			q := mustServicePlan(t, st, restartWant()).Question
			if q != c.want {
				t.Errorf("Question = %q, want %q", q, c.want)
			}
			if strings.Contains(q, "[y/N]") {
				t.Errorf("Question %q holds the prompt suffix", q)
			}
		})
	}
}

// TestServiceQuestionJoinsClauseAndVerb pins the one question builder: it
// matters because restart and rotate must differ only by their verb.
func TestServiceQuestionJoinsClauseAndVerb(t *testing.T) {
	const clause = "3 client session(s) use wt-model and requests in flight are cut"
	if got, want := serviceQuestion(clause, "restart"), clause+"; restart anyway?"; got != want {
		t.Errorf("restart: %q, want %q", got, want)
	}
	if got, want := serviceQuestion(clause, "replace the token and restart"), clause+"; replace the token and restart anyway?"; got != want {
		t.Errorf("rotate: %q, want %q", got, want)
	}
}

// TestBuildServicePlanRotateIsNotPlannedYet pins the interim refusal of the
// rotate op (Task 2.3 deletes this test when rotate becomes plannable): it
// matters because a plan for an op nothing builds yet could not be applied.
func TestBuildServicePlanRotateIsNotPlannedYet(t *testing.T) {
	p, err := BuildServicePlan(baseServiceState(), ServiceWant{Op: OpRotate})
	mustRefuseService(t, p, err, "rotate is not available yet")
}

// servicePlans are the three restart plans whose text is pinned by a golden.
func servicePlans(t *testing.T) map[string]ServicePlan {
	reload := baseServiceState()
	reload.Agent.Job.Arguments = []string{plBinary, "serve", "--listen", "127.0.0.1:9999", "--token-file", plLocalTok}
	reload.Sessions = SessionsState{Outcome: SessionsRefused}
	boot := baseServiceState()
	boot.Agent.Job = LaunchdJob{}
	boot.InSession = true
	hand := baseServiceState()
	hand.Agent.Managed = false
	return map[string]ServicePlan{
		"service_restart_kickstart.golden": mustServicePlan(t, hand, restartWant()),
		"service_restart_reload.golden":    mustServicePlan(t, reload, restartWant()),
		"service_restart_bootstrap.golden": mustServicePlan(t, boot, restartWant()),
	}
}

// TestServicePlanFormatMatchesTheGoldens pins the exact confirm text of a
// kickstart, a reload and a bootstrap restart so any wording change is
// reviewed. Run with UPDATE_GOLDEN=1 to regenerate.
func TestServicePlanFormatMatchesTheGoldens(t *testing.T) {
	for name, p := range servicePlans(t) {
		got := p.Format()
		path := "testdata/" + name
		if os.Getenv("UPDATE_GOLDEN") != "" {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s differs:\n%s", name, got)
		}
	}
	first := map[string]string{
		"service_restart_kickstart.golden": "restart wt-model in 2 steps:",
		"service_restart_reload.golden":    "restart wt-model in 3 steps:",
		"service_restart_bootstrap.golden": "restart wt-model in 2 steps:",
	}
	for name, want := range first {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if line, _, _ := strings.Cut(string(b), "\n"); line != want {
			t.Errorf("%s first line = %q, want %q", name, line, want)
		}
	}
}

// TestServicePlanFormatIsDeterministic pins that the same plan formats
// byte-identically every time, in ASCII, with no line leading upper-case: it
// matters because the text confirmed must be the text shown.
func TestServicePlanFormatIsDeterministic(t *testing.T) {
	for name, p := range servicePlans(t) {
		want := p.Format()
		for i := 0; i < 20; i++ {
			if got := p.Format(); got != want {
				t.Fatalf("%s: format %d differs:\n%s\nvs\n%s", name, i, got, want)
			}
		}
		for _, r := range want {
			if r > 127 {
				t.Errorf("%s: non-ASCII rune %q", name, r)
				break
			}
		}
		for _, line := range strings.Split(strings.TrimSpace(want), "\n") {
			if l := strings.TrimLeft(line, " -0123456789."); l != "" && l[0] >= 'A' && l[0] <= 'Z' {
				t.Errorf("%s: line leads upper-case: %q", name, line)
			}
		}
	}
	one := ServicePlan{Op: OpRestart, Steps: []Step{{Kind: StepKickstart, Detail: "x"}}}
	if first, _, _ := strings.Cut(one.Format(), "\n"); first != "restart wt-model in 1 step:" {
		t.Errorf("one step: first line = %q", first)
	}
}
