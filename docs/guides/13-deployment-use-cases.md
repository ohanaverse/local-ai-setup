# Deployment use cases — one `wt-model` server, `wt` sessions anywhere

> Use this to: run the model half of wt (`wt-model serve`) and its sessions (`wt` / `wt-session`) in one of three layouts — both on one machine, a VM sandbox against its host, or two machines — and point a session at a server.
>
> Verified against: the `wt-model`/`wt-session` split on 2026-11-16 (commands taken from `wt-model --help` and [wt-model-server.md](../../wt/docs/wt-model-server.md); not run live for this guide)

## Prerequisites

- **wt installed on every machine that needs it** — `make install` from the repo root (or `make -C wt install`): it builds `wt-session`, `wt` (the same binary under two names) and `wt-model`, and copies them and the `*-wt` shims to `~/.local/bin/`. The machine that runs the models needs all of them; a session machine needs `wt` / `wt-session` and the shims only, which [the repo-less client install](#install-the-wt-client-without-the-repo) puts there without a checkout.
- **The LiteLLM proxy configured on the model host** — `wt-model litellm set --url URL --api-key KEY` there ([04-litellm-config](04-litellm-config.md)). `wt-model serve` reads that pair and refuses to start without it. A session never reads it.

## Install the wt client without the repo

A session machine or VM needs only the client, and it needs no checkout of this repository for it. `install.sh` at the repo root downloads a ref's source, builds the client and installs it; its platform check accepts macOS and Linux (arm64 or amd64; see the platform status at the end of this section for what has actually run) and it never prompts:

```bash
curl -fsSL https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh | bash
# with flags:
curl -fsSL https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh | bash -s -- --ref <commit> --prefix ~/bin
# Homebrew's form works too, but if curl fails it runs an empty script and exits 0: look for "Installed the wt client"
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh)"
```

`curl -fsSL https://raw.githubusercontent.com/ohanaverse/local-ai-setup/HEAD/install.sh | bash -s -- --help` prints the flags (the machine has no `install.sh` file to run). Each flag has a variable; a flag overrides its variable and a variable overrides the default:

| Flag | Variable | Default | Meaning |
|---|---|---|---|
| `--ref REF` | `LOCAL_AI_REF` | `HEAD` | branch, tag or commit sha to install |
| `--prefix DIR` | `LOCAL_AI_PREFIX` | `~/.local/bin` | where `wt`, `wt-session` and the `*-wt` shims go |
| `--src DIR` | `LOCAL_AI_SRC` | `~/.local/share/local-ai-setup` | where the source tree is kept |
| `--agents "A B"` | `LOCAL_AI_AGENTS` | `claude pi codex` | agents to install the skill for (`claude`, `pi`, `codex`; any other name stops the install before it writes anything); only those found on `PATH` get it |

`LOCAL_AI_TARBALL_URL` replaces the download URL (for tests; `file://` works) and `LOCAL_AI_GO_BASE` the Go download base (default `https://dl.google.com/go`).

**What it installs.** The client only: `wt`, `wt-session`, the `*-wt` shims and the `wt-repo-cleanup` skill for each of claude, pi and codex found on `PATH`. It does not install `wt-model`, LiteLLM, any backend, llmbench, modeltiers or any other skill. The model host is set up as before: [14-litellm-install-and-configuration](14-litellm-install-and-configuration.md) and `wt-model setup` (this guide's Steps). The same install from a checkout is `make install-client [PREFIX=DIR] [AGENTS="A B"]`; `make install-skills` is the skill half.

**Updating the client.** A client installed with `make install-client` or `install.sh` updates by re-running `install.sh`; only a machine installed with `make install` / `make install-all` updates from its checkout (only those builds record the checkout). `wt update --check` says whether the ref this client was installed from has a newer commit (`Update available: installed <sha> → <sha>`; it exits 0 either way), and `wt update` downloads that ref's `install.sh`, shows its URL and size, asks, and runs it (`--yes` skips the question, `--ref REF` picks another ref; with no terminal and no `--yes` it exits 3 and downloads nothing). `LOCAL_AI_INSTALL_URL` replaces the installer URL and `LOCAL_AI_HEAD_URL` the head lookup. The update installs into the directory `wt` runs from (an explicit `LOCAL_AI_PREFIX` wins), so a client installed with `--prefix` is updated in place; a non-default `--src` or `--agents` must be given again through `LOCAL_AI_SRC` and `LOCAL_AI_AGENTS`. `LOCAL_AI_INSTALL_URL` is a trust boundary (the script at that URL is run with bash; point it only at a source you trust), and an inherited `LOCAL_AI_TARBALL_URL` is passed through to `install.sh`, so the source built may not come from the ref named in the question. Reference: `wt/docs/wt-update.md`.

**Re-running upgrades in place.** Run the same command again: it replaces the source tree and rebuilds. `HEAD` follows the default branch, so for an unattended or repeatable install pin `LOCAL_AI_REF` (or `--ref`) to a commit.

**Where the source goes.** The source directory is hidden state, default `~/.local/share/local-ai-setup`, marked by a `.local-ai-install` file the installer writes. It is replaced on each run, so keep nothing in it. The installer refuses a `--src` that is a git checkout (it holds a `.git`) or any non-empty directory it did not create (no marker), and it refuses `/`, your home directory and the prefix; choose another `--src`.

**Go.** The build needs the Go version `wt/go.mod` names. A `go` on `PATH` that is new enough is used. Otherwise the official toolchain is downloaded from `LOCAL_AI_GO_BASE`, checked against its published sha256 and kept in `<src>-toolchain`, and used for that run only; a checksum mismatch stops the install and installs nothing. A kept toolchain at least as new as required is reused on later runs without a download, and the installer refuses to replace a `<src>-toolchain` it did not create. It also needs `curl`, `tar` and `make` and names any that are missing; the Go download is checked with `sha256sum` or `shasum`, so one of them is a prerequisite then. On macOS it also needs the Command Line Tools (`xcode-select --install`), without which `make` is only a stub.

**PATH.** The installer never edits a shell profile, never uses `sudo` and touches only the prefix, the source directory, the agents' skill directories, `<src>-cache` (Go's module and build caches for the client build; safe to delete, and the installer never removes it) and (when it downloads Go) `<src>-toolchain`. The build's module cache is made writable (`-modcacherw`), so a plain `rm -rf` removes it. Go may still write its own telemetry counters under your user config directory; that is Go's doing, not the installer's. The prefix must be on your `PATH`; when it is not, the installer prints a warning with the `export PATH=...` line to add. Exit 0 means installed; a failure prints `install.sh: ...` on stderr and exits 1.

**Then point the session at the model server.** Run `wt config` and choose the Mode tab's `remote`, then import the server's token into `~/.config/agent-wt/remote-model-server.token`: run `wt-model token copy-to` on the host (use case 2 below) or copy the token file, mode 0600 (step 1 and use case 3 below).

Platform status: macOS arm64 run on 2026-12-02 (scratch `HOME`; once with a `go` on `PATH` that was new enough and once with no `go` on `PATH`, so the installer downloaded Go; each was re-run in place); the default `HEAD` download from codeload was also run there on 2026-12-02, with no `go` on `PATH`; Linux cross-compiled for arm64 and amd64, not run.

## TL;DR — both on one machine

```bash
# one shared token file, mode 0600:
umask 077; head -c 32 /dev/urandom | base64 > ~/.config/wt-model/server.token

# the model server (a foreground process; ctrl+c stops it):
wt-model serve --listen 127.0.0.1:8787 --token-file ~/.config/wt-model/server.token

# name it for every session on this machine — ~/.config/agent-wt/config.toml:
#   [model-server]
#   mode = "local"
#   url = "http://127.0.0.1:8787"
#   token_file = "~/.config/wt-model/server.token"

wt model list --server      # the catalog this session's pickers will show
```

## Steps

`wt-model setup` and the `wt config` Mode tab do most of this for you: on the serving machine, `wt-model setup`'s `local` makes the token file `~/.config/wt-model/server.token`, installs a `wt-model` LaunchAgent and writes the `[model-server]` table below; on a session machine, the Mode tab's `remote` writes the table and keeps the token in `~/.config/agent-wt/remote-model-server.token` (its `local` stores the default url and token file and points at `wt-model setup`). The commands here are the same steps by hand. A session with no mode chosen refuses a launch that needs a model (on a terminal it opens the Mode tab first).

### 1. Make one token file

The same command in every layout (a fresh 32-byte token, nobody else can read the file):

```bash
mkdir -p ~/.config/wt-model; umask 077; head -c 32 /dev/urandom | base64 > ~/.config/wt-model/server.token
```

`wt-model serve` takes the server's file as `--token-file PATH`; on the same machine a session names that file as `token_file` under `[model-server]` (or `WT_MODEL_TOKEN_FILE`). On a machine that only runs sessions (use cases 2 and 3), put a copy of the server's token at `~/.config/agent-wt/remote-model-server.token` and name that file as the session's `token_file`. A file a group or other can read is refused by both sides (`chmod 600 PATH` is the fix). To rotate on the serving machine: run `wt-model token rotate --dry-run`, then `wt-model token rotate`. It writes a new generated token to the server's file (the command above, in effect; the by-hand recipe stays the fallback), restarts the server onto it, checks that the new server accepts it, prints the new fingerprint (never the token), and names the files that still hold the old token. It exits 0 when the new server answers, 1 when it refused or the write failed before any restart (after a failed write `wt-model token status` shows which token is on disk), 2 when a change was issued but the new server did not answer in time (the stale-copy report still prints; run `wt-model restart`, then `wt-model token status`), 3 when approval is missing (pass `--yes`). `wt-model token status` shows whether the running server holds the file's token. Then give every session machine the new token (copy it to `~/.config/agent-wt/remote-model-server.token` on the client, mode 0600, or send it with `wt-model token copy-to HOST`, which runs `wt token import` there) and relaunch running agent sessions, which hold the old one. [wt-model token](../../wt/docs/wt-model.md#wt-model-token) has the details.

### 2. Use case 1 — both on one machine

```bash
wt-model serve --listen 127.0.0.1:8787 --token-file ~/.config/wt-model/server.token
```

```toml
# ~/.config/agent-wt/config.toml (same machine)
[model-server]
mode = "local"
url = "http://127.0.0.1:8787"
token_file = "~/.config/wt-model/server.token"
```

Loopback needs the token all the same — the server never opens without one. Everything a session does (pickers, `-M`, start/stop jobs, `wt smoke`, `wt usage`) is a call to that one address.

### 3. Use case 2 — a VM sandbox and its host, one open connection

The agent runs in the VM; the models run on the host. The VM needs exactly one open connection — to the server's listen address — for both control and inference traffic.

```bash
# on the host: make the token, then listen on an address the VM can reach
# (the host's VM-facing interface if you can avoid 0.0.0.0):
umask 077; head -c 32 /dev/urandom | base64 > ~/.config/wt-model/server.token
wt-model serve --listen 0.0.0.0:8787 --token-file ~/.config/wt-model/server.token

# send the VM the same token (it needs `wt` on the non-login PATH an ssh
# command gets, or --remote-wt PATH; a VM reached through its own ssh config,
# key and known-hosts file rather than ~/.ssh/config: add --ssh-config FILE):
wt-model token copy-to --url http://<host>:8787 <vm>
```

```toml
# ~/.config/agent-wt/config.toml (in the VM; the host's address as the VM sees it)
[model-server]
mode = "remote"
url = "http://<host>:8787"
token_file = "~/.config/agent-wt/remote-model-server.token"
```

The host keeps its own `[model-server]` (use case 1) or none: a host command (`wt-model model add`, `wt-model cloud-sync`, `wt-model litellm …`) needs no server.

To run that server as the LaunchAgent instead of by hand, `wt-model setup --listen 0.0.0.0:8787 --allow-non-loopback` writes it with `0.0.0.0` (the plan warns first that the port is then reachable on every interface, the token the only authenticator, and that a firewall must restrict it), while the host's own `[model-server]` url stays `http://127.0.0.1:8787` ([`wt-model setup`](../../wt/docs/wt-model-server.md#wt-model-setup)).

The same one connection serves other gateway clients too — `ocr` (Open Code Review) run inside the VM reviews through this server with its own config, no `[model-server]` table: [docs/tools/ocr.md](../tools/ocr.md).

### 4. Use case 3 — two machines

The same two halves as use case 2 over a LAN: `wt-model serve` on the machine that owns the models, listening on its LAN address; the session machine gets the token file and a `[model-server]` naming that address.

```bash
# on the model machine:
wt-model serve --listen <lan-address>:8787 --token-file ~/.config/wt-model/server.token
```

```toml
# ~/.config/agent-wt/config.toml (on the session machine)
[model-server]
mode = "remote"
url = "http://<lan-address>:8787"
token_file = "~/.config/agent-wt/remote-model-server.token"
```

Several session machines (and several `wt` runs on each) can use one server at once; each run registers its own client session, and the server stops a local model no client session uses after its idle grace.

**Over native TLS.** To encrypt the hop, or to use a Claude subscription model from the session machine, give the server a certificate for its LAN IP address ([the recipe](../../wt/docs/wt-model-server.md#making-a-certificate)), name it under `[gateway]` on the model machine, restart serve, and point the session at `https://`:

```toml
# ~/.config/wt-model/config.toml (on the model machine; hand-edited)
[gateway]
tls_cert = "~/.config/wt-model/tls/server.crt"
tls_key  = "~/.config/wt-model/tls/server.key"
```

```toml
# ~/.config/agent-wt/config.toml (on the session machine)
[model-server]
mode = "remote"
url = "https://<lan-address>:8787"
token_file = "~/.config/agent-wt/remote-model-server.token"
ca_file = "~/.config/agent-wt/model-server.crt"   # a copy of the server's certificate (never its key)
```

A tunnel that arrives on the model machine's loopback works too. With `ssh -L` (run on the session machine) the session's url is `http://127.0.0.1:<local port>`; `tailscale serve` runs on the model machine and serves the tailnet name, so the session's url is `https://<tailnet-name>` (the machine's tailnet DNS name). Whether the subscription header mode passes through either is derived from the peer rule and unverified until the phase 3 live check (#597).

**A Claude subscription model from the session machine** (#597) needs that encrypted path: a remote server over plain `http://` is refused before the login is sent. The host turns the mode on (`[gateway] subscription_passthrough = true`, then restart serve) and the session machine opts in (`[model-server] subscription = true`); [wt-model-server.md](../../wt/docs/wt-model-server.md#subscription-passthrough) and [wt-session.md](../../wt/docs/wt-session.md#claude-subscription-header-mode) have the steps and the checks.

- **Your own login only.** The subscription is the user's own claude.ai login. Do not share it or pool it: a model server used by other people with their logins would be intermediating their credentials, which Anthropic's terms forbid, and wt cannot tell whose login a request carries.
- **Usage credits.** Depending on the plan and seat tier, a Fable row and other large models may need usage credits or count against the plan's limits (Claude Code's `/model` can show "Requires usage credits"). Check the plan before pointing a slot at one.

### 5. The documented v1 limits

- **Plain HTTP by default; TLS is opt-in.** The server speaks TLS itself when `[gateway] tls_cert` and `tls_key` (hand-edited, in `~/.config/wt-model/config.toml`) name a certificate and its key; a session machine trusts a private certificate with `ca_file` under `[model-server]` (or `WT_MODEL_CA_FILE`). Remote sessions use native TLS (a certificate for the host's LAN IP) or a tunnel; without either keep the server on a network you trust. Binding to a non-loopback address is your explicit act. Making the certificate and renewing it: [Making a certificate](../../wt/docs/wt-model-server.md#making-a-certificate), [Renewal and rotation](../../wt/docs/wt-model-server.md#renewal-and-rotation). An expired certificate does not stop the server: at its next start it serves plain HTTP with one warning, `https://` sessions fail and remote subscription requests are refused until the certificate is renewed and serve restarted. TLS encrypts the hop; it does not identify the client.
- **No token scopes.** One shared token, one trust level: anyone holding it can read the catalog, load and stop local models, spend on routed cloud models and register client sessions. It grants no admin capability (the registry, prices and cloud-sync stay on the host's CLI), but it is not a gateway-only credential.
- **The agent holds the token, so it can call the control API too.** The token travels to each session machine and into the launched agent's environment (it authenticates to the gateway); nothing stops that holder from calling `/control/v1/`. The token is the whole boundary — keep the file 0600 and rotate it when a machine that held it goes away.

## Verification

```bash
wt-model --version                       # wt-model <version>
wt-model token status                   # the token file, its fingerprint, and whether the running server holds it
wt model list --server                   # from a session machine: the server's catalog
```

A session with no `[model-server]` that asks for a model (`-M`, `-T`, `-F`, `wt start`, …) refuses before anything starts, naming `wt config` and `WT_MODEL_MODE` (a local or remote mode missing a setting names the missing setting) ([wt-session.md](../../wt/docs/wt-session.md) quotes the refusal). A server whose schema differs from this wt's is refused: restart wt-model after updating wt.

## Gotchas

- **A session never starts a server and never guesses an address.** Each layout above runs `wt-model serve` yourself (or, on the same machine, `local` mode in `wt-model setup` sets up a LaunchAgent that does); with none configured, a `wt` that needs a model (`-M`, `-T`, `-F`, `wt start`, `wt smoke`, …) refuses (exit 1) instead of falling back to a local server. A plain `wt -A <agent>` launches the agent natively, with its own configuration and one `wt:` line saying so, only in native mode (`mode = "native"` under `[model-server]`, or `WT_MODEL_MODE=native`), never with no mode chosen and never when a server is half-configured (`wt/docs/wt-session.md`, "Native launch").
- **`wt-model serve` is a foreground process.** Start it in a terminal, under `nohup`, or from your own LaunchAgent — running it at boot is an optional recipe, not something wt builds.
- **Host commands run on the host.** `wt-model model add|edit|rm|init`, `wt-model cloud-sync` and `wt-model litellm …` read and write `registry.toml` and `config.yaml` on the machine they run on, never the server's ([08-maintenance-and-troubleshooting](08-maintenance-and-troubleshooting.md) §6).

## Going deeper

- The server itself — flags, endpoints, client sessions, auto-stop, errors: [wt-model-server.md](../../wt/docs/wt-model-server.md)
- The session side — what needs a model server, the refusals, exit codes: [wt-session.md](../../wt/docs/wt-session.md)
- Launching agents and models once it is up: [06-wt-agents-and-models](06-wt-agents-and-models.md); the proxy and its routes: [04-litellm-config](04-litellm-config.md)
- Which tool owns which file: [00-config-map](00-config-map.md)
