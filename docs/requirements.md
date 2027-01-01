# Requirements

What Smart Campaign Composer has to do, summarized in our own words. Open questions and how we
interpret unclear points are in [assumptions.md](../assumptions.md).

## Purpose

Marketers write what they want in plain language, and the application turns it into a campaign.
Claude works out who should receive it and drafts the SMS and email text. A person reviews the
result, adjusts it, approves it, and then watches the messages go out.

A typical brief: "Remind shoppers in Istanbul who left items in their basket in the last 30
days without buying. Offer 30% off, and sound friendly and brief."

## The flow

1. The marketer types a brief.
2. Claude proposes an audience rule.
3. The backend checks the rule and shows how many people match.
4. SMS and email drafts appear on screen while Claude is still writing them.
5. The marketer previews the drafts, changes them if needed, and approves.
6. Approved messages wait in a queue, and background workers hand them to a fake provider.
7. A dashboard shows progress as it happens.

## Audience

- Claude describes the audience as structured JSON, never as SQL that gets run.
- The backend accepts only the fields and operators it knows, and checks every rule before use.
- People are contacted on a channel only if they agreed to that channel.
- Someone can withdraw that consent after the campaign is approved, and this must be respected.

## Content

- Text can contain variables such as `{{first_name}}`, filled in for each person.
- Length limits: 160 characters for an SMS, 80 for an email subject. They apply to the final text,
  after the variables are filled in.
- Drafts are streamed to the browser.
- The marketer can edit the drafts before approving. What happens to later edits is covered in
  `CLAUDE.md` and `assumptions.md`.

## Delivery

- Sending happens in the background through a queue.
- SMS and email each have a ceiling of 100 messages per second. Adding workers must not raise it.
- Nobody gets the same message twice, even if the campaign is approved more than once.
- Temporary failures are retried according to a deliberate strategy.
- When the provider answers HTTP 429, wait as long as its `Retry-After` header says. The header can
  hold a number of seconds or an HTTP date.
- The design has to cover a lost connection after the provider has already taken the message, when
  we never see its answer.

## Monitoring

- Live delivery status for each campaign.
- A metrics endpoint. The path is up to us.
- Health check endpoints.
- Clear error messages and useful logs.

## Use of Claude

- Responses follow a defined JSON structure and are checked before anything relies on them.
- Malformed or surprising responses are handled, not just the good ones.
- The brief is untrusted text, and the design accounts for prompt injection.
- The API key comes from `ANTHROPIC_API_KEY`, and the repository includes a `.env.example`.
- Without a key, a mock model runs the whole flow. Tests always use the mock.
- We can show how well segments and content match what was asked, for example with a small set of
  sample briefs and expected results.
- Trying the real API is optional. If we do, the results are written down with evidence.

## Test data and fake provider

- A few thousand invented users. We choose the fields; likely ones are name, email, phone, city,
  purchase history and consent per channel.
- The fake SMS and email provider behaves like a real one on a bad day: slow answers, errors,
  timeouts and HTTP 429.
- No message ever reaches a real person.

## Technology

Go for the backend, Vue.js for the frontend, Claude as the model. Everything else is our choice and
needs a reason.

## What the repository must contain

- Public hosting on GitHub or GitLab.
- `docker compose up` starts everything, including seed data and the fake provider, with no `.env`.
- `make test` runs the tests with only Make and Docker installed.
- `README.md`: setup, architecture overview and known limitations.
- `DECISIONS.md`: the important technical choices, what else we considered, and the trade-offs.
- `CLAUDE.md`: kept in line with the code, as are any rules, skills and hooks.
- `ai-sessions/`: the original JSONL transcripts of every Claude Code session, with tool calls and
  results. Keys, credentials and personal data are redacted, and nothing else is altered. Text
  exports don't replace them. They should show that we question AI suggestions and check the code.
- A note on any other AI tool used, what it was for, and its session records. They are required for
  every AI tool, not only for Claude Code.
- A Git history of small, meaningful commits that is never rewritten and contains no secrets.

## Optional, only after the core works

Scheduled campaigns, A/B tests, content in the user's own language, and a CI pipeline.
