# Design: the community lane, a safety read of every outside PR

Status: built, 2026-12-20 (`pkg/dispatch/community.go`, the `community-review`
skill, `community` in the policy). User docs: `docs/policy.md`, "Pull requests
from outside the team".

## Why

discobox's maintainers run a community review lane (discobox-manager's
`community-review` worker skill): every PR whose author isn't an owner, member or
collaborator gets a box that reads the exact head as untrusted data, posts a
safety read for the owner, and only then reviews it. It runs once per head: a
push wakes it, and the new head is read from scratch. guppi had half of this.
An outside PR got a tracking issue and Garfield's review, but only once the
operator added `review/requested`, and the untrusted-PR screen lived inside
`review-pr`.

## What it does

- **The skill.** `community-review` is adapted from discobox-manager's: the
  safety read (matches the issue, sensitive paths, aimed at an agent, security
  fix in public) and its comment format are discobox's. It is forge-neutral,
  its sensitive paths are generic and include agent instruction files, it never
  runs the PR (discobox's box ran its tests once safe; in guppi only QA runs a
  PR, and only on the operator's word), and on safe it hands on to `review-pr`,
  whose screen the read stands in for. A read that isn't safe ends in
  `review-pr`'s HUMAN REVIEW verdict, so the dispatcher's table needs nothing
  new. The reviewer persona holds it.
- **Who is outside:** no roster account, and not in the policy's `trusted_code`
  (the approvers, if unset), the same list the reviewer is compiled with.
- **`community.mode`:** `requested` (default; today's behaviour) or `auto`, with
  `since`: every outside PR opened from then is tracked without the label.
  Intake reads labels from the PR list first, so a PR without
  `review/requested` costs no timeline read. `community.ignore` lists logins
  auto never takes (a dependency bot); an approver's label still does. A tracked
  item whose PR stops qualifying (unlabeled, or its author now ignored) stops
  for the operator.
- **Runs only on a request.** A tracking issue nobody labeled is the reviewer's
  only: the launch refuses QA for it. Its CLEAR moves to `status/backlog` with
  `needs/decision` and a comment saying how to have it run (the label, then
  `status/qa`), instead of `status/qa`.
- **Every head.** The reviewer's launch names the head and the skill. A new head
  after a BLOCKING already went back to review; now a new head while the item
  waits in `status/backlog` with `needs/decision` (a HUMAN REVIEW, or a CLEAR
  nobody asked to run) goes back too, with a comment, so the new content gets
  its own read. This also applies under `requested`.

## Not done

- A dependency bot's PR (Renovate) is outside unless its login is in
  `community.ignore` (or `trusted_code`, which also tells the agents its code is
  trusted). `dependency_bots` isn't consulted here.
- The safety-read comment isn't an artifact: the dispatcher reads only the
  verdict that follows it. Nothing checks that a review's head had a read.
- Tracking issues open in the PR's repository, as before, which is public on a
  public repository.
