package main

import (
	"github.com/ohanaverse/local-ai-setup/wt/internal/buildinfo"
	"github.com/ohanaverse/local-ai-setup/wt/internal/selfupdate"
	"github.com/spf13/cobra"
)

// realUpdateEnv builds the Env of one `wt update` run. The question is asked
// on /dev/tty (cli.AskOnTTY), so piped input can never authorise an update.
func realUpdateEnv(cmd *cobra.Command, yes bool) selfupdate.Env {
	return selfupdate.RealEnv(cmd.OutOrStdout(), cmd.ErrOrStderr(), yes, stdinTTY(), promptReplace)
}

// realUpdateRoot is the checkout this binary was built in (empty for a tarball).
func realUpdateRoot() string { return buildinfo.Current().RepoRoot }

// updateCmd is `wt update [--check] [--yes]`; envFor and root are per-call seams.
func updateCmd(envFor func(cmd *cobra.Command, yes bool) selfupdate.Env, root func() string) *cobra.Command {
	var check, yes bool
	c := &cobra.Command{
		Use:   "update",
		Short: "Rebuild and reinstall wt from the checkout it was built in",
		Long: "Update wt, wt-session and wt-model from the repo checkout this binary was\n" +
			"built in: it runs 'make -C <checkout> install-all', which also refreshes\n" +
			"the wt-repo-cleanup skill for each agent on PATH. It asks first (--yes\n" +
			"answers; with no terminal and no --yes: exit 3, nothing run).\n" +
			"--check runs the checkout's bin/update/wt --check instead and changes nothing.\n\n" +
			"Exit codes:\n" +
			"  0  updated, or up to date (--check)\n" +
			"  1  could not start (no checkout to update from, make would not run)\n" +
			"  2  the update or the check failed\n" +
			"  3  approval missing or declined, or the check reports a manual step",
		Example:       "  wt update --check\n  wt update --yes",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			code, err := selfupdate.RunCheckout(cmd.Context(), root(), check, envFor(cmd, yes))
			return selfupdate.Result(code, err)
		},
	}
	c.Flags().BoolVar(&check, "check", false, "only report whether an update is available; change nothing")
	c.Flags().BoolVar(&yes, "yes", false, "update without asking")
	return c
}
