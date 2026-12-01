# `wt-model restart`

Restart the model server of this machine so it re-reads what is on disk: its
token file, `config.toml` (the `[gateway]` table among it) and its LaunchAgent
plist. It restarts the `local.wt-model.serve` LaunchAgent only, so it needs
macOS and a managed or hand-written plist at
`~/Library/LaunchAgents/local.wt-model.serve.plist` (`wt-model setup` writes
the managed one; [wt-model-server.md](wt-model-server.md)). It is a host
command: a session machine has no server of its own to restart.

```bash
wt-model restart --dry-run   # print the plan, change nothing
wt-model restart             # print the plan, ask, restart, wait for the new server
wt-model restart --yes       # no question (a script, or a terminal-less run)
```

The plan is printed on stdout; advice and progress go to stderr as
`wt-model: note:` and `wt-model: warning:` lines. On success one line on stdout
says `wt-model: restarted: pid N, listening ADDR`. No token value appears in
any output: the command reads the token file into the expected bearer for the
ping and never formats it.

## The three paths

| Path | When | What it does |
|---|---|---|
| kickstart | The agent is loaded and the loaded job already runs the plist's arguments (the default) | One `launchctl kickstart -k`: the job is restarted in place and never unloaded. The new process re-reads the token file and `config.toml`. |
| reload | `--reload`, or the loaded job's arguments differ from the plist's | `launchctl bootout`, then `launchctl bootstrap` of the plist, retried for up to 45 seconds. The server is unloaded between the two. |
| bootstrap | The agent is not loaded | `launchctl bootstrap` alone: a restart of a server that is not running is a start. |

A plist wt did not write (no `managed by wt` marker) is **kicked, never
reloaded**: wt does not boot out and bootstrap a file it does not write, so
only the running job restarts and a note says the plist is not re-read.
`--reload` against such a plist is refused (exit 1).

Every path ends by waiting, up to 120 seconds, until a new server (another pid
or a later start) is alive and answers the token file's current content.

## Flags

| Flag | Meaning |
|---|---|
| `--dry-run` | Print the plan and change nothing; exit 0. |
| `--yes` | Answer the question. Without it the command asks on a terminal; with no terminal and no `--yes` it refuses (exit 3) and nothing changed. |
| `--reload` | Take the reload path (bootout, bootstrap) instead of a kickstart. Run it from a plain terminal. Refused for a hand-written plist. |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Restarted and the new server answers, or `--dry-run`. |
| 1 | Could not start: not macOS, no LaunchAgent plist, an unreadable plist, the running server is not the agent's (another listen address or token file), a bad token file, a bad flag. Nothing changed. |
| 2 | A restart was issued but the new server did not answer in time (or a reload step failed after the bootout). The error and a recovery line say what to run. |
| 3 | Approval missing (`approval missing: pass --yes`) or the question declined. Nothing changed. |

## Client sessions

The question names how many client sessions use the server, read from the
running server's runtime record; requests in flight are cut by the restart. A
session that cannot be counted (the server refuses the token, or does not
answer) reads as "possibly in use". Run from inside a session that reaches its
model through this server, the command warns that the session's own requests
fail until the server answers again, and says to run it from a plain terminal.
A reload is the longer gap: the server is unloaded for a moment, so a reload
belongs in a terminal that does not depend on it.

## `restart-last.txt`

A reload records where it is in `<wt-model home>/restart-last.txt`
(`~/.config/wt-model/restart-last.txt` by default, mode 0600): the state
(`bootout starting`, `bootstrapped, waiting for the new server`, `done, the new
server answers`, or the failure), the plist and listen address, and the
by-hand recovery command when one applies. It is the text to read when a
reload was interrupted. It never holds the token. During the bootout-to-
bootstrap window the command ignores Ctrl+C, so an interrupt cannot strand the
server unloaded; the recovery line is printed before the interrupt is honoured.

## Failure and recovery

- **No plist, or the platform is not macOS.** Exit 1. When a server is running
  the error prints the command that starts the same server by hand:
  `wt-model serve --listen ADDR --token-file PATH`. Otherwise it points at
  `wt-model setup`.
- **The running server is not the agent's.** Exit 1: a server started by hand
  on another address or token file is not restarted. Stop it, or run
  `wt-model setup` so the plist matches it.
- **The new server did not answer within 120 seconds.** Exit 2. The error says
  why (the old process is still shutting down, the new one exited at once, it
  answers but refuses the token in the file, or its TLS certificate is not
  trusted) and prints the command to run by hand:
  `launchctl kickstart -k gui/<uid>/local.wt-model.serve`, or, after a reload
  or a start, `launchctl bootstrap gui/<uid> PLIST`.
- **A bootout that was refused.** Exit 2 with the check
  `launchctl print gui/<uid>/local.wt-model.serve` and the by-hand bootstrap.
- **The server refuses the token before the restart.** A note says it started
  before the token file changed; the restart makes it read the new one.

Design: [the token lifecycle design](../../docs/superpowers/specs/2026-11-30-wt-model-token-lifecycle-design.md).
