package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ohanaverse/local-ai-setup/wt/internal/buildinfo"
)

// Where the installer and a ref's head live; LOCAL_AI_INSTALL_URL and
// LOCAL_AI_HEAD_URL replace them (tests, mirrors), the way install.sh's
// LOCAL_AI_TARBALL_URL replaces its download URL.
const (
	installURLFmt = "https://raw.githubusercontent.com/ohanaverse/local-ai-setup/%s/install.sh"
	headURLFmt    = "https://api.github.com/repos/ohanaverse/local-ai-setup/commits/%s"
	maxBody       = 8 << 20
	shortLen      = 12
)

// ValidRef reports whether ref may be put in a URL and an environment
// variable: only [A-Za-z0-9._/-], no "..", not starting with "-" or "/".
func ValidRef(ref string) bool {
	if ref == "" || strings.Contains(ref, "..") || ref[0] == '-' || ref[0] == '/' {
		return false
	}
	for _, r := range ref {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '/', r == '-':
		default:
			return false
		}
	}
	return true
}

func (e Env) getenv(k string) string {
	if e.Getenv != nil {
		return e.Getenv(k)
	}
	return os.Getenv(k)
}

func short(sha string) string {
	if len(sha) > shortLen {
		return sha[:shortLen]
	}
	return sha
}

// RunClient updates (or, with check, only checks) a machine with no usable
// checkout by running the repo's install.sh for ref. Exit codes: 0 done, up to
// date or update available (--check), 1 could not start or could not check, 2
// the installer failed, 3 approval missing or declined. With no terminal and
// no --yes nothing is downloaded.
func RunClient(ctx context.Context, ref string, check, yes bool, env Env) (int, error) {
	out := env.Out
	if out == nil {
		out = io.Discard
	}
	ref = strings.TrimSpace(ref)
	if !ValidRef(ref) {
		return 1, fmt.Errorf("invalid --ref %q: use letters, digits and . _ / - only, no \"..\", and not a leading - or /", ref)
	}
	fetch := env.Fetch
	if fetch == nil {
		fetch = realFetch
	}
	if check {
		return clientCheck(ctx, ref, env, fetch, out)
	}
	yes = yes || env.Yes
	if !yes && (!env.Interactive || env.Confirm == nil) {
		return 3, ErrApprovalMissing
	}
	src := env.getenv("LOCAL_AI_INSTALL_URL")
	if src == "" {
		src = fmt.Sprintf(installURLFmt, ref)
	}
	script, err := fetch(ctx, src)
	if err != nil {
		return 1, fmt.Errorf("could not download %s: %w", src, err)
	}
	if len(script) == 0 {
		return 1, fmt.Errorf("could not download %s: empty answer", src)
	}
	fmt.Fprintf(out, "Downloaded the installer from %s (%d bytes)\n", src, len(script))
	if !yes {
		q := fmt.Sprintf("Run the installer downloaded from %s (%d bytes) with bash? It rebuilds and reinstalls the wt client from ref %s.", src, len(script), ref)
		ok, err := env.Confirm(q)
		if err != nil {
			if errors.Is(err, ErrApprovalMissing) {
				return 3, ErrApprovalMissing
			}
			return 1, err
		}
		if !ok {
			return 3, ErrDeclined
		}
	}
	write := env.WriteTemp
	if write == nil {
		write = realWriteTemp
	}
	path, remove, err := write(script)
	if err != nil {
		return 1, fmt.Errorf("could not save the installer: %w", err)
	}
	defer remove()
	fmt.Fprintf(out, "Running the installer for ref %s\n", ref)
	// env adds LOCAL_AI_REF; a Run that sets no stdin reads /dev/null.
	_, code, err := env.Run(ctx, "", "env", "LOCAL_AI_REF="+ref, "bash", path)
	if err != nil {
		return 1, fmt.Errorf("could not run bash: %w", err)
	}
	if code != 0 {
		return 2, fmt.Errorf("the installer failed (exit %d); the installed binaries may be partly updated, rerun it to finish", code)
	}
	fmt.Fprintln(out, "Updated: the wt client is reinstalled by install.sh.")
	return 0, nil
}

// clientCheck compares the installed commit with the ref's head; it
// downloads and runs no script.
func clientCheck(ctx context.Context, ref string, env Env, fetch func(context.Context, string) ([]byte, error), out io.Writer) (int, error) {
	fail := func(why string) (int, error) { return 1, fmt.Errorf("could not check: %s", why) }
	var installed string
	if env.Commit != nil {
		installed = env.Commit()
	} else {
		installed = buildinfo.Current().Commit
	}
	installed = strings.ToLower(strings.TrimSpace(installed))
	if installed == "" {
		return fail("this build does not record its commit")
	}
	src := env.getenv("LOCAL_AI_HEAD_URL")
	if src == "" {
		src = fmt.Sprintf(headURLFmt, ref)
	}
	body, err := fetch(ctx, src)
	if err != nil {
		return fail(err.Error())
	}
	head := strings.ToLower(strings.TrimSpace(string(body)))
	if len(head) < shortLen || len(head) > 64 || strings.Trim(head, "0123456789abcdef") != "" {
		return fail("the answer from " + src + " is not a commit sha")
	}
	if len(installed) >= shortLen && installed[:shortLen] == head[:shortLen] {
		fmt.Fprintf(out, "Up to date: %s\n", short(installed))
		return 0, nil
	}
	fmt.Fprintf(out, "Update available: installed %s → %s\n", short(installed), short(head))
	return 0, nil
}

// realFetch reads a file:// URL from disk and an http(s) URL with a timeout;
// the body is capped. It asks for GitHub's bare-sha media type, which other
// servers ignore.
func realFetch(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "file" {
		return os.ReadFile(u.Path)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github.sha")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("HTTP %d (rate limited or refused)", resp.StatusCode)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxBody {
		return nil, errors.New("the answer is too large")
	}
	return b, nil
}

// realWriteTemp writes data to a new 0600 file in the temp dir.
func realWriteTemp(data []byte) (string, func(), error) {
	f, err := os.CreateTemp("", "wt-install-*.sh")
	if err != nil {
		return "", nil, err
	}
	rm := func() { os.Remove(f.Name()) }
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		rm()
		return "", nil, err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		rm()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		rm()
		return "", nil, err
	}
	return f.Name(), rm, nil
}
