# Labels

The label vocabulary is `roles/labels.json` in the configuration: each label's name,
color, whether its scope is exclusive, and a description of under 100 characters
(GitHub's limit) that the forge shows. The rules the personas follow (who writes
which label, exclusivity, what `needs/` and `class/security` mean) are in
`personas/_shared/pipeline.md`, which every persona is given. `config check` holds
the two together: every label the pipeline names is in the vocabulary, and every
label has a description. This file is what neither of them says: why the vocabulary
is the shape it is. It replaces the configuration's old `docs/labels.md` (removed
2026-12-16), a third copy that had to change with the other two.

## Who creates labels

`guppi labels [--apply]`, as the dispatcher: it compares each repository's labels
with the vocabulary, creates what is missing and fixes what differs, and leaves a
repository's own labels alone. Nobody in the roster creates one: neither of Khan's
roles grants the create route. One gap a role can't close: GitHub's add-labels
endpoint creates a label the repository lacks, so Khan reads the repository's labels
before applying one and reports a missing value instead. On Forgejo, applying an
unknown label fails.

## Exclusivity

Forgejo scopes labels by `/` and an **exclusive** label removes the other values of
its scope when applied, so `status/` and `class/` are created exclusive. GitHub has
no such thing: there, exclusivity is the mover's procedure (add, remove the old,
read back one).

## What is deliberately absent

- **No `priority/` scope.** Ranking is Khan's, per portfolio, and every ranking names
  what it displaces; a label can't carry that, and one anyone with triage access can
  set becomes the volume signal Khan is told to ignore. Order is milestones and
  Khan's backlog report.
- **No `portfolio/` scope.** Which portfolio an item is in is decided by its
  repository's owner, and held by credentials. A label restating it would invite
  something downstream to trust the label instead.
- **No agent names in labels.** The portfolio's stages decide who does what; a label
  naming an agent puts today's roster into every issue database and reads like a
  dispatch. A `status/` value names the position, never who holds it.
- **No "waiting on the operator" label.** It is `status/idea`, `status/drafted`,
  `status/merge` or any `needs/decision`: a saved search, not a fifth label.

## Colors

The planning half is blues and purples, waiting on the operator is yellow and pink,
the active pipeline runs green through teal to orange, terminals and `blocked` are
greys, `class/` values are distinct saturated hues, and `needs/` values are pale warm
tones so they read as overlays. Hex values carry no leading `#`.
