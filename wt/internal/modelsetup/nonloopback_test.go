package modelsetup

import (
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/modelclient"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelmode"
)

// localWant is a local Desired with the listen address and the
// non-loopback acknowledgement given.
func localWant(listen string, allow bool) Desired {
	return Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal},
		AdminWant: AdminWant{Listen: listen, AllowNonLoopback: allow}}
}

// TestBuildPlanRefusesANonLoopbackListenByDefault pins the default the
// opt-in must not move: without AllowNonLoopback every listen address that is
// not 127.0.0.1, localhost or ::1 is refused with the same one reason as
// before the opt-in existed, word for word, and no step. It also holds for a
// wt agent already listening on 0.0.0.0 (the field left empty takes the
// agent's listen): re-running setup without the acknowledgement refuses.
func TestBuildPlanRefusesANonLoopbackListenByDefault(t *testing.T) {
	for _, listen := range []string{"0.0.0.0:8787", "192.168.64.1:8787", "[::]:8787"} {
		p, err := BuildPlan(freshState(), localWant(listen, false))
		mustRefuse(t, p, err)
		want := "listen address " + listen + " is not loopback; use 127.0.0.1:<port>; nothing was changed"
		if err == nil || err.Error() != want {
			t.Errorf("%s: refusal = %q, want exactly %q", listen, err, want)
		}
	}
	st := baseState()
	st.Agent.Listen = "0.0.0.0:8787"
	p, err := BuildPlan(st, localWant("", false))
	mustRefuse(t, p, err, "listen address 0.0.0.0:8787 is not loopback; use 127.0.0.1:<port>")
}

// TestBuildPlanAcceptsTheWildcardWithTheOptIn pins the opt-in (local-tart-
// setup #7: Tart VMs reach the host on per-VM softnet bridges, so only
// 0.0.0.0 works): with AllowNonLoopback a 0.0.0.0:<port> listen plans exactly
// the steps a loopback listen does, the LaunchAgent runs serve --listen
// 0.0.0.0:<port> with the token file (the plist keeps wt's marker), and the
// url stored for this machine's own sessions, and waited on, is loopback,
// never http://0.0.0.0.
func TestBuildPlanAcceptsTheWildcardWithTheOptIn(t *testing.T) {
	loop := mustPlan(t, freshState(), localWant("", false))
	p := mustPlan(t, freshState(), localWant("0.0.0.0:8787", true))
	if !sameKinds(kinds(p), kinds(loop)...) {
		t.Fatalf("steps = %v, want the loopback plan's %v", kinds(p), kinds(loop))
	}
	if p.Agent == nil || p.Agent.Listen != "0.0.0.0:8787" || p.Admin.Listen != "0.0.0.0:8787" {
		t.Fatalf("agent spec %+v, admin listen %q: want 0.0.0.0:8787", p.Agent, p.Admin.Listen)
	}
	plist := string(RenderAgentPlist(*p.Agent))
	for _, w := range []string{"<string>--listen</string>", "<string>0.0.0.0:8787</string>", "<string>--token-file</string>", "<string>" + plLocalTok + "</string>", agentMarker} {
		if !strings.Contains(plist, w) {
			t.Errorf("rendered plist lacks %q:\n%s", w, plist)
		}
	}
	if s, ok := stepOf(p, StepPlist); !ok || !strings.Contains(s.Detail, "serve --listen 0.0.0.0:8787 --token-file "+plLocalTok) {
		t.Errorf("plist step = %+v", s)
	}
	if p.Want.URL != "http://127.0.0.1:8787" {
		t.Errorf("stored url = %q, want http://127.0.0.1:8787", p.Want.URL)
	}
	if s, ok := stepOf(p, StepWait); !ok || s.Value != "http://127.0.0.1:8787" {
		t.Errorf("wait step = %+v, want it to dial http://127.0.0.1:8787", s)
	}
	if strings.Contains(p.Format(), "0.0.0.0:8787 is") || strings.Contains(p.Format(), "http://0.0.0.0") {
		t.Errorf("Format names a 0.0.0.0 url:\n%s", p.Format())
	}
	// An agent wt wrote that already listens there is kept as it is.
	st := baseState()
	spec := plSpec()
	spec.Listen = "0.0.0.0:8787"
	st.Agent.Listen, st.Agent.Content = spec.Listen, RenderAgentPlist(spec)
	st.Config.Table.URL = "http://127.0.0.1:8787"
	if p = mustPlan(t, st, localWant("", true)); len(p.Steps) != 0 {
		t.Errorf("applied wildcard setup: steps = %v, want none", kinds(p))
	}
}

