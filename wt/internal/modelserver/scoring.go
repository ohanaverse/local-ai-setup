package modelserver

import (
	"strings"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
	"github.com/ohanaverse/local-ai-setup/wt/internal/identity"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
	"github.com/ohanaverse/local-ai-setup/wt/internal/scores"
)

// Scoring is one read of the scores: the scores file's Result, the identity
// catalog it was resolved against and the Joiner over both. A request takes
// one Scoring and uses it for everything it answers, so its rows and its
// status come from the same read.
type Scoring struct {
	Result  scores.Result
	Catalog *identity.Catalog
	Join    scores.Joiner
}

// defaultScoring is the production Deps.Scoring: the identity catalog (the
// shipped one plus the user's overlay) and the scores file, both read for
// this call, so an overlay edit or a new scores file shows on the next request
// without a restart. The scores file goes through scores.Load's stat-keyed
// cache; the catalog is parsed afresh each time (measured under 3 ms a call,
// see BenchmarkDefaultScoring). It never fails: what is wrong is the
// Result's Info.Problem and Notes, and the catalog's notes.
//
// The wt-model home's [scoring] table is read through config.ScoringSettings
// so that a config.toml that does not parse, or a [scoring] file value that
// is refused, is not lost when the default path takes over: the host's detail
// leads the Notes (as `wt-model model list` shows it), and when the scores
// file is then unusable the Problem a session sees gains one path-free clause
// naming the cause. A usable file answers as before: sessions are told
// nothing about a setting the host fell back from.
func defaultScoring() Scoring {
	l := identity.Load(identity.DefaultOverlayPath())
	sh, warns, serr := config.ScoringSettings()
	var pre []string
	if serr != nil {
		pre = append(pre, "scores: "+serr.Error()+"; the default scores file is used")
		sh = config.ScoringHome{}
	}
	for _, w := range warns {
		pre = append(pre, "scores: "+w)
	}
	res := scores.Load(scores.Path(sh.File), &l.Catalog)
	if len(pre) > 0 {
		// A fresh slice: res.Notes may be the process cache's own.
		res.Notes = append(pre, res.Notes...)
		if !res.Usable && res.Info.Problem != "" {
			res.Info.Problem += settingFaultClause
		}
	}
	return Scoring{Result: res, Catalog: &l.Catalog, Join: scores.NewJoiner(&l.Catalog, res.Index)}
}

// settingFaultClause ends a session's scores problem when the host's [scoring]
// setting was refused and the default path was read instead. It names no path
// and no value.
const settingFaultClause = " (the wt-model config.toml [scoring] setting was not used)"

// scoring is this request's read through Deps.Scoring; the zero Scoring (no
// scores, a nil Joiner) when the seam is unset.
func (s *Server) scoring() Scoring {
	if s.d.Scoring == nil {
		return Scoring{}
	}
	return s.d.Scoring()
}

// scoresInfoWire is the scores status a session receives. The host path
// never goes on the wire: Result.Info.Problem is path-free by contract, and
// every occurrence of Result.Path a problem might still hold is replaced by
// "the scores file" all the same. Each string is cleaned and capped.
func scoresInfoWire(r scores.Result) modelapi.ScoresInfo {
	problem := r.Info.Problem
	if r.Path != "" {
		problem = strings.ReplaceAll(problem, r.Path, "the scores file")
	}
	return modelapi.ScoresInfo{
		Scorer:      wireText(r.Info.Scorer, modelapi.MaxScoresName),
		GeneratedAt: wireText(r.Info.GeneratedAt, modelapi.MaxScoresName),
		Problem:     wireText(problem, modelapi.MaxScoresProblem),
	}
}

// wireText is the host's clamp on a score string it sends: one printable line
// of at most maxRunes runes (modelapi.ClampScore, the clamp every reader of
// the wire shares).
func wireText(s string, maxRunes int) string {
	return modelapi.ClampScore(s, maxRunes)
}
