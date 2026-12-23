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
        self.github.includes_current_plan.return_value = True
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

    def test_plan_rejects_malformed_dependency_mapping(self):
        for value in (None, [], {"449": None}):
            with self.subTest(value=value):
                self.raw_plan["dependencies"] = value
                with self.assertRaisesRegex(ValueError, "must map issue numbers"):
                    scope.load_plan(json.dumps(self.raw_plan))
        self.raw_plan["dependencies"] = {"449": [450]}
        for value in (None, "", {}):
            with self.subTest(stabilization=value):
                self.raw_plan["stabilization"] = value
                with self.assertRaisesRegex(ValueError, "stabilization"):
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

    def test_unplanned_fix_reports_missing_scope(self):
        self.pull.update(title="fix: reject an invalid input", body="Fixes #99")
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

    def test_plan_only_pr_checks_current_approval_and_references(self):
        self.pull["title"] = "chore: approve release plan"
        self.github.pull_files.return_value = [{"filename": scope.PLAN_PATH, "status": "modified"}]
        self.github.includes_current_plan.return_value = False
        self.assertIn("current release plan", scope.pull_findings(self.plan, self.github, self.pull)[0])
        self.github.includes_current_plan.return_value = True
        self.github.proposed_plan.return_value = json.dumps(self.raw_plan)
        self.github.milestone.return_value = {"state": "closed", "title": "v0.20.0"}
        self.issues[450]["milestone"] = {"number": 2}
        self.assertEqual(scope.pull_findings(self.plan, self.github, self.pull), [
            "Milestone 1 must be open and named v0.20.0.",
            "#450 must belong to milestone v0.20.0.",
        ])

    def test_pr_status_remains_advisory_in_both_modes(self):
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
            self.assertEqual((sha, state), ("the-head-sha", "success"))
            self.assertIn("Report only: findings", description)
            self.assertTrue(scope.report(self.plan, "Preflight", ["An issue is open."]))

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

    def test_shared_head_status_includes_both_prs(self):
        self.plan["mode"] = "enforce"
        self.github.open_pulls.return_value.append(dict(self.pull, number=11, body=None))
        with redirect_stdout(io.StringIO()):
            scope.reconcile_pulls(self.plan, self.github)
        self.github.status.assert_called_once()
        sha, state, description = self.github.status.call_args.args
        self.assertEqual((sha, state), ("the-head-sha", "success"))
        self.assertIn("Report only: findings", description)

    def test_status_failure_does_not_abort_remaining_pr_reports(self):
        self.github.open_pulls.return_value.append(dict(self.pull, number=11, head={"sha": "second"}))
        self.github.status.side_effect = [subprocess.CalledProcessError(1, ["gh"]), None]
        with redirect_stdout(io.StringIO()) as output:
            self.assertTrue(scope.reconcile_pulls(self.plan, self.github))
        self.assertEqual(self.github.status.call_args.args[0], "second")
        self.assertIn("Could not publish the advisory status for the-head-sha", output.getvalue())

    def test_gate_blocks_findings_only_in_enforce_mode(self):
        self.pull["body"] = None
        with redirect_stdout(io.StringIO()):
            self.assertFalse(scope.reconcile_pulls(self.plan, self.github))
            sha, state, description = self.github.gate.call_args.args
            self.assertEqual((sha, state), ("the-head-sha", "success"))
            self.assertIn("Not enforced in report mode", description)
            self.plan["mode"] = "enforce"
            self.assertFalse(scope.reconcile_pulls(self.plan, self.github))
            sha, state, description = self.github.gate.call_args.args
        self.assertEqual((sha, state), ("the-head-sha", "failure"))
        self.assertIn("Outside the approved release scope", description)
        self.assertEqual(self.github.status.call_args.args[1], "success")

    def test_gate_passes_clear_pr_in_enforce_mode(self):
        self.plan["mode"] = "enforce"
        self.issues[450]["labels"] = []
        self.pull["body"] = "Fixes #450"
        with redirect_stdout(io.StringIO()):
            scope.reconcile_pulls(self.plan, self.github)
        self.assertEqual(self.github.gate.call_args.args,
                         ("the-head-sha", "success", "Within the approved release scope"))

    def test_gate_fails_closed_when_verification_fails(self):
        self.plan["mode"] = "enforce"
        self.github.pull_files.side_effect = subprocess.CalledProcessError(1, ["gh"])
        with redirect_stdout(io.StringIO()) as output:
            scope.reconcile_pulls(self.plan, self.github)
        self.assertEqual(self.github.gate.call_args.args[1], "failure")
        self.assertIn("Could not verify release scope", output.getvalue())

    def test_gate_publication_failure_fails_the_run(self):
        self.github.gate.side_effect = subprocess.CalledProcessError(1, ["gh"])
        with redirect_stdout(io.StringIO()) as output:
            self.assertTrue(scope.reconcile_pulls(self.plan, self.github))
        self.assertIn("Could not publish the merge gate for the-head-sha", output.getvalue())

    def test_deleted_issue_still_reconciles_open_pulls(self):
        event = {"action": "deleted", "issue": {"number": 450, "state": "open", "labels": []}}
        with patch.object(scope, "reconcile_pulls") as reconcile:
            scope.workflow(self.plan, self.github, "issues", event)
        self.github.issue.assert_not_called()
        reconcile.assert_called_once_with(self.plan, self.github)

    def test_pull_request_event_reports_only_that_pr_without_status(self):
        self.plan["mode"] = "enforce"
        self.pull["body"] = None
        self.github.pull.return_value = self.pull
        event = {"pull_request": {"number": 10}}
        with redirect_stdout(io.StringIO()) as output:
            self.assertFalse(scope.workflow(self.plan, self.github, "pull_request", event))
        self.github.pull.assert_called_once_with(10)
        self.github.open_pulls.assert_not_called()
        self.github.status.assert_not_called()
        self.assertIn("PR #10", output.getvalue())
        self.assertIn("would block", output.getvalue())

    def test_pull_request_event_reports_lookup_failure(self):
        self.github.pull.side_effect = subprocess.CalledProcessError(1, ["gh"])
        event = {"pull_request": {"number": 10}}
        with redirect_stdout(io.StringIO()) as output:
            self.assertFalse(scope.workflow(self.plan, self.github, "pull_request", event))
        self.assertIn("Could not verify release scope", output.getvalue())
        self.github.open_pulls.assert_not_called()
        self.github.status.assert_not_called()

    def test_release_detects_incomplete_group_and_out_of_scope_feature(self):
        other = dict(self.pull, number=11, title="chore: renamed after merge",
                     body="Closes #98", scoped_commit=True)
        fix = dict(self.pull, number=12, title="fix: unplanned validation fix", body=None)
        self.plan["phase"] = "frozen"
        self.issues[450]["state"] = "closed"
        with patch.object(scope, "candidate_changes", return_value=("head", [self.pull, other, fix], ["sha"])):
            findings, notes = scope.release_findings(
                self.plan, self.github, "v0.20.0-rc.1", "v0.19.0", "head", "master"
            )
        self.assertEqual(notes, [])
        self.assertEqual(findings, [
            "Feature or fix commit sha has no merged PR for master.",
            "Feature or fix PR #11 has work outside the approved release scope.",
            "Feature or fix PR #12 has work outside the approved release scope.",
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
            self.assertEqual(result, (candidate, [dict(pull, scoped_commit=True)], []))
            self.github.commit_pulls.assert_called_once_with(candidate)

    def test_command_rejects_unlisted_executable(self):
        with self.assertRaisesRegex(ValueError, "unsupported executable"):
            scope.command("sh", "-c", "true")

    def test_other_patch_line_stays_outside_pilot(self):
        findings, notes = scope.release_findings(
            self.plan, self.github, "v0.19.1", "v0.19.0", "head", "release-0.19"
        )
        self.assertFalse(findings)
        self.assertIn("outside this plan", notes[0])
        self.github.milestone.assert_not_called()


if __name__ == "__main__":
    unittest.main()
