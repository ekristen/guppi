# Skills: change them, drop them, bring your own

A skill tells an agent how to do one job, such as reviewing a PR. guppi ships one
for each job its agents do, and each persona's `skills:` names the ones it
holds. Your configuration (`~/.config/guppi`) is laid over what guppi ships. You
never edit guppi's copy: you write files of your own beside it.

## Add to a shipped skill

Write `skills/<name>/SKILL.local.md`. guppi puts it into that skill, ahead of the
skill's closing `## Prohibited` section, so the skill still ends with its rules:

```markdown
<!-- skills/review-pr/SKILL.local.md -->
## This team's conventions

- Every exported function has a doc comment; a missing one is a NOTE.
```

You keep getting guppi's improvements to the rest of the skill.

## Replace a shipped skill's file

Write a file at the same path, such as `skills/review-pr/SKILL.md`, and it
replaces guppi's. To start from guppi's, copy it from `pkg/defaults/files/` in
guppi's source. The rest of the skill's files stay guppi's.

A replaced file no longer gets guppi's changes. `guppi config diff --shipped`
shows each file you replaced against the one this guppi ships, so after an
upgrade it shows what guppi changed.

## Bring your own skill

Write `skills/<name>/SKILL.md`, with the usual frontmatter, then give it to a
persona:

```yaml
# personas/reviewer/persona.yaml
skills+: [house-style]        # adds to the shipped list
```

`skills: [...]` without the `+` replaces the persona's list, which is how a
persona drops a shipped skill. guppi's own skills follow a house layout (a
`## Not this skill` section and a closing `## Prohibited` section). `config check`
holds guppi's skills to it, and only warns on yours.

## Choose which shipped skills you have

`skills/shipped.yaml`:

```yaml
keep: all                      # the default: every shipped skill
# keep: none                   # none: your configuration brings every skill
# keep: [gh, fj, review-pr]    # only these
```

A skill of your own is used whatever `keep` says, including one with a shipped
skill's name. If a persona still names a shipped skill you didn't keep, the
check tells you, and you keep it or take it out of that persona's `skills:`.

`guppi config check` builds all of this the way a launch does, so run it after
any change.
