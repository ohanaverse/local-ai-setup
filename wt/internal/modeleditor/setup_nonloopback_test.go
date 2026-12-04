package modeleditor

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelsetup"
)

// nonLoopbackEditor is setupEditor opened as `wt-model setup --listen
// 0.0.0.0:8787 --allow-non-loopback` opens it.
func nonLoopbackEditor(t *testing.T, sm *setupMachine) *model {
	t.Helper()
	m := newModel(testTheme(), &config.Config{}, nil)
	m.home = testUserHome
	scratchConfigHome(t)
	m.opts = Options{StartTab: TabSetup, Setup: sm.deps(), Models: quietModels(),
		SetupListen: "0.0.0.0:8787", AllowNonLoopback: true}
	m.tab = TabSetup
	m = send(t, m, tea.WindowSizeMsg{Width: 120, Height: 50})
	return runCmd(t, m, m.Init())
}

// TestSetupTabCarriesTheNonLoopbackOptInIntoThePlan pins the tab's half of
// the opt-in: --listen's address fills the listen field in place of the
// agent's, the read before the plan looks at its port, and the plan is asked
// with that address and the acknowledgement; the tab opened without the
// flags asks with the agent's address and no acknowledgement, so the
// default refusal stands.
func TestSetupTabCarriesTheNonLoopbackOptInIntoThePlan(t *testing.T) {
	st := fullState()
	st.Agent.Listen = "127.0.0.1:8787"
	sm := &setupMachine{states: []modelsetup.State{st}}
	m := nonLoopbackEditor(t, sm)
	if got := m.setup.fields[sfListen].Value(); got != "0.0.0.0:8787" {
		t.Fatalf("listen field = %q, want --listen's 0.0.0.0:8787", got)
	}
	keys(t, m, "a")
	if sm.plans != 1 || sm.desired[0].Listen != "0.0.0.0:8787" || !sm.desired[0].AllowNonLoopback {
		t.Fatalf("plans %d, desired %+v: want listen 0.0.0.0:8787 with the acknowledgement", sm.plans, sm.desired)
	}
	if sm.opts[len(sm.opts)-1].ListenPort != 8787 {
		t.Errorf("the read before the plan looked at port %d, want 8787", sm.opts[len(sm.opts)-1].ListenPort)
	}

	plain := &setupMachine{states: []modelsetup.State{st}}
	keys(t, setupEditor(t, plain, 120, 50), "a")
	if plain.plans != 1 || plain.desired[0].Listen != "127.0.0.1:8787" || plain.desired[0].AllowNonLoopback {
		t.Errorf("without the flags: desired %+v, want the agent's listen and no acknowledgement", plain.desired)
	}
}

// TestSetupTabShowsTheNonLoopbackWarningBeforeApply pins, through the real
// modelsetup.BuildPlan, that the confirm screen the opt-in reaches shows the
// warning above `Apply this plan? [y/N]` before anything is applied, and
// that the url the plan stores for this machine is the loopback one.
func TestSetupTabShowsTheNonLoopbackWarningBeforeApply(t *testing.T) {
	local := buildableLocal()
	local.LiteLLMPlist.HasMasterKey = true
	sm := &setupMachine{states: []modelsetup.State{local}, build: true}
	m := keys(t, nonLoopbackEditor(t, sm), "a")
	if m.setup.phase != setupConfirm || m.setup.prompt != promptApply {
		t.Fatalf("phase %d prompt %d status %q: want the plan's confirm", m.setup.phase, m.setup.prompt, m.setup.status)
	}
	if !strings.HasPrefix(m.setup.planText, "warning: wt-model will listen on 0.0.0.0:8787") {
		t.Errorf("plan text does not lead with the warning:\n%s", m.setup.planText)
	}
	view := flat(plain(m))
	for _, w := range []string{"reachablefromothermachinesoneveryinterfacethisMachas", "thetokenistheonlything", "plainHTTP", "afirewallmustrestrict", "Applythisplan?[y/N]"} {
		if !strings.Contains(view, w) {
			t.Errorf("confirm screen lacks %q:\n%s", w, plain(m))
		}
	}
	if m.setup.plan.Want.URL != "http://127.0.0.1:8787" {
		t.Errorf("stored url = %q, want http://127.0.0.1:8787", m.setup.plan.Want.URL)
	}
	if sm.applies != 0 {
		t.Errorf("applied %d times before the confirm", sm.applies)
	}
}
