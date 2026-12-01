package modelsetup

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ohanaverse/local-ai-setup/wt/internal/modelping"
	"github.com/ohanaverse/local-ai-setup/wt/internal/servestate"
)

// applyServiceFake is a fake host with the token file in place and the wait
// shrunk to a few fake seconds (restored on cleanup); onKickstart and
// onBootstrap start a "new server" with pid 5000.
func applyServiceFake(t *testing.T) *fakeEnv {
	t.Helper()
	oldT, oldP := RestartTimeout, RestartPoll
	RestartTimeout, RestartPoll = 5*time.Second, 500*time.Millisecond
	t.Cleanup(func() { RestartTimeout, RestartPoll = oldT, oldP })
	f := newFakeEnv(t)
	f.putFile(plLocalTok, "TOKEN-VALUE\n", 0o600)
	newServer := func(f *fakeEnv) {
		f.setRecord(servestate.Record{PID: 5000, Listen: DefaultListen, TokenFile: plLocalTok, Started: f.now.Add(time.Second)})
	}
	f.onKickstart, f.onBootstrap = newServer, newServer
	return f
}

func kickstartPlan(t *testing.T) ServicePlan {
	t.Helper()
	st := baseServiceState()
	st.Record.Record.Started = time.Date(2026, 11, 17, 11, 0, 0, 0, time.UTC)
	return mustServicePlan(t, st, restartWant())
}

// TestApplyServiceKickstartIssuesOneKickstartAndNoBootout pins the restart's
// whole call shape: it matters because a bootout would open the unloaded
// window the kickstart path exists to avoid, and Changed must be true so the
// command exits 2, not 1, if anything later fails.
func TestApplyServiceKickstartIssuesOneKickstartAndNoBootout(t *testing.T) {
	f := applyServiceFake(t)
	res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), nil)
	if res.Err != nil {
		t.Fatalf("Err = %v", res.Err)
	}
	n := 0
	for _, c := range f.calls {
		switch {
		case c == "Launchd.Kickstart "+AgentLabel+" kill=true":
			n++
		case strings.HasPrefix(c, "Launchd.Kickstart"), strings.HasPrefix(c, "Launchd.Bootout"), strings.HasPrefix(c, "Launchd.Bootstrap"):
			t.Errorf("unexpected launchd call %q", c)
		}
	}
	if n != 1 {
		t.Errorf("kickstart -k calls = %d, want 1 (calls %q)", n, f.calls)
	}
	if !res.Changed || res.PID != 5000 || res.Listen != DefaultListen || res.Started.IsZero() {
		t.Errorf("result = %+v, want changed with pid 5000", res)
	}
	if len(res.Done) != 2 {
		t.Errorf("Done = %v, want kickstart and wait", res.Done)
	}
}

// TestApplyServiceBootstrapPathStartsTheJob covers a restart of an agent that
// is not loaded: it is one bootstrap of the plist and a wait, never a kickstart.
func TestApplyServiceBootstrapPathStartsTheJob(t *testing.T) {
	f := applyServiceFake(t)
	st := baseServiceState()
	st.Agent.Job = LaunchdJob{}
	st.Record = RecordState{}
	p := mustServicePlan(t, st, restartWant())
	res := ApplyService(context.Background(), f.Env(), p, nil)
	if res.Err != nil {
		t.Fatalf("Err = %v", res.Err)
	}
	if !f.called("Launchd.Bootstrap "+plAgentPath) || f.called("Launchd.Kickstart") || f.called("Launchd.Bootout") {
		t.Errorf("calls = %q, want one bootstrap of the plist only", f.calls)
	}
	if !res.Changed || res.PID != 5000 {
		t.Errorf("result = %+v", res)
	}
}

// TestApplyServiceWaitNamesOldProcessStillShuttingDown covers a kickstart that
// returned while the old process lingered: the user is told nothing was lost
// and what to run, and the apply still counts as a change issued.
func TestApplyServiceWaitNamesOldProcessStillShuttingDown(t *testing.T) {
	f := applyServiceFake(t)
	f.onKickstart = nil // the record never changes
	f.setRecord(servestate.Record{PID: 4123, Listen: DefaultListen, TokenFile: plLocalTok})
	res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), nil)
	if res.Err == nil || !strings.Contains(res.Err.Error(), "still shutting down") || !strings.Contains(res.Err.Error(), "nothing was lost") {
		t.Fatalf("Err = %v, want the still-shutting-down text", res.Err)
	}
	if !res.Changed || res.Recovery == "" {
		t.Errorf("Changed = %v Recovery = %q, want changed and a recovery", res.Changed, res.Recovery)
	}
}

// TestApplyServiceWaitNamesANewProcessThatExitedAtOnce covers a new server
// that dies on start: the failure quotes the last err.log line with control
// characters removed, so the user sees why without opening the log.
func TestApplyServiceWaitNamesANewProcessThatExitedAtOnce(t *testing.T) {
	f := applyServiceFake(t)
	f.pidsAlive = map[int]bool{5000: false}
	f.putFile(filepath.Join(f.home, ".wt-model.err.log"), "first\npanic: bad flag \x1b[31m\n\n", 0o644)
	res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), nil)
	if res.Err == nil || !strings.Contains(res.Err.Error(), "exited at once") || !strings.Contains(res.Err.Error(), "panic: bad flag") {
		t.Fatalf("Err = %v, want exited at once with the log line", res.Err)
	}
	if strings.ContainsRune(res.Err.Error(), 0x1b) || strings.Contains(res.Err.Error(), "first") {
		t.Errorf("Err = %q holds a control character or an earlier log line", res.Err)
	}
	// A missing log adds nothing.
	f2 := applyServiceFake(t)
	f2.pidsAlive = map[int]bool{5000: false}
	res = ApplyService(context.Background(), f2.Env(), kickstartPlan(t), nil)
	if res.Err == nil || !strings.HasSuffix(res.Err.Error(), "exited at once") {
		t.Errorf("Err = %v, want a bare exited at once", res.Err)
	}
}

