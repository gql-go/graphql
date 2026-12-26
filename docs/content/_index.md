---
title: "gql-go/graphql: code-first GraphQL for Go"
layout: hextra-home
params:
  width: wide
---

{{< hextra/hero-container image="images/logo.png" imageWidth="300" imageHeight="300" imageTitle="gql-go gopher" >}}

<div class="hx:mt-6 hx:mb-6">
{{< hextra/hero-headline >}}
  Code-first GraphQL for Go
{{< /hextra/hero-headline >}}
</div>

<div class="hx:mb-12">
{{< hextra/hero-subtitle >}}
  A GraphQL implementation that follows the specification and graphql-js,&nbsp;<br class="hx:sm:block hx:hidden" />and keeps the code you wrote for graphql-go working.
{{< /hextra/hero-subtitle >}}
</div>

<div class="hx:mb-6">
{{< hextra/hero-button text="Get started" link="docs/getting-started" >}}
</div>

{{< /hextra/hero-container >}}

<div class="hx:mt-6"></div>

{{< hextra/feature-grid cols=3 >}}
  {{< hextra/feature-card
    icon="shield-check"
    title="Backward compatible"
    subtitle="Code written for graphql-go/graphql v0.8.1 keeps compiling. Bug fixes apply by default. Changes to valid behaviour are opt-in."
    style="background: radial-gradient(ellipse at 50% 80%,rgba(225,0,152,0.15),hsla(0,0%,100%,0));"
    link="docs/migrating" >}}
  {{< hextra/feature-card
    icon="badge-check"
    title="Specification first"
    subtitle="Follows the GraphQL specification, with graphql-js as the reference for behaviour. A difference is a bug or a roadmap item."
    style="background: radial-gradient(ellipse at 50% 80%,rgba(95,224,247,0.15),hsla(0,0%,100%,0));"
    link="https://spec.graphql.org/" >}}
  {{< hextra/feature-card
    icon="code"
    title="Code-first schemas"
    subtitle="Your schema is Go code: compose it with functions, build it at runtime, test it with go test. Skip the generate step and its dependencies: the module needs only the standard library."
    style="background: radial-gradient(ellipse at 50% 80%,rgba(142,53,254,0.15),hsla(0,0%,100%,0));"
    link="docs/why-code-first" >}}
  {{< hextra/feature-card
    icon="lightning-bolt"
    title="Queries, mutations and subscriptions"
    subtitle="context.Context propagation, concurrent resolvers and query plans that reuse the work of a repeated operation."
    link="https://pkg.go.dev/github.com/gql-go/graphql" >}}
  {{< hextra/feature-card
    icon="puzzle"
    title="Extensible"
    subtitle="Hooks around parsing, validation, execution and field resolution, and custom validation rules."
    link="https://pkg.go.dev/github.com/gql-go/graphql#Extension" >}}
  {{< hextra/feature-card
    icon="users"
    title="Community maintained"
    subtitle="Regular releases, answered issues and an open roadmap, continuing the work of graphql-go/graphql."
    link="https://github.com/gql-go/graphql#roadmap" >}}
{{< /hextra/feature-grid >}}
