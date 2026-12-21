# Design: a quick start, without building the personas by hand

Status: proposed, 2026-12-15. Nothing here is built. The manifest flow is
GitHub's, documented; what the docs leave open is in "The manifest flow, checked". It adds two commands
(`config init --starter`, `setup github`) and a guide; it changes nothing about how
the pipeline runs or what the check refuses.

## Why

Starting a GitHub portfolio today means, for each persona and the dispatcher:
create a GitHub App by hand and tick its permissions, download its key, install it
on the owner, look up its `[bot]` user ID for the noreply git email, write the
identity block in `persona.yaml`, and create the discobox secret its boxes hold.
That's seven Apps for the `oss` roster. On top of that come the inbox repository,
the labels, the portfolio and its policy, and a configuration copied from
someone else's (`config init --from`), which nobody else has.

guppi already does the end of it: `guppi secrets --fix` creates and corrects the
App secrets, `guppi labels --apply` creates the labels, and `guppi doctor` checks
every token, reach, repository and label. What's missing is the start: a
configuration to begin from, and the Apps.

## What doesn't change: one account per persona

The obvious shortcut, one account for every stage, is the one this design keeps
out. The pipeline's checks are checks of provenance:

- `portfolio.Load` refuses two personas with one login, and a dispatcher login
  that is a persona's (`pkg/portfolio/portfolio.go`).
- `Roster.Owns` accepts a verdict only from the stage's persona: a review from the
  reviewer, a completion report from the developer, an authorization from the PM.
- The merge gate's check 4 wants `auto/authorized` added by the PM, and check 7 the
  PR's author in `merge.authors`.

With one shared account each of those passes for anyone, and the gate stops
meaning anything. So the quick start keeps separate identities and makes each one
cost two clicks.

## The quick start, as the guide will read

```sh
# 0. Prerequisites: discobox (the fork-main build, for pulls with the persona's
#    secret), a Claude subscription, and `gh auth login` as the operator.
make build

# 1. A configuration to start from: personas, skills, roles, a portfolio and its
#    policy, filled in from three answers.
bin/guppi config init --starter --portfolio oss --owner <you> --operator <you>

# 2. The GitHub Apps: one per persona and one for guppi, created, installed and
#    written into the configuration. About two clicks each.
bin/guppi setup github --portfolio oss

# 3. Check it.
bin/guppi doctor

# 4. The first item: an issue in a repository in scope, labeled for intake.
gh issue create -R <you>/<repo> --title "…" --label status/triage

# 5. Run it, and watch it.
bin/guppi watch --portfolio oss
bin/guppi tui
```

Before any of it, `guppi tui --demo` shows the dashboard on a made-up pipeline with
nothing set up.

Each step prints what it changed, so the guide doubles as a checklist, and each can
be run again: it picks up where it stopped.

## Part 1: `guppi config init --starter`

Today `config init` copies from a checkout (`--from`, `pkg/config/initdir.go`).
`--starter` writes an embedded starter configuration instead (`go:embed`, under
`pkg/config/starter/`), into the same `~/.config/guppi`, as a git repository with
the same `.gitignore`, and compiles it.

What it holds:

- `forges/github.yaml`, as seeded today.
- `personas/_shared/` and the starter personas (below), with prose that names no
  one: the operator is "the operator", as posted text already says.
- `skills/`: the ones the starter personas name, and no others.
- `roles/github-*.json` and `roles/labels.json`.
- `portfolios/<name>.yaml` and `policy/<name>.yaml` from templates, filled from
  `--portfolio`, `--owner` and `--operator`. `inbox` defaults to
  `ops-<portfolio>`. The identity fields (`app:`, `account:`, `dispatcher_app`,
  `merge.authors`) are left for part 2 to fill.
- `policy/usage.json` with the starter personas' priorities.

Conservative defaults in the policy: `merge.enabled: false` (the operator merges
until they choose otherwise), `public_replies.enabled: false`, `max_in_flight: 2`,
`authorize.classes: [class/bug, class/chore]`, `trusted_authors` and
`trusted_code` the operator alone.

It refuses a directory that already holds a configuration, as `--from` does.

### The starter roster: three personas and guppi

