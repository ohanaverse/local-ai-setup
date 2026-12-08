package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
	"github.com/ohanaverse/local-ai-setup/wt/internal/profiles"
)

// srcAutoText is an automatic profile a test serves or writes: claude on one
// model gets an env var. It passes Validate.
const srcAutoText = `
[[profiles]]
agent = "claude"
match = "location"
location = "local"
env = { SRC_TEST = "1" }
`

// srcSlotText is one usable slot profile.
const srcSlotText = `
[[profile]]
name    = "mixed"
agent   = "claude"
default = "opus"

[profile.slots]
opus = "openrouter/a"
`

// writeLocalProfileFiles writes the session's own profiles.toml and
// slot-profiles.toml in the current config home; an empty body writes no
// file.
func writeLocalProfileFiles(t *testing.T, auto, slots string) {
	t.Helper()
	dir := config.Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if auto != "" {
		if err := os.WriteFile(filepath.Join(dir, "profiles.toml"), []byte(auto), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if slots != "" {
		if err := os.WriteFile(filepath.Join(dir, "slot-profiles.toml"), []byte(slots), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// lazyProfileApp is pointAtFake's app with its profile state left to the
// source, as newApp leaves it.
func lazyProfileApp(t *testing.T, f *fakeModelServer) *app {
	t.Helper()
	a := pointAtFake(t, f, "")
	a.profilesLazy = true
	return a
}

// notesWith counts the notes that contain sub.
func notesWith(notes []string, sub string) int {
	n := 0
	for _, s := range notes {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

// TestSourceServerWins_LocalFilesUnread verifies that with a model server
// answering, its copy is the one source: the local files (here malformed, so
// a read would show) are not parsed, one note names `wt-model profile import`,
// a second ask makes no second request, and the answer is cached for that
// server. Two live sources for one session is an anti-goal of the design.
func TestSourceServerWins_LocalFilesUnread(t *testing.T) {
	f := newFakeModelServer(t)
	f.Profiles = &modelapi.ProfileDoc{ProfilesVersion: 1, Automatic: modelapi.ProfileFile{Text: srcAutoText}, Slots: modelapi.ProfileFile{Text: srcSlotText}, Problems: []string{}}
	a := lazyProfileApp(t, f)
	writeLocalProfileFiles(t, "[[profiles\n", "[[profile\n")
	stderr := captureStderr(t)

	src := a.profileSource(context.Background())
	if src.Origin != "server" || src.Stale || string(src.Auto) != srcAutoText || string(src.Slots) != srcSlotText {
		t.Fatalf("source = %+v, want the server's text, not stale", src)
	}
	if n := notesWith(src.Notes, "wt-model profile import"); n != 1 || len(src.Notes) != 1 {
		t.Errorf("notes = %q, want exactly one naming wt-model profile import", src.Notes)
	}
	a.profileSource(context.Background())
	if n := f.count("GET /control/v1/profiles"); n != 1 {
		t.Errorf("profile requests = %d, want 1 per command", n)
	}
	if strings.Count(stderr.String(), "wt-model profile import") != 1 {
		t.Errorf("stderr = %q, want the import note printed once", stderr.String())
	}
	pp := a.profileState()
	if pp.loadErr != nil || pp.validateErr != nil || len(pp.store.Profiles) != 1 {
		t.Errorf("profile state = %+v, want the server's one profile (the malformed local file unread)", pp)
	}
	checks, _, serr := a.slotState()
	if serr != nil || len(checks) != 1 {
		t.Errorf("slot state = %+v, %v; want the server's one slot profile", checks, serr)
	}
	c, ok := profiles.ReadCache(f.URL)
	if !ok || c.Automatic != srcAutoText || c.Slots != srcSlotText {
		t.Errorf("cache = %+v, %v; want the fetched document", c, ok)
	}
}

// TestSourceFallsBackToCacheWhenUnreachable_Stale verifies a server that does
// not answer costs the launch nothing but freshness: the last copy fetched
// from that server is used, marked stale, one note says so, and `wt profile
// list` names the origin and the stale label.
func TestSourceFallsBackToCacheWhenUnreachable_Stale(t *testing.T) {
	f := newFakeModelServer(t)
	a := lazyProfileApp(t, f)
	if err := profiles.WriteCache(profiles.Cache{URL: f.URL, Automatic: srcAutoText, Slots: srcSlotText}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	captureStderr(t)

	src := a.profileSource(context.Background())
	if src.Origin != "cache" || !src.Stale || string(src.Auto) != srcAutoText || string(src.Slots) != srcSlotText {
		t.Fatalf("source = %+v, want the cached copy, stale", src)
	}
	if notesWith(src.Notes, "stale") != 1 {
		t.Errorf("notes = %q, want one stale note", src.Notes)
	}
	out, err := runProfileCmd(t, a, "list")
	if err != nil {
		t.Fatalf("profile list: %v", err)
	}
	if !strings.Contains(out, "cached copy") || !strings.Contains(out, "stale") {
		t.Errorf("profile list = %q, want the origin and the stale label", out)
	}
}

// TestSourceIgnoresCacheForOtherURL verifies a cached copy fetched from
// another server is never used: the session is unprofiled instead.
func TestSourceIgnoresCacheForOtherURL(t *testing.T) {
	f := newFakeModelServer(t)
	a := lazyProfileApp(t, f)
	if err := profiles.WriteCache(profiles.Cache{URL: "http://127.0.0.1:1", Automatic: srcAutoText, Slots: srcSlotText}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	captureStderr(t)

	src := a.profileSource(context.Background())
	if src.Origin != "none" || len(src.Auto) != 0 || len(src.Slots) != 0 {
		t.Fatalf("source = %+v, want none: another server's copy is ignored", src)
	}
}

// TestSource404ReadsLocalOnce verifies a server older than the endpoint (404
// not_found) is the one server-mode case that reads this machine's files:
// once per command, with one note.
func TestSource404ReadsLocalOnce(t *testing.T) {
	f := newFakeModelServer(t)
	f.ProfilesCode = modelapi.CodeNotFound
	a := lazyProfileApp(t, f)
	writeLocalProfileFiles(t, srcAutoText, srcSlotText)
	captureStderr(t)

	src := a.profileSource(context.Background())
	if src.Origin != "local" || src.Stale || string(src.Auto) != srcAutoText || string(src.Slots) != srcSlotText {
		t.Fatalf("source = %+v, want the local files", src)
	}
	if notesWith(src.Notes, "cannot serve profiles") != 1 || len(src.Notes) != 1 {
		t.Errorf("notes = %q, want one note that the server cannot serve profiles", src.Notes)
	}
	a.profileSource(context.Background())
	if n := f.count("GET /control/v1/profiles"); n != 1 {
		t.Errorf("profile requests = %d, want 1", n)
	}
	if _, ok := profiles.ReadCache(f.URL); ok {
		t.Error("a 404 wrote the cache; only a served document may")
	}
}

// TestSourceNativeReadsLocal verifies native mode (no model server) reads the
// local files exactly as before, with nothing to say about it.
func TestSourceNativeReadsLocal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	writeLocalProfileFiles(t, srcAutoText, srcSlotText)
	if err := os.WriteFile(filepath.Join(config.Dir(), "config.toml"), []byte("[model-server]\nmode = \"native\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{hooks: testHooks(), profilesLazy: true}

	src := a.profileSource(context.Background())
	if src.Origin != "local" || src.Stale || len(src.Notes) != 0 || string(src.Auto) != srcAutoText || string(src.Slots) != srcSlotText {
		t.Fatalf("source = %+v, want the local files and no note", src)
	}
}

// TestSourceNoCacheNoServerIsUnprofiledWithWarning verifies no server and no
// copy is an unprofiled launch with one warning, never a failure: the state
// is profiles on, none defined, no slot rows, no error.
func TestSourceNoCacheNoServerIsUnprofiledWithWarning(t *testing.T) {
	f := newFakeModelServer(t)
	a := lazyProfileApp(t, f)
	f.Close()
	captureStderr(t)

	src := a.profileSource(context.Background())
	if src.Origin != "none" || notesWith(src.Notes, "warning") != 1 {
		t.Fatalf("source = %+v, want none with one warning", src)
	}
	pp := a.profileState()
	if pp.loadErr != nil || pp.validateErr != nil || !pp.store.Enabled || len(pp.store.Profiles) != 0 {
		t.Errorf("profile state = %+v, want on with no profiles", pp)
	}
	checks, unknown, err := a.slotState()
	if checks != nil || unknown != nil || err != nil {
		t.Errorf("slot state = %v %v %v, want nothing", checks, unknown, err)
	}
}

// TestSourceVersionSkewTreatedAsGone verifies a document of a newer
// profiles_version than this wt reads is not parsed: it is skew, so the cached
// copy (stale) is used with a note, and the cache is not overwritten.
func TestSourceVersionSkewTreatedAsGone(t *testing.T) {
	f := newFakeModelServer(t)
	f.Profiles = &modelapi.ProfileDoc{ProfilesVersion: 2, Automatic: modelapi.ProfileFile{Text: "new = 1\n"}, Problems: []string{}}
	a := lazyProfileApp(t, f)
	if err := profiles.WriteCache(profiles.Cache{URL: f.URL, Automatic: srcAutoText}); err != nil {
		t.Fatal(err)
	}
	captureStderr(t)

	src := a.profileSource(context.Background())
	if src.Origin != "cache" || !src.Stale || string(src.Auto) != srcAutoText {
		t.Fatalf("source = %+v, want the cached copy", src)
	}
	if notesWith(src.Notes, "profiles_version 2") != 1 {
		t.Errorf("notes = %q, want one naming profiles_version 2", src.Notes)
	}
	if c, _ := profiles.ReadCache(f.URL); c.Automatic != srcAutoText {
		t.Errorf("cache = %+v, want it left alone", c)
	}
}

// TestWTProfilesOffSkipsAutomatic verifies WT_PROFILES=off switches the
// automatic profiles off for the run (a matching profile does not apply) and
// leaves the slot profiles listed: it is a per-machine debugging switch, not
// a way to hide the picker's profile rows.
func TestWTProfilesOffSkipsAutomatic(t *testing.T) {
	model := config.Model{ID: "ollama/x", Location: config.LocationLocal}
	for _, tc := range []struct {
		env   string
		match bool
	}{{"", true}, {"off", false}} {
		t.Run("WT_PROFILES="+tc.env, func(t *testing.T) {
			t.Setenv("WT_PROFILES", tc.env)
			f := newFakeModelServer(t)
			f.Profiles = &modelapi.ProfileDoc{ProfilesVersion: 1, Automatic: modelapi.ProfileFile{Text: srcAutoText}, Slots: modelapi.ProfileFile{Text: srcSlotText}, Problems: []string{}}
			a := lazyProfileApp(t, f)
			captureStderr(t)
			_, matched, err := resolveLaunchProfile("claude", model, &config.Config{}, a.profileState())
			if err != nil || matched != tc.match {
				t.Errorf("matched = %v, %v; want %v", matched, err, tc.match)
			}
			if checks, _, _ := a.slotState(); len(checks) != 1 {
				t.Errorf("slot checks = %d, want 1 whatever WT_PROFILES says", len(checks))
			}
		})
	}
}

// TestMissingFileSemanticsKept verifies a server holding neither file (empty
// text) gives what a machine with no files gave: automatic profiles on with
// none defined, and no slot rows, with no error.
func TestMissingFileSemanticsKept(t *testing.T) {
	f := newFakeModelServer(t)
	f.Profiles = &modelapi.ProfileDoc{ProfilesVersion: 1, Problems: []string{}}
	a := lazyProfileApp(t, f)
	captureStderr(t)
	pp := a.profileState()
	if pp.loadErr != nil || !pp.store.Enabled || len(pp.store.Profiles) != 0 {
		t.Errorf("profile state = %+v, want Enabled with none", pp)
	}
	checks, unknown, err := a.slotState()
	if checks != nil || unknown != nil || err != nil {
		t.Errorf("slot state = %v %v %v, want no rows", checks, unknown, err)
	}
}

// TestProblemsPrintedAsWarnings verifies the host's own read or parse
// problems reach the session as warnings, once, like a broken local file's.
func TestProblemsPrintedAsWarnings(t *testing.T) {
	f := newFakeModelServer(t)
	f.Profiles = &modelapi.ProfileDoc{ProfilesVersion: 1, Problems: []string{"slot-profiles.toml: toml: line 2: unexpected EOF"}}
	a := lazyProfileApp(t, f)
	stderr := captureStderr(t)
	a.profileSource(context.Background())
	a.profileState()
	a.slotState()
	want := "wt: warning: the model server's profiles: slot-profiles.toml: toml: line 2: unexpected EOF"
	if got := stderr.String(); strings.Count(got, want) != 1 {
		t.Errorf("stderr = %q, want %q once", got, want)
	}
}
