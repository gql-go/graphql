// Package graphql is a code-first implementation of GraphQL for Go. It follows
// the [GraphQL specification], uses graphql-js as the reference for behaviour,
// and is the community-maintained continuation of
// github.com/graphql-go/graphql.
//
// A schema is built from Go values with [NewSchema], [NewObject] and the other
// type constructors. [Do] parses, validates and executes a request against it,
// [Execute] runs a document that is already parsed, and [Subscribe] starts a
// subscription.
//
// The guides are at https://gql-go.github.io/graphql/.
//
// [GraphQL specification]: https://spec.graphql.org/
package graphql
