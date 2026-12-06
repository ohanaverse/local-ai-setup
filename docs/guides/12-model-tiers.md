# Model tiers — `modeltiers`

> Use this to: see which of your models suit which kind of work. `modeltiers`
> reads the wt inventory, joins every row to the identity catalog and scores
> it against four public sources, giving every model an advisory capability
> tier with the evidence behind it, and writes `~/.config/local-ai/scores.toml`,
> which wt's model picker shows as a TIER column. Nothing routes on a tier yet.
>
> Verified against: modeltiers 0.1.0 on 2026-10-12 (one live run against all four sources).

Design rationale: `docs/superpowers/specs/2026-10-12-model-tiers-design.md`.

## Prerequisites

- `wt-model` on PATH (`make install` in `wt/` installs it beside `wt`). `modeltiers` runs two wt commands, `wt-model model list --json` (the inventory) and `wt-model identity list --json` (the identity catalog), which only read; `--inventory FILE` and `--catalog FILE` take saved output of each instead.
- `uv`, and the package installed: `make install` from the repo root, or `make -C modeltiers install`.
- Network access to `models.dev`, `openrouter.ai`, `datasets-server.huggingface.co` and `epoch.ai`. No API key is needed.
- For the evidence commands in steps 4 and 5: `curl`, `jq`, `shasum`, `unzip` and `python3`.

## TL;DR

```bash
# from: ~/github/ohanaverse/local-ai-setup
uv run --directory modeltiers modeltiers run --dry-run   # fetch, resolve, assign, report; no scores.toml written
uv run --directory modeltiers modeltiers run             # the same, then write scores.toml
uv run --directory modeltiers modeltiers show            # the tier table, from the file
uv run --directory modeltiers modeltiers show --html "$HOME/tiers.html"   # the same, with scores, to sort in a browser
uv run --directory modeltiers modeltiers explain <provider_id/model_name>
```

`modeltiers` never writes `registry.toml`, `config.yaml` or any wt state. It
writes `scores.toml` and its own snapshot cache, and nothing else
([00-config-map](00-config-map.md)).

## What a tier means

A tier is a capability band, set from public benchmark scores. It is a label
to read. No launch or route looks at it.

| Code | Tier | Intended work |
|---|---|---|
| `M` | `marathon` | Long autonomous sessions |
| `D` | `deep` | Planning, architecture, hard debugging |
| `S` | `standard` | Everyday coding |
| `Q` | `quick` | Lookups, renames, background jobs |
| `-` | `unrated` | No tier; the entry says why |

- **Three signals vote.** The Artificial Analysis intelligence index (through OpenRouter), Arena's agent score and Epoch AI's capabilities index each vote a tier from a score floor, or abstain when they have no record of the model. The tier is the lower median of the votes: with two votes, the lower one.
- **`marathon` has one route.** A model whose votes give `deep` becomes `marathon` when the lower bound of its Arena interval clears the marathon floor.
- **Two gates can only lower a tier.** A model with no tool calling is `unrated`. A model whose context is under its tier's minimum drops to the highest tier it meets.
- **Confidence** says how far the votes agree: `high` (two or more, all equal), `medium` (one tier apart), `low` (one vote, or two or more tiers apart), `none` (no votes).
- **A local build inherits.** Every public score describes a hosted serving of a model. A local row carries its identity's tier, marked `basis = "inherited"` in the entry's `details`: the quantized build on your machine was never measured.
- **`unrated` always has a reason:** `no_votes` (no source scores it), `below_floor` (the votes are under the quick floor), `gate_tool_call`, or `gate_context`.
- **Candidates** are models a source scores that are not in your inventory. They are tiered the same way, which makes the candidate list the shortlist of models worth adding.

The floors, the context minimums and the pinned sentinel models are data, in
`modeltiers/src/modeltiers/data/contracts.toml`. Read the values there; this
guide does not repeat them.

## Steps

### 1. Run it

```bash
uv run --directory modeltiers modeltiers run --dry-run
```

`--dry-run` does everything except write `scores.toml`, and returns the exit
code the real run would return. The one exception is a redirected registry
(see Gotchas): the real run is refused with exit 1, and the dry run reports
and warns. It still saves each download as a snapshot under
`~/.cache/local-ai/modeltiers/`. When the report is what you expect, run it
again without the flag.

The report, in order: the inventory line; the `catalog:` line (which catalog
version the join used); one line per source; the identity section — how every
inventory row joined the catalog, then the `unmatched:` list; the
`unresolved:` benchmark records; the sentinel check; one `alignment:` line per
signal fitted for the aligned score (step 2); what changed since the last file
(or the whole table when there is no file yet); the attribution lines; `wrote
<path>` or `dry run: <path> not written`. Warnings go to stderr as they are
found — among them provider probe problems, catalog notes, a catalog key this
run's models.dev data lacks, identities whose rows disagree (step 3) and the
alignment warnings (below).

Illustrative example from the test fixtures (`modeltiers/tests/fixtures/`,
with the sample inventory `docs/contracts/model-list.sample.json`), not from
any machine: the first lines of the report, exactly as the tool
prints them for those files. Your models, counts and scores will differ.

