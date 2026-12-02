package modeleditor

import (
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/ohanaverse/local-ai-setup/wt/internal/editorkit"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modeladmin"
	"github.com/ohanaverse/local-ai-setup/wt/internal/themes"
	"github.com/ohanaverse/local-ai-setup/wt/internal/tuilayout"
)

// The Aliases tab's sync screens (#806): s on an alias row picks another
// alias to sync it from (aliasesSyncPick), and the plan is shown as a diff
// with one question (aliasesSyncDiff). A sync keeps the alias's first group
// and puts the source's targets after it (modeladmin.SyncFrom). The request y
// writes is SyncPlan's: an Edit the writer runs again under the registry lock
// over the fresh source, with Approved set to the list the diff shows and
// ApprovedFrom to the alias's list the diff was made from, so a registry that
// changed since the diff (the source, or the alias itself, even in a tail the
// sync drops) is refused, never written over. No
// ContextWindow is sent: the alias's own window is kept.

// syncScreen is the sync screens' state, about al.targetsID: the sources the
// pick screen offers and its cursor, and, once one is picked, the plan the
// diff screen shows and its window change.
type syncScreen struct {
	sources []string
	cursor  int
	// suggested is SuggestSyncSource's answer ("" for none).
	suggested string
	// src is the source picked; req, diff and wc are SyncPlan's request and
	// diff for it and the window change of the resolved request.
	src  string
	req  modeladmin.AliasRequest
	diff modeladmin.SyncDiff
	wc   modeladmin.WindowChange
}

// noSyncSource is the status for an alias no other alias can be synced into.
const noSyncSource = "no other alias to sync from"

// openSync opens the pick screen for the alias under the list's cursor, or
// says in the status why not: the targets screen's refusals (a redirect, a
// malformed alias, one without targets), or no source to offer.
func (m *model) openSync() {
	al := &m.aliases
	v, ok := m.selectedAlias()
	if !ok {
		return
	}
	if why := m.targetsRefusal(v.ID, false); why != "" {
		al.status = why
		return
	}
	sources := modeladmin.SyncSources(al.cfg, v.ID)
	if len(sources) == 0 {
		al.status = noSyncSource
		return
	}
	suggested := modeladmin.SuggestSyncSource(v.ID, sources)
	al.sync = syncScreen{sources: sources, suggested: suggested, cursor: max(slices.Index(sources, suggested), 0)}
	al.phase, al.targetsID = aliasesSyncPick, v.ID
}

// leaveForList closes the screens about al.targetsID and shows the list with
// the cursor on that alias and why after whatever the status already says.
func (m *model) leaveForList(why string) {
	al := &m.aliases
	id := al.targetsID
	al.phase, al.targetsID, al.promptErr, al.tg, al.sync = aliasesList, "", "", targetsScreen{}, syncScreen{}
	for i, it := range al.list.Items() {
		if it.(aliasRow).view.ID == id {
			al.list.Select(i)
			break
		}
	}
	switch {
	case why == "":
	case al.status == "":
		al.status = why
	default:
		al.status += "\n" + why
	}
}

// planSync plans the sync of al.targetsID from src over the tab's last read
// and opens the diff, or goes back to the list saying why not: SyncPlan's
// refusal in the tab's words, or that the alias already matches.
func (m *model) planSync(src string) {
	al := &m.aliases
	id := al.targetsID
	req, diff, err := modeladmin.SyncPlan(al.cfg, id, src)
	var resolved modeladmin.AliasRequest
	if err == nil {
		resolved, err = modeladmin.ResolveRequest(al.cfg, req)
	}
	switch {
	case err != nil:
		m.leaveForList(visible(formSaveError(err)))
		return
	case !diff.Changed:
		m.leaveForList("no change: " + visible(id) + " already matches " + visible(src))
		return
	}
	al.sync.src, al.sync.req, al.sync.diff = src, req, diff
	al.sync.wc = modeladmin.AliasWindowChange(al.cfg, resolved)
	al.phase = aliasesSyncDiff
}

// refreshSync takes a read while a sync screen is open over an alias that is
// still there to sync: the pick screen offers the sources of the new read
// (the cursor kept on the same one when it is still offered), and the diff is
// planned again, so the screen never shows a plan of an older read; either
// gives way to the list when there is nothing left to show.
func (m *model) refreshSync() {
	al := &m.aliases
	switch al.phase {
	case aliasesSyncPick:
		was := ""
		if c := al.sync.cursor; c >= 0 && c < len(al.sync.sources) {
			was = al.sync.sources[c]
		}
		sources := modeladmin.SyncSources(al.cfg, al.targetsID)
		if len(sources) == 0 {
			m.leaveForList(noSyncSource)
			return
		}
		suggested := modeladmin.SuggestSyncSource(al.targetsID, sources)
		cursor := slices.Index(sources, was)
		if cursor < 0 {
			cursor = max(slices.Index(sources, suggested), 0)
		}
		al.sync = syncScreen{sources: sources, suggested: suggested, cursor: cursor}
	case aliasesSyncDiff:
		m.planSync(al.sync.src)
	}
}

