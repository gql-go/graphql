package unit_test

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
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
	fails("does not infinite loop on recursive fragments", `
      subscription NoInfiniteLoop {
        ...A
      }

      fragment A on SubscriptionRoot {
        ...A
      }`,
		testutil.RuleError(`Subscription "NoInfiniteLoop" must select one top level field.`, 2, 35))
	passes("leaves an operation through a fragment cycle to NoFragmentCyclesRule", `
      subscription S0 {
        ...F
      }

      subscription S1 {
        ...G
      }

      fragment F on SubscriptionRoot {
        ...G
        x: importantEmails
      }

      fragment G on SubscriptionRoot {
        ...F
        x: __typename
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
	fails("fails with @skip or @include directive", `
      subscription RequiredRuntimeValidation($bool: Boolean!) {
        newMessage @include(if: $bool) {
          body
          sender
        }
        disallowedSecondRootField @skip(if: $bool)
      }`,
		testutil.RuleError("Subscription \"RequiredRuntimeValidation\" must not use `@skip` or `@include` directives in the top level selection.", 3, 20, 7, 35))
	fails("fails with @skip or @include directive in anonymous subscription", `
      subscription ($bool: Boolean!) {
        newMessage @include(if: $bool) {
          body
          sender
        }
        disallowedSecondRootField @skip(if: $bool)
      }`,
		testutil.RuleError("Anonymous Subscription must not use `@skip` or `@include` directives in the top level selection.", 3, 20, 7, 35))
	fails("fails with literal @skip or @include on fields, inline fragments and spreads", `
      subscription {
        importantEmails
        notImportantEmails @skip(if: false)
        ... @include(if: true) {
          spamEmails
        }
        ...F @skip(if: false) @include(if: true)
      }

      fragment F on SubscriptionRoot {
        deletedEmails
      }`,
		testutil.RuleError("Anonymous Subscription must not use `@skip` or `@include` directives in the top level selection.", 4, 28, 5, 13, 8, 14))
	fails("reports @skip and @include in the order the fragments are walked", `
      subscription {
        ...F
        importantEmails @skip(if: true)
      }

      fragment F on SubscriptionRoot {
        notImportantEmails @include(if: true)
      }`,
		testutil.RuleError("Anonymous Subscription must not use `@skip` or `@include` directives in the top level selection.", 8, 28, 4, 25))
	fails("fails with @skip in a spread fragment, below a field-only operation", `
      subscription {
        ...F
      }

      fragment F on SubscriptionRoot {
        importantEmails @skip(if: false)
      }`,
		testutil.RuleError("Anonymous Subscription must not use `@skip` or `@include` directives in the top level selection.", 7, 25))
	passes("allows @skip and @include below the root field", `
      subscription {
        newMessage {
          body @skip(if: true)
          sender @include(if: false)
        }
      }`)
	fails("fails with no root field through a fragment on another type", `
      subscription NoRootField {
        ... on QueryRoot {
          dummy
        }
      }`,
		testutil.RuleError(`Subscription "NoRootField" must select one top level field.`, 2, 32))
	fails("counts a field with a directive other than @skip or @include", `
      subscription {
        importantEmails
        notImportantEmails @custom(if: false)
      }`,
		testutil.RuleError(`Anonymous Subscription must select only one top level field.`, 4, 9))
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

// A fragment built without a selection set, which the parser never gives,
// selects no root field.
func TestSingleFieldSubscriptionsRule_FragmentWithoutSelectionSet(t *testing.T) {
	doc, err := parser.Parse(parser.ParseParams{Source: "subscription { ...F } fragment F on SubscriptionRoot { importantEmails }"})
	if err != nil {
		t.Fatal(err)
	}
	doc.Definitions[1].(*ast.FragmentDefinition).SelectionSet = nil
	result := graphql.ValidateDocument(singleFieldSubscriptionsSchema(t, true), doc, []graphql.ValidationRuleFn{graphql.SingleFieldSubscriptionsRule})
	if len(result.Errors) != 1 || result.Errors[0].Message != "Anonymous Subscription must select one top level field." {
		t.Errorf("expected the no root field error, got %v", result.Errors)
	}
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

// TestSingleFieldSubscriptionsRule_LongFragmentChain validates a chain of
// fragments far longer than the parser's depth limit with a small stack, in
// a process of its own, since exhausting the stack ends the process.
func TestSingleFieldSubscriptionsRule_LongFragmentChain(t *testing.T) {
	if os.Getenv("GQL_SUBSCRIPTION_RULE_CHAIN") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSingleFieldSubscriptionsRule_LongFragmentChain$")
		cmd.Env = append(os.Environ(), "GQL_SUBSCRIPTION_RULE_CHAIN=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%.2000s", err, out)
		}
		return
	}
	debug.SetMaxStack(8 << 20)
	const n = 60000
	var b strings.Builder
	b.WriteString("subscription { ...F1 }\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "fragment F%d on SubscriptionRoot { ...F%d }\n", i, i+1)
	}
	fmt.Fprintf(&b, "fragment F%d on SubscriptionRoot { importantEmails notImportantEmails }\n", n)
	doc, err := parser.Parse(parser.ParseParams{Source: b.String()})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.ValidateDocument(singleFieldSubscriptionsSchema(t, true), doc, []graphql.ValidationRuleFn{graphql.SingleFieldSubscriptionsRule})
	if len(result.Errors) != 1 || result.Errors[0].Message != "Anonymous Subscription must select only one top level field." {
		t.Errorf("expected the single root field error, got %v", result.Errors)
	}
}
