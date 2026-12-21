# `fj` command reference

The full surface of forgejo-cli v0.6.0, for operations beyond the operations table in
SKILL.md. Run `fj <group> <command> --help` if something here disagrees with the
binary.

Most of this surface is outside every role in the pipeline. The **Role** notes say
what happens in a discobox box: "refused" means the proxy blocks it for every role,
"pm" or "dev" means only that role's routes allow it. Something not marked is a read,
or isn't reachable by any role at all (releases, tags, wiki, secrets, org admin). A
refusal is the boundary: report it, don't route around it.

## Contents

- [Global options](#global-options)
- [issue](#issue)
- [pr](#pr)
- [repo](#repo)
- [release](#release) · [tag](#tag)
- [actions](#actions)
- [wiki](#wiki) · [org](#org) · [user](#user) · [auth](#auth)

## Global options

Accepted almost everywhere, before or after the subcommand:

| Flag | Meaning |
| --- | --- |
| `-H, --host <HOST>` | Target an instance explicitly. In a box: the Forgejo host in your Operating context |
| `-R, --remote <REMOTE>` | Which git remote names the repo (default `origin`) |
| `-r, --repo <REPO>` | Target a repo explicitly, as `[HOST/]OWNER/NAME` (not every command has it) |
| `-C, --cwd <CWD>` | Run as if in this directory |
| `--style <fancy\|minimal>` | Drops colors. Does **not** drop the bidi isolates; see SKILL.md |

IDs for issues and PRs accept `[HOST/]OWNER/NAME#N`. Use that form in a box: several
commands (`issue view`, `pr view`, `pr comment`, `pr status`, `pr edit`) have no
`--repo` flag and would otherwise guess the repo from the working directory.

## issue

| Command | Notes |
| --- | --- |
| `fj issue search [QUERY]` | `-s/--state open\|closed\|all` (default open), `-l/--labels`, `-c/--creator`, `-a/--assignee`, `-r/--repo` |
| `fj issue create <TITLE>` | `-r/--repo`, `--body-file`, `--template <T>`, `--no-template`. Body omitted opens `$EDITOR`. Role: pm |
| `fj issue view <ID>` | Default subcommand is `body`: title, state, labels, body, and a bare comment count |
| `fj issue view <ID> comments` | The discussion. Not a flag |
| `fj issue view <ID> comment <IDX>` | One comment, **0-based** positional index |
| `fj issue view <ID> assignees` | |
| `fj issue comment <ISSUE> [BODY]` | Always `--body-file`. Role: all |
| `fj issue edit <ISSUE> title <NEW>` | Role: pm |
| `fj issue edit <ISSUE> body [NEW]` | No `--body-file`; pass the body, never omit it. Role: pm |
| `fj issue edit <ISSUE> comment <IDX> [NEW_BODY]` | Same 0-based index as `view comment`. Your own comments only |
| `fj issue edit <ISSUE> labels -a <ADD> -r <RM>` | Checks names against the repository's labels, not the org's. Role: pm |
| `fj issue close <ISSUE>` | `-w/--with-msg "..."`. Role: pm, and only as the plan says |
| `fj issue assign <ISSUE> <USERS>...` | `fj issue unassign` mirrors it. Role: pm |
| `fj issue templates` | Lists the repo's issue templates |
| `fj issue browse <ID>` | Opens a browser. Useless in a box |

## pr

| Command | Notes |
| --- | --- |
| `fj pr search [QUERY]` | Same filter flags as `issue search` |
| `fj pr create [TITLE]` | `-r/--repo`, `--base`, `--head`, `--body-file`, `-A/--autofill`. `WIP: ` title prefix makes a draft. Pass `--base` and `--head` explicitly. Role: dev |
| `fj pr view [ID]` | Subcommands: `body`, `comments`, `comment <IDX>`, `labels`, `assignees`, `diff`, `files`, `commits` |
| `fj pr status [ID]` | Mergeability and CI. `--wait` blocks until checks finish. Panics on an already-merged PR (`Unknown variable: $created_at`) after printing the state line |
| `fj pr checkout <ID>` | `--branch-name <NAME>`. Its `-S/--ssh` and `-I` options are useless in a box; prefer `git fetch origin refs/pull/N/head:pr-N` |
| `fj pr comment [PR] [BODY]` | `--body-file`. Its help text is copied from `checkout`; it does comment. Role: all |
| `fj pr edit [PR] title\|body\|comment\|labels` | Mirrors `issue edit`. `body` takes the text as an argument. Title and body: dev; labels: pm |
| `fj pr merge [PR]` | **Refused** for every role, and prohibited. The operator or the dispatcher merges |
| `fj pr close [PR]` | Not part of any role's job |
| `fj pr review [ID] list` | **Refused**: review endpoints are blocked, reads included. There is no submit-a-review command; verdicts are conversation comments |
| `fj pr assign` / `unassign` | Not part of any role's job |

`pr` takes `[ID]` as optional on most subcommands, guessing the PR from the current
branch. Always pass the full ID.

## repo

`fj repo <COMMAND>`: `create`, `fork`, `migrate`, `view`, `readme`, `clone`, `star`,
`unstar`, `star-status`, `watch`, `unwatch`, `watch-status`, `delete`, `browse`,
`labels`, `edit`, `units`.

In a box, `view` and `readme` are the useful ones. Clone with `git` and the credential
helper from SKILL.md rather than `fj repo clone`. Everything that creates, forks,
edits or deletes a repository is outside every role.

Labels are nested with an optional repo positional **before** the subcommand:

```bash
fj repo labels view                    # this repo
fj repo labels OWNER/NAME view         # another repo
```

`fj repo labels list` is not a command; `list` is parsed as the repo name and you get
"repo name should be in the format OWNER/NAME". The verb is `view`.

`view` returns nothing when the repo's labels are inherited from an organization,
which looks exactly like "this repo has no labels". Use `fj org label list <ORG>`, or
read `/api/v1/repos/O/R/issues/N/labels` for the labels actually applied.

## release

`fj release <COMMAND>`: `create`, `edit`, `delete`, `list`, `view`, `browse`, `asset`.

Reads only, in a box. Publishing a release is the operator's.

## tag

`fj tag <COMMAND>`: `create`, `delete`, `list`, `view`. Reads only, in a box.

## actions

| Command | Notes |
| --- | --- |
| `fj actions tasks` | Recent CI runs, 20 per page, `-p/--page`, `-r/--repo` |
| `fj actions dispatch <NAME> <REF>` | Outside every role |
| `fj actions variables` | Outside every role |
| `fj actions secrets` | Outside every role. Never read, echo or write a secret |

For "is this PR green", `fj pr status <ID> --wait` beats polling `fj actions tasks`:
it's scoped to the PR and returns as soon as checks settle.

## wiki

`fj wiki <COMMAND>`: `contents`, `view`, `clone`, `browse`. Reads only.

## org

`fj org <COMMAND>`: `list`, `view`, `create`, `edit`, `activity`, `members`,
`visibility`, `team`, `label`, `repo`.

`fj org label list <ORG>` lists the organization-level issue labels, the ones
`fj repo labels view` can't see. Note the inconsistency: `org label list` but
`repo labels view`. Org routes sit outside the repo-bound roles, so this may be
refused; the issue's own labels endpoint always works.

## user

`fj user <COMMAND>`: `search`, `view`, `browse`, `follow`, `unfollow`, `following`,
`followers`, `block`, `unblock`, `repos`, `orgs`, `activity`, `edit`, `key`, `gpg`.

Outside the repo-bound roles. `fj whoami` is the one identity check you need.

## auth

`fj auth <COMMAND>`: `login`, `logout`, `add-token`, `use-ssh`, `list`.

In a box, the only ones you run are the three in SKILL.md section 1:
`auth add-token` from stdin, `auth use-ssh false`, and `whoami`. `auth login` is
interactive and never used.

## Config on disk

`~/.local/share/forgejo-cli/keys.json` holds the token `fj` was given. In a box that
is the placeholder, but treat it as a credential anyway: never read, echo or copy it.
