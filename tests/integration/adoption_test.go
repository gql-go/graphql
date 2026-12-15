package integration_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// Null wrappers embed a database null type, as null libraries define them.
type nwString struct{ sql.NullString }

type nwInt struct{ sql.NullInt64 }

type nwHolder struct {
	Name  nwString
	Count nwInt
	Ptr   *nwString
}

type nwArgs struct {
	Name  nwString
	Count nwInt
}

func TestNullWrappers(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	object := ofFields(t, graphql.ObjectOf[nwHolder](reg, graphql.ObjectOfConfig{}))
	input := inputFields(t, graphql.InputOf[nwHolder](reg, graphql.InputOfConfig{}))
	args := graphql.ArgsOf[nwArgs](reg)
	for name, want := range map[string]string{"name": "String", "count": "Int", "ptr": "String"} {
		if got := object[name].Type.String(); got != want {
			t.Errorf("object %s: %s, want %s", name, got, want)
		}
		if got := input[name].Type.String(); got != want {
			t.Errorf("input %s: %s, want %s", name, got, want)
		}
	}
	if args["name"].Type.String() != "String" || args["count"].Type.String() != "Int" {
		t.Errorf("args %v", args)
	}

	var got nwArgs
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{
				Type: graphql.ObjectOf[nwHolder](reg, graphql.ObjectOfConfig{}),
				Args: args,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					var err error
					got, err = graphql.ArgsAs[nwArgs](p)
					return nwHolder{Name: got.Name, Count: got.Count}, err
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x(name: "n", count: 3) { name count ptr } }`})
	if out, _ := json.Marshal(result); string(out) != `{"data":{"x":{"count":3,"name":"n","ptr":null}}}` {
		t.Errorf("got %s", out)
	}
	if !got.Name.Valid || got.Name.String != "n" || got.Count.Int64 != 3 {
		t.Errorf("decoded %+v", got)
	}
}

// nullStringScalar is a ready scalar for sql.NullString as older schemas
// write them: it returns a plain string for a literal and a sql.NullString
// for a variable.
var nullStringScalar = graphql.NewScalar(graphql.ScalarConfig{
	Name: "NullString",
	Serialize: func(value interface{}) interface{} {
		switch v := value.(type) {
		case sql.NullString:
			if !v.Valid {
				return nil
			}
			return "value:" + v.String
		case *sql.NullString:
			if !v.Valid {
				return nil
			}
			return "pointer:" + v.String
		}
		return nil
	},
	ParseValue: func(value interface{}) interface{} {
		if s, ok := value.(string); ok {
			return sql.NullString{String: s, Valid: true}
		}
		return nil
	},
	ParseLiteral: func(valueAST ast.Value) interface{} {
		if s, ok := valueAST.(*ast.StringValue); ok {
			return s.Value
		}
		return nil
	},
})

type nsHolder struct {
	Nick    sql.NullString
	NickPtr *sql.NullString
	Wrapped nwString
	Deep    sql.Null[*sql.NullString]
}

type nsArgs struct {
	Nick    sql.NullString
	Wrapped nwString
}

// A database null type configured with a ready scalar keeps that scalar,
// stays nullable, and its scalar receives the field's value as declared;
// ArgsAs decodes what the scalar parses, the null type or the type of its
// value, through Scan.
func TestNullTypeWithReadyScalar(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	for _, err := range []error{
		graphql.ConfigureType[sql.NullString](reg, graphql.ScalarOfConfig{Scalar: nullStringScalar}),
		graphql.ConfigureType[nwString](reg, graphql.ScalarOfConfig{Scalar: graphql.NewScalar(graphql.ScalarConfig{
			Name:      "WrappedString",
			Serialize: func(v interface{}) interface{} { return v.(nwString).String },
			ParseValue: func(v interface{}) interface{} {
				return nwString{sql.NullString{String: fmt.Sprint(v), Valid: true}}
			},
			ParseLiteral: func(valueAST ast.Value) interface{} { return nullStringScalar.ParseLiteral(valueAST) },
		})}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	fields := ofFields(t, graphql.ObjectOf[nsHolder](reg, graphql.ObjectOfConfig{}))
	for name, want := range map[string]string{"nick": "NullString", "nickPtr": "NullString", "wrapped": "WrappedString", "deep": "NullString"} {
		if got := fields[name].Type.String(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	// The value of a null type whose value is itself configured reaches its
	// scalar as declared, a pointer here.
	deep := &sql.NullString{String: "d", Valid: true}
	if got, err := fields["deep"].Resolve(graphql.ResolveParams{Source: nsHolder{Deep: sql.Null[*sql.NullString]{V: deep, Valid: true}}}); err != nil || got != deep {
		t.Errorf("deep: got %#v, %v", got, err)
	}

	var got nsArgs
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{
				Type: graphql.ObjectOf[nsHolder](reg, graphql.ObjectOfConfig{}),
				Args: graphql.ArgsOf[nsArgs](reg),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					var err error
					got, err = graphql.ArgsAs[nsArgs](p)
					return &nsHolder{Nick: got.Nick, NickPtr: &got.Nick, Wrapped: got.Wrapped}, err
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		query string
		vars  map[string]interface{}
	}{
		{"literal, parsed as a string", `{ x(nick: "a", wrapped: "w") { nick nickPtr wrapped } }`, nil},
		{"variable, parsed as the null type", `query($n: NullString, $w: WrappedString) { x(nick: $n, wrapped: $w) { nick nickPtr wrapped } }`,
			map[string]interface{}{"n": "a", "w": "w"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got = nsArgs{}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tt.query, VariableValues: tt.vars})
			if out, _ := json.Marshal(result); string(out) != `{"data":{"x":{"nick":"value:a","nickPtr":"pointer:a","wrapped":"w"}}}` {
				t.Errorf("got %s", out)
			}
			if got.Nick != (sql.NullString{String: "a", Valid: true}) || got.Wrapped.String != "w" || !got.Wrapped.Valid {
				t.Errorf("decoded %+v", got)
			}
		})
	}

	// Without a ready scalar, a null type is still refused.
	if err := graphql.ConfigureType[sql.NullInt64](reg, graphql.ScalarOfConfig{Name: "NullInt"}); err == nil ||
		!strings.Contains(err.Error(), "configure the type of its value instead, or give a ready Scalar") {
		t.Errorf("derived: %v", err)
	}
}

func TestReadyTypeRefusals(t *testing.T) {
	ready := graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}}})
	broken := graphql.NewObject(graphql.ObjectConfig{Name: "1bad"})
	readyInput := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{"term": {Type: graphql.String}}})
	tests := []struct {
		name string
		err  func(*graphql.TypeRegistry) error
		want string
	}{
		{"object with a name", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: ready, Name: "Other"})
		}, "a ready Object has its own name"},
		{"invalid object", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: broken})
		}, "Names must match"},
		{"input with fields", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdFilter](reg, graphql.InputOfConfig{Input: readyInput, Omit: []string{"term"}})
		}, "a ready InputObject has its own name"},
		{"invalid input", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdFilter](reg, graphql.InputOfConfig{Input: graphql.NewInputObject(graphql.InputObjectConfig{})})
		}, "Type must be named"},
		{"name taken", func(reg *graphql.TypeRegistry) error {
			graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Name: "Author"})
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: ready})
		}, "both derive a type named Author"},
		{"already derived", func(reg *graphql.TypeRegistry) error {
			graphql.ObjectOf[rdBook](reg, graphql.ObjectOfConfig{})
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: ready})
		}, "is already derived as rdAuthor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.err(graphql.NewTypeRegistry())
			if tt.want == "" {
				if err != nil {
					t.Errorf("got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
}

func ofFields(t *testing.T, object *graphql.Object) map[string]*graphql.FieldDefinition {
	t.Helper()
	if err := object.Error(); err != nil {
		t.Fatal(err)
	}
	return object.Fields()
}

func inputFields(t *testing.T, input *graphql.InputObject) graphql.InputObjectFieldMap {
	t.Helper()
	fields := input.Fields()
	if err := input.Error(); err != nil {
		t.Fatal(err)
	}
	return fields
}

type ofNode struct {
	ID int
}

type rdAuthor struct{ Name string }

type rdBook struct {
	Title  string
	Author rdAuthor
	Editor *rdAuthor
	Others []rdAuthor
}

type rdFilter struct{ Term string }