```text
inventory: 8 models (1 native rows dropped), registry /home/owner/.config/local-ai/registry.toml
catalog: fixture-1, 6 identities (5 with a models.dev key)
modelsdev: ok, 12 records, fetched 2026-10-12T15:58:00Z
openrouter: ok, 6 records, fetched 2026-10-12T15:58:00Z
arena: ok, 6 records, fetched 2026-10-12T15:58:00Z
epoch: ok, 6 records, fetched 2026-10-12T15:58:00Z
identity: 8 rows: 6 with a models.dev key, 1 without a key, 1 unmatched
  ollama/glm-5.3:cloud            glm-5.3 -> zhipuai/glm-5.3
  ollama/deepseek-v4-pro:cloud    deepseek-v4-pro-0813 -> deepseek/deepseek-v4-pro-0813
  openrouter/z-ai/glm-5.3         glm-5.3 -> zhipuai/glm-5.3
  ollama/qwen3.8:27b-mlx          qwen3.8-27b -> alibaba/qwen3.8-27b [inherited]
  ollama/medgemma:27b             medgemma-27b -> google/medgemma-27b [inherited]
  ollama/minimax-m3:cloud         minimax-m3 -> minimax/MiniMax-M3
  ollama/nomic-embed-text:latest  nomic-embed-text  (no models.dev key)
  ollama/gemma4:31b-mlx           unmatched
unmatched: 1 (each needs an identity: wt-model identity add, or wt-model identity suggest)
  ollama/gemma4:31b-mlx
unresolved: 1 at or above a standard floor (each needs an [[alias]] or an [[ignore]] in aliases.toml, or is left open until evidence identifies it)
  arena  Qwen3.8 Max  0.0235
  openrouter: 1 of 6 records unresolved, 0 ignored, 4 keys resolved
  arena: 1 of 6 records unresolved, 0 ignored, 5 keys resolved
  epoch: 0 of 6 records unresolved, 1 ignored, 5 keys resolved
sentinels: 4 of 4 hold
```

After a `changes:` line the same fixture run prints the table, which is also
what `show` prints (illustrative example from the test fixtures):

```text
T  tier      conf    identity              models.dev key
S  standard  high    glm-5.3               zhipuai/glm-5.3
S  standard  high    deepseek-v4-pro-0813  deepseek/deepseek-v4-pro-0813
S  standard  low     qwen3.8-27b           alibaba/qwen3.8-27b
-  unrated   none    medgemma-27b          google/medgemma-27b  (no_votes)
Q  quick     high    minimax-m3            minimax/MiniMax-M3
unmatched: 1 (rows with no catalog identity; wt-model identity suggest)
  ollama/gemma4:31b-mlx
candidates: 2 (list them with --candidates)
```

| Exit | Meaning | What to do |
|---|---|---|
| 0 | Written (or would be, under `--dry-run`) | Read the lists; see step 3 |
| 1 | Not written: an invalid `aliases.toml` or `contracts.toml`, wt missing or failing (the inventory or the catalog), a redirected registry (a run without `--dry-run`; see Gotchas), or a source with no usable data and no good snapshot | The last line on stderr, `ERROR: modeltiers run FAILED (exit 1): <reason>; scores.toml was not written.`, names the entry, the file or the source |
| 2 | Written, with a source that fell back to its last good snapshot | The source's line says `stale`. Run again later; the tiers from that source are as old as its `fetched` time |
| 3 | Not written: a sentinel model's votes or tier moved | Step 5 |

Three more flags:

- `--offline` fetches nothing and reads each source's newest good snapshot. Every source is then `stale` and the exit code is still 0.
- `--inventory FILE` reads saved `wt-model model list --json` output and does not run wt-model.
- `--catalog FILE` reads saved `wt-model identity list --json` output and does not run wt-model.

### 2. Read the result

```bash
uv run --directory modeltiers modeltiers show                             # inventory models
uv run --directory modeltiers modeltiers show --candidates                # and the candidates
uv run --directory modeltiers modeltiers show --wide --sort eci           # more columns, ordered by one of them
uv run --directory modeltiers modeltiers show --html "$HOME/tiers.html"   # the whole table as a page for a browser
uv run --directory modeltiers modeltiers explain <provider>/<model>       # the identity that row belongs to
uv run --directory modeltiers modeltiers explain <identity name or key>   # by identity name, or models.dev key in any case
```

Both read `scores.toml` and nothing else: no fetch, no wt. `show` starts with
the file's age and warns on stderr once it is more than 14 days old. Both end
with the attribution lines of the sources whose data they print.

`show` prints one line per identity. `explain` tries its argument as an exact
`provider_id/model_name` from an entry's `rows`, then an exact identity name,
then a models.dev key in any case (every identity with it, else the
candidate); an `[[unmatched]]` row answers that it has no catalog identity.

`show` has three ways to show more:

- **`--wide`** adds nine columns to the table: `open` (open weights: `T`,
  `F`, or `-` when the file has no models.dev row for the key), `context`, the
  scores `intel`, `arena`, `eci`, `coding` and `agentic`, then `aligned` and
  `src` (below). A `-` is a value the file does not have. The table is then
  wider than most terminal windows: widen yours, or use the page.
- **`--sort COLUMN`** orders the rows by `tier`, `model`, `context`,
  `intelligence_index`, `arena_agent`, `eci`, `coding_index`,
  `agentic_index` or `aligned`. `model` is alphabetical by identity name; every other column puts the
  highest value first and the rows with no value last. In the terminal your
  models and the candidates are sorted separately; the page sorts them
  together. Without it the order is `aligned`, highest first, so the best-scored
  models come first.
- **`--html FILE`** writes one page and prints only `wrote <path>`. The page
  lists your identities, the unmatched rows and every candidate together, with
  every `--wide` column, the canonical key and the reason an unrated row is
  unrated. Click a column heading to sort by it, and again to reverse; the
  filters narrow the rows by name, tier, and yours or candidates. `--sort`
  sets the order the page opens in (`aligned` without it). A row is tinted
  blue when its weights are open and orange when they are closed (a colour
  blind-safe pair; the left edge is solid for open and dashed for closed, so
  colour is never the only cue), and untinted when the file does not say; a
  legend sits beside the filters. A canonical key
  that has a model card is a link to it, tagged `hf` (the open weights'
  Hugging Face card), `docs` (the lab's own catalog of its models, for a
  closed model; a directory, not the model's page) or `or` (OpenRouter's page
  for the model, when nothing official is known). A model with none has no
  link. `run` works the links out, following each lab's catalog address if
  the lab has moved it, so the page makes no requests of its own. The file holds everything it needs and
  requests nothing, so it opens straight from disk (`open "$HOME/tiers.html"`).
  It is a copy of `scores.toml` at that moment: write it again after a run.
  `FILE` cannot be `scores.toml` itself.

