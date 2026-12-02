package modeleditor

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modeladmin"
	"github.com/ohanaverse/local-ai-setup/wt/internal/scores"
	"github.com/ohanaverse/local-ai-setup/wt/internal/windows"
)

// reviewNow is the review machine's clock; openrouter/big was priced five
// days before it.
var reviewNow = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// aliasReviewRegistry is aliasTabRegistry plus prices and a subscription
// model, for the targets screen's display tests: openrouter/big priced flat
// 0.60/2.20 five days before reviewNow, openrouter/small flat 0.10/0.40 and a
// time_prices row, a claude-subscription model with a subscription price,
// openrouter/spare in no alias, alias/review (big:1, small:2, unknown:3, its
// own window 262144, so small's 131072 is below it) and alias/sub (the
// subscription model).
var aliasReviewRegistry = func() string {
	reg := aliasTabRegistry
	replace := func(old, new string) {
		next := strings.Replace(reg, old, new, 1)
		if next == reg {
			panic("aliasReviewRegistry: fixture text not found: " + old)
		}
		reg = next
	}
	replace("model_name = \"org/big\"\ntags = []\ncontext_window = 262144\n",
		"model_name = \"org/big\"\ntags = []\ncontext_window = 262144\npricing_updated_at = \"2026-11-26T09:00:00Z\"\n\n[models.cost]\ninput_price_per_million = 0.6\noutput_price_per_million = 2.2\n")
	replace("model_name = \"org/small\"\ntags = []\ncontext_window = 131072\n",
		"model_name = \"org/small\"\ntags = []\ncontext_window = 131072\n\n[models.cost]\ninput_price_per_million = 0.1\noutput_price_per_million = 0.4\n\n[[models.cost.time_prices]]\ntimezone = \"UTC\"\noutput_price_per_million = 0.2\nwindows = [{ days = [\"sat\", \"sun\"], start = \"00:00\", end = \"24:00\" }]\n")
	return reg + `
[[providers]]
id = "claude-subscription"
name = "Claude subscription"
location = "cloud"
protocols = ["anthropic"]

[providers.auth]
type = "client-login"

[[models]]
id = "claude-opus-5-5"
family = "claude"
provider_id = "claude-subscription"
model_name = "claude-opus-5-5"
tags = []
context_window = 1000000

[models.cost]
subscription_price = 20
subscription_period = "month"

[[models]]
id = "openrouter/spare"
family = "f"
provider_id = "openrouter"
model_name = "org/spare"
tags = []

[[aliases]]
id = "alias/review"
targets = [
    { model = "openrouter/big", order = 1 },
    { model = "openrouter/small", order = 2 },
    { model = "openrouter/unknown", order = 3 },
]
context_window = 262144

[[aliases]]
id = "alias/sub"
targets = [
    { model = "claude-opus-5-5", order = 1 },
]
`
}()

// reviewJoiner scores openrouter/big only, S44/standard/high, as a loaded
// scoring file would, without reading one.
func reviewJoiner(providerID, modelName string) scores.Joined {
	if modelName == "org/big" {
		return scores.Joined{Matched: true, Scored: true, Entry: scores.Entry{Display: "S44", Label: "standard", Confidence: "high"}}
	}
	return scores.Joined{}
}

func reviewMachine() *aliasMachine {
	am := defaultAliasMachine()
	am.joiner, am.now = reviewJoiner, reviewNow
	return am
}

// openTargets selects id on the list and opens its targets screen with t.
func openTargets(t *testing.T, m *model, id string) *model {
	t.Helper()
	m = selectAlias(t, m, id)
	m = press(t, m, "t")
	if m.aliases.phase != aliasesTargets || m.aliases.targetsID != id {
		t.Fatalf("t on %s should open its targets screen: phase = %d, targetsID = %q\n%s", id, m.aliases.phase, m.aliases.targetsID, m.View())
	}
	return m
}

