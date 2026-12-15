package graphql

import (
	"testing"

	"github.com/gql-go/graphql/language/parser"
)

// TestUnknownFieldSuggestionsAreTheSameOnEveryRun validates a document with an
// unknown field many times: the fields of the type come from a map, in random
// order, and the message must not depend on it.
func TestUnknownFieldSuggestionsAreTheSameOnEveryRun(t *testing.T) {
	fields := Fields{}
	for _, name := range []string{"dag", "dig", "dob", "doe", "dot", "dug"} {
		fields[name] = &Field{Type: String}
	}
	schema, err := NewSchema(SchemaConfig{Query: NewObject(ObjectConfig{Name: "Query", Fields: fields})})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: "{ dog }"})
	if err != nil {
		t.Fatal(err)
	}
	expected := `Cannot query field "dog" on type "Query". Did you mean "dag", "dig", "dob", "doe", or "dot"?`
	for i := 0; i < 50; i++ {
		r := ValidateDocument(&schema, doc, []ValidationRuleFn{FieldsOnCorrectTypeRule})
		if len(r.Errors) != 1 || r.Errors[0].Message != expected {
			t.Fatalf("run %d: expected %q, got: %v", i, expected, r.Errors)
		}
	}
}
