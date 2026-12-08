package modelserver

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
	"github.com/ohanaverse/local-ai-setup/wt/internal/profilehome"
)

// TestProfilesEndpointRequiresToken pins that the profile files, which can
// hold env values, are never served without the bearer token.
func TestProfilesEndpointRequiresToken(t *testing.T) {
	_, ts := newTestServer(t, &fakeLife{snap: serverSnap()}, nil)
	for _, auth := range []string{"", "Bearer wrong"} {
		st, b := callAuth(t, ts, "GET", "/control/v1/profiles", "", auth)
		wantAPIError(t, st, b, http.StatusUnauthorized, modelapi.CodeUnauthorized)
	}
}

// TestProfilesEndpointServesRawText pins that both files come back byte for
// byte, comments and non-ASCII included, so an editor can round-trip them.
func TestProfilesEndpointServesRawText(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(config.ModelHome(), 0o755); err != nil {
		t.Fatal(err)
	}
	auto := "# café ☃\n[a]\nx = 1 # note\n"
	slots := "\n\n# slots\n[b]\ny = \"z\"\n"
	if err := os.WriteFile(profilehome.AutoPath(), []byte(auto), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profilehome.SlotPath(), []byte(slots), 0o600); err != nil {
		t.Fatal(err)
	}
	d := (&fakeLife{snap: serverSnap()}).deps(serverCfg())
	d.Profiles = defaultProfiles()
	_, ts := newTestServerDeps(t, d, nil)
	st, b := call(t, ts, "GET", "/control/v1/profiles", "")
	if st != 200 {
		t.Fatalf("status %d %s", st, b)
	}
	var doc modelapi.ProfileDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ProfilesVersion != modelapi.ProfilesVersion || doc.Automatic.Text != auto || doc.Slots.Text != slots {
		t.Fatalf("doc %+v", doc)
	}
}

// TestProfilesEndpointMissingFiles pins that absent files are a normal 200
// with empty texts and a problems array that is [] and never null.
func TestProfilesEndpointMissingFiles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := (&fakeLife{snap: serverSnap()}).deps(serverCfg())
	d.Profiles = defaultProfiles()
	_, ts := newTestServerDeps(t, d, nil)
	st, b := call(t, ts, "GET", "/control/v1/profiles", "")
	if st != 200 {
		t.Fatalf("status %d %s", st, b)
	}
	if !strings.Contains(string(b), `"problems":[]`) {
		t.Fatalf("body %s", b)
	}
	var doc modelapi.ProfileDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Automatic.Text != "" || doc.Slots.Text != "" {
		t.Fatalf("doc %+v", doc)
	}
}
