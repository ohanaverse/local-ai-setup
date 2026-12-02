# Repo-less client install — design

Date: 2026-12-02. Status: implemented (`install.sh`, `make install-client`); what has run on which platform is the platform status line in guide 13, "Install the wt client without the repo".

## Intent and why

Put the client half of the wt stack on another machine or a VM with one command and no
checkout to run by hand, in the style of `curl -fsSL https://claude.ai/install.sh | bash`,
`curl -fsSL https://mise.run | sh` and Homebrew's `/bin/bash -c "$(curl -fsSL …/install.sh)"`.
The driver is a second machine or a VM, installed in an automated, headless way. Targets are
macOS and Linux, arm64 and amd64.

Today the only route is `git clone` then `make install-all` (`Makefile` `install-all`,
`wt/Makefile` `install`). `make install-all` also installs `llmbench` and `modeltiers` (a
`uv sync` venv inside the checkout; `llmbench` reads `docs/contracts/process-providers.toml`
relative to its own source, `process_spec.py`), and `wt-model`, none of which a session
machine needs.

## What a client machine needs

`docs/guides/13-deployment-use-cases.md`: a session machine or VM needs `wt` / `wt-session` and
the `*-wt` shims only. `wt` never runs the `wt-model` binary (checked: no `exec` of it in
`wt/cmd/wt-session` or `wt/internal`); the Mode tab's `local` only points at `wt-model setup`.
The model host holds LiteLLM, Postgres, the LaunchAgent plist and the backends (ollama, omlx,
mtplx, rec, sushi, mlx-lm-server); guide 14 says "wt never installs LiteLLM". That stack is
hand-written, secret-bearing and macOS-only, so it stays out.

## Goals

- One command installs `wt`, `wt-session`, the `*-wt` shims and the `wt-repo-cleanup` skill
  (for each of claude, pi and codex found on `PATH`), on macOS and Linux.
- Unattended: no prompt, configurable by environment variables, non-zero exit on any failure.
- Re-running upgrades in place.
- Binaries and skill come from one ref, so they stay in sync (`CLAUDE.md` requires the skill
  and `wt` to move together).
- The Makefile stays the single source of truth for what is built and copied.

## Non-goals

`wt-model`; LiteLLM, Postgres, Redis and the model backends; `llmbench`, `modeltiers` and
their skills; the other `wt-*` skills (all repo-local; `wt-manage-slot-profiles` is the
near-miss, since only its scores-refresh step needs `modeltiers` — a follow-up); prebuilt
release binaries; Windows; configuring the connection to a model server (the installer prints
the next steps and does not run them).

## Anti-goals (a failure even if it technically works)

