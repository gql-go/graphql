---
title: Upgrading between releases
description: "Every behaviour change in each release of gql-go/graphql and gql-go/handler: who is affected, what changed and how to adjust the code."
linkTitle: Upgrading
weight: 11
---

Each release keeps the API of the previous one: code that compiles keeps
compiling. Behaviour can change when a release fixes a bug, such as a panic, a
race, a result that changed between runs or output that was not valid GraphQL.
[Why some behaviour changes]({{< relref "../migrating#why-some-behaviour-changes" >}})
explains where the line is drawn.

The pages in this section list every such change that code which worked with
the previous release can observe, one page per minor release, with who is
affected and how to adjust. New features that you enable through configuration
change nothing until you enable them; they are described in the guide of their
topic.

To upgrade, read the pages of every release after the one you use, up to the
one you are moving to. A release that has no page, or no section in the page of
its minor version, has no behaviour changes. Coming from `graphql-go/graphql`,
start at `v0.9`, after the [migration guide]({{< relref "../migrating" >}}).

Each entry has the same parts:

- **Who is affected**: check whether your code does what it describes.
- **What changed**: the behaviour before and after, with the pull request.
- **How to adjust**: what to change in your code, with an example when code has
  to change.

## Release candidates

Each minor release of `gql-go/graphql` is published first as a release
candidate (from `v0.15.0`), a version with an `-rc.N` suffix such as
`v0.15.0-rc.1`, so that you can run your code against it before the release
is tagged:

```sh
go get github.com/gql-go/graphql@v0.15.0-rc.1
```

Patch releases, which carry fixes only, are published directly, without a
candidate, and so is every release of `gql-go/handler`.

- A candidate is the release as it is meant to ship: its code has passed the
  same checks, and its page in this guide already lists the behaviour changes
  of the release.
- Go never picks a candidate for a version you did not ask for: `go get`
  without a version, `@latest` and `go get -u` stay on the latest release.
  A candidate reaches a build only when a module asks for it by its version:
  yours, or a dependency of yours, since Go builds with the highest version
  that any module of the build requires. Check `go list -m
  github.com/gql-go/graphql` if you did not expect one. Once you are on a
  candidate, `go get -u` keeps it until the release is out, and then moves to
  the release; a newer candidate is also asked for by its version.
- Candidates are listed as pre-releases on the
  [releases page](https://github.com/gql-go/graphql/releases), with a link to
  the behaviour changes of their release.
- A problem found in a candidate is fixed before the release, and a new
  candidate follows, `-rc.2` and so on. Report it as an issue, with the
  candidate's version.
- The release is the candidate that passed, tagged with the version without
  the suffix. Move to it once it is out; a candidate is not supported after
  its release.
