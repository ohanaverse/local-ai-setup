package modelserver

import (
	"net/http"
	"strings"
	"sync"

	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
	"github.com/ohanaverse/local-ai-setup/wt/internal/profilehome"
)

// profiles serves GET /control/v1/profiles: the two profile files as written.
func (s *Server) profiles(w http.ResponseWriter, r *http.Request) {
	doc := modelapi.ProfileDoc{ProfilesVersion: modelapi.ProfilesVersion}
	if s.d.Profiles != nil {
		doc = s.d.Profiles()
	}
	if doc.ProfilesVersion == 0 {
		doc.ProfilesVersion = modelapi.ProfilesVersion
	}
	if doc.Problems == nil {
		doc.Problems = []string{}
	}
	writeJSON(w, http.StatusOK, doc)
}

// defaultProfiles is the default Deps.Profiles: profilehome.Read at each call,
// keeping the last good document when a read yields only problems (an
// unreadable file), like Config does for the registry.
func defaultProfiles() func() modelapi.ProfileDoc {
	var mu sync.Mutex
	var last *modelapi.ProfileDoc
	return func() modelapi.ProfileDoc {
		mu.Lock()
		defer mu.Unlock()
		d := profilehome.Read()
		doc := modelapi.ProfileDoc{
			ProfilesVersion: modelapi.ProfilesVersion,
			Automatic:       modelapi.ProfileFile{Text: d.Automatic},
			Slots:           modelapi.ProfileFile{Text: d.Slots},
			Problems:        append([]string{}, d.Problems...),
		}
		if d.Automatic == "" && d.Slots == "" && len(d.Problems) > 0 && last != nil {
			// The last good copy, saying so and why, on a copy: last itself
			// stays as it was read, so the note is never said twice.
			kept := *last
			kept.Problems = append(append([]string{}, last.Problems...),
				"serving the last good copy: "+strings.Join(d.Problems, "; "))
			return kept
		}
		last = &doc
		return doc
	}
}
