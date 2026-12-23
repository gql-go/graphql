"""Check release admission, pull requests, and release candidates."""

import argparse
import base64
import datetime
import functools
import graphlib
import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path

PLAN_PATH = ".github/release-plan.json"
CHECK = "Release scope report"
GATE = "Release scope gate"
FEATURE = re.compile(r"^feat(?:\([^)\n]+\))?!?:")
FIX = re.compile(r"^fix(?:\([^)\n]+\))?!?:")
VERSION = re.compile(r"v0\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)")
ISSUE_LINK = re.compile(
    r"(?im)^(?:scope:|fix(?:e[sd])?|close[sd]?|resolve[sd]?|refs?)"
    r"[ \t]+#([1-9][0-9]*)(?=[ \t\r\n,.]|$)"
)


def load_plan(raw):
    plan = json.loads(raw)
    if (
        not VERSION.fullmatch(plan["version"])
        or type(plan["milestone"]) is not int
        or plan["milestone"] < 1
        or plan["mode"] not in ("report", "enforce")
        or plan["phase"] not in ("development", "frozen")
    ):
        raise ValueError("invalid release plan version, milestone, mode, or phase")
    if plan["review_date"] is not None:
        datetime.date.fromisoformat(plan["review_date"])
    admitted = set()
    for group in plan["deliverables"]:
        issues = group["issues"]
        if not group["name"] or type(group["required"]) is not bool or not issues:
            raise ValueError("each deliverable needs a name, a required flag, and issues")
        for number in issues:
            if type(number) is not int or number < 1:
                raise ValueError("issue numbers must be positive integers")
            if number in admitted:
                raise ValueError(f"repeated issue number: {number}")
            admitted.add(number)
    if not admitted:
        raise ValueError("the release plan must admit at least one issue")
    if not isinstance(plan["dependencies"], dict) or any(
        not isinstance(values, list) for values in plan["dependencies"].values()
    ):
        raise ValueError("dependencies must map issue numbers to lists of blockers")
    dependencies = {int(key): values for key, values in plan["dependencies"].items()}
    if set(dependencies) - admitted or any(
        type(n) is not int or n not in admitted for values in dependencies.values() for n in values
    ):
        raise ValueError("versioned dependencies must point to admitted issues")
    graphlib.TopologicalSorter(dependencies).prepare()
    if not isinstance(plan["stabilization"], list) or any(
        type(n) is not int or n not in admitted for n in plan["stabilization"]
    ):
        raise ValueError("stabilization work must be admitted to the release")
    plan["dependencies"] = dependencies
    plan["admitted"] = admitted
    return plan


ALLOWED_COMMANDS = frozenset({"git", "gh"})


def command(executable, *args):
    if executable not in ALLOWED_COMMANDS:
        raise ValueError(f"unsupported executable: {executable}")
    # Executable is allowlisted and shell=False passes an argument vector directly.
    return subprocess.run(  # nosemgrep: python.lang.security.audit.dangerous-subprocess-use-audit
        [executable, *args],
        capture_output=True,
        check=True,
        shell=False,
        text=True,
        encoding="utf-8",
    ).stdout.strip()