// targetCells cuts every table row of view at the header words' offsets:
// model id (trimmed, as drawn) -> header word -> the cell, trimmed. The
// header is the line that holds ORD, MODEL and TIER.
func targetCells(t *testing.T, view string) map[string]map[string]string {
	t.Helper()
	lines := strings.Split(ansi.Strip(view), "\n")
	head := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "ORD") && strings.Contains(l, "MODEL") && strings.Contains(l, "TIER") {
			head = i
			break
		}
	}
	if head < 0 {
		t.Fatalf("no table header in the view:\n%s", view)
	}
	header := []rune(lines[head])
	type col struct {
		word  string
		start int
	}
	var cols []col
	for _, w := range strings.Fields(string(header)) {
		cols = append(cols, col{w, strings.Index(string(header), w)})
	}
	// Byte offsets into an ASCII header are rune offsets.
	out := map[string]map[string]string{}
	for _, l := range lines[head+1:] {
		row := []rune(l)
		if len(row) == 0 || row[0] < '0' || row[0] > '9' {
			continue
		}
		cells := map[string]string{}
		for i, c := range cols {
			end := len(row)
			if i+1 < len(cols) {
				end = min(cols[i+1].start, len(row))
			}
			if c.start < len(row) {
				cells[c.word] = strings.TrimSpace(string(row[c.start:end]))
			}
		}
		out[cells["MODEL"]] = cells
	}
	return out
}

// TestTargetsScreenShowsTheReviewColumns pins the targets screen's table at
// 120x24, read cell by cell under its header: the tier from the scores, the
// flat prices (a * for a time-priced model), how long ago the prices were
// stamped, "-" for whatever a row does not have, and a subscription model's
// price in place of the per-million pair. These are what an operator weighs
// when ordering or replacing a target.
func TestTargetsScreenShowsTheReviewColumns(t *testing.T) {
	tm := newTabMachine(t, aliasReviewRegistry)
	m := aliasEditor(t, tm, reviewMachine(), 120, 24)
	if m.aliases.loadErr != "" {
		t.Fatalf("fixture: %s", m.aliases.loadErr)
	}
	m = openTargets(t, m, "alias/review")
	view := ansi.Strip(m.View())
	headers := 0
	for _, line := range strings.Split(view, "\n") {
		if strings.HasPrefix(line, "ORD") {
			headers++
			if got := strings.Join(strings.Fields(line), " "); got != "ORD MODEL TIER CONF IN/OUT PRICED WINDOW" {
				t.Errorf("header words = %q", got)
			}
		}
	}
	if headers != 1 {
		t.Fatalf("want one header line, got %d:\n%s", headers, view)
	}
	cells := targetCells(t, view)
	want := map[string]map[string]string{
		"openrouter/big":     {"ORD": "1", "TIER": "S44", "CONF": "high", "IN/OUT": "0.60/2.20", "PRICED": "5d", "WINDOW": "262144"},
		"openrouter/small":   {"ORD": "2", "TIER": "-", "CONF": "-", "IN/OUT": "0.10/0.40*", "PRICED": "-", "WINDOW": "131072!"},
		"openrouter/unknown": {"ORD": "3", "TIER": "-", "CONF": "-", "IN/OUT": "-/-", "PRICED": "-", "WINDOW": "262144*"},
	}
	for id, cols := range want {
		row, ok := cells[id]
		if !ok {
			t.Errorf("no row for %s:\n%s", id, view)
			continue
		}
		for col, w := range cols {
			if row[col] != w {
				t.Errorf("%s %s = %q, want %q", id, col, row[col], w)
			}
		}
	}
	// The subscription model's IN/OUT is its subscription price.
	m = press(t, m, "esc")
	m = openTargets(t, m, "alias/sub")
	view = ansi.Strip(m.View())
	if got := targetCells(t, view)["claude-opus-5-5"]["IN/OUT"]; got != "sub 20.00" {
		t.Errorf("subscription IN/OUT = %q, want %q:\n%s", got, "sub 20.00", view)
	}
	if v := flatView(m.View()); !strings.Contains(v, "subscription 20.00") {
		t.Errorf("the detail should carry the subscription price:\n%s", m.View())
	}
}

