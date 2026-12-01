# wt-model: token lifecycle and restart

Status: draft for review (revised after an independent builder check, secret-handling review and fact check, 2026-11-30). Date: 2026-11-30. Refs #790 (rotate the wt-model server token; its value was shown in an agent transcript). Builds on `wt/docs/wt-model-server.md` ("The token file", "Renewal and rotation" under Native TLS, "`wt-model setup`") and `wt/docs/wt-session.md` (the `[model-server]` table).

## Intent

The `wt-model` server is guarded by one shared bearer token. Today that token has no lifecycle in the tools: it is made, rotated and copied with hand-typed shell, and the server only picks a new one up when it is restarted, which is itself hand-typed `launchctl` (or `wt-model serve --listen … --token-file …` with the path passed by hand). Issue #790 is the first time this mattered: the token appeared in an agent transcript and has to be rotated, and the tools offer no way to do that. The Setup tab's "rotate" is the LiteLLM master key only; for `server.token` its plan only creates a missing or empty file and keeps any valid one.

The owner wants the whole lifecycle to be easy and safe: a new client can get the token, the server can be restarted onto the current token with one command that needs no path and no `launchctl` knowledge, and the token can be created, rotated and updated without its value ever being typed, echoed or put in argv.

Why now: #790 is open and the transcript that holds the old value must not be shared until the token is rotated. The rotation should be the first use of the new tooling, not another hand-run recipe.

## Goals

1. **`wt-model restart`**: restart the model server from its own record of how it runs. No token path, no listen address, no `launchctl` line to remember. Ask before cutting live client sessions.
2. **`wt-model token rotate`**: make a new token, put it where the server reads it, restart the server onto it, verify, and say what is now stale. One command, plan then confirm.
3. **`wt-model token status`**: say whether the token file is sound and whether the *running* server accepts it (so "restart needed" is visible), with a short fingerprint that lets two machines' copies be compared without showing either.
4. **A new client gets the token without anyone handling its value**: `wt-model token copy-to HOST` on the server host, `wt token import` on the client. The Mode tab's paste stays as the manual path.
5. **A stale client says so.** A refused token names the likely cause (a rotation) and the way out, in the message every command already shows.
6. **One restart story.** The docs and code stop disagreeing about kickstart versus bootout/bootstrap; the Setup tab's `R`, `wt-model restart` and the docs' "Renewal and rotation" step use the same code and the same words.
7. Close the #790 follow-up: no doc or tool tells a reader to expand the real token into a command line or an echoed header.

## Non-goals

