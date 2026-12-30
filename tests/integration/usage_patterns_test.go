package integration_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
	"github.com/gql-go/graphql/language/source"
	"github.com/gql-go/graphql/language/visitor"
)

// usageMarshal returns the JSON of a result, failing the test on an error.
func usageMarshal(t *testing.T, result *graphql.Result) string {
	t.Helper()
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// usageQuery runs a query whose result must have no errors and returns its
// JSON.
func usageQuery(t *testing.T, schema graphql.Schema, query string) string {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	if result.HasErrors() {
		t.Fatalf("%s: errors %v", query, result.Errors)
	}
	return usageMarshal(t, result)
}

// TestUsagePattern_PrivateNameAndDescription pins Object.PrivateName and
// Object.PrivateDescription as exported fields that callers read and set.
func TestUsagePattern_PrivateNameAndDescription(t *testing.T) {
	account := graphql.NewObject(graphql.ObjectConfig{
		Name:        "Account",
		Description: "An account.",
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.String},
		},
	})
	if account.PrivateName != "Account" || account.PrivateDescription != "An account." {
		t.Fatalf("PrivateName %q, PrivateDescription %q", account.PrivateName, account.PrivateDescription)
	}

	account.PrivateName = "Customer"
	account.PrivateDescription = "A customer."
	if account.Name() != "Customer" || account.Description() != "A customer." {
		t.Errorf("Name() %q, Description() %q", account.Name(), account.Description())
	}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"account": &graphql.Field{
					Type: account,
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return map[string]interface{}{"id": "1"}, nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := usageQuery(t, schema, `{ account { __typename id } __type(name: "Customer") { name description } }`)
	want := `{"data":{"__type":{"description":"A customer.","name":"Customer"},"account":{"__typename":"Customer","id":"1"}}}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if schema.Type("Account") != nil {
		t.Errorf("the schema has a type under the old name")
	}
}

// usageInitUser is created at package level, and init adds a field to it, as
// applications that spread a type's fields across files do.
var usageInitUser = graphql.NewObject(graphql.ObjectConfig{
	Name: "InitUser",
	Fields: graphql.Fields{
		"id": &graphql.Field{Type: graphql.String},
	},
})

func init() {
	usageInitUser.AddFieldConfig("email", &graphql.Field{
		Type: graphql.String,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Source.(map[string]interface{})["id"].(string) + "@example.com", nil
		},
	})
}

// TestUsagePattern_AddFieldConfigFromInit pins Object.AddFieldConfig called
// from init() on an object whose Fields is a graphql.Fields map.
func TestUsagePattern_AddFieldConfigFromInit(t *testing.T) {
	if _, ok := usageInitUser.Fields()["email"]; !ok {
		t.Fatalf("fields %v, want email", usageInitUser.Fields())
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"user": &graphql.Field{
					Type: usageInitUser,
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return map[string]interface{}{"id": "ada"}, nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := usageQuery(t, schema, `{ user { id email } }`)
	if want := `{"data":{"user":{"email":"ada@example.com","id":"ada"}}}`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// TestUsagePattern_AppendTypeAfterNewSchema pins Schema.AppendType called
// after NewSchema.
func TestUsagePattern_AppendTypeAfterNewSchema(t *testing.T) {
	type user struct{ ID string }
	type plugin struct{ ID, Version string }

	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Node",
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.String},
		},
	})
	userType := graphql.NewObject(graphql.ObjectConfig{
		Name:       "User",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.String},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool { _, ok := p.Value.(user); return ok },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"nodes": &graphql.Field{
					Type: graphql.NewList(node),
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return []interface{}{user{ID: "u1"}, plugin{ID: "p1", Version: "2.0"}}, nil
					},
				},
			},
		}),
		Types: []graphql.Type{userType},
	})
	if err != nil {
		t.Fatal(err)
	}

	pluginType := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Plugin",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.Fields{
			"id":      &graphql.Field{Type: graphql.String},
			"version": &graphql.Field{Type: graphql.String},
		},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool { _, ok := p.Value.(plugin); return ok },
	})
	if err := schema.AppendType(pluginType); err != nil {
		t.Fatal(err)
	}

	if schema.Type("Plugin") != pluginType {
		t.Errorf("Type(Plugin) = %v", schema.Type("Plugin"))
	}
	if !schema.IsPossibleType(node, pluginType) {
		t.Errorf("Plugin is not a possible type of Node")
	}
	got := usageQuery(t, schema, `{
		nodes { __typename id ... on Plugin { version } }
		__type(name: "Node") { possibleTypes { name } }
	}`)
	want := `{"data":{"__type":{"possibleTypes":[{"name":"User"},{"name":"Plugin"}]},` +
		`"nodes":[{"__typename":"User","id":"u1"},{"__typename":"Plugin","id":"p1","version":"2.0"}]}}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// TestUsagePattern_DefaultRootSource pins the default root Source,
// map[string]interface{}{}, when no RootObject is given, by which resolvers
// detect the root.
func TestUsagePattern_DefaultRootSource(t *testing.T) {
	type child struct{ Name string }

	var rootSources []interface{}
	where := &graphql.Field{
		Type: graphql.String,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			if root, ok := p.Source.(map[string]interface{}); ok {
				rootSources = append(rootSources, root)
				return "root", nil
			}
			return "child", nil
		},
	}
	childType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Child",
		Fields: graphql.Fields{
			"where": where,
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"where": where,
				"child": &graphql.Field{
					Type: childType,
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return child{Name: "c"}, nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := usageQuery(t, schema, `{ where child { where } }`)
	if want := `{"data":{"child":{"where":"child"},"where":"root"}}`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if len(rootSources) != 1 {
		t.Fatalf("root sources %v, want one", rootSources)
	}
	if root := rootSources[0].(map[string]interface{}); len(root) != 0 {
		t.Errorf("root source %v, want an empty map", root)
	}

	// Execute with no Root gives the same default.
	doc, err := parser.Parse(parser.ParseParams{Source: `{ where }`})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	if got, want := usageMarshal(t, result), `{"data":{"where":"root"}}`; got != want {
		t.Errorf("Execute: got %s, want %s", got, want)
	}
}

// usageNullString has the shape of the null.String of gopkg.in/guregu/null:
// it embeds sql.NullString, with Valid and the value.
type usageNullString struct{ sql.NullString }

// usageNullStringScalar serializes a usageNullString as its value, or null
// when it is not valid, as applications define scalars for null wrappers.
var usageNullStringScalar = graphql.NewScalar(graphql.ScalarConfig{
	Name: "NullString",
	Serialize: func(value interface{}) interface{} {
		switch v := value.(type) {
		case usageNullString:
			if !v.Valid {
				return nil
			}
			return v.String
		case string:
			return v
		}
		return nil
	},
	ParseValue:   func(v interface{}) interface{} { return v },
	ParseLiteral: func(ast.Value) interface{} { return nil },
})

// usageJSONTagFields is how many fields TestUsagePattern_DefaultResolveFnJSONTags
// gives its struct.
const usageJSONTagFields = 1000

// TestUsagePattern_DefaultResolveFnJSONTags pins DefaultResolveFn resolving
// struct fields by their json tag, including null.*-style wrapper types,
// across many fields.
func TestUsagePattern_DefaultResolveFnJSONTags(t *testing.T) {
	stringType := reflect.TypeOf("")
	nullType := reflect.TypeOf(usageNullString{})
	structFields := make([]reflect.StructField, 0, usageJSONTagFields)
	fields := graphql.Fields{}
	for i := 0; i < usageJSONTagFields; i++ {
		// Go names that differ from the json names, so that only the tag
		// matches.
		field := reflect.StructField{Name: fmt.Sprintf("Go%d", i), Tag: reflect.StructTag(fmt.Sprintf(`json:"field_%d,omitempty"`, i))}
		fieldType := graphql.Output(graphql.String)
		if i%2 == 0 {
			field.Type = stringType
		} else {
			field.Type = nullType
			fieldType = usageNullStringScalar
		}
		structFields = append(structFields, field)
		fields[fmt.Sprintf("field_%d", i)] = &graphql.Field{Type: fieldType}
	}
	recordType := reflect.StructOf(structFields)
	record := reflect.New(recordType).Elem()
	want := map[string]interface{}{}
	for i := 0; i < usageJSONTagFields; i++ {
		name := fmt.Sprintf("field_%d", i)
		switch {
		case i%2 == 0:
			record.Field(i).SetString(fmt.Sprintf("v%d", i))
			want[name] = fmt.Sprintf("v%d", i)
		case i%4 == 1:
			record.Field(i).Set(reflect.ValueOf(usageNullString{sql.NullString{String: fmt.Sprintf("n%d", i), Valid: true}}))
			want[name] = fmt.Sprintf("n%d", i)
		default:
			// An invalid wrapper is null, whatever value it holds.
			record.Field(i).Set(reflect.ValueOf(usageNullString{sql.NullString{String: "stale"}}))
			want[name] = nil
		}
	}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"record": &graphql.Field{
					Type: graphql.NewObject(graphql.ObjectConfig{Name: "Record", Fields: fields}),
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return record.Addr().Interface(), nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	var query strings.Builder
	query.WriteString("{ record {")
	for i := 0; i < usageJSONTagFields; i++ {
		fmt.Fprintf(&query, " field_%d", i)
	}
	query.WriteString(" } }")
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query.String()})
	if result.HasErrors() {
		t.Fatalf("errors %v", result.Errors)
	}
	got := result.Data.(map[string]interface{})["record"]
	if !reflect.DeepEqual(got, want) {
		gotMap, _ := got.(map[string]interface{})
		for name, value := range want {
			if g := gotMap[name]; g != value {
				t.Errorf("%s = %#v, want %#v", name, g, value)
			}
		}
		t.Fatalf("got %d fields, want %d", len(gotMap), len(want))
	}
}

// usageContextKey is the type of the context key of
// TestUsagePattern_ResolveParamsAsPlainStructs.
type usageContextKey struct{}

// TestUsagePattern_ResolveParamsAsPlainStructs pins ResolveParams and
// ResolveInfo as plain structs that callers build and modify outside
// execution.
func TestUsagePattern_ResolveParamsAsPlainStructs(t *testing.T) {
	type person struct {
		FullName string `json:"name"`
	}

	// describe reads every field that callers set.
	describe := func(p graphql.ResolveParams) (interface{}, error) {
		var fragments []string
		for name := range p.Info.Fragments {
			fragments = append(fragments, name)
		}
		operation := ""
		if op, ok := p.Info.Operation.(*ast.OperationDefinition); ok && op.Name != nil {
			operation = op.Name.Value
		}
		return fmt.Sprintf("args=%v source=%v context=%v field=%s asts=%d fragments=%v return=%v query=%s variables=%v operation=%s",
			p.Args["n"], p.Source, p.Context.Value(usageContextKey{}), p.Info.FieldName, len(p.Info.FieldASTs),
			fragments, p.Info.ReturnType, p.Info.Schema.QueryType().Name(), p.Info.VariableValues, operation), nil
	}
	personType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
			// alias resolves as name does, by a ResolveParams the resolver
			// copies and changes.
			"alias": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					params := p
					params.Info.FieldName = "name"
					return graphql.DefaultResolveFn(params)
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"person": &graphql.Field{
					Type:    personType,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return person{FullName: "Ada"}, nil },
				},
				"describe": &graphql.Field{
					Type:    graphql.String,
					Args:    graphql.FieldConfigArgument{"n": {Type: graphql.Int}},
					Resolve: describe,
				},
				// delegate calls describe with arguments and a source of its
				// own.
				"delegate": &graphql.Field{
					Type: graphql.String,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						p.Args = map[string]interface{}{"n": 7}
						p.Source = "delegated"
						p.Info.FieldName = "describe"
						return describe(p)
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.WithValue(context.Background(), usageContextKey{}, "ctx")
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `query Q { person { name alias } delegate }`,
		Context:       ctx,
	})
	got := usageMarshal(t, result)
	want := `{"data":{"delegate":"args=7 source=delegated context=ctx field=describe asts=1 fragments=[] return=String query=Query variables=map[] operation=Q",` +
		`"person":{"alias":"Ada","name":"Ada"}}}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}

	// Outside execution, from a parsed document.
	doc, err := parser.Parse(parser.ParseParams{Source: `query Outside($v: Int) { describe(n: $v) ...F } fragment F on Query { describe }`})
	if err != nil {
		t.Fatal(err)
	}
	op := doc.Definitions[0].(*ast.OperationDefinition)
	field := schema.QueryType().Fields()["describe"]
	params := graphql.ResolveParams{
		Source:  "outside",
		Args:    map[string]interface{}{"n": 3},
		Context: ctx,
		Info: graphql.ResolveInfo{
			FieldName:      "describe",
			FieldASTs:      []*ast.Field{op.SelectionSet.Selections[0].(*ast.Field)},
			Fragments:      map[string]ast.Definition{"F": doc.Definitions[1].(*ast.FragmentDefinition)},
			ReturnType:     field.Type,
			Schema:         schema,
			VariableValues: map[string]interface{}{"v": 3},
			Operation:      op,
		},
	}
	out, err := field.Resolve(params)
	if err != nil {
		t.Fatal(err)
	}
	wantOut := "args=3 source=outside context=ctx field=describe asts=1 fragments=[F] return=String query=Query variables=map[v:3] operation=Outside"
	if out != wantOut {
		t.Errorf("got %v\nwant %v", out, wantOut)
	}

	// DefaultResolveFn with only the source and the field name.
	name, err := graphql.DefaultResolveFn(graphql.ResolveParams{
		Source: person{FullName: "Grace"},
		Info:   graphql.ResolveInfo{FieldName: "name"},
	})
	if err != nil || name != "Grace" {
		t.Errorf("DefaultResolveFn = %v, %v, want Grace", name, err)
	}
}

// TestUsagePattern_RecoveredPanics pins panics in resolvers and in scalar
// Serialize and ParseLiteral being recovered and turned into field errors.
func TestUsagePattern_RecoveredPanics(t *testing.T) {
	badOut := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "BadOut",
		Serialize:    func(interface{}) interface{} { panic("serialize boom") },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	badIn := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "BadIn",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { panic("parse literal boom") },
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"resolver": &graphql.Field{
					Type:    graphql.String,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { panic("resolver boom") },
				},
				"serialize": &graphql.Field{
					Type:    badOut,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return "x", nil },
				},
				"parseLiteral": &graphql.Field{
					Type:    graphql.String,
					Args:    graphql.FieldConfigArgument{"in": {Type: badIn}},
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return "resolved", nil },
				},
				"ok": &graphql.Field{
					Type:    graphql.String,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return "ok", nil },
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		query, field, message string
		execute               bool
	}{
		{`{ resolver ok }`, "resolver", "resolver boom", false},
		{`{ serialize ok }`, "serialize", "serialize boom", false},
		// Do reports a literal its scalar cannot parse in validation, so the
		// field error comes from executing a parsed document.
		{`{ parseLiteral(in: "x") ok }`, "parseLiteral", "parse literal boom", true},
	} {
		var result *graphql.Result
		if tc.execute {
			doc, err := parser.Parse(parser.ParseParams{Source: tc.query})
			if err != nil {
				t.Fatal(err)
			}
			result = graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
		} else {
			result = graphql.Do(graphql.Params{Schema: schema, RequestString: tc.query})
		}
		wantData := map[string]interface{}{tc.field: nil, "ok": "ok"}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Errorf("%s: data %v, want %v", tc.query, result.Data, wantData)
		}
		if len(result.Errors) != 1 {
			t.Fatalf("%s: errors %v, want one", tc.query, result.Errors)
		}
		e := result.Errors[0]
		if e.Message != tc.message || !reflect.DeepEqual(e.Path, []interface{}{tc.field}) || len(e.Locations) != 1 {
			t.Errorf("%s: error %q at %v %v, want %q at [%s]", tc.query, e.Message, e.Path, e.Locations, tc.message, tc.field)
		}
	}

	// Through Do, the ParseLiteral panic is a validation error, not a crash.
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ parseLiteral(in: "x") }`})
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "parse literal boom") {
		t.Errorf("Do: errors %v, want the ParseLiteral panic", result.Errors)
	}
}

