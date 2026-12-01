package modelsetup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ohanaverse/local-ai-setup/wt/internal/config"
	"github.com/ohanaverse/local-ai-setup/wt/internal/modelmode"
)

// ScanStatus is how one bounded read of a file ended.
type ScanStatus int

const (
	// ScanRead: the whole file was read.
	ScanRead ScanStatus = iota
	// ScanAbsent: there is no such file (a dangling link included).
	ScanAbsent
	// ScanSkipped: the file is larger than the cap; only its first bytes
	// were read.
	ScanSkipped
	// ScanFailed: the path is not a regular file (a directory, a FIFO, a
	// device, a link to one) or could not be read.
	ScanFailed
)

// ScanFS is the read-only file access the stale-copy scan has. It is its own
// seam, apart from FS, because it reads files that are not the setup's own
// (a user's agent configs and session transcripts) and so refuses in a test
// binary unless a test hands it a fake.
type ScanFS interface {
	// ReadCapped reads at most max bytes of the regular file at path.
	// ScanSkipped returns the first max bytes of a larger file.
	ReadCapped(path string, max int64) (data []byte, st ScanStatus, err error)
	// Walk calls visit with the path of every regular file under root, in
	// no promised order, never following a symlink. A missing root visits
	// nothing and is no error. An error from visit stops the walk and is
	// returned.
	Walk(root string, visit func(path string) error) error
}

const (
	// ScanMaxFileBytes is how much of one file the scan reads.
	ScanMaxFileBytes = 4 << 20
	// ScanMaxTranscriptFiles is how many transcript files one scan reads
	// before it stops and says so.
	ScanMaxTranscriptFiles = 2000
)

// ScanTranscriptBudget is the time the transcript walk may take, all roots
// together. A var so a test can shrink it.
var ScanTranscriptBudget = 20 * time.Second

// ScanOptions says what a scan covers beyond its fixed list.
type ScanOptions struct {
	// Transcripts adds the agents' session transcripts (walked, bounded).
	Transcripts bool
	// Skip lists paths left out of the scan because the caller reports them
	// itself (token status lists the files that hold the token).
	Skip []string
}

// StaleReport is where a token may still be held after it changed. Every
// field holds names only: a path, or a line about a path. No byte of any
// file read is kept.
type StaleReport struct {
	// Holding: files whose content contains the token, in list order.
	Holding []string
	// Skipped: locations not (fully) read. A file over the cap or unreadable
	// is its plain path; a transcript root that hit the file cap, the time
	// bound or a cancelled context is a line naming the root and the bound;
	// with no scan seam every location is "path: scan not available".
	Skipped []string
	// Reminders: the holders no scan can look at.
	Reminders []string
	// NoToken is true when there was no token to look for (the old file was
	// missing, empty or unreadable). Nothing was scanned, so the report must
	// say that instead of the reassuring "no known file holds the old token".
	NoToken bool
	// Orphan is <config home>/agent-wt/model-server.token when it exists: an
	// earlier setup's token file that nothing reads (never read here).
	Orphan string
	// Checked: every location looked at, for the plan text and tests.
	Checked []string
}

const (
	reminderSessions = "running agent sessions hold the old token in their environment: relaunch them"
	reminderRemote   = "remote clients hold their own copy: copy the new token with wt token import on the client"
)

// ScanStale looks for copies of token in the places a wt-model token is
// known to be copied to, and reports their names. It never returns or logs a
// byte of any file, and token == "" matches nothing. The server's own token
// file (st.Token.Path) is never scanned. The fixed list is cheap and bounded
// (each file capped at ScanMaxFileBytes); the transcript walk is bounded in
// files and time and stops at a cancelled ctx.
func ScanStale(ctx context.Context, env Env, st ServiceState, token string, o ScanOptions) StaleReport {
	r := StaleReport{Reminders: []string{reminderSessions, reminderRemote}}
	scan := env.Scan
	available := scan != nil
	// An empty token matches nothing, so reading the files would only buy a
	// false "none holds it". Nothing is scanned; the orphan look below still
	// runs, since it reads nothing.
	r.NoToken = token == ""

	skip := map[string]bool{}
	for _, p := range o.Skip {
		skip[filepath.Clean(p)] = true
	}
	if st.Token.Path != "" {
		skip[filepath.Clean(st.Token.Path)] = true
	}
	// want says whether a location is looked at, and counts it as Checked.
	seen := map[string]bool{}
	want := func(p string) bool {
		p = filepath.Clean(p)
		if seen[p] || skip[p] {
			return false
		}
		seen[p] = true
		r.Checked = append(r.Checked, p)
		return true
	}
	matches := func(data []byte) bool {
		return token != "" && bytes.Contains(data, []byte(token))
	}

	for _, p := range fixedScanList(env, st) {
		if r.NoToken {
			break
		}
		if !want(p) {
			continue
		}
		if !available {
			r.Skipped = append(r.Skipped, p+": scan not available")
			continue
		}
		data, status, _ := scan.ReadCapped(p, ScanMaxFileBytes)
		switch status {
		case ScanRead:
		case ScanSkipped, ScanFailed:
			r.Skipped = append(r.Skipped, p)
		default: // ScanAbsent: nothing there, nothing to report
			continue
		}
		if status != ScanFailed && matches(data) {
			r.Holding = append(r.Holding, p)
		}
	}

	// The orphan is found by a look through env.FS, not read through the scan
	// seam, so it is reported even when Env.Scan is nil; it is not reported
	// when it is the server's own token file.
	if st.ConfigHome != "" {
		orphan := filepath.Join(st.ConfigHome, "agent-wt", "model-server.token")
		if filepath.Clean(orphan) != filepath.Clean(st.Token.Path) {
			if _, err := env.FS.Lstat(orphan); err == nil {
				r.Orphan = orphan
			}
		}
	}

	if !o.Transcripts || st.Home == "" || r.NoToken {
		return r
	}
	roots := []string{
		filepath.Join(st.Home, ".claude", "projects"),
		filepath.Join(st.Home, ".pi", "agent", "sessions"),
	}
	walkCtx, cancel := context.WithTimeout(ctx, ScanTranscriptBudget)
	defer cancel()
	files := 0
	errCap := errors.New("transcript file cap reached")
	for _, root := range roots {
		if !want(root) {
			continue
		}
		if !available {
			r.Skipped = append(r.Skipped, root+": scan not available")
			continue
		}
		if ctx.Err() != nil {
			r.Skipped = append(r.Skipped, root+": not scanned, the run was cancelled")
			continue
		}
		err := scan.Walk(root, func(p string) error {
			if err := walkCtx.Err(); err != nil {
				return err
			}
			if files >= ScanMaxTranscriptFiles {
				return errCap
			}
			files++
			data, status, _ := scan.ReadCapped(p, ScanMaxFileBytes)
			if status == ScanSkipped || status == ScanFailed {
				r.Skipped = append(r.Skipped, p)
			}
			if (status == ScanRead || status == ScanSkipped) && matches(data) {
				r.Holding = append(r.Holding, p)
			}
			return nil
		})
		switch {
		case err == nil:
		case errors.Is(err, errCap):
			r.Skipped = append(r.Skipped, fmt.Sprintf("%s: stopped after %d files (the cap)", root, ScanMaxTranscriptFiles))
		case ctx.Err() != nil:
			r.Skipped = append(r.Skipped, root+": stopped, the run was cancelled")
		case errors.Is(err, context.DeadlineExceeded):
			r.Skipped = append(r.Skipped, fmt.Sprintf("%s: stopped after the %s time bound", root, ScanTranscriptBudget))
		default:
			r.Skipped = append(r.Skipped, root+": could not be walked")
		}
	}
	return r
}