- **Per-client tokens or scopes.** One shared token stays (decided with the owner). Revoking one machine means rotating for all.
- **A server that reloads its token without a restart** (SIGHUP, file watch, a grace window accepting the old and new token). Possible later on top of this; it changes the server's auth path and contradicts "read once at startup".
- **A new wire field** (no token fingerprint on `GET /control/v1/ping`, no `serve.json` field, no `api_major` or `schema` change). `token status` gets its answer by asking the server to accept the file's token.
- **Changing `MsgUnauthorized`** (`missing or wrong bearer token`), the 401 body, or the gateway's 401. Only the client-side `UnauthorizedError` text changes.
- Redacting or deleting transcripts, and the LiteLLM master key (guide 14 and the Setup tab's `k` stay as they are).
- Non-macOS service management. `restart` and `rotate` are macOS LaunchAgent features like `wt-model setup`; elsewhere they say so and print the `serve` command to run by hand.
- A `--json` form of `token status` in this change (it would be a new contract with a fixture, J1-J7). Human output only; revisit if an agent needs it.

## Anti-goals (a failure even if it works)

- A token value appearing anywhere an agent or a log can capture it: stdout, stderr, argv, shell history, the Setup tab, a plan line, an error message (including a validation error that quotes its input), a backup file, the runtime record, or a remote's relayed output. Only a fingerprint is ever shown.
- A restart or rotation that leaves the server down. The default restart is one atomic launchd step (`kickstart -k`), so there is no unloaded window; the rare reload path (below) is the only one that can strand the server, and it is hardened and says so.
- A rotation that "succeeds" while the server still holds the old token, or that rotates a file the next start will not read.
- A token sent anywhere but a verified importer on a host the user already trusts.
- Keeping a readable copy of the old token "for rollback". If it leaked, keeping it defeats the rotation.

## What exists today (facts the design rests on)

- Serve reads the token file once, at start (`modelserver.LoadToken`, `wt/cmd/wt-model/serve.go`), compares each request with that string, and never re-reads it. The old token works until the old process ends.
- The LaunchAgent plist (`local.wt-model.serve`, written by `wt-model setup`, marked `managed by wt`) holds `--listen` and `--token-file PATH`, never the token. The runtime record `serve.json` holds pid, listen address, token file path, start time, never the token.
- `wt-model stop` already reads live client sessions (through serve's catalog) and asks before stopping a model in use (`stop_sessions.go`, `h.confirmStop`, exit 3 when approval is missing). That reader is the model for restart's question.
- A reload (bootout, then bootstrap) is needed when the *plist* changed; `kickstart -k` restarts the definition launchd already loaded (#681). The repo says "never kickstart" for serve in some places (the `[gateway]` and TLS-renewal docs, `restartHint`) and uses `kickstart -k` for serve in others (Setup's `R` and its token/pair-change plan). The recorded reason for "never" is the stale-plist case; nothing in the repo records a kickstart failing to re-read a token file or `config.toml`, both of which a fresh process reads at start. Whether `kickstart -k` is enough for them is unproven here and is the first thing the live check settles.
- Why a restart must be one command: from a session that reaches its model through this server, a bootout ends the session's next model request, so a second, separately issued command never runs (an earlier cutover needed the owner to run the bootstrap from another session). A single process is not interrupted by that (the gateway going away fails model requests, not the tool process), but a bootout-based restart can still strand the server if that process is killed between the bootout and the bootstrap (SIGKILL, a tool timeout) or loses its terminal (SIGPIPE on a write). A `kickstart -k` has no such window.
- After a bootout launchd can list the label for a moment longer and an immediate bootstrap fails with an I/O error; `modelsetup`'s `bootout` already polls `launchctl print` until the label is gone, giving up after `BootoutTimeout` (10 s), which is shorter than serve's graceful shutdown can be.
- The plan engine (`internal/modelsetup`: pure `BuildPlan`, `Apply`, seams `FS`, `Launchd`, `Host`, `Net`) is driven only by the Setup tab. No non-TTY command runs a plan. `wt-model alias set|rm` is the template for a non-TUI plan-then-apply command (`--dry-run`, `--yes`, `cli.NoTerminalRefusal`, exit 3).
- After a hand rotation (new file, old process), the host's own session read gets a 401 from the running server, so `stop`-style reads must treat that case as expected for restart, not as an error.
- The client reads its token fresh on every run. Precedence, highest first: `WT_MODEL_TOKEN_FILE`, then `WT_MODEL_TOKEN` (a literal), then `[model-server] token_file` (`modelclient.ResolveEndpoint`). On a one-machine setup the server and the session name the same file (`~/.config/wt-model/server.token`). A remote client keeps a copy at `~/.config/agent-wt/remote-model-server.token`.
- Copies of the token that a rotation leaves stale: the remote client file; `~/.pi/agent/models.json` (`apiKey`, rewritten at the next pi launch); any `ANTHROPIC_CUSTOM_HEADERS` literal in a slot profile's `[profile.env]` or a shell profile; the environment of every running agent session (set at launch); an orphaned `~/.config/agent-wt/model-server.token`, which nothing reads and which is a pre-rotation copy.
- The only client 401 wording is `UnauthorizedError` in `internal/modelping/errors.go` (`model server at ADDR refused the token (missing or wrong bearer token) — check token_file under [model-server] in config.toml and that the server was started with the same token`). Pinned by exact-string tests in `modelping/errors_test.go` and `modelclient/client_test.go` and by substrings elsewhere. The heartbeat note already says "the token may have been rotated".

## Approaches considered

**A. A thin CLI over the existing setup engine (chosen).** `restart`, `token status|rotate|copy-to` on `wt-model`, `token import` on `wt`, the Setup tab sharing the same code. No server change, no wire change. Costs a new command group and an import path on the client.

**B. A Setup-tab-only rotate key plus doc fixes.** Smallest, but it needs a terminal, is not driveable by an agent or a script (the gap #790 hit), and leaves "copy to a new client" as hand `scp`.

**C. A server that re-reads its token file without a restart.** Rotation would stop cutting sessions. Changes the auth path, the tests and the "read once at startup" contract; not "better tooling". Left as a follow-up that A does not preclude.

The owner chose one shared token with better tooling (A), asked for a restart command in the same change, and said restart should ask and continue when client sessions are live.

## Design

### 1. `wt-model restart [--dry-run] [--yes] [--reload]`

A host command (`cmd/wt-model/restart.go`). Why a new command and not `wt-model stop`: `stop` means stopping a model and takes a provider; restart is about the server.

Flow:

1. **Find how serve runs.** The agent `local.wt-model.serve` and its plist (`~/Library/LaunchAgents/local.wt-model.serve.plist`): loaded or not, `managed by wt` or hand-written, and the arguments launchd has loaded (`launchctl print`) against the plist's current arguments. Read the runtime record `serve.json` (pid, listen, token file, started, TLS fields). **The plist's `--token-file` is authoritative** for what the *next* start reads: if the running server's record names a different token file or listen address than the plist, refuse before touching anything and name both (a hand-started `serve` is not the agent's server).
2. **Validate the token file as serve will.** Run `tokenfile.Load` on the plist's token file before any stop: a missing, empty, loose-mode or dangling target is a refusal with its way out (`chmod 600 PATH`), because a bad file after the stop is a KeepAlive crash loop (the Setup plan pre-checks a TLS pair for the same reason, #698).
3. **Read client sessions** with the reader `wt-model stop` uses, worded for restart (`client session(s)`, style N7), through the same endpoint construction (TLS fields from the record). Three outcomes: counted (N); the server refuses the file's current token, the usual state after a hand rotation, said as expected: `wt-model: note: the running server refuses the token in TOKEN_FILE — it was started before the file changed; restarting makes it read the new one`; or unreadable for any other reason (down, timeout, TLS trust), which asks anyway with the "possibly in use" wording `wt-model stop` already uses. The count cannot be known in the last two, and the question says so.
4. **Say where it is running from.** If the environment shows this process is inside an agent session that reaches its model through this server (the session's base URL is the server's address; the exact test is the builder's, and it only ever warns), print `wt-model: warning: this command is running inside a session that uses this server; its model requests fail until the server answers again — run it from a plain terminal`. It never refuses on this.
5. **Print the plan**, then ask `[y/N]` (P1/P3/P4: answered from `/dev/tty` only, default No; no terminal and no `--yes` is exit 3 `approval missing: pass --yes`). The question names the live client sessions and that in-flight requests are cut. `--yes` skips only the question. `--dry-run` prints the plan and exits 0, changing nothing.
6. **Act**, by what the agent is. The default is **`kickstart -k`**: one launchd operation, so there is never a moment with the job unloaded, and a fresh process re-reads the token file, `config.toml` and `[gateway]` (the live check below proves this before any doc says so):
   - *managed plist, loaded, arguments unchanged*: `kickstart -k`.
   - *managed plist, loaded, plist arguments differ from the loaded job's* (someone edited the plist, or `--reload` was passed): **reload**, the one path with an unloaded window: bootout, poll until launchd stops listing the label, bootstrap. Its tail is hardened (below).
   - *managed plist, not loaded*: bootstrap (it is a start).
   - *hand-written plist, loaded*: `kickstart -k`, with a note that the plist is not re-read; wt never boots out and bootstraps a file it did not write (the Setup plan's rule).
   - *no plist* (or not macOS): exit 1. If `serve.json` names a live server, print the command that reproduces it, `wt-model serve --listen ADDR --token-file PATH` (from the record, never a token), so "restart by hand" needs nothing remembered. Otherwise point at `wt-model setup`.
7. **The reload tail, hardened.** From the bootout until the bootstrap is accepted the process: ignores SIGINT, SIGTERM, SIGHUP and SIGPIPE and tolerates a write error on stdout/stderr; retries the bootstrap with backoff for a bounded time well past the 10 s bootout poll (serve's graceful shutdown is longer); lets a second Ctrl-C escape once the recovery text has been printed; and writes the final state and the by-hand recovery command to a 0600 file in the wt-model home (`restart-last.txt`, no secrets) so a dead caller leaves the answer somewhere. A kill -9 in that window still strands the server; that is the reason reload is the exception, and the plan says "run this from a plain terminal" whenever it is chosen.
8. **Wait for the new server**: the runtime record names a different pid or a later `started` than before, that pid is alive, and a ping with the token file's *current* content succeeds, over TLS when the record says so (the wait and `token status` share one endpoint builder with the sessions reader and classify failures with `modelping.Classify`: an unauthorized answer, a TLS trust failure and no answer are three different lines). Print `wt-model: restarted: pid N, listening ADDR` on success. If the timeout passes while the *old* process is still shutting down, the message says so (old pid still alive, no new record) and that nothing was lost: wait, then `wt-model token status`; on a new process that exited at once it prints the last line of `~/.wt-model.err.log`, cleaned.

Exit codes (C9): 0 restarted and answering (or `--dry-run`); 1 could not start (no agent, not macOS, a refusal from steps 1-2, bad flag); 2 the stop was issued but the new server did not answer in time (the text says which state it is in and what to run); 3 approval missing or declined.

The Setup tab's `R` and `modelsetup.Control(ControlRestart)` call this same engine; the doc lines that say to run `launchctl bootout …; launchctl bootstrap …` or "never kickstart" now say `wt-model restart` (list below).

### 2. `wt-model token status [--scan-transcripts]`

Read-only. Prints, on stdout:

```
token file   /Users/user_name/.config/wt-model/server.token
mode         0600 (ok)
modified     2026-11-20 10:09:22
fingerprint  3fa91c07            (8 hex of a domain-separated SHA-256; compare machines, not a secret)
server       pid 4242, listening 127.0.0.1:8787, started 2026-11-30 18:38:00
server holds this token   yes | no — started before the file changed; run `wt-model restart` | not reachable (REASON)
client copies on this machine
  /Users/user_name/.config/agent-wt/remote-model-server.token   same | differs | absent
  files holding the current value: ~/.pi/agent/models.json, …   (names only)
```

"Server holds this token" is answered by pinging the server with the file's token (200 yes, 401 no, no answer or a TLS failure not reachable with the reason): exact, no wire change. The ping uses the one endpoint builder shared with the sessions reader (TLS fields from the runtime record; when the record is missing, the plist's `--listen` and the `[gateway]` TLS setting) and `modelping.Classify`. The token goes only into the request header through `modelping`, never into output.

**The fingerprint** is the first 8 hex characters of SHA-256 over `"wt-model-token-fp-v1\0" + token` (domain-separated, so it matches no other system's hash of the same string). That is enough to tell two copies apart. It is not safe for a short or human-chosen token (a passphrase pasted in the Mode tab, or `WT_MODEL_TOKEN` set to another service's key): `token status` and `import` warn when a token is shorter than 32 characters and say that `rotate` replaces it with a generated one.

**The scan** (here and in `rotate`) reads a fixed list of locations: the `[model-server]` token file when it is a different path, the remote client file, pi's `models.json`, slot-profiles, config.toml's inline `token` key, and, optional and off by default, the user's shell profile files. It opens regular files only (`lstat`, then `O_NONBLOCK`, refusing a FIFO, a device or a symlink to one), caps what it reads per file, matches raw bytes, and prints names only, never a line. `--scan-transcripts` adds the agent transcript directories (`~/.claude/projects`, pi sessions) under the same limits and a time bound, which is where #790's value actually leaked; it is opt-in because those directories can be large. The orphaned `~/.config/agent-wt/model-server.token` is named when present (`not read by wt; delete it`).

Exit 0 when it printed (whatever the state), 1 when it could not (no readable token file, unreadable config).

### 3. `wt-model token rotate [--dry-run] [--yes] [--no-restart] [--scan-transcripts]`

A plan in `internal/modelsetup` (new step kinds beside the existing `StepToken` and the LiteLLM `StepBackup`/`StepMasterKey`; the pure `BuildPlan` / separate `Apply` shape is kept), driven by a new small non-TTY driver in `cmd/wt-model` that `restart` shares: print plan, confirm, apply, print result.

**Everything that can refuse refuses before anything is written.** The restart is learned to be possible, and the file to be safe, in `BuildPlan`, not discovered at step 5 (a rotate that writes and then cannot restart leaves every one-machine client sending a token its server does not hold):

1. **Resolve the token file.** A managed agent's plist `--token-file` (authoritative, as in restart §1); with no agent, the runtime record's path; with neither, the default `~/.config/wt-model/server.token`, which means this command *creates* the token (so `rotate` is also the one creation command). If a running server's record and the plist disagree, refuse and name both.
2. **Prove the restart.** With no managed or kickstartable agent and no `--no-restart`, refuse (way out: `wt-model setup`, or `--no-restart` to write the file only and restart by hand, which prints the `serve` command).
3. **Check the target.** A symlink is refused with its resolved target named and the way out (name the target as the token file, or replace the link): a token written through a dotfiles symlink lands in a repository working tree. A directory, a dangling link and a file not owned by this user are refused. A target that is a loose-mode file is tightened to 0600 by the write, not refused.
4. **Read client sessions first, with the old token** (so the question can say how many sessions this cuts), and **read the old token into memory** for the stale-copy scan.
5. Plan lines and the one `[y/N]` (same rules as restart, including the in-session warning). `--dry-run` stops here. The plan lists what goes stale (below) but cannot know which copies exist on other machines.

Then:

6. Generate 32 bytes from the host's `RandRead`, base64, and write: same-directory temp file at 0600, `fsync` the file, rename, `fsync` the directory (today's `config.WriteFileAtomic` does no fsync; a power loss between rename and writeback must not leave a zero-length token the next start crash-loops on). **No backup of the old token** (anti-goal).
7. Restart through §1's engine (skipped by `--no-restart`, which says the server still holds the old token and names `wt-model restart`).
8. Verify: ping with the new token. Print the new fingerprint.
9. **Stale-copy report** (file names only; the old value held in memory since step 4): which known locations still hold the old token (§2's scan; transcripts with `--scan-transcripts`), and the reminders it cannot check: running agent sessions hold the old token in their environment and must be relaunched; remote clients need `wt-model token copy-to HOST`.

A write that succeeded followed by a restart that failed leaves the new file on disk with the server (if still running) on the old token: the recovery text says `wt-model restart`, and `token status` shows exactly that state. Exit codes as restart.

### 4. `wt-model token copy-to HOST` and `wt token import`

**`wt-model token copy-to [--url URL] [--remote-wt PATH] [--dry-run] [--yes] HOST`** sends the token to `wt token import` on HOST, over ssh, with the token on the pipe only. The token is read from the server's token file inside the process and written to ssh's stdin; it is never in argv, the environment, or the terminal. Before ssh starts, its explicit child environment drops every inherited entry whose value contains the token (a literal token variable and a token-bearing custom-header value alike), so ssh `SendEnv` cannot transmit it ahead of the handshake. Because the token goes to a program on another machine, it is sent only after that program has identified itself:

1. **Destination is an allowlist, not a denylist**: `[user@]host` with `[A-Za-z0-9._-]` (and bracketed IPv6 for the host), no leading `-`. The plan prints the resolved destination (`ssh -G`'s hostname and user) beside the fingerprint, so a `Host` alias that points elsewhere is visible.
2. **The host must already be known**: `ssh-keygen -F` finds it in `known_hosts`. An unknown host is accepted only when a terminal answers ssh's own host-key prompt; `--yes` never overrides it (an agent with `--yes` cannot send the token to a machine the user has never connected to). wt passes no host-key option of its own and honours the user's ssh config; a `StrictHostKeyChecking accept-new` in it is the user's choice.
3. **Fixed ssh options** that remove the ways the token could be echoed, forwarded or intercepted: `-T -o RequestTTY=no -o RemoteCommand=none -o ClearAllForwardings=yes -o PermitLocalCommand=no`, then `--`, HOST, and the remote command. The remote command is `wt token import --handshake` (with a single-quoted `--url 'URL'` when given, so bracketed IPv6 is not a zsh glob); `--remote-wt PATH` replaces `wt` for a remote whose non-login `PATH` lacks `~/.local/bin` (path characters only, no spaces or shell metacharacters; its leading `~` stays unquoted for expansion). There is no free-form `--remote-command`.
4. **Handshake before the secret.** `wt token import --handshake` prints one fixed line (`wt-token-import v1 ready`) on stdout and then reads stdin. `copy-to` waits for exactly that line, with a timeout, and writes the token only after it. A remote with an older `wt` (no `token` subcommand: cobra would read `token import` as a model id), a remote shell startup that eats stdin, or any other program never prints it, and nothing is sent: `copy-to` kills ssh and says what it saw (cleaned).
5. **Remote output is relayed cleaned and redacted**: through `cleanup.OneLine`, bounded to a few lines, with any occurrence of the token (which `copy-to` holds) replaced by `[redacted]`. The remote importer's contract is that no message it prints ever quotes its input.
6. **The URL.** A new client has no stored url, and the server cannot know a name the client can reach (a listen of `127.0.0.1` or `0.0.0.0` is not one). `--url` is optional: when the client has a stored url, import keeps it; when it has none and none was passed, import fails (`no model server url is stored here; pass --url`) before writing anything, and `copy-to` shows that and the exact rerun. The rerun's scheme comes from the runtime record's TLS certificate (or, with no record, the `[gateway]` pair's certificate/date state): TLS gets `https://`, never plaintext `http://`, and the advice also names the client's `ca_file`/`WT_MODEL_CA_FILE` trust step unless its CA is already trusted. When the server listens on loopback only, `copy-to` says so as a warning before sending (a remote client cannot reach it).

The plan names the destination, the remote program, the fingerprint and the url about to be sent; ask `[y/N]` unless `--yes`. Exit 0 imported; 1 could not start (bad host, unknown host without a terminal, no ssh, no token file); 2 the handshake never came or the remote import failed; 3 approval missing.

**`wt token import [--url URL] [--from-file PATH] [--no-check] [--handshake]`** (`cmd/wt-session/token.go`) is the client half and a thin front for the Mode tab's remote plan in `internal/modelmode`: the token is the pasted token of that plan, written to `~/.config/agent-wt/remote-model-server.token` at 0600 through the existing `ActionWritePastedToken`/`ActionReplacePastedToken` steps (with the same fsync-then-rename write as rotate); `[model-server]` becomes `mode = "remote"` with the stored url or `--url`. A surviving inline `token` key under `[model-server]` is refused before the handshake or any stdin read, because it would keep every non-native session refusing the imported file; the user removes that key by hand and neither its value nor an input byte is shown. The input is framed and validated before anything is read into a plan: **exactly one line ending in a newline** (an EOF without one is a truncation and an error), at most 4 KiB read, printable ASCII with no spaces; every error names the rule and never any input byte, and a positional argument gets a fixed refusal that never quotes it. The candidate token is always offered to the server, including with `--no-check`. A **refused** token or another API is a refusal that leaves an existing token file untouched even with `--no-check`; an **unreachable** server or a check that could not be made is also a refusal unless `--no-check` (then the token is saved and the unverified state is said; an accepted token prints no such note). It is idempotent (the same token again changes nothing). It refuses on a machine whose stored mode is `local` even when `WT_MODEL_MODE` or the endpoint environment overrides it (there the token *is* the server's own file; use `wt-model token rotate`), refuses `WT_MODEL_MODE=local` too, and prints a `wt: note:` when `WT_MODEL_TOKEN` or `WT_MODEL_TOKEN_FILE` is set (they override the stored file, so the import will not take effect in that shell). A TTY is refused before its contents are read on every input form: bare stdin, `--from-file -`, or a real `--from-file PATH` whose opened handle is a terminal (including `/dev/stdin`, `/dev/fd/0` and `/dev/tty`; the opened-handle ioctl lets `/dev/null` and pipes pass). The way out is to pipe a file or pass a non-terminal PATH, so a token is never typed where it echoes. `--handshake` is what `copy-to` passes: after the inline-token preflight it prints the ready line before reading stdin; typed by hand it behaves like plain `import` after the line. A pre-apply refusal changes nothing; an apply failure can leave the token file replaced while `[model-server]` is unchanged, which the exit help names instead of claiming otherwise.

`wt token` is a group with only `import`; because cobra prints group help and exits 0 for an unknown subcommand, hidden pointer stubs `wt token rotate|status|copy-to` are added to `movedCommands` (`wt: token rotate moved to wt-model — run 'wt-model token rotate'; nothing was changed`, exit 1), as for the other moved admin commands.

### 5. Client messages

- `UnauthorizedError` grows the file it read, where that came from, and whether the endpoint is local (config `token_file`, or `WT_MODEL_TOKEN_FILE`; when the token came from the literal `WT_MODEL_TOKEN` there is no file to name, so the message says `from WT_MODEL_TOKEN` and the way out is to unset it; `modelping.Endpoint` gains the source fields plus `Local`, filled where the session and Mode-tab observation already know the mode). Target wording (M6: what, why, way out):

  ```
  model server at 127.0.0.1:8787 refused the token (missing or wrong bearer token) from TOKEN_FILE (config token_file) — if the server's token was rotated, get the new one: on the server host run `wt-model token copy-to THIS-HOST`, or here `wt token import`; if not, check token_file under [model-server] in config.toml and that the server was started with the same token
  ```

  For a local endpoint the rotation clause is instead:

  ```text
  if the server's token was rotated, run `wt-model token status` on this machine, then `wt-model restart` if its token file is newer; make this token source match and relaunch this session; if not, …
  ```

  `wt token import` is refused on that machine, so remote-only advice cannot be the way out. The heartbeat note makes the same distinction (remote import, local status/restart).

  The wording is a change to a message scripts may match: CHANGELOG `Changed`, marked **Breaking:**, W3 row of the style-guide migration table updated, and the pinned tests (listed below) move with it.
- `rotate the token on the host (wt-model setup)` (the http-to-TLS hint, `modelping/classify.go:163`) becomes `(wt-model token rotate)`; it pointed at a command that does not rotate it. It is pinned by `modelping/classify_test.go:207` and quoted in `wt-session.md:186`, which move with it.
- The `kickstart -k` recovery hint in `wt-session.md` and the `restartHint` in `cmd/wt-model/gateway.go` name `wt-model restart`.
- New stderr lines use the `wt-model: note:` / `warning:` shape (N1/M4) from the start.

### 6. Setup tab

No new behaviour in the first stages beyond the shared reload under `R`. The token row gains one line, `token: ok (3fa91c07); server holds it` or `…; restart needed (press R)`, from the same check as `token status`. A rotate key (`T`, if free; `k` is the LiteLLM key menu, and the footer tiers and the T5 hint test move with any key) is the last, droppable stage: it starts the same plan `token rotate` builds.

Final-review ruling: `T` is gated by the server's resolved token file, never by a session's `WT_MODEL_TOKEN*` choice or imported copy, and requires the local LaunchAgent because the tab offers no `--no-restart`. `ApplyService` re-observes and rebuilds under its lock (without another client-session read), preserving only an explicit `--reload` while rechecking an automatic reload, refuses a fresh refusal or a changed token file, plist, listen address or restart kind before any step, and refreshes the wait's runtime-record baseline. Its result carries an explicit uncertain-write bit: only the durable-write error branch sets it, `Changed` and the CLI exit mapping stay unchanged, and the tab renders changed, uncertain and truly pre-write failures distinctly. The stale-copy report is shown whenever the token write completed, not only on full success, with the no-old-token and clean-scan outcomes. The tab does not suggest a later transcript scan for the token it just replaced.

### 7. Docs and the #790 follow-up

Every doc line that tells a reader to rotate by hand or restart with `launchctl` is rewritten to the commands (list under Delivery). The recipe `umask 077; head -c 32 /dev/urandom | base64 > …` stays as the by-hand fallback in "The token file", described as what `wt-model token rotate` does. The one live `curl` that expands the token into argv (guide 13, "Verification", line 140) becomes `wt-model token status`, or a header read from stdin (`printf 'Authorization: Bearer %s\n' "$(cat FILE)" | curl -H @- URL`: the expansion is inside a shell builtin, not argv). `docs/tools/ocr.md`'s 401 section (lines 154-197) already says never to print the token and that rotating changes nothing for that 401, so it only gets a pointer to `wt-model token status` (the checked way to see whether a token is the server's); its restart lines (227-230) move to `wt-model restart` in PR 1. Guide 13's rotation sentence (line 42) and its `scp ~/.config/wt-model/server.token <vm>:…` step (line 71) become `wt-model token rotate` and `wt-model token copy-to`. The token-rotation text in `wt-model-server.md` is the bullet under "The token file" (lines 161-163); the "Renewal and rotation" section under Native TLS is about the certificate, and only its restart step moves to `wt-model restart`. `docs/guides/00-config-map.md` already lists writers of `server.token` (lines 23, 26: `wt-model setup`, or by hand) and `remote-model-server.token` (the Mode tab, or by hand); those rows gain `wt-model token rotate` and `wt token import`.

## Placement and constraints

- No new package. Rotate and reload live in `internal/modelsetup` (admin, already allowed for `cmd/wt-model`); import reuses `internal/modelmode` (session leaf) from `cmd/wt-session`. `tokenfile` (a classified leaf) gains `Fingerprint(token) string`, used by both binaries. The depcheck ratchet needs no change; a test asserts `cmd/wt-session` still links no admin-only package.
- Hooks are `host` fields (seams), never package variables: launchctl, clock, rand, the ssh executor, the TTY. Tests use `testHost()` and fake `Env` seams.
- A `Secret` type already redacts on every format verb and JSON; the token travels as a `Secret` through the plan and is revealed only inside the write and the ssh stdin write.
- Every test has the top-level what/why comment; a package whose tests wait or sleep joins `SINGLE_P_PKGS`; scratch homes redirect `HOME`, `WT_REGISTRY`, `WT_LITELLM_CONFIG`.
- The style guide's checklist for a new command applies (C1-C9, M1-M13, P1-P4, N1-N7, D1): `Use/Short/Args`, `Long` with the exit table, `Example` with `--dry-run` first then `--yes`, `--dry-run` because it asks approval, a reference page, kebab-case flags.

## Testing

- **Plans are golden-tested** like the existing setup plans, from fake `State` (agent managed/unmanaged/absent, loaded/not, token ok/loose/missing, sessions 0/N/unreadable-401).
- **A sentinel test of the central invariant**: run `restart`, `rotate`, `status`, `copy-to` and `import` with a recognisable token and assert that the value appears in no stdout, stderr, plan, error, result, fixture or recorded argv/env of the fake ssh and launchd seams, only in the fake ssh's stdin and the written file.
- **Order and finish-the-start tests**: sessions are read before the file is written; every refusal in `rotate` (symlink, plist/record disagreement, no restartable agent, bad token file) happens with the old file byte-for-byte unchanged; on the reload path a cancelled context, SIGINT, SIGHUP and SIGPIPE (a closed stdout) after the bootout still reach the bootstrap, a bootstrap failure is retried and then prints the recovery and writes `restart-last.txt`; the default path issues one `kickstart -k` and no bootout.
- **Copy-to tests** with a fake ssh seam: the token is written only after the ready line; a remote that never prints it, prints something else, or echoes stdin gets nothing sent; an unknown host with `--yes` is refused; host strings outside the allowlist are refused; the fixed option list is asserted; remote output is redacted. **Import tests**: truncated (no newline), over-long, non-ASCII and space-containing input is refused with no input byte in the error; a refused server check leaves an existing file untouched.
- **Live check (before any doc claims the behaviour), on a scratch label, not the real agent**: build `wt-model` into a temp dir; scratch `HOME`/`XDG_CONFIG_HOME` in the plist's `EnvironmentVariables`; `wt-model litellm set --url http://127.0.0.1:DEAD --api-key x` into the scratch home (serve refuses an unconfigured LiteLLM); label `local.wt-model.scratch` on a free port, never 8787. Confirm: ping with token A is 200; after overwriting the file with B, A still 200 and B 401 (read once); after the reload, B is 200 and A 401; **after a plain `kickstart -k` (no bootout), B is 200 and A 401, which settles whether kickstart is enough for a token change and a `config.toml` change**; the bootout-then-poll-then-bootstrap sequence has no I/O error; the reload finishes when its stdout is closed mid-run; the file is also checked at mode 0644 and empty, to see the crash-loop the validation prevents. The tokens are read from files and never printed.
- The final live rotation of the real server is run by the owner, not from an agent session (below).

## Delivery

Four PRs, each gate-green (`make pre-pr`, run in the background) before it is pushed, each with `Refs #790` (never a closing keyword: the issue closes when the real token has been rotated). Land in order; each stacks on the previous.

1. **`wt-model restart`**: the restart engine in `modelsetup` (kickstart default, hardened reload), the non-TTY plan driver, the command, `R` on the same code, `restartHint`, the shared endpoint builder and the fsync write, and the restart doc lines unified (`wt-model-server.md` "Renewal and rotation" restart step and Setup plans, `wt-model.md` :753/:959-964, `wt-session.md` restart hint, guides 04, 08 §4, 14, 02, `docs/tools/ocr.md` :227-230, `wt/cmd/wt-model/CLAUDE.md`). Add `restart` to the host-command lists (`CLAUDE.md` Architecture, `wt-model-server.md` Commands table, `wt/README.md`).
2. **`wt-model token status` and `rotate`**, `tokenfile.Fingerprint` (domain-separated), the stale-copy scan, the Setup tab's token row; docs: "The token file", guide 13 §1, `wt-session.md` layout, `00-config-map.md`, CHANGELOG.
3. **Client side**: `wt token import` (with its handshake and framing), `wt-model token copy-to`, the `UnauthorizedError` wording and its pinned tests, the moved stubs, the TLS hint, guide 13's copy step and check, `ocr.md`'s 401 section, CHANGELOG (**Breaking:** wording).
4. **Optional: the Setup tab's rotate key**, with footer tiers and the T5 test.

Files pinned by the `UnauthorizedError` wording and moving together in PR 3: `modelping/errors_test.go` and `modelclient/client_test.go` (exact strings). `cmd/wt-session/launch_remote_test.go:446` pins the substring `token_file under [model-server]`, which the new wording keeps. `modelclient/session_test.go` (it asserts the heartbeat note, not this error) and the editor tests (they use hand-written fixtures) need no change. The TLS-hint change adds `modelping/classify_test.go:207` and `wt-session.md:186`. The OCR skill patch quotes the wire 401, which does not change.

## Rollout for #790 (after PR 2 is merged and installed with `make install`)

Run by the owner, not from an agent session: the restart cuts every live session's requests, and every running agent session holds the old token in its environment until relaunched.

1. In a plain terminal: `wt-model token rotate`.
2. Relaunch every agent session you want to keep (they re-read the token at launch).
3. `wt-model token status` shows the server holding the file's token; `wt smoke` reaches the gateway.
4. Delete the orphaned `~/.config/agent-wt/model-server.token`; update any literal header or profile copy the stale-copy report named.
5. Optionally delete or redact the transcript named in #790.
6. Close #790.

## Calls I made (to check while reading)

- **`kickstart -k` is the default restart; reload (bootout, bootstrap) only when the plist's arguments changed.** A reload has an unloaded window that a killed caller or a closed terminal can strand, and a token or `config.toml` change does not need it, since a fresh process reads both. The cost is that this rests on `kickstart -k` re-reading the token file, which the live check proves before any doc says so; if it does not, the default flips to the hardened reload with no other change. (An earlier draft made reload the default.)
- **Rotate refuses before it writes** (no restartable agent, a symlinked or unsafe token file, the record and the plist naming different files), and a token file is validated as `serve` will read it before any stop.
- **`copy-to` is stricter than a plain `ssh`**: handshake before the secret, allowlisted host, known host required for `--yes`, fixed ssh options, no free-form remote command. It adds friction for unusual hosts on purpose, since an agent-drivable command that sends a secret is the #790 risk in another form.
- **Import takes exactly one newline-terminated line, 4 KiB at most, printable ASCII**; a refused token or another API never replaces an existing token, while an unreachable or unmade check does so only with `--no-check` and an explicit unverified note.
- **A new client's URL** comes from `--url` or an existing stored url; there is no discovery, because the server cannot know a name the client reaches it by.
- **The stale-copy scan covers transcripts only with `--scan-transcripts`**, and shell profiles are optional; names only, regular files only, size-capped.
- No backup of the old token; no wire or `serve.json` change; the fingerprint is 8 hex characters of a domain-separated SHA-256 and the commands warn about tokens shorter than 32 characters.
- A command running inside a session that uses this server only gets a warning, never a refusal.
- `token status` has no `--json` in v1.
- `wt token import` refuses on a `local`-mode machine and only notes when `WT_MODEL_TOKEN*` is set.
- The restart question is asked once for the whole server, counting client sessions across all models.
- Exit 2 means "the stop was issued but the new server did not answer".
- The Setup tab's rotate key is a separate, droppable stage.

## Left to the builder

- The restart wait's timeout: the old server's graceful shutdown (HTTP 10 s, jobs 30 s, route restarts up to minutes) can exceed launchd's exit timeout, after which it is killed; choose the timeout and what the progress lines say from the live check.
- Whether launchd's `bootout` waits for the process or returns at once, the exact poll cadence (reuse the existing `BootoutTimeout`/`BootoutPoll`) and the bootstrap retry window for the reload path.
- How a process recognises that it runs inside a session that uses this server (for the warning only).
- The ssh handshake read timeout, and how the fake ssh seam models stdin/stdout.
- The fixed list of locations for the stale-copy scan, and whether to scan shell profile files at all (names only; never printing a line).
- Reading a token from a TTY without echo, if a dependency for it already exists; otherwise the refusal stands.
- The exact `Plan`/`Step` shapes for rotate and reload, and the shared non-TTY driver's signature.
- Whether `tokenCreateCmd` (`modelserver/auth.go:16`, the recipe in serve's "a token is required" error, pinned by `modelserver` tests only: `auth_test.go:56`, `server_test.go:341`) should now say `wt-model token rotate`.
- Hidden `wt token rotate|status|copy-to` stubs vs none (the proposal is to add them, as the group would otherwise print help and exit 0).
