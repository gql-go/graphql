---
title: Upgrading between releases
description: "Every behaviour change in each release of gql-go/graphql and gql-go/handler: who is affected, what changed and how to adjust the code."
linkTitle: Upgrading
weight: 2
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
