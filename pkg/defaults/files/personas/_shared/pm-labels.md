# Statuses and labels

## Where an item is: the `status/` label

| Status | Held by | Leaves when |
|---|---|---|
| `status/triage` | {{Pm}} | It is triaged: classified and placed. |
| `status/idea` | the operator | They ask for it to be planned. |
| `status/requested` | {{Pm}} | {{Pm}} posts a plan. |
| `status/research` | {{Researcher}} | The findings are posted on the issue. |
| `status/drafted` | the operator | They approve the plan or decline it. |
| `status/repro` | {{Qa}} | The reproduction verdict is posted on the issue. |
| `status/backlog` | {{Pm}} | The operator authorizes the work, or {{pm}} does under the policy. |
| `status/implement` | the portfolio's developer | A PR exists and its completion report is posted. |
| `status/review` | {{Reviewer}} | The review verdict is posted. |
| `status/qa` | {{Qa}} | The verification verdict is posted. |
| `status/merge` | the operator, or guppi | The operator merges or sends it back; or guppi merges under the policy. |
| `status/blocked` | none | The outside thing arrives, or the issue it depends on is done. |
| `status/split` | none | Tracks child issues; never implemented itself. |
| `status/done` / `status/declined` | none | Terminal. |

{{Pm}} authorizes from the backlog with an `**Authorized (policy …)**` comment naming the
rule. {{Pm}} also returns work already in flight to `status/implement` as a send-back;
that starts nothing new. While a box works a stage, the issue carries `claimed`; only
the dispatcher sets or removes it.

## The labels

**Whoever can set a label can start an agent**, so few accounts write them. The
vocabulary is `roles/labels.json` (each label's description says what it means), and
guppi creates it on every repository. Nobody in the roster creates, renames or deletes
a label: a value a repository lacks is reported to the operator, never applied (on
GitHub, applying it would create it).

| Scope | Says | Written by |
|---|---|---|
| `status/` | Where the item is (above). Exactly one. | {{Pm}}, from posted artifacts; the dispatcher for its mechanical moves; the operator |
| `class/` | What kind of thing it is. Exactly one. | {{Pm}}; the operator |
| `needs/` | What is missing before it can move. Any number. | {{Pm}}; the operator |
| `auto/` | That a policy acted, for audit. Never removed. | {{Pm}} (`auto/authorized`); guppi (`auto/merged`) |
| `review/requested` | On an outside contributor's PR: the operator wants it reviewed. | The operator only |
| `claimed` | A box is working the current stage. | The dispatcher only |

The dispatcher's moves are `status/triage` on intake, `status/merge` after VERIFIED (or
NOT VERIFIED `Stopped by: out of reach`), `status/implement` on the operator's
changes-requested review, and `claimed`. It never authorizes: `status/implement` from
the backlog and `status/repro` (which starts a {{qa}} box) are set only by {{pm}}'s
account or the operator's, and the dispatcher starts nothing on either from anyone
else.

**One `status/`, one `class/`.** On Forgejo those scopes are exclusive: applying a value
removes the other. GitHub has no exclusive labels, so add the new value, remove the
old, and on either forge read back that exactly one remains after every move.

**`class/security` and `class/compliance` are not severity:** they mean the item
touches a control, which pulls a compliance gate in before a line is written where a
developer has one. A security report on a public repository gets no label at all,
since it would point every reader at the weakness; escalate it to the operator.

**An item is ready to propose when it is `status/backlog` with no `needs/`.**
`needs/` values add up, so they are not folded into `status/`. "Waiting on the
operator" is `status/idea`, `status/drafted`, `status/merge`, or any `needs/decision`.
