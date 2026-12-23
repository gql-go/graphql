# Release scope

The [approved release plan](release-plan.json) records the active version,
milestone, review date and deliverables. The milestone tracks progress.
An item can be present in the milestone while it awaits admission to the
plan. The review date can be empty until maintainers agree on a schedule.

Each deliverable lists its issues and whether it is required for the
release. Changes already included in the candidate must be accounted for
even when their deliverable was optional. Keep dependencies among admitted
issues in the plan. The check also reads GitHub issue dependencies. An
issue awaiting design or triage, or carrying the `blocked` label, is not
ready for implementation.

## Checks

- **Before work starts.** Run **Release scope** with the issue number
  before assigning the issue for implementation or moving it to **In
  Progress**. In enforce mode the run fails on any finding.
  The workflow also reports on assignments and changes to eligible
  issues, without failing. The maintainer acts on the result in the
  Roadmap.
- **Before merge.** The workflow checks PRs against the plan on
  `master`. Put `Scope: #123` or `Fixes #123` on its own line in the PR
  body. Feature and fix PRs use the conventional `feat` and `fix` titles
  or the corresponding `feature` and `bug` labels. Plan-only PRs must
  contain the latest approved plan commit and use the open matching
  milestone for all admitted issues. Each change to a PR runs a report
  for that PR in the workflow summary, and then **Release scope gate**
  rechecks all open PRs from the default branch. Changes to issues and
  the plan, and an hourly reconciliation for changes that lack a
  workflow event, recheck them too. Each recheck publishes the
  **Release scope report** and **Release scope gate** statuses. A status
  belongs to the head commit, so PRs that share a head must all pass.
- **Before release.** The **Release** workflow checks the plan before
  tagging and rechecks the tag before publication. In enforce mode a
  finding stops the release at that step. To preview
  without creating a tag, run **Release scope**
  on the default branch with the version and previous stable tag. The
  preview uses the current head of `master`. The release workflow checks
  the exact commit it is about to tag.

Use a plan-only PR to change the admitted issues or freeze the plan.
Review optional work before freezing and remove deferred issues from the
approved scope. Keep already merged changes visible in the plan. List any
subsequent fixes in `stabilization` and admit them to a deliverable. The
release preparation PR also needs an admitted stabilization issue if it
merges after the freeze. The stable minor preflight checks that the
candidate commit matches the latest release candidate. Patch lines
outside the active plan keep their release process.

## Modes

The plan's `mode` decides whether findings fail a run. In `"report"`
mode they appear in the workflow summary without failing the run, and
the PR status links to that run. In `"enforce"` mode the manual start
check, the release preview and the release preflight fail on findings,
and **Release scope gate** fails for a PR with findings. Change `mode`
with a reviewed plan-only PR. Before moving a plan to `enforce`, check
eligible and out-of-scope work and preview the release.

## Merge gate

**Release scope report** is an advisory commit status in both modes.
**Release scope gate** is the status that the ruleset on `master`
requires. Only runs from the default branch publish it: the hourly
reconciliation, issue and plan events, and the **Release scope gate**
workflow that follows each PR report. A PR from a fork therefore cannot
change the check that decides whether it may merge. A PR from a branch
of this repository runs its own workflow files with write access, so
review workflow changes in those PRs. When verification fails, the
gate fails in enforce mode. A new head commit has no gate status until
the next recheck, so the PR waits. Both statuses belong to the head SHA,
while the PR title, labels and body, issue metadata and the plan can
change without a new head commit. A passing gate can lag behind such a
change until the next recheck, a minute or two after a PR edit, so check
the gate again before merging a PR whose scope just changed. If
publishing a status fails, the run fails and the previous status stays
until the next recheck. The release preflight checks the candidate again
before tagging.
