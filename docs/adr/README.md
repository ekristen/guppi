# Architecture Decision Records

An ADR records a decision, the alternatives rejected, and why, at the time it was
made. guppi follows discobox's ADR process.

## When to write one

Only when either is true:

- A plausible alternative was rejected for a non-obvious reason.
- Something was deferred with a specific condition for revisiting it.

Otherwise skip the ADR and update the relevant doc in `docs/` or `docs/design/`.
Most changes don't need one.

## Rules

- **Immutable.** Never edit an accepted ADR's decision. A new ADR supersedes it
  and links back; mark the old one `Superseded by <id>`, or name the part
  superseded in its `Status` line. An ADR's ID is as immutable as its text: never
  renumber one.
- **Mechanical corrections are not edits.** A wrong identifier in an accepted ADR
  may be fixed in place when the fix changes what the text points at and not what
  it decides: a heading whose ID disagrees with its file name, a link to a file
  that moved or never existed, a cross-reference that cites the wrong ADR or
  section for what it plainly means, or the `Status`/`Supersedes` lines of a
  supersession. Anything that changes a reader's understanding of the decision is
  a decision change: supersede.
- **Not the current state.** ADRs are history. The user docs (`docs/`) and the
  design notes (`docs/design/`) describe what exists; when an ADR's work lands,
  they change with the code, and the ADR keeps only the why. The agents working
  on guppi read the docs, not the ADRs.

## Status lifecycle

`Proposed` → `Accepted` → (`Superseded by <id>`)

Use `Rejected` for decisions considered and declined; keep the file.

## Identifiers

An ADR's ID is `YY-MM-DD-RRR`: the date it was written, plus three random decimal
digits. It is generated, never allocated from a sequence, so two branches in
flight can't claim the same one.

```bash
python3 -c "import secrets; print(f'{secrets.randbelow(1000):03d}')"
```

- Filename `YY-MM-DD-RRR-<slug>.md`, heading `# YY-MM-DD-RRR — Title`, cited in
  prose and code comments as `ADR 26-12-21-647` or `ADR 26-12-21-647 §3`.
- Under the heading, before the first `##` section, a `- **Status**: …` line
  saying where the ADR stands and what it supersedes, amends or narrows.
- The date is fixed when the file is created. Where it and the `Date` header
  disagree (an ADR written before a long review), the header is authoritative.
- If two branches draw the same ID, re-roll the suffix on one of them.

## Workflow

1. **Decide first.** Draft the ADR as `Proposed` and land it on its own, before
   implementation. The ADR's PR is where the review happens, and merging it means
   accepted: the PR flips `Status` to `Accepted` before it merges. The status
   lives in the ADR's own `Status` line, and nowhere else.
2. **The accepted ADR is the spec** while implementation is in flight. The docs
   never describe in-progress or planned work, only what exists.
3. **The docs ride the code.** Each change that alters behavior updates the
   affected docs in the same change, not as a follow-up.
4. **Plans are not documents.** Sequencing, checklists and rollout order live in
   the issue or branch driving the work; they are meant to go stale.
5. **Wrong decisions:** an `Accepted` ADR may still be amended while nothing has
   shipped against it. Once implementation has landed, supersede instead.

## Index

The index is printed from the ADR files, never kept in a file, so an ADR's PR adds
only its own file and no two open ADR PRs conflict:

```bash
grep -H -m1 -E '^- \*\*Status\*\*' docs/adr/[0-9]*.md
```

Never add an index table or list of ADRs to this README.