// syncPickHints and syncDiffHints are the sync screens' key hints, fullest
// first.
var (
	syncPickHints = []string{"↑/↓ move · enter sync from it · esc back · q quit", "enter · esc back · q quit", "enter · esc · q"}
	syncDiffHints = []string{"y apply · any other key back · ctrl+c quit", "y apply · other key back", "y · other back"}
)

// hangLines lays text out at width with mark before its first line and as
// many spaces before the others, broken at its spaces and, for an id longer
// than a line, inside the id, so the whole of it stays on screen. A terminal
// too narrow for the hang wraps the text plainly.
func hangLines(mark, text string, width int) []string {
	room := width - len([]rune(mark))
	if width <= 0 || room < 8 {
		return strings.Split(editorkit.WrapText(mark+text, width), "\n")
	}
	lines := editorkit.Flow(strings.Fields(text), " ", room)
	pad := strings.Repeat(" ", len([]rune(mark)))
	for i := range lines {
		if i == 0 {
			lines[i] = mark + lines[i]
		} else {
			lines[i] = pad + lines[i]
		}
	}
	return lines
}

// syncPickView renders the pick screen: the tab bar, the title, a line on
// what a sync does, the status, the sources (the one under the cursor marked
// "> ", the suggested one said so) and the hints. A short terminal gives up
// the blank line, then the line on what a sync does, then shows only the
// sources around the cursor; a status taller than the screen has it to
// itself.
func (m *model) syncPickView() string {
	al := &m.aliases
	if m.width <= 0 || m.height <= 0 {
		return tabBar(m.theme, TabAliases)
	}
	w := m.width
	dim := lipgloss.NewStyle().Foreground(m.theme.Token(themes.TokenDim))
	hints := editorkit.FitHints(w, syncPickHints)
	title := editorkit.WrapText("Sync "+visible(al.targetsID)+" from:", w)
	about := dim.Render(editorkit.WrapText("keeps its first group and puts the chosen alias's targets after it", w))
	status := ""
	if al.status != "" {
		status = editorkit.WrapText(al.status, w)
	}
	blocks := make([][]string, len(al.sync.sources))
	total := 0
	for i, src := range al.sync.sources {
		mark := "  "
		if i == al.sync.cursor {
			mark = "> "
		}
		text := visible(src)
		if src == al.sync.suggested {
			text += " (suggested)"
		}
		blocks[i] = hangLines(mark, text, w)
		total += len(blocks[i])
	}
	head := func(spaced, withAbout bool) string {
		out := tabBar(m.theme, TabAliases) + "\n"
		if spaced {
			out += "\n"
		}
		out += title + "\n"
		if withAbout {
			out += about + "\n"
		}
		if status != "" {
			out += status + "\n"
		}
		return out
	}
	var top string
	room := 0
	for _, v := range [][2]bool{{true, true}, {false, true}, {false, false}} {
		top = head(v[0], v[1])
		room = m.height - (lipgloss.Height(top) - 1) - 1
		if room >= total {
			break
		}
	}
	if room < 1 {
		return tuilayout.MessageAlone(tabBar(m.theme, TabAliases), status, hints, w, m.height, dim)
	}
	// The window of sources: from the first one that leaves the cursor's
	// in view, as many as fit.
	cur := min(al.sync.cursor, len(blocks)-1)
	start, used := 0, 0
	for i := 0; i <= cur; i++ {
		used += len(blocks[i])
	}
	for used > room && start < cur {
		used -= len(blocks[start])
		start++
	}
	var lines []string
	for i := start; i < len(blocks) && len(lines) < room; i++ {
		lines = append(lines, blocks[i]...)
	}
	if len(lines) > room {
		lines = lines[:room]
	}
	return top + strings.Join(lines, "\n") + "\n" + dim.Render(hints)
}

// syncDiffLine is one line of the diff as drawn: "=" for a kept target (with
// "(kept)") or one at the same order, "~" for one moved (with its old
// order), "+" for one added and "-" for one removed, each as order:model.
func syncDiffLine(l modeladmin.SyncLine) (mark, text string) {
	text = strconv.Itoa(l.Order) + ":" + visible(l.Model)
	switch l.Kind {
	case modeladmin.SyncKept:
		return "= ", text + " (kept)"
	case modeladmin.SyncSame:
		return "= ", text
	case modeladmin.SyncMoved:
		return "~ ", text + " (was " + strconv.Itoa(l.WasOrder) + ")"
	case modeladmin.SyncAdded:
		return "+ ", text
	}
	return "- ", text
}

