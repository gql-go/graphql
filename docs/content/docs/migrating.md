---
title: Migrating from graphql-go
description: "Move from graphql-go/graphql to gql-go/graphql by changing the module path: the steps, what stays the same, why some behaviour changes and where each change is listed."
linkTitle: Migrating from graphql-go
weight: 10
prev: /docs/language-tools
next: /docs/upgrading
---

`github.com/gql-go/graphql` continues
[`github.com/graphql-go/graphql`](https://github.com/graphql-go/graphql) from its
last release, `v0.8.1`. The package name and the API are the same: migrating is a
change of module path, and code written for `v0.8.1` keeps compiling. Behaviour
stays the same except where a release fixed a bug; each such change is listed,
with how to adjust, in [Upgrading between releases]({{< relref "upgrading" >}}).

## Before you start

- **Go version.** Releases from `v0.10.0` require Go 1.27 or newer. With the
  default `GOTOOLCHAIN=auto`, the `go` command downloads it when needed. If you
  cannot upgrade Go yet, use `v0.9.x`, which builds with Go 1.21 and receives
  security fixes for the period stated in the
  [security policy](https://github.com/gql-go/.github/blob/master/SECURITY.md).
- **Move every import together.** `github.com/graphql-go/graphql` and
  `github.com/gql-go/graphql` are different modules, so their types are
  different types: a schema built with one cannot be passed to code that
  imports the other. Migrate all packages in your module at once, and use
  [`github.com/gql-go/handler`](https://github.com/gql-go/handler) in place of
  `github.com/graphql-go/handler`. A third-party package that imports
  `graphql-go/graphql` has to move too before it can work with your schema.

## Steps

1. Replace the import paths in your Go files. On Linux and macOS:

   ```sh
   grep -rl --null --include='*.go' 'github.com/graphql-go/' . |
     xargs -0 perl -pi -e 's#github\.com/graphql-go/(graphql|handler)\b#github.com/gql-go/$1#g'
   ```

   Or use your editor's search and replace:

   ```text
   github.com/graphql-go/graphql  ->  github.com/gql-go/graphql
   github.com/graphql-go/handler  ->  github.com/gql-go/handler
   ```

2. Add the new modules and drop the old ones from `go.mod`. With Go 1.27 or
   newer:

   ```sh
   go get github.com/gql-go/graphql@latest
   go get github.com/gql-go/handler@latest   # if you use the handler
   go mod tidy
   ```

   `go get` raises the `go` directive of your module to 1.27 if it is lower.

   To stay on Go 1.21, use the `v0.9` line of the library and the `v0.3` line
   of the handler, which build with it:

   ```sh
   go get github.com/gql-go/graphql@v0.9
   go get github.com/gql-go/handler@v0.3     # if you use the handler
   go mod tidy
   ```

   If your module has a `vendor` directory, update it after `go mod tidy` with
   `go mod vendor`, or `GOWORK=off go mod vendor` when the module is part of a
   workspace. A workspace that vendors at its root uses `go work vendor`
   (Go 1.22 or newer).

3. Build and run your tests:

   ```sh
   go build ./...
   go test ./...
   ```

## What stays the same

The API of `v0.8.1` is kept as it is: no exported symbol is removed or changed,
and the inherited test suite runs unmodified in CI. This includes usage that is
not formally documented but that production code depends on, such as
`DefaultResolveFn` resolving struct fields by their `json` tag, `ResolveParams`
and `ResolveInfo` built by hand, `Schema.AppendType` after `NewSchema`, and
panics in resolvers turned into field errors.

New features are opt-in: they are enabled through configuration, and the
default stays as it was.

## Why some behaviour changes

`graphql-go/graphql` has had no release since `v0.8.1`, in 2023, and its code base had
accumulated bugs: panics, data races, results that changed between runs of the
same program, output that was not valid GraphQL, and behaviour that departed
from the GraphQL specification. Fixing them is the reason this project exists.

Keeping every one of those behaviours as the default, behind an option to turn
the fix on, has a cost that grows with each fix: the broken default stays for
everyone who does not opt in, the code carries two paths for the same thing,
and the library drifts further from the specification and from `graphql-js`,
which it follows. Some fixes would also need workarounds around code that was
never designed for the correct behaviour, which makes the next fix harder.

So the line is drawn this way:

- **The API does not change.** No exported symbol is removed or changed, and
  CI checks it on every pull request. Code that compiles keeps compiling.
- **Bugs are fixed in the default behaviour.** A panic, a race, a hang, an order
  or result that changes between runs, output that is not valid GraphQL for its
  type, and behaviour that contradicts the specification with no valid use are
  fixed directly.
- **Valid behaviour stays, and the new one is opt-in.** When the current
  behaviour is valid and code may reasonably depend on it, the new behaviour is
  enabled through configuration and the default stays as it was.
- **Every change is documented, by release.** Each fix that working code can
  observe is listed in [Upgrading between releases]({{< relref "upgrading" >}})
  under the release that contains it, with who is affected and how to adjust
  the code. Before you upgrade, read the sections of the releases you skip.

## Following new releases

The guides describe the latest release, and mark each feature added after
`v0.9.0` with the version that introduced it.
[Upgrading between releases]({{< relref "upgrading" >}}) lists the behaviour
changes of each release. The
[release notes](https://github.com/gql-go/graphql/releases) list every change,
grouped by type, with a link to the pull request that explains it, and
[Announcements](https://github.com/orgs/gql-go/discussions/categories/announcements)
covers each minor release.

## Older versions

The tags `v0.4.18` to `v0.8.1` in this repository are inherited from
`graphql-go/graphql` and declare that module path. They are retracted: `go get`
warns about them and `go list -m -versions` hides them. To use those versions,
keep importing `github.com/graphql-go/graphql`.
