package versioncheck

import (
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/buildinfo"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
)

const (
	commitA = "aaaaaaaaaaaa1111111111111111111111111111"
	commitB = "bbbbbbbbbbbb2222222222222222222222222222"
)

// TestCompare: the verdict for each pairing of a local build and a ping, so
// a launch warns only when the two really differ and stays quiet when the
// server cannot say (an older one) or the local build is unstamped.
func TestCompare(t *testing.T) {
	local := buildinfo.Info{Version: "v1-1-gaaaaaaa", Commit: commitA}
	cases := []struct {
		name  string
		local buildinfo.Info
		ping  modelapi.Ping
		want  Kind
	}{
		{"same commit", local, modelapi.Ping{Version: "v1-1-gaaaaaaa", Commit: commitA}, Match},
		{"dirty local, same commit", buildinfo.Info{Version: "v1-1-gaaaaaaa-dirty", Commit: commitA}, modelapi.Ping{Version: "v1", Commit: commitA}, Match},
		{"same first 12 characters", local, modelapi.Ping{Version: "v1", Commit: commitA[:12] + "zzzz"}, Match},
		{"different commit", local, modelapi.Ping{Version: "v2", Commit: commitB}, BuildsDiffer},
		{"epoch differs, equal commits", local, modelapi.Ping{Version: "v1", Commit: commitA, Epoch: modelapi.ClientServerEpoch + 1}, EpochDiffers},
		{"epoch zero is not reported", local, modelapi.Ping{Version: "v1", Commit: commitA}, Match},
		{"epoch equal", local, modelapi.Ping{Version: "v1", Commit: commitA, Epoch: modelapi.ClientServerEpoch}, Match},
		{"no version", local, modelapi.Ping{}, NotReported},
		{"epoch differs, no version or commit", local, modelapi.Ping{Epoch: modelapi.ClientServerEpoch + 1}, EpochDiffers},
		{"epoch differs, no version", local, modelapi.Ping{Commit: commitB, Epoch: modelapi.ClientServerEpoch + 1}, EpochDiffers},
		{"epoch zero, no version (older server)", local, modelapi.Ping{}, NotReported},
		{"local unknown", buildinfo.Info{Version: "unknown", Commit: commitA}, modelapi.Ping{Version: "v1", Commit: commitA}, Unknown},
		{"ping commit empty", local, modelapi.Ping{Version: "v1"}, Unknown},
		{"local commit empty", buildinfo.Info{Version: "v1"}, modelapi.Ping{Version: "v1", Commit: commitA}, Unknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Compare(c.local, c.ping).Kind; got != c.want {
				t.Errorf("Compare kind = %v, want %v", got, c.want)
			}
		})
	}
}

// TestCompareCarriesServer: the result keeps the server's build and epoch so
// `wt version` can print them.
func TestCompareCarriesServer(t *testing.T) {
	r := Compare(buildinfo.Info{Version: "v1", Commit: commitA}, modelapi.Ping{Version: "v2", Commit: commitB, Epoch: 7})
	if r.Server.Version != "v2" || r.Server.Commit != commitB || r.ServerEpoch != 7 {
		t.Errorf("result = %+v, want the server's version, commit and epoch", r)
	}
}

// TestWarning: only the two real mismatches warn, with one line naming both
// update commands, and the epoch line is the stronger one.
func TestWarning(t *testing.T) {
	for _, k := range []Kind{Match, NotReported, Unknown} {
		if w := (Result{Kind: k}).Warning(); w != "" {
			t.Errorf("kind %v Warning = %q, want empty", k, w)
		}
	}
	builds := Result{Kind: BuildsDiffer, Server: buildinfo.Info{Version: "v2"}}.Warning()
	epoch := Result{Kind: EpochDiffers, Server: buildinfo.Info{Version: "v2"}, ServerEpoch: 2}.Warning()
	for name, w := range map[string]string{"builds": builds, "epoch": epoch} {
		if w == "" || strings.Contains(w, "\n") {
			t.Errorf("%s warning = %q, want one non-empty line", name, w)
		}
		if !strings.Contains(w, "wt update") || !strings.Contains(w, "wt-model update") {
			t.Errorf("%s warning = %q, want both update commands", name, w)
		}
	}
	if !strings.Contains(epoch, "incompatible") || strings.Contains(builds, "incompatible") {
		t.Errorf("epoch %q must be stronger than builds %q", epoch, builds)
	}
}

// TestEpochWordingWithoutServerVersion: a server of unknown build omits its
// version but still sends its epoch; the launch warning and `wt version`
// must name it "an unreported build", never print an empty name.
func TestEpochWordingWithoutServerVersion(t *testing.T) {
	r := Result{Kind: EpochDiffers, ServerEpoch: 2}
	for name, s := range map[string]string{"Warning": r.Warning(), "Describe": r.Describe()} {
		if !strings.Contains(s, "an unreported build") {
			t.Errorf("%s = %q, want \"an unreported build\"", name, s)
		}
		for _, bad := range []string{"(,", " ( ", "  "} {
			if strings.Contains(s, bad) {
				t.Errorf("%s = %q, contains %q", name, s, bad)
			}
		}
	}
}

// TestDescribe: `wt version` prints a line for every kind, naming the server
// build when there is one.
func TestDescribe(t *testing.T) {
	srv := buildinfo.Info{Version: "v2", Commit: commitB}
	for _, k := range []Kind{Match, BuildsDiffer, EpochDiffers, NotReported, Unknown} {
		if d := (Result{Kind: k, Server: srv, ServerEpoch: 2}).Describe(); d == "" {
			t.Errorf("kind %v Describe is empty", k)
		}
	}
	if d := (Result{Kind: Match, Server: srv}).Describe(); !strings.Contains(d, "v2") {
		t.Errorf("Describe = %q, want the server version", d)
	}
	if d := (Result{Kind: Match, Server: srv}).Describe(); !strings.Contains(d, "matches this client") {
		t.Errorf("Match Describe = %q, want \"matches this client\"", d)
	}
	if d := (Result{Kind: NotReported}).Describe(); !strings.Contains(d, "does not report a version") {
		t.Errorf("NotReported Describe = %q, want \"does not report a version\"", d)
	}
}