// syncDiffView renders the diff screen: the title, the plan's lines, its
// notes (dim), the window sentence when the sync shrinks the window, the
// status (a busy note) and the question, with the screen to itself. A short
// terminal gives up the blank lines; a diff still taller than the screen
// loses lines from its middle behind one marker (tuilayout.MessageAlone), the
// question kept last.
func (m *model) syncDiffView() string {
	al := &m.aliases
	if m.width <= 0 || m.height <= 0 {
		return tabBar(m.theme, TabAliases)
	}
	w := m.width
	dim := lipgloss.NewStyle().Foreground(m.theme.Token(themes.TokenDim))
	title := "Sync " + visible(al.targetsID) + " from " + visible(al.sync.src)
	var lines []string
	for _, l := range al.sync.diff.Lines {
		mark, text := syncDiffLine(l)
		lines = append(lines, hangLines(mark, text, w)...)
	}
	var notes []string
	for _, n := range al.sync.diff.Notes {
		for _, line := range strings.Split(editorkit.WrapText(visible(n), w), "\n") {
			notes = append(notes, dim.Render(line))
		}
	}
	var tail []string
	if al.sync.wc.Shrinks {
		count := -1
		if al.sessErr == nil && al.sessions != nil {
			count = al.sessions[al.targetsID]
		}
		tail = append(tail, strings.Split(editorkit.WrapText(al.sync.wc.ShrinkSentence(visible(al.targetsID), count)+".", w), "\n")...)
	}
	if al.status != "" {
		tail = append(tail, strings.Split(editorkit.WrapText(al.status, w), "\n")...)
	}
	question := "Apply? [y/N]"
	switch {
	case al.writing && m.quitPending:
		question += "  (saving, then quitting...)"
	case al.writing:
		question += "  (saving...)"
	}
	build := func(spaced bool) string {
		var out []string
		out = append(out, strings.Split(editorkit.WrapText(title, w), "\n")...)
		if spaced {
			out = append(out, "")
		}
		out = append(out, lines...)
		out = append(out, notes...)
		if spaced && len(tail) > 0 {
			out = append(out, "")
		}
		out = append(out, tail...)
		if spaced {
			out = append(out, "")
		}
		out = append(out, strings.Split(editorkit.WrapText(question, w), "\n")...)
		return strings.Join(out, "\n")
	}
	hints := editorkit.FitHints(w, syncDiffHints)
	msg := build(true)
	// The tab bar and the hint line take the rest.
	if lipgloss.Height(tabBar(m.theme, TabAliases))+lipgloss.Height(msg)+1 > m.height {
		msg = build(false)
	}
	return tuilayout.MessageAlone(tabBar(m.theme, TabAliases), msg, hints, w, m.height, dim)
}

// updateSyncPick handles a message while the pick screen shows: up and down
// (and k and j) move, enter plans the sync from the source under the cursor,
// esc goes back to the list, q and ctrl+c quit. enter waits for a read.
func (m *model) updateSyncPick(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	al := &m.aliases
	switch key.String() {
	case "q", "ctrl+c":
		return m.quit()
	}
	if !al.busy {
		al.status = ""
	}
	switch key.String() {
	case "esc":
		m.leaveForList("")
	case "up", "k":
		al.sync.cursor = max(al.sync.cursor-1, 0)
	case "down", "j":
		al.sync.cursor = max(min(al.sync.cursor+1, len(al.sync.sources)-1), 0)
	case "enter":
		if al.busy {
			m.noteAliasesBusy()
			return m, nil
		}
		if c := al.sync.cursor; c >= 0 && c < len(al.sync.sources) {
			m.planSync(al.sync.sources[c])
		}
	}
	return m, nil
}

// updateSyncDiff handles a message while the diff shows: y writes the plan
// (nothing while a read is out), ctrl+c quits, and every other key, q
// included, goes back to the pick screen. While the write is out only ctrl+c
// acts (the quit is held for the write).
func (m *model) updateSyncDiff(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	al := &m.aliases
	if key.String() == "ctrl+c" {
		return m.quit()
	}
	if al.writing {
		return m, nil
	}
	switch key.String() {
	case "y", "Y":
		if al.busy {
			m.noteAliasesBusy()
			return m, nil
		}
		return m, m.startAliasWrite(al.sync.req, al.sync.wc, aliasesSyncDiff)
	}
	if !al.busy {
		al.status = ""
	}
	al.phase = aliasesSyncPick
	return m, nil
}
