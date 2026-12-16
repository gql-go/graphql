package unit_test

import (
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/testutil"
)

// singleFieldSubscriptionsSchema is the schema of graphql-js's tests of
// SingleFieldSubscriptionsRule.
func singleFieldSubscriptionsSchema(t *testing.T, withSubscription bool) *graphql.Schema {
	t.Helper()
	message := graphql.NewObject(graphql.ObjectConfig{Name: "Message", Fields: graphql.Fields{
		"body":   &graphql.Field{Type: graphql.String},
		"sender": &graphql.Field{Type: graphql.String},
	}})
	config := graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "QueryRoot", Fields: graphql.Fields{
			"dummy": &graphql.Field{Type: graphql.String},
		}}),
	}
	if withSubscription {
		emails := &graphql.Field{Type: graphql.NewList(graphql.String)}
		subscription := graphql.NewObject(graphql.ObjectConfig{Name: "SubscriptionRoot", Fields: graphql.Fields{
			"importantEmails":     emails,
			"notImportantEmails":  emails,
			"moreImportantEmails": emails,
			"spamEmails":          emails,
			"deletedEmails":       emails,
			"archivedEmails":      emails,
			"newMessage":          &graphql.Field{Type: message},
		}})
		config.Subscription = subscription
		config.Types = []graphql.Type{graphql.NewUnion(graphql.UnionConfig{
			Name:  "AnyRoot",
			Types: []*graphql.Object{subscription},
			ResolveType: func(graphql.ResolveTypeParams) *graphql.Object {
				return subscription
			},
		})}
	}
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return &schema
}

