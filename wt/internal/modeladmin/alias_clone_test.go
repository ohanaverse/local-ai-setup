package modeladmin

import (
	"os"
	"slices"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
)

// TestCloneFromOrdering pins `alias set --from`'s edit (#806): the alias's
// list becomes the kept targets (as given) followed by the source's targets,
// the source's groups compressed to consecutive orders starting at offset+1,
// exactly as the tab's sync compresses them (one renumbering shared with
// SyncFrom), and a source target already kept is skipped. The destination's
// own list is ignored: a clone replaces it. The edit is called directly, as
// the writer calls it, and must change neither cur nor the source (the
// writer may run it up to three times).
func TestCloneFromOrdering(t *testing.T) {
	for name, tc := range map[string]struct {
		src    []config.AliasTarget
		offset int
		keep   []config.AliasTarget
		want   []config.AliasTarget
	}{
		"plain clone":          {targets("a", 1, "b", 1, "c", 2), 0, nil, targets("a", 1, "b", 1, "c", 2)},
		"offset one":           {targets("a", 1, "b", 2), 1, nil, targets("a", 2, "b", 3)},
		"gap compressed":       {targets("a", 1, "b", 4), 0, nil, targets("a", 1, "b", 2)},
		"keep then source":     {targets("a", 1, "b", 2), 1, targets("k", 1), targets("k", 1, "a", 2, "b", 3)},
		"keep skips dup":       {targets("k", 1, "a", 2), 1, targets("k", 1), targets("k", 1, "a", 2)},
		"keep at three":        {targets("a", 1), 3, targets("k", 3), targets("k", 3, "a", 4)},
		"offset joins keep":    {targets("a", 1), 0, targets("k", 1), targets("k", 1, "a", 1)},
		"source omits orders":  {targets("b", 0, "a", 0), 0, nil, targets("b", 1, "a", 2)},
		"unsorted source":      {targets("b", 3, "a", 1), 2, nil, targets("a", 3, "b", 4)},
		"keep sorted by order": {targets("a", 1), 0, targets("k", 2), targets("a", 1, "k", 2)},
	} {
		cfg := &config.Config{Aliases: []config.Alias{{ID: "alias/src", Targets: tc.src}}}
		cur := targets("old", 1, "older", 2)
		curBefore, srcBefore, keepBefore := slices.Clone(cur), slices.Clone(tc.src), slices.Clone(tc.keep)
		got, err := CloneFrom("alias/src", tc.offset, tc.keep)(cfg, "alias/dest", cur)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
		if !slices.Equal(cur, curBefore) || !slices.Equal(tc.src, srcBefore) || !slices.Equal(tc.keep, keepBefore) {
			t.Errorf("%s: cur, keep or the source was changed", name)
		}
	}
}

// TestCloneFromFollowsARedirect pins the issue's redirect rule: a source that
// is a redirect (`alias rename`) clones the targets of the alias it redirects
// to, as `alias list` shows them, where the tab's sync refuses it. A redirect
// to the destination itself is the destination cloned from itself and is
// refused, as is a redirect to an alias that cannot be a source.
func TestCloneFromFollowsARedirect(t *testing.T) {
	cfg := &config.Config{Aliases: []config.Alias{
		{ID: "alias/new", Targets: targets("a", 1, "b", 2)},
		{ID: "alias/old", RedirectTo: "alias/new"},
		{ID: "alias/dest", Targets: targets("x", 1)},
		{ID: "alias/back", RedirectTo: "alias/dest"},
		{ID: "alias/bad", Targets: targets("a", 1), Malformed: "unknown key"},
		{ID: "alias/tobad", RedirectTo: "alias/bad"},
	}}
	got, err := CloneFrom("alias/old", 1, nil)(cfg, "alias/dest", targets("x", 1))
	if err != nil || !slices.Equal(got, targets("a", 2, "b", 3)) {
		t.Errorf("redirect source: %v, %v", got, err)
	}
	for _, tc := range []struct{ src, want string }{
		{"alias/dest", "alias alias/dest cannot be set from itself"},
		{"alias/back", "alias alias/dest cannot be set from itself (alias/back redirects to it)"},
		{"alias/tobad", "alias alias/bad cannot be a sync source: it is malformed (unknown key)"},
		{"alias/nope", "alias alias/nope cannot be a sync source: it does not exist"},
	} {
		if _, err := CloneFrom(tc.src, 0, nil)(cfg, "alias/dest", nil); err == nil || err.Error() != tc.want {
			t.Errorf("src %s: err = %v, want %q", tc.src, err, tc.want)
		}
	}
}