// TestTargetCells pins the two cell functions directly: no flat price reads
// "-/-", a time-priced model appends "*", a subscription price stands in for
// the pair, and a model with no pricing stamp reads "-" (else days, or hours
// under a day). A wrong cell would show a price or an age nobody recorded.
func TestTargetCells(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for name, c := range map[string]struct {
		r    modeladmin.TargetReview
		want string
	}{
		"no prices":        {modeladmin.TargetReview{}, "-/-"},
		"both":             {modeladmin.TargetReview{Input: f(0.6), Output: f(2.2)}, "0.60/2.20"},
		"input only":       {modeladmin.TargetReview{Input: f(1)}, "1.00/-"},
		"time priced":      {modeladmin.TargetReview{Input: f(0.1), Output: f(0.4), TimePriced: true}, "0.10/0.40*"},
		"subscription":     {modeladmin.TargetReview{Subscription: f(20), Input: f(1), Output: f(2)}, "sub 20.00"},
		"time priced only": {modeladmin.TargetReview{TimePriced: true}, "-/-*"},
	} {
		if got := priceCell(c.r); got != c.want {
			t.Errorf("priceCell %s = %q, want %q", name, got, c.want)
		}
	}
	now := reviewNow
	for name, c := range map[string]struct {
		r    modeladmin.TargetReview
		want string
	}{
		"no stamp":    {modeladmin.TargetReview{PricedAt: now.Add(-48 * time.Hour)}, "-"},
		"five days":   {modeladmin.TargetReview{PricedAt: now.Add(-5*24*time.Hour - time.Hour), HasPricedAt: true}, "5d"},
		"three hours": {modeladmin.TargetReview{PricedAt: now.Add(-3*time.Hour - time.Minute), HasPricedAt: true}, "3h"},
		"future":      {modeladmin.TargetReview{PricedAt: now.Add(time.Hour), HasPricedAt: true}, "0h"},
	} {
		if got := pricedCell(c.r, now); got != c.want {
			t.Errorf("pricedCell %s = %q, want %q", name, got, c.want)
		}
	}
	if got := targetWindowCell(modeladmin.TargetReview{Known: true, Window: windows.Window{Tokens: 262144, Source: windows.SourceDefault}}); got != "262144*" {
		t.Errorf("default window cell = %q", got)
	}
	if got := targetWindowCell(modeladmin.TargetReview{Known: true, Window: windows.Window{Tokens: 131072, Source: windows.SourceSet}, BelowAlias: true}); got != "131072!" {
		t.Errorf("below window cell = %q", got)
	}
	if got := targetWindowCell(modeladmin.TargetReview{}); got != "-" {
		t.Errorf("unknown model's window cell = %q", got)
	}
}

// TestTargetsScreenFlagsATargetBelowTheAliasWindow pins the "!" on a target
// whose window is smaller than the alias's, and the detail that says so in
// words when it is selected: a session launched on the alias can be routed to
// a target that cannot hold its whole window.
func TestTargetsScreenFlagsATargetBelowTheAliasWindow(t *testing.T) {
	tm := newTabMachine(t, aliasReviewRegistry)
	m := aliasEditor(t, tm, reviewMachine(), 120, 24)
	m = openTargets(t, m, "alias/review")
	cells := targetCells(t, m.View())
	if got := cells["openrouter/small"]["WINDOW"]; got != "131072!" {
		t.Errorf("small's WINDOW = %q, want 131072!", got)
	}
	if got := cells["openrouter/big"]["WINDOW"]; strings.Contains(got, "!") {
		t.Errorf("big is not below the alias window: %q", got)
	}
	if v := flatView(m.View()); strings.Contains(v, "below the alias window") {
		t.Errorf("big is selected: no below-window detail:\n%s", m.View())
	}
	m = press(t, m, "down")
	v := flatView(m.View())
	if !strings.Contains(v, "below the alias window") || !strings.Contains(v, "window 131072") {
		t.Errorf("with small selected the detail should say it is below the alias window:\n%s", m.View())
	}
	if !strings.Contains(v, "alias/review · window 262144 (set)") {
		t.Errorf("the detail should name the alias and its window with its source:\n%s", m.View())
	}
}

