package identity

import (
	"os"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// seedDraftPath is the dated draft the shipped catalog was seeded from,
// relative to this package's directory.
const seedDraftPath = "../../../docs/superpowers/plans/2026-11-29-identity-seed-draft.toml"

// hypotheticalPrefix marks a draft row that was not registered when the
// draft was written; the catalog still lists the row, under its plain name.
const hypotheticalPrefix = "(hypothetical) "

// seedDeviations lists the draft rows ("provider_id/model_name") the shipped
// catalog deliberately maps to another identity than the draft proposed.
// Every entry is a reviewed decision and says why in one line.
var seedDeviations = map[string]struct {
	want string // the identity_name the catalog gives the row
	why  string
}{}

type seedDraft struct {
	Draft []struct {
		OldCanonical   string   `toml:"old_canonical"`
		IdentityFamily string   `toml:"identity_family"`
		IdentityName   string   `toml:"identity_name"`
		Rows           []string `toml:"rows"`
		Confidence     string   `toml:"confidence"`
		Note           string   `toml:"note"`
	} `toml:"draft"`
}

// TestShippedCatalogHasNoProblems: the seeded catalog must load with no
// note at all (every wt-model start would print one) and must actually hold
// the seed, not an empty file.
func TestShippedCatalogHasNoProblems(t *testing.T) {
	l := Load("")
	if len(l.Notes) != 0 {
		t.Fatalf("notes = %v", l.Notes)
	}
	if n := len(l.Catalog.Entries()); n < 40 {
		t.Errorf("shipped catalog has %d entries, want at least 40", n)
	}
}

// TestSeedDraftRowsResolveToTheDraftIdentities holds the shipped catalog to
// the reviewed draft it was seeded from: every draft row resolves to the
// draft's identity (name and family), unless seedDeviations records why
// not. The draft's pseudo-row entry (no identity_name) must stay without an
// identity, since those rows are never models.
func TestSeedDraftRowsResolveToTheDraftIdentities(t *testing.T) {
	data, err := os.ReadFile(seedDraftPath)
	if err != nil {
		t.Fatal(err)
	}
	var d seedDraft
	if _, err := toml.Decode(string(data), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Draft) == 0 {
		t.Fatal("draft has no entries")
	}
	c := Load("").Catalog
	for _, e := range d.Draft {
		for _, raw := range e.Rows {
			row := strings.TrimPrefix(raw, hypotheticalPrefix)
			provider, model, ok := strings.Cut(row, "/")
			if !ok {
				t.Errorf("draft row %q has no provider", raw)
				continue
			}
			got, found := c.Resolve(provider, model)
			if e.IdentityName == "" {
				if !NoIdentity(provider, model) {
					t.Errorf("draft row %q has no identity but NoIdentity is false", row)
				}
				if found {
					t.Errorf("pseudo row %q resolves to %q", row, got.Name)
				}
				continue
			}
			want, wantFamily := e.IdentityName, e.IdentityFamily
			if dev, ok := seedDeviations[row]; ok {
				want, wantFamily = dev.want, ""
			}
			if !found {
				t.Errorf("draft row %q does not resolve (draft identity %q)", row, e.IdentityName)
				continue
			}
			if got.Name != want {
				t.Errorf("draft row %q resolves to %q, want %q", row, got.Name, want)
			}
			if wantFamily != "" && got.Family != wantFamily {
				t.Errorf("draft row %q: identity_family %q, want %q", row, got.Family, wantFamily)
			}
		}
	}
	for row, dev := range seedDeviations {
		if strings.TrimSpace(dev.why) == "" {
			t.Errorf("seedDeviations[%q] has no reason", row)
		}
	}
}
