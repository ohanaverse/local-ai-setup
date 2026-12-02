package modeleditor

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/ohanaverse/local-ai-setup/wt/internal/editorkit"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modeladmin"
	"github.com/ohanaverse/local-ai-setup/wt/internal/themes"
	"github.com/ohanaverse/local-ai-setup/wt/internal/tuilayout"
)

// The Aliases tab's targets screen (#806): one alias's targets (al.targetsID)
// as a table, with the tier, the prices and the window an operator weighs
// when ordering or replacing a target. It is read-only here: a, x and m are
// in its hints for the edits, which come with the prompt.

// The targets screen's columns, left to right.
const (
	tcOrd = iota
	tcModel
	tcTier
	tcConf
	tcPrice
	tcPriced
	tcWindow
)

// targetsDropOrder is what a narrow terminal gives up, first to go first.
// ORD, MODEL and TIER are never dropped; the detail block under the table
// carries what the others held for the selected target.
var targetsDropOrder = []int{tcPriced, tcConf, tcPrice, tcWindow}

// targetsMinModel is the narrowest the MODEL column is ever cut to.
const targetsMinModel = 12

// targetsScreen is the targets screen's table, built from the last read by
// buildTargets.
type targetsScreen struct {
	list list.Model
	// cols is nil until a table is built.
	cols *tuilayout.Columns
	// modelWidth is the longest model id, the MODEL column's width when
	// nothing is cut.
	modelWidth int
}

// targetRow adapts a target review to a table row.
type targetRow struct {
	review modeladmin.TargetReview
	// model is the id as drawn (visible).
	model string
	cells []string
	cols  *tuilayout.Columns
}

func (r targetRow) FilterValue() string              { return r.review.Model }
func (r targetRow) Description() string              { return "" }
func (r targetRow) TableColumns() *tuilayout.Columns { return r.cols }

// Title is the row's line; the MODEL cell is drawn at the column's width of
// the moment, so a resize rebuilds nothing.
func (r targetRow) Title() string {
	cells := slices.Clone(r.cells)
	w := r.cols.Widths[tcModel]
	cells[tcModel] = tuilayout.PadRunes(endCut(r.model, w), w)
	return r.cols.Line(cells)
}

// money is a price to two decimals.
func money(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }

// moneyOr is a price to two decimals, or "-" when it is absent.
func moneyOr(p *float64) string {
	if p == nil {
		return "-"
	}
	return money(*p)
}

// priceCell is the IN/OUT cell: the input and output prices per million to
// two decimals ("-" for an absent one), "*" after them when a time_prices row
// also applies at some hours; a subscription model's subscription price
// instead.
func priceCell(r modeladmin.TargetReview) string {
	if r.Subscription != nil {
		return "sub " + money(*r.Subscription)
	}
	s := moneyOr(r.Input) + "/" + moneyOr(r.Output)
	if r.TimePriced {
		s += "*"
	}
	return s
}

// pricedCell is the PRICED cell: how long before now the prices were stamped
// (pricing_updated_at), in whole days, or in whole hours under a day; "-"
// when the registry has no stamp. A stamp after now reads 0h.
func pricedCell(r modeladmin.TargetReview, now time.Time) string {
	if !r.HasPricedAt {
		return "-"
	}
	age := max(now.Sub(r.PricedAt), 0)
	if age >= 24*time.Hour {
		return strconv.Itoa(int(age/(24*time.Hour))) + "d"
	}
	return strconv.Itoa(int(age/time.Hour)) + "h"
}

// targetWindowCell is the WINDOW cell: the model's window with the default's
// "*", then "!" when it is below the alias's window; "-" for a target the
// registry has no model for.
func targetWindowCell(r modeladmin.TargetReview) string {
	if !r.Known {
		return "-"
	}
	s := modeladmin.WindowMarked(r.Window.Tokens, r.Window.Source)
	if r.BelowAlias {
		s += "!"
	}
	return s
}

