# 26-12-21-647 — An outside PR is its own item, reviewed on the PR, whether or not an issue exists

- **Status**: Proposed
- **Date**: 2026-12-21

## Context

guppi's unit of work is an issue: its `status/` label says where the item is, its
timeline holds the approvers' commands and decisions, and its run record is filed
under its reference. That fits work guppi does from the start: the PM triages and
plans the issue, the developer writes the code and opens a PR that closes it, and
review, QA and the merge follow.

A PR someone else wrote is a different kind of work. The code already exists, so
there is nothing to triage, plan or implement: the flow is a safety read, a review,
QA, and the operator's merge, and a send-back goes to the contributor's next push,
not to guppi's developer. That is true whether the PR closes an issue or not.

Today guppi forces it into the issue model anyway. An approver's
`review/requested` (or `community.mode: auto`) makes intake open a public issue in
the PR's repository titled `External PR owner/repo#N by author`, whose body says
`Tracks owner/repo#N`, put it in `status/review`, and comment `**Tracked by**` on
the PR. That issue is the item. The code recognizes it by `Item.Tracks()`, and six
places consult it to make the issue behave like the review flow it really is: QA
refuses it until an approver asks, a CLEAR nobody asked to run stops for the
operator, `status/implement` means waiting on the contributor's push, a send-back
names the contributor, the operator merges it, and the launch prompt names the PR.

Running it on ekristen/aws-nuke showed what the indirection costs:

- **Two numbers for one change.** #1088 tracks PR #1084, #1087 tracks PR #1085;
  the operator has to map one to the other to act.
- **Split conversation.** The safety read and the verdict are posted on the PR,
  while the state and the operator's decision live on the tracking issue. The
  operator moved #1088, not #1084, to accept a dependency change the review
  flagged on #1084.
- **A cluttered public tracker.** Every outside PR adds an issue nobody but guppi
  needs.
- **The wrong instinct is natural.** The operator's first move was to label the
  PRs themselves `status/triage`, which guppi ignores (`guppi status` refuses a PR
  number: "is a PR; give the issue it closes").

Nothing in the forges requires the tracking issue. On GitHub and Forgejo a PR is an
issue underneath: labels, comments and its timeline come through the same
endpoints. A contributor without triage access can't change their PR's labels, so a
`status/` label on a PR is exactly as trustworthy as one on an issue, and the
approver-only rules (whose label counts, whose command counts) already read the
timeline's actor, not the label's presence.

## Decision

1. **An outside PR is its own item, always.** It is reviewed, not built, so its
   item is the PR itself, whether or not it closes an issue. Intake no longer
   files an issue: it puts `status/review` on the PR.
2. **A PR item has the review flow, and only that.** Its statuses are
   `status/review`, `status/qa`, `status/merge` and the terminals; there is no
   triage, plan or implement stage for it. A send-back (BLOCKING, NOT VERIFIED, a
   failing check) moves it to `status/implement`, which on a PR item means
   *waiting on the contributor's push*: guppi launches no developer, and the next
   head goes back to review with its own safety read. Every label (`claimed`,
   `needs/`, `status/`) is on the PR, and commands (`hold`, …) and
   `review/requested` are read from the PR's timeline, from approvers only, as
   today.
3. **Under `community.mode: auto`, the labels go on the PR from the start.** A PR
   auto takes gets `status/review` without an approver's request; its CLEAR still
   stops in `status/backlog` with `needs/decision` until an approver adds
   `review/requested`, and QA still refuses it until then. The contributor sees
   where their PR stands.
4. **An issue the PR closes is linked, not merged into it.** guppi notes the link
   on both, and while that PR is open guppi launches no developer for the issue:
   if the issue reaches `status/implement` (or is there already), it waits with
   `needs/decision` for the operator to choose between the outside PR and guppi's
   own work. When the PR merges and the forge closes the issue, the issue ends
   `status/done` as it does today for a PR that closes it.
5. **A PR item ends when the PR does.** Merged: `status/done`, and the run record
   is written under the PR's reference. Closed unmerged: `status/declined`.
6. **The developer's own PRs don't change.** They are the implement stage of the
   issue they were built for, and that issue stays the item.
7. **Tracking issues already open finish as they are.** New outside PRs become PR
   items from the release that ships this; `Tracks()` stays until no tracking
   issue guppi filed is open in any portfolio, then goes.

## Alternatives rejected

- **The issue the PR closes is the item, if it's in the pipeline; the PR only
  when there's no issue.** It looks tidier (one item per change) but gives one
  kind of work two shapes: a PR with an issue would ride the issue's build flow
  (triage, plan, implement) for code that already exists, and the same PR
  without one would take the review flow. The work is reviewing existing code in
  both cases, so the PR is the item in both.
- **Keep tracking issues, and link them better** (title the issue with the PR's
  number first, cross-post every verdict). It halves the confusion and keeps both
  costs: two items per change and a public issue per PR. The forge already
  models a PR as an issue; a second one only restates it.
- **Labels on the PR, but nothing until an approver asks, even under auto.** It
  keeps the contributor's PR free of guppi's labels until someone requests a
  review, but then the item auto took (its safety read, its review, its
  `needs/decision`) has no state anywhere the forge shows: guppi would have to
  rebuild it from comments on every pass, and the operator would have no label to
  search by. auto's point is that every outside PR is read; its state should be
  as visible as the read.
- **A separate `pr/` label scope for PR items.** It would keep PR and issue state
  apart, at the cost of a second vocabulary for the same positions; review, QA and
  merge already mean the same thing on either.

## Consequences

- `guppi status`, `history`, `watch --items` and the TUI accept a PR number as an
  item, and the "is a PR" refusal goes, except for the developer's own PRs, which
  still name the issue they belong to.
- Intake labels instead of filing. `Item.Tracks()` becomes "this item is a PR",
  read from the item itself, and the six places that consult it keep their
  behavior.
- An issue with an open outside PR that closes it can't be built by guppi until
  the operator decides, so guppi never races a contributor for the same change.
- Run records, the digest and notify name the PR (`owner/repo#N`), which is what
  the operator acts on.
- The contributor sees guppi's labels on their PR. The labels' descriptions
  already say what each status means, so they read as status, not as judgment.
- The docs change with the code: `docs/labels.md` ("Pull requests from outside
  the team"), `docs/policy.md`, and `docs/design/community.md`.

## Deferred

- **A team member's own PR asking for a review.** This decision is about outside
  PRs, which the community lane already selects. A PR from someone in
  `trusted_code` that an approver labels `review/requested` would fit the same
  review flow, without the safety read. Revisit when the team wants guppi to
  review its own people's PRs.
- **Removing `Tracks()` and the tracking-issue format.** Revisit when no
  `External PR …` issue guppi filed is open in any portfolio; until then the old
  items must still move.
- **An outside PR that closes several pipeline issues.** Each is linked and held
  as in §4. Revisit if the operator finds holding several at once too coarse.
