---
name: guppi-setup
description: Set up guppi for a person or a team, from nothing to a checked configuration with its GitHub Apps made. Use when someone wants to start using guppi, "set up guppi", "configure guppi for my team/org", make guppi's GitHub Apps, or asks how to get guppi running. Interviews them, then runs guppi's own commands, which do every write and every check.
---

# Setting up guppi

guppi dispatches personas (a PM, a researcher, QA, a developer, a reviewer) onto
a forge's issues and PRs, each in its own box. Its configuration is a directory
(`~/.config/guppi` unless `GUPPI_ROOT` or `--root` names another) of the
newcomer's own files layered over what guppi ships.

Your job: ask a few questions, then run guppi's commands. **guppi writes every
file and checks it; you don't.** Never hand-write or edit YAML, JSON or keys under
the configuration. The only text you write yourself is prose: how the operator
wants to be spoken to, which goes in through `--voice`.

## 0. Look first

```bash
guppi --version
ls "${GUPPI_ROOT:-$HOME/.config/guppi}" 2>/dev/null
```

- No `guppi`: stop and say so. Installing it is theirs.
- A configuration already there (`portfolios/`, `personas/`, ...): don't make a
  new one. Run `guppi config check`, show what it says, and go to step 3 if
  they're on GitHub and their Apps aren't made yet. The starter refuses to write
  over a configuration anyway.

If they'd rather click through it, `guppi config init --web` is the same setup
as a step-by-step page on 127.0.0.1 (forge, portfolio, who decides, cast), which
then walks them through making each GitHub App. Offer it once; if they take it,
run it and you're done. Over ssh or a terminal's port forward: `--port 8765
--no-open`, and forward 8765 and 8766.

## 1. The interview

Ask in one message, with a sensible default beside each, and accept short answers.
Don't ask what a default already settles unless they care.

1. **Forge.** GitHub, or a Forgejo (its host name).
2. **Public or private** (`--kind`). Public: open source, anyone can open issues
   and PRs. Private: not open source, or anything else. Say that it only picks
   the suggested portfolio name and the starting settings, which they can
   change; nothing else depends on it, and a GitHub portfolio can be either.
   Default: public.
3. **Owner.** The organization or user whose repositories guppi works.
4. **Who decides.** One person (their login) or a team. For a team: the handle
   posted text should use (`@org/team`) and the **approvers**, the logins whose
   comments, labels and reviews count as decisions. A team handle can't be
   resolved to people, so approvers are required for one. For a team, also ask
   what a session should call them ("the platform leads"): it goes in `--name`.
5. **Reviewers** (optional): whose review a PR that waits on a person's merge
   requests. Default: the approvers.
6. **A cast.** The plain roles (pm, researcher, qa, developer, reviewer), or the
   same jobs with names and voices: `bobiverse` (guppi's own: Khan, Bill, Mulder,
   Bob, Garfield), `expanse`, `lotr`, `tng`, `firefly`, `discworld`, or their own
   five names (`--names pm=...,researcher=...,qa=...,developer=...,reviewer=...`).
   Default: roles. `guppi config init --help` lists the casts.
7. **How they want to be spoken to**, in a sentence or two (or a team's
   conventions). This is the one piece of prose you write: tighten what they
   say, don't embellish it.
8. **How much guppi does on its own** (`--policy`). `careful` (the default, and
   what to recommend first): an approver authorizes every build, a person merges,
   no public replies. `trusted`: the PM authorizes small bugs and chores from
   trusted authors. `hands-off`: as trusted, and guppi merges a PR whose checks
   pass and whose review is clear, and replies on public issues. Say plainly that
   hands-off merges code no person read. Then outside PRs (`--community`): for
   public, `auto` (the default) gives each new PR from someone outside the team a
   safety read and a review, leaving alone the dependency bots
   (`--community-ignore`, default `renovate[bot],dependabot[bot]`); for private,
   `requested` (the default): only a PR an approver labels `review/requested`.
   Either way nothing of an outside PR runs without that label. Only if they ask: `--intake` (label,
   trusted, all with `--intake-per-day`), `--max-in-flight`, `--merge-method`,
   `--protected`, `--trusted-authors`.
