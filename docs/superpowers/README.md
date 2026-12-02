# docs/superpowers

Dated design specs (`specs/`) and implementation plans (`plans/`) written while building this repo. They are point-in-time records: `bin/check-links` skips this tree, and a spec describes the design as decided, not necessarily as shipped. The current behavior is in `docs/guides/`, the package `CLAUDE.md` files and `wt/docs/`.

## Pruning rule

Pruned on 2026-12-02 (the tree before the prune is commit `58c6abaa`). What was removed:

- `modelman/` (the tool was deleted 2026-10-09) and `wt/docs/superpowers/` (the pre-Go-era specs and plans, whose config storage and shell wrapper no longer exist).
- Every executed plan in `plans/` that no live doc, code comment or test cites. A plan dated 2026-11-29 or later stays, since it may belong to in-flight work.
- Specs for retired features: modelman-era TUI and exposure designs, rotation, `wt stats`, llama.cpp, the graphify skill.

A file that live docs, code or tests still cite stays, wherever it sits. Prune again the same way: run a name search for each candidate across the repo outside this tree, fix or drop each hit, then `git rm`.

Recover any removed file from history, for example `git show 58c6abaa:docs/superpowers/plans/<file>` or `git log --diff-filter=D --name-only -- docs/superpowers wt/docs/superpowers`.

`claude-session-skills/` and the two `*-spike/` directories under `specs/` are evidence snapshots, not plans, and were left alone.
