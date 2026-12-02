#!/bin/bash
# install.sh — put the wt client (wt, wt-session, the *-wt shims and the wt-repo-cleanup skill) on
# this machine from a ref of ohanaverse/local-ai-setup. No checkout, no prompts, macOS or Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh | bash
#   curl -fsSL .../install.sh | bash -s -- --ref <sha-or-branch> --prefix ~/bin
#
# It downloads the ref's tarball, extracts it into LOCAL_AI_SRC, and runs `make install-client` there.
# It installs the client only: never wt-model, LiteLLM, llmbench or modeltiers. It touches the install
# prefix, the source directory, the agents' skill directories and nothing else: no sudo, no shell
# profile or PATH edits. Re-running upgrades in place.
#
# Every statement is inside a function and the last line calls main, so a truncated download runs
# nothing. The script may itself arrive on stdin, so every child but curl gets stdin from /dev/null.
# Must parse and run under macOS system bash 3.2.

# die MSG -> message on stderr, exit 1. (Inside $( ) it ends only the subshell: callers check status.)
die() {
    printf 'install.sh: %s\n' "$*" >&2
    exit 1
}

usage() {
    cat <<'EOF'
Usage: install.sh [--ref REF] [--prefix DIR] [--src DIR] [--agents "A B"] [--help]

Installs the wt client: wt, wt-session, the *-wt shims, and the wt-repo-cleanup skill for each
agent found on PATH. Never wt-model, LiteLLM, llmbench or modeltiers. Never prompts.

  --ref REF       git ref to install: a branch, tag or commit sha        (LOCAL_AI_REF, default HEAD)
  --prefix DIR    where wt, wt-session and the shims go                  (LOCAL_AI_PREFIX, default ~/.local/bin)
  --src DIR       where the source tree is kept; replaced on each run    (LOCAL_AI_SRC, default ~/.local/share/local-ai-setup)
  --agents "A B"  agents to install the skill for, those found on PATH   (LOCAL_AI_AGENTS, default "claude pi codex")
  --help          this text

A flag overrides its variable, a variable overrides the default. Pin LOCAL_AI_REF to a commit for
unattended use. LOCAL_AI_TARBALL_URL replaces the download URL (tests; file:// works).
EOF
}

# cleanup -> removes the temp directory; runs on every exit.
cleanup() {
    # LOCAL_AI_TMP is set empty first thing in main and then only to a directory this script made.
    if [ -n "${LOCAL_AI_TMP:-}" ]; then
        rm -rf "$LOCAL_AI_TMP"
    fi
}

# detect_platform -> sets OS (darwin|linux) and ARCH (arm64|amd64), or dies naming the platform.
detect_platform() {
    local s m
    s=$(uname -s) || die "cannot run uname -s"
    m=$(uname -m) || die "cannot run uname -m"
    case "$s" in
        (Darwin) OS=darwin ;;
        (Linux) OS=linux ;;
        (*) die "unsupported platform: $s $m (macOS and Linux on arm64 or amd64 only)" ;;
    esac
    case "$m" in
        (arm64|aarch64) ARCH=arm64 ;;
        (x86_64|amd64) ARCH=amd64 ;;
        (*) die "unsupported platform: $s $m (macOS and Linux on arm64 or amd64 only)" ;;
    esac
}

# check_prereqs -> dies once, naming every missing tool of curl, tar and make.
check_prereqs() {
    local missing="" t
    for t in curl tar make; do
        if ! command -v "$t" > /dev/null 2>&1; then
            missing="$missing $t"
        fi
    done
    if [ -n "$missing" ]; then
        die "missing required tools:$missing (install them and run again)"
    fi
}

# fetch_source -> downloads the ref's tarball and replaces LOCAL_AI_SRC with it. The download is
# untrusted data: it is extracted into a fresh empty directory, nothing in it is run, and the old
# tree is replaced only after the download and the extraction both succeeded.
fetch_source() {
    local url parent tarball extract
    url=${LOCAL_AI_TARBALL_URL:-https://codeload.github.com/ohanaverse/local-ai-setup/tar.gz/$LOCAL_AI_REF}
    parent=$(dirname "$LOCAL_AI_SRC")
    mkdir -p "$parent" || die "cannot create $parent"
    LOCAL_AI_TMP=$(mktemp -d "$parent/.local-ai-install.XXXXXX") || die "cannot create a temp directory in $parent"
    tarball="$LOCAL_AI_TMP/source.tar.gz"
    extract="$LOCAL_AI_TMP/extract"

    printf 'Downloading %s\n' "$url"
    curl -fsSL --retry 3 -o "$tarball" "$url" < /dev/null || die "download failed: $url"
    mkdir "$extract" || die "cannot create $extract"
    tar -xzf "$tarball" -C "$extract" --strip-components=1 < /dev/null \
        || die "the download is not a tar.gz of a source tree: $url"
    if [ ! -f "$extract/Makefile" ] || [ ! -f "$extract/wt/go.mod" ]; then
        die "the download is not the local-ai-setup source tree (no Makefile and wt/go.mod): $url"
    fi

    # Never rm -rf something that is not a previous install of ours: an existing non-empty directory
    # needs the marker this script writes below, and a directory with a .git is never replaced (a
    # developer's checkout has wt/go.mod too).
    if [ -e "$LOCAL_AI_SRC" ] || [ -L "$LOCAL_AI_SRC" ]; then
        if [ -L "$LOCAL_AI_SRC" ] || [ ! -d "$LOCAL_AI_SRC" ]; then
            die "$LOCAL_AI_SRC exists and is not a directory; choose another --src"
        fi
        if [ -e "$LOCAL_AI_SRC/.git" ] || [ -L "$LOCAL_AI_SRC/.git" ]; then
            die "$LOCAL_AI_SRC contains a .git (a checkout, not an install); choose another --src"
        fi
        if [ -n "$(ls -A "$LOCAL_AI_SRC")" ] && [ ! -f "$LOCAL_AI_SRC/$MARKER" ]; then
            die "$LOCAL_AI_SRC is not empty and has no $MARKER (not made by this installer); choose another --src"
        fi
    fi
    printf '%s\n' "$LOCAL_AI_REF" > "$extract/$MARKER" || die "cannot write $extract/$MARKER"
    rm -rf "$LOCAL_AI_SRC" || die "cannot remove the previous $LOCAL_AI_SRC"
    mv "$extract" "$LOCAL_AI_SRC" || die "cannot move the new tree to $LOCAL_AI_SRC"
}

# required_go_version -> prints the go line of the extracted wt/go.mod (status 1 with a message if none).
required_go_version() {
    local v
    v=$(awk '/^go[ \t]/ {print $2; exit}' "$LOCAL_AI_SRC/wt/go.mod") || v=""
    if [ -z "$v" ]; then
        printf 'install.sh: no go line in %s/wt/go.mod\n' "$LOCAL_AI_SRC" >&2
        return 1
    fi
    printf '%s\n' "$v"
}

# go_version_ge A B -> status 0 when dotted numeric version A >= B. A version with anything but
# digits and single dots (1.26rc1, devel, empty) is less than everything.
go_version_ge() {
    local a=$1 b=$2 pa pb i n x y
    case "$a" in (""|.*|*.|*..*|*[!0-9.]*) return 1 ;; esac
    case "$b" in (""|.*|*.|*..*|*[!0-9.]*) return 1 ;; esac
    IFS=. read -r -a pa <<< "$a"
    IFS=. read -r -a pb <<< "$b"
    n=${#pa[@]}
    if [ "${#pb[@]}" -gt "$n" ]; then n=${#pb[@]}; fi
    i=0
    while [ "$i" -lt "$n" ]; do
        x=$((10#${pa[$i]:-0}))
        y=$((10#${pb[$i]:-0}))
        if [ "$x" -gt "$y" ]; then return 0; fi
        if [ "$x" -lt "$y" ]; then return 1; fi
        i=$((i + 1))
    done
    return 0
}

# ensure_go -> go on PATH at least the version wt/go.mod requires. Else dies (a later change fetches one).
ensure_go() {
    local need have=""
    need=$(required_go_version) || die "cannot read the required Go version"
    if command -v go > /dev/null 2>&1; then
        have=$(go version < /dev/null 2>/dev/null | awk '{print $3}' | sed 's/^go//') || have=""
    fi
    if [ -n "$have" ] && go_version_ge "$have" "$need"; then
        return 0
    fi
    die "Go $need or newer is required to build wt; this machine has ${have:-no go on PATH}"
}

# run_make -> make install-client in the source tree: GOTOOLCHAIN=local so go never downloads one.
run_make() {
    GOTOOLCHAIN=local
    export GOTOOLCHAIN
    make -C "$LOCAL_AI_SRC" install-client PREFIX="$LOCAL_AI_PREFIX" AGENTS="$LOCAL_AI_AGENTS" < /dev/null \
        || die "make install-client failed (see the output above)"
}

# report -> what was installed where, a PATH warning, the next steps.
report() {
    printf '\n'
    printf 'Installed the wt client (%s/%s) from %s:\n' "$OS" "$ARCH" "$LOCAL_AI_REF"
    printf '  commands:  wt, wt-session and the *-wt shims in %s\n' "$LOCAL_AI_PREFIX"
    printf '  skill:     wt-repo-cleanup for each of "%s" found on PATH (see the make output above)\n' "$LOCAL_AI_AGENTS"
    printf '  source:    %s (replaced on each run)\n' "$LOCAL_AI_SRC"
    case ":$PATH:" in
        (*":$LOCAL_AI_PREFIX:"*) ;;
        (*)
            printf '\nWarning: %s is not on your PATH. Add it in your shell profile, for example:\n' "$LOCAL_AI_PREFIX"
            # shellcheck disable=SC2016 # the $PATH is for the user to paste, not to expand here
            printf '  export PATH="%s:$PATH"\n' "$LOCAL_AI_PREFIX"
            ;;
    esac
    printf '\nNext steps for a session machine:\n'
    printf '  1. Run: wt config   and pick the Mode tab'"'"'s "remote".\n'
    printf '  2. Import the model server'"'"'s token (guide: https://github.com/ohanaverse/local-ai-setup/blob/%s/docs/guides/13-deployment-use-cases.md).\n' "$LOCAL_AI_REF"
}

# abs_path P -> P made absolute against the current directory, trailing slashes dropped.
abs_path() {
    local p=$1
    case "$p" in
        (/*) ;;
        (*) p="$PWD/$p" ;;
    esac
    while [ "${#p}" -gt 1 ] && [ "${p%/}" != "$p" ]; do
        p=${p%/}
    done
    printf '%s\n' "$p"
}

main() {
    set -eu
    # Set before the trap: cleanup removes this directory, so an inherited value must never reach it.
    LOCAL_AI_TMP=""
    MARKER=.local-ai-install
    trap cleanup EXIT
    trap 'exit 1' INT TERM HUP

    if [ -z "${HOME:-}" ]; then
        die "HOME is not set"
    fi
    LOCAL_AI_REF=${LOCAL_AI_REF:-HEAD}
    LOCAL_AI_PREFIX=${LOCAL_AI_PREFIX:-$HOME/.local/bin}
    LOCAL_AI_SRC=${LOCAL_AI_SRC:-$HOME/.local/share/local-ai-setup}
    LOCAL_AI_AGENTS=${LOCAL_AI_AGENTS:-claude pi codex}
    while [ $# -gt 0 ]; do
        case "$1" in
            (--help|-h) usage; exit 0 ;;
            (--ref|--prefix|--src|--agents)
                if [ $# -lt 2 ]; then die "$1 needs a value (see --help)"; fi
                case "$1" in
                    (--ref) LOCAL_AI_REF=$2 ;;
                    (--prefix) LOCAL_AI_PREFIX=$2 ;;
                    (--src) LOCAL_AI_SRC=$2 ;;
                    (--agents) LOCAL_AI_AGENTS=$2 ;;
                esac
                shift 2
                ;;
            (--ref=*) LOCAL_AI_REF=${1#--ref=}; shift ;;
            (--prefix=*) LOCAL_AI_PREFIX=${1#--prefix=}; shift ;;
            (--src=*) LOCAL_AI_SRC=${1#--src=}; shift ;;
            (--agents=*) LOCAL_AI_AGENTS=${1#--agents=}; shift ;;
            (*) die "unknown option: $1 (see --help)" ;;
        esac
    done
    LOCAL_AI_PREFIX=$(abs_path "$LOCAL_AI_PREFIX")
    LOCAL_AI_SRC=$(abs_path "$LOCAL_AI_SRC")
    case "$LOCAL_AI_SRC" in
        (/|"$HOME"|"$LOCAL_AI_PREFIX") die "refusing to use $LOCAL_AI_SRC as the source directory" ;;
    esac

    detect_platform
    check_prereqs
    fetch_source
    ensure_go
    run_make
    report
}

main "$@"
