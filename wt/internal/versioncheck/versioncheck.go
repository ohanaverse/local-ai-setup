// Package versioncheck compares the build of the session client with the one
// the model server reports in its ping, and words the result for `wt version`
// and the launch warning. It is pure: no git, no I/O.
package versioncheck

import (
	"fmt"

	"github.com/ohanaverse/local-ai-setup/wt/internal/buildinfo"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelapi"
)

// Kind is the verdict of a comparison.
type Kind int

const (
	// Match: the two builds are the same commit (and the epochs agree).
	Match Kind = iota
	// BuildsDiffer: the commits differ; the pair may still work.
	BuildsDiffer
	// EpochDiffers: the server reports a compatibility epoch the client lacks.
	EpochDiffers
	// NotReported: the server sent no version (an older server).
	NotReported
	// Unknown: the local build is unstamped, or a commit is missing.
	Unknown
)

// Result is one comparison and what is needed to print it.
type Result struct {
	Kind        Kind
	Server      buildinfo.Info
	ServerEpoch int
}

// commitLen is how many characters of a commit are compared.
const commitLen = 12

func prefix(s string) string {
	if len(s) > commitLen {
		return s[:commitLen]
	}
	return s
}

// Compare judges the local build against the server's ping. The epoch comes
// first: a nonzero server epoch other than modelapi.ClientServerEpoch is
// EpochDiffers whatever the commits say.
func Compare(local buildinfo.Info, p modelapi.Ping) Result {
	r := Result{
		Server:      buildinfo.Info{Version: p.Version, Commit: p.Commit},
		ServerEpoch: p.Epoch,
	}
	switch {
	case p.Epoch != 0 && p.Epoch != modelapi.ClientServerEpoch:
		r.Kind = EpochDiffers
	case p.Version == "":
		r.Kind = NotReported
	case !local.Known() || local.Commit == "" || p.Commit == "":
		r.Kind = Unknown
	case prefix(local.Commit) == prefix(p.Commit):
		r.Kind = Match
	default:
		r.Kind = BuildsDiffer
	}
	return r
}

// Warning is one line for the launch, or "" when there is nothing to warn of.
func (r Result) Warning() string {
	switch r.Kind {
	case BuildsDiffer:
		return fmt.Sprintf("wt: the model server runs %s, a different build than this client; update with `wt update` (client) and `wt-model update` (server)", r.Server.Version)
	case EpochDiffers:
		return fmt.Sprintf("wt: this client and the model server (%s, epoch %d) are incompatible; run `wt update` (client) and `wt-model update` (server) before relying on it", r.serverName(), r.ServerEpoch)
	}
	return ""
}

// serverName is the server's version, or "an unreported build" when its ping
// carried none (a server of unknown build still sends its epoch).
func (r Result) serverName() string {
	if r.Server.Version == "" {
		return "an unreported build"
	}
	return r.Server.Version
}

// Describe is the server half of the `wt version` output, for every kind.
func (r Result) Describe() string {
	switch r.Kind {
	case Match:
		return "model server: " + r.Server.Version + " (same build as this client)"
	case BuildsDiffer:
		return "model server: " + r.Server.Version + " (a different build than this client)"
	case EpochDiffers:
		return fmt.Sprintf("model server: %s (incompatible: server epoch %d, client epoch %d)", r.serverName(), r.ServerEpoch, modelapi.ClientServerEpoch)
	case NotReported:
		return "model server: version not reported (an older server)"
	}
	if r.Server.Version != "" {
		return "model server: " + r.Server.Version + " (cannot compare: a build commit is unknown)"
	}
	return "model server: cannot compare (a build commit is unknown)"
}
