# Repo-less client install — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `curl -fsSL …/install.sh | bash` installs `wt`, `wt-session`, the `*-wt` shims and the `wt-repo-cleanup` skill on macOS and Linux, with no checkout the user manages.

**Architecture:** A root `install.sh` (bash 3.2-safe, every statement inside functions, `main "$@"` last) downloads the ref's tarball into a hidden source directory, makes sure a Go toolchain of the version `wt/go.mod` requires is available, and runs a new root Makefile target `install-client`. That target builds only `wt-session` (through a new `wt/Makefile` `install-client`), installs the shims, then runs the existing `install-skills`. The Makefile stays the one source of truth for what gets built and copied.

**Tech Stack:** bash (3.2-compatible), GNU make, Go 1.26.7 (the version in `wt/go.mod`), curl, tar. Tests are bash scripts in the style of `bin/test-install-skills`, using stub `go`, `uname` and `codesign` on a scratch `PATH`.

**Spec:** `docs/superpowers/specs/2026-12-02-repo-less-client-install-design.md` (read it first; `CLAUDE.md` rules on worktrees and PR bodies apply).

## Global Constraints

- Targets: macOS and Linux, arm64 and amd64; any other `uname -s`/`uname -m` exits 1 naming the platform.
- Installs only: `wt`, `wt-session`, the seven `*-wt` shims, the `wt-repo-cleanup` skill. Never `wt-model`, `llmbench`, `modeltiers`, LiteLLM, any other skill.
- Touches only the install prefix (default `~/.local/bin`), the source directory (default `~/.local/share/local-ai-setup`), its sibling toolchain directory, and the agents' skill directories. No `sudo`, no shell-profile or `PATH` edits.
- Unattended: never prompts, never reads stdin, configurable by environment variables, non-zero exit on any failure; re-running upgrades in place.
- `codesign --force --sign -` runs on Darwin only (build and again after the copy); Linux skips it.
- The Go version the script requires is read from the `go` line of the extracted `wt/go.mod`, never hardcoded.
- `install.sh` must parse and run under macOS system bash 3.2 (no associative arrays, no `${v,,}`, no `case` inside `$( )` without parenthesised patterns).
- A PR body must not use a closing keyword followed by `#N` (write `Refs #N`). Work in the worktree `.claude/worktrees/repo-less-install` (branch `worktree-repo-less-install`, created from `main` at `e1cbd5b1`); never commit on the primary checkout's `main`.
- `make pre-pr` must be green before pushing (CI is off).

## Review Focus

Each line below has its test in the named task.

1. Install prefix does not exist (fresh VM has no `~/.local/bin`): it is created (Task 1).
2. Re-run over an installed, read-only `wt` (Linux refuses to `cp` over a running binary) replaces it, and a stale `wt-model` already in the prefix is left untouched (Task 1).
3. The download fails or is not a tarball (404 text, HTML page): exit 1 with a message, and the previous source tree and installed binaries are intact (Task 2).
4. The script arrives on stdin (`cat install.sh | bash`) and a truncated copy runs nothing (Task 2).
5. Prefix not on `PATH`: a warning, exit 0, no shell profile created or edited, nothing written outside the allowed directories (Task 2).

## File structure

- Modify `wt/Makefile`: `build-client`, `install-client` (client-only build and copy; honors `BINDIR`).
- Modify `Makefile`: `PREFIX`, `AGENTS`, root `install-client`, `install-skills` honoring `AGENTS`, `.PHONY`, `SHELL_SCRIPTS`, `test-all`.
- Create `bin/test-install-client`: tests the Makefile layer.
- Create `install.sh`: the bootstrap.
- Create `bin/test-install-sh`: tests `install.sh` end to end against a fixture tarball.
- Modify `bin/pre-pr:131`: run both new tests with `test-install-skills`.
- Modify `.claude/skills/wt-repo-cleanup/SKILL.md` (lines 12 and 76) and the docs listed in Task 4.

---

### Task 1: `install-client` Makefile targets

**Files:**
- Modify: `wt/Makefile` (after `install`, line ~48), `Makefile` (`.PHONY`, `SHELL_SCRIPTS`, `install-skills`, `install-all` neighborhood, `test-all`), `bin/pre-pr:131`
- Create: `bin/test-install-client`
- Also commit (first commit of the branch): the spec and this plan, copied into the worktree under the same `docs/superpowers/` paths.

