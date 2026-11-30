package scores

import (
	"fmt"
	"math"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"github.com/ohanaverse/local-ai-setup/wt/internal/identity"
)

// The one-line reasons a file gives no scores at all. PR2 prints them
// verbatim, so none names a path.
const (
	problemSyntax   = "scores file is not valid TOML"
	problemNoSchema = "scores file has no integer schema (wt reads schema 1)"
	problemSchema   = "scores file schema %d is not supported (wt reads schema 1)"
	problemEmpty    = "scores file has no usable entries"
)

const notePrefix = "scores: "

// rawEntry is an entry that passed its own rules, with its 1-based position
// in the file's models array (the number a note names).
type rawEntry struct {
	Pos int
	Entry
}

// rawDoc is what the file says before any catalog is consulted: the header,
// the entries that passed their own rules in file order, and the notes so far.
// fatal means no scores at all (info.Problem says why).
type rawDoc struct {
	info    Info
	fatal   bool
	entries []rawEntry
	notes   []string
}

func (d *rawDoc) note(format string, args ...any) {
	d.notes = append(d.notes, notePrefix+fmt.Sprintf(format, args...))
}

// Parse reads the text of a scores file against the identity catalog; there is
// no cache and no file. It never fails: a file that gives no scores is a
// Result that is not Usable, with Info.Problem saying why.
func Parse(data []byte, cat *identity.Catalog) Result {
	return resolve(parseFile(data), cat)
}

// resolve turns what the file says into a Result: the index of entries by
// identity name (the first of two entries naming one identity wins), the notes
// capped, Usable set. It copies every slice, so a Result never aliases a
// rawDoc. Path is left to the loader.
func resolve(raw rawDoc, cat *identity.Catalog) Result {
	_ = cat // the catalog's rules (duplicates, supersedes, version) come with the join
	res := Result{Info: raw.info, Usable: !raw.fatal}
	res.Info.StaleSources = append([]string{}, raw.info.StaleSources...)
	notes := raw.notes
	if len(notes) > maxNotes {
		more := len(notes) - maxNotes
		notes = append(slices.Clone(notes[:maxNotes]), fmt.Sprintf("%s%d more notes not shown", notePrefix, more))
	} else {
		notes = slices.Clone(notes)
	}
	res.Notes = notes
	if raw.fatal {
		return res
	}
	m := make(map[string]Entry, len(raw.entries))
	for _, e := range raw.entries {
		if _, dup := m[e.IdentityName]; dup {
			continue
		}
		m[e.IdentityName] = e.Entry
	}
	res.Index = Index{m: m}
	return res
}

// parseFile reads the text of a scores file without the catalog: the header
// and each entry against its own rules. Values are decoded as any, so only
// syntax fails the decode and one odd key cannot unrate a model.
func parseFile(data []byte) rawDoc {
	var doc map[string]any
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return rawDoc{info: Info{Problem: problemSyntax}, fatal: true}
	}
	schema, ok := doc["schema"].(int64)
	if !ok {
		return rawDoc{info: Info{Problem: problemNoSchema}, fatal: true}
	}
	if schema != Schema {
		return rawDoc{info: Info{Problem: fmt.Sprintf(problemSchema, schema)}, fatal: true}
	}
	var d rawDoc
	d.parseHeader(doc)
	for i, v := range modelsOf(doc["models"]) {
		pos := i + 1
		m, ok := v.(map[string]any)
		if !ok {
			d.note("entry #%d dropped: not a table", pos)
			continue
		}
		e, reason := parseEntry(m)
		if reason != "" {
			d.note("entry #%d dropped: %s", pos, reason)
			continue
		}
		if e.Scored() && !e.HasSort {
			d.note("entry #%d has no usable sort; it sorts last", pos)
		}
		d.entries = append(d.entries, rawEntry{Pos: pos, Entry: e})
	}
	if len(d.entries) == 0 {
		d.info.Problem = problemEmpty
		d.fatal = true
	}
	return d
}

// modelsOf reads the models value as a list: an array of tables
// ([[models]]) or an inline array.
func modelsOf(v any) []any {
	switch t := v.(type) {
	case []map[string]any:
		out := make([]any, len(t))
		for i, m := range t {
			out[i] = m
		}
		return out
	case []any:
		return t
	}
	return nil
}

