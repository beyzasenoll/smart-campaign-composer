# AI Session Records

Original Claude Code transcripts (JSONL) for this project, including tool calls, tool results and
subagent sessions. `<session>.jsonl` is the main conversation. Its subagents are in
`<session>/subagents/`.

The transcript files are not in the repository yet. They will be added in a separate commit.

## Sessions

| Session | Date | Contents |
|---|---|---|
| `3200247d` | 2026-12-27 | First attempt. The requirements were missing from the message, so it was restarted. |
| `c592bb9f` | 2026-12-27 | Development environment: planning, CLAUDE.md, permission rules, hooks, session export, skills and the review subagent. |
| `cf26f31f` | 2026-12-27 | Automated trial of the review subagent on a fake milestone, started from `c592bb9f`. |

## Export and redaction

`make export-sessions` copies the transcripts and replaces only these values:

| Placeholder | Replaces |
|---|---|
| `[REDACTED_EMAIL]` | The developer's email address |
| `[REDACTED_USER]` | The local username, mostly in file paths |
| `[REDACTED_ACCOUNT_ID]` | Claude account and organization IDs |
| `[REDACTED_API_KEY]` | Anthropic API keys |

Everything else is copied unchanged. These placeholders can also appear in the original
conversation, where the export script itself was written and discussed.

A session can't record its own ending, so each one is exported again after it has finished.