9. Only if they bring it up: a portfolio name and the inbox repository (default
   `ops-<portfolio>`, private). Without an answer the portfolio is `private` for
   a private kind, else `oss` on GitHub and `lab` on Forgejo; pass it explicitly
   either way (below), so you know the name every later command needs.

Read the answers back as the command you're about to run, and run it once they
agree.

## 2. Write the configuration

```bash
guppi --portfolio NAME config init --starter \
  --kind public|private --forge github|HOST --owner OWNER --operator HANDLE \
  [--approvers a,b] [--reviewers c] [--name "what a session calls them"] \
  [--cast ID | --names pm=a,researcher=b,qa=c,developer=d,reviewer=e] \
  [--inbox REPO] [--policy careful|trusted|hands-off] [--intake label|trusted|all] \
  [--community auto|requested] [--community-ignore a,b|none] \
  --voice "PROSE"
```

`NAME` is the portfolio (`oss`, `private` or `lab` unless they chose one). Always pass
`--portfolio NAME` to every guppi command after this: without it guppi falls back
to `$GUPPI_PORTFOLIO`, else `lab`, which may not be theirs.

It writes, compiles and checks, then prints next steps; with `--voice` given,
`operator.local.md` is already written and the first step is only the commit. If it refuses, its
message says which answer is wrong: fix that answer with them and run it again.
Don't work around a refusal.

Then make it a git repository, as the printed steps say (`git init`, add,
commit), so every later change is a reviewable diff. The commit uses their git
identity; check `git config user.name` is set first.

The policy it writes is deliberately cautious: policy `mode: off` (an approver
authorizes every build, by commenting `build` or moving the item to
`status/implement`), merging and public replies off. Say so. Loosening it is a
later, deliberate choice, not part of setup.

## 3. GitHub: the Apps

Each persona acts as its own GitHub App, and guppi as one more.

```bash
guppi --portfolio NAME setup github --dry-run
```

Show them only the table at the top (one line per App: its name and the
permissions it gets, derived from what that persona's boxes may do), not the
manifests after it. If they ask why guppi's own App may write contents and
workflows with merging off: it merges once they turn merging on, its everyday
token is capped at reading contents, and each merge mints a token for that one
repository and revokes it. Then:

```bash
guppi --portfolio NAME setup github
```

This one needs them at a browser, signed in to GitHub as the owner (or an owner
of the organization): for each App guppi opens a page, they check the name and
click **Create**, then pick repositories and click **Install**. Tell them that
before you start. It then makes the inbox (with `gh`), the App secrets, the
labels, commits, and runs `doctor`.

- If they're working over ssh, add `--port 8765 --no-open` and have them forward
  the port (`ssh -L 8765:127.0.0.1:8765 ...`) and open the links it prints.
- An App name is taken on GitHub, or a name is over 34 characters: rerun with `--prefix something-` or `--suffix -something` (names are `<prefix><who>-<owner><suffix>`). Ask which they prefer; a short org abbreviation as the prefix reads well.
- It stopped partway: run it again. It picks up where it left off, and never
  makes an App twice for a persona that has one.
- A private App installs only on the account that owns it: if GitHub made it under
  another account, guppi refuses it and says how to delete it.

## 3'. Forgejo

No Apps: one machine user per persona and one for guppi, with access to the owner;
each persona's token a discobox secret `<name>-forgejo`, guppi's in
`.keys/forgejo-guppi-token`; then the private inbox repository; then

```bash
guppi --portfolio NAME doctor
guppi --portfolio NAME labels --apply
```

Making users and tokens is theirs (an admin's). Walk them through it, don't do it.

## 4. Done when

`guppi --portfolio NAME doctor` passes, or every failure left is one they've
chosen to leave. Finish with what to try first: label one small issue
`status/triage` and watch it with `guppi watch` (or `guppi state`).

## Never

- Write or edit the configuration's YAML, JSON or keys yourself. guppi's commands
  write; `guppi config check` judges.
- Turn on merging, public replies, or a policy mode other than `off` during
  setup.
- Read, print or copy anything in `.keys/`.
- Delete an App, a repository or a configuration. Removing things is theirs.