class GitHub:
    def __init__(self, repo):
        self.repo = repo

    def request(self, endpoint, *args):
        return json.loads(command("gh", "api", f"repos/{self.repo}/{endpoint}", *args))

    def pages(self, endpoint):
        return [
            item
            for page in self.request(endpoint, "--paginate", "--slurp")
            for item in page
        ]

    @functools.cache
    def issue(self, number):
        return self.request(f"issues/{number}")

    @functools.cache
    def blockers(self, number):
        return self.pages(f"issues/{number}/dependencies/blocked_by?per_page=100")

    @functools.cache
    def milestone(self, number):
        return self.request(f"milestones/{number}")

    def pull(self, number):
        return self.request(f"pulls/{number}")

    def pull_files(self, number):
        return self.pages(f"pulls/{number}/files?per_page=100")

    def proposed_plan(self, pull):
        head = pull["head"]
        repo = head["repo"]["full_name"]
        data = json.loads(command(
            "gh", "api", f"repos/{repo}/contents/{PLAN_PATH}?ref={head['sha']}"
        ))
        return base64.b64decode(data["content"])

    def includes_current_plan(self, pull):
        entries = self.request(f"commits?sha=master&path={PLAN_PATH}&per_page=1")
        if not entries:
            raise ValueError("could not find the current release plan commit")
        comparison = self.request(f"compare/{entries[0]['sha']}...{pull['head']['sha']}")
        return comparison["status"] in ("ahead", "identical")

    def open_pulls(self):
        return self.pages("pulls?base=master&state=open&per_page=100")

    def commit_pulls(self, sha):
        return self.pages(f"commits/{sha}/pulls?per_page=100")

    def status(self, sha, state, description):
        self.publish(CHECK, sha, state, description)

    def gate(self, sha, state, description):
        self.publish(GATE, sha, state, description)

    def publish(self, context, sha, state, description):
        statuses = self.request(f"commits/{sha}/status")["statuses"]
        current = next((status for status in statuses if status["context"] == context), None)
        if current and current["state"] == state and current["description"] == description:
            return
        args = ["--method", "POST", "-f", f"context={context}", "-f", f"state={state}",
                "-f", f"description={description}"]
        if run_id := os.environ.get("GITHUB_RUN_ID"):
            args.extend(["-f", f"target_url=https://github.com/{self.repo}/actions/runs/{run_id}"])
        self.request(f"statuses/{sha}", *args)


def labels(item):
    return {label["name"] for label in item["labels"]}


def is_feature(pull):
    return bool(FEATURE.match(pull["title"]) or "feature" in labels(pull))


def changes_behavior(pull):
    return is_feature(pull) or bool(FIX.match(pull["title"]) or "bug" in labels(pull))


def linked_issues(pull):
    return {int(number) for number in ISSUE_LINK.findall(pull["body"] or "")}


def completed(issue):
    return issue["state"] == "closed" and issue.get("state_reason") in (None, "completed")


def milestone_findings(plan, github):
    milestone = github.milestone(plan["milestone"])
    if milestone["state"] != "open" or milestone["title"] != plan["version"]:
        return [f"Milestone {plan['milestone']} must be open and named {plan['version']}."]
    return []


def membership_findings(plan, issue, number):
    if issue.get("pull_request") is not None:
        return [f"#{number} must be an issue."]
    if (issue.get("milestone") or {}).get("number") != plan["milestone"]:
        return [f"#{number} must belong to milestone {plan['version']}."]
    return []


def start_findings(plan, github, number):
    if number not in plan["admitted"]:
        return [f"#{number} is outside the approved {plan['version']} plan."]
    issue = github.issue(number)
    findings = membership_findings(plan, issue, number)
    if issue["state"] != "open":
        findings.append(f"#{number} is closed.")
    for label in sorted(labels(issue) & {"needs-design", "needs-triage", "blocked"}):
        findings.append(f"#{number} still has the {label} label.")
    if plan["phase"] == "frozen" and number not in plan["stabilization"]:
        findings.append(f"#{number} is outside the approved stabilization scope.")
    blockers = [
        f"#{n}" for n in plan["dependencies"].get(number, []) if not completed(github.issue(n))
    ]
    blockers.extend(
        blocker["html_url"] for blocker in github.blockers(number) if not completed(blocker)
    )
    for blocker in sorted(set(blockers)):
        findings.append(f"#{number} is blocked by {blocker}.")
    return findings


def pull_findings(plan, github, pull):
    references = linked_issues(pull)
    admitted = references & plan["admitted"]
    feature = is_feature(pull)
    files = github.pull_files(pull["number"])
    if any(file["filename"] == PLAN_PATH or file.get("previous_filename") == PLAN_PATH for file in files):
        if len(files) != 1 or changes_behavior(pull) or files[0]["filename"] != PLAN_PATH or files[0]["status"] != "modified":
            return ["Change the release plan in a separate plan-only pull request."]
        if not github.includes_current_plan(pull):
            return ["Update this PR with the current release plan from master before changing it."]
        try:
            proposed = load_plan(github.proposed_plan(pull))
        except (ValueError, KeyError, TypeError) as error:
            return [f"Proposed release plan is invalid: {error}."]
        findings = milestone_findings(proposed, github)
        for number in sorted(proposed["admitted"]):
            findings.extend(membership_findings(proposed, github.issue(number), number))
        return findings
    if not changes_behavior(pull) and not admitted and plan["phase"] != "frozen":
        return []
    if feature and plan["phase"] == "frozen":
        return ["The release is frozen. Move new features to a later plan."]
    if not admitted:
        return [f"Link an issue in the approved {plan['version']} plan with Scope: #number."]
    findings = milestone_findings(plan, github)
    for number in sorted(references):
        findings.extend(start_findings(plan, github, number))
    return findings


