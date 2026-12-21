# Design: configuration, compiling, and dispatching from it

Status: phase 1 (parity) built, 2026-12-11: `personas compile`, `config check` and
the dispatcher matched the scripts they replaced. Phase 2 built, 2026-12-14, narrower than proposed below (the operator's
choices):

- **Configuration:** `~/.config/guppi` (a git repository), seeded by `guppi config
  init --from`. Compiled output in `~/.cache/guppi`, reviewed with `guppi config
  diff` rather than committed; boxes are tagged `config=<commit>`.
- **Launch:** guppi builds the `discobox run` command itself (`persona.LaunchCommand`,
  checked against `launch.sh`); the CLI, not the API (step 4 deferred). Launches
  read personas, roles and the portfolio from the installed build's snapshot of
  its checked inputs (`~/.cache/guppi/config`), so an edit that fails the check
  reaches no box; the policy, usage budget and tokens stay live.
- **Portfolios:** `portfolios/<name>.yaml` holds the forge, host, owner, inbox, the
  dispatcher's account and the stage → persona (and role, and checkout) map; its
  policy stays `policy/<name>.yaml`. `persona.yaml` is unchanged (`scope`,
  `policies`, `alt_roles` stay), so every compiled prompt is byte-identical. One
  daemon runs one portfolio (`--portfolio`, default `lab`), and every stage must
  have a persona. A stage persona's account must be named as the persona.
- **Forges:** `forges/<name>.yaml` defines each forge (kind, host, API host);
  the kinds (github, forgejo) and how they work stay code. A portfolio names its
  forge; every persona identity's host must be a forge of its kind; the role
  checks take their hosts from the forges, and the lab roles' host and owner from
  the lab portfolio. guppi names no host.
- **Forge clients:** the dispatcher talks to a forge through `forgeapi.Forge`,
  one method per operation it makes. `forgejo.Client` implements it on the
  Forgejo API, `github.Client` on go-github; the portfolio's forge kind picks
  one. GitHub's answers come back in Forgejo's words where the two differ (a
  label event, a review state), and every client answers in persona names: a
  persona's login (a GitHub App's `bob1-alice-dev[bot]`) maps to its name
  at the boundary.
