package modelsetup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/litellm"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelclient"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelmode"
)

// lbScratch is the scratch label the label-seam tests set, and lbScratchPlist
// the plist it names under the fake home.
const (
	lbScratch      = "local.wt-model.scratch"
	lbScratchPlist = plHome + "/Library/LaunchAgents/" + lbScratch + ".plist"
)

// lookupOf is an environment lookup that holds the given variables only.
func lookupOf(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

// TestResolveLabel pins WT_MODEL_LABEL's rule (#796): unset keeps AgentLabel
// (an empty override), a label in wt-model's own namespace is taken, and
// everything that could address another launchd job or a path is refused
// with the variable named, a case variant of the default included: it matters
// because the label goes straight into launchctl bootout, kickstart and print,
// and on a case-insensitive volume a case variant names the real agent's plist
// file.
func TestResolveLabel(t *testing.T) {
	if got, err := ResolveLabel(lookupOf(nil)); err != nil || got != "" {
		t.Errorf("unset: %q, %v; want no override", got, err)
	}
	for _, ok := range []string{AgentLabel, lbScratch, "local.wt-model.serve.scratch", "local.wt-model.a_b-2.c"} {
		got, err := ResolveLabel(lookupOf(map[string]string{LabelEnv: ok}))
		if err != nil || got != ok {
			t.Errorf("%q: %q, %v; want it taken", ok, got, err)
		}
	}
	bad := map[string]string{
		"empty":             "",
		"the LiteLLM label": litellm.ProxyLabel,
		"LiteLLM any case":  "Local.LiteLLM.Proxy",
		"a slash":           "local.wt-model.a/b",
		"a domain":          "gui/501/local.wt-model.serve",
		"a space":           "local.wt-model.a b",
		"a tab":             "local.wt-model.a\tb",
		"a newline":         "local.wt-model.a\n",
		"a control char":    "local.wt-model.a\x01",
		"another job":       "homebrew.mxcl.ollama",
		"an apple job":      "com.apple.Finder",
		"the bare prefix":   "local.wt-model.",
		"an empty segment":  "local.wt-model..x",
		"a trailing dot":    "local.wt-model.x.",
		"no namespace":      "scratch",
		"a sibling":         "local.wt-modelx.serve",
		"non-ASCII":         "local.wt-model.caf\u00e9",
		"too long":          "local.wt-model." + strings.Repeat("x", 200),
		// On a case-insensitive volume these name the real agent's plist file.
		"default in upper case":   "local.wt-model.SERVE",
		"default in mixed case":   "local.wt-model.Serve",
		"namespace in mixed case": "local.WT-model.serve",
		"namespace in upper case": "LOCAL.WT-MODEL.scratch",
	}
	for name, v := range bad {
		got, err := ResolveLabel(lookupOf(map[string]string{LabelEnv: v}))
		if err == nil {
			t.Errorf("%s (%q): taken as %q, want refused", name, v, got)
			continue
		}
		msg := err.Error()
		if strings.HasPrefix(name, "default in") && !strings.Contains(msg, "only in case") {
			t.Errorf("%s: error %q does not say the value differs only in case", name, msg)
		}
		if !strings.Contains(msg, LabelEnv) || !strings.HasSuffix(msg, "unset it, or name a scratch label such as "+lbScratch) {
			t.Errorf("%s: error %q does not name %s and the way out", name, msg, LabelEnv)
		}
		for _, c := range msg {
			if c < 0x20 || c == 0x7f {
				t.Errorf("%s: error %q holds a control character", name, msg)
				break
			}
		}
	}
}

// TestAgentPlistRoundTripsAScratchLabel pins that a plist rendered for a
// scratch label is managed under that label and not under the default, and
// that the default label still renders the golden bytes: it matters because a
// scratch setup must never judge the real agent's plist as its own, and the
// real plist must not change.
func TestAgentPlistRoundTripsAScratchLabel(t *testing.T) {
	s := testSpec()
	s.Label = lbScratch
	out := RenderAgentPlist(s)
	if !strings.Contains(string(out), "<string>"+lbScratch+"</string>") {
		t.Fatalf("scratch plist does not name its label:\n%s", out)
	}
	p, err := ParseAgentPlist(out, lbScratch)
	if err != nil || !p.Managed || p.Label != lbScratch {
		t.Errorf("parsed under the scratch label: %+v, %v; want managed", p, err)
	}
	if p, _ := ParseAgentPlist(out, AgentLabel); p.Managed {
		t.Errorf("a scratch plist is managed under the default label")
	}
	if p, _ := ParseAgentPlist(RenderAgentPlist(testSpec()), lbScratch); p.Managed {
		t.Errorf("the default plist is managed under the scratch label")
	}
	d := testSpec()
	d.Label = AgentLabel
	if string(RenderAgentPlist(d)) != string(RenderAgentPlist(testSpec())) {
		t.Errorf("an explicit default label renders other bytes than an empty one")
	}
}

// launchdCalls is every recorded Launchd call that names a job or a plist
// (Available names neither).
func launchdCalls(f *fakeEnv) []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "Launchd.") && c != "Launchd.Available" {
			out = append(out, c)
		}
	}
	return out
}

