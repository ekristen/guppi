# Run records

Every item guppi works ends with a **run record**: one issue in the portfolio's
private inbox repository (`ops-<portfolio>` by default) that says which agents
worked on it, what they cost, what they filed along the way, and which decisions
a person made. guppi builds it from what it can check: the boxes tagged with the
item, the discobox proxy's log of their requests, and the issue's timeline. It
closes the issue at once: it's a record, not work.

Records sit in the inbox rather than on the item, because what they hold is for
the people running guppi: box IDs, token counts and the subscription's windows,
and on a public repository, the agents' private notes.

## An example

This is a real record from a test portfolio, with the names changed. A PM triaged
the issue and answered a question, a developer wrote the change, a reviewer and QA
passed it, and the operator merged it.

> **Run record: acme/widget#1137**
>
> Run record for acme/widget#1137: Migrate RDS Instance to AWS SDK V2
>
> Ended status/done, issue closed. Recorded by GUPPI v2.0 (`guppi`). Not a decision.
>
> **Boxes**
>
> | started | persona | stage | event | box |
> |---|---|---|---|---|
> | 12-18 14:01 | khan | pm | triage | `sbx_wvzr3a92bdc2v3nn` |
> | 12-18 14:04 | khan | pm | answer | `sbx_4jvmyt5e40mnm7j8` |
> | 12-18 14:06 | bob | implement |  | `sbx_hj06f2msz88zkscq` |
> | 12-18 14:38 | garfield | review |  | `sbx_cxy6075v2pe8vp8f` |
> | 12-18 14:41 | mulder | qa |  | `sbx_btwzthfverja0jnk` |
>
> **Usage**
>
> 5 boxes, 118 requests: 8.4k input, 82.4k output, 9.58M cache read, 495.3k cache write tokens.
>
> Windows: 5h +4% (22%→26%), 7d +0% (16%→16%). Account-wide, whole percent; the subscription owner's own sessions aren't seen.
>
> | stage | persona | box | model | req | output | cache rd | cache wr |
> |---|---|---|---|---:|---:|---:|---:|
> | pm | khan | `sbx_wvzr3a92bdc2v3nn` | claude-sonnet-5-5 | 16 | 7.7k | 1.23M | 107.6k |
> | pm | khan | `sbx_4jvmyt5e40mnm7j8` | claude-sonnet-5-5 | 7 | 2.0k | 247.2k | 44.2k |
> | implement | bob | `sbx_hj06f2msz88zkscq` | claude-opus-5-5 | 60 | 55.9k | 5.28M | 190.0k |
> | review | garfield | `sbx_cxy6075v2pe8vp8f` | claude-opus-5-5 | 20 | 10.1k | 1.75M | 90.3k |
> | qa | mulder | `sbx_btwzthfverja0jnk` | claude-sonnet-5-5 | 15 | 6.7k | 1.07M | 63.2k |
>
> From the discobox proxy's record of each box's Anthropic requests (`guppi usage run`).
>
> **Filed from this run**: none.
>
> **Decisions**
>
> - 12-18 14:00 status/triage by alice
> - 12-18 14:05 status/implement by alice (`approve`)
> - 12-18 14:53 merged on alice's approval

## What each part says

- **The heading** names the item and how it ended: its last status and whether the
  issue is open or closed. "Not a decision" marks it as guppi's account of the
  run, not something anyone decided.
- **Boxes** are every box launched for the item, in order: when, which persona,
  for which stage, and the event that started it (a PM box runs for one event,
  such as `triage` or `answer`). The box ID is discobox's own, so the box can be
  looked up there. A send-back shows as another implement box after the review or
  QA box that sent it back.
- **Usage** adds up the Anthropic requests each box made, as the discobox proxy
  recorded them, by stage, persona and the model that did most of the work. The
  **Windows** line is how far the run moved the Claude subscription's 5-hour and
  7-day windows. Those are account-wide, so anything else on the subscription at
  the same time counts too, and they're read in whole percent.
- **Filed from this run** lists the issues the PM filed from the work, such as a
  bug the developer or QA found along the way, each with where it came from (read
  from the PM's `Filed …` line on the item).
- **Decisions** are what a person decided, and which approver: a status they set
  (or guppi set on their command, such as a `build` comment), and a merge on their
  approval. Everything else in the run was the agents and the policy.

## When it's written

guppi writes the record when the item reaches `status/done`: its PR merged, or its
work otherwise finished. For an item that ends another way (declined, closed by
hand), run it yourself:

```sh
guppi --portfolio oss record 1137 widget        # write it
guppi --portfolio oss record 1137 widget -n     # see it first
guppi --portfolio oss record 1137 widget --force   # rewrite an existing one
```

Each run is also appended once to the usage ledger in the state directory
(`usage.jsonl`), which `guppi usage runs` reads. `guppi usage run ITEM` shows one
item's usage at any time, before it ends.

## Private notes

With `private_notes: true` in a portfolio, an item's record opens early, at the
first launch of a box other than the PM's, as the item's **private notes**. The
agents are told to keep internal detail off the forge, and what the operator still
has to know of that kind (a refusal, a missing credential, failed infrastructure,
a security concern) goes there as a comment, with a one-line pointer on the public
issue at most. Most boxes post none. When the item ends, guppi writes the record
over the notes' issue, so the notes stay under it as comments.

## The digest

Twice a day, at 07:00 and 14:00 local time, guppi posts a digest on the week's
**Digest** issue in the same inbox, covering the window that just closed: what was
authorized, merged or sent back, what was handed to or waits on the operator, what
has stalled, the dispatcher's moves and launches, the PM's acts and filings, and
the runs recorded in the window. `guppi digest -n` shows the next one without
posting it.

## What records are good for

- **Cost per item.** Which stages and models a kind of work actually uses, and
  whether a cheaper model would do for one of them (`stages` and the personas'
  `model`).
- **Who decided what.** Every merge and authorization traces to an approver, or
  to the policy that allowed it.
- **Finding trouble.** Several implement boxes on one item mean send-backs; an item
  that cost far more than its peers is worth a read of its boxes' logs.
