#!/usr/bin/env bash
# reply.sh — build, check and post one templated reply on one public issue.
#
#   reply.sh render TEMPLATE OWNER REPO ISSUE         > /tmp/reply.md
#   reply.sh check  TEMPLATE OWNER REPO ISSUE FILE
#   reply.sh post   TEMPLATE OWNER REPO ISSUE FILE
#
# The reply is built only from facts the pipeline produced (QA's
# reproduction verdict, a merged PR by a roster developer), read by exact
# author login. A stranger's text is never selected, printed or templated.
# `check` re-renders from the forge and requires the file to match byte for
# byte, so nothing but the template and its validated slots can be posted.
#
# Exit codes: 0 ok, 1 error (report it), 3 nothing to do (stop quietly).
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=roster.env
. "$here/roster.env"

die() { echo "reply: $*" >&2; exit 1; }
skip() { echo "reply: nothing to do: $*" >&2; exit 3; }

cmd=${1:-}; tpl=${2:-}; owner=${3:-}; repo=${4:-}; n=${5:-}; file=${6:-}
[[ $cmd =~ ^(render|check|post)$ ]] || die "usage: reply.sh render|check|post TEMPLATE OWNER REPO ISSUE [FILE]"
[[ $tpl =~ ^[a-z-]+$ && -f $here/templates/$tpl.md ]] || die "unknown template '$tpl'"
[[ $owner =~ ^[A-Za-z0-9._-]+$ && $repo =~ ^[A-Za-z0-9._-]+$ && $n =~ ^[0-9]+$ ]] || die "bad target"
if [[ $cmd != render ]]; then [[ -f $file ]] || die "no file '$file'"; fi

api() { gh api "repos/$owner/$repo$1" "${@:2}"; }

# All comments on the issue by one exact login, as a JSON array of {id, body}.
comments_by() {
  api "/issues/$n/comments?per_page=100" --paginate \
    --jq "[.[] | select(.user.login == \"$1\") | {id, body}]" | jq -s 'add // []'
}

# ---- the target -------------------------------------------------------------
[[ $(api "" --jq .private) == false ]] || die "$owner/$repo is not public; replies are for public issues only"
author=$(api "/issues/$n" --jq .user.login)
for a in $TRUSTED_AUTHORS $SELF_LOGIN $QA_LOGIN $DEV_LOGINS; do
  [[ $author == "$a" ]] && skip "the issue was opened by $author"
done

# ---- facts, from trusted authors only -----------------------------------------
sha='' pr='' needed='' trigger=''

# QA's latest reproduction verdict: its first line, its id, the commit it ran.
latest_repro() {
  comments_by "$QA_LOGIN" |
    jq -c '[.[] | select(.body | startswith("**Reproduction:"))] | last // empty'
}

case $tpl in
  reproduced|need-info)
    v=$(latest_repro)
    [[ -n $v ]] || skip "no reproduction verdict from $QA_LOGIN"
    first=$(jq -r '.body | split("\n")[0] | rtrimstr("\r")' <<<"$v")
    want='**Reproduction: CONFIRMED**'
    [[ $tpl == need-info ]] && want='**Reproduction: NOT REPRODUCED**'
    [[ $first == "$want" ]] || skip "latest verdict is '$first', not '$want'"
    trigger=$(jq -r .id <<<"$v")
    sha=$(jq -r '.body | capture("Ran `(?<s>[0-9a-f]{7,40})`").s // empty' <<<"$v")
    [[ $sha =~ ^[0-9a-f]{7,40}$ ]] || die "verdict $trigger names no commit (expected 'Ran \`<sha>\`')"
    sha=${sha:0:12}
    if [[ $tpl == need-info ]]; then
      list=$(jq -r '.body | capture("(?m)^Needs from reporter:(?<l>.*)$").l // empty' <<<"$v")
      for item in $(tr ',' ' ' <<<"$list"); do
        case $item in
          version)     needed+="- the exact version or commit you ran"$'\n' ;;
          config)      needed+="- the configuration you used"$'\n' ;;
          command)     needed+="- the exact command line"$'\n' ;;
          output)      needed+="- the full output, including the error"$'\n' ;;
          environment) needed+="- your operating system, architecture, and how you installed it"$'\n' ;;
          *) die "verdict $trigger asks for '$item', which isn't one of: version config command output environment" ;;
        esac
      done
      [[ -n $needed ]] || skip "the verdict names nothing needed from the reporter"
      needed=${needed%$'\n'}
    fi
    ;;
  fixed)
    [[ $(api "/issues/$n" --jq .state) == closed ]] || skip "the issue is still open"
    pr=$(api "/issues/$n/timeline?per_page=100" --paginate --jq '.[]
          | select(.event == "cross-referenced")
          | .source.issue
          | select(.pull_request.merged_at != null)
          | select(.repository.full_name == "'"$owner/$repo"'")
          | [.user.login, .number] | @tsv' |
        while IFS=$'\t' read -r login num; do
          for d in $DEV_LOGINS; do [[ $login == "$d" ]] && echo "$num"; done
        done | tail -1)
    [[ $pr =~ ^[0-9]+$ ]] || skip "no merged PR by a roster developer references this issue"
    trigger=pr$pr
    ;;
  *) die "template '$tpl' has no facts rule" ;;
esac

marker="<!-- discobox-reply:$tpl:$trigger -->"

# ---- render ---------------------------------------------------------------------
render() {
  local body
  body=$(<"$here/templates/$tpl.md")
  body=${body//\{\{OWNER\}\}/$owner}
  body=${body//\{\{REPO\}\}/$repo}
  body=${body//\{\{SHA\}\}/$sha}
  body=${body//\{\{PR\}\}/$pr}
  body=${body//\{\{NEEDED\}\}/$needed}
  printf '%s\n\n<sub>Automated reply. A maintainer reads every one.</sub>\n%s\n' "$body" "$marker"
}

# ---- check ----------------------------------------------------------------------
check() {
  local f=$1 mine
  cmp -s <(render) "$f" || die "$f is not exactly the rendered template; re-render, never edit"
  grep -q '{{' "$f" && die "unfilled placeholder in $f"
  (( $(wc -c <"$f") <= 2000 )) || die "$f is longer than 2000 bytes"
  grep -Eq '(^|[^A-Za-z0-9_`/.-])@[A-Za-z0-9-]' "$f" && die "$f mentions someone"
  if grep -Eo 'https?://[^ )>]+' "$f" | grep -qv "^https://github.com/$owner/$repo/"; then
    die "$f links outside $owner/$repo"
  fi
  mine=$(comments_by "$SELF_LOGIN")
  jq -e --arg m "$marker" 'any(.[]; .body | contains($m))' <<<"$mine" >/dev/null &&
    skip "already replied ($marker)"
  (( $(jq '[.[] | select(.body | contains("<!-- discobox-reply:"))] | length' <<<"$mine") < MAX_PER_ISSUE )) ||
    skip "this issue already has $MAX_PER_ISSUE automated replies"
}

case $cmd in
  render) render ;;
  check) check "$file"; echo "reply: ok" ;;
  post)
    lock="${TMPDIR:-/tmp}/reply-posted-$owner-$repo-$n"
    [[ -e $lock ]] && die "this box already posted on $owner/$repo#$n; one comment per box"
    check "$file"
    url=$(api "/issues/$n/comments" -F body=@"$file" --jq .html_url)
    : >"$lock"
    echo "$url"
    ;;
esac