- Touching anything outside the install prefix, the source directory, its two siblings
  `<src>-toolchain` and `<src>-cache` (Go's module and build caches for the client build) and the
  agents' skill directories (no system Go, no `PATH` or shell-profile edits, no `sudo`). Go's own
  telemetry counters under the user config directory are outside the installer's control.
- A half-run after a truncated download.
- Silently installing a stale or unrelated ref.
- Claiming Linux support that no one ran.

## Constraints

- `wt/go.mod` requires Go 1.26.7; `go build` is the only way to get the binary. The build
  runs with `GOMODCACHE` and `GOCACHE` under `<src>-cache` (a sibling of the source directory,
  never deleted by the installer) and `-modcacherw` in `GOFLAGS`, so a plain `rm -rf` removes
  everything the installer made.
- macOS needs an ad-hoc `codesign --force --sign -` after the build and again after the copy
  (`wt/Makefile`: AMFI kills an unsealed copy). Linux must skip it.
- The repo is public, so `https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh`
  and `https://codeload.github.com/ohanaverse/local-ai-setup/tar.gz/<ref>` need no credentials.
  There are no tags or releases; CI is disabled, so the gate is `make pre-pr`.
- The existing `wt` `install` target copies `bin/*`, which includes `wt-model`; the client
  target must not.
- Repo rules: work in a worktree (`wt -W`); a PR body must not use a closing keyword with a
  number; guides never embed live model state.

## Approaches considered

- **A. Bootstrap script, hidden source tree (chosen).** `install.sh` fetches a ref, ensures Go,
  runs a Makefile target. Small, no release process, always as current as the ref, binaries
  and skill from one ref. Costs: Go and `make` on the target and a build of about a minute.
- **B. Prebuilt release tarballs** (darwin and linux, arm64 and amd64, cross-compiled and
  published with `gh release create`; tarball holds binaries, shims and skill). Fast, no
  toolchain on the target. Costs a manual release step per change (CI is off) and a Linux
  build nobody has verified. Not chosen now; the script is written so a download path can be
  added later without changing how it is called.
- **C. Both, with fallback.** The most to maintain. Not chosen.

The user approved A, client-only.

## Design

**Entry point.** A root `install.sh`. Run as `curl -fsSL <raw url> | bash`, `bash -s -- <flags>`,
or Homebrew's `/bin/bash -c "$(curl …)"`. Every statement lives inside functions and the last
line calls `main "$@"`, so a truncated download runs nothing.

**Configuration** (environment variables, with matching flags where useful; defaults in
parentheses): `LOCAL_AI_REF` (`HEAD`), `LOCAL_AI_PREFIX` (`~/.local/bin`), `LOCAL_AI_SRC`
(`~/.local/share/local-ai-setup`), `LOCAL_AI_AGENTS` (every of claude, pi, codex found on
`PATH`, as `install-skills` does today). `NONINTERACTIVE=1` is accepted and the script never
prompts anyway.

**Steps.**

1. Detect `uname -s` / `uname -m`; accept darwin and linux on arm64/amd64; otherwise exit 1 naming
   the platform.
2. Check `curl`, `tar` and `make`; list every missing one at once and exit 1.
3. Download the ref's tarball from codeload into a fresh temp directory and extract it into
   `LOCAL_AI_SRC` (replacing a previous copy; no `git` needed). Treat the download as
   untrusted data: extract into a new empty directory, run nothing from the temp directory.
4. Go: use `go` on `PATH` when it is at least 1.26.7; otherwise download the official
   `go1.26.7.<os>-<arch>.tar.gz` from go.dev into `LOCAL_AI_SRC`'s own toolchain directory,
   verify its published sha256, and use it for this run only. (My call.)
5. Run `make install-client PREFIX=… ` from the source tree (new target, below).
6. Print the result: what was installed where, a warning when the prefix is not on `PATH`
   (the script does not edit profiles), and the next steps for a session machine: `wt config`
   Mode tab `remote`, then the token import (`wt-model token copy-to` run on the host, or copy
   the token file; guide 13 on GitHub, as a URL because the repo is not on this machine).

**New Makefile target `install-client`** (root `Makefile`; builds through `wt/Makefile`):
builds only `wt-session` (`go build ./cmd/wt-session`), copies it to `wt`, installs the
`*-wt` shims, `codesign`s on Darwin only, then runs `install-skills`. It never builds or
copies `wt-model`, never touches `llmbench` or `modeltiers`, and honors `PREFIX` (default
`~/.local/bin`). `install-all` and `install` are unchanged. The skill source, directories and
the on-`PATH` test remain `install-skills`'s.

**`wt-repo-cleanup` skill text.** The two lines that say "`make install` in the local-ai-setup
repo" (prerequisite and failure table) also name the installer. `wt` and the skill change in
the same PR.

**Docs.** `CLAUDE.md` Commands (one entry), `README.md`, `docs/guides/13-deployment-use-cases.md`
(the install line), `docs/guides/01-initial-setup.md` (the fresh-machine path), and
`docs/guides/08-maintenance-and-troubleshooting.md` §9 (skills install). The guide states the
command and its variables, never a version or a live state.

## Testing and verification

- `bin/test-install-client` modeled on `bin/test-install-skills`: a scratch `HOME`, a fake
  `PATH` with stub `claude`/`pi`/`codex`, a local tarball in place of codeload (the script
  reads its download base from a variable for this), asserting the installed files, that
  `wt-model` is absent, that an absent agent is skipped, idempotent re-run, and a non-zero exit
  on a missing prerequisite. Wired into `make test-all` like `test-install-skills`.
- `shellcheck` on `install.sh` (a Makefile lint target, with the existing ones).
- `GOOS=linux GOARCH=arm64|amd64 go build ./cmd/wt-session` as a step of the plan before
  anything claims Linux.
- A real run of the installer in a Linux container or VM and on a clean macOS `HOME`. Linux
  support is documented only after that run; until then the doc says "built, not run".
- `make pre-pr` green before the PR is pushed.

## Left to the builder

The exact flag spellings; the temp-directory and error-message wording; how the Go toolchain
directory is laid out; whether to add `--uninstall` (not required); how the source download
base is parameterized for the test.

## Open points to settle in the plan

- Whether `HEAD` as the default ref is right when `main` can be mid-change; pinning is
  supported, and the guide recommends it for unattended use.
- Linux behavior of `wt` itself (`internal/survey` and `internal/lifecycle` carry
  per-OS files) is unverified; the first Linux run may find runtime gaps that this design does
  not cover.
- Whether Linux agents expose the same skill directories as macOS (`~/.claude/skills`,
  `~/.agents/skills`, `~/.codex/skills`); `install-skills` assumes they do.