// onlyScratch fails when a launchd call names the default label or plist, or
// when no call was made at all.
func onlyScratch(t *testing.T, what string, f *fakeEnv) {
	t.Helper()
	calls := launchdCalls(f)
	if len(calls) == 0 {
		t.Errorf("%s: no launchd call was made", what)
	}
	for _, c := range calls {
		if strings.HasSuffix(c, " "+AgentLabel) || strings.Contains(c, " "+AgentLabel+" ") || strings.Contains(c, AgentLabel+".plist") {
			t.Errorf("%s: %q names the default label", what, c)
		}
	}
}

// scratchEnv is f's Env with the scratch label set, as DefaultEnv would build
// it from WT_MODEL_LABEL.
func scratchEnv(f *fakeEnv) Env {
	env := f.Env()
	env.Label = lbScratch
	return env
}

// TestScratchLabelReachesEveryLaunchdCall pins #796's seam end to end on the
// fake launchd: with a scratch label, Observe, the setup plan and its apply,
// the restart and rotate service plans and their applies, and the Setup tab's
// start and stop address only the scratch job and its own plist, never the
// real local.wt-model.serve. It matters because a scratch HOME alone moves
// the files but not the agent.
func TestScratchLabelReachesEveryLaunchdCall(t *testing.T) {
	ctx := context.Background()

	// Setup: a fresh host's local plan writes and loads the scratch plist.
	f := apEnv(t)
	f.label = lbScratch
	f.env["PATH"] = plPATH
	f.files[plBinary], f.modes[plBinary] = []byte("bin"), 0o755
	f.plistInfo = litellm.ProxyPlistInfo{Path: plLiteLLM, Port: 4000, EnvNames: []string{"LITELLM_MASTER_KEY"}}
	f.bootstrapPID = 4123
	f.listenerFromJob = true
	st := Observe(ctx, scratchEnv(f), ObserveOptions{})
	if st.Agent.PlistPath != lbScratchPlist || st.Agent.Label != lbScratch {
		t.Fatalf("observed agent %q label %q, want the scratch plist and label", st.Agent.PlistPath, st.Agent.Label)
	}
	p, err := BuildPlan(st, Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal}})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if p.Agent == nil || p.Agent.Label != lbScratch {
		t.Fatalf("plan agent = %+v, want the scratch label", p.Agent)
	}
	if !strings.Contains(p.Format(), "WT_MODEL_LABEL") {
		t.Errorf("the plan does not say the label comes from WT_MODEL_LABEL:\n%s", p.Format())
	}
	if r := Apply(ctx, scratchEnv(f), p, func(string) {}); r.Err != nil {
		t.Fatalf("Apply: %v", r.Err)
	}
	if got, _ := ParseAgentPlist(f.files[lbScratchPlist], lbScratch); !got.Managed {
		t.Errorf("the scratch plist was not written as managed:\n%s", f.files[lbScratchPlist])
	}
	onlyScratch(t, "setup", f)

	// A loaded job whose plist changes is booted out and loaded again.
	f.calls = nil
	st = Observe(ctx, scratchEnv(f), ObserveOptions{ListenPort: 8788})
	p, err = BuildPlan(st, Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal}, AdminWant: AdminWant{Listen: "127.0.0.1:8788"}})
	if err != nil {
		t.Fatalf("BuildPlan (listen change): %v", err)
	}
	if text := p.Format(); !strings.Contains(text, "bootout gui/501/"+lbScratch) || strings.Contains(text, "/"+AgentLabel) {
		t.Errorf("the reload plan does not name the scratch label:\n%s", text)
	}

	// Restart: kickstart and reload.
	for _, reload := range []bool{false, true} {
		f := applyServiceFake(t)
		f.label = lbScratch
		delete(f.files, plAgentPath)
		f.jobs[lbScratch] = f.jobs[AgentLabel]
		delete(f.jobs, AgentLabel)
		f.putFile(lbScratchPlist, string(RenderAgentPlist(AgentSpec{Label: lbScratch, Binary: plBinary, Listen: DefaultListen, TokenFile: plLocalTok, Path: plPATH, Home: plHome})), 0o600)
		sp := ObserveService(ctx, scratchEnv(f), ServiceObserve{})
		if !sp.Agent.Managed {
			t.Fatalf("reload %t: the scratch plist is not managed: %+v", reload, sp.Agent)
		}
		plan, err := BuildServicePlan(sp, ServiceWant{Op: OpRestart, Reload: reload})
		if err != nil {
			t.Fatalf("reload %t: BuildServicePlan: %v", reload, err)
		}
		if res := ApplyService(ctx, scratchEnv(f), plan, nil); res.Err != nil {
			t.Fatalf("reload %t: ApplyService: %v", reload, res.Err)
		}
		onlyScratch(t, "restart", f)
	}

	// Rotate: the token is replaced and the scratch job restarted.
	f = applyServiceFake(t)
	f.label = lbScratch
	delete(f.files, plAgentPath)
	f.putFile(lbScratchPlist, string(RenderAgentPlist(AgentSpec{Label: lbScratch, Binary: plBinary, Listen: DefaultListen, TokenFile: plLocalTok, Path: plPATH, Home: plHome})), 0o600)
	f.jobs[lbScratch] = f.jobs[AgentLabel]
	delete(f.jobs, AgentLabel)
	sp := ObserveService(ctx, scratchEnv(f), ServiceObserve{})
	plan, err := BuildServicePlan(sp, ServiceWant{Op: OpRotate})
	if err != nil {
		t.Fatalf("rotate: BuildServicePlan: %v", err)
	}
	if res := ApplyService(ctx, scratchEnv(f), plan, nil); res.Err != nil {
		t.Fatalf("rotate: ApplyService: %v", res.Err)
	}
	onlyScratch(t, "rotate", f)

	// The Setup tab's start (unloaded, then loaded) and stop.
	for _, c := range []struct {
		name   string
		job    LaunchdJob
		action ControlAction
		want   string
	}{
		{"start unloaded", LaunchdJob{}, ControlStart, "Launchd.Bootstrap " + lbScratchPlist},
		{"start loaded", LaunchdJob{Loaded: true}, ControlStart, "Launchd.Kickstart " + lbScratch + " kill=false"},
		{"stop", LaunchdJob{Loaded: true, Running: true, PID: 7}, ControlStop, "Launchd.Bootout " + lbScratch},
	} {
		f := newFakeEnv(t)
		f.label = lbScratch
		f.jobs[lbScratch] = c.job
		if err := Control(ctx, scratchEnv(f), c.action); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !f.called(c.want) {
			t.Errorf("%s: calls %q, want %q", c.name, launchdCalls(f), c.want)
		}
		onlyScratch(t, c.name, f)
	}
}