// TestCloneFromRefusesBadNumbers pins the edit's own checks of the flags'
// values: a negative offset and a kept target with an order below 1 are
// refused before the source is read, in words that name the flag's meaning,
// not a flag (the edit is the library's).
func TestCloneFromRefusesBadNumbers(t *testing.T) {
	cfg := &config.Config{Aliases: []config.Alias{{ID: "alias/src", Targets: targets("a", 1)}}}
	if _, err := CloneFrom("alias/src", -1, nil)(cfg, "alias/dest", nil); err == nil || err.Error() != "an order offset must be a whole number from 0" {
		t.Errorf("negative offset: %v", err)
	}
	if _, err := CloneFrom("alias/src", 0, targets("k", 0))(cfg, "alias/dest", nil); err == nil || err.Error() != "a kept target's order must be a whole number from 1" {
		t.Errorf("kept order 0: %v", err)
	}
}

// TestResolveRequestWindowFrom pins the window half of `alias set --from`
// (#806's note: the clone carries the source's window as `set` would): with
// WindowFrom and no ContextWindow the resolved request takes the source's own
// override, 0 (clear, so the clone's window is derived from its targets) when
// the source has none, through a redirect to the alias it names; an explicit
// ContextWindow wins over the source; a source that cannot be one is refused
// in the clone's words. The request handed in is not changed, so the writer
// resolves it again under the lock.
func TestResolveRequestWindowFrom(t *testing.T) {
	cfg := &config.Config{Aliases: []config.Alias{
		{ID: "alias/src", Targets: targets("a", 1), ContextWindow: 500000},
		{ID: "alias/plain", Targets: targets("a", 1)},
		{ID: "alias/old", RedirectTo: "alias/src"},
		{ID: "alias/bad", Targets: targets("a", 1), Malformed: "unknown key"},
	}}
	seven := 7
	for _, tc := range []struct {
		from     string
		explicit *int
		want     int
	}{
		{"alias/src", nil, 500000},
		{"alias/plain", nil, 0},
		{"alias/old", nil, 500000},
		{"alias/src", &seven, 7},
	} {
		r := AliasRequest{ID: "alias/dest", Targets: targets("a", 1), ContextWindow: tc.explicit, WindowFrom: tc.from}
		got, err := ResolveRequest(cfg, r)
		if err != nil || got.ContextWindow == nil || *got.ContextWindow != tc.want {
			t.Errorf("from %s (explicit %v): window %v err %v, want %d", tc.from, tc.explicit, got.ContextWindow, err, tc.want)
		}
		if r.ContextWindow != tc.explicit {
			t.Errorf("from %s: the request handed in was changed", tc.from)
		}
	}
	for _, tc := range []struct{ from, want string }{
		{"alias/nope", "alias alias/nope cannot be a sync source: it does not exist"},
		{"alias/bad", "alias alias/bad cannot be a sync source: it is malformed (unknown key)"},
	} {
		if _, err := ResolveRequest(cfg, AliasRequest{ID: "alias/dest", Targets: targets("a", 1), WindowFrom: tc.from}); err == nil || err.Error() != tc.want {
			t.Errorf("from %s: err %v, want %q", tc.from, err, tc.want)
		}
	}
}

// TestSetAliasWithCloneFromCarriesTheSourceWindow pins the write half of the
// window rule: a clone with WindowFrom writes the source's override as the
// file holds it under the lock (a change to the source's window after the
// request was built is the one written), and a source with no override clears
// the destination's own, so the clone's window is derived from its targets as
// the source's is.
func TestSetAliasWithCloneFromCarriesTheSourceWindow(t *testing.T) {
	scratchRegistry(t, syncRegistry+`
[[aliases]]
id = "alias/wide"
targets = [{ model = "openrouter/x" }]
context_window = 500000
`)
	req := AliasRequest{ID: "alias/claude-opus", Edit: CloneFrom("alias/open-pro", 1, targets("claude-opus-5-5", 1)), WindowFrom: "alias/open-pro"}
	if changed, err := SetAlias(AliasRequest{ID: "alias/wide", Edit: CloneFrom("alias/open-pro", 0, nil), WindowFrom: "alias/open-pro"}); err != nil || !changed {
		t.Fatalf("wide: changed %v err %v", changed, err)
	}
	if w, _ := loadCfg(t).AliasByID("alias/wide"); w.ContextWindow != 0 {
		t.Errorf("alias/wide's window = %d, want none (the source has none)", w.ContextWindow)
	}
	n := 400000
	if _, err := SetAlias(AliasRequest{ID: "alias/open-pro", KeepTargets: true, ContextWindow: &n}); err != nil {
		t.Fatal(err)
	}
	if changed, err := SetAlias(req); err != nil || !changed {
		t.Fatalf("changed %v err %v", changed, err)
	}
	if a, _ := loadCfg(t).AliasByID("alias/claude-opus"); a.ContextWindow != 400000 {
		t.Errorf("alias/claude-opus's window = %d, want the source's 400000", a.ContextWindow)
	}
}