// TestTargetsScreenOpensWithoutScores pins the screen with no scores: a nil
// joiner and a note say why, the screen still opens, every TIER cell is "-"
// and the note is one dim line with the "scores: " prefix added once. A
// missing scoring file must not stop the operator reviewing prices and
// windows.
func TestTargetsScreenOpensWithoutScores(t *testing.T) {
	tm := newTabMachine(t, aliasReviewRegistry)
	am := defaultAliasMachine()
	am.now, am.scoresNote = reviewNow, "file missing"
	m := aliasEditor(t, tm, am, 120, 24)
	m = openTargets(t, m, "alias/review")
	cells := targetCells(t, m.View())
	if len(cells) != 3 {
		t.Fatalf("want three rows, got %v:\n%s", cells, m.View())
	}
	for id, row := range cells {
		if row["TIER"] != "-" {
			t.Errorf("%s TIER = %q with no scores", id, row["TIER"])
		}
	}
	view := ansi.Strip(m.View())
	if n := strings.Count(view, "scores: file missing"); n != 1 || strings.Contains(view, "scores: scores:") {
		t.Errorf("want one line `scores: file missing` (got %d):\n%s", n, view)
	}
}

// TestTargetsScreenRefusesARedirectAndAMalformedAlias pins t on an alias whose
// targets cannot be reviewed there: a redirect names the alias to open
// instead, a malformed alias says why and how to repair it. Neither opens
// the screen.
func TestTargetsScreenRefusesARedirectAndAMalformedAlias(t *testing.T) {
	reg := aliasReviewRegistry + `
[[aliases]]
id = "alias/old"
redirect_to = "alias/review"

[[aliases]]
id = "alias/badtarget"
targets = [{ model = "openrouter/big", weight = 2 }]
`
	tm := newTabMachine(t, reg)
	m := aliasEditor(t, tm, reviewMachine(), 140, 24)
	m = selectAlias(t, m, "alias/old")
	m = press(t, m, "t")
	if m.aliases.phase != aliasesList || m.aliases.targetsID != "" {
		t.Errorf("t on a redirect must not open the screen: phase = %d", m.aliases.phase)
	}
	if v := flatView(m.View()); !strings.Contains(v, "alias/old is a redirect to alias/review: open that one") {
		t.Errorf("redirect refusal:\n%s", m.View())
	}
	m = selectAlias(t, m, "alias/badtarget")
	m = press(t, m, "t")
	if m.aliases.phase != aliasesList || m.aliases.targetsID != "" {
		t.Errorf("t on a malformed alias must not open the screen: phase = %d", m.aliases.phase)
	}
	v := flatView(m.View())
	if !strings.Contains(v, "alias/badtarget is malformed (") || !strings.Contains(v, "): open it with enter to repair it") {
		t.Errorf("malformed refusal:\n%s", m.View())
	}
}