def candidate_changes(previous, candidate, github, branch):
    old = command("git", "rev-parse", "--verify", "--end-of-options", f"refs/tags/{previous}^{{commit}}")
    new = command("git", "rev-parse", "--verify", "--end-of-options", f"{candidate}^{{commit}}")
    command("git", "merge-base", "--is-ancestor", old, new)
    commits = command("git", "log", "--first-parent", "--format=%H%x09%s", f"{old}..{new}")
    pulls, unmatched = {}, []
    for line in commits.splitlines():
        sha, subject = line.split("\t", 1)
        associated = [
            pull for pull in github.commit_pulls(sha)
            if pull["merged_at"] and pull["base"]["ref"] == branch
        ]
        scoped_commit = bool(FEATURE.match(subject) or FIX.match(subject))
        if scoped_commit and not associated:
            unmatched.append(sha)
        for pull in associated:
            number = pull["number"]
            scoped = scoped_commit or pulls.get(number, {}).get("scoped_commit", False)
            pulls[number] = {**pull, "scoped_commit": scoped}
    return new, list(pulls.values()), unmatched


def release_findings(plan, github, version, previous, candidate, branch):
    base = version.split("-rc.")[0]
    if (
        not VERSION.fullmatch(base)
        or (version != base and not re.fullmatch(re.escape(base) + r"-rc\.[1-9][0-9]*", version))
        or not VERSION.fullmatch(previous)
    ):
        raise ValueError("release preflight needs valid candidate and previous stable versions")
    if base != plan["version"]:
        if branch != "master" or not base.endswith(".0"):
            return [], [f"{version} is outside this plan; use the release process for that patch line."]
        return [f"{version} does not match the active {plan['version']} plan."], []
    findings = milestone_findings(plan, github)
    if plan["phase"] != "frozen":
        findings.append("Freeze the approved release plan before cutting a candidate.")
    head, pulls, unmatched = candidate_changes(previous, candidate, github, branch)
    findings.extend(f"Feature or fix commit {sha} has no merged PR for {branch}." for sha in unmatched)
    present = set()
    for pull in pulls:
        references = linked_issues(pull)
        admitted = references & plan["admitted"]
        present.update(admitted)
        if (pull.get("scoped_commit") or changes_behavior(pull)) and (not admitted or references - admitted):
            findings.append(f"Feature or fix PR #{pull['number']} has work outside the approved release scope.")
    for group in plan["deliverables"]:
        for number in group["issues"]:
            issue = github.issue(number)
            findings.extend(membership_findings(plan, issue, number))
            if group["required"] and number not in present:
                findings.append(f"{group['name']}: #{number} has no merged PR in the candidate range.")
            if (group["required"] or number in present) and not completed(issue):
                findings.append(f"{group['name']}: #{number} is not complete.")
    if version == base and base.endswith(".0"):
        tags = command("git", "tag", "--list", f"{base}-rc.*", "--sort=-version:refname").splitlines()
        if not tags or command("git", "rev-parse", f"refs/tags/{tags[0]}^{{commit}}") != head:
            findings.append("Publish the stable minor from the commit of the latest accepted RC.")
    return findings, []


def report(plan, subject, findings, notes=()):
    verdict = "would block" if findings else "clear"
    lines = [
        f"{subject} — {plan['version']} ({plan['mode']} mode): {verdict}",
        *(f"- {' '.join(message.splitlines())}" for message in findings),
        *(f"- {' '.join(message.splitlines())}" for message in notes),
    ]
    print("\n".join(lines))
    if path := os.environ.get("GITHUB_STEP_SUMMARY"):
        with open(path, "a", encoding="utf-8") as summary:
            summary.write("\n".join(lines) + "\n\n")
    return bool(findings) and plan["mode"] == "enforce"