**Interfaces:**
- Produces, `wt/Makefile`: `build-client` (builds `bin/wt-session`, copies it to `bin/wt`, ad-hoc `codesign` both on Darwin) and `install-client` (depends on `build-client`; `mkdir -p "$(BINDIR)"`; for each of `wt`, `wt-session` and every `bin/*-wt`: `rm -f` the destination, then `cp`; `chmod +x` the shims; on Darwin `codesign --force --sign -` the two copied binaries). Never builds or copies `wt-model`.
- Produces, root `Makefile`: variables `PREFIX ?= $(HOME)/.local/bin` and `AGENTS ?= claude pi codex`; `install-client` runs `$(MAKE) -C wt install-client BINDIR="$(PREFIX)"` then `$(MAKE) --no-print-directory install-skills AGENTS="$(AGENTS)"`; `install-skills` loops over `$(AGENTS)` instead of the literal list (default unchanged).
- Produces: `bin/test-install-client` (exit 0 pass, 1 a case failed, 2 a tool missing).

- [ ] **Step 1: Write `bin/test-install-client`** modeled on `bin/test-install-skills` (same `unset MAKEFLAGS…`, scratch dir, `fail()`, tools-directory pattern). A scratch `PATH` holds symlinks to the tools make and the recipes use (`sh make cp rm mkdir chmod mv uname cmp tr sed awk grep head sort cat dirname basename find ls ln env`; extend until the cases run) and stub `go` (on `build -o X …` writes `#!/bin/sh\necho stub-wt` to `X` and `chmod +x`; on `version` prints `go version go1.26.7 linux/arm64`), stub `codesign` (appends its argv to `$scratch/codesign.log`), stub `uname` (`-s` prints `$FAKE_UNAME_S`, `-m` prints `$FAKE_UNAME_M`), and fake agents. Cases, each running `make install-client PREFIX=<scratch>/prefix` with `HOME=<scratch>/home` **from a scratch copy of the tree** (copy `Makefile`, `wt/Makefile`, `wt/go.mod`, `wt/bin/*-wt` and `.claude/skills/wt-repo-cleanup/SKILL.md` into `<scratch>/tree`; never the real repo root, because `build-client` would overwrite the real, git-ignored `wt/bin/wt` and `wt/bin/wt-session` with stubs):
  - `fresh`: prefix does not exist; agents `claude codex` on PATH. Asserts: exit 0; `wt`, `wt-session` and all seven shims exist in the prefix and the shims are executable; `wt` and `wt-session` are identical (`cmp`); no `wt-model` in the prefix (the stub `go` is only ever asked to build `./cmd/wt-session`; log its argv and assert it never saw `./cmd/wt-model`); skill present for claude and codex, absent for pi.
  - `darwin` / `linux`: `FAKE_UNAME_S=Darwin` makes `codesign.log` non-empty (four calls: two in `build-client`, two after the copy); `FAKE_UNAME_S=Linux` leaves it absent or empty.
  - `rerun`: run twice; in between `chmod 555` the installed `wt` and put a `wt-model` file with content `old` in the prefix. Asserts: second run exits 0, `wt` content is the freshly built stub, `wt-model` still reads `old`.
  - `agents`: `make install-client AGENTS="claude"` with `claude` and `codex` both on `PATH` installs the claude skill only.
- [ ] **Step 2: Run it and see it fail**
  Run: `bin/test-install-client`
  Expected: FAIL — `make: *** No rule to make target 'install-client'`.
- [ ] **Step 3: Implement the `wt/Makefile` targets** as specified in Interfaces, quoting `"$(BINDIR)"` throughout. Add both to `.PHONY` and the `help` text. The `rm -f` before `cp` is deliberate: `cp` over a running executable fails on Linux (`Text file busy`).
- [ ] **Step 4: Implement the root `Makefile` changes** as specified in Interfaces. Add `install-client` and `test-install-client` to `.PHONY`, `bin/test-install-client` and `install.sh` (added by Task 2; add `bin/test-install-client` now) to `SHELL_SCRIPTS`, a `test-install-client:` target (`@bin/test-install-client`, with a `##` help line), `@$(MAKE) --no-print-directory test-install-client` in `test-all` after `test-install-skills`, and `make test-install-client &&` after `make test-install-skills &&` in `bin/pre-pr:131`.
- [ ] **Step 5: Run the new test, the existing skills test and lint**
  Run: `bin/test-install-client && bin/test-install-skills && make lint-shell`
  Expected: `test-install-client: ok`, `test-install-skills: ok`, lint passes.
