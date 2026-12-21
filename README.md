# guppi

[![release](https://img.shields.io/github/v/release/ekristen/guppi)](https://github.com/ekristen/guppi/releases)
[![tests](https://github.com/ekristen/guppi/actions/workflows/tests.yml/badge.svg)](https://github.com/ekristen/guppi/actions/workflows/tests.yml)
[![license](https://img.shields.io/github/license/ekristen/guppi)](LICENSE)

**A small team of AI agents that works your issues and pull requests, with you in
charge.** A PM triages and plans, a researcher digs, QA reproduces and verifies, a
developer writes the fix, and a reviewer reviews it. Each agent runs in its own
sandbox and acts on GitHub (or a Forgejo) as its own account. guppi is the
dispatcher between them: it moves the work along, and stops for you wherever your
policy says to.

![guppi web: a shift on the board](docs/images/web-shift.png)

> [!IMPORTANT]
> **guppi runs its agents in [discobox](https://discobox.ai), and only in discobox,
> for now.** Every agent is a discobox box, and discobox holds each agent's
> credentials. Launches that check out a repository also need discobox's
> `--git-credentials=secret:NAME`, proposed upstream in
> [discobox-ai/discobox#2698](https://github.com/discobox-ai/discobox/pull/2698);
> until that lands, they need a discobox built with it
> ([ekristen/discobox `fork-main`](https://github.com/ekristen/discobox/tree/fork-main)).

## Why guppi

- **The work happens where your team already looks.** Agents take issues by label,
  open pull requests, review them and comment, all on the forge. There's no chat
  window to babysit, and everything they do is in the issue's history.
- **You decide what matters.** Nothing is built until you (or the PM, if you let
  it) authorize it, and nothing merges unless you merge it or your policy lets
  guppi's merge gate do it. Policy goes from *Careful* to *Hands-off*, one setting
  at a time.
- **Each agent can do only its own job.** Every agent is a separate GitHub App with
  only the permissions its role needs, in its own sandbox. The reviewer can't
  push, the developer can't merge, and the researcher can't touch code.
- **The author never approves its own work.** A change goes from the developer to
  a reviewer and then to QA, and either can send it back, a few rounds at most.
- **No model in the dispatcher.** guppi itself is deterministic: the same labels
  always give the same next move.
- **Every run leaves a record.** Which agents worked an item, what each cost, and
  which decisions a person made, filed in a private inbox repository, with a
  digest twice a day ([below](#every-run-leaves-a-record)).
- **It stays inside your Claude subscription.** guppi watches the 5-hour and 7-day
  windows, stops launching past one line and pauses boxes past another.
- **It's careful with strangers.** Pull requests from outside the team get a
  safety read, and no agent runs on one until someone you trust asks for it.
  Dependency bots can be left out.
- **It sets up in about fifteen minutes.** A browser wizard makes the GitHub Apps,
  the labels, the secrets and the inbox, and [lists everything it
  touches](docs/what-guppi-touches.md), with how to undo each.

## Every run leaves a record

When an item is done, guppi files a **run record** for it in the portfolio's
private inbox: every box that worked on it, what each cost against your Claude
subscription, the issues filed along the way, and each decision a person made.
guppi builds it from what it can check (the boxes, the discobox proxy's log of
their requests, the issue's timeline), not from what the agents say about
themselves. Trimmed, from a real run with the names changed:

> **Run record: acme/widget#1137**: Migrate RDS Instance to AWS SDK V2
>
> | started | persona | stage | event | box |
> |---|---|---|---|---|
> | 12-18 14:01 | khan | pm | triage | `sbx_wvzr3a92bdc2v3nn` |
> | 12-18 14:04 | khan | pm | answer | `sbx_4jvmyt5e40mnm7j8` |
> | 12-18 14:06 | bob | implement |  | `sbx_hj06f2msz88zkscq` |
> | 12-18 14:38 | garfield | review |  | `sbx_cxy6075v2pe8vp8f` |
> | 12-18 14:41 | mulder | qa |  | `sbx_btwzthfverja0jnk` |
>
> 5 boxes, 118 requests: 8.4k input, 82.4k output, 9.58M cache read, 495.3k cache write tokens.
> Windows: 5h +4% (22%→26%), 7d +0% (16%→16%).
>
> **Decisions**
> - 12-18 14:00 status/triage by alice
> - 12-18 14:05 status/implement by alice (`approve`)
> - 12-18 14:53 merged on alice's approval

[Run records](docs/run-records.md) has the whole record, what each part means, the
agents' private notes, and the digest.

## How the pieces fit

```mermaid
flowchart LR
    you(["You"])
    usage["Claude subscription<br/>usage windows"]
    guppi["guppi watch<br/>the dispatcher, no model"]
    subgraph forge["GitHub or Forgejo"]
        direction TB
        issues["issues and pull requests<br/>status/* labels"]
        inbox["inbox repository<br/>run records · digest"]
    end
    subgraph discobox["discobox"]
        agents["one box per stage:<br/>PM · Researcher · QA<br/>Developer · Reviewer"]
    end
    you -- "labels, comments,<br/>reviews, merges" --> issues
    usage -. "launch gate" .-> guppi
    guppi -- "reads and moves labels,<br/>runs the merge gate" --> issues
    guppi -- "launches" --> agents
    guppi -- "files" --> inbox
    agents -- "each as its own App:<br/>comments, commits, PRs, reviews" --> issues
```

## Get started

Download a release from [GitHub releases](https://github.com/ekristen/guppi/releases)
(Linux and macOS, amd64 and arm64), or build it with `make install`. You also need
discobox running on the same machine with a Claude subscription, `gh` logged in,
and permission to create GitHub Apps on the account or organization whose
repositories guppi will work.

```sh
guppi config init --web               # the setup wizard, in your browser
guppi --portfolio oss doctor          # what's left before it can run
guppi --portfolio oss watch           # the dispatcher
guppi --portfolio oss web             # watch it work (or: tui)
```

- **[Getting started](docs/getting-started.md):** the wizard, step by step.
- **[What guppi touches](docs/what-guppi-touches.md):** every App, permission,
  label and secret it creates, and how to undo each.
- **[Labels and commands](docs/labels.md):** what every label means, what it
  triggers, and the one-word comments you steer it with.
- **[Policy](docs/policy.md):** how much it does on its own, and how to loosen it
  over time.
- **[Run records](docs/run-records.md):** what guppi files for every item, and
  the digest.
- **[Skills](docs/skills.md):** add your own, or change the ones guppi ships.

> **Looking for the old guppi?** The tmux tool ("all tmux sessions, all agents, one
> interface", releases up to v0.1.3-beta.2) has moved to
> [ekristen/guppi-tmux](https://github.com/ekristen/guppi-tmux).

## How it works

Work moves through labels on the issue, and each status has one holder:

```mermaid
flowchart LR
    triage["triage<br/><i>the PM</i>"] --> backlog["backlog<br/><i>authorized by you<br/>or the PM</i>"]
    backlog --> implement["implement<br/><i>developer</i>"]
    implement --> review["review<br/><i>reviewer</i>"]
    review --> qa["qa<br/><i>QA</i>"]
    qa --> merge["merge<br/><i>you, or guppi's gate</i>"]
    merge --> done["done"]
    review -. "sent back" .-> implement
    qa -. "sent back" .-> implement
```

Around that line:

- **Plans.** `status/requested` asks the PM for a plan, `status/research` sends one
  question to the researcher on the way, and `status/drafted` waits for you to
  approve or decline it.
- **Bug reports from strangers.** These go to `status/repro`, where QA reproduces
  them first.
- **Everything else.** `status/blocked`, `status/split` (tracked as child issues)
  and `status/declined`, plus `needs/*` labels for what an item waits on.

A send-back from review or QA returns the item to the developer, a few rounds at
most. [Labels and commands](docs/labels.md) has every label, what it triggers, and
what you do to move an item.

The dispatcher's whole job is the table between those labels: whom to launch,
when, on which model, and what a verdict means. Your decisions are ordinary forge
actions: a comment (`build`), a label, a review, a merge.

- A **portfolio** is a set of repositories under one owner, with its own policy,
  in `portfolios/<name>.yaml`. Its repositories are the ones its own App (or
  machine user) is installed on.
- A **persona** is an agent: its identity, voice, rules and skills, compiled into
  the instructions its box gets. guppi ships five role personas and its own
  characters, and setup can name yours from a cast.
- The **inbox** is a private repository per portfolio, where guppi files [run
  records](docs/run-records.md) and a digest twice a day.

## Configuration

Everything guppi reads lives in one directory, a git repository of your own:
`~/.config/guppi`, unless `--root` or `GUPPI_ROOT` names another.

```
portfolios/<name>.yaml   a portfolio: owner, operator, stages, policy
personas/<name>/         your personas: persona.yaml (identity), any prose you override
forges/                  the forges you work on
usage.json               the Claude subscription budget
.keys/                   App keys and tokens (0600, never committed)
```

It holds only your own files. The personas, skills and roles guppi ships are
embedded in the binary, and yours layer over them. Three commands work on it:
- `guppi config check` checks the whole configuration.
- `guppi personas compile` builds what each agent gets into the cache
  (`~/.cache/guppi`, or `GUPPI_CACHE`).
- `guppi config diff` shows what an edit changes for each persona.

One process runs one portfolio. Pass `--portfolio NAME` (or set
`GUPPI_PORTFOLIO`) to every command; the default is `lab`.

## Commands

| Command | What it does |
|---|---|
| **Setup** | |
| `config init --web` / `--starter` | write a new configuration, from the wizard or from flags |
| `setup github` | create the GitHub Apps, then the inbox, secrets and labels |
| `setup skill` | install a Claude Code skill that walks someone through setup |
| `config check`, `config diff`, `config show` | check, compare and inspect the configuration |
| `personas compile` | build the personas; to change a shipped persona or skill, see [docs/skills.md](docs/skills.md) |
| `doctor` | check the portfolio can run: tokens, reach, repositories, inbox, labels |
| `labels [--apply]`, `secrets [--fix]` | the labels on each repository; the agents' discobox secrets |
| **Running** | |
| `watch` | the dispatcher loop, with the control API (`--once`, `--items`, `--usage-watch`) |
| `pause`, `resume` | stop and restart new launches |
| `tui`, `web`, `state` | the dashboard in a terminal or a browser; the picture once |
| `notify` | the operator's notify channels (Matrix) |
| **One item, by hand** | |
| `status ISSUE`, `history ISSUE` | what the item is and what would happen next; its way so far |
| `transcribe`, `claim`, `release`, `launch`, `drive` | the dispatcher's moves, one at a time |
| `gate ISSUE [-n]` | run the merge gate's checks, and merge |
| `record`, `digest`, `intake` | run records; the digest; outside PRs and new issues |
| **Budget** | |
| `usage status\|gate\|watch\|run\|runs` | the Claude subscription: readings, the launch gate, pausing boxes |
| `token WHO` | a fresh App installation token (discobox's refresh command) |

`guppi COMMAND --help` has the rest. Exit code 3 means the usage gate said "not
now".

## The dashboard

`guppi watch` serves a control API on a unix socket in the state directory:
`guppi-<portfolio>.sock`, mode 0600, or wherever `GUPPI_SOCKET` points.
- `GET /v1/state` and `GET /v1/events` (server-sent events) are read only.
- `POST /v1/pause` and `/v1/resume` are its only writes.

`guppi tui` reads it and shows:

- **A header:** the policy (with a PAUSED badge), the 5-hour and 7-day usage
  windows as gauges, the launch gate, and the box slots against the cap.
- **Board:** the items, grouped so what needs you comes first. Each shows its
  pipeline track (passed, sent back, where it stands now) and who has held it for
  how long. **Enter** opens an item's history, stage by stage.
- **Waiting on you**, **Boxes** and **Log**.
- **Shift:** the items in seven columns from Triage to Done, with the box slots
  and the shift's totals.

It shows the pipeline, not the boxes; for a box it prints `discobox attach <box>`.
Decisions stay on the forge, and the TUI's one action is pause and resume.
- In Rex, it reports each item through the Program Status Protocol (OSC 7501), so
  tabs show what needs you. `--no-rex` turns that off.
- `--demo` shows a made-up pipeline with no daemon.

### In a browser

`guppi web` serves the Shift view as a page, live from the same socket, on
`127.0.0.1:7777` by default.
- **Where it listens:** `--listen tailscale` serves on this machine's tailnet
  address instead. Repeat `--listen` for both.
- **Which names it answers:** only requests addressed to a loopback name or this
  machine's tailnet names, which defends against DNS rebinding. `--allow-host
  NAME` adds a name that a port forward presents.
- **Writes:** it's read-only unless started with `--allow-writes`, and even then a
  pause must carry an `X-Guppi-Write` header.
- **Demo:** `guppi web --demo` plays a made-up shift with no daemon.

## State

guppi keeps what it knows between runs in `$XDG_STATE_HOME/guppi`, which
defaults to `~/.local/state/guppi`: the box log, the usage ledger, the watch lock
and the control socket. `GUPPI_STATE` moves the box log. Only one watch runs at a
time. `hack/systemd` has units for running the watch as a service.

## Verifying a release

Every release file is signed with Sigstore, and the macOS binaries are signed and
notarized. To check a download:

```sh
cosign verify-blob guppi-vX.Y.Z-linux-amd64.tar.gz \
  --bundle guppi-vX.Y.Z-linux-amd64.tar.gz.sigstore.json \
  --certificate-identity-regexp '^https://github.com/ekristen/guppi/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Development

```sh
make build     # bin/guppi
make test
make lint      # golangci-lint
make install   # ~/.bin, or PREFIX=...
```

The layout comes from [go-project-template](https://github.com/ekristen/go-project-template):
`main.go` and `pkg/common` (the command registry, version ldflags), urfave/cli v3,
logrus, golangci-lint and goreleaser. The packages:

```
pkg/dispatch    the pipeline: plan, step, launch, merge gate, watch, digest, intake
pkg/portfolio   portfolios/<name>.yaml: owner, stages, identities, grants
pkg/policy      the policy block and usage.json
pkg/persona     the persona compiler and the configuration checks
pkg/defaults    what guppi ships: personas, skills, roles
pkg/starter     a newcomer's configuration, from setup's answers and casts
pkg/setupgh     the GitHub Apps, by GitHub's manifest flow
pkg/setupweb    the setup wizard page
pkg/opskill     the guppi-setup Claude Code skill
pkg/forge       forges/<name>.yaml
pkg/forgeapi    what guppi needs of a forge, whatever its kind
pkg/github      the GitHub client: App tokens, the forge API
pkg/forgejo     the Forgejo client
pkg/discobox    the discobox CLI: boxes, secrets
pkg/usage       the Claude budget: readings, gate, pause watch, run reports
pkg/state       the dispatcher's picture of the pipeline
pkg/api         the control socket, server and client
pkg/tui         the terminal dashboard
pkg/web         guppi web: the embedded page and the loopback proxy
pkg/shift       the shift view's board
pkg/notify      notify channels (Matrix)
pkg/boxlog      the box log
pkg/rex         OSC 7501 records
pkg/config      paths: the configuration, cache, state and socket
pkg/extend      YAML files that extend another
```

Design notes, with the reasoning behind each part, are in [`docs/design/`](docs/design/).

Releases go through [release-please](https://github.com/googleapis/release-please):
it keeps an open release PR that collects what's merged to `main`, with the next
version (from the conventional commits) and the changelog. Merging that PR tags
the release, and goreleaser builds and signs the binaries.

## License

MIT, see [LICENSE](LICENSE).