Four Apps instead of seven. One persona holding several stages is already allowed
(Mulder holds repro and QA), and what the gate relies on survives: the one who
authorizes, the one who writes, the one who checks, and the one who merges are
four logins.

| stage | persona |
|---|---|
| pm, research | khan (no checkout) |
| implement | bob |
| repro, review, qa | garfield |
| merge | guppi, as itself |

Khan takes research so that Bill isn't a fifth App. The two stages must agree on
the checkout (`portfolio.go`, "disagree on checkout"), which is derived from each
stage's role, so Khan's research role and his pm role both have no git route and his
boxes start without one. Garfield gets Mulder's skills (`reproduce-issue`, verification) beside his own.
A full roster is a later `guppi setup github --persona NAME` per persona added, and
a stage line moved.

## Part 2: `guppi setup github`

**Built 2026-12-17** (`pkg/setupgh`, `pkg/commands/setup`). Probed first with
`hack/manifest-probe/probe.py` on a personal account: a `127.0.0.1` redirect is
accepted, the App gets exactly the name asked, the conversion needs no auth and is
single use, the bot user exists at once, and the App comes back uninstalled. As
built, against the plan below:

- Permissions come from the compiled build's roles (`roles/<portfolio>/github-*.json`,
  the persona's and its variants'), route by route; a route with no known
  permission stops the run, so a new route is never granted, or left out, unseen.
  Read routes on a repository add `checks` and `statuses` read for CI status.
  The dispatcher's set is fixed (`setupgh.DispatcherPerms`), adding `actions: read`
  for CI failures.
- The identity written is `account`, `app` and `git_author` only: host, secret,
  env and role are the defaults the build fills.
- A user owner gets a warning to be signed in as that user; an App GitHub makes
  under another account is refused before anything is written (a private App
  installs only on its owner).
- The steps after the Apps run guppi's own commands as subprocesses (`personas
  compile`, `secrets --fix`, `labels --apply`, `doctor`); the inbox is `gh repo
  create --private` when gh is there; the commit adds `personas/` and `portfolios/`
  only (`.keys/` is ignored). `--apps-only` stops after the Apps, `--no-commit`
  skips the commit, `--only` limits the run to some personas, `--suffix` changes
  App names, `--port` fixes the local port (for an ssh forward), `--no-open`
  prints the pages instead of opening them.
- Not done: Bob's login into `merge.authors` (merge is off in a starter; set it
  when turning merge on).

Creates the portfolio's Apps through GitHub's App manifest flow, then runs the
steps guppi already has.

### One App

For each identity without an `app:` (the stage personas, then the dispatcher):

1. **The manifest.** Name `<persona>-<owner>` (or `--name-suffix`), private
   (`public: false`), webhooks off (`hook_attributes.active: false`), and
   `default_permissions` derived from the identity's role: each route in
   `roles/github-<role>.json` maps to the permission it needs (issues, pull
   requests, contents, metadata). The App is never granted more than its discobox
   role lets a box use. The dispatcher's comes from what guppi calls, which the
   forge client knows. Its merge token, minted per merge, needs `contents: write`
   and `workflows: write`, so the App has to have them.
2. **Create.** guppi serves a page on `127.0.0.1:<port>` that posts the manifest
   (a form field `manifest`, the JSON) to
   `https://github.com/settings/apps/new?state=<random>` (or
   `/organizations/<owner>/settings/apps/new?state=…` when the owner is an
   organization), and opens it. The operator clicks **Create**, and GitHub
   redirects back to the local page with a code.
3. **Convert.** `POST /app-manifests/{code}/conversions` (no auth: the code is the
   credential; the whole flow must finish within an hour) returns the App with its
   ID, slug, client ID, client secret and private key (`pem`). guppi writes the key
   to `.keys/<slug>.app.pem` (0600) and keeps neither the client secret nor the
   webhook secret. GitHub echoes `state` on the redirect, and a redirect whose
   `state` isn't guppi's is refused.
4. **The bot user.** `GET /users/<slug>[bot]` gives its ID, for
   `<id>+<slug>[bot]@users.noreply.github.com`.
5. **Write it down,** at once, before the next App: the `identity.github` block in
   `personas/<name>/persona.yaml` (`account`, `app`, `host`, `secret:
   <name>-github`, `env: GH_TOKEN`, `role`, `git_author`), or the portfolio's
   `dispatcher_account` and `dispatcher_app`; for Bob, his login into
   `merge.authors`. A comment beside `app:` names the App, as the hand-written ones
   do.
