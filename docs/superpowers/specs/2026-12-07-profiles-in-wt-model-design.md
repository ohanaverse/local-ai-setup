# Profiles live in wt-model, sessions pull them (design)

Status: draft for approval, 2026-12-07.

## Intent

`wt profile list` reports two kinds of profile: **automatic profiles**
(`~/.config/agent-wt/profiles.toml`, applied to a launch that matches an
agent x location, e.g. pi with a local model) and **slot profiles**
(`~/.config/agent-wt/slot-profiles.toml`, the `profile/<name>` rows in the
Claude model picker). Both are files on each session machine, so two machines
drift.

The goal is **the same profiles on every machine**: the wt-model host holds the one copy, `wt-model model`
edits it, and a session fetches it when it launches.

## Goals

- One copy, in the wt-model home (`~/.config/wt-model/`): `profiles.toml` and `slot-profiles.toml`.
- A session with a model server configured reads profiles only from the
  server, so slot profiles appear in the picker and automatic profiles apply
  as they do today.
- `wt-model model` gets a Profiles tab and a Slot profiles tab (new tabs after Aliases).
- A launch never blocks on the server: unreachable server means the last
  fetched copy, marked stale; no copy means unprofiled with a warning (the
  behavior a broken file has today).

## Non-goals

- A remote write API. Edits happen on the host (TUI or `wt-model` commands).
- A per-machine overlay file (approach B, rejected: it brings drift back).
- Changing what a profile means, its mechanisms, or slot-profile launch.
- Native mode (no model server): local files keep working exactly as now.
- Routing on a profile or score; nothing here changes `config.yaml`.

## Anti-goals

- Two live sources for one session (a server copy silently merged with a local file).
- A launch that fails or hangs because the server is down.
- Profile bodies from the server reaching a terminal or process unsanitized.

## Approaches considered

- **A. Server owns, sessions pull (chosen).** One copy, enforced.
- B. A plus a local overlay. Handles machine-specific wrappers, but local
  files reintroduce drift; a missing wrapper binary already degrades to an
  unprofiled launch with a warning.
- C. Files stay on sessions with `wt profile sync`. Smallest, but nothing
  enforces agreement and the tabs would only view.

## Design

### Storage (host)

`profiles.toml` and `slot-profiles.toml` in `config.ModelHome()`, each with a
`<file>.lock` beside it (`identity.toml` precedent) and backups through
`config.BackupHomeFile` (`backups/<name>.bak-<stamp>`). Reads take
`WithFileLockShared`; writes take `WithFileLock` and `WriteFileAtomic`.
No new `config.toml` key is needed; tests redirect through `XDG_CONFIG_HOME`.

### Endpoint

`GET /control/v1/profiles`, next to `candidates` in `modelserver/server.go`
(token auth and error shape come with `ctl`). The body is one document:
`{"profiles_version": 1, "automatic": {"text": "..."}, "slots": {"text": "..."}, "problems": [...]}`.

- Each file travels as its **raw TOML text**, byte-exact (not validated rows, not a decoded map). The session
  parses it with the parsers it has today (`ParseSlots` takes bytes), so unknown-key notes and per-row
  errors are unchanged and old/new skew cannot change a parse. `problems` holds the host's own read or
  parse errors for each file; the session prints them as warnings, like a broken local file. Validation stays on the session:
  `profiles.ValidateSlots` is pure over `agents.SlotDrivers()`, and registry-model checks run
  where catalog rows are built, so the checks keep seeing the session's agents.
- Its own `profiles_version`, not a `SchemaVersion` bump (the usage-report
  precedent), so an old and a new pair keep working. An older server answers
  404 `not_found`; the client treats that as "no server profiles".
- A new `Profiles func()` in `modelserver.Deps` (keep-last-good on read errors, like `Config`); a `Profiles` method in `modelclient` that sanitizes every string
  (`clean*`; the reflect-walker test in `client_test.go` must pass).
- Fixture `docs/contracts/model-api.sample.json` gets a `profiles` key,
  `TestCatalogDecodesTheFixture` an assertion, `docs/wt-model-server.md` a row.
  One change, per `cmd/wt-model/CLAUDE.md`.

### Session side

- One seam replaces the two loads in `newApp` and the `loadProfileStore` /
  `loadSlotStore` seams. `newApp` has no server session, so the fetch is lazy: `a.profileState()`
  and a new `a.slotState()` fetch once per command, then fill `a.profiles`,
  `a.slotChecks`, `a.slotUnknown`, `a.slotLoadErr` as today.
  `ParseSlots` already takes bytes. Consumers (picker, `wt profile list|show`,
  `wt smoke`, `launch.go`, `subscription_guard.go`) are unchanged.
- Mode: with a model server configured and answering, the server copy is used and the local
  files are **not read** (a session on the host itself also goes through its own serve; stopped serve means the cache); `wt profile list` says so once. Native mode: local
  files, as now. Missing-file semantics are kept: no automatic profiles means
  `enabled = true`; no slot profiles means no rows.