func TestSingleFieldSubscriptionsRule(t *testing.T) {
	schema := singleFieldSubscriptionsSchema(t, true)
	passes := func(name, query string) {
		t.Run(name, func(t *testing.T) {
			testutil.ExpectPassesRuleWithSchema(t, schema, graphql.SingleFieldSubscriptionsRule, query)
		})
	}
	fails := func(name, query string, errors ...gqlerrors.FormattedError) {
		t.Run(name, func(t *testing.T) {
			testutil.ExpectFailsRuleWithSchema(t, schema, graphql.SingleFieldSubscriptionsRule, query, errors)
		})
	}

	passes("valid subscription", `
      subscription ImportantEmails {
        importantEmails
      }`)
	passes("valid subscription with fragment", `
      subscription sub {
        ...newMessageFields
      }

      fragment newMessageFields on SubscriptionRoot {
        newMessage {
          body
          sender
        }
      }`)
	passes("valid subscription with fragment and field", `
      subscription sub {
        newMessage {
          body
        }
        ...newMessageFields
      }

      fragment newMessageFields on SubscriptionRoot {
        newMessage {
          body
          sender
        }
      }`)
	fails("fails with more than one root field", `
      subscription ImportantEmails {
        importantEmails
        notImportantEmails
      }`,
		testutil.RuleError(`Subscription "ImportantEmails" must select only one top level field.`, 4, 9))
	fails("fails with more than one root field including introspection", `
      subscription ImportantEmails {
        importantEmails
        __typename
      }`,
		testutil.RuleError(`Subscription "ImportantEmails" must select only one top level field.`, 4, 9),
		testutil.RuleError(`Subscription "ImportantEmails" must not select an introspection top level field.`, 4, 9))
	fails("fails with more than one root field including aliased introspection via fragment", `
      subscription ImportantEmails {
        importantEmails
        ...Introspection
      }

      fragment Introspection on SubscriptionRoot {
        typename: __typename
      }`,
		testutil.RuleError(`Subscription "ImportantEmails" must select only one top level field.`, 8, 9),
		testutil.RuleError(`Subscription "ImportantEmails" must not select an introspection top level field.`, 8, 9))
	fails("fails with many more than one root field", `
      subscription ImportantEmails {
        importantEmails
        notImportantEmails
        spamEmails
      }`,
		testutil.RuleError(`Subscription "ImportantEmails" must select only one top level field.`, 4, 9, 5, 9))
	fails("fails with many more than one root field via fragments", `
      subscription ImportantEmails {
        importantEmails
        ... {
          more: moreImportantEmails
        }
        ...NotImportantEmails
      }

      fragment NotImportantEmails on SubscriptionRoot {
        notImportantEmails
        deleted: deletedEmails
        ...SpamEmails
      }

      fragment SpamEmails on SubscriptionRoot {
        spamEmails
      }`,
		testutil.RuleError(`Subscription "ImportantEmails" must select only one top level field.`, 5, 11, 11, 9, 12, 9, 17, 9))
	passes("does not infinite loop on recursive fragments", `
      subscription NoInfiniteLoop {
        ...A
      }

      fragment A on SubscriptionRoot {
        ...A
      }`)
	fails("fails with many more than one root field via fragments (anonymous)", `
      subscription {
        importantEmails
        ... {
          more: moreImportantEmails
          ...NotImportantEmails
        }
        ...NotImportantEmails
      }

      fragment NotImportantEmails on SubscriptionRoot {
        notImportantEmails
        deleted: deletedEmails
        ... {
          ... {
            archivedEmails
          }
        }
        ...SpamEmails
      }

      fragment SpamEmails on SubscriptionRoot {
        spamEmails
        ...NonExistentFragment
      }`,
		testutil.RuleError(`Anonymous Subscription must select only one top level field.`, 5, 11, 12, 9, 13, 9, 16, 13, 23, 9))
	fails("fails with more than one root field in anonymous subscriptions", `
      subscription {
        importantEmails
        notImportantEmails
      }`,
		testutil.RuleError(`Anonymous Subscription must select only one top level field.`, 4, 9))
	fails("fails with introspection field", `
      subscription ImportantEmails {
        __typename
      }`,
		testutil.RuleError(`Subscription "ImportantEmails" must not select an introspection top level field.`, 3, 9))
	fails("fails with introspection field in anonymous subscription", `
      subscription {
        __typename
      }`,
		testutil.RuleError(`Anonymous Subscription must not select an introspection top level field.`, 3, 9))
	passes("leaves out a field a literal @skip or @include removes", `
      subscription {
        importantEmails
        notImportantEmails @skip(if: true)
        spamEmails @include(if: false)
        ... @skip(if: true) {
          deletedEmails
        }
      }`)
	passes("leaves out a fragment on another type", `
      subscription {
        importantEmails
        ...F
        ... on QueryRoot {
          dummy
        }
      }

      fragment F on QueryRoot {
        dummy
      }`)
	passes("leaves out a fragment on an unknown type", `
      subscription {
        importantEmails
        ... on Unknown {
          notImportantEmails
        }
      }`)
	fails("counts a fragment on an abstract type of the subscription type", `
      subscription {
        importantEmails
        ... on AnyRoot {
          notImportantEmails
        }
      }`,
		testutil.RuleError(`Anonymous Subscription must select only one top level field.`, 5, 11))
	fails("counts a field that @skip or @include leaves out by a variable", `
      subscription ($skip: Boolean!) {
        importantEmails
        notImportantEmails @skip(if: $skip)
      }`,
		testutil.RuleError(`Anonymous Subscription must select only one top level field.`, 4, 9))
	fails("checks each operation that spreads a shared fragment", `
      subscription A {
        ...F
      }

      subscription B {
        importantEmails
        ...F
      }

      fragment F on SubscriptionRoot {
        notImportantEmails
      }`,
		testutil.RuleError(`Subscription "B" must select only one top level field.`, 12, 9))
	passes("counts one field selected twice under one response name once", `
      subscription {
        importantEmails
        ...F
      }

      fragment F on SubscriptionRoot {
        importantEmails
      }`)
}

func TestSingleFieldSubscriptionsRule_SkipsWithoutSubscriptionType(t *testing.T) {
	testutil.ExpectPassesRuleWithSchema(t, singleFieldSubscriptionsSchema(t, false), graphql.SingleFieldSubscriptionsRule, `
      subscription {
        __typename
      }`)
}

// TestSingleFieldSubscriptionsRule_InDo checks that the rule is among the
// specified rules: a subscription with two root fields fails validation in
// graphql.Do.
func TestSingleFieldSubscriptionsRule_InDo(t *testing.T) {
	result := graphql.Do(graphql.Params{
		Schema:        *singleFieldSubscriptionsSchema(t, true),
		RequestString: `subscription S { importantEmails notImportantEmails }`,
	})
	if len(result.Errors) != 1 || result.Errors[0].Message != `Subscription "S" must select only one top level field.` {
		t.Fatalf("%v", result.Errors)
	}
}
