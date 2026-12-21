# Labels and commands

guppi keeps the pipeline's state in labels on each issue, and you steer it with a
few labels and one-word comments. This page says what each label means, who sets
it, and what guppi does when it sees it. `guppi labels --apply` creates them all
on every repository in scope.

**Labels go on issues; `review/requested` is the one label for pull requests.** An
item is always an issue: guppi's own developer links its PR to the issue it
closes, and an outside PR gets a tracking issue of its own (below). A `status/`
label on a PR does nothing.

## What you do

| You want to | Do this |
|---|---|
| Have guppi look at an issue | Label it `status/triage`. The PM triages it: classifies it, and parks it, plans it or sends it for reproduction. |
| Have it planned | Comment `plan` (or `approve`) on a `status/idea` or `status/backlog` issue. |
| Approve or decline a plan | On `status/drafted`, comment `approve`, or label it `status/declined`. |
| Have it built | Comment `build` on a `status/backlog` or `status/drafted` issue. |
| Stop an item where it is | Comment `hold`: it gets `needs/decision` and waits for you. |
| Have an outside PR reviewed | Label the **PR** `review/requested`. |
| Merge | Merge the PR yourself, or approve it in a review and guppi merges it on its next pass. |
| Take an issue out | Remove its `status/` label, or close it. |

Only an **approver**'s labels and comments count: the operator, or the team's
approvers (`approvers` in the portfolio). A command is the comment's first line,
the word alone (`build`, `/build` or `Build.`), so a comment that mentions the
word in a sentence is not one. guppi answers each command it carries out with a
`**Command**` comment naming who gave it.

## Comment commands

| Command | On | What happens |
|---|---|---|
| `approve` | `status/idea` | To `status/requested`: the PM writes a plan. |
| | `status/drafted` | The plan is approved; the PM files it. |
| | `status/backlog` | To `status/implement`, authorized by you. |
| `plan` | `status/idea`, `status/backlog` | To `status/requested`: the PM writes a plan. |
| `build` | `status/backlog`, `status/drafted` | To `status/implement`, authorized by you. |
| `hold` | anything | Adds `needs/decision`; nothing moves until you remove it. |

**Who merges.** Something *you* authorized (`approve` or `build`) always stops at
`status/merge` for a person, and guppi requests your review on its PR. guppi's
merge gate only merges what the PM authorized under the policy
(`auto/authorized`), and only with `merge.enabled` on. A plan's parent issue never
moves: its child issues are what gets built.

## status/: where an item is

Exactly one at a time. Each status has one holder, and guppi launches that holder's
box when the item arrives.

| Label | Means | Holder | guppi |
|---|---|---|---|
| `status/triage` | Let in, not yet triaged | PM | Launches the PM to triage it |
| `status/idea` | Parked, unranked | you | Nothing; waits for `plan` or `approve` |
| `status/requested` | You asked for a plan | PM | Launches the PM to plan it |
| `status/research` | One question for the researcher | researcher | Launches the researcher on the PM's question; the PM finishes the plan |
| `status/drafted` | Plan posted | you | Nothing; waits for `approve` or a decline |
| `status/repro` | A stranger's bug report | QA | Launches QA to reproduce it first |
| `status/backlog` | Triaged or planned, ranked, nobody working on it | you or the policy | Nothing on its own; `build`, or the PM authorizes it under policy |
| `status/implement` | Authorized | developer | Launches the developer, who opens a PR and posts a completion report |
| `status/review` | A PR exists | reviewer | Launches the reviewer; BLOCKING sends it back to implement |
| `status/qa` | Review cleared | QA | Launches QA to verify the PR; NOT VERIFIED sends it back |
| `status/merge` | Verified | you, or guppi's gate | guppi merges if policy allows; otherwise requests your review |
| `status/blocked` | Waiting on something outside the team, or another issue | | Nothing; a comment says what |
| `status/split` | Planned as child issues; tracks them | | Nothing; its children move |
| `status/done` | Merged | | guppi writes the [run record](run-records.md) |
| `status/declined` | You said no | | Nothing |

A send-back (a BLOCKING review, a NOT VERIFIED verification, a failing check)
returns the item to `status/implement`, at most `send_backs.max_rounds` times
before it waits for you.

## needs/: what an item waits on

Any number at once, alongside a status.

| Label | Means |
|---|---|
| `needs/decision` | You, specifically, have to decide something. Nothing moves until you remove it or answer. |
| `needs/scope` | No definition of done yet; it can't be built until a plan gives it one. |
| `needs/repro` | Looks real, but isn't confirmed from the report alone. |
| `needs/info` | Too vague to act on; the reporter has to say more. |
| `needs/design` | An open how-to-build question, for the researcher once it's planned. |

## class/: what kind of item

One at a time, set by the PM at triage. The policy authorizes by class
(`authorize.classes`): by default only bugs and chores are ever authorized without
you, and a feature always waits for your `build`.

| Label | Means |
|---|---|
| `class/bug` | Something doesn't do what it says it does. |
| `class/feature` | Something new is being asked for. |
| `class/chore` | Maintenance, dependencies, build, release plumbing. |
| `class/question` | Someone asking how something works; no change requested. |
| `class/security` | Touches a security control or reports a weakness. Not a severity. |
| `class/compliance` | Touches a compliance control or an audit trail. Not a severity. |

## The rest

| Label | On | Means |
|---|---|---|
| `review/requested` | an outside PR | You want it reviewed and, once cleared, tested. Counts only when an approver added it. |
| `auto/authorized` | an issue | The PM authorized it under the policy; its comment names the rule. Only these can be merged by guppi. |
| `auto/merged` | an issue | guppi merged it under the policy, for your audit. |
| `claimed` | an issue | A box is working the current stage. guppi adds it at launch and removes it on the next move. |

## Pull requests from outside the team

An outside PR (its author isn't one of the agents and isn't in `trusted_code`)
gets a **tracking issue** in the same repository, titled `External PR
owner/repo#N by author`, in `status/review`. That issue is the item: it moves
through review, QA and merge like any other, while the PR stays the author's.

- With `community.mode: requested` (the default), a PR gets one when you label it
  `review/requested`.
- With `community.mode: auto`, every outside PR opened from `community.since`
  gets one, except logins in `community.ignore`. Without your label it is only
  reviewed: QA never runs a stranger's code until you add `review/requested`.

Before reviewing, the reviewer gives each head a safety read: what the PR really
changes, whether it touches sensitive paths, and whether any of it is aimed at an
agent. A new push gets a new read. [Policy](policy.md) has the settings.