**One ranking: the aligned score.** The three scores that vote are on
different scales, and each source scores a different set of models, so
neither the raw scores nor a rank within one source compares two models that
different sources scored. `aligned` is the one column that does:

- Each run fits a straight line from Arena's score to the intelligence index,
  and another from Epoch's, over the models that have both. `run` prints each
  fit: `alignment: <signal> on N shared models, typical miss M points`.
- A model's aligned score is the plain average of its own intelligence index
  and of each of its other voting scores put through its line. It is in
  intelligence-index points. A line's answer is never lower than the lowest
  index any model has in that run, nor higher than the highest.
- `src` is how many scores it rests on, from 1 to 3. `explain` prints the
  parts: `arena_agent <score> as <index points>`.

Read it with these cautions:

- **It is an estimate.** Two models closer than the typical miss the run
  printed are not told apart by it. The page says the figure under its table.
- **One source is thin.** A score with `src` 1 that is not the model's own
  index is a single source's score put through a line.
- **It decides nothing.** No tier, gate or sentinel reads it, and the lines
  are fitted again on every run, so a score can move a little when nothing
  about the model changed.
- **A local build has its hosted model's score.** No source scores your
  quantized copy. Like its tier, its aligned score is the one the model's key
  has, and `explain` says `basis inherited`.
- **Both ends of the scale are flat.** The weakest models all come out near
  the lowest index of the run, and a model whose line would put it above the
  highest index comes out at that index, so the strongest can tie: the lines
  are not read past either end.

A signal is left out of every aligned score when the run cannot fit it, and
`run` says so on stderr: `warning: alignment: <signal> is in no aligned
score: <why>`. The reasons: fewer than 20 models have both it and the
intelligence index; those models do not vary in one of the two; no finite
line fits them; or the line does not slope up, which means the source ranks
the shared models against the index. None of these needs an action from you
and none changes a tier. Models with their own index keep it as their score;
a model that source alone scored has none until a later run fits it.

Illustrative example from the test fixtures: what `explain` prints for one
fixture identity, before its attribution lines.

```text
minimax-m3
  identity:    minimax/MiniMax-M3
  rows:        ollama/minimax-m3:cloud
  chosen:      ollama/minimax-m3:cloud
  tier:        quick (Q)
  confidence:  high, basis measured
  summary:     score 35 (2 sources) · high confidence
  votes:       arena_agent quick, eci quick
  scores:      arena_agent -0.0695, arena_agent_ci_lower -0.0786, eci 146.95
  aligned:     34.7 (arena_agent -0.0695 as 34.7; eci 146.95 as 34.8)
  efforts:     none
  tool_call:   true
  context:     512000
  open_weights: true
```

- `identity` is the models.dev key the catalog entry names (models.dev's spelling): an inventory row reaches its key through the identity catalog (step 4), not through `aliases.toml`, which now answers for the benchmark records and the candidates.
- `efforts` names the reasoning effort of the Arena row that was used. A tier describes the best-scoring effort row, which may not be what a default launch gives you.
- `coding_index` and `agentic_index` appear under `scores` as evidence. They do not vote, and they are not part of `aligned`.
- `aligned` is the aligned score and what it is the average of: the index as it is, and each other score with the index points its line gives.

To read the file directly, its format is
[`docs/contracts/scores.sample.toml`](../contracts/scores.sample.toml). A model
absent from the file, or listed under `[[unmatched]]`, is `unrated`.

#### See tiers in the wt picker

wt's model picker reads the same file each time it builds its table and shows
it in a TIER column after MODEL: the entry's own `display` cell (its tier
letter and rounded score, e.g. `S44`), shown as the file writes it and
right-aligned down the column. The
highlighted row's tier is spelt out on the line under the table, after the
price, when there is room. An illustrative picker, not a live one (and not
a sample the modeltiers tests pin):

```
    FAMILY   MODEL                     TIER  LOC    STATUS  RUNNING  COST
    glm-5.3  ollama/glm-5.3:cloud      S44   cloud  ok      -        ...
    qwen3.8  ollama/qwen3.8:27b-mlx    S34   local  ok      -        ...
    gpt-oss  ollama/gpt-oss:20b-cloud   12   cloud  ok      -        ...
    -        ollama/gemma4:31b-mlx     -     local  new     -        -

  cost 0.6/0.06/2.2   tier standard · score 44 (3 sources) · high confidence
```

- An `unrated` model that still has an aligned score shows the score alone,
  with the letter's place left blank (the `gpt-oss` row above): a low score is a reason
  to pass a model over too. The line under the table reads
  `unrated · score 12 …` for it.
- `-` means no score at all: the entry is `unrated` with no aligned score, the model's
  identity has no entry in the file (added since the last `modeltiers run`),
  or the file is missing or unusable — and then the reason is said out loud,
  not left to `-`: it ends the highlighted row's mode line as
  `scores: <reason>` when it fits, `wt-model model list` prints it on stderr,
  and `wt profile slots candidates` prints it as its first line.
- wt joins a model's row to an entry through the identity catalog: the row's
  `identity_name` (which `wt-model model list --json` gives modeltiers) against
  the entry's. A row the catalog does not list, or an identity the file has no
  entry for, reads `-`.
- A slot-profile row's TIER is `-`; the line under the table, which lists the
  profile's slots, puts each rated slot model's letter and score (`S44`)
  after its name.
- On a narrow terminal TIER is dropped after the usage columns and COST, and
  before LOC and FAMILY. When no model in the table has a tier or a score
  (no file yet), TIER is all dashes and is dropped first. The column is advisory: the score orders the
  picker's model rows (the full order is
  [06-wt-agents-and-models](06-wt-agents-and-models.md) §2), but no route
  depends on it.
