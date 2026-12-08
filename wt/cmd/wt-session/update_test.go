package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/ohanaverse/local-ai-setup/wt/internal/exitcode"
	"github.com/ohanaverse/local-ai-setup/wt/internal/selfupdate"
	"github.com/spf13/cobra"
)

// updateRun runs `wt update args...` with a fake Env over a checkout at /r and
// returns stdout, the error and the commands the fake ran.
func updateRun(t *testing.T, tty bool, exit int, args ...string) (string, error, []string) {
	t.Helper()
	var calls []string
	envFor := func(cmd *cobra.Command, yes bool) selfupdate.Env {
		return selfupdate.Env{
			Run: func(_ context.Context, _, name string, a ...string) (string, int, error) {
				calls = append(calls, name+" "+strings.Join(a, " "))
				return "[update:wt] current — v1\n", exit, nil
			},
			Stat:        func(string) bool { return true },
			Confirm:     func(string) (bool, error) { return true, nil },
			Interactive: tty,
			Yes:         yes,
			Out:         cmd.OutOrStdout(),
		}
	}
	var out bytes.Buffer
	c := updateCmd(envFor, func() string { return "/r" })
	c.SetOut(&out)
	c.SetErr(&bytes.Buffer{})
	c.SetArgs(args)
	err := c.Execute()
	return out.String(), err, calls
}

// TestUpdateCheckReportsAndRunsOnlyTheScript proves `wt update --check` runs
// the checkout's script with --check and prints the mapped line. Why: a check
// must change nothing.
func TestUpdateCheckReportsAndRunsOnlyTheScript(t *testing.T) {
	out, err, calls := updateRun(t, false, 0, "--check")
	if err != nil || !strings.Contains(out, "Up to date: v1") {
		t.Fatalf("out %q err %v", out, err)
	}
	if len(calls) != 1 || calls[0] != "/r/bin/update/wt --check" {
		t.Errorf("calls = %q", calls)
	}
}

// TestUpdateYesRunsMake proves `wt update --yes` runs make -C root
// install-all with no terminal. Why: scripts update unattended.
func TestUpdateYesRunsMake(t *testing.T) {
	_, err, calls := updateRun(t, false, 0, "--yes")
	if err != nil || len(calls) != 1 || calls[0] != "make -C /r install-all" {
		t.Errorf("err %v calls %q", err, calls)
	}
}

// TestUpdateNoTerminalIsExit3 proves no terminal and no --yes is exit 3 with
// the shared approval line and nothing run. Why: no accidental update.
func TestUpdateNoTerminalIsExit3(t *testing.T) {
	_, err, calls := updateRun(t, false, 0)
	if exitcode.Of(err) != 3 || len(calls) != 0 || !strings.Contains(err.Error(), "approval missing: pass --yes") {
		t.Errorf("err %v (exit %d) calls %q", err, exitcode.Of(err), calls)
	}
}

// TestUpdateMakeFailureIsExit2 proves a failing make is exit 2. Why: the
// installed binaries may be half updated, which the caller must see.
func TestUpdateMakeFailureIsExit2(t *testing.T) {
	_, err, _ := updateRun(t, true, 2, "--yes")
	if exitcode.Of(err) != 2 {
		t.Errorf("err %v (exit %d)", err, exitcode.Of(err))
	}
}
