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

## Release cycle

Maintainers decide what a release contains by approving plan-only PRs.
Contributors and agents propose them. The plan holds one feature release
at a time.

1. **Plan.** Open the milestone of the next minor version, titled like
   its tag, such as `v0.21.0`, and assign candidate issues to it. A
   plan-only PR sets `version` and `milestone`, admits issues as
   deliverables, marks each deliverable required or optional and records
   dependencies. An issue in the milestone is not admitted until the
   plan lists it.
2. **Start.** Accept the design and remove `needs-design`. Run the start
   check and move the issue to **In Progress** when it reports no
   findings.
3. **Merge.** Each feature or fix PR links an admitted issue. Changes to
   the scope during development go through plan-only PRs.
4. **Freeze.** When every required deliverable is merged and its issues
   are closed, stop adding work. A plan-only PR sets `phase` to
   `"frozen"` and removes the optional issues with no merged work, which
   go back to the backlog or to a later milestone. An optional issue
   with merged work stays in the plan and must be completed. When a
   required deliverable cannot be finished, the maintainers decide in a
   plan-only PR whether to wait, make it optional or remove it. A
   required item never slips without that decision. After the freeze,
   only plan-only PRs and PRs for issues listed in `stabilization` and
   admitted to a deliverable merge, the release preparation PR included.
5. **Release candidate.** Run the **Release** workflow with
   `vX.Y.0-rc.1`. A problem found in the candidate is fixed through an
   issue admitted to `stabilization`, followed by a new candidate.
6. **Release.** Cut the stable release from the commit of the latest
   candidate.
7. **Next version.** Prepare the plan-only PR for the next minor version
   before the stable release and merge it right after publication. It
   sets the new `version` and `milestone`, replaces the deliverables of
   the released version, admits at least one issue already in the new
   milestone and sets `phase` back to `"development"`. Then link the
   release in the old milestone's description and close it. Until the
   new plan merges, the frozen plan still applies. If the old milestone
   is closed before the new plan merges, only plan-only PRs can merge.
   Issues for the next version can wait in its milestone, but their work
   starts only after the new plan merges.

Patch releases do not need the active plan to name them. A fix PR that
merges to `master` still needs its issue admitted to the active plan and
in its milestone, because the merge gate checks every fix PR.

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
  on the default branch with the version and previous stable tag, the
  highest one that `master` contains: a patch released from a
  `release-X.Y` branch is not in it. The preview uses the current head of
  `master`. The release workflow checks the exact commit it is about to
  tag.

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