// TestUsagePattern_LegacyPackages pins the language packages, ValidateDocument
// with SpecifiedRules and ValidationContext, Execute with a parsed AST, and
// the gqlerrors API.
func TestUsagePattern_LegacyPackages(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"hello": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{"name": {Type: graphql.String}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return "hello " + p.Args["name"].(string), nil
					},
				},
				"fail": &graphql.Field{
					Type:    graphql.String,
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errors.New("secret detail") },
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("language", func(t *testing.T) {
		src := source.NewSource(&source.Source{Body: []byte(`query Q { hello(name: "a") }`), Name: "Q.graphql"})
		doc, err := parser.Parse(parser.ParseParams{Source: src})
		if err != nil {
			t.Fatal(err)
		}
		if doc.Kind != kinds.Document || doc.Loc.Source != src {
			t.Errorf("kind %s, source %v", doc.Kind, doc.Loc.Source)
		}
		var visited []string
		edited := visitor.Visit(doc, &visitor.VisitorOptions{
			KindFuncMap: map[string]visitor.NamedVisitFuncs{
				kinds.Field: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					visited = append(visited, p.Node.(*ast.Field).Name.Value)
					return visitor.ActionNoChange, nil
				}},
				kinds.Argument: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					argument := *p.Node.(*ast.Argument)
					argument.Value = ast.NewStringValue(&ast.StringValue{Value: "b"})
					return visitor.ActionUpdate, &argument
				}},
			},
		}, nil)
		if !reflect.DeepEqual(visited, []string{"hello"}) {
			t.Errorf("visited %v", visited)
		}
		printed := printer.Print(edited.(ast.Node))
		if want := "query Q {\n  hello(name: \"b\")\n}\n"; printed != want {
			t.Errorf("printed %q, want %q", printed, want)
		}
	})

	t.Run("ValidateDocument", func(t *testing.T) {
		// noQueryFragments rejects a spread of a fragment on Query, looked up
		// through ValidationContext.Fragment.
		noQueryFragments := func(ctx *graphql.ValidationContext) *graphql.ValidationRuleInstance {
			return &graphql.ValidationRuleInstance{
				VisitorOpts: &visitor.VisitorOptions{
					KindFuncMap: map[string]visitor.NamedVisitFuncs{
						kinds.FragmentSpread: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
							spread := p.Node.(*ast.FragmentSpread)
							fragment := ctx.Fragment(spread.Name.Value)
							if fragment != nil && fragment.TypeCondition.Name.Value == "Query" {
								ctx.ReportError(gqlerrors.NewError("No fragments on Query: "+spread.Name.Value, []ast.Node{spread}, "", nil, nil, nil))
							}
							return visitor.ActionNoChange, nil
						}},
					},
				},
			}
		}
		rules := append(append([]graphql.ValidationRuleFn{}, graphql.SpecifiedRules...), noQueryFragments)

		valid, err := parser.Parse(parser.ParseParams{Source: `{ hello(name: "a") }`})
		if err != nil {
			t.Fatal(err)
		}
		if result := graphql.ValidateDocument(&schema, valid, rules); !result.IsValid || len(result.Errors) != 0 {
			t.Errorf("valid document: %v", result.Errors)
		}

		invalid, err := parser.Parse(parser.ParseParams{Source: "{ ...F unknown }\nfragment F on Query { hello }"})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.ValidateDocument(&schema, invalid, rules)
		var messages []string
		for _, e := range result.Errors {
			messages = append(messages, fmt.Sprintf("%s %v", e.Message, e.Locations))
		}
		want := []string{
			`No fragments on Query: F [{1 3}]`,
			`Cannot query field "unknown" on type "Query". [{1 8}]`,
		}
		if result.IsValid || !reflect.DeepEqual(messages, want) {
			t.Errorf("valid %v, errors %q, want %q", result.IsValid, messages, want)
		}
	})

	t.Run("Execute", func(t *testing.T) {
		doc, err := parser.Parse(parser.ParseParams{Source: `query A { fail } query B($n: String) { hello(name: $n) }`})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Execute(graphql.ExecuteParams{
			Schema:        schema,
			AST:           doc,
			OperationName: "B",
			Args:          map[string]interface{}{"n": "exec"},
		})
		if got, want := usageMarshal(t, result), `{"data":{"hello":"hello exec"}}`; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	t.Run("gqlerrors", func(t *testing.T) {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{\n  fail\n}"})
		if len(result.Errors) != 1 {
			t.Fatalf("errors %v", result.Errors)
		}
		if e := result.Errors[0]; e.Message != "secret detail" || !reflect.DeepEqual(e.Locations, []location.SourceLocation{{Line: 2, Column: 3}}) {
			t.Errorf("error %q at %v", e.Message, e.Locations)
		}
		result.Errors[0].Message = "masked"
		result.Errors[0].Locations = nil
		if got, want := usageMarshal(t, result), `{"data":{"fail":null},"errors":[{"message":"masked","locations":null,"path":["fail"]}]}`; got != want {
			t.Errorf("got %s\nwant %s", got, want)
		}

		doc, err := parser.Parse(parser.ParseParams{Source: "{\n  hello\n}"})
		if err != nil {
			t.Fatal(err)
		}
		field := doc.Definitions[0].(*ast.OperationDefinition).SelectionSet.Selections[0].(*ast.Field)
		cause := errors.New("cause")
		formatted := gqlerrors.FormatErrors(gqlerrors.NewError("located", []ast.Node{field}, "", nil, nil, cause), errors.New("plain"))
		if len(formatted) != 2 {
			t.Fatalf("formatted %v", formatted)
		}
		if f := formatted[0]; f.Message != "located" || !reflect.DeepEqual(f.Locations, []location.SourceLocation{{Line: 2, Column: 3}}) || !errors.Is(f.Cause(), cause) {
			t.Errorf("formatted[0] = %+v", f)
		}
		if f := formatted[1]; f.Message != "plain" || len(f.Locations) != 0 {
			t.Errorf("formatted[1] = %+v", f)
		}
		formatted[0].Locations = append(formatted[0].Locations, location.SourceLocation{Line: 9, Column: 9})
		if out, _ := json.Marshal(formatted[0]); string(out) != `{"message":"located","locations":[{"line":2,"column":3},{"line":9,"column":9}]}` {
			t.Errorf("got %s", out)
		}
	})
}

// TestUsagePattern_EditedErrorsWithResultJSON pins the edits that
// applications make to gqlerrors.FormattedError before sending a result,
// changing Message and clearing Locations, when the result is encoded with
// graphql.ResultJSON.
func TestUsagePattern_EditedErrorsWithResultJSON(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{"fail": {
			Type: graphql.String,
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return nil, errors.New("internal detail")
			},
		}},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ fail }`})
	if len(result.Errors) != 1 || len(result.Errors[0].Locations) == 0 {
		t.Fatalf("errors = %v, want one located error", result.Errors)
	}
	result.Errors[0].Message = "something went wrong"
	result.Errors[0].Locations = nil
	got, err := json.Marshal(graphql.ResultJSON(result))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"data":{"fail":null},"errors":[{"message":"something went wrong","path":["fail"]}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestAppendType_InterfacesErrorAfterFieldsDefinedAgain checks that
// AppendType rejects an object whose interfaces are invalid after its fields
// were defined again, and does not add it to the schema.
func TestAppendType_InterfacesErrorAfterFieldsDefinedAgain(t *testing.T) {
	tests := []struct {
		name       string
		interfaces interface{}
		want       string
	}{
		{name: "unknown type", interfaces: 42, want: "Unknown Object.Interfaces type: int"},
		{name: "nil interface", interfaces: []*graphql.Interface{nil}, want: "Late may only implement Interface types, it cannot implement: <nil>."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
				Name:   "Query",
				Fields: graphql.Fields{"a": {Type: graphql.String}},
			})})
			if err != nil {
				t.Fatal(err)
			}
			late := graphql.NewObject(graphql.ObjectConfig{
				Name:       "Late",
				Interfaces: tt.interfaces,
				Fields:     graphql.Fields{"a": {Type: graphql.String}},
			})
			late.Interfaces()
			late.AddFieldConfig("b", &graphql.Field{Type: graphql.String})
			late.Fields()
			if err := schema.AppendType(late); err == nil || err.Error() != tt.want {
				t.Errorf("AppendType error = %v, want %q", err, tt.want)
			}
			if schema.Type("Late") != nil {
				t.Error("the rejected type was added to the schema")
			}
		})
	}
}

// TestUsagePattern_NullWrappersInInt64Fields pins DefaultResolveFn returning
// the null.*-style wrapper of a field with a json tag as it is, which Int64
// and Uint64 serialize as its value.
func TestUsagePattern_NullWrappersInInt64Fields(t *testing.T) {
	type nullInt struct{ sql.NullInt64 }
	type row struct {
		ID     nullInt        `json:"row_id"`
		Parent *sql.NullInt64 `json:"parent"`
		Size   sql.NullInt64  `json:"size"`
	}
	id := nullInt{sql.NullInt64{Int64: 1 << 60, Valid: true}}
	full := row{ID: id, Parent: &id.NullInt64}

	resolved, err := graphql.DefaultResolveFn(graphql.ResolveParams{Source: full, Info: graphql.ResolveInfo{FieldName: "row_id"}})
	if err != nil || resolved != id {
		t.Errorf("DefaultResolveFn = %#v, %v, want the wrapper %#v", resolved, err, id)
	}

	schema := mustSchema(t, graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"rows": {
			Type: graphql.NewList(graphql.NewObject(graphql.ObjectConfig{Name: "Row", Fields: graphql.Fields{
				"row_id": {Type: graphql.NewNonNull(graphql.Int64)},
				"parent": {Type: graphql.Int64},
				"size":   {Type: graphql.Uint64},
			}})),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return []row{full, {}}, nil },
		},
	}})})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ rows { row_id parent size } }`})
	want := map[string]interface{}{"rows": []interface{}{
		map[string]interface{}{"row_id": int64(1 << 60), "parent": int64(1 << 60), "size": nil},
		nil,
	}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data = %v, want %v", result.Data, want)
	}
	if len(result.Errors) != 1 || result.Errors[0].Message != "Cannot return null for non-nullable field Row.row_id." {
		t.Errorf("errors = %v, want one for the null row_id", result.Errors)
	}
}