// TestABadLabelReachesNoLaunchdJob pins that a WT_MODEL_LABEL DefaultEnv
// refused stops everything before launchctl: Observe reports the platform
// unusable with the variable named, the local and restart plans are refused,
// and Control issues nothing, never falling back to the real label. It
// matters because a fallback would act on the machine's own server in a run
// that asked for a scratch one.
func TestABadLabelReachesNoLaunchdJob(t *testing.T) {
	ctx := context.Background()
	f := apEnv(t)
	f.putFile(plAgentPath, string(RenderAgentPlist(plSpec())), 0o644)
	f.putFile(plLocalTok, "TOKEN-VALUE\n", 0o600)
	f.jobs[AgentLabel] = LaunchdJob{Loaded: true, Running: true, PID: 4123}
	env := f.Env()
	_, lerr := ResolveLabel(lookupOf(map[string]string{LabelEnv: "homebrew.mxcl.ollama"}))
	if lerr == nil {
		t.Fatal("the bad label was taken")
	}
	env = WithLabelError(env, lerr)

	st := Observe(ctx, env, ObserveOptions{})
	if st.Platform.OK || !strings.Contains(st.Platform.Reason, LabelEnv) {
		t.Errorf("platform = %+v, want unusable naming %s", st.Platform, LabelEnv)
	}
	if st.Agent.Present {
		t.Errorf("the real agent plist was read under a refused label: %+v", st.Agent)
	}
	if !st.Agent.LabelRefused || st.Agent.Label != "" {
		t.Errorf("agent = %+v, want LabelRefused with no label", st.Agent)
	}
	if _, err := BuildPlan(st, Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal}}); err == nil {
		t.Errorf("a local plan was made under a refused label")
	}
	sst := ObserveService(ctx, env, ServiceObserve{})
	if _, err := BuildServicePlan(sst, ServiceWant{Op: OpRestart}); err == nil {
		t.Errorf("a restart plan was made under a refused label")
	}
	for _, a := range []ControlAction{ControlStart, ControlStop, ControlRestart} {
		if err := Control(ctx, env, a); err == nil {
			t.Errorf("%s under a refused label: no error", a)
		}
	}
	if calls := launchdCalls(f); len(calls) != 0 {
		t.Errorf("launchd was reached under a refused label: %q", calls)
	}
}