- wt reads the file where the model server keeps it: `WT_SCORES_FILE` when
  that is set, else `[scoring] file` in the wt-model home's `config.toml`,
  else the same default path `modeltiers run` writes. `MODELTIERS_OUT` points
  modeltiers alone, so a scratch run (step 6) shows in wt's picker only when
  `WT_SCORES_FILE` names it too.

### 3. Decide what the report asks of you

| The report shows | It means | Do |
|---|---|---|
| `unmatched: N` with N above 0 | N inventory rows name no catalog identity, so they have no score | Step 4, once per row (`wt-model identity add`; `wt-model identity suggest` proposes one) |
| `unresolved: N at or above a standard floor` with N above 0 | N benchmark records that would vote `standard` or higher matched no key, so a model is missing a vote or a candidate is missing | Step 4, once per record |
| `warning: catalog key <key> (identity <name>) is not a models.dev key in this run's data; its entry is written without a score` | The catalog names a key this run's models.dev data lacks — a spelling models.dev does not use, or a key it dropped | Check the spelling with step 4 (d)'s `keys`; fix the catalog entry, or accept an unscored identity |
| `warning: identity <name>: rows disagree (<row> <tier>, ...); the lowest, <tier>, is written` | The identity's rows ended in different tiers — their hosts serve different contexts, so the gates differ | Read the rows' notes; the lowest tier is what the identity gets, so change nothing unless a row itself is wrong |
| `warning: alias for <key> names <source> id '<id>', which is not in this run's <source> data` | A model you aliased has left that leaderboard | Nothing, unless the id was only renamed: then add the new id to the same entry |
| `warning: provider <name> probe status is ...` | wt could not fully probe a provider, so its discovered models may be missing from this run | Fix the provider and run again, or accept the smaller inventory |
| A source line that says `stale` and exit 2 | That source's download or parse failed and its last good snapshot was used | Run again later. A file under the cache named `<stamp>.bad.<ext>` is the download that failed to parse |
| `sentinels: F of N FAILED` and exit 3 | A pinned model's score crossed a floor | Step 5 |

A run with `unmatched: 0`, `unresolved: 0`, no warnings, every sentinel
holding and exit 0 needs nothing from you. A row or a record that stays listed
because step 4 found no evidence for it is not a fault: it is `unrated`, or a
missing vote, and the list says so on every run until someone finds the
evidence.

### 4. Fix an identity or a source alias

Two hand-kept files answer "which model is this?". An **inventory row** is
answered by the identity catalog: your own overlay
`~/.config/wt-model/identity.toml`, written with `wt-model identity add`
(`wt-model identity list` shows the identities the catalog already has — most
models you run are one of them — and `wt-model identity suggest` proposes an
identity per unmatched row; the concept is [03-model-families](03-model-families.md)).
A **benchmark record** is answered by the committed
`modeltiers/src/modeltiers/data/aliases.toml`. The evidence rule below is the
same for both.

```toml
# In ~/.config/wt-model/identity.toml — what `wt-model identity add` writes
# (the file's own header says it may be edited by hand).
schema = 1

[[identity]]
identity_name = "<one name for the model>"
identity_family = "<family; --family's value, else the name>"
models_dev_key = "<vendor/model as models.dev spells it>"   # see the note below
checked_on = "<YYYY-MM-DD>"
evidence = "<the evidence, and the date you read it>"

[[identity.rows]]
provider_id = "<provider_id>"
model_name = "<model_name>"

# In modeltiers/src/modeltiers/data/aliases.toml — a source's own id that
# means this key (committed, so a change is a commit).
[[alias]]
canonical = "<vendor/model as models.dev spells canonical_model_id>"
note = "<the evidence, and the date you read it>"
openrouter = ["<OpenRouter id>"]
arena = ["<Arena name without its effort parenthesis>"]
epoch = ["<Epoch display name>"]
candidate = true   # only when no catalog identity carries this key

# A source record that has nothing to resolve to (a finding; see (f)).
[[ignore]]
source = "<openrouter | arena | epoch>"
id = "<the source's own id>"
reason = "<why>"
```

An `[[alias]]` needs `canonical` and at least one of the three source lists;
ids are exactly as the source spells them, except that an Arena name is
written without `(High)`, `(Max)` and the like. Two rules tie an alias to the
rest: a `canonical` that is not a models.dev key must list a source id, and
every `canonical` must be a key some catalog identity carries unless the entry
says `candidate = true` — `candidate` marks a key no identity claims, usually
one models.dev itself lacks, and the model then becomes a candidate with both
gates skipped. `wt-model identity add` records the row with the dated evidence
and backs your overlay up first.

`models_dev_key` in an identity entry is yours to write only when the shipped
catalog does not have that identity: it is the key modeltiers scores the
identity under, found with (d). Leave it out for a model models.dev does not
list — the row then stays unscored, which is what an `[[ignore]]` used to do
for a row — and never write one beside a shipped identity: the shipped entry's
key decides, and a differing line beside it is at most flagged as a note. What
does stop the next `identity add` from rewriting your overlay is a line the
parser cannot read — a key the file does not know (a typo), an unquoted date —
until you fix it by hand.

**The rule: a catalog identity or an alias needs evidence that identifies the
model, and its `evidence` (an identity) or `note` (an alias) says what the
evidence is and the date you read it.** Evidence that identifies
is an id that the model's publisher, its distributor or the benchmark source
itself gives, and that leads to exactly one key. These identify nothing,
alone or together, because a fine-tune, a sibling and a successor share them:

- a name that looks like the key (name matching is what `wt-model identity suggest` and the record resolver already do, and a hint can be wrong);
- a release date that equals the key's;
- an architecture, a layer count, a vocabulary size or a parameter count, from a registry config or a `config.json`.

