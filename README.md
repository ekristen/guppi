# guppi

guppi works the issues and pull requests on your repositories with a small cast of
AI agents, and keeps a person in charge of what matters. A PM triages and plans, a
researcher digs, QA reproduces and verifies, a developer writes the fix, and a
reviewer reviews it. Each agent runs in its own discobox sandbox and acts on the
forge (GitHub, or a Forgejo) as its own account, allowed only what its job needs.

guppi itself is the dispatcher, and deterministic: no model runs in it. It reads
the `status/*` labels, launches the agent that holds each stage, turns their
verdicts into label moves, runs the merge gate, keeps within your Claude
subscription's limits, and files a record of every run. Anything outside its rules
goes to the PM, and anything the policy doesn't allow goes to you.

> **Looking for the old guppi?** The tmux tool ("all tmux sessions, all agents, one
> interface", releases up to v0.1.3-beta.2) has moved to
> [ekristen/guppi-tmux](https://github.com/ekristen/guppi-tmux). This repository is
> the dispatcher that replaced it.

## Start here

- **[Getting started](docs/getting-started.md):** set up a portfolio in a browser
  wizard (`guppi config init --web`), about fifteen minutes.
- **[What guppi touches](docs/what-guppi-touches.md):** every App, permission,
  label and secret it creates, and how to undo each.
- **[Policy](docs/policy.md):** how much it does on its own, from Careful to
  Hands-off, and how to loosen it over time.

```sh
make install                          # guppi into ~/.bin
guppi config init --web               # the setup wizard
guppi --portfolio oss watch           # the dispatcher
guppi --portfolio oss tui             # what it's doing (or: web)
```

## How it works

Work moves through labels on the issue, and each status has one holder:

```
triage ──▶ backlog ──▶ implement ──▶ review ──▶ qa ──▶ merge ──▶ done
 the PM    authorized   developer    reviewer   QA     a person,
           by you or               ◀── sent back ──┘   or guppi's gate
           the PM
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
most.

The dispatcher's whole job is the table between those labels: whom to launch,
when, on which model, and what a verdict means. Your decisions are ordinary forge
actions: a comment (`build`), a label, a review, a merge.

- A **portfolio** is a set of repositories under one owner, with its own policy,
  in `portfolios/<name>.yaml`. Its repositories are the ones its own App (or
  machine user) is installed on.
- A **persona** is an agent: its identity, voice, rules and skills, compiled into
  the instructions its box gets. guppi ships five role personas and its own
  characters, and setup can name yours from a cast.
- The **inbox** is a private repository per portfolio, where guppi files run
  records and a weekly digest.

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

## Install

Download a release from
[GitHub releases](https://github.com/ekristen/guppi/releases) (Linux and macOS,
amd64 and arm64; the macOS binaries are signed and notarized), or build it with
`make install`. Every file is signed with Sigstore; to check one:

```sh
cosign verify-blob guppi-vX.Y.Z-linux-amd64.tar.gz \
  --bundle guppi-vX.Y.Z-linux-amd64.tar.gz.sigstore.json \
  --certificate-identity-regexp '^https://github.com/ekristen/guppi/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Releases go through [release-please](https://github.com/googleapis/release-please):
it keeps an open release PR that collects what's been merged to `main` (the next
version, from the conventional commits, and the changelog). Merging that PR tags
the release, and goreleaser builds and signs the binaries for it.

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