def reconcile_pulls(plan, github):
    by_head = {}
    for pull in sorted(github.open_pulls(), key=lambda pull: pull["number"]):
        number = pull["number"]
        try:
            findings = pull_findings(plan, github, pull)
        except (ValueError, KeyError, TypeError, subprocess.CalledProcessError) as error:
            findings = [f"Could not verify release scope: {error}."]
        report(plan, f"PR #{number}", findings)
        by_head.setdefault(pull["head"]["sha"], []).extend(f"#{number}: {m}" for m in findings)
    # GitHub statuses belong to a commit. If two PRs share a head, require
    # both to pass so one successful PR cannot mask findings on the other.
    failures = []
    for sha, findings in by_head.items():
        description = "Report only: findings in the run summary" if findings else "Report only: release scope clear"
        if findings:
            # Refresh the summary link when findings change without changing the status.
            digest = hashlib.sha256("\n".join(findings).encode()).hexdigest()[:8]
            description += f" ({digest})"
        try:
            # Issue and plan metadata can change without changing the head SHA.
            # The report stays advisory; the gate below decides merges.
            github.status(sha, "success", description)
        except (ValueError, subprocess.CalledProcessError):
            failures.append(f"Could not publish the advisory status for {sha}.")
        blocked = bool(findings) and plan["mode"] == "enforce"
        if blocked:
            gate = ("failure", f"Outside the approved release scope ({digest})")
        elif findings:
            gate = ("success", f"Not enforced in report mode ({digest})")
        else:
            gate = ("success", "Within the approved release scope")
        try:
            # Runs from the default branch publish the gate, so a PR cannot
            # change the check that decides whether it may merge.
            github.gate(sha, *gate)
        except (ValueError, subprocess.CalledProcessError):
            failures.append(f"Could not publish the merge gate for {sha}.")
    if failures:
        report(plan, "Status publication", failures)
    return bool(failures)


def report_release(plan, github, version, previous, candidate, branch):
    try:
        findings, notes = release_findings(plan, github, version, previous, candidate, branch)
    except (ValueError, KeyError, TypeError, subprocess.CalledProcessError) as error:
        findings, notes = [f"Could not verify the candidate scope: {error}."], []
    return report(plan, f"Release preflight for {version}", findings, notes)


def report_start(plan, github, number):
    try:
        findings = milestone_findings(plan, github) + start_findings(plan, github, number)
    except (ValueError, KeyError, TypeError, subprocess.CalledProcessError) as error:
        findings = [f"Could not verify issue eligibility: {error}."]
    return report(plan, f"Start work on #{number}", findings)


def report_pull(plan, github, number):
    try:
        findings = pull_findings(plan, github, github.pull(number))
    except (ValueError, KeyError, TypeError, subprocess.CalledProcessError) as error:
        findings = [f"Could not verify release scope: {error}."]
    report(plan, f"PR #{number}", findings)
    # A pull_request run uses the workflow from the PR branch and gets a
    # read-only token for forks, so it stays advisory and writes no status.
    return False


def workflow(plan, github, event_name, event):
    if event_name == "pull_request":
        return report_pull(plan, github, event["pull_request"]["number"])
    if event_name == "workflow_dispatch":
        inputs = event.get("inputs") or {}
        if inputs.get("version") or inputs.get("previous_tag"):
            if inputs.get("issue"):
                raise ValueError("choose either an issue or a release preview")
            return report_release(plan, github, inputs.get("version", ""),
                                  inputs.get("previous_tag", ""), "HEAD", "master")
        if inputs.get("issue"):
            return report_start(plan, github, int(inputs["issue"]))
    if event_name == "issues" and event["action"] != "deleted":
        issue = event["issue"]
        number = issue["number"]
        if issue["state"] == "open" and (number in plan["admitted"] or "feature" in labels(issue)):
            report_start(plan, github, number)
    return reconcile_pulls(plan, github)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("workflow")
    release = sub.add_parser("release")
    release.add_argument("version")
    release.add_argument("previous")
    release.add_argument("candidate")
    release.add_argument("branch")
    args = parser.parse_args()
    plan = load_plan(Path(PLAN_PATH).read_text(encoding="utf-8"))
    github = GitHub(os.environ["GITHUB_REPOSITORY"])
    if args.command == "release":
        return report_release(plan, github, args.version, args.previous, args.candidate, args.branch)
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
    return workflow(plan, github, os.environ["GITHUB_EVENT_NAME"], event)


if __name__ == "__main__":
    sys.exit(main())
