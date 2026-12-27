---
name: milestone-review
description: Review a finished milestone against its spec, the project rules and the code, without fixing anything.
argument-hint: "[spec number]"
disable-model-invocation: true
---

# Review a milestone

Spec: $ARGUMENTS

Report only. Don't change any project files during the review.

1. Save the full diff to a temporary file outside the repository: everything since the branch left
   `main`, including uncommitted and new files. Leave out `ai-sessions/`.
2. Run `make test` and keep the real output.
3. Give the `requirements-reviewer` agent the paths of the spec and the diff. Don't tell it what you
   think of the code or how it was built.
4. Run the built-in `code-review` skill on the branch. If the diff touches untrusted input, SQL
   building, credentials or personal data, run `security-review` too.
5. Check every finding against the code yourself. Drop the ones that are wrong, and say which.
6. Check that CLAUDE.md, `DECISIONS.md` and `assumptions.md` still match the code.

## Report

- **Result:** ready to merge or not, in one sentence.
- **Criteria:** each one as met, unmet or unproven, with the test or file that shows it.
- **Findings:** most serious first, each with file, line and a concrete way it fails.
- **Tests:** what ran and the result.
- **Check it yourself:** commands and clicks, with what the user should see.
- **Not verified:** anything that wasn't checked.

Then **stop**. The user decides which findings to fix. Fix those with the `tdd` skill, in new commits.