// TestRedirectedHomeWithTheDefaultLabelWarns pins the warning half of #796:
// a run whose HOME is not this user's own, or whose XDG_CONFIG_HOME is not the
// config home the real agent was set up with, while the label is still the
// default, says in the setup and restart plans that the steps act on this
// machine's real server (a note, never a refusal); the same run with a
// scratch label, or with the real home, says nothing. XDG alone moves only
// the config home, not the plist: it warns only when the agent's plist (found
// under the real HOME) names a token file outside that XDG home, or there is
// no plist yet, so a user whose everyday shell sets XDG_CONFIG_HOME is not
// warned on every run. It matters because a scratch-HOME dry run used to plan
// a bootout of the live agent silently.
func TestRedirectedHomeWithTheDefaultLabelWarns(t *testing.T) {
	ctx := context.Background()
	const real = "/Users/real_user"
	cases := []struct {
		name    string
		xdg     string
		real    string
		label   string
		tokHome string // config home the agent plist's token lives under ("" keeps plHome/.config)
		noPlist bool
		warn    bool
		what    string
	}{
		{name: "HOME redirected", real: real, warn: true, what: "HOME"},
		{name: "XDG redirected, agent set up elsewhere", real: plHome, xdg: "/tmp/scratch/.config", warn: true, what: "XDG_CONFIG_HOME"},
		{name: "XDG redirected, no plist yet", real: plHome, xdg: "/tmp/scratch/.config", noPlist: true, warn: true, what: "XDG_CONFIG_HOME"},
		{name: "XDG everyday, agent set up under it", real: plHome, xdg: "/Users/user_name/cfg", tokHome: "/Users/user_name/cfg"},
		{name: "XDG at the real default", real: plHome, xdg: plHome + "/.config/"},
		{name: "the real home", real: plHome},
		{name: "scratch label", real: real, label: lbScratch},
	}
	for _, c := range cases {
		f := applyServiceFake(t)
		// What a setup plan also needs: the binary on PATH and the LiteLLM
		// plist's master key.
		f.env["PATH"] = plPATH
		f.files[plBinary], f.modes[plBinary] = []byte("bin"), 0o755
		f.plistPath = plLiteLLM
		f.plistVars["LITELLM_MASTER_KEY"] = apPlistKey
		f.plistInfo = litellm.ProxyPlistInfo{Path: plLiteLLM, Port: 4000, EnvNames: []string{"LITELLM_MASTER_KEY"}}
		if c.xdg != "" {
			f.env["XDG_CONFIG_HOME"] = c.xdg
		}
		if c.tokHome != "" {
			tok := c.tokHome + "/wt-model/server.token"
			f.putFile(tok, "TOKEN-VALUE\n", 0o600)
			f.putFile(plAgentPath, string(RenderAgentPlist(AgentSpec{Binary: plBinary, Listen: DefaultListen, TokenFile: tok, Path: plPATH, Home: plHome})), 0o600)
		}
		if c.noPlist {
			delete(f.files, plAgentPath)
			delete(f.jobs, AgentLabel)
		}
		env := f.Env()
		env.RealHome = func() (string, error) { return c.real, nil }
		if c.label != "" {
			f.label = c.label
			env.Label = c.label
			f.putFile(lbScratchPlist, string(RenderAgentPlist(AgentSpec{Label: lbScratch, Binary: plBinary, Listen: DefaultListen, TokenFile: plLocalTok, Path: plPATH, Home: plHome})), 0o600)
			f.jobs[lbScratch] = f.jobs[AgentLabel]
		}

		plans := map[string]string{}
		if !c.noPlist { // a restart needs an agent plist to act on
			sst := ObserveService(ctx, env, ServiceObserve{})
			sp, err := BuildServicePlan(sst, ServiceWant{Op: OpRestart})
			if err != nil {
				t.Fatalf("%s: BuildServicePlan: %v", c.name, err)
			}
			plans["restart"] = sp.Format()
			for _, a := range sp.Advice {
				plans["restart"] += "\n" + a.Text
			}
		}
		st := Observe(ctx, env, ObserveOptions{ListenPort: 8788})
		p, err := BuildPlan(st, Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal}, AdminWant: AdminWant{Listen: "127.0.0.1:8788"}})
		if err != nil {
			t.Fatalf("%s: BuildPlan: %v", c.name, err)
		}
		plans["setup"] = p.Format()
		for what, s := range plans {
			has := strings.Contains(s, "act on this machine's own model server")
			if has != c.warn {
				t.Errorf("%s: %s plan warns %t, want %t:\n%s", c.name, what, has, c.warn, s)
			}
			if c.warn && (!strings.Contains(s, c.what) || !strings.Contains(s, LabelEnv)) {
				t.Errorf("%s: %s warning does not name %s and %s:\n%s", c.name, what, c.what, LabelEnv, s)
			}
		}
	}

	// No RealHome seam (every other test): no warning, no extra read.
	f := applyServiceFake(t)
	f.home = "/tmp/elsewhere"
	if st := Observe(ctx, f.Env(), ObserveOptions{}); st.Agent.Redirect != "" {
		t.Errorf("a nil RealHome seam still judged the home: %q", st.Agent.Redirect)
	}
	// A RealHome that fails is not a redirect either.
	env := f.Env()
	env.RealHome = func() (string, error) { return "", errors.New("no such user") }
	if st := Observe(ctx, env, ObserveOptions{}); st.Agent.Redirect != "" {
		t.Errorf("a failed RealHome read as a redirect: %q", st.Agent.Redirect)
	}
}

