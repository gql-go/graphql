import io
import json
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import Mock, patch

import release_scope as scope


class ReleaseScopeTests(unittest.TestCase):
    def setUp(self):
        self.raw_plan = {
            "version": "v0.20.0",
            "milestone": 1,
            "mode": "report",
            "phase": "development",
            "review_date": None,
            "deliverables": [
                {"name": "Model operations", "required": True, "issues": [449, 450]},
                {"name": "Optional helper", "required": False, "issues": [454]},
            ],
            "dependencies": {"449": [450]},
            "stabilization": [],
        }
        self.plan = scope.load_plan(json.dumps(self.raw_plan))
        self.issues = {
            number: {"state": "open", "milestone": {"number": 1}, "labels": []}
            for number in (449, 450, 454)
        }
        self.github = Mock()
        self.github.issue.side_effect = self.issues.__getitem__
        self.github.milestone.return_value = {"state": "open", "title": "v0.20.0"}
        self.github.blockers.return_value = []
        self.github.pull_files.return_value = [{"filename": "query.go", "status": "modified"}]
        self.pull = {
            "number": 10,
            "state": "open",
            "title": "feat: register queries",
            "labels": [],
            "body": "Fixes #450\n\nAlso see #123.",
            "base": {"ref": "master"},
            "head": {"sha": "the-head-sha"},
        }
        self.github.open_pulls.return_value = [self.pull]

    def test_pilot_plan(self):
        path = Path(scope.__file__).parents[1] / "release-plan.json"
        plan = scope.load_plan(path.read_text(encoding="utf-8"))
        self.assertIn(457, plan["admitted"])

    def test_plan_rejects_duplicate_and_cyclic_dependencies(self):
        self.raw_plan["deliverables"][1]["issues"] = [449]
        with self.assertRaisesRegex(ValueError, "repeated issue"):
            scope.load_plan(json.dumps(self.raw_plan))
        self.raw_plan["deliverables"][1]["issues"] = [454]
        self.raw_plan["dependencies"]["450"] = [449]
        with self.assertRaisesRegex(ValueError, "cycle"):
            scope.load_plan(json.dumps(self.raw_plan))

    def test_start_checks_approval_and_dependencies(self):
        self.assertIn("outside the approved", scope.start_findings(self.plan, self.github, 99)[0])
        self.assertEqual(scope.start_findings(self.plan, self.github, 449), ["#449 is blocked by #450."])
        self.issues[450]["state"] = "closed"
        self.issues[449]["labels"] = [{"name": "needs-design"}]
        self.assertIn("needs-design", scope.start_findings(self.plan, self.github, 449)[0])
        self.issues[449]["labels"] = []
        self.github.blockers.return_value = [
            {"state": "closed", "state_reason": "not_planned", "html_url": "https://example.com/issues/2"}
        ]
        self.assertIn("blocked by https://example.com/issues/2", scope.start_findings(self.plan, self.github, 449)[0])
        self.github.blockers.return_value = []
        self.assertEqual(scope.start_findings(self.plan, self.github, 449), [])

    def test_pr_rechecks_scope_after_issue_moves(self):
        self.assertEqual(scope.pull_findings(self.plan, self.github, self.pull), [])
        self.issues[450]["milestone"] = {"number": 2}
        self.assertIn("must belong to milestone", scope.pull_findings(self.plan, self.github, self.pull)[0])
        self.pull["body"] = "Discussed in #450."
        self.assertIn("Link an issue", scope.pull_findings(self.plan, self.github, self.pull)[0])

    def test_freeze_and_stabilization(self):
        self.plan["phase"] = "frozen"
        self.pull["title"] = "fix: stabilize queries"
        self.assertIn("stabilization", scope.pull_findings(self.plan, self.github, self.pull)[0])
        self.plan["stabilization"] = [450]
        self.assertEqual(scope.pull_findings(self.plan, self.github, self.pull), [])
        self.pull["title"] = "feat: add another query"
        self.assertIn("release is frozen", scope.pull_findings(self.plan, self.github, self.pull)[0])

    def test_scope_change_requires_plan_only_pr(self):
        self.github.pull_files.return_value.append({"filename": scope.PLAN_PATH, "status": "modified"})
        self.assertIn("plan-only", scope.pull_findings(self.plan, self.github, self.pull)[0])
        self.github.pull_files.return_value = [{"filename": scope.PLAN_PATH, "status": "modified"}]
        self.pull["title"] = "chore: approve release plan"
        self.github.proposed_plan.return_value = json.dumps(self.raw_plan)
        self.assertEqual(scope.pull_findings(self.plan, self.github, self.pull), [])
        self.github.proposed_plan.return_value = "not JSON"
        self.assertIn("invalid", scope.pull_findings(self.plan, self.github, self.pull)[0])

    def test_report_and_enforce_publish_different_statuses(self):
        self.pull["body"] = None
        with redirect_stdout(io.StringIO()) as output:
            scope.reconcile_pulls(self.plan, self.github)
            sha, state, description = self.github.status.call_args.args
            self.assertEqual((sha, state), ("the-head-sha", "success"))
            self.assertIn("Report only: findings", description)
            self.assertIn("would block", output.getvalue())
            self.plan["mode"] = "enforce"
            scope.reconcile_pulls(self.plan, self.github)
            sha, state, description = self.github.status.call_args.args
            self.assertEqual((sha, state), ("the-head-sha", "failure"))
            self.assertIn("Outside release scope", description)

    def test_reporting_refreshes_status_when_findings_change(self):
        self.pull["body"] = None
        with redirect_stdout(io.StringIO()):
            scope.reconcile_pulls(self.plan, self.github)
            original = self.github.status.call_args.args
            self.pull["body"] = "Fixes #449"
            scope.reconcile_pulls(self.plan, self.github)
            updated = self.github.status.call_args.args
        self.assertEqual(original[:2], updated[:2])
        self.assertNotEqual(original[2], updated[2])

    def test_shared_head_cannot_hide_a_blocked_pr(self):
        self.plan["mode"] = "enforce"
        self.github.open_pulls.return_value.append(dict(self.pull, number=11, body=None))
        with redirect_stdout(io.StringIO()):
            scope.reconcile_pulls(self.plan, self.github)
        self.github.status.assert_called_once()
        self.assertEqual(self.github.status.call_args.args[:2], ("the-head-sha", "failure"))

    def test_deleted_issue_still_reconciles_open_pulls(self):
        event = {"action": "deleted", "issue": {"number": 450, "state": "open", "labels": []}}
        with patch.object(scope, "reconcile_pulls") as reconcile:
            scope.workflow(self.plan, self.github, "issues", event)
        self.github.issue.assert_not_called()
        reconcile.assert_called_once_with(self.plan, self.github)

    def test_release_detects_incomplete_group_and_out_of_scope_feature(self):
        other = dict(self.pull, number=11, title="chore: renamed after merge",
                     body="Closes #98", feature_commit=True)
        self.plan["phase"] = "frozen"
        self.issues[450]["state"] = "closed"
        with patch.object(scope, "candidate_changes", return_value=("head", [self.pull, other], ["sha"])):
            findings, notes = scope.release_findings(
                self.plan, self.github, "v0.20.0-rc.1", "v0.19.0", "head", "master"
            )
        self.assertEqual(notes, [])
        self.assertEqual(findings, [
            "Feature commit sha has no merged PR for master.",
            "Feature PR #11 has work outside the approved release scope.",
            "Model operations: #449 has no merged PR in the candidate range.",
            "Model operations: #449 is not complete.",
        ])

    def test_stable_requires_rc_commit_and_allows_unshipped_optional_work(self):
        self.plan["phase"] = "frozen"
        self.issues[449]["state"] = self.issues[450]["state"] = "closed"
        pull = dict(self.pull, body="Fixes #450\nFixes #449")
        with patch.object(scope, "candidate_changes", return_value=("head", [pull], [])):
            with patch.object(scope, "command", side_effect=["v0.20.0-rc.2", "different"]):
                findings, _ = scope.release_findings(
                    self.plan, self.github, "v0.20.0", "v0.19.0", "head", "master"
                )
            self.assertEqual(len(findings), 1)
            self.assertIn("accepted RC", findings[0])
            with patch.object(scope, "command", side_effect=["v0.20.0-rc.2", "head"]):
                findings, _ = scope.release_findings(
                    self.plan, self.github, "v0.20.0", "v0.19.0", "head", "master"
                )
            self.assertEqual(findings, [])

    def test_candidate_uses_only_commits_after_previous_stable(self):
        with tempfile.TemporaryDirectory() as temp:
            def git(*args):
                return subprocess.check_output(["git", "-C", temp, *args], text=True).strip()

            git("init", "-q")
            git("config", "user.name", "Release scope test")
            git("config", "user.email", "test@example.com")
            git("commit", "-q", "--allow-empty", "-m", "feat: change before the base")
            git("tag", "v0.19.0")
            git("commit", "-q", "--allow-empty", "-m", "feat: in the candidate")
            candidate = git("rev-parse", "HEAD")
            pull = dict(self.pull, merged_at="2026-12-20")
            self.github.commit_pulls.return_value = [pull]
            with patch.object(scope, "command", side_effect=lambda _, *args: git(*args)):
                result = scope.candidate_changes("v0.19.0", candidate, self.github, "master")
            self.assertEqual(result, (candidate, [dict(pull, feature_commit=True)], []))
            self.github.commit_pulls.assert_called_once_with(candidate)

    def test_other_patch_line_stays_outside_pilot(self):
        findings, notes = scope.release_findings(
            self.plan, self.github, "v0.19.1", "v0.19.0", "head", "release-0.19"
        )
        self.assertFalse(findings)
        self.assertIn("outside this plan", notes[0])
        self.github.milestone.assert_not_called()


if __name__ == "__main__":
    unittest.main()
