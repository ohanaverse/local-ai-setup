# `wt update` and `wt-model update`

```bash
wt update --check      # is an update waiting? changes nothing
wt update              # ask, then rebuild and reinstall
wt update --yes        # no question (a script, or a terminal-less run)
wt-model update [--check] [--yes]   # the same, then offers wt-model restart
```

Both commands update a machine that has the repo checkout its binaries were
built in (the build stamps the checkout's root; `wt version` shows the build).
The update is `make -C <checkout> install-all`: it rebuilds `wt`, `wt-session`
and `wt-model`, installs them, and refreshes the `wt-repo-cleanup` skill for
each agent found on `PATH`. The install removes each installed file before
copying, so the running binary is replaced by a new file rather than rewritten
in place (rewriting a running ad-hoc-signed executable can get it killed on
macOS, and fails on Linux). It never runs `git pull`: the checkout is updated
by you.

`--check` runs the checkout's `bin/update/wt --check` and nothing else. Its
`[update:wt] <status> — <detail>` line maps to: `current` prints
`Up to date: ...` (exit 0), `stale` prints `Update available: ...` (exit 0),
`failed` exits 2, and a manual step (`manual`, `not-installed`, script exit 3)
exits 3 with the detail.

Without `--yes` the command asks one question on the controlling terminal; the
question names `make -C <checkout> install-all` and the checkout. With no
terminal and no `--yes` it prints the approval-missing line, exits 3 and runs
nothing; answering no is also exit 3.

After a successful `wt-model update` on a terminal, the server keeps running
the old binary, so the command offers `wt-model restart` (the restart's own
plan and question, which names live client sessions). With no terminal, a
refusal, or a restart that cannot start, it prints a line saying to run
`wt-model restart` and the exit stays 0. A restart that was issued and did not
answer is exit 2.

A binary with no usable checkout (a tarball build, a moved or deleted
checkout: no executable `bin/update/wt` and no `Makefile` at the stamped root)
says so and exits 1; the update for such a client arrives in a later change.

| Exit | Meaning |
|---|---|
| 0 | updated, or up to date / update available (`--check`) |
| 1 | could not start: no checkout, `make` or the script would not run |
| 2 | the update or the check failed (make non-zero: the install may be partial, rerun it) |
| 3 | approval missing or declined; a manual step reported by `--check` |

No token or secret is read or printed.