// TestRedirectedHomeWarnsOnEveryLiteLLMJobStep pins that a plan step that
// touches the LiteLLM job (a create's bootstrap, a rotate's restart) carries
// a note naming local.litellm.proxy whenever HOME is not this user's own,
// under the default label and under a scratch WT_MODEL_LABEL alike, because
// the label seam never moves the LiteLLM job: a scratch run's plist path
// follows HOME while launchctl still addresses the real proxy. It matters
// because a scratch run that rotates or creates LiteLLM would otherwise
// plan a bootout and bootstrap of the machine's own proxy with no word. A plan
// with no LiteLLM step, or a real HOME, says nothing about it.
func TestRedirectedHomeWarnsOnEveryLiteLLMJobStep(t *testing.T) {
	const moved = "HOME is /tmp/scratch, not this user's home /Users/real_user"
	create := Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal}, AdminWant: AdminWant{LiteLLM: LiteLLMCreate}}
	rotate := Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal}, AdminWant: AdminWant{LiteLLM: LiteLLMRotateKey}}
	cases := []struct {
		name  string
		st    func() State
		want  Desired
		label string
		moved bool
		note  bool
	}{
		{name: "create, default label", st: createState, want: create, moved: true, note: true},
		{name: "create, scratch label", st: createState, want: create, label: lbScratch, moved: true, note: true},
		{name: "rotate, default label", st: rotateState, want: rotate, moved: true, note: true},
		{name: "rotate, scratch label", st: rotateState, want: rotate, label: lbScratch, moved: true, note: true},
		{name: "rotate, real home", st: rotateState, want: rotate},
		{name: "rotate, real home, scratch label", st: rotateState, want: rotate, label: lbScratch},
		{name: "no LiteLLM step", st: baseState, want: Desired{Desired: modelmode.Desired{Mode: modelclient.ModeLocal}}, moved: true},
	}
	for _, c := range cases {
		st := c.st()
		st.Agent.Label = c.label
		if c.moved {
			st.Agent.HomeMoved = moved
		}
		p := mustPlan(t, st, c.want)
		var liteSteps int
		for _, s := range p.Steps {
			if s.Kind == StepKickstartLiteLLM || s.Kind == StepBootstrap && s.Path == st.LiteLLMPlist.Path {
				liteSteps++
			}
		}
		if c.note && liteSteps == 0 {
			t.Fatalf("%s: the plan has no LiteLLM job step; the case tests nothing", c.name)
		}
		var notes int
		for _, n := range p.Notes {
			if strings.Contains(n, litellm.ProxyLabel) && strings.Contains(n, "HOME is /tmp/scratch") {
				notes++
				if !strings.Contains(n, "not scratch") && !strings.Contains(n, "not a scratch") {
					t.Errorf("%s: note %q does not say the real proxy is acted on", c.name, n)
				}
			}
		}
		if (notes == 1) != c.note || notes > 1 {
			t.Errorf("%s: %d LiteLLM redirect notes, want note=%t once:\n%s", c.name, notes, c.note, p.Format())
		}
	}
}

