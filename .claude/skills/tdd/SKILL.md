---
name: tdd
description: Test-first process for one behavior or bug fix. Use when writing or fixing logic such as validation, content limits, segment rules, retries, rate limiting, idempotency or consent checks, and when fixing a review finding. Not for Docker setup, styling or prompt wording.
---

# Test first

Work on one behavior at a time.

1. **Red.** Write one test for the behavior. Run it and show the failure. It must fail because the
   behavior is missing. A compile error or a broken fixture doesn't count: add an empty function
   and run it again. If it passes straight away, stop and explain why.
2. **Green.** Write the least code that passes. Run the package's tests and show the result.
3. **Refactor.** Tidy names and duplication while the tests stay green. Skip it if nothing needs it.
4. Repeat for the next case.

For a bug, first write a test that reproduces it.

## Rules

- Never weaken, skip or delete a test to make it pass. If a test is wrong, say why and ask first.
- Test behavior through the public API, not internal details.
- No real waiting and no real network. Use a fake clock and the mock provider.
- Never call the real Claude API. Use the mock LLM, and include invalid model output as a case.
- Run concurrent code with `-race`.

In Go, `golang-testing` covers how tests should look. This skill covers the order of work.
