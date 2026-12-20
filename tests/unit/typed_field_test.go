package unit_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

type typedBook struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type typedLibrary struct {
	Books map[string]*typedBook
}

type typedBookArgs struct {
	ID     string                   `graphql:"id"`
	Suffix graphql.Optional[string] `graphql:"suffix"`
}

type typedContextKey struct{}

func typedSchema(t *testing.T, fields graphql.Fields) graphql.Schema {
	t.Helper()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func typedDo(t *testing.T, schema graphql.Schema, root interface{}, query string) string {
	t.Helper()
	params := graphql.Params{
		Schema:        schema,
		RequestString: query,
		Context:       context.WithValue(context.Background(), typedContextKey{}, "ctx"),
	}
	if root != nil {
		params.RootObject = map[string]interface{}{"library": root}
	}
	out, err := json.Marshal(graphql.Do(params))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestTypedField_Resolve(t *testing.T) {
	library := &typedLibrary{Books: map[string]*typedBook{"1": {ID: "1", Title: "Dune"}}}
	var seen graphql.TypedParams[*typedLibrary, typedBookArgs]

	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.ID},
			"title": graphql.TypedField(graphql.TypedFieldConfig[*typedBook, graphql.NoArgs, string]{
				Type: graphql.String,
				Resolve: func(p graphql.TypedParams[*typedBook, graphql.NoArgs]) (string, error) {
					return strings.ToUpper(p.Source.Title), nil
				},
			}),
		},
	})
	libraryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Library",
		Fields: graphql.Fields{
			"book": graphql.TypedField(graphql.TypedFieldConfig[*typedLibrary, typedBookArgs, *typedBook]{
				Type: bookType,
				Args: graphql.FieldConfigArgument{
					"id":     &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
					"suffix": &graphql.ArgumentConfig{Type: graphql.String},
					"unused": &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: func(p graphql.TypedParams[*typedLibrary, typedBookArgs]) (*typedBook, error) {
					seen = p
					return p.Source.Books[p.Args.ID], nil
				},
			}),
		},
	})
	schema := typedSchema(t, graphql.Fields{
		"library": &graphql.Field{Type: libraryType},
	})

	got := typedDo(t, schema, library, `{ library { found: book(id: "1", suffix: null) { id title } missing: book(id: "9") { id } } }`)
	want := `{"data":{"library":{"found":{"id":"1","title":"DUNE"},"missing":null}}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	if seen.Source != library || seen.Args.ID != "9" {
		t.Errorf("typed params of the last call: %+v", seen)
	}
	if seen.Context == nil || seen.Context.Value(typedContextKey{}) != "ctx" {
		t.Errorf("context was not passed: %v", seen.Context)
	}
	if seen.Info.FieldName != "book" || seen.Params.Info.FieldName != "book" {
		t.Errorf("info: %q, params info: %q", seen.Info.FieldName, seen.Params.Info.FieldName)
	}
	if state := seen.Params.ArgumentState("id"); state != graphql.ArgumentSet {
		t.Errorf("Params.ArgumentState(id) = %v", state)
	}
}

func TestTypedField_ConfigIsCopied(t *testing.T) {
	metadata := graphql.NewMetadata(map[string]interface{}{"k": "v"})
	field := graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, string]{
		Name:              "name",
		Type:              graphql.String,
		Args:              graphql.FieldConfigArgument{"a": &graphql.ArgumentConfig{Type: graphql.Int}},
		DeprecationReason: "old",
		Description:       "described",
		Metadata:          metadata,
	})
	if field.Name != "name" || field.Type != graphql.String || len(field.Args) != 1 ||
		field.DeprecationReason != "old" || field.Description != "described" {
		t.Errorf("got %+v", field)
	}
	if value, _ := field.Metadata.Get("k"); value != "v" {
		t.Errorf("metadata: %v", value)
	}
	if field.Resolve != nil {
		t.Error("a nil Resolve must leave the field to the default resolver")
	}

	schema := typedSchema(t, graphql.Fields{"name": field})
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ name }`,
		RootObject:    map[string]interface{}{"name": "from the default resolver"},
	})
	out, _ := json.Marshal(result)
	if string(out) != `{"data":{"name":"from the default resolver"}}` {
		t.Errorf("got %s", out)
	}
}

