package graphql_test

import (
	"reflect"
	"sort"
	"testing"

	"github.com/gql-go/graphql"
)

type TagBase struct {
	Level int
}

// graphqlTagged uses the graphql tag, which gqlTagged replaces with the name
// option of the gql tag, field by field.
type graphqlTagged struct {
	Pages   int    `graphql:"pages"`
	Note    string `json:"-" graphql:"note"`
	Secret  string `json:"-" graphql:"hidden"`
	Skipped string `graphql:"-"`
	TagBase `graphql:"base"`
}

type gqlTagged struct {
	Pages   int    `gql:"name:pages"`
	Note    string `json:"-" gql:"name:note"`
	Secret  string `json:"-" gql:"name:hidden"`
	Skipped string `gql:"-"`
	TagBase `gql:"name:base"`
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// tagBehaviour gathers what the tags of T decide: the fields of the derived
// object and input types, the result of a query on the derived object and on
// a type declared by hand with the default resolver, and the arguments
// ArgsAs decodes.
func tagBehaviour[T any](t *testing.T, value T) map[string]interface{} {
	t.Helper()
	reg := graphql.NewTypeRegistry()
	object := graphql.ObjectOf[T](reg, graphql.ObjectOfConfig{Name: "Tagged"})
	input := graphql.InputOf[T](reg, graphql.InputOfConfig{Name: "TaggedInput"})
	byHand := graphql.NewObject(graphql.ObjectConfig{Name: "ByHand", Fields: graphql.Fields{
		"pages":  {Type: graphql.Int},
		"note":   {Type: graphql.String},
		"hidden": {Type: graphql.String},
	}})
	resolve := func(graphql.ResolveParams) (interface{}, error) { return value, nil }
	var decoded T
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"derived": {Type: object, Resolve: resolve},
		"byHand":  {Type: byHand, Resolve: resolve},
		"args": {
			Type: graphql.Boolean,
			Args: graphql.FieldConfigArgument{
				"pages":  {Type: graphql.Int},
				"note":   {Type: graphql.String},
				"hidden": {Type: graphql.String},
			},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				var err error
				decoded, err = graphql.ArgsAs[T](p)
				return err == nil, err
			},
		},
		"input": {
			Type: graphql.Boolean,
			Args: graphql.FieldConfigArgument{"in": {Type: input}},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		derived { pages note hidden base { level } }
		byHand { pages note hidden }
		args(pages: 2, note: "n", hidden: "h")
	}`})
	if len(result.Errors) > 0 {
		t.Fatalf("%T: %v", value, result.Errors)
	}
	return map[string]interface{}{
		"object fields": sortedKeys(object.Fields()),
		"input fields":  sortedKeys(input.Fields()),
		"data":          result.Data,
		"decoded":       reflect.ValueOf(decoded).Field(0).Int(),
		"decoded note":  reflect.ValueOf(decoded).Field(1).String(),
		"decoded hide":  reflect.ValueOf(decoded).Field(2).String(),
	}
}

// The name option of the gql tag does all that a graphql tag does.
func TestGQLTag_CoversGraphQLTag(t *testing.T) {
	legacy := tagBehaviour(t, graphqlTagged{Pages: 1, Note: "n", Secret: "s", Skipped: "x", TagBase: TagBase{Level: 3}})
	current := tagBehaviour(t, gqlTagged{Pages: 1, Note: "n", Secret: "s", Skipped: "x", TagBase: TagBase{Level: 3}})
	if !reflect.DeepEqual(legacy, current) {
		t.Errorf("graphql tag: %v\ngql tag:     %v", legacy, current)
	}
	want := []string{"base", "hidden", "note", "pages"}
	if !reflect.DeepEqual(current["object fields"], want) {
		t.Errorf("object fields %v", current["object fields"])
	}
	if current["decoded hide"] != "h" {
		t.Errorf("decoded %v", current)
	}
}

// A name in the gql tag wins over a graphql tag of "-", as its other options
// do.
func TestGQLTag_NameWinsOverGraphQLDash(t *testing.T) {
	type tagged struct {
		Note string `gql:"name:note" graphql:"-"`
	}
	object := graphql.ObjectOf[tagged](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{Name: "Tagged"})
	if got := sortedKeys(object.Fields()); !reflect.DeepEqual(got, []string{"note"}) {
		t.Errorf("fields %v", got)
	}
}