6. **Install.** Open `https://github.com/apps/<slug>/installations/new`. The
   operator picks the repositories (or all of the owner's), clicks **Install**.
   guppi polls `GET /app/installations` with the App's JWT until it sees one on the
   owner.

An interrupted run resumes: an identity with `app:` and a key is created, one with
an installation is installed, and only what's missing is done.

### Then

7. **The inbox.** `gh repo create <owner>/<inbox> --private`, as the operator, if
   missing. Apps can't create repositories under a user.
8. **Secrets.** `guppi secrets --fix`: each persona's App secret in discobox.
9. **Labels.** `guppi labels --apply` on the inbox and every repository the Apps
   are installed on.
10. **Commit.** One commit in `~/.config/guppi`, "setup github: <portfolio>", so
    the change is a reviewable diff, then `guppi config check` and a compile.
11. **Doctor.** `guppi doctor`, and its exit status is the command's.

`--dry-run` prints each manifest and every file it would write, creating nothing.

### What it never does

- Read or write a token of the operator's beyond `gh`'s, for the inbox repository.
- Touch an App it didn't create: an identity that already has `app:` is left
  alone, even with a missing key (that's `doctor`'s to report).
- Delete anything. Removing an App is the operator's, on GitHub.

## Part 3: a Forgejo quick start (later, optional)

`guppi setup forgejo --local` starts Forgejo in a container, creates the machine
users, their tokens (`forgejo admin user create`, `generate-access-token`), the
owner and inbox, all without a click, and writes a `forges/local.yaml` and a
`local` portfolio. It's the way to try the pipeline end to end without a GitHub
account, on the forge the lab began on. It waits until part 2 is in use: part 2 is
the one people need.

## Order of work

1. `config init --starter`: the embedded configuration and templates. Checked by
   compiling it in a test, with placeholder identities.
2. Role → App permission mapping, as a pure function with a test per role, and a
   `config check` warning when an installed App's permissions exceed its role's.
3. `setup github`: one App end to end (`--persona`), then the loop and resume.
4. The guide, `docs/quickstart.md`, linked from the README, written from a real
   run on a scratch owner.
5. Part 3, if wanted.

## The manifest flow, checked

GitHub documents it ([registering a GitHub App from a
manifest](https://docs.github.com/en/apps/sharing-github-apps/registering-a-github-app-from-a-manifest),
[the conversion endpoint](https://docs.github.com/en/rest/apps/apps#create-a-github-app-from-a-manifest)),
read 2026-12-16:

- a form POST of `manifest` to `/settings/apps/new` (a user) or
  `/organizations/ORG/settings/apps/new`, `state` as a query parameter, echoed
  back on the redirect with a `code`;
- the manifest's `url` is required; `name`, `description`, `public`,
  `redirect_url`, `hook_attributes` (`url` required inside it, `active` defaults to
  true), `default_permissions`, `default_events` and the setup fields are optional;
- `POST /app-manifests/{code}/conversions`, no auth in the docs' example, answers
  201 with the App plus `client_id`, `client_secret`, `webhook_secret` and `pem`;
  all three steps within one hour.

The docs don't say, and `hack/manifest-probe/probe.py` checks on a test account
(not yet run):

- whether `redirect_url` may be `http://127.0.0.1:<port>`;
- what GitHub does to a name (length, characters, taken names);
- whether a code converts only once;
- that `active: false` leaves the App with no webhook;
- that `<slug>[bot]` resolves right after creation, for the git email;
- that the App still needs installing (and that a user-owned one installs on that
  user's repositories without an organization).

## Open questions
- **Starter prose.** Ship the personas with full prose (Bob, Khan and Garfield
  with their names and voices), or with placeholders the operator fills? Full
  prose starts faster; placeholders make it theirs.
- **Where the starter lives.** Embedded in the binary is simplest, but it ages
  with guppi's releases. A `guppi-config-starter` repository (`--starter URL`)
  could move on its own.
- **One stage, several skills.** Garfield holding repro, review and QA puts three
  stages' skills in one box's prompt. Measure whether it hurts verdicts before
  making three the default.
