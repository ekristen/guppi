# Design: deciding from chat, for a team

Status: proposed, 2026-12-15. Follows `notify.md` (guppi tells the operator over
Matrix). The operator's call, 2026-12-15: option 1 (chat tells and links; decisions are made
on the forge) now, then option 4 (a tier of decisions that are cheap to undo may be
made from chat), relayed by guppi as itself. Merging never comes from chat. Built for
a team: OSS has one decider (the operator), but a portfolio may have several people driving
the agents.

## What counts today

A decision counts when the forge says the human reviewer made it. `humanReviewer()`
is one login, and 15 places compare against it:

- answering Khan's **Decision needed** or approving his **Plan** (`operatorAnswered`);
- approving a PR in `status/merge` (`mergeOnApproval`);
- labels the operator sets: `status/implement` on a protected path, `review/requested`,
  releasing a held stage;
- `trusted_authors` for intake.

The check is the boundary: a box can write anything, but only as its persona; an
outsider on a public repo only as themselves. Neither is the reviewer.

## Part 1: people, not one reviewer

A portfolio names its people and what each may do. One identity per person per
system; the forge login is what the forge checks, the chat ID what chat checks.

```yaml
# people.yaml, at the config root: who people are, across portfolios
alice:
  github: alice
  forgejo: alice
  matrix: "@alice:matrix.example.org"

# portfolios/oss.yaml: who works here, and as what
people:
  alice: operator
operator: "@alice"         # how posted text names the deciders: a person, or a team (@org/team)
```

Roles, fixed in guppi (not configurable, so a typo can't grant merge):

| Role | On the forge | From chat |
|---|---|---|
| `operator` | every decision above, and merge approval | read, `idea`, `pause`/`resume`, the chat tier (part 3) |
| `member` | nothing that moves an item | read, `idea` |

`humanReviewer()` becomes `d.deciders()`: the forge logins of the portfolio's
operators. Every comparison becomes membership. With no `people:` block, the
policy's `human_reviewer` is the one operator, as today. Posted text keeps naming
`operator` (a person or a team handle), never a list of names.

A team brings two rules:

- **First decision wins.** Two operators answer the same **Decision needed**: the
  earliest after the question is the answer; the later one is a comment like any
  other. guppi says so in the item's thread.
- **Nobody approves their own.** An operator who authored a PR (people may push
  too, on a team) doesn't count as its approval. With one operator, this never
  applies: the PRs are the personas'.

## Part 2: chat tells and links (option 1)

What `notify` sends now, plus:

- **Mentions.** A "waits on the operator" message mentions the portfolio's
  operators by Matrix ID, so their clients notify them; others in the room see it
  quietly.
- **The place to act.** Each such message names the action and links straight to
  it: the **Decision needed** comment, the PR's review page.
- **Read commands**, for any person in the room: `waiting`, `status N`,
  `history N`, `help`; `idea <text>` files an inbox issue in `status/idea`
  (held: nothing launches) with the person named.
- **`pause` and `resume`**, operators only: the policy's switch, as the TUI does it.

guppi reads the room through `/sync`, from a saved position, filtered to its rooms.
A message counts only if its sender is a person of this portfolio; others get no
answer. The room is invite-only; the bot accepts an invitation only from an
operator.

## Part 3: the chat tier (option 4)

In an item's thread, operators may:

| Reply | Does | Undo |
|---|---|---|
| `answer <text>` | answers Khan's open **Decision needed** or approves/answers his **Plan** | Khan only plans; the plan comes back |
| `send back <why>` | a PR in review or merge goes back to Bob with the reason | Bob's next PR |
| `hold` / `release` | holds the item where it is, or releases it | the other one |

Not in the tier, and not offered: merge approval, `status/implement` on a protected
path, closing an item, anything about a person's role. Those stay on the forge, from
the person's own account.

### The relay

guppi does what the reply asks by posting, as itself, on the item:

```
<the reply's text, verbatim>

— @alice, from chat
<!-- guppi-relay v1 person=alice action=answer item=alice/libnuke#167 event=$abc sig=… -->
```

and every check that asks "did a decider do this?" also accepts a comment that is:

1. authored by guppi's own forge account, and
2. carries a relay line whose `sig` is an HMAC over the other fields, with a key
   only guppi holds (`.keys/relay-key`), and
3. names a person who is an operator of this portfolio *now*, for an action in the
   tier, on this item.

The signature is what keeps the boundary: guppi posts other text (run records,
notices) and some of it quotes boxes. A box could write a relay-looking line into
something guppi later posts; without the key, it can't sign one. guppi also strips
anything relay-shaped from text it posts that isn't a relay.

Before posting, guppi checks the item still waits on that action (first decision
wins, and a reply to a stale thread gets "already answered by …"). After, it replies
in the thread with what it did and a link to the comment. A failed post is said in
the thread; nothing is retried silently.

### What the public record shows

The relayed comment is guppi's, with the person's forge handle (from `people.yaml`)
in its signature line. For OSS: "— @alice, from chat". Anyone reading the item
sees who decided, and that it came through guppi.

## Trust, said plainly

- A person's chat account now carries their tier of decisions. On the operator's own
  homeserver, its admin (the operator) could act as anyone on it; on a team's server, its
  admins can. That is the same trust the team already gives whoever runs guppi.
- Unencrypted rooms to start (encryption stashed 2026-12-15, see notify.md): the server sees the messages, and it's the team's.
  End-to-end encryption needs a crypto library and device verification; later, if
  a team's server isn't its own.
- The model (a later `guppi-chat` box) never relays. It may propose a tier reply;
  the person sends it, or reacts to confirm, and the relay names the person.

## Build order

1. `people.yaml` and `people:`, roles, `d.deciders()` replacing `humanReviewer()`;
   first-decision-wins and no-self-approval. No chat needed; tests on the 15 sites.
2. Matrix receive: `/sync`, the thread ↔ item map (the root event `notify` already
   keeps), sender checks, invitations; the read commands, `idea`, `pause`/`resume`.
3. Mentions and act-here links in the notify messages.
4. The relay: the key, the signed line, the checks accepting it, the tier replies.
5. Slack and Discord: the same commands, where their bots can read replies (both
   need an app, not an incoming webhook, to receive).

## Open

- Whether `member`s should see item titles (private repos on a team).
- Whether `hold`/`release` belong in the tier or need a forge label from a person.
- Matrix display: one room per portfolio (today), or one room with a space.
