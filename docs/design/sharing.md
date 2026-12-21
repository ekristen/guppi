# Design: sharing guppi with people who aren't its author

Status: proposed, 2026-12-16. Part 1 (order of work steps 3 and 4) built
2026-12-16 on the `sharing` branch, with the amendments recorded below; the rest
is not built. It builds on the quick start
(`quickstart.md`, also proposed): that design creates the GitHub Apps and a starter
configuration; this one decides what the starter *is*, who "the operator" can be,
and how someone is walked through it.

## Why

The first people to try guppi after its author are coworkers, and they are
skeptical. What they will judge is the first hour: how much they have to read,
write and trust before anything useful happens. Three things make that hour long
today:

1. **There is nothing to start from but someone else's configuration.** Every
   persona, skill and role lives in the author's `~/.config/guppi`. Copying it
   means copying his choices, his products and (until 2026-12-16) his name in
   every file, and then the copy drifts: a persona tree copied once is never synced.
2. **"The operator" is one person.** `operator: "@ekristen"`, one
   `human_reviewer`, `user.md` describing one person, Howard's gate counting "a
   comment from the operator's own account", and about 99 places in guppi's own
   code that say "Erik". A team can't run it without editing all of that.
3. **Setup is a list of decisions with no one to ask.** Forge, owner, repositories,
   who decides, who is trusted, which stages first, then the Apps and secrets.

## What this design does

- **Ships the generic personas, skills and roles inside guppi**, and makes a
  configuration a short list of what is yours: portfolios, forges, keys,
  identities, and any additions or replacements. (Part 1)
- **Lets the operator be a person or a team**, with the people whose decisions
  count named explicitly. (Part 2)
- **Adds a Claude skill that walks someone through setup**, asking the questions
  and running guppi's commands, which do every write. (Part 3)
- **Ships the personas under role names** (`pm`, `developer`, `reviewer`...), with
  the named characters an optional pack. (Part 1, "Names")
- **Offers a smaller first step** than the full pipeline: review only. (Part 4)

Not in scope: other forges' Apps (the quick start's Forgejo part), other agent
harnesses (separate research), and changing what the pipeline checks.

## Part 1: shipped defaults, layered, not copied

Built 2026-12-16 (`pkg/defaults`, `pkg/persona/layer.go`, `names.go`, `shipdiff.go`).
As built:

- The tree is `pkg/defaults/files/`. A role persona's job is `role.md`, a new
  default instruction between `identity.md` and `soul.md`; its `identity.md` is
  one line ("You are {{self}} of this roster"), which a character's `identity.md`
  (who Garfield is) replaces by the same-path rule, and its `soul.md` is a plain
  professional one the character's replaces.
- A shipped `persona.yaml` has no `identity:`; `forge_roles:` says the role (and
  alt roles) an identity on each forge holds, filled in when the configuration's
  identity names none.
- Shipped roles can't know the operator's Forgejo host: they say
  `${forgejo_host}`, which the build fills from the configuration's one Forgejo
  forge.
- The build writes one materialized tree (shipped, then the configuration) that
  the compile, the checks and the snapshot read; the old `local/` directory is
  refused with where its files go.
- `pm` owns the `github-reply` variant and `pm-labels`; `roster.env`'s
  `MULDER_LOGIN` is `QA_LOGIN`; the researcher's first line is `**Research
  findings** — O/R#N` (the dispatcher reads it with or without a name).
- The TUI colors a persona by the stage it works. Demo data keeps the characters.

### What ships

`go:embed` a `defaults/` tree in the guppi binary:

```
defaults/
  personas/<role>/{persona.yaml,identity.md,role.md,soul.md,rules.md[,reply.md]}
  personas/<character>/{persona.yaml,identity.md,soul.md}   # the optional named pack
  personas/_shared/*.md          # pipeline, developer, found-bugs, autonomy, pm-labels, user
  skills/<name>/...
  roles/*.json
```

These are today's `~/.config/guppi` base files, which as of 2026-12-16 name no
person, product, repository or host (the operator's specifics moved to `local/`,
and `config check` warns when a base file names an installation login). Shipped
`persona.yaml` files carry no `identity:`: identities are always the operator's.

