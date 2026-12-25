package unit_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

type mergeSearchArgs struct {
	Search *string
}

type mergePageArgs struct {
	Limit  int `gql:"default:20"`
	Offset int `gql:"default:0"`
}

func mergeNames(args graphql.FieldConfigArgument) []string {
	var names []string
	for name := range args {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Derived and hand-written groups compose into one map, which a resolver
// decodes and NewSchema validates as any other.
func TestMergeArgs_Compose(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	existing := graphql.FieldConfigArgument{
		"includeArchived": {Type: graphql.Boolean, DefaultValue: true, Description: "Include archived products."},
	}
	args, err := graphql.MergeArgs(graphql.ArgsOf[mergeSearchArgs](reg), graphql.ArgsOf[mergePageArgs](reg), existing)
	if err != nil {
		t.Fatal(err)
	}
	if got := mergeNames(args); !slices.Equal(got, []string{"includeArchived", "limit", "offset", "search"}) {
		t.Fatalf("names = %v", got)
	}
	type all struct {
		mergeSearchArgs
		mergePageArgs
		IncludeArchived bool
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"products": &graphql.Field{
				Type: graphql.String,
				Args: args,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					a, err := graphql.ArgsAs[all](p)
					if err != nil || a.Search == nil {
						return nil, err
					}
					return fmt.Sprintf("%s %d %d %v", *a.Search, a.Limit, a.Offset, a.IncludeArchived), nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ products(search: "lamp", offset: 3) }`}))
	if got, want := string(out), `{"data":{"products":"lamp 20 3 true"}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The result and its arguments are the caller's: changing them leaves the
// groups as they are, and the exported fields of an argument are copied.
func TestMergeArgs_Independent(t *testing.T) {
	meta := graphql.NewMetadata(map[string]interface{}{"k": "v"})
	group := graphql.FieldConfigArgument{
		"old": {Type: graphql.Int, DefaultValue: 1, Description: "d", DeprecationReason: "gone", Metadata: meta},
	}
	args, err := graphql.MergeArgs(group)
	if err != nil {
		t.Fatal(err)
	}
	if args["old"] == group["old"] {
		t.Fatal("the argument was not copied")
	}
	if got := *args["old"]; got.Type != graphql.Int || got.DefaultValue != 1 || got.Description != "d" || got.DeprecationReason != "gone" || got.Metadata != meta {
		t.Errorf("copy = %+v", got)
	}
	args["old"].DefaultValue = 2
	args["old"].Description = "changed"
	args["new"] = &graphql.ArgumentConfig{Type: graphql.String}
	delete(args, "old")
	if len(group) != 1 || group["old"].DefaultValue != 1 || group["old"].Description != "d" {
		t.Errorf("group changed: %+v", group["old"])
	}
}

func TestMergeArgs_Empty(t *testing.T) {
	for name, groups := range map[string][]graphql.FieldConfigArgument{
		"none":         nil,
		"nil group":    {nil},
		"empty groups": {{}, {}},
	} {
		args, err := graphql.MergeArgs(groups...)
		if err != nil || args == nil || len(args) != 0 {
			t.Errorf("%s: %v, %v; want an empty map", name, args, err)
			continue
		}
		args["x"] = &graphql.ArgumentConfig{Type: graphql.Int}
	}
}

// Every name given twice is an error, whatever the definitions, and so is a
// nil argument; the error lists them in sorted order and there is no result.
func TestMergeArgs_Errors(t *testing.T) {
	shared := &graphql.ArgumentConfig{Type: graphql.Int}
	cases := []struct {
		name   string
		groups []graphql.FieldConfigArgument
		want   string
	}{
		{"same pointer", []graphql.FieldConfigArgument{{"a": shared}, {"a": shared}}, "graphql: MergeArgs: arguments given by more than one group: a"},
		{"identical", []graphql.FieldConfigArgument{{"a": {Type: graphql.Int}}, {"a": {Type: graphql.Int}}}, "graphql: MergeArgs: arguments given by more than one group: a"},
		{"case sensitive", []graphql.FieldConfigArgument{{"a": {Type: graphql.Int}}, {"A": {Type: graphql.Int}}}, ""},
		{"sorted, once each", []graphql.FieldConfigArgument{
			{"z": {Type: graphql.Int}, "b": {Type: graphql.Int}},
			{"z": {Type: graphql.Int}, "b": {Type: graphql.Int}},
			{"z": {Type: graphql.Int}},
		}, "graphql: MergeArgs: arguments given by more than one group: b, z"},
		{"nil", []graphql.FieldConfigArgument{{"y": nil, "x": nil, "ok": {Type: graphql.Int}}}, "graphql: MergeArgs: nil arguments: x, y"},
		{"both", []graphql.FieldConfigArgument{{"a": {Type: graphql.Int}, "n": nil}, {"a": {Type: graphql.Int}}}, "graphql: MergeArgs: arguments given by more than one group: a; nil arguments: n"},
		{"nil first", []graphql.FieldConfigArgument{{"n": nil}, {"n": {Type: graphql.Int}}}, "graphql: MergeArgs: arguments given by more than one group: n; nil arguments: n"},
		{"nil later", []graphql.FieldConfigArgument{{"n": {Type: graphql.Int}}, {"n": nil}}, "graphql: MergeArgs: arguments given by more than one group: n; nil arguments: n"},
		{"nil twice", []graphql.FieldConfigArgument{{"n": nil}, {"n": nil}}, "graphql: MergeArgs: arguments given by more than one group: n; nil arguments: n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i := 0; i < 5; i++ {
				args, err := graphql.MergeArgs(c.groups...)
				if c.want == "" {
					if err != nil || len(args) != 2 {
						t.Fatalf("%v, %v; want both arguments", args, err)
					}
					return
				}
				if err == nil || err.Error() != c.want || args != nil {
					t.Fatalf("%v, %v; want %q and no result", args, err, c.want)
				}
			}
		})
	}
}

// Arguments that ArgsOf cannot derive still reach NewSchema, which rejects
// them.
func TestMergeArgs_InvalidDerivation(t *testing.T) {
	type bad struct{ C chan int }
	args, err := graphql.MergeArgs(graphql.ArgsOf[bad](graphql.NewTypeRegistry()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": &graphql.Field{Type: graphql.String, Args: args},
		}}),
	})
	if err == nil || !strings.Contains(err.Error(), "chan int") {
		t.Errorf("err = %v, want the derivation error", err)
	}
}