func buildTargetsList(theme themes.Theme, reviews []modeladmin.TargetReview, now time.Time) (list.Model, *tuilayout.Columns, int) {
	heads := []string{"ORD", "MODEL", "TIER", "CONF", "IN/OUT", "PRICED", "WINDOW"}
	widths := make([]int, len(heads))
	for i, h := range heads {
		widths[i] = len(h)
	}
	rows := make([][]string, len(reviews))
	models := make([]string, len(reviews))
	for i, r := range reviews {
		models[i] = visible(r.Model)
		rows[i] = []string{strconv.Itoa(r.Order), "", visible(r.Score), visible(dash(r.Confidence)), priceCell(r), pricedCell(r, now), targetWindowCell(r)}
		for c, cell := range rows[i] {
			widths[c] = tuilayout.MaxRunes(widths[c], cell)
		}
		widths[tcModel] = tuilayout.MaxRunes(widths[tcModel], models[i])
	}
	padded := make([]string, len(heads))
	for i, h := range heads {
		padded[i] = tuilayout.PadRunes(h, widths[i])
	}
	padded[tcWindow] = heads[tcWindow]
	cols := tuilayout.NewColumns(padded, widths, 0, targetsDropOrder)
	items := make([]list.Item, len(reviews))
	for i, r := range reviews {
		cells := make([]string, len(heads))
		for c, cell := range rows[i] {
			if c == tcWindow {
				cells[c] = cell
				continue
			}
			cells[c] = tuilayout.PadRunes(cell, widths[c])
		}
		items[i] = targetRow{review: r, model: models[i], cells: cells, cols: cols}
	}
	delegate := themes.ListDelegate(theme)
	delegate.ShowDescription = false
	delegate.SetSpacing(0)
	l := list.New(items, delegate, 0, 0)
	l.Title = cols.Header()
	tuilayout.StyleTableTitle(&l, theme.Token(themes.TokenDim))
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	// No filter: an alias holds a handful of targets.
	l.SetFilteringEnabled(false)
	l.DisableQuitKeybindings()
	return l, cols, widths[tcModel]
}

// aliasesNow is the tab's clock: the one the last read carried.
func (m *model) aliasesNow() time.Time {
	if m.aliases.now == nil {
		return time.Now()
	}
	return m.aliases.now()
}

// selectedTarget is the target under the targets screen's cursor.
func (m *model) selectedTarget() (modeladmin.TargetReview, bool) {
	if m.aliases.tg.cols == nil {
		return modeladmin.TargetReview{}, false
	}
	it, ok := m.aliases.tg.list.SelectedItem().(targetRow)
	return it.review, ok
}

// buildTargets builds the targets table of al.targetsID from the last read,
// keeping the cursor on the same model when it is still a target.
func (m *model) buildTargets() {
	al := &m.aliases
	keep := ""
	if r, ok := m.selectedTarget(); ok {
		keep = r.Model
	}
	reviews := modeladmin.TargetReviews(al.cfg, al.targetsID, al.joiner)
	al.tg.list, al.tg.cols, al.tg.modelWidth = buildTargetsList(m.theme, reviews, m.aliasesNow())
	for i, it := range al.tg.list.Items() {
		if it.(targetRow).review.Model == keep {
			al.tg.list.Select(i)
			break
		}
	}
}

// openTargets opens the targets screen of the alias under the list's cursor,
// or says in the status why it cannot: a redirect has no targets of its own,
// and a malformed alias is repaired on the form first.
func (m *model) openTargets() {
	al := &m.aliases
	v, ok := m.selectedAlias()
	if !ok {
		return
	}
	if why := m.targetsRefusal(v.ID, false); why != "" {
		al.status = why
		return
	}
	al.tg = targetsScreen{}
	al.phase, al.targetsID, al.promptErr = aliasesTargets, v.ID, ""
	m.buildTargets()
}

// targetsRefusal is why the targets screen cannot show id ("" when it can).
// reread words it for a screen that was open when a read found the alias
// changed.
func (m *model) targetsRefusal(id string, reread bool) string {
	al := &m.aliases
	a, ok := al.cfg.AliasByID(id)
	name := visible(id)
	switch {
	case !ok && al.loadErr != "":
		return name + " could not be read"
	case !ok:
		return name + " was removed"
	case a.RedirectTo != "" && reread:
		return name + " is now a redirect to " + visible(a.RedirectTo)
	case a.RedirectTo != "":
		return name + " is a redirect to " + visible(a.RedirectTo) + ": open that one"
	case a.Malformed != "":
		return name + " is malformed (" + visible(a.Malformed) + "): open it with enter to repair it"
	case len(al.cfg.AliasTargets(a)) == 0:
		return name + " has no targets"
	}
	return ""
}

// overTargets is true for the screens about al.targetsID: the targets screen
// and the prompt and sync screens drawn from it.
func overTargets(p aliasesPhase) bool {
	switch p {
	case aliasesTargets, aliasesPrompt, aliasesSyncPick, aliasesSyncDiff:
		return true
	}
	return false
}