When you find no identifying evidence, write nothing. The row stays under
`unmatched:` and the record under `unresolved:`, and the model is `unrated` or
short of a vote. That is the honest state. A guess is worse: it gives a model
another model's tier and nothing fails. Do not add an identity or an
`[[ignore]]` to empty a list either; each is also a claim (see (f)).

Set these up once per shell. They read the snapshots the last run saved:

```bash
CACHE="${MODELTIERS_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/local-ai/modeltiers}"
newest() { ls "$CACHE/$1"/*."$2" | grep -v '\.bad\.' | tail -1; }   # newest good snapshot: newest modelsdev json
ollama_manifest() { curl -fsS -H 'Accept: application/vnd.docker.distribution.manifest.v2+json' "https://registry.ollama.ai/v2/library/$1/manifests/$2"; }
ollama_digest() { ollama_manifest "$1" "$2" | shasum -a 256 | cut -c1-12 | grep -v '^e3b0c44298fc$'; }   # e3b0c44298fc is the digest of no bytes: a fetch that failed prints nothing
ollama_config() { curl -fsSL "https://registry.ollama.ai/v2/library/$1/blobs/$(ollama_manifest "$1" "$2" | jq -r .config.digest)"; }
# a Hugging Face repo's base_model and how the repo relates to it (the card's base_model_relation, else the relation in the tag Hugging Face derives)
hf_base() { curl -fsS "https://huggingface.co/api/models/$1" | jq -r '"\([.cardData.base_model // "(none)"] | flatten | join(" ")), relation \((.cardData.base_model_relation // ([.tags[]? | select(startswith("base_model:")) | split(":") | select(length == 3) | .[1]] | unique | join(" "))) | if . == "" then "(not stated)" else . end)"'; }
# every key whose id or display name matches a pattern
keys() { jq -r --arg re "$1" '[.[] | .models[]? | select(.canonical_model_id != null) | select((.canonical_model_id + " " + (.name // "")) | test($re; "i")) | .canonical_model_id] | unique | join(" ")' "$(newest modelsdev json)"; }
# the keys that models.dev rows with exactly this model id carry (a vendor prefix before the last "/" is not compared)
idkeys() { jq -r --arg id "$1" '[.[] | .models[]? | select((.id | ascii_downcase | split("/") | last) == ($id | ascii_downcase | split("/") | last)) | .canonical_model_id // "(no key)"] | group_by(.) | map("\(.[0]) x\(length)") | join(", ")' "$(newest modelsdev json)"; }
# the model ids Epoch ran under one display name, with the number of benchmark runs under each
epoch_ids() { unzip -p "$(newest epoch zip)" epoch_capabilities_index/processed_data_for_eci.csv | python3 -c 'import collections, csv, sys; runs = collections.Counter(row["model_version"] for row in csv.DictReader(sys.stdin) if row["Model"] == sys.argv[1]); print(", ".join(f"{version} x{count}" for version, count in sorted(runs.items())))' "$1"; }
```

Then pick the case. For an inventory row, (a) to (e) say which model it is:
the answer names the catalog identity the row belongs to — record the row
under it with `wt-model identity add <provider_id>/<model_name> --name
<identity_name> --evidence "<the evidence>, <the date>"` — and, when the
identity is new, the `models_dev_key` to write beside it (see the note
above). For a benchmark record the answer is the `canonical` of an
`[[alias]]`. `<name>` and `<tag>` are the two halves of an ollama
model name, `<name>:<tag>`.

**(a) An ollama cloud tag.** The registry says which model the tag serves:

```bash
ollama_config <name> <tag> | jq -r .remote_model
```

The answer is a size-specific or dated tag: the distributor's own statement
of the model. Find its key with (d).