// A running subscription follows AppendType and AddFieldConfig, although its
// events share a plan.
func TestUsagePattern_SchemaChangesDuringASubscription(t *testing.T) {
	value := func(value string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return value, nil }}
	}
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Node",
		Fields:      graphql.Fields{"a": &graphql.Field{Type: graphql.String}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return p.Value.(*graphql.Object) },
	})
	implementation := func(name string) *graphql.Object {
		return graphql.NewObject(graphql.ObjectConfig{
			Name: name, Interfaces: []*graphql.Interface{node}, Fields: graphql.Fields{"a": value(name)},
		})
	}
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"x": &graphql.InputObjectFieldConfig{Type: graphql.Int},
	}})
	first := implementation("First")
	first.AddFieldConfig("filtered", &graphql.Field{
		Type:    graphql.String,
		Args:    graphql.FieldConfigArgument{"by": &graphql.ArgumentConfig{Type: filter}},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) { return fmt.Sprint(p.Args["by"]), nil },
	})
	events := make(chan interface{})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": value("ok")}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{"tick": &graphql.Field{
			Type:      node,
			Subscribe: func(graphql.ResolveParams) (interface{}, error) { return events, nil },
			Resolve:   func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil },
		}}}),
		Types: []graphql.Type{first},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	results := graphql.Subscribe(graphql.Params{
		Schema: schema, Context: ctx, RequestString: `subscription { tick { a ... on First { filtered(by: {x: 1}) } } }`,
	})
	expect := func(when string, event *graphql.Object, want map[string]interface{}) {
		t.Helper()
		select {
		case events <- event:
		case result := <-results:
			t.Fatalf("%s: the subscription ended: %v", when, result)
		}
		result := <-results
		if result.HasErrors() || !reflect.DeepEqual(result.Data, map[string]interface{}{"tick": want}) {
			t.Errorf("%s: got %v, %v, want %v", when, result.Data, result.Errors, want)
		}
	}

	expect("first event", first, map[string]interface{}{"a": "First", "filtered": "map[x:1]"})
	first.AddFieldConfig("a", value("replaced"))
	expect("field replaced", first, map[string]interface{}{"a": "replaced", "filtered": "map[x:1]"})
	filter.AddFieldConfig("y", &graphql.InputObjectFieldConfig{Type: graphql.Int, DefaultValue: 2})
	expect("input field added", first, map[string]interface{}{"a": "replaced", "filtered": "map[x:1 y:2]"})
	second := implementation("Second")
	if err := schema.AppendType(second); err != nil {
		t.Fatal(err)
	}
	expect("type appended", second, map[string]interface{}{"a": "Second"})
}