// TestApplyServiceWaitClassifiesUnauthorizedTLSAndDown pins the three
// different failure texts of a new server that is alive but does not answer:
// each has a different fix, so the texts must differ.
func TestApplyServiceWaitClassifiesUnauthorizedTLSAndDown(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"unauthorized", &modelping.UnauthorizedError{Addr: DefaultListen}, "refuses the token"},
		{"tls", &modelping.TLSTrustError{Addr: DefaultListen, Hint: "hint", Err: x509.UnknownAuthorityError{}}, "certificate is not trusted"},
		{"down", errors.New("dial tcp 127.0.0.1:8787: connect: connection refused"), "has not answered"},
	}
	seen := map[string]string{}
	for _, c := range cases {
		f := applyServiceFake(t)
		f.pingErr = c.err
		res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), nil)
		if res.Err == nil || !strings.Contains(res.Err.Error(), c.want) {
			t.Errorf("%s: Err = %v, want %q", c.name, res.Err, c.want)
			continue
		}
		if !res.Changed || res.Recovery == "" {
			t.Errorf("%s: Changed = %v Recovery = %q", c.name, res.Changed, res.Recovery)
		}
		for other, text := range seen {
			if text == res.Err.Error() {
				t.Errorf("%s and %s fail with the same text %q", c.name, other, text)
			}
		}
		seen[c.name] = res.Err.Error()
	}
	if !strings.Contains(seen["unauthorized"], plLocalTok) {
		t.Errorf("unauthorized text %q does not name the token file", seen["unauthorized"])
	}
}

// TestApplyServicePingUsesTheFilesCurrentToken is the apply half of the
// token-never-printed invariant: the ping seam receives the file's current
// content, and nothing else the apply produced holds it, on success or failure.
func TestApplyServicePingUsesTheFilesCurrentToken(t *testing.T) {
	for _, pingErr := range []error{nil, &modelping.UnauthorizedError{Addr: DefaultListen}} {
		f := applyServiceFake(t)
		f.putFile(plLocalTok, svcSentinel+"\n", 0o600)
		f.pingErr = pingErr
		var lines []string
		res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), func(s string) { lines = append(lines, s) })
		if len(f.pingTokens) == 0 || f.pingTokens[0] != svcSentinel {
			t.Fatalf("ping tokens = %d, want the sentinel first", len(f.pingTokens))
		}
		out := fmt.Sprintf("%+v|%v|%v|%q|%q|%q|%q", res, res.Err, res.Notes, res.Warnings, res.Recovery, lines, f.calls)
		if strings.Contains(out, svcSentinel) {
			t.Errorf("pingErr=%v: the sentinel token appears in the apply's output", pingErr)
		}
	}
}

// TestApplyServiceNeverReadsSessions pins that the client sessions are read
// once, in ObserveService: an apply that asked again could fail on a server it
// is in the middle of restarting.
func TestApplyServiceNeverReadsSessions(t *testing.T) {
	f := applyServiceFake(t)
	res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), nil)
	if res.Err != nil {
		t.Fatalf("Err = %v", res.Err)
	}
	if f.sessionsCalls != 0 {
		t.Errorf("sessions calls = %d, want 0", f.sessionsCalls)
	}
}

// TestApplyServiceRedactsATokenAFailureQuotes pins that a ping error which
// quotes the token it was given (a seam's or a proxy's wording is not ours to
// vouch for) reaches the result without it: the invariant is that no message
// holds the token, whatever the cause says.
func TestApplyServiceRedactsATokenAFailureQuotes(t *testing.T) {
	f := applyServiceFake(t)
	f.putFile(plLocalTok, svcSentinel+"\n", 0o600)
	f.pingErr = fmt.Errorf("bad gateway for Bearer %s", svcSentinel)
	res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), nil)
	if res.Err == nil || !strings.Contains(res.Err.Error(), "has not answered") {
		t.Fatalf("Err = %v, want the has-not-answered text", res.Err)
	}
	if out := fmt.Sprintf("%+v|%v|%q", res, res.Err, res.Recovery); strings.Contains(out, svcSentinel) {
		t.Errorf("the quoted token reached the result: %s", out)
	}
}

// TestApplyServiceFallsBackToPlainHTTPWhenTheRecordGivesNoEndpoint pins the
// brief's fallback: a record whose certificate cannot be read gives no
// endpoint, so the wait pings the plan's listen address over plain http
// instead of failing on the record.
func TestApplyServiceFallsBackToPlainHTTPWhenTheRecordGivesNoEndpoint(t *testing.T) {
	f := applyServiceFake(t)
	f.onKickstart = func(f *fakeEnv) {
		f.setRecord(servestate.Record{PID: 5000, Listen: DefaultListen, TokenFile: plLocalTok, Started: f.now.Add(time.Second), TLSCert: "/no/such/cert.pem"})
	}
	res := ApplyService(context.Background(), f.Env(), kickstartPlan(t), nil)
	if res.Err != nil {
		t.Fatalf("Err = %v", res.Err)
	}
	if !f.called("Net.Ping http://" + servestate.DialAddr(DefaultListen)) {
		t.Errorf("calls = %q, want a plain-http ping of the plan's listen address", f.calls)
	}
}