// TestSetAliasWithCloneFromReadsTheSourceUnderTheLock pins the write half: a
// clone is an AliasRequest.Edit, so the writer reads the source as the file
// holds it under the lock; without WindowFrom the destination keeps its own
// context_window (the Aliases tab's sync builds such a request), and a clone
// the alias already holds is no change and leaves the file as it was.
func TestSetAliasWithCloneFromReadsTheSourceUnderTheLock(t *testing.T) {
	path := scratchRegistry(t, syncRegistry+`
[[aliases]]
id = "alias/wide"
targets = [{ model = "openrouter/x" }]
context_window = 500000
`)
	// The edit is built before the source changes on disk; the write reads the
	// new source.
	edit := CloneFrom("alias/open-pro", 1, targets("claude-opus-5-5", 1))
	if _, err := SetAlias(AliasRequest{ID: "alias/open-pro", Targets: targets("ollama/b", 1, "openrouter/y", 2)}); err != nil {
		t.Fatal(err)
	}
	changed, err := SetAlias(AliasRequest{ID: "alias/claude-opus", Edit: edit})
	if err != nil || !changed {
		t.Fatalf("changed %v err %v", changed, err)
	}
	cfg := loadCfg(t)
	a, _ := cfg.AliasByID("alias/claude-opus")
	if want := targets("claude-opus-5-5", 1, "ollama/b", 2, "openrouter/y", 3); !slices.Equal(a.Targets, want) {
		t.Errorf("targets = %v, want %v", a.Targets, want)
	}
	changed, err = SetAlias(AliasRequest{ID: "alias/wide", Edit: CloneFrom("alias/open-pro", 0, nil)})
	if err != nil || !changed {
		t.Fatalf("wide: changed %v err %v", changed, err)
	}
	if w, _ := loadCfg(t).AliasByID("alias/wide"); w.ContextWindow != 500000 {
		t.Errorf("alias/wide's window = %d, want its own 500000 kept", w.ContextWindow)
	}
	before := cloneFileText(path)
	changed, err = SetAlias(AliasRequest{ID: "alias/claude-opus", Edit: edit})
	if err != nil || changed || cloneFileText(path) != before {
		t.Errorf("again: changed %v err %v, file changed %v", changed, err, cloneFileText(path) != before)
	}
}

// TestAliasEditDiff pins the dry run's delta for the per-target verbs and
// `set --from`: lines against the alias's stored list (orders filled), with no
// kept group and no notes: same, added and moved in new-list order, then
// removed in old order; Changed false when the lists mean the same. A new
// alias is all added.
func TestAliasEditDiff(t *testing.T) {
	cfg := &config.Config{Aliases: []config.Alias{{ID: "alias/x", Targets: targets("a", 0, "b", 0, "c", 3)}}}
	d := AliasEditDiff(cfg, "alias/x", targets("a", 1, "c", 2, "n", 3))
	if got, want := syncKinds(d), []string{"same:a", "moved:c", "added:n", "removed:b"}; !slices.Equal(got, want) {
		t.Errorf("lines = %v, want %v", got, want)
	}
	if !d.Changed || len(d.Notes) != 0 || d.Lines[1].WasOrder != 3 {
		t.Errorf("diff = %+v", d)
	}
	if d := AliasEditDiff(cfg, "alias/x", targets("b", 2, "a", 1, "c", 3)); d.Changed {
		t.Errorf("same list: Changed = true")
	}
	if got := syncKinds(AliasEditDiff(cfg, "alias/new", targets("a", 0))); !slices.Equal(got, []string{"added:a"}) {
		t.Errorf("new alias lines = %v", got)
	}
}

// cloneFileText is the registry file's text, "" when it cannot be read.
func cloneFileText(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}
