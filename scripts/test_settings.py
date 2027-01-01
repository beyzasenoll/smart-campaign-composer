"""Checks that the settings in compose.yaml, .env.example and the Go programs belong together."""

import pathlib
import re
import unittest

PROJECT = pathlib.Path("/project")
BACKEND = PROJECT / "backend"


def compose_settings(file):
    """Finds ${NAME:-default}. Without a default, the value is None."""
    text = (PROJECT / file).read_text()
    return {m[1]: m[2] for m in re.finditer(r"\$\{?(\w+)(?::-([^}]*)\})?", text)}


def passed_on(file):
    """Returns the names of the environment variables that each program gets, by its command."""
    programs = {}
    services = (PROJECT / file).read_text().partition("\nservices:\n")[2]
    for service in re.split(r"^  (?=\w+:$)", services, flags=re.MULTILINE):
        command = re.search(r"^    command: (\w+)$", service, re.MULTILINE)
        environment = re.search(r"^    environment:\n((?:      .*\n)*)", service, re.MULTILINE)
        if command and environment:
            programs[command[1]] = set(re.findall(r"^      (\w+):", environment[1], re.MULTILINE))
    return programs


def settings_read(folder):
    """Finds every setting that the Go code in a folder reads, apart from tests."""
    code = "".join(f.read_text() for f in folder.rglob("*.go") if not f.name.endswith("_test.go"))
    return set(re.findall(r'(?i)\b(?:getenv|lookupenv)\("(\w+)"\)', code))


def example_settings():
    lines = (PROJECT / ".env.example").read_text().splitlines()
    return dict(line.split("=", 1) for line in lines if line and not line.startswith("#"))


class SettingsTest(unittest.TestCase):
    def test_example_matches_compose(self):
        settings = compose_settings("compose.yaml")
        self.assertTrue(settings, "found no settings in compose.yaml")
        self.assertEqual(example_settings(), settings)

    def test_programs_get_what_they_read(self):
        folders = {f.name: f for f in (BACKEND / "cmd").iterdir()}
        found = set()
        for file in ("compose.yaml", "compose.eval.yaml"):
            for name, settings in passed_on(file).items():
                found.add(name)
                with self.subTest(file=file, program=name):
                    self.assertTrue(settings_read(folders[name]), "found no settings in the code")
                    self.assertLessEqual(settings_read(folders[name]), settings)
        self.assertEqual(found, folders.keys())

    def test_only_programs_read_settings(self):
        """Otherwise the test above would miss them. testdb is only for tests."""
        for folder in (BACKEND / "internal").iterdir():
            if folder.name != "testdb":
                self.assertEqual(settings_read(folder), set(), folder.name)

    def test_evals_use_the_same_settings(self):
        """The evals must measure the model that the application uses."""
        settings = compose_settings("compose.eval.yaml")
        self.assertIn("CLAUDE_MODEL", settings)
        self.assertLessEqual(settings.items(), compose_settings("compose.yaml").items())

    def test_default_model_is_the_same_everywhere(self):
        code = (BACKEND / "internal/llm/claude.go").read_text()
        default = re.search(r'DefaultModel = "([^"]+)"', code)[1]
        self.assertEqual(compose_settings("compose.yaml")["CLAUDE_MODEL"], default)

    def test_tests_know_no_key(self):
        """Together with their isolated network, this keeps tests away from the real API."""
        text = (PROJECT / "compose.test.yaml").read_text()
        self.assertNotIn("ANTHROPIC", text)
        self.assertNotIn("env_file", text)


if __name__ == "__main__":
    unittest.main()