- [ ] **Step 6: Commit** (spec, plan, Makefiles, test, `bin/pre-pr`)
  `git add docs/superpowers wt/Makefile Makefile bin/test-install-client bin/pre-pr && git commit -m "Add install-client: client-only build and install targets (Refs #<issue>)"` — if no issue exists, drop the reference.

---

### Task 2: `install.sh` — download, build, install

**Files:**
- Create: `install.sh` (mode 755), `bin/test-install-sh`
- Modify: `Makefile` (`SHELL_SCRIPTS` += `install.sh bin/test-install-sh`, a `test-install-sh` target wired into `test-all` and `bin/pre-pr:131` exactly as in Task 1)

**Interfaces:**
- Consumes: root `make install-client PREFIX=… AGENTS=…` (Task 1).
- Produces, configuration (flag overrides env overrides default): `LOCAL_AI_REF`/`--ref` (`HEAD`), `LOCAL_AI_PREFIX`/`--prefix` (`$HOME/.local/bin`), `LOCAL_AI_SRC`/`--src` (`$HOME/.local/share/local-ai-setup`), `LOCAL_AI_AGENTS`/`--agents` (`claude pi codex`), `--help`. Test hooks: `LOCAL_AI_TARBALL_URL` (default `https://codeload.github.com/ohanaverse/local-ai-setup/tar.gz/$REF`; may be `file://`), `LOCAL_AI_GO_BASE` (Task 3).
- Produces, functions (all in `install.sh`): `die MSG` (stderr, exit 1), `detect_platform` (sets `OS` to `darwin|linux` and `ARCH` to `arm64|amd64`; maps `aarch64`→`arm64`, `x86_64`→`amd64`), `check_prereqs` (lists **every** missing tool of `curl tar make` in one message), `fetch_source` (download to a temp file, extract with `tar -xzf … --strip-components=1` into a fresh temp directory beside `$LOCAL_AI_SRC`, then replace `$LOCAL_AI_SRC` by `rm -rf` + `mv`, so a failed download or extraction leaves the previous tree untouched), `required_go_version` (prints the `go` line of `$LOCAL_AI_SRC/wt/go.mod`), `go_version_ge A B` (numeric dotted compare; a non-numeric version such as `1.26rc1` is "less"), `ensure_go` (this task: `go` on `PATH` at least the required version, else `die` naming the required version and the machine's; Task 3 replaces the `die`), `run_make` (runs `make -C "$LOCAL_AI_SRC" install-client PREFIX=… AGENTS=…` with `GOTOOLCHAIN=local` exported and stdin from `/dev/null`), `report` (prints what was installed where; warns when `$LOCAL_AI_PREFIX` is not an element of `$PATH`; prints the next steps: run `wt config` and pick the Mode tab's `remote`, then import the model server's token, with the GitHub URL of `docs/guides/13-deployment-use-cases.md`), `main "$@"`.

- [ ] **Step 1: Write `bin/test-install-sh`** (same scaffolding as Task 1, tools dir extended with `curl tar mktemp wc`). A helper builds a fixture tarball `local-ai-setup-HEAD/…` from the real `Makefile`, `wt/Makefile`, `wt/go.mod`, `wt/bin/*-wt` and `.claude/skills/wt-repo-cleanup/SKILL.md` (so `go build` is only ever the stub). The script is always run as `cat install.sh | env … bash` with `LOCAL_AI_TARBALL_URL=file://<tarball>`. Cases and assertions:
  - `happy` (`FAKE_UNAME_S=Linux`, `FAKE_UNAME_M=aarch64`, agent `claude` on PATH): exit 0; `wt`, `wt-session`, shims in `$LOCAL_AI_PREFIX`; skill installed; source tree at `$LOCAL_AI_SRC`; `$HOME` contains only `.local` and `.claude`; output names the prefix and mentions `wt config`.
  - `darwin`: `FAKE_UNAME_S=Darwin`, `FAKE_UNAME_M=arm64` → `codesign.log` non-empty.
  - `platform`: `FAKE_UNAME_S=FreeBSD` → exit 1, message contains `FreeBSD`, `$HOME` empty.
  - `prereq`: a tools dir without `tar` and `make` → exit 1, one message naming both.
  - `badref` (Review Focus 3): first a happy run; then re-run with `LOCAL_AI_TARBALL_URL=file://<scratch>/missing.tar.gz`, and again with a URL to a text file containing `404: Not Found`. Each: exit 1, message non-empty, the previous `$LOCAL_AI_SRC/Makefile` and installed `wt` still present.
  - `path` (Review Focus 5): prefix not on `PATH` → exit 0 and output contains `not on your PATH`; no `.bashrc`, `.zshrc`, `.profile`, `.bash_profile` under `$HOME`.
  - `truncated` (Review Focus 4): the script cut at 50% and at 90% of its bytes, run as `… | bash` → `$HOME` still empty (nothing ran).
  - `oldgo` (Task 3 flips this): stub `go` printing `go1.20.1` → exit 1, message contains the required version.
- [ ] **Step 2: Run it and see it fail**
  Run: `bin/test-install-sh`
  Expected: FAIL — `install.sh` does not exist.
- [ ] **Step 3: Implement `install.sh`** per Interfaces. Notes the signature does not give: parse flags with a plain `while [ $# -gt 0 ]; case` loop; `mktemp -d` under `$(dirname "$LOCAL_AI_SRC")` so the final `mv` stays on one filesystem (create that directory with `mkdir -p` first); `trap` removes the temp directory on exit; download with `curl -fsSL --retry 3`; `set -eu` only inside `main`, with explicit `|| die` on each step; nothing reads stdin.
- [ ] **Step 4: Run the test** — `bin/test-install-sh` — Expected: `test-install-sh: ok`. Then `make lint-shell` (bash -n + shellcheck over `install.sh`) and run `/bin/bash -n install.sh` on macOS to confirm bash 3.2 parses it.
- [ ] **Step 5: Commit**
  `git add install.sh bin/test-install-sh Makefile bin/pre-pr && git commit -m "Add install.sh: repo-less client install for macOS and Linux"`

---

### Task 3: Go toolchain provisioning

**Files:**
- Modify: `install.sh` (`ensure_go`), `bin/test-install-sh`

**Interfaces:**
- Consumes: `required_go_version`, `go_version_ge`, `OS`, `ARCH` (Task 2).
- Produces: `LOCAL_AI_GO_BASE` (default `https://dl.google.com/go`); toolchain directory `"${LOCAL_AI_SRC}-toolchain"` (sibling of the source tree, so source replacement never deletes it); `ensure_go` sets `PATH` for this run to put `${LOCAL_AI_SRC}-toolchain/go/bin` first and never exports anything to the user's profile; `sha256_of FILE` (prints the hex digest with `sha256sum` or `shasum -a 256`, whichever exists).

- [ ] **Step 1: Extend `bin/test-install-sh`.** Replace the `oldgo` case: with the stub `go` too old (or absent), a fixture Go tarball `go<ver>.<os>-<arch>.tar.gz` (containing `go/bin/go`, the stub that reports the required version) and its `.sha256` file are served from `file://<scratch>/gobase` through `LOCAL_AI_GO_BASE`. Asserts: exit 0; `${LOCAL_AI_SRC}-toolchain/go/bin/go` exists; the installed `wt` came from it. Add `badsum` (the `.sha256` holds a wrong digest → exit 1, message contains `checksum`, no toolchain directory left behind) and `reuse` (second run does not download again: remove the served tarball before the run, still exit 0). The `happy` case with a good `go` on `PATH` asserts the toolchain directory is absent.
- [ ] **Step 2: Run it and see it fail.** Run: `bin/test-install-sh` — Expected: FAIL on `oldgo`/`badsum`/`reuse`.
- [ ] **Step 3: Implement the download** in `ensure_go`: filename `go$(required_go_version).$OS-$ARCH.tar.gz` fetched from `$LOCAL_AI_GO_BASE/<file>` and `<file>.sha256`; compare the digest, extract into a temp directory beside the toolchain directory, then `mv` into place only after the check passes; an existing toolchain directory whose `go version` already satisfies `go_version_ge` is reused.
- [ ] **Step 4: Check the real URLs once** (not part of the automated test): `curl -fsSI https://dl.google.com/go/go$(awk '/^go /{print $2}' wt/go.mod).linux-arm64.tar.gz.sha256` must return 200 for linux/amd64, linux/arm64 and darwin/arm64, darwin/amd64. If the `.sha256` URL form is wrong, fix `LOCAL_AI_GO_BASE`'s layout in the script and test, not the design.
- [ ] **Step 5: Run** `bin/test-install-sh && make lint-shell` — Expected: ok, lint passes.
- [ ] **Step 6: Commit** `git add install.sh bin/test-install-sh && git commit -m "install.sh: fetch and verify the Go toolchain when the machine's is too old"`

---

### Task 4: Skill text and docs

**Files:**
- Modify: `.claude/skills/wt-repo-cleanup/SKILL.md:12` and `:76`; `CLAUDE.md` (Commands, one entry after `make install-all`); `README.md:107` (Makefile line) plus an install pointer; `docs/guides/13-deployment-use-cases.md:9`; `docs/guides/01-initial-setup.md` (fresh-machine path, near line 36 and 69); `docs/guides/08-maintenance-and-troubleshooting.md` §9 (near line 714, skills install)

**Interfaces:**
- Consumes: the final flag, variable and target names from Tasks 1–3.

- [ ] **Step 1: Edit the skill.** Both "`make install` in the local-ai-setup repo" mentions also name the installer: "(`make install` in the local-ai-setup repo, or `curl -fsSL https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh | bash` on a machine without the repo)".
- [ ] **Step 2: Document the installer once, in guide 13**, as the way to put `wt` on a session machine or VM: the command, the `LOCAL_AI_*` variables and flags, pinning `LOCAL_AI_REF` for unattended use, that it installs client parts only (no `wt-model`, no LiteLLM; point to guide 14 and `wt-model setup` for the host), that re-running upgrades, and one platform line reading `Platform status: built, not run on macOS or Linux.` (Task 5 rewrites it from what it actually runs). Guides 01 and 08 §9 and `CLAUDE.md` and `README.md` get one line each linking to that section. Never embed a version or live model state in a guide.
- [ ] **Step 3: Verify** `make lint-skills && make check-links` — Expected: both pass.
- [ ] **Step 4: Commit** `git add .claude/skills/wt-repo-cleanup/SKILL.md CLAUDE.md README.md docs && git commit -m "Document the repo-less client install; skill names the installer"`

---

### Task 5: Real-platform verification and the gate

**Files:**
- Modify: `docs/guides/13-deployment-use-cases.md` (platform line), the spec's "Status" line

- [ ] **Step 1: Cross-compile.** From `wt/`: `GOOS=linux GOARCH=arm64 go build -o /dev/null ./cmd/wt-session` and the same with `GOARCH=amd64`. Expected: exit 0 each. If it fails, stop and report: Linux cannot be documented as supported.
- [ ] **Step 2: Run the installer in a clean Linux environment** (a container through whichever of `docker`, `podman` or `lima` is installed; if none is, do not ask: skip to Step 4 and record Linux as "built, not run"), with the branch's `install.sh` and `LOCAL_AI_TARBALL_URL=file://…` of a tarball made from the branch (the branch is not on `HEAD` yet). Expected: exit 0; `wt --help`, `wt worktrees --help` and `wt config --help` run; the claude/pi/codex skill directories present only for agents on that machine. Record what ran; record what failed.
- [ ] **Step 3: Run it on macOS** with a scratch `HOME` (`HOME=$(mktemp -d)`) and a prefix inside it; confirm `wt --version`-equivalent (`wt --help`) starts, i.e. the codesign steps worked (no exit 137).
- [ ] **Step 4: Set the platform line** in guide 13: "macOS: run on <date>. Linux: run on <date> in <environment>" for what Steps 2–3 ran, or "built, not run" for anything that did not run.
- [ ] **Step 5: Gate.** Run `make pre-pr` with `run_in_background`, redirect to a log, read the exit from the log. Expected: exit 0. Do not push: the push and the PR belong to the finishing step, which asks the user first (the PR body says `Refs #<issue>` or has no issue reference, never a closing keyword).
- [ ] **Step 6: Commit** the doc change (no push).

---

## Self-review notes

- Spec coverage: entry point and `main` wrapper (Task 2); configuration variables (Task 2); platform detection (2); prerequisites (2); tarball fetch without git (2); Go provisioning with checksum (3); `install-client` target (1); `wt-repo-cleanup` text (4); docs list (4); tests, shellcheck, Linux cross-compile and real runs (1–3, 5); anti-goals: nothing outside the allowed directories (Task 2 `path`/`happy`), no half-run (Task 2 `truncated`), no stale ref (the `badref` case leaves the previous install and fails loudly), no unverified Linux claim (Task 5 Step 4).
- Names used across tasks: `install-client`, `build-client`, `PREFIX`, `AGENTS`, `LOCAL_AI_*`, `required_go_version`, `go_version_ge`, `ensure_go`, `OS`, `ARCH`, the toolchain directory `"${LOCAL_AI_SRC}-toolchain"`.
- My calls, not in the spec: exit code 1 for every failure; `GOTOOLCHAIN=local` during the build; the toolchain directory is a sibling of the source tree; `rm -f` before `cp` in `wt/Makefile install-client`; the Go download base `https://dl.google.com/go` (Task 3 Step 4 checks it).
