"""Offline fixtures for the only publishable Terraform output."""

import json
from pathlib import Path
import subprocess
import unittest


SHA = "a" * 40
SUMMARY = {
    "type": "change_summary",
    "@message": "private description",
    "changes": {"operation": "plan", "add": 1, "change": 2, "remove": 3, "extra": "private"},
}


def sanitize(*events):
    return subprocess.run(
        ["jq", "-en", "--arg", "sha", SHA, "-f", "plan-summary.jq"],
        cwd=Path(__file__).parent,
        input="\n".join(map(json.dumps, events)),
        capture_output=True,
        text=True,
        check=False,
    )


class PlanEvidence(unittest.TestCase):
    def test_only_counts_and_commit(self):
        result = sanitize({"type": "planned_change", "address": "private"}, SUMMARY)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), {"sha": SHA, "add": 1, "change": 2, "remove": 3})

    def test_refuse_ambiguous_missing_or_unsafe_counts(self):
        for events in [[], [SUMMARY, SUMMARY], [{"type": "diagnostic"}]]:
            self.assertNotEqual(sanitize(*events).returncode, 0)
        for bad in ["private", -1, 1.5, None, True]:
            result = sanitize(dict(SUMMARY, changes=dict(SUMMARY["changes"], add=bad)))
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
