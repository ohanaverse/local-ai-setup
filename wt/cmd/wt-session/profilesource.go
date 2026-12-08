package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ohanaverse/local-ai-setup/wt/internal/agents"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelclient"
	"github.com/ohanaverse/local-ai-setup/wt/internal/profiles"
)

// profileFetchTimeout bounds the one profile request of a command: a launch
// never waits longer than this on the model server for its profiles.
const profileFetchTimeout = 2 * time.Second

// The origins of a profileSource.
const (
	originServer = "server" // the model server answered
	originCache  = "cache"  // the server did not; the last copy fetched from it
	originLocal  = "local"  // this machine's files: native mode, no server configured, or a server too old to serve profiles
	originNone   = "none"   // no server answer and no copy of its: unprofiled
)

// profileSource is where a command's profiles came from: the raw text of
// profiles.toml (Auto) and slot-profiles.toml (Slots), the origin, whether it
// is a stale copy, and the notes said about it (printed once, when the source
// is first read).
type profileSource struct {
	Auto, Slots []byte
	Origin      string // "server" | "cache" | "local" | "none"
	Stale       bool
	Notes       []string
	// autoErr and slotsErr are a local file's read error (not a missing
	// file, which is empty text): the state reports it as that file's load
	// error, as profiles.Load and LoadSlots did.
	autoErr, slotsErr error
}

// profileSource is the command's one read of its profiles, memoized: with a
// model server configured, one request (profileFetchTimeout) and the server's
// copy, which is then cached for that server; when the server is gone, skewed
// or answers a newer profiles_version, the cached copy of that same server,
// stale, else none; a server older than the endpoint (404) means this
// machine's files, read once; native mode (or no server configured at all)
// reads this machine's files as before. The notes go to stderr once, here.
func (a *app) profileSource(ctx context.Context) profileSource {
	if a.profSrc != nil {
		return *a.profSrc
	}
	if ctx == nil {
		ctx = context.Background()
	}
	src := a.readProfileSource(ctx)
	a.profSrc = &src
	for _, n := range src.Notes {
		fmt.Fprintln(osStderr, n)
	}
	return src
}

// readProfileSource is profileSource's uncached read.
func (a *app) readProfileSource(ctx context.Context) profileSource {
	ms, err := a.buildModels(launchStill)
	if err != nil {
		// Native mode, and any machine with no usable server setting: there
		// is no server to ask, so the local files are the profiles, as they
		// were before the server held them. (A model-driven launch on such a
		// machine refuses on its own; `wt profile list` still lists.)
		return localProfileSource()
	}
	fctx, cancel := context.WithTimeout(ctx, profileFetchTimeout)
	defer cancel()
	doc, ferr := ms.client.Profiles(fctx)
	if ferr != nil && modelclient.IsCode(ferr, modelapi.CodeNotFound) {
		src := localProfileSource()
		src.Notes = append(src.Notes, "wt: note: the model server cannot serve profiles (it predates them); using this machine's profile files")
		return src
	}
	if ferr == nil && doc.ProfilesVersion > modelapi.ProfilesVersion {
		ferr = fmt.Errorf("profiles_version %d is newer than this wt reads, %d: update wt", doc.ProfilesVersion, modelapi.ProfilesVersion)
	}
	if ferr != nil {
		return cachedProfileSource(ms.ep.URL, ferr)
	}
	src := profileSource{Auto: []byte(doc.Automatic.Text), Slots: []byte(doc.Slots.Text), Origin: originServer}
	if werr := profiles.WriteCache(profiles.Cache{URL: ms.ep.URL, Automatic: doc.Automatic.Text, Slots: doc.Slots.Text}); werr != nil {
		src.Notes = append(src.Notes, fmt.Sprintf("wt: note: could not cache the model server's profiles: %v", werr))
	}
	for _, p := range doc.Problems {
		src.Notes = append(src.Notes, "wt: warning: the model server's profiles: "+p)
	}
	if localProfileFilesExist() {
		src.Notes = append(src.Notes, "wt: note: this machine's profiles.toml and slot-profiles.toml are ignored while a model server serves profiles; copy them to the host with 'wt-model profile import'")
	}
	return src
}