// TestBuildPlanWarnsWhatANonLoopbackListenMeans pins the plain words the
// confirm text carries, before anything is written, whenever the plan's
// listen is 0.0.0.0: reachable from other machines on every interface, the
// token the only authenticator, plain HTTP unless native TLS is on, and a
// firewall needed. A loopback plan, with or without the acknowledgement,
// carries no such warning and formats as it always did.
func TestBuildPlanWarnsWhatANonLoopbackListenMeans(t *testing.T) {
	text := mustPlan(t, freshState(), localWant("0.0.0.0:8787", true)).Format()
	if !strings.HasPrefix(text, "warning: ") {
		t.Errorf("the warning does not lead the plan text:\n%s", text)
	}
	for _, w := range []string{
		"port 8787 will be reachable from other machines on every interface this Mac has",
		"the token is the only thing that authenticates a client",
		"plain HTTP",
		"a firewall must restrict who can reach port 8787",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("plan text lacks %q:\n%s", w, text)
		}
	}
	tls := freshState()
	tls.LocalTLS = modelmode.LocalTLS{Cert: "/Users/user_name/.config/wt-model/server.crt", On: true}
	text = mustPlan(t, tls, localWant("0.0.0.0:8787", true)).Format()
	if strings.Contains(text, "plain HTTP") || !strings.Contains(text, "the connection is HTTPS (native TLS") ||
		!strings.Contains(text, "every interface this Mac has") || !strings.Contains(text, "firewall") {
		t.Errorf("TLS on: plan text should say HTTPS and still warn:\n%s", text)
	}
	// A key rotate that keeps a hand-written agent plist as written (#708)
	// runs that plist's own --listen, loopback here: nothing will listen on
	// 0.0.0.0, so the plan does not say so.
	kept := rotateState()
	kept.Agent.Managed = false
	kept.Agent.Content = unmanagedAgentContent()
	rotate := localWant("0.0.0.0:8787", true)
	rotate.LiteLLM = LiteLLMRotateKey
	if text = mustPlan(t, kept, rotate).Format(); strings.Contains(text, "warning") {
		t.Errorf("a kept loopback plist is warned about as 0.0.0.0:\n%s", text)
	}
	plainText := mustPlan(t, freshState(), localWant("", false)).Format()
	if got := mustPlan(t, freshState(), localWant("", true)).Format(); got != plainText || strings.Contains(got, "warning") {
		t.Errorf("a loopback plan changed with the acknowledgement:\n%s\nwant:\n%s", got, plainText)
	}
}

// TestBuildPlanOptInTakesOnlyTheIPv4Wildcard pins the opt-in's reach: it
// accepts 0.0.0.0:<port> and nothing else that is not loopback. The IPv6
// wildcard (and an empty host, which Go binds the same way) is refused
// because serve would listen dual-stack and the warning names IPv4 only; a
// single interface's address because the warning would be wrong and a
// bridge's address changes per VM and per start. Each refusal names the one
// accepted form.
func TestBuildPlanOptInTakesOnlyTheIPv4Wildcard(t *testing.T) {
	for _, c := range []struct{ listen, why string }{
		{"[::]:8787", "IPv6"},
		{":8787", "IPv6"},
		{"192.168.64.1:8787", "one interface"},
		{"gpu.example:8787", "one interface"},
	} {
		st := freshState()
		p, err := BuildPlan(st, localWant(c.listen, true))
		mustRefuse(t, p, err, "listen address "+c.listen+" is not loopback", "--allow-non-loopback accepts 0.0.0.0:<port> only", c.why)
	}
}

// TestBuildPlanOptInNeverOverwritesAPlistWtDidNotWrite pins that the
// opt-in changes the listen rule and nothing else: a plist at the agent path
// without wt's marker still refuses.
func TestBuildPlanOptInNeverOverwritesAPlistWtDidNotWrite(t *testing.T) {
	st := freshState()
	st.Agent.Present = true
	p, err := BuildPlan(st, localWant("0.0.0.0:8787", true))
	mustRefuse(t, p, err, plAgentPath, "managed by wt")
}
