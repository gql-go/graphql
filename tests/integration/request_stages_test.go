package integration_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

// BenchmarkRequestStages measures apart what a request costs before it runs
// when no plan cache has it.
func BenchmarkRequestStages(b *testing.B) {
	var large strings.Builder
	large.WriteString("query Large($id: ID, $command: DogCommand = SIT) {")
	for i := range 100 {
		fmt.Fprintf(&large, " a%d: human(id: $id) { name(surname: true) iq pets { name ... on Dog { barkVolume doesKnowCommand(dogCommand: $command) } } }", i)
	}
	large.WriteString(" }")
	documents := []struct{ name, document string }{{"Typename", "{ __typename }"}}
	documents = append(documents,
		struct{ name, document string }{"SingleField", "{ dog { name } }"},
		struct{ name, document string }{"FieldsAndArguments", `{
			human(id: "4") { name(surname: true) iq pets { name } }
			dog { name nickname barkVolume isHousetrained(atOtherHomes: true) }
			complicatedArgs { intArgField(intArg: 2) stringArgField(stringArg: "a") enumArgField(enumArg: TAN) }
		}`},
		struct{ name, document string }{"VariablesAndFragments", `
			query Pets($id: ID, $command: DogCommand = SIT, $surname: Boolean = false) {
				human(id: $id) { name(surname: $surname) pets { ...PetFields } }
				dog { ...DogFields doesKnowCommand(dogCommand: $command) }
				catOrDog { ... on Cat { nickname meowVolume } ... on Dog { nickname barkVolume } }
			}
			fragment PetFields on Pet { name ... on Dog { barkVolume } ... on Cat { meowVolume } }
			fragment DogFields on Dog { name nickname barks isHousetrained(atOtherHomes: true) }`})
	documents = append(documents, struct{ name, document string }{"Introspection", testutil.IntrospectionQuery},
		struct{ name, document string }{"Large", large.String()})
	for _, d := range documents {
		doc, err := parser.Parse(parser.ParseParams{Source: d.document})
		if err != nil {
			b.Fatal(err)
		}
		b.Run(d.name+"/parse", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := parser.Parse(parser.ParseParams{Source: d.document}); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(d.name+"/validate", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if r := graphql.ValidateDocument(testutil.TestSchema, doc, nil); !r.IsValid {
					b.Fatal(r.Errors)
				}
			}
		})
		b.Run(d.name+"/plan", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := graphql.PlanQuery(testutil.TestSchema, doc, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
