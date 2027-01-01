# AI Session Records

Original Claude Code transcripts (JSONL) for this project, including tool calls, tool results and
subagent sessions. `<session>.jsonl` is the main conversation. Its subagents are in
`<session>/subagents/`, and long command output is in `<session>/tool-results/`.

Not everything is in this public repository, see [Omitted records](#omitted-records).

## Sessions

| Session | Date | In the repository | Contents |
|---|---|---|---|
| `3200247d` | 2026-12-27 | Yes | First attempt. The requirements were missing from the message, so it was restarted. |
| `c592bb9f` | 2026-12-27 to 2027-01-01 | Only its subagents and long command output | Development environment: planning, CLAUDE.md, permission rules, hooks, session export, skills and the review subagent. Then the architecture decisions and all four milestones, each with a spec, implementation, review, fixes and merge: 01 (foundation), 02 (audience rules), 03 (audience and texts from Claude, with evals) and 04 (approval and delivery). Also the main README and these session records. |
| `8fe09b3c` | 2026-12-27 to 2027-01-01 | No | Continues `c592bb9f`. It starts with a copy of that conversation, and then has the final export of these records. |
| `cf26f31f` | 2026-12-27 | No | Automated trial of the review subagent on a fake milestone, started from `c592bb9f`. |
| `349bdf6e` | 2027-01-01 | No | The new design of the page, in parallel with the fixes of milestone 04 in `c592bb9f`. Also a correction in the requirements. |

## Omitted records

| Record | Reason |
|---|---|
| `c592bb9f`, main conversation | Contains the company's original case text and example brief, which are not ours to publish. |
| `8fe09b3c` | The same, because it starts with a copy of `c592bb9f`. |
| `cf26f31f` | Contains the company's original case text. |
| `349bdf6e` | Contains the company's original example brief. |
| ChatGPT conversations | Not exported yet. ChatGPT was used to discuss and prepare some of the prompts. |

The export would have to change these conversations to remove the company's texts, but they should stay intact. So they
are left out as a whole. The developer has the complete exports and can share them privately.

## Subagents of `c592bb9f`

| Subagent | Purpose |
|---|---|
| `ae7c141b`, `a76cef59`, `ad86ac0c`, `a10c0a80` | Looked up Claude Code documentation for the skills and permission rules |
| `ab80dd0c` | Checked milestone 01 against its spec |
| `ad1501fd` | Reviewed the code of milestone 01 |
| `a690ab35` | Looked up which container ports Docker exposes |
| `a1ee6146` | Security review of milestone 01 |
| `a448bc71` | Checked milestone 02 against its spec |
| `a625963c` | Reviewed the code of milestone 02 |
| `ac6801c3` | Security review of milestone 02 |
| `a3d3efaf` | Checked milestone 03 against its spec |
| `ae6b0943` | Reviewed the code of milestone 03 |
| `a21388ad` | Security review of milestone 03 |
| `a58f2c95` | Checked milestone 04 against its spec |
| `af4f3e6f` | Reviewed the code of milestone 04 |
| `ad57c577` | Security review of milestone 04 |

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
