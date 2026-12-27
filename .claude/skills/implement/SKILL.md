---
name: implement
description: Implement the next acceptance criterion of an approved spec, one small slice at a time.
argument-hint: "[spec number] [criterion]"
disable-model-invocation: true
---

# Implement one slice

Target: $ARGUMENTS

1. Read the spec in `docs/specs/`. Stop if its status isn't `Approved`, or if it depends on an `Open`
   item in `assumptions.md`.
2. Take the given criterion, or the first one that isn't checked. Do only that one.
3. If we are on `main`, propose a milestone branch and ask before creating it.
4. List the test cases in plain words, including failure cases, and say which files will change. If
   the criterion can't be tested first (Docker setup, styling, prompt wording), say how it will be
   checked instead. **Stop until the user agrees.**
5. Build it with the `tdd` skill, or with the agreed check.
6. Run `make test`. If that target doesn't exist yet, say so and run what does exist.
7. Tick the criterion in the spec only if it is verified, and add how, for example
   `(verified: TestCheckSMS)`. Verified means one of these:
   - A test that would fail without this behavior ran in this session and passed. Every part of the
     criterion is covered, including its failure cases.
   - It can't be tested automatically, and the user has done the agreed check and confirmed it.

   Otherwise leave it unticked and say what is missing. If a later change breaks a ticked
   criterion, untick it.
8. Update CLAUDE.md if a command, folder or rule changed.
9. Hand over and **stop**:
   - what changed and why
   - the test results, including failures, and whether the criterion was ticked
   - how the user can check it themselves
   - a suggested commit message

Don't commit, and don't start the next criterion, until the user says so.