func TestTypedField_Errors(t *testing.T) {
	failure := errors.New("boom")
	raw := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Raw",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	schema := typedSchema(t, graphql.Fields{
		"fails": graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, string]{
			Type: graphql.String,
			Resolve: func(graphql.TypedParams[any, graphql.NoArgs]) (string, error) {
				return "dropped", failure
			},
		}),
		"wrongSource": graphql.TypedField(graphql.TypedFieldConfig[*typedBook, graphql.NoArgs, string]{
			Type: graphql.String,
			Resolve: func(p graphql.TypedParams[*typedBook, graphql.NoArgs]) (string, error) {
				return p.Source.Title, nil
			},
		}),
		"wrongArgs": graphql.TypedField(graphql.TypedFieldConfig[any, struct {
			Raw int `graphql:"raw"`
		}, bool]{
			Type: graphql.Boolean,
			Args: graphql.FieldConfigArgument{"raw": &graphql.ArgumentConfig{Type: raw}},
			Resolve: func(graphql.TypedParams[any, struct {
				Raw int `graphql:"raw"`
			}]) (bool, error) {
				return true, nil
			},
		}),
	})

	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query ($v: Raw) { fails wrongSource wrongArgs(raw: $v) }`,
		VariableValues: map[string]interface{}{"v": "text"},
	})
	out, _ := json.Marshal(result.Data)
	if string(out) != `{"fails":null,"wrongArgs":null,"wrongSource":null}` {
		t.Errorf("data: %s", out)
	}
	want := map[string]string{
		"fails":       "boom",
		"wrongSource": "graphql: source is map[string]interface {}, want *unit_test.typedBook",
		"wrongArgs":   `graphql: cannot decode argument "raw": string does not fit int`,
	}
	if len(result.Errors) != len(want) {
		t.Fatalf("errors: %v", result.Errors)
	}
	for _, err := range result.Errors {
		field, _ := err.Path[0].(string)
		if err.Message != want[field] {
			t.Errorf("%s: got %q, want %q", field, err.Message, want[field])
		}
	}
}

func TestTypedField_NilSource(t *testing.T) {
	anySource := graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, bool]{
		Type: graphql.Boolean,
		Resolve: func(p graphql.TypedParams[any, graphql.NoArgs]) (bool, error) {
			return p.Source == nil, nil
		},
	})
	if got, err := anySource.Resolve(graphql.ResolveParams{}); err != nil || got != true {
		t.Errorf("a nil source for an interface type: got %v, %v", got, err)
	}
	if got, err := anySource.Resolve(graphql.ResolveParams{Source: 1}); err != nil || got != false {
		t.Errorf("a source for an interface type: got %v, %v", got, err)
	}

	pointerSource := graphql.TypedField(graphql.TypedFieldConfig[*typedBook, graphql.NoArgs, bool]{
		Type: graphql.Boolean,
		Resolve: func(graphql.TypedParams[*typedBook, graphql.NoArgs]) (bool, error) {
			return true, nil
		},
	})
	if got, err := pointerSource.Resolve(graphql.ResolveParams{}); err == nil || got != nil {
		t.Errorf("a nil source for a pointer type: got %v, %v; want an error", got, err)
	}
}

func TestTypedField_ConcurrentResolver(t *testing.T) {
	schema := typedSchema(t, graphql.Fields{
		"later": graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, func() (interface{}, error)]{
			Type: graphql.String,
			Resolve: func(graphql.TypedParams[any, graphql.NoArgs]) (func() (interface{}, error), error) {
				return func() (interface{}, error) { return "done", nil }, nil
			},
		}),
	})
	if got := typedDo(t, schema, nil, `{ later }`); got != `{"data":{"later":"done"}}` {
		t.Errorf("got %s", got)
	}
}

type typedColor string

type typedSize int

type typedInput struct {
	Title    string                         `graphql:"title"`
	Children []typedInput                   `graphql:"children"`
	Parent   *typedInput                    `graphql:"parent"`
	Color    graphql.Optional[typedColor]   `graphql:"color"`
	When     *time.Time                     `graphql:"when"`
	Any      interface{}                    `graphql:"raw"`
	Raw      map[string]map[string][]string `graphql:"raw2"`
}

type typedEmbedded struct {
	Limit int64 `json:"limit"`
}

type typedGoodArgs struct {
	typedEmbedded
	ID      string                 `graphql:"id"`
	Ratio   float32                `graphql:"ratio"`
	Count   float64                `graphql:"count"`
	Flag    *bool                  `graphql:"flag"`
	Tags    []string               `graphql:"tags"`
	Matrix  [][]int                `graphql:"matrix"`
	Color   typedColor             `graphql:"color"`
	Plain   string                 `graphql:"color2"`
	Size    typedSize              `graphql:"size"`
	Wide    uint8                  `graphql:"size2"`
	Input   typedInput             `graphql:"input"`
	Inputs  []*typedInput          `graphql:"inputs"`
	AsMap   map[string]interface{} `graphql:"inputMap"`
	Untyped interface{}            `graphql:"inputAny"`
	Byname  bool
	// A time.Time implements fmt.Stringer, and a custom scalar is not checked.
	When   interface{ String() string } `graphql:"when"`
	Custom interface{ String() string } `graphql:"custom"`
}

func typedArgTypes() (color, size *graphql.Enum, input *graphql.InputObject, raw *graphql.Scalar) {
	color = graphql.NewEnum(graphql.EnumConfig{
		Name: "Color",
		Values: graphql.EnumValueConfigMap{
			"RED":  &graphql.EnumValueConfig{Value: typedColor("red")},
			"NONE": &graphql.EnumValueConfig{},
		},
	})
	size = graphql.NewEnum(graphql.EnumConfig{
		Name:   "Size",
		Values: graphql.EnumValueConfigMap{"SMALL": &graphql.EnumValueConfig{Value: typedSize(1)}},
	})
	raw = graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Raw",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	input = graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Input",
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{
				"title":    &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String)},
				"children": &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.NewNonNull(input))},
				"parent":   &graphql.InputObjectFieldConfig{Type: input},
				"color":    &graphql.InputObjectFieldConfig{Type: color},
				"when":     &graphql.InputObjectFieldConfig{Type: graphql.DateTime},
				"raw":      &graphql.InputObjectFieldConfig{Type: raw},
				"raw2":     &graphql.InputObjectFieldConfig{Type: raw},
				"count":    &graphql.InputObjectFieldConfig{Type: graphql.Int},
			}
		}),
	})
	return color, size, input, raw
}

func typedArgs() graphql.FieldConfigArgument {
	color, size, input, raw := typedArgTypes()
	return graphql.FieldConfigArgument{
		"id":       &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
		"limit":    &graphql.ArgumentConfig{Type: graphql.Int},
		"ratio":    &graphql.ArgumentConfig{Type: graphql.Float},
		"count":    &graphql.ArgumentConfig{Type: graphql.Int},
		"flag":     &graphql.ArgumentConfig{Type: graphql.Boolean},
		"tags":     &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
		"matrix":   &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewList(graphql.Int))},
		"color":    &graphql.ArgumentConfig{Type: color},
		"color2":   &graphql.ArgumentConfig{Type: color},
		"size":     &graphql.ArgumentConfig{Type: size},
		"size2":    &graphql.ArgumentConfig{Type: size},
		"input":    &graphql.ArgumentConfig{Type: input},
		"inputs":   &graphql.ArgumentConfig{Type: graphql.NewList(input)},
		"inputMap": &graphql.ArgumentConfig{Type: input},
		"inputAny": &graphql.ArgumentConfig{Type: input},
		"byName":   &graphql.ArgumentConfig{Type: graphql.Boolean},
		"when":     &graphql.ArgumentConfig{Type: graphql.DateTime},
		"extra":    &graphql.ArgumentConfig{Type: graphql.String},
		"custom":   &graphql.ArgumentConfig{Type: raw},
	}
}

func typedCheck[A any](args graphql.FieldConfigArgument) error {
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": graphql.TypedField(graphql.TypedFieldConfig[any, A, bool]{Type: graphql.Boolean, Args: args}),
			},
		}),
	})
	return err
}

func TestTypedField_CheckAccepts(t *testing.T) {
	if err := typedCheck[typedGoodArgs](typedArgs()); err != nil {
		t.Error(err)
	}
	if err := typedCheck[graphql.NoArgs](nil); err != nil {
		t.Error(err)
	}
	if err := typedCheck[graphql.NoArgs](typedArgs()); err != nil {
		t.Errorf("arguments without a field: %v", err)
	}
}

type typedLoop *typedLoop

func TestTypedField_CheckRejects(t *testing.T) {
	type dup struct {
		A string `graphql:"id"`
		B string `json:"id"`
	}
	type badNested struct {
		Input struct {
			Title string `graphql:"titel"`
		} `graphql:"input"`
	}
	type badNestedType struct {
		Inputs []struct {
			Children []struct {
				Count string `graphql:"count"`
			} `graphql:"children"`
		} `graphql:"inputs"`
	}
	tests := []struct {
		name  string
		check func() error
		want  string
	}{
		{"not a struct", func() error { return typedCheck[int](typedArgs()) },
			"Query.f: the arguments type of a typed field must be a struct, got int"},
		{"tag without an argument", func() error {
			return typedCheck[struct {
				ID string `graphql:"idd"`
			}](typedArgs())
		}, `Query.f: field ID of struct { ID string "graphql:\"idd\"" } has no argument "idd"`},
		{"name without an argument", func() error { return typedCheck[struct{ Missing string }](typedArgs()) },
			`Query.f: field Missing of struct { Missing string } has no argument "Missing"`},
		{"ambiguous name", func() error {
			return typedCheck[struct{ Id string }](graphql.FieldConfigArgument{
				"id": &graphql.ArgumentConfig{Type: graphql.ID},
				"ID": &graphql.ArgumentConfig{Type: graphql.ID},
			})
		}, `Query.f: field Id of struct { Id string } matches more than one argument; name it in a gql tag`},
		{"duplicate fields", func() error { return typedCheck[dup](typedArgs()) },
			`Query.f: graphql: unit_test.dup has more than one field for argument "id"`},
		{"int for ID", func() error {
			return typedCheck[struct {
				ID int `graphql:"id"`
			}](typedArgs())
		}, `has type int, which cannot hold argument "id" of type ID!`},
		{"string for Int", func() error {
			return typedCheck[struct {
				Limit string `graphql:"limit"`
			}](typedArgs())
		}, `has type string, which cannot hold argument "limit" of type Int`},
		{"int for Float", func() error {
			return typedCheck[struct {
				Ratio int `graphql:"ratio"`
			}](typedArgs())
		}, `has type int, which cannot hold argument "ratio" of type Float`},
		{"string for Boolean", func() error {
			return typedCheck[struct {
				Flag graphql.Optional[*string] `graphql:"flag"`
			}](typedArgs())
		}, `which cannot hold argument "flag" of type Boolean`},
		{"bool for String", func() error {
			return typedCheck[struct {
				Extra bool `graphql:"extra"`
			}](typedArgs())
		}, `has type bool, which cannot hold argument "extra" of type String`},
		{"string for a list", func() error {
			return typedCheck[struct {
				Tags string `graphql:"tags"`
			}](typedArgs())
		}, `has type string, which cannot hold argument "tags" of type [String!]`},
		{"list of the wrong item", func() error {
			return typedCheck[struct {
				Matrix [][]string `graphql:"matrix"`
			}](typedArgs())
		}, `has type [][]string, which cannot hold argument "matrix" of type [[Int]]`},
		{"slice for a scalar", func() error {
			return typedCheck[struct {
				ID []string `graphql:"id"`
			}](typedArgs())
		}, `has type []string, which cannot hold argument "id" of type ID!`},
		{"struct for a scalar", func() error {
			return typedCheck[struct {
				ID typedBook `graphql:"id"`
			}](typedArgs())
		}, `has type unit_test.typedBook, which cannot hold argument "id" of type ID!`},
		{"string for an input object", func() error {
			return typedCheck[struct {
				Input string `graphql:"input"`
			}](typedArgs())
		}, `has type string, which cannot hold argument "input" of type Input`},
		{"wrong map for an input object", func() error {
			return typedCheck[struct {
				Input map[string]string `graphql:"input"`
			}](typedArgs())
		}, `has type map[string]string, which cannot hold argument "input" of type Input`},
		{"int for a string enum", func() error {
			return typedCheck[struct {
				Color int `graphql:"color"`
			}](typedArgs())
		}, `has type int, which cannot hold argument "color" of type Color`},
		{"string for an int enum", func() error {
			return typedCheck[struct {
				Size string `graphql:"size"`
			}](typedArgs())
		}, `has type string, which cannot hold argument "size" of type Size`},
		{"string for DateTime", func() error {
			return typedCheck[struct {
				When string `graphql:"when"`
			}](typedArgs())
		}, `has type string, which cannot hold argument "when" of type DateTime`},
		{"interface with methods for ID", func() error {
			return typedCheck[struct {
				ID interface{ String() string } `graphql:"id"`
			}](typedArgs())
		}, `has type interface { String() string }, which cannot hold argument "id" of type ID!`},
		{"interface with methods for a list", func() error {
			return typedCheck[struct {
				Tags interface{ Len() int } `graphql:"tags"`
			}](typedArgs())
		}, `which cannot hold argument "tags" of type [String!]`},
		{"interface with methods for an input object", func() error {
			return typedCheck[struct {
				Input interface{ Len() int } `graphql:"input"`
			}](typedArgs())
		}, `which cannot hold argument "input" of type Input`},
		{"type that wraps itself", func() error {
			return typedCheck[struct {
				ID typedLoop `graphql:"id"`
			}](typedArgs())
		}, `has type unit_test.typedLoop, which cannot hold argument "id" of type ID!`},
		{"nested field without an input field", func() error { return typedCheck[badNested](typedArgs()) },
			`has no field "titel" in Input`},
		{"nested type", func() error { return typedCheck[badNestedType](typedArgs()) },
			`has type string, which cannot hold field "count" of type Int`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.check()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
			if err != nil && !strings.HasPrefix(err.Error(), "Query.f: ") {
				t.Errorf("the error does not name the field: %v", err)
			}
		})
	}
}

func TestTypedField_CheckOnInterfaceAndAddedField(t *testing.T) {
	bad := func() *graphql.Field {
		return graphql.TypedField(graphql.TypedFieldConfig[any, struct {
			ID int `graphql:"id"`
		}, string]{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{"id": &graphql.ArgumentConfig{Type: graphql.ID}},
		})
	}

	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"name": bad()},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"node": &graphql.Field{Type: node}},
		}),
	})
	if err == nil || !strings.HasPrefix(err.Error(), "Node.name: ") {
		t.Errorf("interface: got %v", err)
	}

	query := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}},
	})
	query.AddFieldConfig("added", bad())
	_, err = graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err == nil || !strings.HasPrefix(err.Error(), "Query.added: ") {
		t.Errorf("AddFieldConfig: got %v", err)
	}
}

// A typed field accepts a type with Scan or UnmarshalText for a scalar
// argument when the schema is built, and decodes it at run time.
func TestTypedField_Methods(t *testing.T) {
	type args struct {
		Name sql.NullString `graphql:"name"`
		Code *textCode      `graphql:"code"`
	}
	var seen args
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": graphql.TypedField(graphql.TypedFieldConfig[any, args, bool]{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{
						"name": &graphql.ArgumentConfig{Type: graphql.String},
						"code": &graphql.ArgumentConfig{Type: graphql.ID},
					},
					Resolve: func(p graphql.TypedParams[any, args]) (bool, error) {
						seen = p.Args
						return true, nil
					},
				}),
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f(name: "Dune", code: "AB-1") }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if seen.Name != (sql.NullString{String: "Dune", Valid: true}) || seen.Code == nil || *seen.Code != (textCode{"AB", "1"}) {
		t.Errorf("got %+v", seen)
	}

	// A type with UnmarshalText only takes strings: it is rejected for Int,
	// Boolean and an enum with int values, and accepted for ID, a custom
	// scalar and an enum with string values.
	level := graphql.NewEnum(graphql.EnumConfig{Name: "Level", Values: graphql.EnumValueConfigMap{"HIGH": &graphql.EnumValueConfig{Value: 2}}})
	kind := graphql.NewEnum(graphql.EnumConfig{Name: "Kind", Values: graphql.EnumValueConfigMap{"A": &graphql.EnumValueConfig{}}})
	raw := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Raw",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	for _, tc := range []struct {
		typ graphql.Input
		ok  bool
	}{
		{graphql.Int, false}, {graphql.Boolean, false}, {level, false}, {graphql.NewList(graphql.String), false},
		{graphql.ID, true}, {raw, true}, {kind, true}, {graphql.NewNonNull(graphql.String), true},
	} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{
				Name: "Query",
				Fields: graphql.Fields{
					"f": graphql.TypedField(graphql.TypedFieldConfig[any, struct {
						Code textCode `graphql:"code"`
					}, bool]{
						Type: graphql.Boolean,
						Args: graphql.FieldConfigArgument{"code": &graphql.ArgumentConfig{Type: tc.typ}},
					}),
				},
			}),
		})
		if (err == nil) != tc.ok {
			t.Errorf("textCode for %v: got %v, want accepted %v", tc.typ, err, tc.ok)
		}
	}

	// For an input object, the struct is still checked field by field.
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Input",
		Fields: graphql.InputObjectConfigFieldMap{"title": &graphql.InputObjectFieldConfig{Type: graphql.String}},
	})
	_, err = graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": graphql.TypedField(graphql.TypedFieldConfig[any, struct {
					Input sql.NullString `graphql:"input"`
				}, bool]{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{"input": &graphql.ArgumentConfig{Type: input}},
				}),
			},
		}),
	})
	if err == nil || !strings.Contains(err.Error(), "has no field") {
		t.Errorf("a Scanner for an input object: got %v", err)
	}
}

func TestTypedField_Concurrency(t *testing.T) {
	for _, setting := range []graphql.FieldConcurrency{graphql.FieldConcurrencyDefault, graphql.FieldConcurrencyOn, graphql.FieldConcurrencyOff} {
		field := graphql.TypedField(graphql.TypedFieldConfig[any, graphql.NoArgs, string]{
			Name: "name", Type: graphql.String, Concurrency: setting,
		})
		if field.Concurrency != setting {
			t.Errorf("Concurrency = %v, want %v", field.Concurrency, setting)
		}
	}
}
