"""Checks that .env.example lists exactly the settings that compose.yaml reads, with their defaults."""

import pathlib
import re
import unittest

PROJECT = pathlib.Path("/project")


def compose_settings():
    """Finds ${NAME:-default}. Without a default, the value is None."""
    text = (PROJECT / "compose.yaml").read_text()
    return {m[1]: m[2] for m in re.finditer(r"\$\{?(\w+)(?::-([^}]*)\})?", text)}


def example_settings():
    lines = (PROJECT / ".env.example").read_text().splitlines()
    return dict(line.split("=", 1) for line in lines if line and not line.startswith("#"))


class SettingsTest(unittest.TestCase):
    def test_example_matches_compose(self):
        settings = compose_settings()
        self.assertTrue(settings, "found no settings in compose.yaml")
        self.assertEqual(example_settings(), settings)


if __name__ == "__main__":
    unittest.main()