// parseHeader fills d.info from the top-level keys. A bad scorer or
// generated_at is not fatal: the scores stay usable and a note says what was
// ignored.
func (d *rawDoc) parseHeader(doc map[string]any) {
	d.info.StaleSources = []string{}
	if s, ok := doc["scorer"].(string); ok && validLabel(s) {
		d.info.Scorer = s
	} else {
		d.note("scorer is not a valid label (ignored)")
	}
	if s, ok := timeString(doc["generated_at"]); ok {
		d.info.GeneratedAt = s
	} else {
		d.note("generated_at is not an RFC 3339 time")
	}
	d.info.ScorerVersion = d.version(doc, "scorer_version")
	d.info.CatalogVersion = d.version(doc, "catalog_version")

	sources, _ := doc["sources"].(map[string]any)
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if !printable(name) || utf8.RuneCountInString(name) > maxVersion {
			d.note("source %q skipped: its name must be at most %d printable characters", name, maxVersion)
			continue
		}
		src, _ := sources[name].(map[string]any)
		if status, _ := src["status"].(string); status != "ok" {
			d.info.StaleSources = append(d.info.StaleSources, name)
		}
	}
}

// version reads an optional version string: absent is "", a string that is
// not printable or is over maxVersion runes (or not a string) is "" with a note.
func (d *rawDoc) version(doc map[string]any, key string) string {
	v, present := doc[key]
	if !present {
		return ""
	}
	if s, ok := v.(string); ok && printable(s) && utf8.RuneCountInString(s) <= maxVersion {
		return s
	}
	d.note("%s must be at most %d printable characters (ignored)", key, maxVersion)
	return ""
}

// validLabel is the scorer's shape: [a-z0-9._-]{1,40}.
func validLabel(s string) bool {
	if s == "" || len(s) > maxVersion {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// timeString reads a TOML datetime or an RFC 3339 string as RFC 3339 in UTC.
func timeString(v any) (string, bool) {
	switch t := v.(type) {
	case time.Time:
		return t.UTC().Format(time.RFC3339), true
	case string:
		if p, err := time.Parse(time.RFC3339, t); err == nil {
			return p.UTC().Format(time.RFC3339), true
		}
	}
	return "", false
}

// parseEntry reads one models entry. A non-empty reason means the entry is
// dropped. An absent or non-finite sort on a scored entry is not a reason (the
// entry is kept and sorts last), and a wrong-typed optional key reads as
// absent.
func parseEntry(m map[string]any) (e Entry, reason string) {
	name, _ := m["identity_name"].(string)
	if name == "" || !printable(name) {
		return e, "identity_name is missing or not printable text"
	}
	e.IdentityName = name
	if f, ok := m["identity_family"].(string); ok {
		if !printable(f) {
			return e, "identity_family is not printable text"
		}
		e.IdentityFamily = f
	}
	display, _ := m["display"].(string)
	if n := utf8.RuneCountInString(display); n < 1 || n > maxDisplay || !printable(display) {
		return e, fmt.Sprintf("display must be 1 to %d printable characters", maxDisplay)
	}
	e.Display = display

	assess, _ := m["assessment"].(map[string]any)
	attrs, _ := m["attributes"].(map[string]any)
	var ok bool
	if e.Label, ok = optionalText(assess, "label", maxLabel); !ok {
		return Entry{}, fmt.Sprintf("label must be at most %d printable characters", maxLabel)
	}
	if e.Summary, ok = optionalText(assess, "summary", maxSummary); !ok {
		return Entry{}, fmt.Sprintf("summary must be at most %d printable characters", maxSummary)
	}

	if e.Scored() {
		switch v := m["sort"].(type) {
		case int64:
			e.Sort, e.HasSort = float64(v), true
		case float64:
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				e.Sort, e.HasSort = v, true
			}
		}
		e.Rated = true
		if r, ok := assess["rated"].(bool); ok {
			e.Rated = r
		}
	}
	switch c, _ := assess["confidence"].(string); c {
	case "high", "medium", "low", "none":
		e.Confidence = c
	}
	e.MeasuredAt, _ = timeString(assess["measured_at"])

	if b, ok := attrs["open_weights"].(bool); ok {
		e.OpenWeights = b
	}
	if b, ok := attrs["tool_call"].(bool); ok {
		e.ToolCall, e.HasToolCall = b, true
	}
	switch v := attrs["context_ceiling"].(type) {
	case int64:
		if v >= 1 && v <= math.MaxInt32 {
			e.ContextCeiling = int(v)
		}
	case float64:
		if v >= 1 && v <= math.MaxInt32 && v == math.Trunc(v) {
			e.ContextCeiling = int(v)
		}
	}
	return e, ""
}

// optionalText reads an optional text key capped at limit runes: absent or not
// a string reads as "" (fine); a string over the cap or not printable is not ok.
func optionalText(m map[string]any, key string, limit int) (string, bool) {
	s, isString := m[key].(string)
	if !isString {
		return "", true
	}
	if utf8.RuneCountInString(s) > limit || !printable(s) {
		return "", false
	}
	return s, true
}