- **Credentials:** on GitHub an account with an App (an identity's `app:`, the
  portfolio's `dispatcher_app`) gets installation tokens guppi mints from
  `.keys/<slug>.app.pem`; any other account reads `.keys/<kind>-<name>-token`. A
  persona's boxes hold the discobox secret its identity names, by convention
  `<persona>-<kind>` (`garfield-github`, `garfield-forgejo`), so one persona on
  two forges never shares a name. On GitHub guppi writes a fresh App token into
  that secret before each launch.
- **The protocol reads the roster** from the portfolio (`dispatch.Roster`); nothing
  in the dispatcher names a persona, host, owner or inbox.
- **The check** binds Forgejo roles through the stage map: the judging stages
  (review, qa, repro, research) get roles that can't push or submit a review, only
  the merge stage merges, and every stage role stays inside the portfolio's host
  and owner. Open source personas reach Forgejo only through lab roles (by scope,
  not by name). GitHub role pins stay until a GitHub portfolio exists.
- **Not done:** skills from git (step 6), the API client (step 4), moving `scope`
  and `alt_roles` into portfolios. The sections below are the original proposal.

## Phases

**Phase 1, parity (done).** guppi first did what the scripts before it did, on the
same configuration, with the same results: `guppi personas compile` wrote the same
`dist/<persona>/` tree, byte for byte, `launch.sh` included; `guppi config check`
found the same problems with the same exit status; and the dispatcher still
launched through `dist/<persona>/launch.sh`. The configuration format didn't
change in phase 1.

**Phase 2, improvements (later, each its own decision).** Everything below the
next heading: portfolios as a kind, roles chosen per portfolio, the protocol
reading its roster from configuration, box specs, launching through the discobox
API. Phase 2 starts once phase 1 has replaced the scripts.

# Phase 2 (proposed)

## Goal

guppi reads one configuration (personas, skills, portfolios, projects, and the
roles and policies they name), compiles it into box configurations, and dispatches
work from those. Who exists, what they may do, and how their boxes run are all
configuration. The pipeline protocol, meaning the order of stages, how a verdict is
recognized, and what the merge gate checks, stays in guppi's code.

That replaces three things that used to be separate tools:

- a compiler that wrote personas into `dist/<persona>/` and a `launch.sh`;
- a validator script that checked the invariants;
- launching through `launch.sh` and the `discobox` CLI. guppi creates boxes
  through the discobox API from the compiled configuration.

It also removes what the port still has hard-coded: the roster, which persona
holds each stage, the lab's host, owner and inbox, and the forge accounts guppi
writes as.

## Who owns what

| | guppi (this repo) | the configuration repo |
|---|---|---|
| Format | the schema of every kind, versioned | files in that schema |
| Checks | the validator (fails the compile) | nothing to run |
| Compile | the compiler | the output, if kept (`dist/`, for hand launches) |
| Protocol | stages, verdicts, moves, claims, the merge gate | which persona holds each stage, per portfolio |
| Prose | none | identity, soul, rules, shared fragments, skills |

The configuration stays out of guppi's repo: it describes one deployment, some of
it is private (a client's portfolio), and a change to it never needs a new binary. guppi takes
it with `--config DIR` (or `GUPPI_CONFIG`), replacing today's `--root`. The configuration keeps
`personas/`, `roles/`, `projects/`, `skills/` and the policy files, and no code.

## The configuration

```
guppi.yaml                 the root: version, discobox, skill paths, defaults
personas/<name>/           persona.yaml plus its prose (identity.md, soul.md, rules.md)
personas/_shared/*.md      fragments a persona extends
skills/<name>/SKILL.md     skills (more come from skill_paths)
roles/*.json               discobox route policies, one per forge capability
portfolios/<name>.yaml     a forge, an owner, the stages, the policy
projects/<name>.yaml       repositories worked on together
```

### The layout now (2026-12-16)

Built, to cut what the configuration repeats. One file per portfolio holds where
its work is, who does each stage, and its rules:

```
portfolios/<name>.yaml     forge, owner, inbox, dispatcher, notify, stages, projects,
                           and policy:; may say `extends: <file>`
portfolios/<base>.yaml     what portfolios extend (any name); no portfolio itself
forges/<name>.yaml         the forges (the lab and private share one Forgejo)
personas/<name>/           persona.yaml (its identity) and any prose of its own
usage.json                 the subscription budget (per account, not per portfolio)
```

- **guppi ships the personas, skills and roles** (built 2026-12-16, sharing.md
  Part 1): `pkg/defaults/files` is embedded, and a build materializes the
  configuration over it into the scratch tree it compiles, checks and snapshots,
  so the snapshot is what a box ran. A file under `personas/`, `skills/` or
  `roles/` at a shipped path replaces it; `personas/<name>/local.md` follows that
  persona's own files (`local@<role>.md` its variant's) and
  `personas/_shared/<fragment>.local.md` that fragment; `persona.yaml` is merged
  over the shipped one (pkg/extend's merge, so `extends+:` works). `from: <persona>`
  starts a persona from a shipped persona's files and settings, one level only.
  Only personas a portfolio stages are built; a configuration persona none stages
  is a warning. `forge_roles:` in a shipped persona.yaml gives an identity that
  names no `role` (or `alt_roles`) the job's, and `${forgejo_host}` in a role is
  the configuration's one Forgejo forge's host. The old `local/` directory is
  refused with where its files go. `config check` refuses an addition for no
  variant and warns on one for no fragment.
- **Skills** (built 2026-12-20, `docs/skills.md`): `skills/<name>/SKILL.local.md`
  goes into that skill's SKILL.md ahead of its closing `## Prohibited`;
  `skills/shipped.yaml`'s `keep` (all, none, or a list) says which shipped skills
  are written at all, and a configuration's own skill is written whatever it
  says. The house rules (`## Not this skill`, `## Prohibited`) are errors only for
  a skill as shipped; a new, replaced or added-to skill warns.
- A file at a shipped path replaces the shipped one; `guppi config diff
  --shipped` diffs every replaced file against this guppi's. (`personas eject`,
  which stamped a copied file so `config check` warned when the original changed,
  was removed on 2026-12-20.) `build.json` and the
  box's `guppi=` tag record the guppi version beside the commit (`config=`); the
  inputs hash covers the shipped tree, so an upgrade recompiles.
- The shared prose names no installation's logins: `config check` warns, with
  file and line, where `personas/<name>/*.md` or `personas/_shared/*.md` (but
  `_shared/operator.md` and the additions, which are the installation's) names a
  portfolio's operator (when it is a mention), `human_reviewer`, a `trusted_code`
  or `authorize.trusted_authors` login, as a word, or an owner as `@owner`,
  `` `owner` `` or `owner/`. Such text goes in an addition.
- Prose names other stages through placeholders, rendered per persona at compile:
  see sharing.md, "Names".

- A portfolio file may begin `extends: <file>` (relative to it, inside
  `portfolios/`), and is read over that file, which may extend another: mappings
  merge key by key at any depth, a value or list the portfolio sets replaces the
  base's (pkg/extend). A key ending in `+` appends instead: `protected_paths+: [x]`
  is the base's `protected_paths` followed by `x` (just `[x]` when the base has
  none); its value and the base's must both be lists, and a file can't set both
  `k` and `k+`. Any key may come from a base, `notify` and `stages` as much
  as `policy`; a base sets no `name`, `policy.mode` or `policy.paused`, and every
  portfolio sets its own `mode`. A file another extends is no portfolio. YAML has
  no way to include another file (anchors and `<<` merge keys work within one
  document, and `<<` merges one level only), so this is guppi's, as `extends` is
  tsconfig's or ESLint's.
- `portfolio`, `digest` (the forge's kind and owner/inbox), `authorize.repos` and
  `merge.repos` (owner/*) are filled in when left out, and every repository a
  policy names must be under its owner.
- A persona says nothing about portfolios. It works the portfolios whose stages
  name it (their trusted lists are compiled into it), and carries the policy of
  each portfolio whose `pm` it is: only the keys the pm acts on (`paused`,
  `max_in_flight`, `max_repro_in_flight`, `authorize`, `protected_paths`,
  `dependency_bots`, `dependency_files`, `send_backs`, `found_bugs`,
  `ci_failures`, `public_replies.enabled` and `.templates`, `digest.repo`), without
  comments, lists on one line. A portfolio whose `mode` is `off` is one line: it
  authorizes nothing. The rest (`merge`, `intake`, `checkouts`, `human_reviewer`)
  is guppi's, and `trusted_code` is compiled for every persona under "Who is
  trusted".
- A stage's checkout is derived, not written: its box starts in a checkout (and,
  under `checkouts: clone`, is told to clone) when the stage's role allows a git
  fetch, a GET of `…/info/refs` on the forge's git host. A `checkout:` key in a
  stage is an error.
- `private` is the commercial portfolio: never auto-merged, no automated replies.
- `operator:` (how text on the forge names the person who decides: `"@alice"`,
  `"@org/maintainers"`, or words) is set once in the base file and inherited
  through `extends`. Left out everywhere, it is `@` and the policy's
  `human_reviewer`.
- Every persona's operating context has a generated "Portfolios" section: one
  line per portfolio it holds a stage in, with the forge and host, the owner,
  whether the work is public (github.com), self-hosted, or private (the `private`
  portfolio), the policy's mode, the operator, and who holds each stage.
- An identity's `host` is the one forge of its kind; `secret` is `<persona>-<kind>`;
  `env` is `GH_TOKEN` or `FORGEJO_TOKEN`; a `forgejo` identity's `account` is the
  persona's name. A project's `host` is found the same way.
- `persona.yaml` may leave out `name` (the directory's; one that differs is an
  error), `instructions` (`[identity.md, role.md, soul.md, rules.md]`; `role.md`,
the job, may be absent) and `harness`
  (`claude-code`, passed to discobox explicitly). `extends` always starts with
  `user` and `pipeline`, so it lists only the fragments beyond them (listing them
  again is harmless).
- `variants:` in `persona.yaml` gives a narrow job its own, smaller persona, keyed
  by one of an identity's `alt_roles` (not its `role`):

  ```yaml
  variants:
    github-reply:
      extends: [user]          # exactly these fragments: no implicit user, pipeline
      instructions: [reply.md] # files in the persona's directory
      skills: [gh, reply-issue]
  ```

  It compiles into `dist/<persona>@<role>/`: its own document (the description,
  those fragments and files, `local@<role>.md`, and the generated context
  for that role's forge only: identity and commit settings, portfolios, trust,
  policy), its skills, the role for each portfolio held on that forge, and its own
  `launch.sh`. Launching the persona with `ROLE=<role>` (or guppi with that role)
  launches the variant; the persona's own output leaves the role out. The box is
  still tagged `persona=<persona>`. `config check` refuses a variant for no
  alt role, and a fragment, file or skill that doesn't exist.
- A forge's and a portfolio's name is its file's name: `name:` may be left out,
  and when present must say the same. A `kind: github` forge's `host` defaults to
  `github.com`.
- `usage.json` need not repeat guppi's `launch`, `pause` and `stale_minutes`.
- `skills/reply-issue/roster.env` is written by the compile from the GitHub
  portfolio when the skill doesn't carry one: `SELF_LOGIN`, `QA_LOGIN` (the repro
  stage's) and `DEV_LOGINS` (the implement stage's).

The phase 1 layout (`personas.yaml`, `policy/`, `scope:`, `policies:`) is no longer
read (skills are in `skills/`, roles in `roles/`, always), so compile parity with the
old compiler ended here.

### guppi.yaml

```yaml
version: 1
discobox:
  socket: ~/.local/state/discobox/api.sock   # `discobox admin api serve`
  server: local
  project: default
skill_paths: [skills]
defaults:
  env:
    ENABLE_CLAUDEAI_MCP_SERVERS: "false"     # every box, always (a check of its own)
usage: usage.yaml                            # today's policy/usage.json
```

### Personas: who

`persona.yaml` keeps today's fields: name, description, `extends`,
`instructions`, `skills`, harness, model, MCP servers, and one `identity` per forge
(account, host, secret, env, git author, signing key). Two things change:

- **Scope moves to the portfolio.** A persona no longer says which portfolio it
  serves (`scope.portfolio: oss|private|both`) or names policies (`policies:`).
  A portfolio says which personas serve it, and its policy is compiled into each
  of them.
- **Roles are compiled per portfolio** (built 2026-12-16). A role in `roles/` is
  a template for a forge capability that may name the owner as `${owner}`. The
  compile renders every role of a persona's identity (`role` and `alt_roles`) for
  each portfolio it holds a stage in on that forge, with `${owner}` filled with the
  portfolio's owner, into `dist/<persona>/roles/<portfolio>/<role>.json`, and lists
  those portfolios in `dist/<persona>/portfolios.json`. A box gets the role of its
  item's portfolio (`PORTFOLIO=` for `launch.sh`, the dispatcher's own portfolio
  for guppi; left out, the one portfolio the persona holds on the forge), and its
  owner must be that portfolio's. A persona with no stage in a portfolio gets no
  role for it: that is the isolation the hand-written `forgejo-lab-*` roles and
  the lab-role checks used to give, and they are gone. Other parameters
  (`${repo}`, `${issue}`, `${inbox}`, `${notes}`) stay for discobox to fill at
  launch. A portfolio can't be named `projects`.

Triggers (`scope.triggers`) were the old compiler's. guppi dispatches from each
portfolio's stage map instead, so they were dropped from the configuration
(2026-12-16); `config check` warns when a persona still has them.

### Skills: how

A skill is a directory with a `SKILL.md`, found on `skill_paths` by name, as
today. A skill can also be a git source:

```yaml
# guppi.yaml
skill_sources:
  personas: {url: https://forge.example.org/alice/personas.git, ref: main, path: skills}
```

The compiler sends local skills as content in the create request (`config.skills`,
at most 1 MiB and 1000 files per box) and git sources as `skillsSources`. The
persona's own document, which becomes `AGENTS.md`/`CLAUDE.md` and the `persona`
skill, is always sent as content.

### Portfolios: where, and who does what there

A portfolio joins what is now split between `policy/<name>.yaml`, the persona
scopes, and constants in guppi:

```yaml
# portfolios/lab.yaml
name: lab
forge: forgejo
host: forge.example.com
owner: lab
inbox: ops                         # the repository Khan's PM items live in
dispatcher: guppi                  # the account guppi writes as; its token is .keys/forgejo-guppi-token
stages:                            # stage -> persona, and the role it uses here
  triage:    {persona: khan,       role: forgejo-lab-pm}
  repro:     {persona: mulder,     role: forgejo-review}
  implement: {persona: bob,        role: forgejo-lab-deliver}
  review:    {persona: garfield,   role: forgejo-review}
  qa:        {persona: mulder,     role: forgejo-review}
                                   # no merge stage: guppi merges as itself
  research:  {persona: bill,       role: forgejo-research}
policy:                            # today's policy/lab.yaml, unchanged
  mode: on
  paused: false
  max_in_flight: 3
  checkouts: pool
  human_reviewer: alice
  # authorize, trusted_code, protected_paths, send_backs, merge, digest ...
```

The stage names are guppi's, and every portfolio must name a persona for each
stage it runs. A stage a portfolio leaves out is one guppi never launches there,
and such an item goes to Khan.

Pause stays a file edit, now of `portfolios/<name>.yaml`. It is still one line,
rewritten in place.

### Projects

`projects/<name>.yaml` is unchanged: a portfolio, a forge, an owner, the
repositories, and `max_write`. The compiler keeps generating one role per
deliverable write set (today's `roles/projects/<name>/deliver.a+b.json`), in memory
instead of into `roles/`.

### Repository grants

A repository's own work may need a credential no persona carries: aws-nuke's
integration tests need AWS keys. `repos.<name>.grants` gives one to the boxes of
the stages it names, on that repository only:

```yaml
repos:
  aws-nuke:
    grants:
      - stages: [implement, qa]          # bob writes and runs the tests; mulder reproduces
        secrets: {AWS_ACCESS_KEY_ID: aws-static}   # variable: discobox secret
        env: {AWS_REGION: us-east-1}     # plain environment, never a secret
```

A launch binds each secret at create (`--bind aws-static:AWS_ACCESS_KEY_ID`), so
the box holds sentinels, as it does for its forge token. An `aws` secret bound to
a variable ending `ACCESS_KEY_ID` brings the secret key (and session token) beside
it (discobox ADR 26-12-04-798). `guppi secrets` reports a grant's secret that
discobox doesn't have; guppi never makes one.

The compile refuses a grant with no stages or nothing in it, the merge stage, a
variable every launch sets itself (the forge token, `ANTHROPIC_*`, `CLAUDE_*`,
`GIT_*`), and two grants that set one variable differently for one stage.

Which stages get a grant is the portfolio's call, and it is a trust decision:
a box that runs code with the credential lends it to whoever wrote that code.
Review is left out on purpose: a reviewer runs the PR, and a PR is not always
ours. `docs/design/aws-sandbox.md` is the aws-nuke case.

## Compiling

`guppi config compile` (and every command that dispatches) loads the configuration,
checks it, and produces one **box spec** per persona and portfolio, plus one per
persona and project.

A box spec is everything a launch needs except the item:

| Field | From | discobox API (`create-sandbox`) |
|---|---|---|
| harness, model | persona | `harnessName`, `config.model` |
| instructions | persona prose, `extends`, the portfolio's policy text, the operating context (forges, roles, project) | `config.skills["persona"]` |
| skills | persona `skills` | `config.skills`, `config.skillsSources` + `sourceCodeReferences` |
| env | `guppi.yaml` defaults, the persona's MCP auth vars | `config.env` |
| git author | the identity for the portfolio's forge | `config.git` |
| forge credential | identity secret + the role the portfolio chose + parameters | `bindings[]` (secret, env var, policy, parameters) |
| signing key | identity `signing_key` | `bindings[]`, a raw file binding |
| source pull | identity secret (`checkouts: pool`) | `config.source` with the named pull credential (fork-main, ADR 512) |
| tags | `persona=<name>` | `update-sandbox-meta`, or create metadata |

At dispatch, guppi fills the rest: owner, repo and ref; the write set for a
project; `item=`, `stage=` and `event=` tags; and the prompt. Role parameters
(`${repo}`, and `${issue}` for research) are filled from the item, never typed.

The compile is pure: the same configuration gives the same specs, and
`guppi config show bob --portfolio lab` prints one, as JSON, with secret *names*
only. A secret's value is never read by guppi.

### What the compile refuses

The validator runs at compile time, so a bad
configuration can't be dispatched from:

- **References:** every persona, skill, role, project, fragment and stage resolves,
  and each skill has a `SKILL.md` with a description.
- **Roles:** routes stay on the portfolio's host; read-only roles have no push
  and no review submission; PM roles may fetch but never push or open a PR;
  research roles are one issue wide.
- **Portfolio isolation:** every compiled role (`dist/*/roles/<portfolio>/`) is
  for a portfolio its persona holds a stage in, has no `${owner}` left unfilled
  and no `owner` parameter, and reaches only that portfolio's forge and owner.
- **Every box:** connectors are off.
- **Labels:** the label data and the doc agree, and the found-bug heading is the one
  Khan parses.
- **Usage:** every persona that a stage names has a priority.

A warning is still a warning: it prints and doesn't stop the compile.

## Dispatching

The step that now runs `dist/<persona>/launch.sh` becomes:

1. The protocol decides that item N in portfolio P needs stage S.
2. The portfolio names the persona and role for S; the compiled spec is looked up.
3. The usage gate runs, in-process, as it does now.
4. guppi fills the spec from the item and creates the box through the discobox API.
5. It records the launch in the box log, as now.

Listing boxes, tags, archive, start and stop, sending to a box, and the HTTP audit
go through the API as well. The project's event stream (`stream-sandbox-events`)
can replace most polling of `discobox ls`.

### Reaching discobox

guppi calls `discobox admin api serve` on a unix socket. That command serves every
registered server's API as plain HTTP and takes care of the connection and token,
so guppi needs neither. guppi carries a small client, generated from discobox's
`api/openapi/server.yaml` for the operations it uses. It doesn't import discobox's
client: that module is large, needs Go 1.27, and its CLI rewrites some paths
whose forwarding through `api serve` needs checking first.

Two caveats:

- The pull with the persona's own secret is in the fork-main discobox only
  (ADR 26-12-04-512), as it is today.
- Inside a box, guppi would use the API-access flag (ADR 26-12-01-790). It would
  see the boxes it created and not others. That, and reading the audit trail from
  inside a box, are roadmap item 3's open points, not this design's.

## The transition

- `guppi config compile --out dist/` keeps writing `dist/<persona>/` and a
  `launch.sh`, for launching a persona by hand. That lasts until nobody launches by
  hand, then it goes.
- The first native launches run alongside `launch.sh`: the same persona and item
  launched both ways, and the two boxes' specs compared (`get-sandbox`) before the
  scripts are switched off.
- The persona files move to the new form in one commit per kind: portfolios first
  (from `policy/` and `scope`), then roles chosen per portfolio (from `alt_roles`).
  `guppi config migrate` writes that commit, so it can be reviewed as a diff.

## Order of work

Phase 1 is done first: the compiler and validator ports, and the cutover.
Then:

1. **Portfolios:** `guppi config migrate` writes them from `policy/` and `scope`;
   the compile and the check read them; `dist/` stays byte-identical.
2. **Box specs:** the compile also produces specs; `launch.sh` is still written.
3. **The protocol reads the configuration:** the roster, the stage → persona map,
   host, owner, inbox, and the dispatcher account come from the portfolio.
4. **Discobox client:** read operations first (list, get, audit, events).
5. **Native launch:** create and bind from the spec, run beside `launch.sh`, then
   alone.
6. **Skills from git**, so nothing depends on a local checkout of the
   configuration.

Each step ships on its own. Steps 1–3 change nothing about how boxes are made.

## Open questions

- **Profiles.** Harness and model stay per persona here. If more than one persona
  ends up wanting the same "how a box runs" settings, a `profiles/` kind can be
  pulled out later without changing anything else.
- **Harness configs.** The compile could create a discobox harness config per
  persona instead of sending model and env on every create. That's more state in
  discobox to keep in sync, for little gain today.
- **One stage, two personas.** Mulder holds both repro and QA. The map allows any
  persona per stage, but nothing yet lets a stage choose between two personas
  (by load or by repository language).
