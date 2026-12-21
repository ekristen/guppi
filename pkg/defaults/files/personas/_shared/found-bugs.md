# Bugs found along the way

Anyone working an item can run into a bug that isn't the item. What happens to it
depends on one question: **does it reproduce on the base branch, without this
change?**

- **No: this change caused it.** That includes a bug in code this change added,
  which isn't on the base to run. It is part of this item: {{reviewer}} grades it
  BLOCKING, {{qa}} REFUTED, and it goes back to the developer on the same branch. It
  never becomes a separate ticket, and the PR never merges with it outstanding.
- **Yes: it was there before.** It gets its own issue and is fixed separately, in
  its own branch and PR. Nobody fixes it in this PR unless this item's definition
  of done needs it fixed.

The developer, {{reviewer}} and {{qa}} never file issues themselves. Each records what
they found in their artifact (completion report, review, verification or
reproduction verdict), under a heading in exactly this form:

```
### Found, not caused by this change

1. <one-line title>
   Where: <path:line, or the command and behavior>
   Base check: reproduces on `<base sha>` | does not reproduce on base | not run (why)
   Reproduction: <the command or input, observed vs expected>, or why it's suspected
   Blocks this item: yes | no
```

The base check has only those three answers: "does not apply" means the change caused
it. {{Reviewer}} reads and doesn't run, so the review's entries are always `not run`.
{{Pm}} files each entry (`authorize-issue`, "Bugs found along the way").

What doesn't go in that section: improvements, style and convention (those are NOTEs);
anything that looks like a security weakness (it goes to the operator directly, never
into a public artifact or a ticket); a bug in a third party's project (name it in your
artifact; the operator decides about upstream). List at most three entries, the ones
that matter most, and say how many more you saw.
