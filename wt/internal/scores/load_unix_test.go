//go:build unix

package scores

import (
	"path/filepath"
	"syscall"
	"testing"
)

// TestLoadRefusesAFifoWithoutOpeningIt pins the order of the checks: a named
// pipe is refused from the stat, before any open, because opening one for
// reading blocks until a writer appears and would hang every request that
// reads the scores. A regression hangs until the test timeout.
func TestLoadRefusesAFifoWithoutOpeningIt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "scores.toml")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("no fifos here:", err)
	}
	l := newLoader()
	r := l.load(p, nil)
	if r.Usable || r.Info.Problem != problemNotRegular || l.reads != 0 {
		t.Errorf("Usable %v, Problem %q, reads %d", r.Usable, r.Info.Problem, l.reads)
	}
}