// TestTargetsScreenKeysMoveEscAndQuit pins the screen's keys: up and down
// (and j/k) move the selected target, esc goes back to the list on the same
// alias, q quits, tab switches tab, a/x/m change nothing yet, and while a
// write is out only q and ctrl+c act (the quit is held until it reports).
func TestTargetsScreenKeysMoveEscAndQuit(t *testing.T) {
	tm := newTabMachine(t, aliasReviewRegistry)
	m := aliasEditor(t, tm, reviewMachine(), 120, 24)
	m = openTargets(t, m, "alias/review")
	sel := func() string {
		r, _ := m.selectedTarget()
		return r.Model
	}
	if sel() != "openrouter/big" {
		t.Fatalf("the screen opens on the first target, got %q", sel())
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "a add · x remove · m move · r refresh · esc back · q quit") {
		t.Errorf("hints:\n%s", v)
	}
	m = press(t, m, "down")
	if sel() != "openrouter/small" {
		t.Errorf("down: %q", sel())
	}
	m = press(t, m, "j")
	if sel() != "openrouter/unknown" {
		t.Errorf("j: %q", sel())
	}
	m = press(t, m, "k", "up")
	if sel() != "openrouter/big" {
		t.Errorf("k, up: %q", sel())
	}
	m = press(t, m, "a", "x", "m")
	if m.aliases.phase != aliasesTargets || tm.text(t) != aliasReviewRegistry {
		t.Errorf("a, x and m must change nothing yet: phase = %d", m.aliases.phase)
	}
	m = press(t, m, "esc")
	if m.aliases.phase != aliasesList || m.aliases.targetsID != "" {
		t.Errorf("esc should go back to the list: phase = %d", m.aliases.phase)
	}
	if v, ok := m.selectedAlias(); !ok || v.ID != "alias/review" {
		t.Errorf("the list cursor should stay on alias/review, got %q", v.ID)
	}
	m = press(t, m, "t")
	next, cmd := m.Update(keyMsg("q"))
	m = next.(*model)
	if !isQuit(cmd) {
		t.Error("q should quit from the targets screen")
	}
	// tab switches tab; the screen is still there on the way back.
	m = aliasEditor(t, tm, reviewMachine(), 120, 24)
	m = openTargets(t, m, "alias/review")
	next, _ = m.Update(keyMsg("tab"))
	m = next.(*model)
	if m.tab != TabSetup {
		t.Errorf("tab should switch to the Setup tab, tab = %d", m.tab)
	}
	m.tab = TabAliases
	if m.aliases.phase != aliasesTargets || !strings.Contains(ansi.Strip(m.View()), "ORD") {
		t.Errorf("back on the tab, the targets screen should still show:\n%s", m.View())
	}
	// While a write is out: every key but q and ctrl+c is ignored, and q is
	// held, with the notice on the screen.
	m.aliases.busy, m.aliases.writing = true, true
	m = press(t, m, "down", "esc", "r")
	if m.aliases.phase != aliasesTargets || sel() != "openrouter/big" {
		t.Errorf("keys while writing must be ignored: phase = %d, selected %q", m.aliases.phase, sel())
	}
	next, cmd = m.Update(keyMsg("q"))
	m = next.(*model)
	if cmd != nil || !m.quitPending || !strings.Contains(m.View(), "quitting when the registry write is done") {
		t.Errorf("q while writing should be held:\n%s", m.View())
	}
	// While a read is out: r, a, x and m say the tab is busy.
	m.aliases.writing, m.quitPending, m.aliases.status = false, false, ""
	for _, k := range []string{"r", "a", "x", "m"} {
		m.aliases.status = ""
		next, _ = m.Update(keyMsg(k))
		m = next.(*model)
		if m.aliases.status != aliasesReading {
			t.Errorf("%s while busy: status = %q, want %q", k, m.aliases.status, aliasesReading)
		}
	}
}

// TestTargetsScreenFallsBackWhenTheAliasVanishes pins the re-read while the
// screen is open: the table is built again from al.targetsID, and when
// another program has removed the alias, or made it a redirect, the screen
// goes back to the list and says why, instead of reviewing targets that are
// no longer there.
func TestTargetsScreenFallsBackWhenTheAliasVanishes(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"removed":    {`id = "alias/review"`, `id = "alias/elsewhere"`, "alias/review was removed"},
		"a redirect": {"[[aliases]]\nid = \"alias/review\"\ntargets = [\n    { model = \"openrouter/big\", order = 1 },\n    { model = \"openrouter/small\", order = 2 },\n    { model = \"openrouter/unknown\", order = 3 },\n]\ncontext_window = 262144\n", "[[aliases]]\nid = \"alias/review\"\nredirect_to = \"alias/main\"\n", "alias/review is now a redirect"},
	} {
		tm := newTabMachine(t, aliasReviewRegistry)
		m := aliasEditor(t, tm, reviewMachine(), 120, 24)
		m = openTargets(t, m, "alias/review")
		changed := strings.Replace(aliasReviewRegistry, c.old, c.new, 1)
		if changed == aliasReviewRegistry {
			t.Fatalf("%s: fixture text not found", name)
		}
		writeFileT(t, tm.registry, changed)
		m = press(t, m, "r")
		if m.aliases.phase != aliasesList || m.aliases.targetsID != "" {
			t.Errorf("%s: want the list, phase = %d, targetsID = %q", name, m.aliases.phase, m.aliases.targetsID)
		}
		if v := flatView(m.View()); !strings.Contains(v, c.want) || !strings.Contains(v, "ALIAS") {
			t.Errorf("%s: want the list with %q:\n%s", name, c.want, m.View())
		}
	}
	// A re-read that finds the alias keeps the screen, on the same target.
	tm := newTabMachine(t, aliasReviewRegistry)
	m := aliasEditor(t, tm, reviewMachine(), 120, 24)
	m = openTargets(t, m, "alias/review")
	m = press(t, m, "down", "r")
	if r, _ := m.selectedTarget(); m.aliases.phase != aliasesTargets || r.Model != "openrouter/small" {
		t.Errorf("r should keep the screen on openrouter/small: phase = %d, selected %q", m.aliases.phase, r.Model)
	}
}

