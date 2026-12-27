#!/usr/bin/env python3
"""Copy this project's Claude Code transcripts to ai-sessions/, redacting personal data.

Only the sensitive values are replaced; everything else is copied byte for byte. Each file is
checked before it is written, so a file that fails a check never reaches the repository.
Exports are never deleted, even if Claude Code has cleaned up the original.
"""
import json
import os
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SOURCE = Path.home() / ".claude" / "projects" / re.sub(r"[^A-Za-z0-9]", "-", str(ROOT))
TARGET = ROOT / "ai-sessions"

API_KEY = re.compile(r"sk-ant-[A-Za-z0-9_-]{20,}")
EMAIL = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}")
PUBLIC_EMAIL = re.compile(r"noreply|@example\.(com|org|net)$|^git@")


def git_config(key):
    result = subprocess.run(
        ["git", "config", "--get-all", key], cwd=ROOT, capture_output=True, text=True
    )
    return [line.strip() for line in result.stdout.splitlines() if line.strip()]


def find_sensitive_values(texts):
    """Map each value to its placeholder. Values are read from this machine, never hardcoded."""
    values = {e: "[REDACTED_EMAIL]" for e in git_config("user.email") if "noreply" not in e}
    if os.environ.get("ANTHROPIC_API_KEY"):
        values[os.environ["ANTHROPIC_API_KEY"]] = "[REDACTED_API_KEY]"
    for text in texts:
        for email in re.findall(r"The user's email address is (\S+@\S+?)\.\s", text):
            values[email] = "[REDACTED_EMAIL]"
        for field in ("accountUuid", "organizationUuid", "account"):
            for value in re.findall(rf'"{field}":"([0-9a-f-]{{32,}})"', text):
                values[value] = "[REDACTED_ACCOUNT_ID]"
    values[Path.home().name] = "[REDACTED_USER]"
    return values


def redact(text, values, keep):
    """Replace every sensitive value, but leave public names such as the Git username intact."""
    text = API_KEY.sub("[REDACTED_API_KEY]", text)
    # Longest first, so that a value isn't missed because it starts with a shorter one.
    ordered = sorted([*values, *keep], key=len, reverse=True)
    pattern = re.compile("|".join(re.escape(v) for v in ordered))
    return pattern.sub(lambda m: values.get(m.group(), m.group()), text)


def check(name, original, redacted, values, keep):
    if original.count("\n") != redacted.count("\n"):
        sys.exit(f"{name}: line count changed")
    if name.endswith((".jsonl", ".json")):
        lines = redacted.rstrip("\n").split("\n") if name.endswith(".jsonl") else [redacted]
        for number, line in enumerate(lines, 1):
            try:
                json.loads(line)
            except ValueError as error:
                sys.exit(f"{name}:{number}: not valid JSON after redaction: {error}")
    for public in keep:
        if any(v in public for v in values):
            redacted = redacted.replace(public, "")
    if API_KEY.search(redacted) or any(v in redacted for v in values):
        sys.exit(f"{name}: a sensitive value is still present")


def main():
    files = sorted(
        p for p in SOURCE.rglob("*")
        if p.is_file() and p.relative_to(SOURCE).parts[0] != "memory"
    )
    if not files:
        sys.exit(f"no transcripts found in {SOURCE}")
    texts = {p: p.read_bytes().decode("utf-8") for p in files}
    values = find_sensitive_values(texts.values())
    keep = git_config("user.name")

    other_emails = set()
    for path, text in texts.items():
        name = str(path.relative_to(SOURCE))
        redacted = redact(text, values, keep)
        check(name, text, redacted, values, keep)
        output = TARGET / name
        output.parent.mkdir(parents=True, exist_ok=True)
        output.write_bytes(redacted.encode("utf-8"))
        other_emails |= {e for e in EMAIL.findall(redacted) if not PUBLIC_EMAIL.search(e)}
        print(f"exported {name} ({text.count(chr(10))} lines)")

    if other_emails:
        print("\nOther email addresses, left unchanged. Review before committing:")
        print("\n".join(f"  {e}" for e in sorted(other_emails)))


if __name__ == "__main__":
    main()