func TestUsagePattern_AppendTypeWithDefaultValues(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": {Type: graphql.ID}}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"node": {Type: node, Resolve: func(graphql.ResolveParams) (interface{}, error) { return map[string]interface{}{"id": "1"}, nil }},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.AppendType(graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Interfaces: []*graphql.Interface{node},
		IsTypeOf:   func(graphql.IsTypeOfParams) bool { return true },
		Fields: graphql.Fields{
			"id": {Type: graphql.ID},
			"pages": {
				Type:    graphql.Int,
				Args:    graphql.FieldConfigArgument{"from": {Type: graphql.NewNonNull(graphql.Int), DefaultValue: 7}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Args["from"], nil },
			},
		},
	})); err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ node { id ... on Book { pages } } }`})
	if got, _ := json.Marshal(result); string(got) != `{"data":{"node":{"id":"1","pages":7}}}` {
		t.Fatalf("got %s", got)
	}
}

// A field added to a type after NewSchema has a default that nothing checked,
// which AppendType meets through the types it adds.
func TestUsagePattern_AppendTypeAfterAddFieldConfigWithInvalidDefault(t *testing.T) {
	cyclic := map[string]interface{}{}
	cyclic["self"] = cyclic
	for name, value := range map[string]interface{}{"string": "x", "cyclic": cyclic} {
		t.Run(name, func(t *testing.T) {
			node := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Node", Fields: graphql.InputObjectConfigFieldMap{"n": {Type: graphql.Int}}})
			schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"node": {Type: node}}},
			}})})
			if err != nil {
				t.Fatal(err)
			}
			node.AddFieldConfig("self", &graphql.InputObjectFieldConfig{Type: node, DefaultValue: value})
			if err := schema.AppendType(graphql.NewInputObject(graphql.InputObjectConfig{Name: "Late", Fields: graphql.InputObjectConfigFieldMap{
				"node": {Type: node, DefaultValue: map[string]interface{}{}},
			}})); err != nil {
				t.Fatal(err)
			}
		})
	}
}
