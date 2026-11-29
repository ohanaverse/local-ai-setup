package identity

import (
	"strings"
	"testing"
)

// validEntry is one well-formed [[identity]] block; the tests below break it
// one way at a time.
const validEntry = `
[[identity]]
identity_name = "qwen3.8-27b"
identity_family = "qwen3.8"
models_dev_key = "alibaba/qwen3.8-27b"
checked_on = "2026-11-29"
evidence = "ollama tag shares the base; read 2026-11-29"

[[identity.rows]]
provider_id = "omlx"
model_name = "Qwen3.8-27B-8bit"
build = "8bit"
`

const header = "schema = 1\nversion = \"2026-11-29\"\n"

// entryNamed builds a minimal valid entry with the given name and extra
// lines, so a collision test can vary only the field it is about. Extra
// key lines must come before any rows block.
func entryNamed(name, extra string) string {
	return `
[[identity]]
identity_name = "` + name + `"
identity_family = "fam"
checked_on = "2026-11-29"
evidence = "read 2026-11-29"
` + extra
}

func rowBlock(provider, model string) string {
	return "\n[[identity.rows]]\nprovider_id = \"" + provider + "\"\nmodel_name = \"" + model + "\"\n"
}

// TestParseAcceptsAValidCatalog checks the happy path end to end: a
// well-formed entry resolves by its row, is found by name with its build
// kept, and produces no problem and a version.
func TestParseAcceptsAValidCatalog(t *testing.T) {
	c, problems, err := ParseShipped([]byte(header + validEntry))
	if err != nil {
		t.Fatalf("ParseShipped: %v", err)
	}
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	if c.Version != "2026-11-29" {
		t.Errorf("Version = %q", c.Version)
	}
	e, ok := c.Resolve("omlx", "Qwen3.8-27B-8bit")
	if !ok || e.Name != "qwen3.8-27b" || e.Family != "qwen3.8" {
		t.Fatalf("Resolve = %+v, %v", e, ok)
	}
	if e.Source != "shipped" {
		t.Errorf("Source = %q, want shipped", e.Source)
	}
	byName, ok := c.ByName("qwen3.8-27b")
	if !ok || byName.Rows[0].Build != "8bit" {
		t.Fatalf("ByName = %+v, %v", byName, ok)
	}
	if got := len(c.Entries()); got != 1 {
		t.Errorf("Entries = %d, want 1", got)
	}
}

// TestParseOverlaySourceIsOverlay pins the Source tag the two parsers set,
// which Merge and the listing rely on to say where an entry came from.
func TestParseOverlaySourceIsOverlay(t *testing.T) {
	c, problems, err := ParseOverlay([]byte("schema = 1\n" + validEntry))
	if err != nil || len(problems) != 0 {
		t.Fatalf("err = %v, problems = %v", err, problems)
	}
	if e, _ := c.ByName("qwen3.8-27b"); e.Source != "overlay" {
		t.Errorf("Source = %q, want overlay", e.Source)
	}
}

// TestParseDropsEachInvalidEntryWithOneProblem checks that every validation
// rule drops just the broken entry, with exactly one problem naming it, so a
// bad entry never takes the catalog down or reports twice.
func TestParseDropsEachInvalidEntryWithOneProblem(t *testing.T) {
	cases := []struct {
		name  string
		entry string
		want  string // identity_name of the broken entry
	}{
		{"uppercase name", strings.Replace(validEntry, `"qwen3.8-27b"`, `"Qwen3.8-27B"`, 1), "Qwen3.8-27B"},
		{"empty family", strings.Replace(validEntry, `identity_family = "qwen3.8"`, `identity_family = ""`, 1), "qwen3.8-27b"},
		{"empty evidence", strings.Replace(validEntry, `"ollama tag shares the base; read 2026-11-29"`, `""`, 1), "qwen3.8-27b"},
		{"evidence without a date", strings.Replace(validEntry, `read 2026-11-29`, `read today`, 1), "qwen3.8-27b"},
		{"checked_on wrong form", strings.Replace(validEntry, `checked_on = "2026-11-29"`, `checked_on = "29/11/2026"`, 1), "qwen3.8-27b"},
		{"checked_on not a calendar date", strings.Replace(validEntry, `checked_on = "2026-11-29"`, `checked_on = "2026-13-45"`, 1), "qwen3.8-27b"},
		{"build with a control character", strings.Replace(validEntry, `"8bit"`, `"8\u0007bit"`, 1), "qwen3.8-27b"},
		{"build too long", strings.Replace(validEntry, `"8bit"`, `"`+strings.Repeat("x", 41)+`"`, 1), "qwen3.8-27b"},
		{"empty provider_id", strings.Replace(validEntry, `provider_id = "omlx"`, `provider_id = ""`, 1), "qwen3.8-27b"},
		{"empty model_name", strings.Replace(validEntry, `model_name = "Qwen3.8-27B-8bit"`, `model_name = ""`, 1), "qwen3.8-27b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, problems, err := ParseShipped([]byte(header + tc.entry))
			if err != nil {
				t.Fatalf("ParseShipped: %v", err)
			}
			if len(problems) != 1 {
				t.Fatalf("problems = %v, want exactly one", problems)
			}
			if problems[0].Entry != tc.want {
				t.Errorf("problem entry = %q, want %q", problems[0].Entry, tc.want)
			}
			if _, ok := c.ByName(tc.want); ok {
				t.Errorf("invalid entry %q was kept", tc.want)
			}
			if got := len(c.Entries()); got != 0 {
				t.Errorf("Entries = %d, want 0", got)
			}
		})
	}
}

