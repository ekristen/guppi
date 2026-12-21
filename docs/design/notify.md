# Design: guppi tells the operator (Matrix, later Slack and Discord)

Status: build order steps 1-3 and 5 built, 2026-12-15 (see "Built" below); step 4,
the commands, is next. Proposed 2026-12-14, for Matrix only. Replaces the roadmap's "a chat interface is out of
scope for now" (2026-12-06) for one narrow thing: guppi says when something needs
the operator, and takes a few fixed commands back. No LLM is part of this design.

## Why

What waits on the operator is already computed (`state.Item.Waiting`, `KindOperator`,
`KindStale`, the budget's pause reasons, the found-bug limits), but it reaches them
only at a terminal: the TUI, Rex records, and a Forgejo review request for
`status/merge`. A plan to approve, a NOT REPRODUCED, an item past its send-back cap
or a stuck box waits until they look. And when the watch loop stops on an error,
nothing says so at all.

## What it is

- A Matrix bot account, `@guppi:<server>`, on the operator's server, reached over
  Tailscale. Its access token is `.keys/matrix-guppi-token`, beside the forge
  tokens. The server software doesn't matter: guppi uses only the client-server
  API.
- One room per portfolio (`#guppi-lab`; later `#guppi-oss`, `#guppi-private`).
  A daemon posts only to its own portfolio's room, so portfolios meet only on
  the operator's phone, as they meet only in their terminal today.
- The room is private: the operator and the bot. The bot acts only on messages from
  the operator's exact user ID (`notify.matrix.operator`), and ignores everyone else.
- Unencrypted to start. The server is on the tailnet, which encrypts the
  transport. A room can be switched to encrypted later but never back, so this
  keeps both doors open. Encryption, if wanted, is mautrix-go's `cryptohelper`
  with the pure-Go `goolm` backend (no cgo), with its keys in the state dir.

The library is mautrix-go.

## Events

An attention event is derived from the snapshot, never from the log text:

| Event | From the snapshot | Sent as |
|---|---|---|
| waits on the operator | an item's `Waiting` becomes non-empty, or its reason changes | `m.text` (alerts) |
| stuck | an item's `Kind` becomes `stale` | `m.text` |
| no longer waits | `Waiting` clears (the operator acted, or it moved on) | `m.notice` in the item's thread |
| usage pause | `Budget.Pause` becomes non-empty, or empties | `m.text` / `m.notice` |
| policy paused | `Policy.Paused` changes | `m.notice` |
| pass failing | `Snapshot.Error` set on a pass | `m.text`, once per distinct error |
| loop stopped | `Watch` returns an error | `m.text`, sent before exit |
| digest | the digest body, when posted | `m.notice` |

`m.text` vs `m.notice` matters: Element's default push rules suppress notices, so
only what needs the operator makes the phone buzz.

Found-bug limits already surface as an item waiting on the operator (Khan is told, the item
holds), so they need no event of their own.

## One thread per item

The first event for an item starts a thread: the ref, the title, the status, the
reason, the issue link. Later events for that item go in the same thread. Thread
roots are kept in the notify state (below), so a restart keeps using them. A
thread is retired when the item leaves the active set.

A message never carries issue or PR bodies: ref, title, status, reason, link. That
keeps stranger text from OSS issues out of the room, and keeps the room useful as a
list rather than a mirror of the forge.

## How it hangs off the loop

The notifier is a `state.Store` subscriber, in the watch process:

```
watch loop ──► Store.Update / SetItem ──► Subscribe() ──► notify.Diff ──► notify.Matrix
                                                              ▲
                                     $STATE/notify-<portfolio>.json (what was last sent)
```

- It compares each snapshot with what it last **sent**, not the last snapshot it
  saw. The subscription drops snapshots under load (`Store.Update` never blocks
  the loop), and diffing against sent state makes a dropped one harmless: the
  next one carries the same difference.
- What was sent (per item: the reason, the thread root; budget and policy flags;
  the last error) is saved in the state dir after each send. A restart reloads it,
  so it does not repeat every waiting item, and an item that started waiting while
  guppi was down is still reported.
- A send failure is logged and retried on the next snapshot. It never stops the
  watch: the forge is the source of truth, and the room is a view of it, as the
  TUI is.
- `Watch` returning an error flushes one "watch stopped: <error>" message, with a
  few seconds' timeout, before it exits.

New package `pkg/notify`: the `Event` type, `Diff(sent, snapshot) []Event`, a
`Notifier` interface, and `Matrix` as the first implementation. The diff is pure and
tested like `pure_test.go`. Rex and the TUI can move onto the same events later.

## Commands

Typed in the room by the operator, read by the same process (sync position saved in the
state dir):

| Command | Does |
|---|---|
| `waiting` | the items waiting on the operator, one line each, with links |
| `status N` | `guppi status N`'s summary for the item |
| `history N` | its stages: who held each, the verdict |
| `pause`, `resume` | the policy's `paused:` switch, through the same controller as the TUI |
| `digest` | the digest for the current window, dry-run, into the room |
| `idea <text>` | files an inbox issue in `status/idea`, the operator's words verbatim |
| `help` | this table |

Anything else gets "unknown command" and the table. No free-form parsing.

`idea` is the one new write. It's filed as `guppi`, with the text verbatim and a
first line naming the operator's Matrix message, in the portfolio's inbox only. It starts
nothing: `status/idea` is held by the operator, so nothing is launched until they ask for a
plan on the forge.

## Decisions stay on the forge

Approving a plan, answering a `**Decision needed**`, merging or requesting changes
stay comments and reviews from the operator's own Forgejo account. The provenance checks
(`humanReviewer()`, `trusted_authors`) depend on that, and guppi never holds the operator's
token. Messages link to the place to answer.

A later option, not part of this design: a relay that posts the operator's reply in an
item's thread verbatim as an operator comment on that issue, through a token only that
relay holds, for items in `operator` state only. It changes who guppi can write as, so
it's its own decision.

## When guppi can't say it's dead

Two backstops outside the process:

- `guppi.service` with `OnFailure=guppi-notify-failure.service`, a one-shot
  `guppi notify send "watch exited: $(systemctl status …)"` with the same token
  and room. Covers a crash before the flush.
- Optionally, a heartbeat: the pass loop touches a timestamp, and a systemd timer
  alerts when it's older than N passes. Covers a hang, which `OnFailure` doesn't.

## Configuration

In the policy for now (moves to `portfolios/<name>.yaml` with phase 2):

```yaml
notify:
  matrix:
    homeserver: https://matrix.<tailnet-host>
    user: "@guppi:<server>"
    token: matrix-guppi-token        # under .keys/
    room: "!abc123:<server>"         # the portfolio's room ID, not an alias
    operator: "@alice:<server>"           # the only sender whose commands count
  quiet_hours: "22:00-07:00"         # m.text becomes m.notice, except "loop stopped"
```

`config check` validates it: a room ID, a user ID for `operator`, the token file
present. With no `notify:` block nothing changes.

## Setup

1. Create the bot account on the server, the same way any account is made there.
2. Log in once to get an access token (`curl -XPOST …/_matrix/client/v3/login`),
   save it as `.keys/matrix-guppi-token`.
3. Create a private room, invite the bot, and put the room ID in the policy.
4. `guppi notify test` sends one message and checks the operator's membership.

## Later, not here

- Free-form questions ("why is 1108 stuck?") answered by an LLM, still as
  `@guppi`. One identity in the room; the boundary is the process, not the account:
  - The daemon keeps the only Matrix token. A message that isn't a command goes to
    `guppi-chat`, a separate process or box, which returns text; the daemon posts
    it. The model never holds the token or launch rights.
  - Its tools are read-only: `/v1/state`, forge reads, `guppi history`. A fresh
    session per thread; metadata only across portfolios.
  - It can propose a command (`pause`, `idea …`), never run one. The daemon posts
    the proposal and runs it only on the operator's confirmation (a reaction or the command
    typed).
  - Its replies are marked as the model's (a reply to the operator's message, tagged), so
    a computed fact and a written answer never look alike.
