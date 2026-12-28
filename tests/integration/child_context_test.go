package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
)

type childKey struct{}

func childValue(ctx context.Context) string {
	value, _ := ctx.Value(childKey{}).(string)
	return value
}

func setChildValue(p graphql.ResolveParams, value string) {
	graphql.SetChildContext(p, context.WithValue(p.Context, childKey{}, value))
}

// childContextSchema has a field for each way to resolve a value, which passes
// its argument v down. Node.value is what a field reads from its context, also
// from a function (later) and from a concurrent resolver (aside).
func childContextSchema(t *testing.T, config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	read := func(p graphql.ResolveParams) (interface{}, error) { return childValue(p.Context), nil }
	one := func(graphql.ResolveParams) (interface{}, error) { return 1, nil }
	var node *graphql.Object
	named := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Named",
		Fields:      graphql.Fields{"value": {Type: graphql.String}},
		ResolveType: func(graphql.ResolveTypeParams) *graphql.Object { return node },
	})
	node = graphql.NewObject(graphql.ObjectConfig{Name: "Node", Interfaces: []*graphql.Interface{named}, Fields: graphql.FieldsThunk(func() graphql.Fields {
		return graphql.Fields{
			"value": {Type: graphql.String, Resolve: read},
			"later": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return childValue(p.Context), nil }, nil
			}},
			"aside": {Type: graphql.String, Resolve: read, Concurrency: graphql.FieldConcurrencyOn},
			"batched": {Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				results := make([]graphql.BatchResult, len(calls))
				for i, call := range calls {
					results[i].Value = childValue(call.Context)
				}
				return results
			}},
			"child": {Type: node, Resolve: one},
			"deferred": {Type: node, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return 1, nil }, nil
			}},
			"list":  {Type: graphql.NewList(node), Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2}, nil }},
			"named": {Type: named, Resolve: one},
		}
	})})
	loader := graphql.NewLoader(func(_ context.Context, keys []string) []graphql.LoaderResult[int] {
		return make([]graphql.LoaderResult[int], len(keys))
	})
	set := func(p graphql.ResolveParams) { setChildValue(p, p.Args["v"].(string)) }
	args := graphql.FieldConfigArgument{"v": {Type: graphql.String}}
	fields := graphql.Fields{
		"value": {Type: graphql.String, Resolve: read},
		"plain": {Type: node, Args: args, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			setChildValue(p, "replaced")
			set(p)
			return 1, nil
		}},
		"function": {Type: node, Args: args, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			set(p)
			return func() (interface{}, error) { return 1, nil }, nil
		}},
		"inFunction": {Type: node, Args: args, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			setChildValue(p, "replaced")
			return func() (interface{}, error) {
				return func() (interface{}, error) {
					set(p)
					return 1, nil
				}, nil
			}, nil
		}},
		"concurrent": {Type: node, Args: args, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			set(p)
			return 1, nil
		}},
		"batch": {Type: node, Args: args, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i, call := range calls {
				set(call)
				results[i].Value = 1
			}
			return results
		}},
		"loader": {Type: node, Args: args, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			set(p)
			return loader.Load(p, "key")
		}},
		"typed": graphql.TypedField(graphql.TypedFieldConfig[any, struct{ V string }, int]{
			Type: node,
			Args: args,
			Resolve: func(p graphql.TypedParams[any, struct{ V string }]) (int, error) {
				setChildValue(p.Params, p.Args.V)
				return 1, nil
			},
		}),
	}
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})
	config.Mutation = graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields})
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// Two aliases of a field pass a value each, to every resolver below them however
// the value of either is completed, and to no field beside them.
func TestSetChildContext(t *testing.T) {
	const below = `{ value later aside batched child { value later } deferred { value aside } list { value batched } named { value } }`
	expected := func(value string) string {
		return fmt.Sprintf(`{"aside":%[1]q,"batched":%[1]q,"child":{"later":%[1]q,"value":%[1]q},"deferred":{"aside":%[1]q,"value":%[1]q},"later":%[1]q,"list":[{"batched":%[1]q,"value":%[1]q},{"batched":%[1]q,"value":%[1]q}],"named":{"value":%[1]q},"value":%[1]q}`, value)
	}
	for name, config := range map[string]graphql.SchemaConfig{
		"serial":     {},
		"concurrent": {Concurrency: graphql.ConcurrencyConfig{Resolvers: true}},
		"extension":  {Extensions: []graphql.Extension{&trailExtension{seen: map[string]string{}}}},
	} {
		schema := childContextSchema(t, config)
		for _, field := range []string{"plain", "function", "inFunction", "concurrent", "batch", "loader", "typed"} {
			for _, operation := range []string{"query", "mutation"} {
				query := fmt.Sprintf(`%[1]s { before: value a: %[2]s(v: "A") %[3]s b: %[2]s(v: "B") %[3]s value }`, operation, field, below)
				ctx := context.WithValue(context.Background(), childKey{}, "request")
				result := graphql.Do(graphql.Params{Schema: schema, RequestString: query, Context: ctx})
				got, err := json.Marshal(result.Data)
				if err != nil || len(result.Errors) != 0 {
					t.Fatalf("%s, %s %s: errors %v, %v", name, operation, field, result.Errors, err)
				}
				if want := fmt.Sprintf(`{"a":%s,"b":%s,"before":"request","value":"request"}`, expected("A"), expected("B")); string(got) != want {
					t.Errorf("%s, %s %s:\n got %s\nwant %s", name, operation, field, got, want)
				}
			}
		}
	}
}

