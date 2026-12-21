# Design: capacity windows, per account

Built 2026-12-14 (`pkg/policy/capacity.go`). The operator's ask: during the day use up to X%
of the 5h window, overnight (say 01:00–05:00) up to Z%, and stop at Y% of the 7d
window depending on how far into the week it is; the weekly rules hold in every
window; and the rules belong to an account, so that more than one account (an
enterprise seat, an API key) can each have their own.

## Layers

`policy/usage.json` keeps its `launch` and `pause` blocks. They are the **global**
limits, and with no `accounts` key nothing changes.

```json
"accounts": {
  "max": {
    "kind": "subscription",
    "timezone": "America/Denver",
    "launch": {"max_5h": 0.60},
    "windows": [
      {"name": "night", "from": "01:00", "to": "05:00",
       "launch": {"max_5h": 0.90, "max_running": 4}, "pause": {"max_5h": 0.95}}
    ],
    "weekly_curve": [{"day": 0, "max_7d": 0.10}, {"day": 3.5, "max_7d": 0.40}, {"day": 7, "max_7d": 0.70}]
  }
},
"default_account": "max",
"portfolio_accounts": {"private": "max"},
"persona_accounts": {}
```

For a box, the limits are, each layer overriding only the fields it sets:

1. the global `launch` and `pause`;
2. the box's **account** (`persona_accounts`, else `portfolio_accounts`, else
   `default_account`) and its own `launch` and `pause`;
3. the account's **time window** in force, the first whose `from`–`to` (account time
   zone, `to` exclusive, crossing midnight when `to` ≤ `from`) holds the clock. A
   window may set `launch.max_5h`, `launch.max_running` and `pause.max_5h` only.

**A window that would spill into the day.** A 5h window started at 04:00 runs to
09:00: night limits would spend what the operator needs in the morning. A window's optional
`reset_by` (HH:MM) holds it back: it applies only while the 5h window in progress
resets by the next `reset_by`, and when none is in progress, one starting now (so
resetting five hours out) has to. Held back, the account's own limits apply and the
status lines say `window night held`. With `from 23:00`, `to 06:00`, `reset_by
08:00`, the night limits run until about 03:00 for a new 5h window, and longer for
one already in progress that resets in time.

**The weekly rules hold in every window**: a window can't set `weekly_share`,
`pause.max_7d` or a curve (the check refuses it).

**The weekly curve** replaces the straight pace line (`weekly_share` spread over the
week, a day ahead): the 7d launch limit is read off the curve at the days elapsed
in the 7d window (from its reset time), interpolated between points and held flat
past the ends. Every point must be below the account's `pause.max_7d`.

## Where it applies

`Usage.Resolve(persona, portfolio, now)` returns the budget with the effective
limits and where they came from (`In`: account, window, curve). Everything reads
limits through it: the launch gate (per persona), the pause watch, the watch loop's
`max_running` (re-read every pass, so a window can widen or narrow it), the daemon's
budget panel and TUI (which window is in force), and `guppi usage status
[--persona P]`, which prints the limits and their source. A gate refusal names the
account and window: `5h window at 72% (launch limit 60%, ...) [account max]`.

A broken capacity setting is refused at load: every launch is refused with the
reason (`guppi config check` lists it too) rather than run under limits nobody
meant.

## Accounts: what is and isn't built

- **subscription** is the only kind. Its utilization comes from Anthropic's
  rate-limit headers, which are **account-wide**: the operator's own interactive use counts
  against the same windows, whatever the agents do.
- **api** and **enterprise** are reserved and refused. An API key reports no 5h/7d
  utilization; its budget would be spend or tokens per day from the ledger, a
  different gate.
- **More than one account** works for the limits today, but the *readings* don't
  yet know which account a call was on: `LatestReading` takes the newest call from
  any box. Telling them apart needs the account bound at launch (which Claude
  credential the box gets) and a box tag (`account=NAME`), so the gate reads only
  that account's boxes' calls. That comes with the second account.
