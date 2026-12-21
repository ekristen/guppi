# The `fj` CLI

The pipeline drives Forgejo with curl (`fapi`, SKILL.md section 1). Reach for `fj`
only when it is clearly shorter, such as reading a diff. Everything about it is here.

## Install and register

**Install `fj` on first use.** It isn't in the box image. Fetch the pinned release from
Codeberg and check its hash:

```sh
command -v fj >/dev/null || {
  v=v0.6.0; a=$(uname -m)
  case $a in
    x86_64)  sum=ea559da5449b6dd7e0dd9f7ea51c906b575696f782edd606b52adcf773602742 ;;
    aarch64) sum=f427e0f94e2bf6f4b44bff17020706915bccfe7abb7ad9b9cbb74cc1aa2dd7b5 ;;
  esac
  f=forgejo-cli-$a-linux.tar.gz; d=$(mktemp -d)
  curl -fsSL -o "$d/$f" \
    "https://codeberg.org/forgejo-contrib/forgejo-cli/releases/download/$v/$f" &&
  echo "$sum  $d/$f" | sha256sum -c - &&
  mkdir -p ~/.local/bin && tar -xzf "$d/$f" -C ~/.local/bin fj
}
export PATH="$HOME/.local/bin:$PATH"
fj version
```

The binary needs glibc and OpenSSL 3. If the download, the hash or `fj version` fails,
don't hunt for another build: use the curl column of the operations table instead.

**Register the token.** `fj` stores what it is given, which here is the placeholder,
and the proxy does the rest. Keep git on HTTPS, because the box has no SSH egress:

```sh
H=forge.example.com                # the Forgejo host in your Operating context
printf %s "$FORGEJO_TOKEN" | fj -H "$H" auth add-token
fj -H "$H" auth use-ssh false
fj -H "$H" whoami                  # your machine user, or stop and report
```

Never run `fj auth login` (interactive), and never read or copy
`~/.local/share/forgejo-cli/keys.json`.

## `fj` gotchas

- **Strip the bidi isolates before parsing `fj` output.** `fj` wraps every interpolated
  field in U+2068/U+2069. They are invisible, survive pipes, and `--style minimal`
  keeps them, so `grep`, `cut` and regexes quietly fail. Pipe through
  `sed $'s/⁨//g; s/⁩//g'` first, or read JSON from the API instead.
- **Never omit a body.** See section 3. This one costs a whole turn.
- Subcommands hang off the object, not off flags: `fj issue view ID comments`, never
  `--comments`.
- `fj repo labels view` shows nothing when the labels are defined on the organization,
  which looks like "no labels". Read them from the API, or `fj org label list ORG`.
  `fj issue edit ... labels -a` checks names against the repository's labels only, so
  for organization labels use the curl row.
- Removing a label by API takes its numeric ID. Get it from
  `fapi "$FJ/repos/O/R/issues/N/labels" | jq '.[] | {id, name}'`.
- Labels given at issue creation must be IDs. Create the issue, then add labels.
- `fj pr comment --help` describes `checkout`. Ignore it: it does post a comment.
- `fj pr status` panics on an already-merged PR after printing the state line. That's
  a CLI bug, not your auth; use `fj pr view` instead.
- `fj pr checkout` would fetch over SSH if SSH were on. Plain `git fetch` (table) is
  more predictable.
- List endpoints page at 50 by default. Pass `?limit=50&page=N` and keep going until
  a short page.
- `Closes OWNER/REPO#N` in a PR body closes the issue when the PR merges, not when it
  opens.

## `fj` and curl, side by side

| Operation | `fj` | curl (`fapi`, `$FJ` from section 1) | Who |
|---|---|---|---|
| Read issue + comments | `fj issue view "$I"`; `fj issue view "$I" comments` | `fapi $FJ/repos/O/R/issues/N`; `.../issues/N/comments` | all |
| List / search issues | `fj issue search -r O/R -l status/review -s open` | `fapi "$FJ/repos/O/R/issues?type=issues&state=open&labels=status/review"` | all |
| Read PR + diff + comments | `fj pr view "$PR"`; `... diff`; `... comments` | `fapi $FJ/repos/O/R/pulls/P`; `.../pulls/P.diff`; `.../issues/P/comments` | all |
| Fetch PR head for local checkout | `git fetch origin refs/pull/P/head:pr-P && git switch pr-P` | same | dev, review, qa |
| Clone over HTTPS | credential helper (section 1), then `git clone https://$H/O/R.git` | same | dev, review, qa |
| Open PR | `fj pr create -r O/R --base MAIN --head BR --body-file F "TITLE"` | `jq -n --arg t T --arg h BR --arg b MAIN --rawfile body F '{title:$t,head:$h,base:$b,body:$body}' \| fapi -X POST $FJ/repos/O/R/pulls -d @-` | dev |
| Edit PR body | `fj pr edit "$PR" body "$(cat F)"` (no `--body-file` here) | `jq -n --rawfile body F '{body:$body}' \| fapi -X PATCH $FJ/repos/O/R/pulls/P -d @-` | dev |
| Comment on issue / PR | `fj issue comment "$I" --body-file F`; `fj pr comment "$PR" --body-file F` | `jq -n --rawfile body F '{body:$body}' \| fapi -X POST $FJ/repos/O/R/issues/N/comments -d @-` | all |
| Inline review comment | None. Forgejo only takes them inside a review, and review endpoints are blocked. Comment on the conversation and cite `path:line` at the head SHA. | none | none |
| Add / remove label | `fj issue edit "$I" labels -a status/qa -r status/review` (repo labels only) | add: `fapi -X POST $FJ/repos/O/R/issues/N/labels -d '{"labels":["status/qa"]}'`; remove: `fapi -X DELETE $FJ/repos/O/R/issues/N/labels/ID` | pm |
| Create issue | `fj issue create -r O/R --body-file F "TITLE"` | `jq -n --arg t T --rawfile body F '{title:$t,body:$body}' \| fapi -X POST $FJ/repos/O/R/issues -d @-` | pm |
| Read CI status | `fj pr status "$PR"` (`--wait` to block); `fj actions tasks -r O/R` | `fapi $FJ/repos/O/R/commits/SHA/status`; `fapi $FJ/repos/O/R/actions/tasks` | all |
| Merge | Nobody. The operator (an approver) or the dispatcher merges. | none | none |

The full command surface is in `command-reference.md`.
