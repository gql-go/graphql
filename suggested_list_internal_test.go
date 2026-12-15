package graphql

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql/language/parser"
)

func TestSuggestionList_ReturnsResultsWhenInputIsEmpty(t *testing.T) {
	expected := []string{"a"}
	result := suggestionList("", []string{"a"})
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Expected %v, got: %v", expected, result)
	}
}
func TestSuggestionList_ReturnsEmptyArrayWhenThereAreNoOptions(t *testing.T) {
	expected := []string{}
	result := suggestionList("input", []string{})
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Expected %v, got: %v", expected, result)
	}
}
func TestSuggestionList_ReturnsOptionsSortedBasedOnSimilarity(t *testing.T) {
	expected := []string{"abc", "ab", "a"}
	result := suggestionList("abc", []string{"a", "ab", "abc"})
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Expected %v, got: %v", expected, result)
	}
}

// TestSuggestionListOrdersTiesByName gives the options in every order and
// requires the same suggestions, those at the same distance ordered by name.
func TestSuggestionListOrdersTiesByName(t *testing.T) {
	expected := []string{"dog", "dag", "dig", "dob", "doe", "dot", "dug"}
	options := []string{"dug", "dot", "doe", "dob", "dig", "dag", "dog", "cat"}
	assertSameOrderForEveryRotation(t, "dog", options, expected)

	// Numbers past 2^53, which are equal as float64, are still ordered.
	assertSameOrderForEveryRotation(t, "f9007199254740990",
		[]string{"f9007199254740993", "f9007199254740992"},
		[]string{"f9007199254740992", "f9007199254740993"})
}

func assertSameOrderForEveryRotation(t *testing.T, input string, options, expected []string) {
	t.Helper()
	for i := range options {
		rotated := append(append([]string{}, options[i:]...), options[:i]...)
		for _, opts := range [][]string{rotated, reversed(rotated)} {
			result := suggestionList(input, opts)
			if !reflect.DeepEqual(expected, result) {
				t.Fatalf("options %v: expected %v, got: %v", opts, expected, result)
			}
		}
	}
}

func reversed(s []string) []string {
	r := make([]string, len(s))
	for i, v := range s {
		r[len(s)-1-i] = v
	}
	return r
}

func TestNaturalCompare(t *testing.T) {
	tests := []struct {
		a, b string
		sign int
	}{
		{"", "", 0},
		{"a", "a", 0},
		{"a", "b", -1},
		{"b", "a", 1},
		{"a", "ab", -1},
		{"B", "a", -1},
		{"a2", "a10", -1},
		{"a10", "a9", 1},
		{"a10b", "a10c", -1},
		{"a1", "a1", 0},
		{"0", "00", -1},
		{"a01", "a1", -1},
		{"a1b", "a01b", 1},
		{"1", "a", -1},
		{"a9007199254740993", "a9007199254740992", 1},
		{"a9007199254740993b", "a9007199254740992c", 1},
		{"a123456789012345678901", "a99999999999999999999", 1},
		{"a10", "a010", 1},
	}
	for _, test := range tests {
		got := naturalCompare(test.a, test.b)
		if (got < 0 && test.sign >= 0) || (got > 0 && test.sign <= 0) || (got == 0 && test.sign != 0) {
			t.Errorf("naturalCompare(%q, %q) = %d, want the sign of %d", test.a, test.b, got, test.sign)
		}
	}
}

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

// TestSuggestionListAsGraphQLJS runs the cases of graphql-js's
// suggestionList tests, and two more ties ordered by name, digits by value.
func TestSuggestionListAsGraphQLJS(t *testing.T) {
	tests := []struct {
		input    string
		options  []string
		expected []string
	}{
		{"", []string{"a"}, []string{"a"}},
		{"input", []string{}, []string{}},
		{"greenish", []string{"green"}, []string{"green"}},
		{"green", []string{"greenish"}, []string{"greenish"}},
		{"verylongstring", []string{"VERYLONGSTRING"}, []string{"VERYLONGSTRING"}},
		{"VERYLONGSTRING", []string{"verylongstring"}, []string{"verylongstring"}},
		{"VERYLONGSTRING", []string{"VeryLongString"}, []string{"VeryLongString"}},
		{"agr", []string{"arg"}, []string{"arg"}},
		{"214365879", []string{"123456789"}, []string{"123456789"}},
		{"aaaa", []string{"aaab"}, []string{"aaab"}},
		{"aaaa", []string{"aabb"}, []string{"aabb"}},
		{"aaaa", []string{"abbb"}, []string{}},
		{"ab", []string{"ca"}, []string{}},
		{"abc", []string{"a", "ab", "abc"}, []string{"abc", "ab", "a"}},
		{"a", []string{"az", "ax", "ay"}, []string{"ax", "ay", "az"}},
		{"boo", []string{"moo", "foo", "zoo"}, []string{"foo", "moo", "zoo"}},
		{"abc", []string{"a1", "a12", "a2"}, []string{"a1", "a2", "a12"}},
	}
	for _, test := range tests {
		result := suggestionList(test.input, test.options)
		if !reflect.DeepEqual(test.expected, result) {
			t.Errorf("suggestionList(%q, %q) = %q, want %q", test.input, test.options, result, test.expected)
		}
	}
}

// TestLexicalDistance checks the distance itself, under a threshold that
// does not cut it short, and that a threshold below it rejects the option.
func TestLexicalDistance(t *testing.T) {
	tests := []struct {
		input, option string
		distance      int
	}{
		{"name", "name", 0},
		{"name", "Name", 1},
		{"NAME", "name", 1},
		{"field", "fiedl", 1},
		{"name", "names", 1},
		{"names", "name", 1},
		{"name", "nape", 1},
		{"kitten", "sitting", 3},
		{"", "abc", 3},
	}
	for _, test := range tests {
		lower := strings.ToLower(test.input)
		d, ok := lexicalDistance(test.input, lower, test.option, 10)
		if !ok || d != test.distance {
			t.Errorf("lexicalDistance(%q, %q) = %d, %v, want %d", test.input, test.option, d, ok, test.distance)
		}
		if test.distance > 0 {
			if _, ok := lexicalDistance(test.input, lower, test.option, test.distance-1); ok {
				t.Errorf("lexicalDistance(%q, %q) is within %d", test.input, test.option, test.distance-1)
			}
		}
	}
}