**(b) An ollama local tag with a short name** (a tag that leaves out part of
the model's name). Two tags of one library with one digest are one build, so
the short tag is the fully spelled one:

```bash
ollama_digest <name> <tag>
ollama_digest <name> <the fully spelled tag you think it equals>
```

Equal digests: find the fully spelled tag's key with (d). A command that
prints no digest could not fetch its tag (curl says why) and compares with
nothing. Different digests, or no fully spelled tag: read the library's own page
(`https://ollama.com/library/<name>`) for a statement of which model each tag
is. A `model_family` or a parameter count in the registry config is not such
a statement.

**(c) A Hugging Face repo** (an mtplx or omlx row named `<owner>/<repo>`):

```bash
hf_base <owner>/<repo>
```

It prints two things: the card's `base_model`, which is the publisher saying
what the repo was made from, and the relation between the two, which is the
card's `base_model_relation` or, when the card gives none, the relation in the
`base_model:<relation>:<repo>` tag Hugging Face derives. The relation is
`quantized`, `finetune`, `merge` or `adapter`.

**Only a quantization inherits the base model's key.** A quantized copy is the
same model in another encoding, so `relation quantized` sends you to (d) with
the `base_model` it printed. A fine-tune, a merge and an adapter are other
models that share a base: they do not take its key, however close the name.
With `relation (not stated)` the repo inherits only when one of the
publisher's own files says in so many words that it is a conversion of the
base (a quantization recipe, a "converted from" line); with no such statement
it does not.

When it prints `(none)`, look for the same two statements in the publisher's
other files: list them and read any manifest or runtime file for the repo it
was built from and for how it was built, then ask that repo. Every link of
the chain has to be a quantization or a stated conversion.

```bash
curl -fsS "https://huggingface.co/api/models/<owner>/<repo>" | jq -r '.siblings[].rfilename'
curl -fsS "https://huggingface.co/<owner>/<repo>/raw/main/<a manifest or runtime json>" | jq .
hf_base <the repo that file names>
```

If nothing in the repo names where it came from, or a link of the chain is a
fine-tune, a merge or an adapter, the base model's key is not this model's:
leave the row unmatched, or go to (f). The repo's name, and a `config.json`
that matches another model's, do not count.

**(d) Find the key in models.dev.** Start from the id the evidence gave you,
not from a name:

```bash
idkeys '<the id: an upstream repo, a dated tag, a source's model id>'
keys '<regex for the model's name>'
```

`idkeys` prints the keys that rows with that model id carry. One key (beside
`(no key)`, the hosts that give none): that is the `canonical`. `keys` then
shows whether another key could be meant; if one could, say in the note why
it is a different product, or go to (f). `idkeys` printing nothing, or only
`(no key)`: use `keys`, and accept its answer only when it prints exactly one
key for the full designation the evidence gave (name and size).

**(e) A benchmark record** from the `unresolved:` list. Ask the source which
model id it ran:

```bash
# Epoch: the versioned model ids behind a display name, then the key each belongs to
epoch_ids '<display name>'
idkeys '<a model id it printed, without its _high / _low effort suffix>'
# Arena: name, organization, score, lower bound (Arena publishes no model id)
jq -r '.pages[] | fromjson | .rows[].row | select(.model_name | test("<name>"))
  | [.model_name, .organization, .score, .score_ci_lower] | @tsv' "$(newest arena json)"
# OpenRouter: id, the upstream repo it names, and the intelligence index
jq -r '.data[] | select(.id | test("<id>"))
  | [.id, (.hugging_face_id // ""), (.benchmarks.artificial_analysis.intelligence_index // "no score")] | @tsv' "$(newest openrouter json)"
```

Alias the record when every id the source ran belongs to one key, and say in
the note what the ids were. When the source ran the name under ids of two
keys, or under an id no models.dev row has, the record does not identify one
key: go to (f).

Arena publishes no model id, so the label is the only identifier it gives and
an Arena record has its own test. Alias it in one case: the label itself
carries a designation (a snapshot date or a version) that exactly one key
carries in its own id, among every key `keys '<name>'` prints for that name.
The note names the designation and the keys it was told apart from, and cites
any id that agrees with it (another source's runs of the same designation).
This is not the release-date comparison the rule above excludes: the
designation is part of the name Arena gives the row and part of the key's id,
not a date looked up beside them. A label with no such designation, where two
or more keys share the name, identifies none of them: write nothing. With one
key of that name, name matching has already resolved the record and it needs
no alias. When no key could be the model, go to (f) and declare one.

**(f) Nothing fits.** Five outcomes, in this order:

- **The model is not in models.dev at all and no source scores it:** a catalog identity with no `models_dev_key` — `wt-model identity add <provider_id>/<model_name> --name <identity_name> --evidence "<what you checked> (<date>)"`. The row joins its identity and stays unscored, which is what an `[[ignore]]` used to do for a row. An embedding model or another model that takes no chat work is recorded the same way.
- **A source scores the model and no models.dev key or row could be it:** declare a key. Write an `[[alias]]` whose `canonical` is a new `vendor/model`, which lists the source id and says `candidate = true` (no catalog identity carries the key). The model becomes a candidate; both gates are skipped, with a note, because models.dev knows nothing about it. Replace the entry with models.dev's key once it has one.
- **A source scores the model, and models.dev has a row for the id the source ran but gives that row no key:** `[[ignore]]` with `source` and `id`. models.dev knows the model and has no key for it, so there is nothing to resolve to, and a declared key would stand beside whatever key the row gains later. The reason names the ids the source ran, says their row has no key, and ends `(checked <date>)`. Write it whenever the record's name is a bare family name that other keys also carry (dated or versioned ones, or a `-latest`): without the ignore, a later change to those keys could let name matching give the record's score to a different model. This is the one case in which a record with a score is ignored.
- **The evidence leaves two readings** (two keys the id could mean, a source that ran one name under two models, a repo that names no origin): write nothing. Leave the row under `unmatched:` or the record under `unresolved:`, and say in the commit or the PR what you found, so the next person starts from it.
- **The owner knows.** The person who installed or built the model may simply know what it is. That is evidence: the `--evidence` of its identity or the `note` of its alias reads `owner-confirmed <date>` and what they confirmed.

Then check:

```bash
uv run --directory modeltiers modeltiers run --dry-run   # the row has left unmatched: or unresolved:
make -C modeltiers test                                  # the committed file still loads, and every alias has a note
git add modeltiers/src/modeltiers/data/aliases.toml
git commit -m "chore(modeltiers): alias <model> to <key>"
```

A catalog identity lives in your own overlay, not in this repository: there
is nothing to commit for it (`identity add` already backed the old file up).
An `aliases.toml` change is a commit, as above.

`aliases.toml` is validated when it is read — before wt runs and before any
fetch: an `inventory` key (the pairs live in the identity catalog now), a
source id claimed twice, an `[[ignore]]` without a reason or without a source
and id, and an unknown key each stop the run with exit 1 and a message that
names the entry. Two more checks stop it later: the catalog bridge, right
after the catalog is read (an alias whose key no catalog identity carries,
unless the entry says `candidate = true`), and, once models.dev has loaded, an
alias whose canonical is neither a models.dev key nor anchored by a source id.

### 5. Re-calibrate after a sentinel failure

(In Claude Code, the `wt-sentinel-failure` skill does the investigation below, reports what it found with a recommended edit, and asks before changing anything.)

`contracts.toml` pins a handful of sentinel models to the votes and the tier
they had when the floors were set. When one differs, `run` prints every
sentinel, writes nothing and exits 3. The existing `scores.toml` stays as it
was. There is no flag that overrides this: the fix is an edit to
`modeltiers/src/modeltiers/data/contracts.toml`.

Illustrative example from the test fixtures: the sentinel table of a fixture
run in which every intelligence index was lowered by a fifth.

```text
sentinels: 2 of 4 FAILED
  FAIL  anthropic/claude-opus-5-5
        scores:  intelligence_index 46.08, arena_agent 0.1433, arena_agent_ci_lower 0.1215, eci 167.33
        votes:   intelligence_index standard, arena_agent deep, eci deep; tier before the gates marathon
        pinned:  intelligence_index deep, arena_agent deep, eci deep; tier marathon
        differs: intelligence_index voted standard, pinned deep
  FAIL  anthropic/claude-fable-5
        scores:  intelligence_index 39.68, coding_index 76.5, agentic_index 50.7, arena_agent 0.0894, arena_agent_ci_lower 0.0767, eci 162.06
        votes:   intelligence_index standard, arena_agent deep, eci deep; tier before the gates deep
        pinned:  intelligence_index deep, arena_agent deep, eci deep; tier deep
        differs: intelligence_index voted standard, pinned deep
  ok    zhipuai/glm-5.3
        scores:  intelligence_index 35.84, coding_index 74.8, agentic_index 53.1, arena_agent 0.0215, arena_agent_ci_lower 0.0143, eci 155.61
        votes:   intelligence_index standard, arena_agent standard, eci standard; tier before the gates standard
        pinned:  intelligence_index standard, arena_agent standard, eci standard; tier standard
  ok    minimax/MiniMax-M3
        scores:  arena_agent -0.0695, arena_agent_ci_lower -0.0786, eci 146.95
        votes:   arena_agent quick, eci quick; tier before the gates quick
        pinned:  arena_agent quick, eci quick; tier quick
```

Read the `differs:` lines, then decide which of three things happened:

| What you see | What happened | The edit |
|---|---|---|
| One sentinel differs, on one signal | That model was re-scored by that source | Change that sentinel's pinned vote (and its `tier`, if the tier before the gates moved too) to what the run printed |
| Several sentinels differ on the same signal, all in the same direction | The source's scale moved. Arena's score is relative to its pool and drifts when the pool changes | Move that signal's floors, one floor at a time, with the procedure below |
| `differs: <signal> voted nothing, pinned <tier>` | The model left that source | Remove that signal from the sentinel's `votes`, or replace the sentinel with a model all three sources score |

**Moving a floor.** A floor is the lowest score that votes its tier. Do this
for each floor of the signal that a `differs:` line crosses (the floor between
the vote printed and the vote pinned). `marathon_ci_lower` is a floor on the
Arena lower bound and is moved the same way, as signal `arena_agent_ci_lower`.

`modeltiers ladder <signal>` prints a signal's resolved scores between two
bounds, highest first: the best record of every key, which is what votes. It
reads the newest snapshots of models.dev and of the signal's own source,
fetches nothing and does not run wt. Set up one helper beside it: `tierdump`
prints one line per identity of a `scores.toml` — name, tier and rows — plus
the `[[unmatched]]` rows and the candidates, sorted, so that two files can be
compared with `diff`.

```bash
tierdump() { uv run --directory modeltiers python -c 'import sys, tomllib
doc = tomllib.load(open(sys.argv[1], "rb"))
for model in doc.get("models", []):
    detail = model.get("details", {})
    print("model", model.get("identity_name", "?"), detail.get("tier", "-"),
          *detail.get("rows", []))
for row in doc.get("unmatched", []):
    print("model", row["provider_id"] + "/" + row["model_name"], "unmatched")
for candidate in doc.get("candidates", []):
    print("candidate", candidate["canonical"], candidate["tier"])' "$1" | sort; }
```

1. **Find the window the sentinels allow.** From the `scores:` lines of the failed report, take the signal's new score for every sentinel that pins a vote on it. `<low>` is the highest score among the sentinels pinned *below* the floor's tier; `<high>` is the lowest score among those pinned *at or above* it. Any floor above `<low>` and at or under `<high>` restores every pinned vote across this floor. When no sentinel is pinned on one side, leave that side's flag out in the next step. When `<low>` is not under `<high>`, the sentinels changed order: this is not a scale move, so re-pin the votes that differ instead (the first row of the table).
2. **List the resolved scores in the window, with the gaps between them.**

   ```bash
   uv run --directory modeltiers modeltiers ladder <signal> --low <low> --high <high>
   ```

   The first two lines name the snapshots that were read; their `fetched` times are the ones the failed run printed for those sources, unless something was downloaded since. Each line after them is a score, the gap to the next score down, and that gap's midpoint. The first is the sentinel at `<high>` and the last is the one at `<low>`. The report rounds scores to four places, so pass `<low>` a little lower and `<high>` a little higher than printed. A window with no resolved score in it is exit 1 with a message.
3. **Choose the midpoint of the widest gap.** Two gaps of one width: take the one nearer the old floor. Round the midpoint to the precision the file already uses for that signal, and check that the rounded value is still above the lower score of its gap and not above the upper one. Write it as the floor.
4. **Accept the edit only when all of these hold,** on the same downloads. The run that failed wrote nothing, so the table to compare with cannot come from it: the baseline is the `scores.toml` the last passing run wrote. Write the new rule's table to a scratch file and compare the two, entry by entry, identities and candidates alike (the change report names only the identities that moved and gives the candidates as a count):

   ```bash
   BEFORE="${MODELTIERS_OUT:-${XDG_CONFIG_HOME:-$HOME/.config}/local-ai/scores.toml}"   # the file the last passing run wrote
   AFTER="$(mktemp -d)/scores.toml"
   MODELTIERS_OUT="$AFTER" uv run --directory modeltiers modeltiers run --offline; echo "exit $?"   # the same downloads, the new rule, a scratch file
   diff <(tierdump "$BEFORE") <(tierdump "$AFTER")
   ```

   - the run prints `sentinels: N of N hold` and `exit 0` (so every pinned vote is back, on every signal). `exit 3` means a sentinel still differs; nothing was written and there is nothing to compare yet;
   - it does not print `exit 1` with `contracts.toml:` on stderr (the floors still rise with the tier);
   - you have read every line `diff` prints. A `<` line is an identity's tier in the last passing file and a `>` line is its tier under the new rule; an identity with only one of the two joined or left. Each line has to be one you can account for: an identity its source re-scored, one whose rows joined or left a source or your inventory, or one whose score lies next to the floor you moved. Many identities of one tier moving together means the floor is in the wrong gap. Identities leaving a tier whose floor you did not touch mean the scale moved under that floor too, without carrying a sentinel across it: move that floor the same way;
   - with no file at `$BEFORE` (nothing has passed on this machine yet) there is no baseline: read the whole of `tierdump "$AFTER"` instead;
   - `make -C modeltiers test` passes.

Change `version` at the top of `contracts.toml` to the day's date:
`scores.toml` records it as `contracts_version`, so a reader can tell which
rule set made a file. Then `modeltiers run`, and commit `contracts.toml`.

The file is validated on load. Floors that do not rise with the tier, a
sentinel that names an unknown tier or signal, or `marathon_ci_lower` on a
number of signals other than one stops the run with exit 1. A sentinel whose
key is in neither models.dev nor `aliases.toml` is also exit 1, not a
sentinel failure.

### 6. Try something without touching the real file

Point both paths somewhere else. With `MODELTIERS_OUT` set, an inventory from
any registry is accepted:

```bash
SCRATCH="$(mktemp -d)"
MODELTIERS_OUT="$SCRATCH/scores.toml" MODELTIERS_CACHE="$SCRATCH/cache" \
  uv run --directory modeltiers modeltiers run
MODELTIERS_OUT="$SCRATCH/scores.toml" uv run --directory modeltiers modeltiers show
```

## Gotchas

- **Who reads the file.** `modeltiers show` and `explain` read it alone (no fetch, no wt). wt reads it host-side — `WT_SCORES_FILE` when that is set, else `[scoring] file` in the wt-model home's `config.toml`, else the same default path — through `wt-model serve` and `wt-model model list`, and a session gets its scores from the model server: the picker's TIER column, the line under the table and `wt profile slots candidates`. A model's served context window does not come from the file: a claude launch sets `CLAUDE_CODE_MAX_CONTEXT_TOKENS` from the model's registry `context_window` only (guide 02), and the candidates' `context` is the registry window too. The file still records `context` and `context_basis` (`host`, or `largest_row` when the host has no row, for the tier gate) in each entry's `details`, but no launch declares either. No route depends on a tier, and a missing or unusable file leaves every model unscored and says why — on the picker's mode line (`scores: <reason>`, when it fits), `wt-model model list`'s stderr, and the first line of `wt profile slots candidates`.
- **A tier is a capability band, not a price or a speed.** Cost is a column in the wt picker beside it. No keyless source gives measured speed.
- **Two rows of one identity can end in different tiers.** The context gate uses the context each row's own host serves, so two hosts of one model can gate differently; the identity takes the lowest tier of its rows and the run warns (`rows disagree`, step 3).
- **An identity with only local rows has no hosted context,** so the context gate is skipped for it and the entry says so in a note.
- **Low floors are rough.** Sources often disagree by one tier near a floor, which is what `medium` confidence shows. A two-vote model takes the lower vote, so thin evidence cannot promote a model.
- **A redirected registry stops the write.** wt's inventory follows `WT_REGISTRY`; the output path does not. When the registry wt read is not `registry.toml` beside the output file and `MODELTIERS_OUT` is unset, `run` exits 1 before any fetch, so a scratch inventory can never replace the real `scores.toml`. `run --dry-run` writes nothing, so it goes on: it prints a `warning:` that the same run without the flag is refused, then its whole report, and its exit code is the one the report gives (0, 2 or 3) where the real run's is 1. This is the only case in which `--dry-run` does not return the real run's code. Set `MODELTIERS_OUT` (step 6).
- **`--dry-run` still writes snapshots.** It skips `scores.toml` only, and the card links' `vendor-links.toml` is written beside the snapshots. Use `MODELTIERS_CACHE` to keep a trial run out of the real cache.
- **`--directory modeltiers` moves the working directory.** A relative `--inventory`, `--html` or `MODELTIERS_OUT` path resolves from `modeltiers/`. Use absolute paths. `show --html` prints the full path it wrote.
- **An ignore is never re-examined.** `[[ignore]]` is checked before any other step of record resolution, so an ignored benchmark record never votes even when models.dev could resolve its id today. When you re-calibrate, re-check each entry whose reason ends `(checked <date>)` with step 4 (d).
- **A row left listed is not forgotten.** A row under `unmatched:` or a record under `unresolved:` that step 4 found no evidence for is printed by every run. It needs nothing until evidence turns up; do not add an identity or an ignore to make the list empty.
- **An identity for a row you removed is silent.** A catalog identity no inventory row names is joined by nothing and reported by nothing; drop the row from your overlay when you notice it. (The reverse is not silent: a source id an alias claims but this run's data lacks is a warning.)
- **Runs are manual.** The sources' terms for automated fetching have not been read. Read them before scheduling this.
- **Credit the sources** when you quote a score or a tier outside this machine. `show` and `explain` print the lines.

## Going deeper

- Design spec: `docs/superpowers/specs/2026-10-12-model-tiers-design.md`
- Module map, test seams and the data files: `modeltiers/CLAUDE.md` (rules) and `modeltiers/docs/internals.md` (detail)
- The output contract: [`docs/contracts/scores.sample.toml`](../contracts/scores.sample.toml)
- The inventory contract, a sample of what `wt-model model list --json` prints (rows recorded from one machine; the registry path in it is made up and `size_bytes` and `path` are nulled): [`docs/contracts/model-list.sample.json`](../contracts/model-list.sample.json)
- Who owns `scores.toml` and the snapshot cache: [00-config-map](00-config-map.md)
- Source: `modeltiers/src/modeltiers/`
