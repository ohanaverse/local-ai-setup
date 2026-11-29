package identity

import (
	"fmt"
	"regexp"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

const maxBuildLen = 40

var (
	namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
	datePattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
)

// file is the TOML shape of a catalog file.
type file struct {
	Schema   int     `toml:"schema"`
	Version  string  `toml:"version"`
	Identity []Entry `toml:"identity"`
}

// ParseShipped reads the shipped catalog. The error is for a file that is
// not usable at all: not TOML, a schema other than 1, or no version.
func ParseShipped(data []byte) (Catalog, []Problem, error) {
	return parse(data, "shipped", true)
}

// ParseOverlay reads a user overlay: like ParseShipped, but its version is
// optional.
func ParseOverlay(data []byte) (Catalog, []Problem, error) {
	return parse(data, "overlay", false)
}

func parse(data []byte, source string, needVersion bool) (Catalog, []Problem, error) {
	var f file
	if _, err := toml.Decode(string(data), &f); err != nil {
		return Catalog{}, nil, fmt.Errorf("identity catalog: %w", err)
	}
	if f.Schema != Schema {
		return Catalog{}, nil, fmt.Errorf("identity catalog: schema %d is not supported (want %d)", f.Schema, Schema)
	}
	if needVersion && f.Version == "" {
		return Catalog{}, nil, fmt.Errorf("identity catalog: version is empty")
	}

	c := Catalog{
		Version: f.Version,
		byName:  map[string]int{},
		byRow:   map[rowKey]int{},
	}
	keys := map[string]bool{} // models_dev_key values already kept
	var problems []Problem
	for _, e := range f.Identity {
		e.Source = source
		if msg := c.check(e, keys); msg != "" {
			problems = append(problems, Problem{Entry: e.Name, Msg: msg})
			continue
		}
		i := len(c.entries)
		c.entries = append(c.entries, e)
		c.byName[e.Name] = i
		for _, s := range e.Supersedes {
			c.byName[s] = i
		}
		if e.ModelsDevKey != "" {
			keys[e.ModelsDevKey] = true
		}
		for _, r := range e.Rows {
			c.byRow[rowKey{r.ProviderID, r.ModelName}] = i
		}
	}
	return c, problems, nil
}

// check returns why e cannot join c, or "" when it can. It reports the first
// problem only, so a broken entry yields one Problem.
func (c *Catalog) check(e Entry, keys map[string]bool) string {
	if !namePattern.MatchString(e.Name) {
		return fmt.Sprintf("identity_name %q must match %s", e.Name, namePattern)
	}
	if !namePattern.MatchString(e.Family) {
		return fmt.Sprintf("identity_family %q must match %s", e.Family, namePattern)
	}
	if e.Evidence == "" {
		return "evidence is empty"
	}
	if !datePattern.MatchString(e.Evidence) {
		return "evidence must contain a YYYY-MM-DD date"
	}
	if _, err := time.Parse("2006-01-02", e.CheckedOn); err != nil {
		return fmt.Sprintf("checked_on %q must be a YYYY-MM-DD date", e.CheckedOn)
	}

	if _, taken := c.byName[e.Name]; taken {
		return fmt.Sprintf("identity_name %q is already claimed by an earlier entry", e.Name)
	}
	claimed := map[string]bool{e.Name: true}
	for _, s := range e.Supersedes {
		if !namePattern.MatchString(s) {
			return fmt.Sprintf("supersedes name %q must match %s", s, namePattern)
		}
		if claimed[s] {
			return fmt.Sprintf("supersedes name %q repeats the entry's own name or another superseded name", s)
		}
		if _, taken := c.byName[s]; taken {
			return fmt.Sprintf("supersedes name %q is already claimed by an earlier entry", s)
		}
		claimed[s] = true
	}
	if e.ModelsDevKey != "" && keys[e.ModelsDevKey] {
		return fmt.Sprintf("models_dev_key %q is already claimed by an earlier entry", e.ModelsDevKey)
	}

	seen := map[rowKey]bool{}
	for _, r := range e.Rows {
		if r.ProviderID == "" || r.ModelName == "" {
			return "a row needs a provider_id and a model_name"
		}
		if !validBuild(r.Build) {
			return fmt.Sprintf("build %q must be printable text of at most %d characters", r.Build, maxBuildLen)
		}
		k := rowKey{r.ProviderID, r.ModelName}
		if _, taken := c.byRow[k]; taken || seen[k] {
			return fmt.Sprintf("row %s/%s is already claimed", r.ProviderID, r.ModelName)
		}
		seen[k] = true
	}
	return ""
}

func validBuild(b string) bool {
	if utf8.RuneCountInString(b) > maxBuildLen {
		return false
	}
	for _, r := range b {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
