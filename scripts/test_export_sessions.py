"""Tests for export_sessions.py.

Each test runs the real script as a separate process, with a temporary home folder and made-up
transcripts, so it never reads real ones.
"""
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("export_sessions.py")

USERNAME = "adal"
PUBLIC_NAME = "adal-dev"  # Contains the username, but is public on GitHub.
EMAIL = "ada@private.test"
ACCOUNT = "11111111-aaaa-4bbb-8ccc-222222222222"
ORGANIZATION = "33333333-dddd-4eee-8fff-444444444444"
ACCOUNT_HASH = "5f" * 32
# Built from parts so that secret scanners don't mistake it for a real key.
API_KEY = "sk-ant-" + "madeup-" * 6


class ExportSessionsTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()

        self.project = self.root / "project"
        (self.project / "scripts").mkdir(parents=True)
        shutil.copy(SCRIPT, self.project / "scripts")
        self.create_home(USERNAME, PUBLIC_NAME)

    def create_home(self, username, public_name):
        """Create and use a home folder for this username, with this name in the Git settings."""
        self.home = self.root / "home" / username
        self.home.mkdir(parents=True)
        (self.home / ".gitconfig").write_text(
            f"[user]\n\tname = {public_name}\n\temail = {EMAIL}\n"
        )
        folder = re.sub(r"[^A-Za-z0-9]", "-", str(self.project))
        self.source = self.home / ".claude" / "projects" / folder

    def export(self, files, **env):
        """Write the transcripts, run the script and return the finished process."""
        for name, content in files.items():
            path = self.source / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(content.encode("utf-8"))
        return subprocess.run(
            [sys.executable, str(self.project / "scripts" / SCRIPT.name)],
            env={"HOME": str(self.home), "PATH": os.environ["PATH"], **env},
            capture_output=True,
            text=True,
        )

    def export_ok(self, content, **env):
        """Export one transcript that should succeed, and return the result."""
        result = self.export({"s1.jsonl": content}, **env)
        self.assertEqual(result.returncode, 0, result.stderr)
        return self.exported("s1.jsonl")

    def exported(self, name):
        return (self.project / "ai-sessions" / name).read_bytes().decode("utf-8")

    def test_replaces_email_from_git_settings(self):
        self.assertEqual(
            self.export_ok(f'{{"text":"write to {EMAIL} today"}}\n'),
            '{"text":"write to [REDACTED_EMAIL] today"}\n',
        )

    def test_replaces_email_known_only_from_transcript(self):
        self.assertEqual(
            self.export_ok(
                '{"text":"The user\'s email address is other@private.test. Use it."}\n'
                '{"text":"sent to other@private.test"}\n'
            ),
            '{"text":"The user\'s email address is [REDACTED_EMAIL]. Use it."}\n'
            '{"text":"sent to [REDACTED_EMAIL]"}\n',
        )

    def test_replaces_username_but_keeps_public_name(self):
        self.assertEqual(
            self.export_ok(f'{{"cwd":"/Users/{USERNAME}/code","author":"{PUBLIC_NAME}"}}\n'),
            f'{{"cwd":"/Users/[REDACTED_USER]/code","author":"{PUBLIC_NAME}"}}\n',
        )

    def test_replaces_username_that_resembles_the_public_name(self):
        for username, public_name in [
            ("adalovelace", "ada lovelace"),
            ("ada-private", "ada"),
            ("lovelace", "ada lovelace"),
        ]:
            with self.subTest(username=username, public_name=public_name):
                self.create_home(username, public_name)
                self.assertEqual(
                    self.export_ok(f'{{"cwd":"/Users/{username}/code","author":"{public_name}"}}\n'),
                    f'{{"cwd":"/Users/[REDACTED_USER]/code","author":"{public_name}"}}\n',
                )

    def test_stops_when_the_public_name_hides_the_username(self):
        self.create_home("adalove", "dev-ada")
        # "dev-ada" is kept, which leaves the end of the username behind it.
        result = self.export({"s1.jsonl": '{"branch":"dev-adalove"}\n'})
        self.assertIn("a sensitive value is still present", result.stderr)
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.project / "ai-sessions" / "s1.jsonl").exists())

    def test_replaces_account_ids_everywhere(self):
        self.assertEqual(
            self.export_ok(
                f'{{"text":"folder {ORGANIZATION}_{ACCOUNT}, hash {ACCOUNT_HASH}"}}\n'
                f'{{"accountUuid":"{ACCOUNT}","organizationUuid":"{ORGANIZATION}"}}\n'
                f'{{"account":"{ACCOUNT_HASH}"}}\n'
            ),
            '{"text":"folder [REDACTED_ACCOUNT_ID]_[REDACTED_ACCOUNT_ID],'
            ' hash [REDACTED_ACCOUNT_ID]"}\n'
            '{"accountUuid":"[REDACTED_ACCOUNT_ID]","organizationUuid":"[REDACTED_ACCOUNT_ID]"}\n'
            '{"account":"[REDACTED_ACCOUNT_ID]"}\n',
        )

    def test_replaces_api_key_by_pattern(self):
        self.assertEqual(
            self.export_ok(f'{{"text":"key={API_KEY} end"}}\n'),
            '{"text":"key=[REDACTED_API_KEY] end"}\n',
        )

    def test_replaces_api_key_from_environment(self):
        self.assertEqual(
            self.export_ok('{"text":"key=unusual-format end"}\n', ANTHROPIC_API_KEY="unusual-format"),
            '{"text":"key=[REDACTED_API_KEY] end"}\n',
        )

    def test_changes_nothing_else(self):
        # The same text, once with personal data and once with placeholders.
        template = (
            '{"text":"first\\n%(email)s\\t%(user)s","n":1.50,"big":1e21}\n'
            '{ "spacing" : "kept",  "turkish":"şğıİ öçü", "escaped":"\\u015f\\/" }\n'
            '{"separator":"a\u2028b\u2029c","emoji":"🎉","sha":"%(hash)s"}\n'
            '{"last":"line without a line break"}'
        )
        public_hash = "ab" * 20
        original = template % {"email": EMAIL, "user": USERNAME, "hash": public_hash}
        expected = template % {
            "email": "[REDACTED_EMAIL]",
            "user": "[REDACTED_USER]",
            "hash": public_hash,
        }
        self.assertEqual(self.export_ok(original), expected)

    def test_exports_subagents_and_tool_results_but_not_memory(self):
        result = self.export(
            {
                "s1.jsonl": '{"main":1}\n',
                "s1/subagents/agent-a.jsonl": f'{{"text":"{EMAIL}"}}\n',
                "s1/tool-results/out.txt": f"not JSON, {API_KEY}\n",
                "memory/notes.md": "private\n",
            }
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.exported("s1.jsonl"), '{"main":1}\n')
        self.assertEqual(
            self.exported("s1/subagents/agent-a.jsonl"), '{"text":"[REDACTED_EMAIL]"}\n'
        )
        self.assertEqual(
            self.exported("s1/tool-results/out.txt"), "not JSON, [REDACTED_API_KEY]\n"
        )
        self.assertFalse((self.project / "ai-sessions" / "memory").exists())

    def test_damaged_transcript_stops_the_export(self):
        result = self.export({"s1.jsonl": '{"ok":1}\n{"cut off\n'})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("s1.jsonl:2:", result.stderr)
        self.assertFalse((self.project / "ai-sessions" / "s1.jsonl").exists())

    def test_no_transcripts_is_an_error(self):
        result = self.export({})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("no transcripts found", result.stderr)


if __name__ == "__main__":
    unittest.main()