// The context a resolver sets carries that of the extensions, whose hooks of the
// fields below receive it.
func TestSetChildContext_WithExtensions(t *testing.T) {
	ext := &trailExtension{seen: map[string]string{}}
	schema := childContextSchema(t, graphql.SchemaConfig{Extensions: []graphql.Extension{ext}})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ plain(v: "A") { child { value } } value }`})
	if len(result.Errors) != 0 {
		t.Fatal(result.Errors)
	}
	if want := map[string]string{"plain": "", "plain.child": "/plain", "plain.child.value": "/plain/child", "value": ""}; !reflect.DeepEqual(ext.seen, want) {
		t.Errorf("got the trails %v, want %v", ext.seen, want)
	}
}

// The functions that a list holds may set the context of their own item.
func TestSetChildContext_ItemFunctions(t *testing.T) {
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"value": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return childValue(p.Context), nil }},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {Type: graphql.NewList(item), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			setChildValue(p, "list")
			items := make([]interface{}, 3)
			for i := range items {
				items[i] = func() (interface{}, error) {
					if i != 1 {
						setChildValue(p, fmt.Sprint("item ", i))
					}
					return i, nil
				}
			}
			return items, nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { value } }`})
	got, _ := json.Marshal(result.Data)
	if want := `{"items":[{"value":"item 0"},{"value":"list"},{"value":"item 2"}]}`; string(got) != want || len(result.Errors) != 0 {
		t.Errorf("got %s, %v, want %s", got, result.Errors, want)
	}
}

// A field that fails leaves the context of the fields after it alone, and its
// panic is reported with its own.
func TestSetChildContext_FailedField(t *testing.T) {
	var reported []string
	child := graphql.NewObject(graphql.ObjectConfig{Name: "Child", Fields: graphql.Fields{
		"fail": {Type: graphql.NewNonNull(graphql.String), Resolve: func(graphql.ResolveParams) (interface{}, error) { panic("failed") }},
	}})
	outer := graphql.NewObject(graphql.ObjectConfig{Name: "Outer", Fields: graphql.Fields{
		"strict": {Type: graphql.NewNonNull(child), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			setChildValue(p, "strict")
			return 1, nil
		}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"outer": {Type: outer, Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil }},
			"error": {Type: child, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				setChildValue(p, "error")
				return nil, errors.New("failed")
			}},
			"below": {Type: child, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				setChildValue(p, "below")
				return 1, nil
			}},
			"value": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return childValue(p.Context), nil }},
		}}),
		PanicHandler: func(ctx context.Context, _ graphql.PanicInfo) { reported = append(reported, childValue(ctx)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ error { fail } below { fail } outer { strict { fail } } value }`})
	got, _ := json.Marshal(result.Data)
	if want := `{"below":null,"error":null,"outer":null,"value":""}`; string(got) != want || len(result.Errors) != 3 {
		t.Errorf("got %s, %v, want %s and three errors", got, result.Errors, want)
	}
	if want := []string{"below", "strict"}; !reflect.DeepEqual(reported, want) {
		t.Errorf("reported with the values %v, want %v", reported, want)
	}
}

// Without an execution, or with nothing to set, SetChildContext does nothing.
func TestSetChildContext_WithoutEffect(t *testing.T) {
	ctx := context.WithValue(context.Background(), childKey{}, "request")
	graphql.SetChildContext(graphql.ResolveParams{Context: ctx, Info: graphql.ResolveInfo{Path: &graphql.ResponsePath{Key: "a"}}}, ctx)

	child := graphql.NewObject(graphql.ObjectConfig{Name: "Child", Fields: graphql.Fields{
		"value": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return childValue(p.Context), nil }},
	}})
	fields := graphql.Fields{"child": {
		Type: child,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			graphql.SetChildContext(p, nil)
			return 1, nil
		},
		Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
			setChildValue(p, "subscribe")
			events := make(chan interface{}, 1)
			events <- 1
			close(events)
			return events, nil
		},
	}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, result := range map[string]*graphql.Result{
		"nil context": graphql.Do(graphql.Params{Schema: schema, RequestString: `{ child { value } }`, Context: ctx}),
		"subscribe":   <-graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { child { value } }`, Context: ctx}),
	} {
		got, _ := json.Marshal(result.Data)
		if want := `{"child":{"value":"request"}}`; string(got) != want || len(result.Errors) != 0 {
			t.Errorf("%s: got %s, %v, want %s", name, got, result.Errors, want)
		}
	}
}

// Code that changes Info.Path, as middleware may, still sets the context of the
// field.
func TestSetChildContext_ChangedPath(t *testing.T) {
	schema := childContextSchema(t, graphql.SchemaConfig{FieldMiddleware: []graphql.FieldMiddleware{
		func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				p.Info.Path = &graphql.ResponsePath{Key: "other"}
				return next(p)
			}, nil
		},
	}})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ plain(v: "A") { value } }`})
	got, _ := json.Marshal(result.Data)
	if want := `{"plain":{"value":"A"}}`; string(got) != want {
		t.Errorf("got %s, %v, want %s", got, result.Errors, want)
	}
}
