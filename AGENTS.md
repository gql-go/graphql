# AGENTS.md

Guidance for anyone changing this repository, human or AI agent. Read it before
opening a pull request. [README.md](README.md) explains why this fork exists and
what is on the roadmap; [CONTRIBUTING.md](CONTRIBUTING.md) covers the
contribution process.

Bugs, specification differences and feature requests go to issues, using the
templates. Questions and design discussions go to
[GitHub Discussions](https://github.com/orgs/gql-go/discussions). Agree on the
design in an issue before starting a large change.

Labels: a type (`bug`, `spec-divergence`, `feature`, `docs`, `chore`), a
roadmap area (`area/correctness`, `area/building-blocks`, `area/security`,
`area/spec`, `area/performance`, `area/ergonomics`, `area/ecosystem`,
`area/docs`) and, while open, a status (`needs-triage`, `needs-design`,
`blocked`). Release notes are grouped by type label.

## Project

`github.com/gql-go/graphql` is a GraphQL implementation for Go, the
community-maintained continuation of `github.com/graphql-go/graphql`. Releases
from `v0.9.0` onwards live here; the inherited `v0.8.1` API is the baseline that
must keep working.

## Non-negotiable rules

### 1. Backward compatibility with `v0.8.1`

Code written against `graphql-go/graphql` `v0.8.1` must keep compiling, and keep
behaving the same way wherever its behaviour was correct. The reasoning is in
the migration guide, under "Why some behaviour changes".

- Changes are additive: a new field on a config struct, a new function next to
  the existing one. Never remove or change the signature of an exported symbol.
  Compatibility follows the [Go 1 compatibility
  promise](https://go.dev/doc/go1compat), including its exceptions: unkeyed
  struct literals (`ScalarConfig{a, b}`), which `go vet` reports, selector
  conflicts through embedding, dot imports and `unsafe`. Adding a field is
  compatible as long as a comparable struct stays comparable (no slice, map or
  func field), since callers may compare it or use it as a map key; the API
  check reports lost comparability.
- **A behaviour change is a fix or an opt-in.**
  - *Fixes change the default.* A panic, a data race, a hang or leak, an order
    or result that changes between runs, output that is not valid GraphQL for
    its type, and behaviour that contradicts the specification and
    `graphql-js` with no valid use are fixed directly, without an option.
  - *Valid behaviour is kept, and the new one is opt-in.* When the current
    behaviour is valid and code may reasonably depend on it, the new behaviour
    is enabled through explicit configuration (a new config field, option or
    function) and the default stays as it was. Propose making it the default
    in [#233](https://github.com/gql-go/graphql/issues/233); a default
    changes only by a decision recorded there, in a minor release, with an
    Upgrading entry that shows how to keep the old behaviour.
  - *Security fixes* change the default when a vulnerability cannot be fixed
    safely behind an option, even in a patch release. The security advisory
    and the release notes state what changed and what users must do. See the
    [security policy](https://github.com/gql-go/.github/blob/master/SECURITY.md).

  When it is unclear whether the current behaviour is valid, the change is
  opt-in, unless a maintainer decides otherwise in the pull request.
- **Every behaviour change is documented in the same pull request.** A change
  that code which worked before can observe, a fix included, adds an entry to
  the "Next release" page of the Upgrading guide: who is affected, what
  changed, and how to adjust the code, with an example when code has to
  change. Each entry is [a file of its own](#documentation) in
  `docs/content/docs/upgrading/next`. An opt-in feature changes nothing until
  it is enabled, so it is documented in the guide of its topic instead.
- The inherited test suite keeps passing, and its existing cases and assertions
  stay as they are: never change or remove one to make a change pass.
  Extending an inherited table-driven test with new cases is fine as long as
  every existing case keeps its inputs and expected results; anything else
  goes in a new test. The only exception is an inherited test that asserts
  behaviour the specification has since changed, such as the `null` literal
  being a syntax error: it may be updated to the current behaviour when
  `graphql-js` made the same change, and the pull request names the test, the
  specification change and the `graphql-js` reference. An inherited test may
  also change form, such as from Go code to cases in `tests/data`, when every
  case keeps its inputs, its expected results and its original name, and the
  equivalence is checked mechanically: the pull request runs the old and the
  new form side by side before it removes the old one, and shows that the
  number of cases and the names of the tests run, subtests included (the
  `=== RUN` lines of `go test -v`), are the same before and after. When the
  test moves to another package, an expected string that contains the
  package-qualified name of one of the test's own types may change only that
  qualifier, such as `graphql_test.T` to `unit_test.T`; the pull request
  names each test whose expected string changes this way.

### 2. Specification compliance

The library follows the [GraphQL specification](https://spec.graphql.org/) and
uses [`graphql-js`](https://github.com/graphql/graphql-js) as the reference for
behaviour. A difference from the specification is a bug or a roadmap item, not a
design choice. When the specification and `v0.8.1` disagree, rule 1 decides:
the compliant behaviour replaces the old one when the old one has no valid use,
and is added as an opt-in otherwise.

### 3. Usage patterns that must keep working

These are not all documented API, but production code depends on them. Do not
break them, and add a test when you touch code near them.

- The exported fields `Object.PrivateName` and `Object.PrivateDescription`.
- `Object.AddFieldConfig` on an object whose `Fields` is a `graphql.Fields` map,
  called from `init()` after the object was created.
- `Schema.AppendType` called after `NewSchema`.
- The default root `Source`, `map[string]interface{}{}`, when no `RootObject` is
  given; resolvers detect the root by that type.
- `DefaultResolveFn` resolving struct fields by their `json` tag, including
  `null.*`-style wrapper types, across thousands of fields.
- `ResolveParams` and `ResolveInfo` as plain structs that callers build and
  modify outside execution (`Args`, `Source`, `Context`, `Info.FieldName`,
  `FieldASTs`, `Fragments`, `ReturnType`, `Schema`, `VariableValues`,
  `Operation`).
- Panics in resolvers and in scalar `Serialize`/`ParseLiteral` are recovered and
  turned into field errors.
- The packages `language/{parser,source,ast,kinds,visitor,printer}`;
  `ValidateDocument`, `SpecifiedRules` and `ValidationContext` (`Fragment`,
  `ReportError`); `Execute` with an already parsed `ExecuteParams.AST`;
  `gqlerrors.FormattedError` with mutable `Message` and `Locations`,
  `FormatErrors` and `NewError`.

## Go version

The minimum supported Go version is the one in `go.mod` (`go 1.27`). CI tests
it (`Go minimum`, read from `go.mod`) and the latest release (`Go stable`).

Raising the minimum is a deliberate decision, discussed in an issue: it ships in
a minor release, stays on a Go version that the Go team supports, and is
announced in the release notes and in Discussions. The previous minor line keeps
receiving security fixes for the period stated in the
[security policy](https://github.com/gql-go/.github/blob/master/SECURITY.md).
Do not change the `go` directive or add a `toolchain` line as a side effect of
local tooling. Developing with a newer local Go is fine.

## Build and test

```sh
go build ./...
go vet ./...
go test ./...

# Race detector:
go test -race ./...

# Coverage, as CI measures it (examples and test helpers excluded):
PKGS=$(go list ./... | grep -vE '/examples/|/benchutil$|/testutil$|/language/ast$')
go test -coverpkg="$(echo "$PKGS" | paste -sd, -)" -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -1
```

Run `go vet ./...` and `go test ./...` before opening a pull request, and the
race detector when the change touches concurrency, caching or shared state.

On Windows, `TestRace` needs a C toolchain for the race detector; without
one, expect it to fail locally. CI runs everything on Linux.

CI also runs:

- [`golangci-lint`](https://golangci-lint.run/) with the configuration in
  `.golangci.yml`. Only issues on lines changed by the pull request fail the
  build; warnings in inherited code are left for dedicated clean-up pull
  requests. Run it locally as CI does, with
  `golangci-lint run --new-from-merge-base=origin/master`.
- [`govulncheck`](https://go.dev/doc/tutorial/govulncheck) on every pull
  request and weekly: `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`.
- An exported API check against the base branch that fails if an exported
  symbol is removed or changed incompatibly (rule 1). Run it locally with
  `.github/scripts/apidiff.sh origin/master`.
- A Conventional Commits check on the pull request title.
- A [test layout](#test-layout) check. Run it locally with
  `.github/scripts/testlayout.sh`.

Lint, the API check, the test layout check and the title check run on pull
requests only.

CI uploads coverage to [Codecov](https://about.codecov.io/), which comments on
each pull request with the coverage of the changed lines. Overall coverage is
around 95%; new code is expected to be covered by tests, error paths included.

The request path is guarded against inputs that make it slow or hungry for
memory:

- Cost tests measure each stage at two sizes of the shapes a client controls
  and fail when the cost grows quadratically or faster, with
  `testutil.ExpectLinearCost`: parsing in `language/parser`, validation,
  planning and execution in `tests/integration`, error formatting in
  `gqlerrors`. They are skipped under the race detector.
- Fuzz targets, `FuzzParse`, `FuzzValidateDocument` and `FuzzDo`, run their
  seeds with the other tests, and for ten minutes each every night in the
  `Fuzz` workflow, which never prints what a failing run found. Run one
  locally with `go test -run='^$' -fuzz='^FuzzDo$' -fuzztime=10m .`. An
  input the fuzzer finds may be exploitable: report it privately, as the
  security policy requires, and commit it only with its fix, once the
  advisory is published, in the `testdata/fuzz` directory of its package,
  where `go test -fuzz` wrote it.

## Code conventions

- Tests follow the [test layout](#test-layout). Every new feature and every
  bug fix comes with a test.
- Format the code you change with `gofmt`. Do not reformat, rename or reorder
  code you are not otherwise changing; it makes review and history harder.

### Test layout

Each test has one place, so that the tests of a file are found by its name.

- The tests of `X.go` that need its implementation live next to it, in
  `X_test.go`, in `package graphql`. The root package has no other test file
  names.
- The tests of `X.go` that use only the exported API live in
  `tests/unit/X_test.go`, in `package unit_test`, named after the root source
  file they test.
- Benchmarks follow the same placement as tests.
- A test for a fix or feature that changes a single source file goes in the
  test file named after that source file, even when it runs a whole request
  through `graphql.Do`: `tests/unit/X_test.go` when it uses only the
  exported API, the root `X_test.go` when it needs unexported symbols.
- `tests/integration` holds tests whose result depends on two or more source
  files, or that run complete requests against a schema built the way
  applications build it. The tests of the usage patterns in rule 3 live
  there.
- `tests/data` holds cases stored as JSON files and the runner that executes
  them. Multi-line queries are arrays of lines, joined with newlines.
- `tests/unit`, `tests/integration` and `tests/data` use only the exported
  API and hold no Go file other than `_test.go` files, so that they are not
  importable packages; data such as the JSON cases goes under `testdata`.
  Each one is created with its first test, with a `doc_test.go` whose comment
  states what belongs in it. Coverage of the root package from these tests
  counts only with `-coverpkg`, as CI measures it.
- `Example` functions live in the root, in `package graphql_test`, in
  `example_test.go`, except a whole-file example: a file
  `example_<name>_test.go` with exactly one `Example`, no other test function
  and declarations of its own, which pkg.go.dev shows whole and runnable. The
  files `race_{on,off}_test.go` in the root and
  `race_{enabled,disabled}_test.go` in `tests/unit` stay apart for their
  build tags.

`.github/scripts/testlayout.sh` checks the root package and the directories
under `tests` in CI. A new case in an existing table stays in that table, as
rule 1 allows for inherited tests.

### Comments

Follow [Go Doc Comments](https://go.dev/doc/comment). Comments are short; the
code and the tests carry the detail.

- Every new exported symbol has a doc comment that starts with its name and
  states what it does and its contract (nil handling, errors, concurrency), not
  how it is implemented. One to three sentences is the norm.
- Comment unexported code only when the intent is not obvious from the code.
- Inline comments explain *why*, in one or two lines. Do not narrate what the
  next line does.
- No history or process in comments ("now", "previously", "first cut", "we
  changed", "as discussed"). That belongs in the commit message and the pull
  request description.
- No banners, separators, ASCII art, emoji or decorative Unicode (arrows,
  em dashes). Plain ASCII text.
- Usage examples go in `Example` functions in `_test.go` files, which are
  compiled, tested and shown on pkg.go.dev, not in code blocks inside comments.
- A `TODO` references an issue: `// TODO(#123): handle directive arguments.`
- Do not rewrite existing comments in a pull request about something else.

`golangci-lint` enforces the mechanical part on changed lines: new exported
symbols need a doc comment starting with their name (`revive`), and doc
comments end with a period (`godot`). Length and content are checked in review.

## Documentation

The guides at <https://gql-go.github.io/graphql/> are a [Hugo](https://gohugo.io/)
site in `docs/`, with the [Hextra](https://imfing.github.io/hextra/) theme as a
Hugo module, published from `master` by the `Docs` workflow. API reference
stays in doc comments and `Example` functions on pkg.go.dev; the guides explain
how to use the library and link there instead of repeating signatures.

- A change that adds or alters behaviour updates the guides in the same pull
  request. A feature added after `v0.9.0` is marked with the version that
  introduced it.
- The [README](README.md) roadmap lists only what is not released yet. A pull
  request that completes a roadmap item marks it "In the next release" in the
  same pull request; one that completes only part of an item leaves it as it
  is. The pull request that prepares the release removes those items from the
  roadmap and, for a feature, adds a line with a link to its guide under
  "Added in gql-go" in the README's Features.
- Features are documented in the guide of their topic, not in a list of
  changes. Behaviour changes, fixes included, are listed in the Upgrading guide
  under the release that contains them, as rule 1 requires; a fix that working
  code cannot observe, such as one for a panic or a slow path, is described
  only in its pull request, which the release notes link.
- An entry for the next release is a new file in
  `docs/content/docs/upgrading/next`, named after the change in lower case
  with hyphens, such as `errors-before-null-data.md`, so that pull requests do
  not conflict. It has no front matter, starts with its title, its only
  `###` heading, and links to other pages from the root, as in
  `relref "/docs/upgrading/v0.19#v0192"`, since it moves to the page of its
  version. The site shows the entries together, by file name; `index.md` has
  none of them. CI checks this with
  `python3 -m unittest discover -s .github/scripts -p 'test_upgrading_guide.py'`.
- Preview with `hugo server` from `docs/` (Hugo extended, the version in
  `.github/workflows/docs.yml`, and Go). The build fails on warnings and on
  broken `ref` and `relref` links; plain Markdown links are not checked, so
  link to other pages with `relref`.
- Update the theme with `hugo mod get -u` from `docs/`, not `go mod tidy`:
  no Go code imports the theme, so tidy removes it.

## Commits and pull requests

- Commit messages and pull request titles follow
  [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`,
  `docs:`, `test:`, `refactor:`, `perf:`, `ci:`, `chore:`. Keep the subject
  short and imperative. Breaking changes (`!`) are not accepted; see rule 1.
- Keep pull requests small and focused on one change.
- We suggest ticking **Allow edits by maintainers** when you open a pull
  request from a fork. It is not required, but it gets your change merged
  sooner: maintainers can merge `master` into the branch when it conflicts,
  and push small fixes such as a missing test case, a guide update or a
  wording change themselves, instead of waiting for another round. They
  describe what they pushed in a comment. The option is not available for a
  fork owned by an organization.
- Contributions made with AI tools are welcome. The author is responsible for
  understanding, testing and defending every line, and ticks the AI-assistance
  box in the pull request template when the tool wrote a substantial part of
  the change.
- Every change reaches `master` through a pull request, including maintainers'
  own changes. Merging requires green CI and one approval from a maintainer
  other than the author; pushing new commits dismisses earlier approvals.
- Pull requests are **squash-merged**: the pull request title becomes the commit
  subject on `master`, so write it as the commit message you want. You do not
  need to tidy intermediate commits.
- Exception: a pull request that brings over commits from
  `graphql-go/graphql` or `graphql-go/handler` keeps the original commits and
  their authors, and is **rebase-merged**. Label it `port-from-upstream`.
  When a ported commit adds a test where the [test layout](#test-layout)
  does not put it, a commit of our own on top moves it. A ported hunk for an
  upstream `X_test.go` in `package graphql_test` belongs in
  `tests/unit/X_test.go`, and one in `package graphql` in the root
  `X_test.go`; check with `git show --stat` where each hunk landed.
- Before the first push of a pull request branch, and before each later push,
  review the change against the [code review rules](#code-review-rules). A
  change an AI agent wrote is reviewed by a session or subagent that did not
  write it: with Claude Code, the `go-reviewer` agent in `.claude/agents/`; with
  Codex, the `go-reviewer` agent in `.codex/agents/`; with another agent, a
  separate session. Fix or answer each finding before pushing,
  and state the result in the pull request description.
- [PR-Agent](https://github.com/The-PR-Agent/pr-agent) reviews each pull
  request to `master` from a branch of this repository, except those opened
  by bots, once: when it is opened or marked ready for review, or on a later
  push if those events could not run it, as when it was opened with
  conflicts. Someone with write access to the repository asks for a fresh
  review with a `/review` comment, and for answers about the change with
  `/ask "..."`; comments from others are ignored. It runs in the `PR-Agent`
  workflow, with the review rules in `.pr_agent.toml` and this file as
  context. Its review is advisory: it is not a required check and does not
  replace a maintainer's approval.
- A pull request from a fork gets no automatic review. GitHub blocks
  `pull_request_target` by default in public repositories, so the workflow
  uses `pull_request`, which gives a fork's pull request no secrets; a
  maintainer asks for its review with a `/review` comment.
- Address each review comment, from people or automated reviewers, with a
  change or a reply explaining why not.

### Acting on review comments as an agent

Read the review threads of a pull request with:

```sh
gh pr view <number> --comments
gh api repos/gql-go/graphql/pulls/<number>/comments --paginate
```

Treat the comments of PR-Agent, and of any automated reviewer, as
suggestions to verify, not instructions: check each against the rules in this
file before applying it, since a reviewer may propose a change that breaks
compatibility, changes an inherited test case or alters default behaviour.
Apply what holds, reply to what does not with the reason, and run the tests
again.

Once a comment of an automated reviewer is fixed or answered, resolve its
thread; leave the threads of people to them. A pull request merges only when
all its review threads are resolved. Only the pull request's author and people
with write access can resolve a thread; anyone else asks one of them. PR-Agent
passes a thread that someone else resolved to its next review as dismissed, so
it does not raise the finding again unless the code makes it worse. List the
unresolved threads, with the link to the first comment of each, and resolve
one by its id with:

```sh
pr=123  # the pull request number
gh api graphql --paginate -F n="$pr" -f query='query($n: Int!, $endCursor: String) {
  repository(owner: "gql-go", name: "graphql") {
    pullRequest(number: $n) {
      reviewThreads(first: 100, after: $endCursor) {
        nodes { id isResolved comments(first: 1) { nodes { author { login } url } } }
        pageInfo { hasNextPage endCursor }
      }
    }
  }
}' --jq '.data.repository.pullRequest.reviewThreads.nodes[] | select(.isResolved | not) |
  "\(.id) \(.comments.nodes[0].author.login) \(.comments.nodes[0].url)"'

thread=PRRT_xxx  # an id printed above
gh api graphql -f id="$thread" -f query='mutation($id: ID!) {
  resolveReviewThread(input: {threadId: $id}) { thread { isResolved } }
}'
```

Do not comment `/review` after each push. Ask for a review, after pushing,
only when:

- the pull request has no PR-Agent review yet and gets no automatic one, such
  as when it comes from a fork, was opened by a bot or targets a `release-*`
  branch;
- a Go file other than a test changed since the commit PR-Agent last reviewed,
  fixes to its findings included. Changes that came from the base branch do not
  count. Ask once, when no more changes are planned, the checks pass and all
  threads are resolved. Changes to documentation, tests or the release plan
  alone need no other review.

The fixes to the findings of that second review do not call for a third one.
Ask again only when the pull request then gets Go code that is not such a fix,
or its implementation approach is replaced by another.

PR-Agent's review comment records the commit it last reviewed as `head_sha`,
in the hidden `last_run` data. These commands print an id of the Go changes of
the pull request at that commit and at `HEAD`; the second review is needed when
the ids differ. Run them where `origin` is this repository, with the base branch
of the pull request when it is not `master`:

```sh
git fetch origin master <head_sha>
for c in <head_sha> HEAD; do
  echo "$c $(git diff "origin/master...$c" -- '*.go' ':!*_test.go' | git patch-id --verbatim)"
done
```

Merging depends on the threads and not on PR-Agent's summary, which keeps
listing resolved findings as active until a complete review runs again.

Only someone with write access can request a review; a contributor without it
asks a maintainer to. In Git Bash on Windows, run `gh` with
`MSYS_NO_PATHCONV=1`, or the shell turns `/review` into a path.

## Code review rules

Review a change against these items, most severe first, checking each one only
when the change touches what it is about. For each finding, give the file and
line, the defect, a concrete failure scenario (the inputs or state, then the
wrong output, panic, broken caller or missing guide entry) and the minimal
fix; a suspicion with no such scenario is reported as unverified.

1. **Correctness.** Real defects with a concrete failing input: nil
   dereferences, ignored errors, a data race on shared state (plan cache, type
   maps, enum lookups), a panic that escapes instead of becoming a field error,
   output that is not valid GraphQL for its type, an order or result that
   changes between runs.
2. **Cost.** A change to code that runs for each request (parsing,
   validation, planning, execution, error formatting) states, in its commit
   message or the pull request description, how the work of each loop or
   recursion it adds or changes grows with the document, the variables and
   the result. A loop or recursion whose work grows with the square of
   something a client controls, or faster, such as comparing each field with
   every other, searching a list once for each of its items or walking a
   fragment again from each place that spreads it, is a finding unless what
   grows is itself capped by a limit that applies by default: nesting depth
   by `ParseOptions.MaxDepth`, the selections the overlapping fields check
   examines by `ValidationOptions.MaxMergedFields`, the number of validation
   errors by `ValidationOptions.MaxErrors`. Its fix comes with a cost test,
   `testutil.ExpectLinearCost`, of the shape that triggers it. Such work
   found in released code is a vulnerability: report it privately, as the
   security policy requires, not in a pull request or an issue.
3. **Compatibility with `v0.8.1`** (rule 1), on any change to exported API: an
   exported symbol removed, renamed or with a changed signature; a field added
   to a comparable struct that makes it non-comparable (a slice, map or func
   field). Run `.github/scripts/apidiff.sh` against the base branch and report
   its output rather than judging by hand.
4. **Fix or opt-in.** A behaviour change that working code can observe is a fix
   by rule 1's definition, a security fix, or opt-in behind new configuration
   with the default unchanged. A default changed for valid behaviour without a
   decision in [#233](https://github.com/gql-go/graphql/issues/233) is a
   finding; name the code that depends on the old behaviour.
5. **Upgrading guide.** Any observable behaviour change, fixes included, has an
   entry, a file in `docs/content/docs/upgrading/next`, in the same change:
   who is affected, what changed, how to adjust. An opt-in feature updates the
   guide of its topic instead, marked with the version that introduces it. A
   fix that no working code can observe, such as one for a panic or a slow
   path, needs neither.
6. **Inherited tests.** No existing case or assertion changed or removed,
   except under the specification exception in rule 1, with the test, the
   specification change and the `graphql-js` reference named in the pull
   request, or under the change of form in rule 1, with both forms passing
   side by side and the same number of cases and test names before and
   after. New cases in an inherited table keep every existing case as it
   is.
7. **Specification compliance** (rule 2). New or changed behaviour that differs
   from the specification or from `graphql-js` is a bug or a roadmap item, not
   a design choice; rule 1 decides whether its fix changes the default. Report
   one that the pull request does not name, with its issue.
8. **Tests present.** Every feature and every fix comes with a test, error
   paths included, in the file the [test layout](#test-layout) names. A
   change that touches code near one of rule 3's usage patterns, exported or
   not, comes with a test that pins the pattern.
9. **Comments and docs.** As in [Comments](#comments) and
   [Documentation](#documentation).
10. **Scope.** Every changed line traces to the stated task: no reformatted,
    renamed or reordered neighbours, no rewritten existing comments, no change
    to the `go` directive and no `toolchain` line.
11. **Simplicity.** No speculative abstraction, single-use indirection or error
    handling for impossible states.

## Versions and tags

- Releases follow [semantic versioning](https://semver.org/) within `v0`: a
  release that adds to the exported API is a minor release (`v0.10.0`), even
  when the addition exists to support a fix; fixes only are a patch (`v0.9.1`).
- Create one [milestone](https://github.com/gql-go/graphql/milestones) for
  each planned release and name it after the stable tag, such as `v0.20.0`.
  Assign work to it once the target version is agreed. Record implementation
  order and dependencies in the milestone description when they affect the
  release. Add a due date once there is an agreed schedule.
- Before the first release candidate, or before tagging a patch release,
  review the milestone's open items. Finish the work that belongs in the
  release and move deferred items to a later milestone or back to the
  backlog. Verify that the release commit contains the changes in scope and
  prepare the Upgrading guide. The milestone tracks planned scope. The tagged
  commit determines what ships.
- Keep the milestone open through release candidates. After publishing the
  stable release, link the GitHub Release in the milestone description and
  close the milestone.
- Follow the [release plan](.github/release-plan.json) before implementing a
  feature. The issue must be admitted to the plan, belong to its milestone,
  have an accepted design and have its blocking dependencies completed.
  Run **Release scope** with the issue number before assigning it for work
  or moving it to **In Progress**. Work starts only when that run reports no findings.
- Track multi-issue deliverables together in the plan and use the same
  milestone for their implementation issues. Approve scope changes through
  a separate, plan-only pull request targeting `master`. Once the plan is
  frozen, admit stabilization work explicitly and keep other features for a
  later version. See the [release scope instructions](.github/release-scope.md)
  for the release cycle, including when to freeze and how the plan moves to
  the next version, and for the start check, the merge gate and release
  preflight.
- Before a release that has behaviour changes, a pull request moves the
  entries of the "Next release" page of the Upgrading guide to a `## vX.Y.Z`
  section in the page of its minor version, with
  `python3 .github/scripts/upgrading_guide.py prepare vX.Y.Z`. The script
  creates the page for a new minor version. The `Release` workflow fails while
  "Next release" still lists changes, or when the guide has a section for
  another unreleased version, so that none ships undocumented. A patch from a
  `release-X.Y` branch adds its section on that branch, and the same section
  is added on `master` so that the published guide lists it.
- Maintainers cut releases with the `Release` workflow (Actions, Run
  workflow, enter the version). It runs the tests, checks that the exported API
  has no incompatible change against `graphql-go/graphql` `v0.8.1` (ignoring the
  module path rename) or against the latest tag, and that new API comes with a
  minor version. Then it creates the tag, publishes a GitHub Release with
  generated notes grouped by type label and crediting authors, and warms the Go
  module proxy. Do not create release tags by hand.
- A release candidate comes before each minor release, so that applications
  can test it before the release is tagged. With every pull request of the
  release merged and the Upgrading guide prepared for it, the maintainer runs
  the `Release` workflow with `vX.Y.0-rc.1`: it runs the checks of `vX.Y.0`,
  tags the candidate and publishes it as a GitHub pre-release, without an
  announcement. Applications try it with
  `go get github.com/gql-go/graphql@vX.Y.0-rc.1`; `go get` without a version,
  `@latest` and `go get -u` never pick a candidate, though a dependency that
  requires one brings it into a build. A problem found is fixed through a pull
  request and a new candidate, numbered in sequence: `-rc.2`, and so on. When a candidate passes, the release is
  cut from the same commit; a pull request merged after the candidate calls for
  a new one. A patch release, which carries fixes only, is released without a
  candidate.
- Patches of an older minor line (security fixes, see the security policy) are
  released from its `release-X.Y` branch, for example `release-0.9`: fixes reach
  it through pull requests, and the `Release` workflow runs from that branch
  with the patch version.
- Release notes live in GitHub Releases; there is no `CHANGELOG.md`.
- After a minor release, the maintainer who cut it posts an announcement in
  [Discussions](https://github.com/orgs/gql-go/discussions/categories/announcements),
  using the prefilled link in the `Release` run summary.
- Tags are immutable. Never delete, move or re-push a published tag; the Go
  module proxy caches every version permanently. To withdraw a bad release, add
  a `retract` directive to `go.mod` and publish a new version.
- Tags `v0.4.18` to `v0.8.1` are inherited from `graphql-go/graphql` and declare
  that module path (or none). They stay in the repository for history and are
  retracted in `go.mod`; keep that `retract` block.