// TestParseKeepsTheFirstOfAClaimedName checks that when a later entry claims
// a name, key, row pair or superseded name an earlier kept entry already
// holds (or the other way round), the later one is dropped with one problem
// and the first stays resolvable, so file order decides.
func TestParseKeepsTheFirstOfAClaimedName(t *testing.T) {
	cases := []struct {
		name   string
		second string
	}{
		{"duplicate identity_name", entryNamed("alpha", rowBlock("p2", "m2"))},
		{"duplicate models_dev_key", entryNamed("beta", "models_dev_key = \"v/alpha\"\n")},
		{"duplicate row pair", entryNamed("beta", rowBlock("p1", "m1"))},
		{"supersedes another entry's name", entryNamed("beta", "supersedes = [\"alpha\"]\n")},
		{"name another entry supersedes", entryNamed("old-alpha", "")},
		{"supersedes a name another entry supersedes", entryNamed("beta", "supersedes = [\"old-alpha\"]\n")},
	}
	first := entryNamed("alpha", "models_dev_key = \"v/alpha\"\nsupersedes = [\"old-alpha\"]\n"+rowBlock("p1", "m1"))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, problems, err := ParseShipped([]byte(header + first + tc.second))
			if err != nil {
				t.Fatalf("ParseShipped: %v", err)
			}
			if len(problems) != 1 {
				t.Fatalf("problems = %v, want exactly one", problems)
			}
			if got := len(c.Entries()); got != 1 {
				t.Fatalf("Entries = %d, want 1", got)
			}
			if e, ok := c.ByName("alpha"); !ok || e.Name != "alpha" {
				t.Errorf("first entry lost: %+v, %v", e, ok)
			}
			if e, ok := c.Resolve("p1", "m1"); !ok || e.Name != "alpha" {
				t.Errorf("first entry's row lost: %+v, %v", e, ok)
			}
		})
	}
}

// TestParseRefusesTheFile checks the whole-file refusals: unparseable TOML,
// a missing or unsupported schema, and (shipped only) an empty version.
func TestParseRefusesTheFile(t *testing.T) {
	bad := map[string]string{
		"invalid toml":   "schema = [",
		"schema two":     "schema = 2\nversion = \"v\"\n",
		"schema missing": "version = \"v\"\n",
	}
	for name, data := range bad {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ParseShipped([]byte(data)); err == nil {
				t.Error("ParseShipped: want an error")
			}
			if _, _, err := ParseOverlay([]byte(data)); err == nil {
				t.Error("ParseOverlay: want an error")
			}
		})
	}
	if _, _, err := ParseShipped([]byte("schema = 1\n")); err == nil {
		t.Error("ParseShipped with no version: want an error")
	}
	if _, _, err := ParseOverlay([]byte("schema = 1\n")); err != nil {
		t.Errorf("ParseOverlay with no version: %v", err)
	}
}

// TestResolveIsExact checks that a row match folds no case and trims no
// space: a near miss must read as unmatched, never as the entry.
func TestResolveIsExact(t *testing.T) {
	c, _, err := ParseShipped([]byte(header + validEntry))
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{"OMLX", "Qwen3.8-27B-8bit"},
		{"omlx", "Qwen3.8-27B-8bit "},
		{"omlx", "qwen3.8-27b-8bit"},
	} {
		if e, ok := c.Resolve(pair[0], pair[1]); ok {
			t.Errorf("Resolve(%q, %q) = %+v, want no match", pair[0], pair[1], e)
		}
	}
}

// TestByNameFollowsSupersedes checks that a retired name still finds the
// entry that replaced it, so old references keep resolving.
func TestByNameFollowsSupersedes(t *testing.T) {
	c, problems, err := ParseShipped([]byte(header + entryNamed("glm-5.3", "supersedes = [\"zai-glm-5.3\"]\n")))
	if err != nil || len(problems) != 0 {
		t.Fatalf("err = %v, problems = %v", err, problems)
	}
	e, ok := c.ByName("zai-glm-5.3")
	if !ok || e.Name != "glm-5.3" {
		t.Fatalf("ByName(superseded) = %+v, %v", e, ok)
	}
}