// refreshTargets takes a read while a screen about al.targetsID is open: the
// table is built again, or, when the alias is gone, now a redirect, malformed
// or without targets, the tab goes back to the list with the cursor on it
// and the reason in the status (after whatever the status already said, such
// as the write's refusal that found it gone).
func (m *model) refreshTargets() {
	al := &m.aliases
	why := m.targetsRefusal(al.targetsID, true)
	if why == "" {
		m.buildTargets()
		return
	}
	id := al.targetsID
	al.phase, al.targetsID, al.promptErr, al.tg = aliasesList, "", "", targetsScreen{}
	for i, it := range al.list.Items() {
		if it.(aliasRow).view.ID == id {
			al.list.Select(i)
			break
		}
	}
	if al.status == "" {
		al.status = why
	} else {
		al.status += "\n" + why
	}
}

// targetsHints are the targets screen's key hints, fullest first.
var targetsHints = []string{
	"a add · x remove · m move · r refresh · esc back · q quit",
	"a · x · m · r · esc back · q quit",
}

// targetsPart is one block of the detail under the targets table; drop is
// its place in what a short terminal gives up, lowest first.
type targetsPart struct {
	drop  int
	lines []string
}

// targetsDetail is the block under the table, in the order drawn: the alias
// and its window with its source; the selected target's whole id, its tier's
// label and confidence; its window (with the default's "*") and whether it is
// below the alias's; its price; its pricing stamp; and the line saying why
// scores are unavailable. Each carries what a dropped column held. A short
// terminal gives up the alias line first, then the scores line, the stamp,
// the price, the window, and the id last.
func (m *model) targetsDetail(now time.Time) []targetsPart {
	al := &m.aliases
	w := m.width
	var parts []targetsPart
	if i := slices.IndexFunc(al.views, func(v modeladmin.AliasView) bool { return v.ID == al.targetsID }); i >= 0 {
		v := al.views[i]
		window := "window unknown"
		if v.Context > 0 {
			window = "window " + modeladmin.WindowText(v.Context) + " (" + string(v.ContextSource) + ")"
		}
		parts = append(parts, targetsPart{0, editorkit.Flow([]string{visible(v.ID), window}, " · ", w)})
	}
	if r, ok := m.selectedTarget(); ok {
		head := []string{visible(r.Model)}
		if r.Label != "" {
			head = append(head, visible(r.Label))
		}
		if r.Confidence != "" {
			head = append(head, visible(r.Confidence)+" confidence")
		}
		parts = append(parts, targetsPart{5, editorkit.Flow(head, " · ", w)})
		if !r.Known {
			parts = append(parts, targetsPart{4, editorkit.Flow([]string{"names no registry model"}, " ", w)})
		} else {
			win := []string{"window " + modeladmin.WindowMarked(r.Window.Tokens, r.Window.Source)}
			if r.BelowAlias {
				win = append(win, "below the alias window")
			}
			parts = append(parts,
				targetsPart{4, editorkit.Flow(win, " · ", w)},
				targetsPart{3, editorkit.Flow(priceDetail(r), " · ", w)},
				targetsPart{2, editorkit.Flow(pricedDetail(r, now), " ", w)},
			)
		}
	}
	if al.scoresNote != "" {
		parts = append(parts, targetsPart{1, strings.Split(editorkit.WrapText("scores: "+visible(al.scoresNote), w), "\n")})
	}
	return parts
}

// priceDetail is the detail's price line, as units for Flow: the
// subscription price, or the per-million figures the registry states, and
// whether a time_prices row also applies.
func priceDetail(r modeladmin.TargetReview) []string {
	if r.Subscription != nil {
		return []string{"subscription " + money(*r.Subscription)}
	}
	var units []string
	if r.Input == nil && r.Cache == nil && r.Output == nil {
		units = append(units, "no flat price")
	} else {
		units = append(units, "per million: in "+moneyOr(r.Input))
		if r.Cache != nil {
			units = append(units, "cache "+money(*r.Cache))
		}
		units = append(units, "out "+moneyOr(r.Output))
	}
	if r.TimePriced {
		units = append(units, "time-priced at some hours")
	}
	return units
}

// pricedDetail is the detail's pricing stamp line, as units for Flow.
func pricedDetail(r modeladmin.TargetReview, now time.Time) []string {
	if !r.HasPricedAt {
		return []string{"pricing_updated_at", "none"}
	}
	return []string{"pricing_updated_at", r.PricedAt.UTC().Format("2006-01-02 15:04"), "(" + pricedCell(r, now) + " ago)"}
}