- Reactions as actions (react to "usage pause" to resume), once the command set
  has settled.

## Build order

1. `pkg/notify`: events, diff, sent state, tests.
2. Matrix sender, `guppi notify test` and `guppi notify send`.
3. Wire into `watch` (subscribe, flush on exit).
4. Commands.
5. systemd unit, `OnFailure`, heartbeat.

## Review, 2026-12-15

Still sound: events from the snapshot, diffing against what was sent, a fixed command
set, decisions on the forge, a later chat model that never holds the token. Out of
date, to change before building:

- **Forges.** GitHub is the main forge now: "the operator's own Forgejo account" is the
  operator's account on the portfolio's forge, and `status/merge` waits on an
  approval there.
- **The operator.** `notify.matrix.operator` becomes the portfolio's `operator`
  (mapped to a Matrix user ID); messages say "the operator", as posted text does.
- **Configuration** goes in `portfolios/<name>.yaml` (phase 2 is done), not the
  policy.
- **Overlap.** Posted text now mentions the operator (`@alice`), so GitHub
  already notifies them of what waits on them there. Notify's own value is what the
  forge can't say: the loop stopped or hung, usage pauses, stale boxes, one place
  across forges, and `idea` from a phone.
- **Private notes.** A "waits on the operator" event links the item's notes when it
  has any.
