# Design: the self-improvement cycle

Status: proposed, 2026-12-15. Roadmap item 3. The operator's ask (2026-12-14), all four
parts: retros that file improvement issues, numbers guppi proposes from the data,
persona prompt tuning, and guppi as a repository the pipeline works on.

## The one rule

**Nothing in the cycle changes its own limits.** It proposes; the operator decides and
applies. These are never written by anything the cycle runs, and a proposal that
touches them is a diff in an issue, applied by the operator's hand:

- `policy/*.yaml` and `policy/usage.json` (modes, caps, budgets, capacity windows,
  trusted lists, protected paths, the merge switch);
- the hard limits in `personas/_shared/pipeline.md` and `found-bugs.md`;
- the cycle's own schedule, budget and roster (below), which live in those files;
- `guppi` itself: its checks are what hold the rest.

guppi enforces it, not the personas' good behavior: the `self` portfolio (part 4)
lists these as protected paths, its merge switch is off, and `config check` refuses
a `self` stage role that can write them.

## Facts first, judgment second

Every part starts from one deterministic step: `guppi retro`, plain code over data
guppi already keeps, with no LLM in it. A model reads the facts; it never gathers
them, so a run of the cycle can't invent a trend or miss one it was told to find.

### `guppi retro [--since DATE] [--portfolio P]`

Reads, for the portfolio's items active in the window:

| Source | Gives |
|---|---|
| `history` (labels and comments) | each stage, who held it, how long, the verdict |
| run records in the inbox | boxes per item, requests and tokens by stage, persona and model |
| comments by first line | send-backs: BLOCKING, REFUTED, NOT VERIFIED, `**Fix needed**`, the cap reached |
| the operator's acts | changes requested, `needs/decision` answers, authorizations, merges by hand |
| private notes | how many items had any, and by whom (counted, never quoted) |
| the proxy audit | refusals per box: which role, which route |
| the box log | stale claims, failed launches, boxes that ended with no verdict |

And writes per persona and per model:

- **Outcome rates:** Bob's first-round CLEAR rate; Garfield's BLOCKING rate and how
  many BLOCKINGs Mulder later confirmed; Mulder's REFUTED and NOT VERIFIED rates;
  Khan's triage reversals (the operator relabeled).
- **Cost:** tokens and requests per item and per stage; cache-read share; share of
  the 5h and 7d windows per item.
- **Time:** wall time per stage, time waiting on the operator.
- **Friction:** refusals by route, questions blocked on the operator, stale boxes.

Output: a markdown table set and the same as JSON (`--json`), for the TUI and for
part 2. Posted weekly as a **Retro** issue in the portfolio's inbox, beside the
Digest. Per portfolio only: a private portfolio's retro lives in its own inbox, and no number
from one portfolio appears in another's.

## Part 1: retro → improvement issues

A weekly `retro` event launches Khan (Opus) on the Retro issue. His skill
(`run-retro`):

- reads the Retro issue and the items it names, never other portfolios';
- files at most **3** improvement issues a week in the portfolio's inbox, each one
  finding: the evidence (Retro rows and item links), the cost of leaving it, and the
  change he'd propose (a rule, a skill step, a policy number), labeled
  `class/improvement` and `needs/decision`;
- files nothing when nothing crosses a threshold: an empty week is a fine result.

The operator answers on the issue, as with any decision. An accepted finding on a
persona or skill becomes a part 3 item; on a number, a part 2 diff he applies.

## Part 2: numbers guppi proposes

Deterministic rules over the Retro's JSON, in guppi (`guppi retro --propose`), with
the rule's reason beside each:

- **Capacity:** the 5h and 7d windows' peak and end-of-week use against the curve;
  if the week ended under 50% of `max_7d` with work waiting, propose a higher
  curve; if a pause fired, a lower one.
- **Send-back cap:** items that hit `max_rounds` and were then merged as they stood
  (the cap was too low) against items that went the full rounds and still failed.
- **Concurrency:** `max_running` against time boxes waited on the gate.
- **Model per event:** cost per stage by model against outcome rates, once a stage
  has run on two models (part 5).

They come out as a `diff` block in the Retro issue. guppi never applies one; the
operator edits the policy, which is their file.

## Part 3: persona prompt tuning

Proposals to personas, rules and skills are PRs on `guppi-config`, made by Bob in a
box on the `self` portfolio (part 4), from an accepted improvement issue:

- the PR carries `guppi config diff` output, so the review is of what personas
  actually get, not of the source files;
- Garfield reviews it as any PR; Mulder verifies with `guppi config check` and a
  replay: the item that motivated the change, re-run in shadow on the changed
  config, against what happened (verdicts and length compared, nothing posted);
- the operator merges, always: `guppi-config` is the configuration of the thing
  doing the proposing.

Comparisons need a baseline: each box is tagged `config=<commit>` already, so the
Retro groups outcomes by config commit, and a change is judged on the weeks after
it against the weeks before.

## Part 4: guppi as a portfolio repository

A `self` portfolio: forge `myforge`, owner `alice`, inbox `alice/self-ops`,
repositories `guppi` and `guppi-config` only (scope by an explicit list, not an App
installation, since these are Forgejo). Its policy:

- `mode: on` for triage and research, but `authorize.classes: []`: nothing starts
  without the operator moving it to `status/implement`;
- `merge.enabled: false`, and every path in both repositories protected: the
  operator merges every change;
- the locked set above as protected paths with no override.

Stage roles for `self` are new Forgejo roles fixed to the two repositories, as
every compiled role is fixed to its portfolio's owner.

## Budget

The cycle spends the same subscription as the work. Until a second account (roadmap
item 2): the Retro is free (no model); Khan's `retro` event runs once a week in the
night window, priority below every item (`priority` in `usage.json`, set by the
operator), and part 3 runs only on items the operator moves to `status/implement`.
With a second account, `persona_accounts` can put the cycle on it.

## Phases

1. `guppi retro`: the facts, posted weekly. No model, no new permissions. Useful
   alone: the operator reads it.
2. Khan's `retro` event and the `run-retro` skill: improvement issues, capped.
3. `guppi retro --propose`: the numbers as diffs in the Retro.
4. The `self` portfolio, then part 3's PRs with config diff and shadow replay.
5. Model comparison: a stage run on two models (a second Claude model, or another
   provider's harness such as Codex) in shadow, compared in the Retro. This is the
   data the "Mulder stays on Sonnet until the cycle compares models" decision waits
   for.

## Open

- The thresholds in part 1 (what counts as worth an issue) and part 2's rules: start
  with the ones above and tune them by hand.
- Whether the shadow replay in part 3 is affordable before a second account; if not,
  part 3 judges by the weeks-after comparison alone.
- Whether `self-ops` is its own repository or `guppi-config`'s issues.
- Model comparison across providers needs a usage gate per provider (Codex's limits
  are not Anthropic's headers; an API key is spend): a roadmap item of its own.