// targetsFrames are the targets screen's layouts, fullest first: the tab bar,
// the status, the table, the detail and the key hints. What a short terminal
// gives up, in order: the blank lines, the detail's parts (targetsDetail
// says in which order), the hints. The tab bar, the status, the header and
// the table are never given up by choice.
func (m *model) targetsFrames() []tuilayout.ListFrame {
	status := m.aliasesStatus()
	dim := lipgloss.NewStyle().Foreground(m.theme.Token(themes.TokenDim))
	parts := m.targetsDetail(m.aliasesNow())
	detail := func(cut int) []string {
		var lines []string
		for _, p := range parts {
			if p.drop >= cut {
				lines = append(lines, p.lines...)
			}
		}
		return lines
	}
	build := func(spaced bool, detail []string, withHints bool) tuilayout.ListFrame {
		return func(listView string) string {
			gap := "\n"
			if spaced {
				gap = "\n\n"
			}
			out := tabBar(m.theme, TabAliases) + gap
			if status != "" {
				out += status + gap
			}
			out += listView
			if len(detail) > 0 {
				out += "\n" + dim.Render(strings.Join(detail, "\n"))
			}
			if withHints {
				out += "\n" + dim.Render(editorkit.FitHints(m.width, targetsHints))
			}
			return out
		}
	}
	all := detail(0)
	var frames []tuilayout.ListFrame
	for _, f := range []tuilayout.ListFrame{build(true, all, true), build(false, all, true)} {
		if m.height <= 0 || m.height-(lipgloss.Height(f(""))-1) >= aliasesTableMin {
			frames = append(frames, f)
		}
	}
	// One part fewer at a time; the last of these has no detail at all.
	maxDrop := 0
	for _, p := range parts {
		maxDrop = max(maxDrop, p.drop)
	}
	for cut := 0; cut <= maxDrop+1; cut++ {
		frames = append(frames, build(false, detail(cut), true))
	}
	return append(frames, build(false, nil, false))
}

func setTargetModelColumn(cols *tuilayout.Columns, w int) {
	cols.Widths[tcModel] = w
	cols.Heads[tcModel] = tuilayout.PadRunes("MODEL", w)
}

// fitTargets sizes the targets table to the room its frame leaves, as
// fitAliases does the list: the columns that fit are chosen with MODEL at its
// full width, and when the three that are never dropped are still wider than
// the list, MODEL is cut to what is left (the detail shows the whole id).
func (m *model) fitTargets() {
	al := &m.aliases
	if m.tab != TabAliases || al.phase != aliasesTargets || m.width <= 0 || m.height <= 0 || !al.loaded || al.tg.cols == nil {
		return
	}
	cols := al.tg.cols
	setTargetModelColumn(cols, al.tg.modelWidth)
	tuilayout.FitTo(&al.tg.list, m.width, m.height, m.targetsFrames()...)
	if len(al.tg.list.Items()) == 0 {
		cols.Fit(al.tg.list.Width())
	}
	need := max(cols.Width(), utf8.RuneCountInString(cols.Header())+tuilayout.TitleRoom)
	if over := need - al.tg.list.Width(); over > 0 {
		setTargetModelColumn(cols, max(al.tg.modelWidth-over, targetsMinModel))
	}
	al.tg.list.Title = cols.Header()
}

// targetsView renders the targets screen.
func (m *model) targetsView() string {
	al := &m.aliases
	if m.width <= 0 || m.height <= 0 || al.tg.cols == nil {
		return tabBar(m.theme, TabAliases)
	}
	view := tuilayout.DrawnFrame(&al.tg.list, m.height, m.targetsFrames()...)(al.tg.list.View())
	status := m.aliasesStatus()
	if status == "" || lipgloss.Height(view) <= m.height {
		return view
	}
	// A status taller than the screen has it to itself, as on the list.
	dim := lipgloss.NewStyle().Foreground(m.theme.Token(themes.TokenDim))
	return tuilayout.MessageAlone(tabBar(m.theme, TabAliases), status, editorkit.FitHints(m.width, targetsHints), m.width, m.height, dim)
}

// updateTargets handles a message while the targets screen shows. While a
// write is out only q and ctrl+c act (the quit is held for the write); r, a,
// x and m wait for a read or write to finish.
func (m *model) updateTargets(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	al := &m.aliases
	switch key.String() {
	case "q", "ctrl+c":
		return m.quit()
	}
	if al.writing {
		return m, nil
	}
	if !al.busy {
		al.status = ""
	}
	switch key.String() {
	case "tab":
		return m, m.switchTab()
	case "esc":
		al.phase, al.targetsID, al.tg = aliasesList, "", targetsScreen{}
		return m, nil
	case "r":
		if al.busy {
			m.noteAliasesBusy()
			return m, nil
		}
		al.status = aliasesReading
		return m, m.loadAliasesCmd()
	case "a", "x", "m":
		// The edits come with the prompt; until then only the busy note.
		if al.busy {
			m.noteAliasesBusy()
		}
		return m, nil
	}
	var cmd tea.Cmd
	al.tg.list, cmd = al.tg.list.Update(msg)
	return m, cmd
}