// fixedScanList is the fixed list of files that may hold a copy of the
// server's token, in report order. Shell profiles are not on it (v1).
func fixedScanList(env Env, st ServiceState) []string {
	var l []string
	if t := env.Config.Read().Table; t != nil && t.TokenFile != "" {
		p, err := config.ExpandHome(t.TokenFile)
		if err != nil {
			p = t.TokenFile // keep the raw path when ~ cannot be expanded
		}
		if filepath.Clean(p) != filepath.Clean(st.Token.Path) {
			l = append(l, p)
		}
	}
	if st.ConfigHome != "" {
		l = append(l, modelmode.RemoteTokenPath(st.ConfigHome))
	}
	if st.Home != "" {
		l = append(l, filepath.Join(st.Home, ".pi", "agent", "models.json"))
	}
	if st.ConfigHome != "" {
		l = append(l,
			filepath.Join(st.ConfigHome, "agent-wt", "slot-profiles.toml"),
			filepath.Join(st.ConfigHome, "agent-wt", "config.toml"))
	}
	return l
}

// realScan is the real scan seam: osScan, except in a test binary, where it
// refuses so no test reads a developer's agent files.
type realScan struct{}

func (realScan) ReadCapped(p string, max int64) ([]byte, ScanStatus, error) {
	if testing.Testing() {
		return nil, ScanFailed, errUnderTest
	}
	return osScan{}.ReadCapped(p, max)
}

func (realScan) Walk(root string, visit func(string) error) error {
	if testing.Testing() {
		return errUnderTest
	}
	return osScan{}.Walk(root, visit)
}

// osScan is the unguarded implementation, tested directly in a temp
// directory.
type osScan struct{}

// ReadCapped reads a regular file, or the regular file a symlink names
// (followed once). It never blocks on a FIFO or device: those are refused
// from the file's type, and the open is non-blocking in case the path
// changes between the look and the open.
func (osScan) ReadCapped(p string, max int64) ([]byte, ScanStatus, error) {
	li, err := os.Lstat(p)
	if err != nil {
		return nil, absentOrFailed(err), err
	}
	if li.Mode()&fs.ModeSymlink != 0 {
		si, err := os.Stat(p)
		if err != nil {
			return nil, absentOrFailed(err), err
		}
		li = si
	}
	if !li.Mode().IsRegular() {
		return nil, ScanFailed, fmt.Errorf("%s is not a regular file", p)
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, absentOrFailed(err), err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, ScanFailed, err
	}
	if !fi.Mode().IsRegular() {
		return nil, ScanFailed, fmt.Errorf("%s is not a regular file", p)
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, ScanFailed, err
	}
	if int64(len(data)) > max {
		return data[:max], ScanSkipped, nil
	}
	return data, ScanRead, nil
}

func absentOrFailed(err error) ScanStatus {
	if errors.Is(err, fs.ErrNotExist) {
		return ScanAbsent
	}
	return ScanFailed
}

// Walk visits the regular files under root. A directory it cannot read is
// left out; only an error from visit stops it.
func (osScan) Walk(root string, visit func(string) error) error {
	var stop error
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && p != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // directories are entered; links, FIFOs and devices are not visited
		}
		if verr := visit(p); verr != nil {
			stop = verr
			return verr
		}
		return nil
	})
	if stop != nil {
		return stop
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
