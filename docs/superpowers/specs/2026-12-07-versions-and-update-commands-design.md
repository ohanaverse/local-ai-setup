# Versions and update commands for wt and wt-model — design

Date: 2026-12-07. Status: awaiting approval (short design; nothing built).

## Intent and why

`wt` / `wt-session` (the client) and `wt-model` (the server) now run on different machines: a VM
runs the client and the host runs the server. They must be compatible, and today nobody can tell
whether they are. `wt --version` and `wt-model --version` print a hard-coded `0.1.0` (`var version`
in each `main.go`; the `-ldflags -X main.version` hook is documented but nothing sets it), and
neither binary can update itself.

The two components are meant to move together. So: give each binary a real, stamped version; let
the client read the server's version from the server it is talking to; warn on every session
launch when they differ; and give each binary an `update` command.

## Goals

- `wt version` / `wt-model version` (and the existing `--version`) print a real build identity.
- `GET /control/v1/ping` reports the server's build, so the client can compare.
- `wt` warns, on every session launch, when its build differs from the server's.
- `wt update` and `wt-model update` check for and install a newer build, asking first.
- A repo install (checkout) and a repo-less client install (`install.sh`) report the same kind of
  version.

## Non-goals

- No refusal on a version mismatch. The only hard gate stays `api_major` / `schema`
  (`modelping.CheckPing`), unchanged.
- No release pipeline, no downloaded prebuilt binaries, no self-replacing binary.
- `wt-model` is still never installed by `install.sh`; `wt-model update` is for a machine that has
  the checkout.
- Anti-goal: a mismatch warning that locks a VM out of recovery, or that is silent when it
  matters.

## Approaches considered

- **A. Wrap what exists (chosen).** `update` drives `bin/update/wt` (`make install`) on a checkout
  machine and the `install.sh` logic on a repo-less client. Least new code; reuses the codesign,
  Go-version and pinned-ref handling. Cost: `update` shells out, so it needs `bash`, `make` and a
  Go toolchain on the machine (the installer already fetches Go when missing).
- **B. Check only.** Print the command to run. Safest, but you would still run it by hand.
- **C. Self-updating binary.** Needs published release artifacts, which do not exist. Rejected.

## Design

### Version identity

Three stamped values, set with `-ldflags -X` at build (`wt/Makefile` `build`, so `make install`,
`install.sh` and `bin/update/wt` all get them):

- `version`: `git describe --tags --always --dirty` (no tags exist today, so a short commit,
  `-dirty` when the tree is).
- `commit`: full sha.
- `built`: UTC date.

A tarball install has no `.git`. `install.sh` therefore passes the commit it fetched through the
environment (`LOCAL_AI_COMMIT`), and the Makefile uses it when `git` cannot answer. When neither is
available the version prints as `unknown`, never `0.1.0`.

### Compatibility epoch

`modelapi.ClientServerEpoch` (an integer, starts at 1) is bumped by any change that needs both
sides updated and that does not already bump `APIMajor` or `SchemaVersion` (a new endpoint, a
changed field meaning). It is the "these builds will misbehave" signal; a plain commit difference
is the milder "builds differ".

### Wire

`modelapi.Ping` gains optional `version`, `commit` and `epoch` fields. This follows the package's
own rule (a minor version may add optional fields; a client ignores unknown ones), so an older
client and an older server both keep working. `docs/contracts/model-api.sample.json` and its
contract tests change in the same commit. `/control/v1/ping` is token-gated like the rest of
`/control/v1`, and the client already pings (`modelclient.Client.Ping` caches the reply), so the
launch check adds no request.

### Commands

- `wt version` / `wt-model version`: own build; `wt version` also asks the configured server and
  prints its build, then one line: *matches*, *builds differ*, *epoch differs* or *server does not
  report a version* (an older server; not an error). `--json` for scripts. No server configured:
  prints only its own. `wt-model version` prints its own build.
- `wt update [--check] [--yes] [--ref REF]` and `wt-model update [--check] [--yes]`:
  - Checkout machine (the stamped repo root still holds `bin/update/wt` and a `Makefile`): `--check`
    runs `bin/update/wt --check` (it changes nothing); an update runs `make -C <root> install-all`
    (decided 2026-12-07), which rebuilds `wt`, `wt-session` and `wt-model` and refreshes the
    `wt-repo-cleanup` skill for each agent found on `PATH`, so it matches what a re-run of
    `install.sh` leaves on a client.
  - Repo-less client: download `install.sh` at the ref, show what will run, ask, then run it with
    stdin from `/dev/null`. `--check` compares the installed commit to the ref's head and changes
    nothing. The ref defaults to the installed commit's `LOCAL_AI_REF` if one was recorded, else
    `HEAD`; pin it for unattended use.
  - Asks before it writes, as the other write commands here do; `--yes` skips; no terminal and no
    `--yes` exits 3 (approval missing). Other exits: 0 done or up to date, 1 could not start, 2
    failed.
  - `wt-model update` ends by offering `wt-model restart`: the running server keeps the old binary
    until restarted.

### Launch warning

On every session launch `wt` compares its build with the server's cached ping and prints at most one
line to stderr, then carries on: a mild line when only the commit differs, a stronger one when the
epoch differs. Both name `wt update` (client) and `wt-model update` (server). Silent when the builds
match, when no server is configured (`local` mode) and when the server does not report a version.
Never printed to stdout, so `--json` output is untouched. `WT_NO_VERSION_WARN=1` silences it for
deliberate mismatches.

## Constraints

- `wt/CLAUDE.md` and `wt-model` notes apply: wire types stay in `internal/modelapi`; the fixture
  and its contract tests move with the type.
- Docs: a new command surface needs entries in `wt/docs/` (`wt-model.md` and a new `wt-update.md`)
  and the guides that list commands (`docs/guides/08-maintenance-and-troubleshooting.md`, guide 13
  for the client); `CLAUDE.md`'s Commands list gains the two commands. Guides do not embed live
  versions: show the command.
- `make pre-pr` is the gate; GitHub CI is off.
- `make install-all` is the single place that knows how to install a checkout and `bin/update/wt
  --check` the single place that judges staleness; `wt update` calls them and reimplements neither.

## Left to the builder

- How `install.sh` learns the sha of what it fetched (the codeload tarball's top directory name, or
  one API call) and how `--check` on a client asks for the ref's head without `git` (unauthenticated
  GitHub API rate limit applies); a failure to learn it makes `--check` say "could not check",
  exit 1.
- How `wt` finds the checkout (stamped repo root, verified at run time) and what it does when that
  path is gone.
- Exact warning wording, and the flag set of `version --json`.
- Splitting into PRs; a natural order is stamping, then ping fields and `version`, then the launch
  warning, then `update`.

## My calls (change any of these)

- A build difference warns and never blocks, including an epoch difference.
- `WT_NO_VERSION_WARN` exists.
- `wt update` on a checkout machine runs `make install-all` (the user's decision), so it also
  rebuilds `wt-model` and refreshes the skill there.
- An epoch is added even though `schema` exists, so changes that do not touch the catalog can still
  be flagged.