- **The channel** is undecided: Matrix needs a server; ntfy or Pushover are alerts
  only (no commands). `Notifier` keeps the choice open.

Suggested order: build order steps 1–3 and 5 (events, sender, watch, systemd
backstops) before the self-improvement build; step 4 (commands) after; chat stays
later.

## Built, 2026-12-15

The operator's call: ntfy first, notify before self-improvement, and one interface for every
channel, with Matrix, Slack and Discord supported out of the box: Matrix built now,
Slack and Discord recognized and refused until they are. Where this differs from
the sections above, this wins.

- **Channels.** `notify.Notifier` (`Name`, `Send(ctx, Message) (thread, error)`):
  `Ntfy` (high priority for an alert, low for a notice, the item's link as the
  click action; no threads), `Matrix` (client-server API over HTTP, no SDK:
  `m.text` for an alert, `m.notice` otherwise, one thread per item from its first
  message), `Webhook` for `slack` and `discord`, which returns `ErrNotBuilt`;
  `config check` refuses them so nobody configures a channel that drops everything.
- **Events.** `notify.Diff(sent, snapshot)`, pure: waits on the operator (or its
  reason changed), no longer waits (or left the pipeline), stale, usage pause and
  lift, policy paused and resumed, a pass failing and recovering. "Watch stopped"
  is sent directly, not diffed. Never an issue or PR body.
- **Per channel.** Each channel keeps what it sent in
  `$STATE/notify-<portfolio>-<channel>.json`, so a channel that was down catches up
  alone, and a new channel starts with what waits now. A failed send is logged and
  retried with the next change; it never stops the watch.
- **Detail.** `detail: minimal` leaves item titles out, for a channel on a server
  that isn't the operator's own (ntfy.sh).
- **Configuration** is in `portfolios/<name>.yaml`, tokens by file name under
  `.keys/`:

  ```yaml
  notify:
    quiet_hours: "22:00-07:00"   # alerts sent as notices, except the watch stopping
    timezone: America/Denver
    channels:
      - name: phone
        kind: ntfy
        server: https://ntfy.sh
        topic: guppi-oss-<random>  # unguessable on a public server
        token: ntfy-guppi-token    # optional, for a protected topic
        detail: minimal
      - name: room
        kind: matrix
        homeserver: https://matrix.example
        room: "!abc123:example"
        token: matrix-guppi-token
  ```

- **Watch.** Follows the store, a 2 s settle per burst; sends "the watch exited:
  <error>" when it exits on an error (not on Ctrl-C); writes
  `$STATE/heartbeat-<portfolio>` after each good pass.
- **Commands.** `guppi notify test` (one message per channel, says which took it),
  `guppi notify send [--stopped] TEXT`, `guppi notify heartbeat --max-age 20m`
  (alerts once per silence).
- **Backstops.** `hack/systemd/`: a heartbeat timer, useful however the watch runs,
  and a watch unit with `OnFailure`, for running it under systemd.

Still to build: step 4, the commands back, Matrix first (ntfy can't carry them),
taking `idea`, `pause`/`resume` and the read commands from the operator's Matrix ID
only; then Slack and Discord senders by incoming webhook. A digest to the channels
is a later addition.

## Changed, 2026-12-15 (later)

ntfy is dropped (the operator: chat is the better shape); Matrix is the first channel, on
the operator's Synapse at `https://matrix.example.com`. `guppi notify test`
joins a room the bot was invited to. Commands and replies, for a team, are
`replies.md`.

## Encryption stashed, login, 2026-12-15

End-to-end encryption is stashed (the operator). guppi's room is created with encryption
off; the operator's other rooms keep theirs. A spike showed it works pure Go (mautrix-go
v0.33, `-tags goolm`, modernc SQLite for the key store): about +10 MB and the tag on
every build and test. Taken up again when a team's server isn't its own, with
`guppi notify login` creating the device so its keys and token match, and the
recovery key cross-signing it.

`guppi notify login` logs the bot in once: the password is asked without echo
(or read from standard input), used once and kept nowhere; the access token goes
to the channel's `.keys/` file (0600), and the device the old token belonged to is
logged out.

## Restarts and threads, 2026-12-15

A restart repeated both waiting items: the store is empty until the watch's first
pass ends and fills item by item meanwhile, so the diff saw every item "leave the
pipeline", forgot its thread, and announced it again as new. Now nothing is diffed
before the first full pass (`PassAt`), and a sent item keeps its thread for
`ThreadTTL` (7 days) after its last message, so an item that leaves and comes back
continues its thread; after that a new one starts.
