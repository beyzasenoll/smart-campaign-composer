---
name: to-spec
description: Turn an agreed milestone into a short spec with numbered acceptance criteria.
argument-hint: "[milestone]"
disable-model-invocation: true
---

# Write a milestone spec

Milestone: $ARGUMENTS

1. Read `docs/requirements.md`, `assumptions.md`, `DECISIONS.md` (if it exists) and earlier specs in
   `docs/specs/`.
2. List what is unclear, contradictory or undecided for this milestone. Ask about each point and
   recommend an answer. Never fill a gap with a guess. **Stop here until the user has answered.**
3. Record the answers: what a requirement means goes in `assumptions.md`, technical choices go in
   `DECISIONS.md` with the alternatives.
4. Write `docs/specs/NN-name.md` with the next free number, using the format below.
5. Show the spec and **stop**. It can be implemented only after the user approves it. Then set its
   status to `Approved`.

## Format

```markdown
# NN: Name

Status: Draft

## Goal
One or two sentences, from the marketer's point of view where possible.

## Acceptance criteria
- [ ] AC-1: Observable behavior that a test or a manual check can prove.

## Edge cases
Which criterion covers each one.

## Out of scope
What a reader might expect here but won't find.
```

## Criteria rules

- One behavior each, small enough for one commit where possible.
- Describe what happens, not how it is built.
- Include the failure cases, not only the successful path.
- Cover every rule in CLAUDE.md that this milestone touches.
