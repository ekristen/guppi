# 26-12-21-647 — An outside PR is its own item, labeled on the PR, unless it closes an issue already in the pipeline

- **Status**: Proposed
- **Date**: 2026-12-21

## Context

guppi's unit of work is an issue: its `status/` label says where the item is, its
timeline holds the approvers' commands and decisions, and its run record is filed
under its reference. The developer's own PRs fit that model, because each one
closes the issue it was built for.

An outside PR usually has no such issue, so intake files one. An approver's
`review/requested` (or `community.mode: auto`) makes guppi open a public issue in
the PR's repository titled `External PR owner/repo#N by author`, whose body says
`Tracks owner/repo#N`, put it in `status/review`, and comment `**Tracked by**` on
the PR. That issue is the item: the reviewer's safety read and review, QA, and the
operator's merge all move it. The code recognizes it by `Item.Tracks()`, which
six places consult (QA refusal, the CLEAR that waits for a request, waiting on the
contributor's push, the operator's merge, the launch prompt, the item's links).

Running it on ekristen/aws-nuke showed what that costs:

- **Two numbers for one change.** #1088 tracks PR #1084, #1087 tracks PR #1085;
  the operator has to map one to the other to act.
- **Split conversation.** The safety read and the verdict are posted on the PR,
  while the state and the operator's decision live on the tracking issue. The
  operator moved #1088, not #1084, to accept a dependency change the review
  flagged on #1084.
- **A cluttered public tracker.** Every outside PR adds an issue nobody but guppi
  needs.
- **Duplicates.** An outside PR that fixes an issue already in the pipeline gets
  a second, parallel item.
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

1. **An outside PR's item is the issue it closes, if that issue is in the
   pipeline; otherwise the PR itself.** "Closes" means the forge's own closing
   reference (GitHub's linked issue, Forgejo's `Closes #N` in the body), to an
   issue in the same repository that carries a `status/` label. A PR that closes
   an issue outside the pipeline, or several issues, is its own item.
2. **A PR item carries the pipeline's labels on the PR.** Intake no longer files
   an issue: it puts `status/review` on the PR, and every later move (`claimed`,
   `needs/`, `status/qa`, `status/merge`, `status/done`) is a label on the PR.
   Commands (`build`, `hold`, …) and `review/requested` are read from the PR's
   timeline, from approvers only, as today.
3. **Under `community.mode: auto`, the labels go on the PR from the start.** A PR
   auto takes gets `status/review` without an approver's request; its CLEAR still
   stops in `status/backlog` with `needs/decision` until an approver adds
   `review/requested`, and QA still refuses it until then. The contributor sees
   where their PR stands.
4. **A PR item ends when the PR does.** Merged: `status/done`, and the run record
   is written under the PR's reference. Closed unmerged: `status/declined`.
5. **The developer's own PRs don't change.** They close the issue they were built
   for, and that issue stays the item.
6. **Tracking issues already open finish as they are.** New outside PRs use PR
   items from the release that ships this; `Tracks()` stays until no tracking
   issue guppi filed is open on any portfolio's repositories, then goes.

## Alternatives rejected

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
- **Every outside PR its own item, even when it closes a pipeline issue.** Simpler
  to build, but an outside fix for #972 and the developer's work on #972 would be
  two items racing for the same change, with two run records. Joining the issue is
  how the developer's PRs already work.
- **A separate `pr/` label scope for PR items.** It would keep PR and issue state
  apart, at the cost of a second vocabulary for the same positions; the statuses
  already mean the same thing on either.

## Consequences

- `guppi status`, `history`, `watch --items` and the TUI accept a PR number as an
  item, and the "is a PR" refusal goes, except for a PR whose item is the issue
  it closes, which names that issue.
- Intake labels instead of filing. `Item.Tracks()` becomes "this item is an
  outside PR" (the PR itself) or "this item's PR is an outside one" (a pipeline
  issue an outside PR closes), and the six places that consult it read that.
- An outside PR that closes a pipeline issue joins it in whatever status it is in.
  If the issue is already in `status/implement` with the developer's work in
  flight, the item has two PRs. guppi's merge on an approval already requires
  exactly one open PR, so it waits for the operator to close one; the merge gate
  needs the same guard if it lacks one.
- Run records, the digest and notify name the PR (`owner/repo#N`), which is what
  the operator acts on.
- The contributor sees guppi's labels on their PR. The labels' descriptions
  already say what each status means, so they read as status, not as judgment.
- The docs change with the code: `docs/labels.md` ("Pull requests from outside
  the team"), `docs/policy.md`, and `docs/design/community.md`.

## Deferred

- **Removing `Tracks()` and the tracking-issue format.** Revisit when no
  `External PR …` issue guppi filed is open in any portfolio; until then the old
  items must still move.
- **An outside PR that closes several pipeline issues.** It is its own item under
  this decision. Revisit if that happens often enough that the operator wants it
  to move the issues it closes.