Shipping them in the binary, rather than a separate starter repository, keeps the
prose and the compiler at one version. They already depend on each other: the
reply variant, the generated Portfolios section, `pm-labels` being Khan's alone.

### Names: roles by default, characters optional

Decided 2026-12-16: the shipped personas are named for their job. A newcomer's
configuration, stage map, box tags, TUI and posted text say `reviewer`, not
`garfield`.

| shipped persona | stages it holds by default | today's character |
|---|---|---|
| `pm` | pm | Khan |
| `researcher` | research | Bill |
| `developer` | implement | Bob, Howard |
| `reviewer` | review | Garfield |
| `qa` | repro, qa | Mulder |

The role personas carry the whole job: `identity.md`, `rules.md`, the skills, the
variants (`pm`'s reply box), and a plain, professional `soul.md`.

**The named characters are an optional pack, shipped beside them.** Each is a
persona that names the role it plays and adds a voice:

```yaml
# defaults/personas/garfield/persona.yaml
from: reviewer        # every file and setting of the reviewer, then these
description: Garfield, code review...
```

with its own `soul.md` (and an `identity.md` paragraph: who Garfield is), layered by
the same rules as an operator's files. Nothing about the job lives in a character;
a character is a name and a voice.

- **Choosing is staging.** Only staged personas are compiled, so a portfolio that
  stages `reviewer` gets the role persona, and one that stages `garfield` gets the
  character. There is no roster switch. The author's configuration stages the
  characters and keeps its names.
- **`from:` is open to operators too.** Howard becomes the author's own persona,
  `from: developer`, with the compliance gate in his `local.md`, which is what a
  second developer for a second portfolio looks like for anyone.
- **The forge login is the identity's, not the persona's.** A team can stage
  `reviewer` and call its App `acme-review[bot]`; nothing requires the login to
  match the persona name.

What this costs:

- **Prose names stages through placeholders, so the characters' names come
  through** (amended 2026-12-16, replacing "prose names stages, never
  characters": the operator wants "Garfield's attack list", not "the reviewer's",
  where Garfield is staged). Shipped prose, skills and descriptions say `{{pm}}`,
  `{{researcher}}`, `{{developer}}`, `{{reviewer}}`, `{{qa}}` (capitalized,
  `{{Pm}}`, to start a sentence), and `{{self}}`/`{{Self}}` for the persona
  itself. Each is rendered per persona at compile: whoever holds that role's
  stages (pm; research; implement; review; repro and qa) in the portfolios the
  persona holds a stage in. A character is its `display_name:` (default: its
  name, capitalized), a role persona its job ("the reviewer", "QA", "the PM");
  where the portfolios' holders differ, the most common one with the rest named,
  "Bob (Howard in private)". An unknown placeholder fails the compile; an
  all-caps one (`{{OWNER}}`, a template's) is left alone. A test compiles the
  shipped role personas alone and finds no character name in anything they get,
  and another compiles the characters and finds the names.
- **Code keyed on names moves to stages or roles:** `expectedGitHubRoles` and the
  other name-keyed checks in `pkg/persona/validate.go`, the TUI's colour per
  persona (`pkg/tui/view.go:48-54`, which becomes a colour per stage), the demo
  data, and any `khan`-only logic (`pm-labels`, the reply variant), which belongs
  to the `pm` persona and so to anything `from: pm`.
- **`from:` is one level.** A persona may come from a shipped role persona, not
  from another `from:` persona, so the layering stays readable.

### How a configuration layers over them

Two rules, by path, for anything under `personas/`, `skills/` and `roles/`:

- **Same path replaces.** `~/.config/guppi/personas/howard/rules.md` is used
  instead of the shipped one, whole. A replaced role is checked like any role.
- **`.local.md` adds.** `personas/<name>/local.md` is appended after that persona's
  own files; `personas/_shared/<fragment>.local.md` after that fragment. This is
  today's `local/` directory, folded into the tree it extends, so there is one
  place to look per persona.

`persona.yaml` merges instead of replacing: the configuration's file is read over
the shipped one with the same deep merge portfolios use (`pkg/extend`), so it
usually holds only `identity:`, and perhaps `model:`.

A directory in the configuration that has no shipped counterpart is a new persona:
with `from: <role>` it starts from that role persona; without, all its files are
its own. Only personas that hold a stage in some portfolio
are compiled; the rest of the shipped roster costs nothing.

### Staying current

- **Upgrading guppi updates every shipped file you haven't replaced.** Additions
  (`.local.md`) keep applying.
- A file at a shipped path replaces the shipped one. (`guppi personas eject`,
  which copied shipped files in and stamped them so `config check` could warn
  when the original changed, was removed on 2026-12-20: nobody used it, and
  additions plus `diff --shipped` cover it.)
- **`guppi config diff --shipped`** shows each replaced file against today's
  shipped one.
- The compiled output records the guppi version beside the config commit, so a
  box's `config=` tag still says exactly what it ran.

### What the author's own configuration became

Done on the configuration's `sharing` branch:

`portfolios/`, `forges/`, `usage.json`, `.keys/`, each character's
`personas/<name>/persona.yaml` cut to its identity (the characters themselves are
shipped), Howard as his own `from: developer` persona, and the current `local/*.md`
moved to `personas/<name>/local.md` and `personas/_shared/<fragment>.local.md`. The
A private portfolio's specifics stay there, private, as now. Its stages keep naming
khan, bill, bob, garfield and mulder.

## Part 2: the operator, a person or a team

### Schema

In a portfolio, or `defaults.yaml` for all of them:

```yaml
operator:
  name: Platform team          # what a session calls them
  handle: "@acme/platform"     # how posted text refers to whoever decides: a user or a team mention
  approvers: [alice, bob]      # logins whose comment or label counts as a decision
  reviewers: [alice, bob]      # review requests for merges a person makes (replaces human_reviewer)
```

The string form stays and means a team of one: `operator: "@ekristen"` is
`{handle: "@ekristen", approvers: [ekristen], reviewers: [ekristen]}`, with `name`
from `_shared/operator.md`. The author's configuration doesn't change.

`trusted_authors` and `trusted_code` default to `approvers` when unset and can
still be wider. `human_reviewer` is read as `reviewers: [it]` for a release, then
refused.

Approvers are an explicit list of logins, not a forge team resolved at run time:
who can decide is then in the configuration's history, and a change to it is a
reviewed diff. (A `team:` source resolved at compile time, recorded in the
compiled output, is an open question below.)

### What changes where

**Built (2026-12-17, branch `feat/team-operator`):** the schema (string or mapping;
`Approvers` falls back to `human_reviewer`, then the handle's login; `Reviewers` to
`human_reviewer`, then the approvers); every Go check that read `human_reviewer` now
accepts any approver (plan and decision answers, `status/requested`, `review/requested`
with the actual labeler named, approvals and changes requests, the move back to review
after HUMAN REVIEW); each approver's newest review counts, one approval at the head
merges unless an approver's newest review requests changes; review requests go to every
reviewer; `needs/decision` stays anyone's to add. Approver commands by comment
(`approve`, `plan`, `build`, `hold`; `pkg/dispatch/commands.go`), answered by a
`**Command**` comment naming the approver, also on parked `status/idea` items. The
shipped prose says "an approver", and the generated Portfolios line lists them.
Since: `trusted_authors`/`trusted_code` default to the approvers, `user.md` is `operator.md`, and the run record lists **Decisions** by approver (the digest names the approver on a command move). Was not yet: `trusted_authors`/`trusted_code` defaulting to
the approvers, the approver in the run record and digest (the `**Command**` comment
and the label events carry it today).


- **Every check of an operator decision accepts any approver.** First task: an
  inventory of where guppi and the prose recognize one: plan answers
  (`plan-answer`), authorizations and `status/requested`, Howard's compliance
  approval, merges a person makes, the veto label. Each records *which* approver
  acted, in the run record and the digest ("authorized by @alice").
- **Prose says "an approver"** where it says "the operator's own account", and
  "the operator" where it means the people as a whole. The generated "Who is
  trusted" section lists approvers by login.
- **`_shared/user.md` becomes `_shared/operator.md`.** Shipped: three generic
  lines. The configuration's `operator.local.md` says who they are and how they
  want to be spoken to, for a team its conventions. A box is told which approver,
  if any, acted on its item, so it can address that person in the session.
- **guppi's own text stops naming its author:** the TUI's "waiting on Erik", rex
  messages, command help, and the item kind `erik` (`pkg/tui/view.go`,
  `pkg/shift/shift.go`, `pkg/rex/reporter.go`). The kind becomes `operator`, and
  state written with `erik` is still read.

### Running it as a team

Nothing new in guppi, but the guide says it:

- One watch per portfolio, on a shared host under a service account, not a
  laptop. The watch lock already prevents two.
- Apps owned by the organization (the quick start's manifest flow already posts
  to `/organizations/<owner>/settings/apps/new`).
- Notifications to a team room; messages that wait on the operator mention
  `handle`.
- The usage budget is the team's account or accounts (`usage.json` `accounts`).

### Built: `guppi config init --starter` (2026-12-17)

`pkg/starter` is the one writer: `Starter` (forge, owner, inbox, operator handle and
name, approvers, reviewers, characters or role personas) → `Files()`, a pure map of
path to content, → `Write`, which refuses a directory that already has a
configuration. It writes only the newcomer's files: `forges/<name>.yaml`,
`portfolios/<portfolio>.yaml` (the operator mapping, the stage map, a conservative
policy: mode off, merge and public replies off, the protected paths), a
`persona.yaml` per staged persona with its identity to fill, `operator.local.md`,
`usage.json`, `.gitignore` and `.keys/`. Then it compiles, and prints the next steps
(the Apps or Forgejo users, the inbox, doctor and labels, how to be spoken to).
Both a GitHub starter and a Forgejo team starter with characters compile and check
clean in tests. A single-forge configuration needed two fixes on the way: variants
for a forge the persona has no identity on are left out, and `reply-issue`'s
roster wants a GitHub portfolio only when there is one.

### Built: `guppi config init --web` and `guppi setup skill` (2026-12-18)

`--web` (`pkg/setupweb`) serves the starter's questions on 127.0.0.1, behind a
one-time token in the URL and a Host check (no DNS rebinding); the same
`starter.Write` writes, the build checks, and a box commits it into a new git
repository. On GitHub the page then runs `setup github` (or its dry run) in the
background and follows it: each page the flow waits on (the manifest page, the
install page) is a button that opens in a new tab, so the operator clicks
Create and Install without leaving it. Setup github's run and finish moved into
`setupgh.GitHub` so the command and the page share them. The starter gained
`Voice` (`--voice`): how the operator wants to be spoken to, into
`operator.local.md`.

**The wizard (2026-12-18).** The page became a step-by-step wizard: forge
(GitHub, with Forgejo a small link), portfolio (`oss` prefilled), who decides
(just me / a team), cast, review; then the Apps, one card each with its live
state from `setupgh.Event` (to make, creating, made, installing, installed), the
page GitHub waits on as one big button, and Make / Preview / Skip. **Casts**
(`pkg/starter/cast.go`, `--cast`, `--names`): the roles, guppi's own characters
(`bobiverse`), or five themed casts (`expanse`, `lotr`, `tng`, `firefly`,
`discworld`) and a custom one. A themed member is a persona `from:` its role with
a `display_name` and a one-paragraph `identity.md` giving it a voice; the job,
rules and checks are the role's, and the other personas' prose names it.

**Autonomy and docs (2026-12-18).** The wizard has an autonomy step: presets
careful / trusted / hands-off (`--policy`), with intake, builds at once, merge
method, protected paths and trusted authors to adjust (`pkg/starter/policy.go`).
Hands-off writes `merge.authors: [<developer>]`, which the gate now resolves to
the developer's account, and the three reply templates, without which public
replies send nothing. The Apps step says what setup changes outside the folder
(labels, discobox secrets, the inbox) and checks discobox answers. User docs:
`docs/getting-started.md`, `docs/what-guppi-touches.md`, `docs/policy.md`.

The skill (Part 3, below) is `pkg/opskill/guppi-setup/SKILL.md`, embedded apart
from the shipped persona tree (it's for the operator's own Claude Code, not a
box), installed with `guppi setup skill` into `~/.claude/skills/`. It interviews,
reads the command back, and runs `config init --starter` then `setup github
--dry-run` and `setup github`; it writes no configuration file itself, only the
`--voice` prose.

## Part 3: a setup skill, with guppi doing the writes

A Claude skill, `guppi-setup`, shipped in this repository and installed with
`guppi setup skill` (into `~/.claude/skills`). It runs an interview and calls
guppi; it never writes YAML or JSON itself.

1. **Prerequisites.** `guppi doctor --prereq`: discobox (fork-main build), a
   Claude subscription, `gh auth login`. Stops with what's missing.
2. **Questions.**
   - A person or a team? Who approves? Who reviews merges?
   - Which forge (GitHub, for now), which owner, which repositories?
   - Where to start: review only (Part 4), or the quick start's three-persona
     roster.
   - How the operator wants to be spoken to: a few lines, for `operator.local.md`.
3. **Write the configuration.** `guppi config init --starter <review|team>
   --portfolio <p> --owner <o> --operator <handle> --approvers <a,b>`, then the
   skill writes `operator.local.md` from the answers, then `guppi config check`.
4. **Identities.** `guppi setup github --portfolio <p>` (quick start part 2): the
   skill tells the person which button each browser tab is waiting on.
5. **Check and first item.** `guppi doctor`, then help open a first issue or PR in
   a repository in scope.

The rule that keeps it trustworthy: deterministic writes belong to guppi and are
checked; the skill gathers answers, writes only free prose, and shows each
command's output. Everything it does can be done without it by following the
guide, with the same commands.

## Part 4: a smaller first step

The quick start's starter is three personas and the dispatcher (four Apps) running
the whole pipeline. For a skeptic that is still a lot to trust at once. A first
rung that is useful on its own:

**`--starter review`: the reviewer reviews PRs people open.** One App, comment-only
(`github-review` can't approve, merge or push), on repositories the operator
picks. Its output is judged in minutes, on the team's own code.

This needs one new thing in the dispatcher: a **review-only portfolio**, in which a
PR opened (or marked ready) by a trusted author launches the review stage directly,
without an issue, statuses, authorization or a merge. Today review is reached only
through the pipeline's statuses.

Then the rungs: add `qa` (repro and QA on the same PRs) → the full pipeline with
the operator authorizing every item → autonomy in `shadow` → `on`. Each is a stage
line and an App, not a new configuration.

## Order of work

1. **Operator-neutral guppi:** the "Erik" strings, the `erik` item kind.
2. **The operator schema:** string and team forms, the decision inventory, every
   check accepting approvers and recording which one acted; prose to "an
   approver"; `user.md` to `operator.md`.
3. **Role personas:** rewrite base prose to name stages, not characters; split
   each of today's personas into a role persona (the job) and a character (name
   and voice); move name-keyed code to stages and roles.
4. **Shipped defaults:** `defaults/` embedded with the role personas and the
   character pack; the two layering rules; `persona.yaml` merge and `from:`;
   compile only staged personas; `diff --shipped`. Move the author's
   base files into guppi, make Howard his own `from: developer` persona, and
   convert his `local/` to `.local.md`. A test compiles the shipped set with
   placeholder identities and checks it for installation logins and, in the role
   personas, character names.
5. **Quick start part 1 on top of it:** `config init --starter` writes only the
   operator's files (portfolio, forge, `persona.yaml` identities to be filled,
   `operator.local.md`).
6. **The `guppi-setup` skill.**
7. **The review-only portfolio and `--starter review`.**
8. **The guide**, written from a real run by someone who isn't the author.

## Effect on quickstart.md

- Its open questions "starter prose" and "where the starter lives" are answered
  here: full prose, shipped in the binary, layered rather than copied, under role
  names. Its starter roster (khan, bob, garfield) becomes `pm`, `developer`,
  `reviewer`.
- Its part 1 shrinks to the operator's files; the personas, skills and roles it
  lists are shipped.
- Its examples predate the simplified layout (`policy/<name>.yaml`,
  `checkout: false`, `persona.yaml` `host`/`secret`/`env`) and need a pass once
  this is agreed.

## Open questions

- **The append name.** Decided by building it: `local.md` / `<fragment>.local.md`
  beside what they extend.
- **Approvers from a forge team.** Resolve `team: acme/platform` at compile time
  and record the list in the compiled output, or always an explicit list?
- **Two approvals.** Should a portfolio be able to require two approvers for
  protected paths or compliance changes (`min_approvals: 2`)?
- **Review-only scope.** Every PR by a trusted author, or only PRs with a label,
  so a team opts in PR by PR at first?
