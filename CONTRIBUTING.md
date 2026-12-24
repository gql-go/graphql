# Contributing to graphql

Thank you for helping. This project only works as a community effort, and
every kind of contribution counts: reporting a bug, reviewing a pull request,
answering a question or sending code.

The rules every change follows, for people and AI agents alike, are in
[AGENTS.md](AGENTS.md). Read it before your first pull request; this document
covers the process around it.

## Asking and reporting

- **Questions and ideas** go to
  [GitHub Discussions](https://github.com/orgs/gql-go/discussions).
- **Bugs, differences from the specification and feature requests** go to
  [issues](https://github.com/gql-go/graphql/issues/new/choose), using the
  templates.
- **Security problems** are reported privately; see the
  [security policy](https://github.com/gql-go/.github/blob/master/SECURITY.md).

For a large change, open an issue first and agree on the design there. It saves
you from writing code that cannot be merged, for example because it would
change the behaviour of existing code without an opt-in.

Issues labelled
[`good first issue`](https://github.com/gql-go/graphql/labels/good%20first%20issue)
are a good place to start, and
[`help wanted`](https://github.com/gql-go/graphql/labels/help%20wanted) marks
work the maintainers would especially like help with.

## Release milestones

Maintainers assign an issue to a [release milestone](https://github.com/gql-go/graphql/milestones)
once they agree on a target version. The
[Roadmap](https://github.com/orgs/gql-go/projects/1) tracks the issue's area
and status. Before starting a feature, confirm that its issue is in the
[approved release plan](.github/release-plan.json) and matching milestone,
its design is accepted, and its blocking dependencies are complete. Use the
**Release scope** workflow with the issue number to check whether it is ready.
Maintainers assign ready issues and move them to **In Progress**.

Link the pull request to its issue. Use `Fixes` when the pull request completes
the issue. When several pull requests are needed, leave the issue open until
the last one is merged and keep the milestone on the issue so the work is
counted once. A pull request that tracks work on its own can carry the milestone.
Use `Scope: #123` on a line in the pull request body to identify the issue
whose scope applies. Use `Fixes #123` when the pull request completes it.
Every pull request to `master` needs its **Release scope gate** status to
pass. Feature and fix pull requests, and every pull request other than a
plan-only one once the plan is frozen, need a linked issue admitted to the
plan; see the
[release scope instructions](.github/release-scope.md).
See [Versions and tags](AGENTS.md#versions-and-tags) for the release process.

## Development

You need Go at the version in `go.mod` or newer.

```sh
git clone https://github.com/<you>/graphql
cd graphql
go test ./...
```

[AGENTS.md](AGENTS.md#build-and-test) lists the commands CI runs, including the
race detector, coverage, lint and the exported API check. To work on
[`gql-go/handler`](https://github.com/gql-go/handler) against your local copy
of this library, clone both side by side and run `go work init ./graphql
./handler` in the parent folder.

## Pull requests

1. Fork the repository and create a branch from `master`.
2. Make the change with tests. Keep the pull request focused on one change.
3. Run `go vet ./...` and `go test ./...`.
4. Open the pull request with a [Conventional Commits](https://www.conventionalcommits.org/)
   title, such as `fix: report null for omitted nullable arguments`. Pull
   requests are squash-merged, so the title becomes the commit message.
5. Fill in the template, including the compatibility section.

Before the first push of your branch, and before each later push, review your
change against the [code review rules](AGENTS.md#code-review-rules); when an AI
agent wrote it, have a separate agent session do the review. State the result of
the review in the pull request description. PR-Agent, an automated reviewer,
reviews a pull request from a fork when a maintainer comments `/review` on it,
and one from a branch of this repository when it is opened or marked ready for
review; its comments are suggestions. A maintainer reviews and approves before
merging. Reply to each comment with a change or a reason.

## Bringing a pull request from graphql-go

Pull requests that were left open on `graphql-go/graphql` are welcome here. Keep
the original commits, so their authors keep the credit:

```sh
git remote add upstream https://github.com/graphql-go/graphql
git fetch upstream pull/<number>/head:upstream-pr-<number>
git switch -c port-<number> master
git cherry-pick <commits>
```

Replace the `github.com/graphql-go/graphql` import paths with
`github.com/gql-go/graphql` in a separate commit, link the original pull
request in the description, and say whether you are its author. These pull
requests get the `port-from-upstream` label and are rebase-merged instead of
squash-merged, which keeps every original commit.

## Code of conduct

Everyone taking part in gql-go follows the
[Contributor Covenant](https://github.com/gql-go/.github/blob/master/CODE_OF_CONDUCT.md).
Report unacceptable behaviour through the form linked there; reports can be
anonymous.

## Governance

How decisions are made and how contributors become maintainers is described in
[GOVERNANCE.md](https://github.com/gql-go/.github/blob/master/GOVERNANCE.md).