// cachedProfileSource is the fallback when the server at url did not give a
// usable document (why): its cached copy, stale, else no profiles at all.
func cachedProfileSource(url string, why error) profileSource {
	reason := why.Error()
	lead := "the model server did not serve profiles"
	if serverGone(why) || errors.Is(why, context.DeadlineExceeded) {
		lead = "the model server did not answer for profiles"
	}
	if c, ok := profiles.ReadCache(url); ok {
		return profileSource{Auto: []byte(c.Automatic), Slots: []byte(c.Slots), Origin: originCache, Stale: true,
			Notes: []string{fmt.Sprintf("wt: note: %s (%s); using the copy fetched from it earlier (stale)", lead, reason)}}
	}
	return profileSource{Origin: originNone,
		Notes: []string{fmt.Sprintf("wt: warning: %s (%s) and no copy is cached; launching without profiles", lead, reason)}}
}

// localProfileSource reads this machine's two files. A missing file is empty
// text (what it always meant: profiles on, none defined; no slot rows); an
// unreadable one keeps its read error.
func localProfileSource() profileSource {
	src := profileSource{Origin: originLocal}
	src.Auto, src.autoErr = readLocalProfileFile(profiles.Path())
	src.Slots, src.slotsErr = readLocalProfileFile(profiles.SlotPath())
	return src
}

func readLocalProfileFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}

// localProfileFilesExist reports whether either local profile file exists
// (a stat; neither file is read).
func localProfileFilesExist() bool {
	for _, p := range []string{profiles.Path(), profiles.SlotPath()} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// profilesOff is WT_PROFILES=off: the automatic profiles are switched off for
// this run (slot profiles are untouched).
func profilesOff() bool { return strings.EqualFold(strings.TrimSpace(os.Getenv("WT_PROFILES")), "off") }

// ensureProfiles fills the app's profile state from profileSource the first
// time a command needs it. newApp leaves it pending (profilesLazy); an app
// built as a literal holds whatever state it was given.
func (a *app) ensureProfiles() {
	if !a.profilesLazy {
		return
	}
	a.profilesLazy = false
	src := a.profileSource(context.Background())
	a.profilesOrigin, a.profilesStale = src.Origin, src.Stale
	store, lerr := profiles.ParseStore(src.Auto)
	if src.autoErr != nil {
		lerr = src.autoErr
	}
	var verr error
	if lerr != nil {
		store = profiles.Store{}
	} else {
		verr = profiles.Validate(store, agentProfileMechanisms, agentRequiredMechanism)
	}
	if profilesOff() {
		store.Enabled = false
	}
	a.profiles, a.profilesLoadErr, a.profilesValidateErr = store, lerr, verr
	if src.slotsErr != nil {
		a.slotChecks, a.slotUnknown, a.slotLoadErr = nil, nil, src.slotsErr
	} else {
		a.slotChecks, a.slotUnknown, a.slotLoadErr = slotStateFrom(src.Slots)
	}
	// A parse error of the server's text (or its cached copy) names where
	// the text came from; this machine's file keeps its plain name.
	if a.slotLoadErr != nil && (src.Origin == originServer || src.Origin == originCache) {
		a.slotLoadErr = fmt.Errorf("%s: %w", a.profileFile("slot-profiles.toml"), a.slotLoadErr)
	}
}

// slotStateFrom parses slot-profiles.toml's bytes and returns what the app
// keeps of it: the static checks (nil when there is no profile or the text
// did not parse), the unknown keys, and the parse error.
func slotStateFrom(data []byte) (checks []profiles.SlotCheck, unknown []string, err error) {
	store, err := profiles.ParseSlots(data)
	if err != nil {
		return nil, nil, err
	}
	if len(store.Profiles) > 0 {
		checks = profiles.ValidateSlots(store, agents.SlotDrivers())
	}
	return checks, store.Unknown, nil
}

// slotState is the app's slot-profile state (filled from profileSource on
// first use): the static checks, the unknown keys and the load error.
func (a *app) slotState() ([]profiles.SlotCheck, []string, error) {
	a.ensureProfiles()
	return a.slotChecks, a.slotUnknown, a.slotLoadErr
}

// profileFile names one of the two profile files for an error or a label:
// the plain name for this machine's file (or an app given its state
// directly), else where the text came from.
func (a *app) profileFile(name string) string {
	switch a.profilesOrigin {
	case originServer:
		return "the model server's " + name
	case originCache:
		return "the cached copy of the model server's " + name
	}
	return name
}

// profileOriginLine is the line `wt profile list|show` start with: where the
// profiles came from, with the stale label for the cached copy. "" for an
// app given its state directly (no source read).
func (a *app) profileOriginLine() string {
	switch a.profilesOrigin {
	case originServer:
		return "profiles from: the model server"
	case originCache:
		return "profiles from: the cached copy of the model server's profiles (stale: the server did not answer)"
	case originLocal:
		return "profiles from: this machine's files"
	case originNone:
		return "profiles from: none (no model server answered and no copy is cached)"
	}
	return ""
}