// TestDefaultEnvReadsTheLabelOnce pins how the real Env takes WT_MODEL_LABEL:
// a good value becomes Env.Label, a refused one leaves LabelErr set and a
// Launchd seam that refuses with it (unavailable, every call an error), and
// the RealHome seam answers nothing in a test binary. It matters because
// DefaultEnv is the one place the variable is read; every path after it gets
// the label as a value.
func TestDefaultEnvReadsTheLabelOnce(t *testing.T) {
	if env := DefaultEnv(); env.Label != "" || env.LabelErr != nil || env.ServeLabel() != AgentLabel {
		t.Errorf("unset: Label %q err %v, want the default", env.Label, env.LabelErr)
	}
	if home, err := DefaultEnv().RealHome(); err == nil || home != "" {
		t.Errorf("RealHome in a test binary = %q, %v; want an error", home, err)
	}
	t.Setenv(LabelEnv, lbScratch)
	if env := DefaultEnv(); env.Label != lbScratch || env.LabelErr != nil || env.ServeLabel() != lbScratch {
		t.Errorf("scratch: Label %q err %v", env.Label, env.LabelErr)
	}
	t.Setenv(LabelEnv, litellm.ProxyLabel)
	env := DefaultEnv()
	if env.LabelErr == nil || env.Label != "" || env.Launchd.Available() {
		t.Fatalf("LiteLLM label: Label %q err %v available %t, want refused", env.Label, env.LabelErr, env.Launchd.Available())
	}
	ctx := context.Background()
	if _, err := env.Launchd.Print(ctx, AgentLabel); !errors.Is(err, env.LabelErr) {
		t.Errorf("Print under a refused label: %v", err)
	}
	for name, err := range map[string]error{
		"Bootstrap": env.Launchd.Bootstrap(ctx, "/x.plist"),
		"Bootout":   env.Launchd.Bootout(ctx, AgentLabel),
		"Kickstart": env.Launchd.Kickstart(ctx, AgentLabel, true),
	} {
		if !errors.Is(err, env.LabelErr) {
			t.Errorf("%s under a refused label: %v", name, err)
		}
	}
}
