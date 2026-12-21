# Policy: how much guppi does on its own

A portfolio's `policy:` block, in `portfolios/<portfolio>.yaml`, says what guppi
may do without a person. Setup writes it from one of three presets; every setting
is a line you can change later. guppi reads the file fresh on every move, so an
edit takes effect at once. Run `guppi config check` after editing.

## The presets

| | Careful (default) | Trusted small fixes | Hands-off |
|---|---|---|---|
| `mode` | `off` | `on` | `on` |
| Who authorizes a build | an approver, every time | the PM, for small fixes (below); the rest wait for an approver | as Trusted |
| Who merges | a person | a person | guppi, through the merge gate (below) |
| Public replies | off | off | a fixed note on outsiders' issues |

In every preset the agents triage, plan, research, reproduce, build, review and
verify on their own once an item is authorized; what changes is who says *go* and
who merges.

### Careful

The PM triages each issue and writes a plan. Nothing is built until an approver
says so: comment `build` on the issue, or move it to `status/implement`. The
developer opens a pull request; the reviewer and QA go over it; it waits for a
person to merge.

### Trusted small fixes

The PM may authorize a build itself when **all** of these hold (the full list is
the `authorize-issue` skill):

- it's `class/bug` or `class/chore` (`authorize.classes`; never security,
  compliance, feature or question, whatever the file says);
- it has a scope or an approved plan, in one repository;
- the estimate is at most `authorize.max_estimate` (1 day) and the PM's
  confidence at least `authorize.min_confidence` (medium);
- it was opened by a trusted author (`authorize.trusted_authors`, default the
  approvers) or a roster bot, or QA reproduced it;
- nothing in the scope plausibly touches a protected path;
- fewer than `max_in_flight` items are being built, reviewed or verified;
- nobody took it back from the policy before.

Anything else waits for an approver, as under Careful. A person still merges.

### Hands-off

As Trusted, and guppi merges a pull request itself when its merge gate passes.
The gate checks, in order, among others:

- `mode` is on and `merge.enabled` is true, and the repository is in
  `merge.repos` (default: all of the owner's) and not `merge.exclude_repos`;
- the PM authorized the item (`auto/authorized`, added by the PM): an item an
  approver authorized is merged by a person;
- the PR is by one of `merge.authors` (setup puts the developer there) and not by
  guppi itself, and targets the default branch;
- the reviewer's latest review is CLEAR and QA's latest verification is VERIFIED,
  both at the PR's head, with nothing posted after them;
- the checks on that head succeeded (`merge.require_checks`: with no checks at
  all, it doesn't merge);
- the PR is mergeable and up to date with its base;
- it changes no protected path.

The first check that fails stops it, and the item waits for a person with the
reason posted. The merge uses `merge.method` (squash, merge or rebase).

Hands-off also turns on **public replies**: on an issue opened by someone outside
your roster, a reply box posts one of three fixed notes (reproduced, need info,
fixed), never free text, at most three on one issue. `public_replies.templates`
lists the ones allowed.

Hands-off merges code no person has read. Choose it when your CI is something you
would trust with that, and start with `merge.repos` narrowed to one repository.

## How issues come in

`intake.mode`:

- `label` (default): an issue enters when a person labels it `status/triage`.
- `trusted`: new issues from the trusted authors enter on their own.
- `all`: every new issue enters on its own, at most `intake.max_per_day` a day.

"New" means opened from `intake.since` (setup writes the day you ran it), so
switching it on doesn't pull in your whole backlog. An issue someone took out of
the pipeline isn't put back.

## Pull requests from outside the team

A PR from someone who is neither one of your agents nor in `trusted_code` is
untrusted: its code, description and comments may be written to steer an agent.
guppi tracks it with an issue, and the reviewer gives **each head** a safety read
(the `community-review` skill) before reviewing it: what it changes, whether it
touches CI, build, dependency or agent-instruction files, and whether anything in
it is aimed at an agent. The read is posted on the PR for you. A read that isn't
safe stops the item for you, and so does a new head after any stop: it gets a
fresh read.

`community.mode`:

- `requested` (default): a PR enters when an approver labels it `review/requested`.
- `auto`: every outside PR opened from `community.since` enters on its own.

Either way, nothing of an outside PR runs (the QA agent's tests) until an
approver has added `review/requested`. Under `auto`, a review that comes back
CLEAR without the label waits for you: add the label and move the tracking issue
to `status/qa` to have it run, or merge or close the PR as it is.

The setup starts a public portfolio on `auto` from the day it's written, ignoring
`renovate[bot]` and `dependabot[bot]`, and a private one on `requested`.

`community.ignore` lists logins `auto` leaves alone, such as a dependency bot
whose PRs you don't want read or tracked. guppi does nothing with their PRs
unless an approver labels one `review/requested`. Don't put a bot in
`trusted_code` instead: that list is also what the agents are told is trusted
code.

```yaml
policy:
  community:
    mode: auto
    since: "2026-12-20"
    ignore: ["renovate[bot]", "dependabot[bot]"]   # matched without case
```

## Other settings

| Setting | Default | What it does |
|---|---|---|
| `max_in_flight` | 2 | items being built, reviewed or verified at once. Each is an agent's box: more uses your Claude plan faster |
| `max_repro_in_flight` | 1 | reproductions at once |
| `send_backs.max_rounds` | 3 | review or QA send-backs before it waits for a person |
| `protected_paths` | CI, build and release files, dependency manifests, licenses, the agents' own instructions | globs (`**` spans directories): a change touching one is never authorized or merged without a person |
| `authorize.trusted_authors` | the approvers | whose issues the PM may authorize, and whose new issues `trusted` intake takes |
| `found_bugs` | depth 1, 6 a day | bugs an agent finds along the way: how deep a chain the PM may authorize, and how many a day |

## Loosening it over time

A path that works:

1. **Careful** for the first week or two. Watch what the PM's plans and the
   developer's PRs look like, in `guppi tui` or `guppi web` and the weekly digest
   in the inbox.
2. `mode: shadow`: the PM says what it *would* authorize without doing it. Compare
   with what you authorized.
3. `mode: on` (Trusted), perhaps with a short `authorize.trusted_authors`.
4. `merge.enabled: true` for one repository with good CI
   (`merge.repos: ["acme/that-repo"]`), then more.

To stop everything new at once: `guppi pause` (and `guppi resume`). Setting `mode:
off` puts every build back in a person's hands.