- Fetch: always tried first, one request per command, 2s timeout, no TTL.
- Cache: the last good document is written under `~/.config/agent-wt/`
  (`profiles-cache.json`, atomic), keyed by the server URL; a copy for another URL is ignored. Fallback applies on `serverGone()`'s
  conditions (unreachable, lost server, unauthorized, skew, not a model
  server). A 404 (a server older than this feature) is different: the session reads its local files once per
  command, with a one-line note that the server cannot serve profiles. That is the only case where a
  server-mode session reads them. A stale copy is labelled in `wt profile list` and in a one-line launch note.
  No cache and no server: unprofiled launch plus a warning.
- Commands: `wt profile slots add|set|rm|repoint` become pointers to `wt-model` (exit 1, `moved.go`
  pattern, `TestMovedCommandsPointAtWtModel`). `wt profile on|off`: moves too, since `enabled`
  is part of the one copy; `WT_PROFILES=off` on a session switches automatic profiles off for that run (like `WT_MODEL_MODE`), for debugging one machine. `list|show|status|slots usage|candidates` stay and read the served copy.
  `profile slots usage` still reads the local launch log.
- Error texts that name `profiles.toml` (`slot_launch.go`, `profile.go`, `smoke.go`) now name the source.

### Host side

- `wt-model profile ...` commands: `slots add|set|rm|repoint` and automatic `list|on|off`, built on `slotedit` with
  the path moved to the model home. `slotedit.Apply` gains a re-read and mtime check inside the lock (refuse if the file changed since the form loaded; no automatic retry).
  Model-id checks use the host registry directly (today they ask the server).
- Automatic profiles need a comment-preserving editor: `profiles.Save` re-encodes the file and drops
  comments, with no lock or backup. Add `slotedit`-style add/set/rm for `[[profiles]]` (new work), used by the tab and CLI.
- Tabs in `internal/modeleditor`: `TabProfiles`, `TabSlotProfiles` after Aliases, copying the
  Aliases tab's phase/busy/Cmd/msg pattern, `editorkit` widgets, lazy load on first visit, and held quit
  during a write. A write is not a registry change, so no LiteLLM sync. `depcheck` must classify any new
  package and allow `modeleditor`'s imports of `profiles` and `slotedit`.
- Backup rotation: keep the newest N (default 20) in the model home; the host copy otherwise piles `.bak-*`.

### Migration

Hard cut with a one-shot import: `wt-model profile import [--from DIR]` copies the session-side
`agent-wt/profiles.toml` and `slot-profiles.toml` into the model home (refuses when the target file already exists, `--force` overwrites after a backup; it never merges: with two machines whose files differ you choose the `--from` copy; it checks the TOML parses, nothing more; dry run first, exit 3 for approval missing as elsewhere). On a session, when a server is
configured and local files exist, one note says they are ignored and names the command. Files are
never deleted. On the host machine itself (session and server together), the same import applies.

### Docs and tests

Update `docs/guides/00-config-map.md` (rows 32-33, 188-194, 274-303, 353), root `CLAUDE.md` (the `wt profile slots` line and the `wt/` entry),
`wt/docs/wt-agents/{profiles,slot-profiles}.md`, `docs/guides/06` §9-10 and `08` §8, `wt/internal/profiles/CLAUDE.md`, `wt/CLAUDE.md`,
`wt/docs/wt-model-server.md` and `wt/docs/wt-model.md`, and the `wt-manage-slot-profiles` skill (it drives `wt profile slots`; it
must follow the pointers). Tests: contract fixture, client sanitization, handler (missing, malformed, concurrent write), cache
fallback and stale label, pointer commands, tab flows with fake deps, `TestSlotFlowParity` unchanged, import dry run.

## Constraints

- `wt/internal/profiles` and `internal/catalog` do not import `internal/agents` (#418); keep validation on the session.
- No schema bump; old servers must degrade to "no server profiles" plus local fallback only in native mode.
- Docs never embed live state (guides rule); `make pre-pr` is the gate; work lands in worktrees.

## Left to the builder

PR slicing (suggested: endpoint + client + cache; host commands + import; tabs; session cutover + pointers + docs), the
automatic-profile editor's internals, backup-rotation count, tab key bindings and form fields (copy the Aliases tab), exact note wording.

## Trust

The token holder can now change what every session launches (env, args, a pi wrapper command). Accepted by the user (2026-12-07), no
allow-list, for this single-user setup: profile text is applied byte-exact; `clean*` covers only strings shown in
notes and rows, never launch values. Profiles that name a missing binary degrade to an unprofiled launch with a warning.

## Calls I made (not agreed in conversation)

1. Edits are host-only; no remote write API.
2. `wt profile on|off` moves to the host with the rest.
3. Server mode ignores local files (no merge); a stale cache is the only fallback.
4. Raw content on the wire, validated on the session.
5. Separate `profiles_version` rather than a schema bump.
6. Hard cut with an explicit import command, never auto-copy or delete.
7. Wire format is raw TOML text; fetch always tried first, 2s, cache keyed by URL.
8. A 404 from an old server reads the local files once, with a note.
9. `WT_PROFILES=off` is the per-machine switch; import refuses an existing target.