// longTargetID is a 90-character model id, longer than a 40-column terminal.
var longTargetID = "openrouter/" + strings.Repeat("l", 79)

// fitReviewRegistry is aliasReviewRegistry plus the 90-character model, a
// model whose id carries a terminal escape, and alias/long over them and
// openrouter/small with its own window 262144.
var fitReviewRegistry = aliasReviewRegistry + `
[[models]]
id = "` + longTargetID + `"
family = "f"
provider_id = "openrouter"
model_name = "org/long"
tags = []
context_window = 262144

[[models]]
id = "openrouter/evil\u001b[31m"
family = "f"
provider_id = "openrouter"
model_name = "org/evil"
tags = []
context_window = 262144

[[aliases]]
id = "alias/long"
targets = [
    { model = "` + longTargetID + `", order = 1 },
    { model = "openrouter/small", order = 2 },
    { model = "openrouter/evil\u001b[31m", order = 3 },
]
context_window = 262144
`

// TestTargetsScreenFitsTheTerminal measures the screen at 40/80/120 columns
// by 12/24/50 rows: never taller or wider than the terminal, ORD, MODEL and
// TIER always there, a 90-character id cut in its row (its TIER cell still
// shown) and whole in the detail, the below-window detail kept when the
// WINDOW column is dropped, and an escape sequence in an id never drawn.
func TestTargetsScreenFitsTheTerminal(t *testing.T) {
	tm := newTabMachine(t, fitReviewRegistry)
	for _, sz := range tabSizes {
		w, h := sz[0], sz[1]
		am := reviewMachine()
		am.scoresNote = "catalog unreadable"
		am.joiner = func(providerID, modelName string) scores.Joined {
			if modelName == "org/long" {
				return scores.Joined{Matched: true, Scored: true, Entry: scores.Entry{Display: "S12", Label: "standard", Confidence: "high"}}
			}
			return reviewJoiner(providerID, modelName)
		}
		m := aliasEditor(t, tm, am, w, h)
		m = openTargets(t, m, "alias/review")
		assertFits(t, "alias/review", m.View(), w, h)
		m = press(t, m, "esc")
		m = openTargets(t, m, "alias/long")
		name := "alias/long"
		assertFits(t, name, m.View(), w, h)
		view := ansi.Strip(m.View())
		header := ""
		for _, l := range strings.Split(view, "\n") {
			if strings.HasPrefix(l, "ORD") {
				header = l
			}
		}
		for _, col := range []string{"ORD", "MODEL", "TIER"} {
			if !strings.Contains(header, col) {
				t.Errorf("%dx%d: %s is never dropped: %q\n%s", w, h, col, header, view)
			}
		}
		if got := targetCells(t, view); len(got) == 0 || func() bool {
			for _, row := range got {
				if row["ORD"] == "1" {
					return row["TIER"] != "S12"
				}
			}
			return true
		}() {
			t.Errorf("%dx%d: the long id's row should show its TIER cell S12: %v\n%s", w, h, got, view)
		}
		if !strings.Contains(flat(view), longTargetID) {
			t.Errorf("%dx%d: the detail should show the whole id:\n%s", w, h, view)
		}
		if w == 40 && strings.Contains(header, "WINDOW") {
			t.Errorf("40 columns should drop WINDOW: %q", header)
		}
		m = press(t, m, "down")
		assertFits(t, name+", small selected", m.View(), w, h)
		if v := flatView(m.View()); !strings.Contains(v, "below the alias window") {
			t.Errorf("%dx%d: the below-window detail should survive:\n%s", w, h, m.View())
		}
		m = press(t, m, "down")
		assertFits(t, name+", evil selected", m.View(), w, h)
		if strings.Contains(m.View(), "\x1b[31m") {
			t.Errorf("%dx%d: an escape in an id reached the view: %q", w, h, m.View())
		}
		// A status taller than the screen still fits.
		m.aliases.status = strings.Repeat("not saved: a long refusal ", 30)
		m = send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
		assertFits(t, name+", long status", m.View(), w, h)
	}
}
