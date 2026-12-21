# Design: guppi builds a box per portfolio and runs inside it (optional)

Status: exploration, 2026-12-15. Nothing here is decided. It reopens the roadmap's
box move (dropped 2026-12-14 "unless a reason returns") as an **opt-in mode**, not
a migration: `guppi watch` on the host stays the default and keeps working exactly
as it does.

## The idea

```
guppi box up --portfolio lab      # build (or rebuild) the lab's guppi box
guppi box status|logs|tui|down --portfolio lab
```

`box up` creates one discobox per portfolio (`guppi-lab`, later `guppi-oss`,
`guppi-private`) and starts `guppi watch --portfolio <name>` in it as a declared
service. Inside, guppi does what it does on the host: polls the forge, launches
persona boxes (now as the guppi box's children), gates merges, keeps the ledger.
The operator's host keeps only the `guppi` binary, the configuration repository and the
console.

## Why it might be worth it (the reason that could return)

1. **Credentials only as secrets.** On the host, `~/.config/guppi/.keys/` holds
   guppi's and the merge gate's real tokens in files any process of the operator's can read,
   and with a GitHub portfolio it will hold an App key too. In a box they are
   discobox secrets: guppi sees sentinels, the pool proxy swaps them on the routes
   the binding allows. Installation tokens fall out of the same mechanism once the
   `github-app` renewal exists.
2. **The portfolio split, enforced.** The portfolios split OSS and private work by trust boundary. Today that's one host process per portfolio with every
   portfolio's keys in one `.keys/`. A box per portfolio holds only its own
   portfolio's secrets: a bug or a hostile issue body steering the OSS daemon can't
   reach the private portfolio's token, because the box doesn't have one.
3. **A pinned, audited dispatcher.** The box's source is `guppi-config` at a
   commit, so `config=<sha>` stops being a tag guppi writes and becomes what the box
   was cut from. A config change reaches the daemon only by `box up` (a rebuild) or
   an explicit pull, never by an edit on the host. Its own egress is in the proxy
   audit like any box's.
4. **The host stops mattering.** The roadmap's other named reason: the same
   command brings a portfolio's dispatcher up on a discobox server that isn't
   the operator's laptop.

Reasons it may still not be worth it: the host mode works, the lab is one
portfolio, and several pieces below need discobox changes or verification first.
That's why it is optional.

## What `guppi box up` does

1. **Compile and check** the portfolio on the host, as `watch` does at start. A
   failing check builds no box.
2. **Secrets.** Make sure the portfolio's dispatcher secrets exist as project
   secrets (`<forge>-guppi`, `<forge>-merge-gate`, later the App's), routed only to
   the portfolio's forge API host. Persona secrets already are project secrets;
   nothing changes for them. First run imports from `.keys/` once and says so;
   afterwards `.keys/` is not read in box mode.
3. **Create the box:**
   - source: the `guppi-config` repository at the commit just checked
     (`--git-credentials=secret:<guppi's forge secret>`), so the box holds the
     configuration, not a copy of the host's working tree;
   - `--discobox-api` (ADR 790): a person approves API access once, in the console;
   - bindings: only this portfolio's dispatcher secrets, `--as` the env names guppi
     reads in box mode (below);
   - the `guppi` binary: copied in after create (`discobox cp`, linux build from
     `make`), or shipped as a declared tool (ADR 0125). The first is enough to try;
   - a declared service (`.discobox/services/guppi-watch`, ADR 0070) that runs
     `guppi watch --portfolio <name>`, so it starts on boot and restarts with the
     box. It lives in a generated overlay, not in `guppi-config` itself, so the
     config repository stays only configuration;
   - tags `guppi=dispatcher`, `portfolio=<name>`, `config=<sha>`; no harness (a
     shell), since no model runs in this box (it holds launch rights).
4. **Delegation.** Ask once for the lead delegation that lets the box bind persona
   secrets to its children (ADR 26-11-04-389): exactly the secrets the portfolio's
   stage map names, with their policy files. The operator approves it once per portfolio;
   it's the box-native form of "only this portfolio's personas".
5. **Hand over.** Stop the host's `watch` for that portfolio (the lock says which),
   copy the state over (below), start the service, wait for its first pass.

`box up` on a box that exists rebuilds it: new box at the new commit, state moved,
old box archived after the new one's first clean pass. Running children stay
where they are (see open questions).

## What changes inside guppi

Small, and only behind one switch (`GUPPI_MODE=box`, set by the box):

- **Tokens** come from env (`GUPPI_TOKEN_<ACCOUNT>`, sentinels) instead of
  `.keys/<kind>-<who>-token`. The forge clients already take a token per account;
  this is a different source for it.
- **Launches** are unchanged: `discobox run` from inside the box goes through the
  box's API access, and the persona box becomes a child. The signing-key bind
  after create goes through the delegation instead of the operator's own rights.
- **Config** is read from the box's checkout; `watch` stops recompiling on input
  change (the checkout doesn't change under it), and `config=<sha>` is the source
  commit.
- **State** (`boxes.jsonl`, `usage.jsonl`, `intake.jsonl`, the lock) lives in the
  box's `$XDG_STATE_HOME`. No sharing with the Python scripts in box mode.

## The TUI and the operator's terminal

This answers an open question in roadmap item 2 (how a host TUI reaches a daemon in
a box): it doesn't. The TUI runs **in the box**, against the same unix socket, and
the operator reaches it with `guppi box tui --portfolio lab`, which is `discobox exec
guppi-lab -- guppi tui`. Pause/resume work unchanged. One terminal per portfolio
is what the TUI design already wanted.

## Open questions, in the order they'd block a first try

1. **The usage gate reads other boxes' audit.** The gate and the run report read
   the pool proxy's audit of every persona box. A sandbox reads only its own egress
   audit (ADR 26-10-02-678); `auditread` is a pool-agent scope. Does a lead read
   its children's rows, or ADR 26-12-01-953's per-box token totals? If not, this is
   an upstream ADR, and it's the gap the 2026-12-06 notes already suspected.
   Unverified; the first thing to test.
2. **Children when the lead is archived.** A rebuild archives the old guppi box.
   What happens to its running children: archived with it, orphaned, or reparented?
   `discobox release` before archive and `adopt` from the new box may be the
   answer, at one approval per child, which is too many.
3. **Can a delegation name policy files per binding?** guppi binds each persona's
   forge secret with `policy=roles/<role>.json,owner=…,repo=…,issue=…`. ADR 389
   says a lead binds "within its delegation"; whether that covers the policy
   parameters per item needs reading the code.
4. **State across rebuilds.** Most state rebuilds from the forge and box tags, but
   the usage ledger and intake counts don't. Copy them box to box (`discobox cp`),
   or move them to the portfolio's inbox repository. Copy first.
5. **The merge.** guppi merges as itself (2026-12-15): no merge-gate account. On
   GitHub its everyday token can't write code; each merge mints a token for one
   repository's contents and revokes it after the PUT. A separate merge box was
   weighed and dropped: guppi holds the App key either way, so a box adds no reach
   limit, and a shared discobox secret would race between concurrent merges.
6. **Templates (roadmap item 3).** If launch templates land, `guppi box up` is
   one more template (`guppi-dispatcher`, params: portfolio, commit) and the
   persona launches inside it become template runs, which needs neither the
   per-binding delegation (3) nor raw `discobox run`. Box mode and templates point
   the same way; templates first would make box mode smaller.

## A first try, if the operator wants one

On the lab, with the host's `watch` paused rather than stopped:

1. `guppi box up --portfolio lab --dry-run`: print the secrets, bindings, source
   and service it would create. No box.
2. Create it with `watch --once --dry-run` as the service: proves the API access,
   sentinels against the forge's API, and reading the config from the checkout.
3. Answer open question 1 with one real child launch and a `usage status` from
   inside. If the audit can't be read, stop there: that's the ADR to write.
