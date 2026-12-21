# Getting started

guppi works issues and pull requests on GitHub (or a Forgejo) with a small cast of
agents: a PM who triages and plans, a researcher, QA who reproduces and verifies,
a developer who writes the fix, and a reviewer. Each agent runs in its own
discobox and acts on GitHub as its own App. guppi is the dispatcher: it moves the
labels, launches the agents and, if you let it, merges. No model runs in guppi
itself.

This page sets up one **portfolio**, a set of repositories under one owner with
its own policy, in about fifteen minutes. [What guppi touches](what-guppi-touches.md)
lists everything it changes and how to undo each, and [Policy](policy.md) says
what the autonomy settings do.

## What you need

- **guppi**, built from this repository: `make install` puts it in `~/.bin`
  (`PREFIX=/somewhere make install` elsewhere).
- **discobox**, installed and running on this machine, with the Claude
  subscription its boxes run on. Each agent's box gets its GitHub token from a
  discobox secret that guppi creates.
- **`gh`**, logged in as you (`gh auth login`). guppi uses it once, to create the
  private inbox repository.
- **On GitHub**: the user account or organization whose repositories guppi will
  work, and permission to create and install GitHub Apps there (an organization
  owner, or yourself for your own account). Be signed in to it in your browser.

The configuration lives in `~/.config/guppi` (or wherever `--root` or
`GUPPI_ROOT` points). It is yours: a git repository of a few small files over the
agents, skills and roles guppi ships.

## Run the setup

```sh
guppi config init --web
```

A page opens in your browser on 127.0.0.1. The link carries a key and works only
on this machine. Over ssh or a port forward, fix the port and forward it and the
next one, which GitHub sends the browser back to after each App:

```sh
guppi config init --web --port 8765 --no-open   # forward 8765 and 8766
```

### 1. Forge

GitHub is the default. A Forgejo is a link under it: give its host name.

![The forge step](images/setup-1-forge.png)

### 2. Portfolio

First, **Public** (open source) or **Private** (not open source, or anything
else). The answer only picks the suggested name and the starting settings, all of
which you can change; nothing else depends on it, and a GitHub portfolio can be
either. Public suggests `oss` and starts outside PRs on `auto` (below); Private
suggests `private`, starts them on `requested`, and never replies on issues.

The **owner** is the organization or user whose repositories guppi works. Under *More options* is the inbox: a private
repository, `ops-<portfolio>` by default, where guppi files its [run
records](run-records.md) and a digest twice a day.

![The portfolio step](images/setup-2-portfolio.png)

### 3. Who decides

The **operator** authorizes builds, answers the agents' questions and merges.
Just you: your login. A team: a handle for posts (`@acme/leads`), the
**approvers** whose comments, labels and reviews count as decisions, and
optionally the reviewers a PR waiting on a person requests. The last box is how
you want the agents to speak to you, in your words; it goes into every agent's
instructions.

![The who-decides step](images/setup-3-who.png)

### 4. Cast

Keep the plain roles, or give the agents names and voices from a cast: guppi's
own (Bobiverse), The Expanse, The Lord of the Rings, Star Trek: TNG, Firefly,
Discworld, or five names of your own. A character does exactly its role's job,
under its role's rules; only the name and the voice differ, and the agents call
each other by name.

![The cast step](images/setup-4-cast.png)

### 5. Autonomy

How much guppi does without a person: **Careful** (the default: an approver
authorizes every build, a person merges), **Trusted small fixes** (the PM
authorizes small bugs and chores) or **Hands-off** (guppi also merges green,
reviewed PRs). *Adjust* has pull requests from outside the team (each new one
gets a safety read and a review, or only those an approver labels; the
dependency bots left alone), how issues come in, builds at once, the merge
method, the protected paths and the trusted authors. [Policy](policy.md) has the
detail.
Start careful: each of these is a line in the portfolio file, to loosen later.

![The autonomy step](images/setup-5-autonomy.png)

### 6. Review and write

A summary, then **Write it**. guppi writes your files, compiles the agents'
instructions, checks them, and commits them in a new git repository.
Until an App is made, **← Change answers** takes all of it back and returns here.

![The review step](images/setup-6-review.png)

### 7. GitHub Apps

![The Apps step](images/setup-7-apps.png)

The page lists every App it will make, one per agent and one for guppi, with
exactly what each may do and why. Nothing is made until you click **Make them
now**. For each App there are two steps, both on GitHub, each opened in a new tab
from a big button on this page:

1. **Create.** GitHub shows the App's name and permissions, filled in. Click
   *Create GitHub App*. guppi receives and keeps the App's key.
2. **Install.** Pick the owner, choose **Only select repositories**, tick the
   repositories guppi should work, and click *Install*.

**The repositories you tick are the scope.** guppi works exactly the repositories
its own App is installed on; give every App the same ones. Start with one or two.
Installing on more later widens it.

App names are unique across GitHub and at most 34 characters. If one is taken,
open *App names* and add a prefix or a suffix (`kl-naomi-acme`).

After the Apps, guppi creates the inbox, the agents' secrets in discobox and its
labels on every repository in scope, commits, and runs `guppi doctor`. Add the
inbox to each App's installation once it exists. *Skip for now* gives you the
command to do all of this later: `guppi --portfolio oss setup github`.

## Without the browser

Every answer is a flag:

```sh
guppi --portfolio oss config init --starter --kind public --owner acme --operator alice \
  --cast tng --policy careful --voice "Be terse. Lead with the answer."
guppi --portfolio oss setup github          # the Apps, then inbox, secrets, labels, doctor
```

`guppi config init --help` and `guppi setup github --help` list the rest
(`--names`, `--intake`, `--community`, `--community-ignore`, `--prefix`, `--dry-run`, ...). `guppi setup skill`
installs a Claude Code skill that walks you through the same questions.

To change how an agent does its job, add your own skills or drop the shipped
ones, see [Skills](skills.md).

## Start it

```sh
guppi --portfolio oss doctor     # what's left, if anything
guppi --portfolio oss watch      # the dispatcher; leave it running
guppi --portfolio oss tui        # or `web`: what it's doing
```

Then label one small issue `status/triage`. The PM triages it and writes a plan;
under Careful, comment `build` on it to authorize the build. The agents take it
from there to a pull request waiting for you. [Labels and
commands](labels.md) lists every label and command, and what each one triggers;
`status/triage` is for issues, and an outside PR takes `review/requested` instead.

To stop everything new from launching at once: `guppi --portfolio oss pause`.
