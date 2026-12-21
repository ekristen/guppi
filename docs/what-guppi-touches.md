# What guppi touches

Everything setup creates or changes, what each agent may do, and how to undo it.
Nothing here happens before you click **Make them now** in the setup page (or run
`guppi setup github`). `guppi setup github --dry-run` prints it all first.

## On this machine

| What | Where | Undo |
|---|---|---|
| Your configuration: the portfolio, the agents' identities, how you want to be spoken to | `~/.config/guppi` (or `--root`), a git repository | delete the directory |
| Each App's private key | `.keys/<app>.app.pem` in the configuration, mode 0600, ignored by git | delete the file (and the App, below) |
| What guppi compiles from it | `~/.cache/guppi` | delete it; guppi rebuilds it |

The keys never leave this machine. Agents get short-lived tokens made from them
(below).

## On GitHub

### One App per agent, and one for guppi

Each agent acts as its own private GitHub App, so its comments, labels and pull
requests show up as that App's bot (`naomi-acme[bot]`). Each App is allowed only
what its role needs:

| App | Read & write | Read only | Why |
|---|---|---|---|
| PM | Issues | Code, Pull requests, Checks, Commit statuses | triages issues, asks questions, writes the plan; reads code and CI |
| Researcher | Issues | (metadata) | researches issues and writes up what it finds; never reads code |
| QA | Issues | Code, Pull requests, Checks, Commit statuses | reproduces bugs and verifies fixes |
| Developer | Code, Issues, Pull requests | Checks, Commit statuses | pushes branches and opens pull requests; can't merge |
| Reviewer | Issues, Pull requests | Code, Checks, Commit statuses | reviews pull requests |
| guppi | Code, Issues, Pull requests, Workflow files | Actions, Checks, Commit statuses | moves labels, reads CI, merges when the policy allows; workflow files so a merge touching `.github/workflows` goes through |

Every App also reads repository metadata, which GitHub requires. The setup page
lists the same, per App, before anything is made.

**Scope is the installation.** guppi works exactly the repositories its own App is
installed on (minus the inbox). Change the repositories on an App's installation
page to widen or narrow it, and keep every App on the same ones.

**Undo:** uninstall an App from the owner's *Settings → GitHub Apps* (or
*Applications → Installed GitHub Apps* on a user), and delete it from *Developer
settings → GitHub Apps → the App → Advanced*. Delete its key from `.keys/` too.

### Labels, on every repository in scope

guppi works by labels: 30 of them, `status/*` (where an issue is in the
pipeline), `class/*` (bug, chore, feature, ...), `needs/*` (what it waits on), and
a few more (`claimed`, `auto/*`, `review/*`). Setup creates the missing ones on
each repository guppi's App is installed on, and resets the color and description
of any label already there with the same name. Your other labels are left alone.

`guppi labels` shows what it would change; `guppi labels --apply` does it (setup
runs it for you). **Undo:** `gh label delete <name> --repo <owner>/<repo>`. A
label it reset keeps its new color and description.

### The inbox

A private repository, `<owner>/ops-<portfolio>` by default, where guppi files a
[record of each run](run-records.md) and the digest. Setup creates it with `gh`, as you,
if it doesn't exist. Add it to every App's installation.
**Undo:** `gh repo delete <owner>/ops-<portfolio>`.

### What the agents do from then on

As their own bots: comment on issues, add and remove labels, push branches
(the developer), open pull requests (the developer), review them (the reviewer).
guppi merges only when the policy says so; see [Policy](policy.md). No change
that touches a protected path is authorized or merged without a person.

## In discobox

One secret per agent, `<agent>-github`, which is how the agent's box gets a GitHub
token. The token:

- works only for `api.github.com` and `github.com/<owner>/**`;
- lasts an hour; discobox asks for a new one every 50 minutes by running
  `guppi token <agent>` on this machine, which mints it from the App's key.

discobox holds the tokens, never the keys. Setup creates the secrets with
`guppi secrets --fix`, which also corrects one that drifts, and needs discobox
running: the setup page checks that it answers. `guppi secrets` (no `--fix`) checks
them. **Undo:** `discobox secret rm <agent>-github`.

## Removing all of it

1. `guppi pause`, and stop `guppi watch`.
2. Uninstall and delete each App on GitHub.
3. `discobox secret rm` each `<agent>-github`.
4. `gh repo delete` the inbox, if you don't want the records.
5. Delete the labels if you don't want them (`gh label delete`).
6. Delete `~/.config/guppi` and `~/.cache/guppi`.
