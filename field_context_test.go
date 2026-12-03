package graphql_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

type trailKey struct{}

func trailOf(ctx context.Context) string {
	trail, _ := ctx.Value(trailKey{}).(string)
	return trail
}

func pathKey(info *graphql.ResolveInfo) string {
	var parts []string
	for p := info.Path; p != nil; p = p.Prev {
		if key, ok := p.Key.(string); ok {
			parts = append([]string{key}, parts...)
		}
	}
	return strings.Join(parts, ".")
}

// trailExtension appends each field's name to a trail kept in the context,
// and records the trail each ResolveFieldDidStart receives.
type trailExtension struct {
	seen map[string]string
}

func (e *trailExtension) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (e *trailExtension) Name() string                                                { return "trail" }
func (e *trailExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (e *trailExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (e *trailExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}
func (e *trailExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	e.seen[pathKey(info)] = trailOf(ctx)
	return context.WithValue(ctx, trailKey{}, trailOf(ctx)+"/"+info.FieldName), func(interface{}, error) {}
}
func (e *trailExtension) HasResult() bool                       { return false }
func (e *trailExtension) GetResult(context.Context) interface{} { return nil }

// fieldContextSchema records the trail that resolvers and ResolveType see.
func fieldContextSchema(t *testing.T, mode graphql.FieldContextMode, ext graphql.Extension, resolved map[string]string) graphql.Schema {
	t.Helper()
	record := func(p graphql.ResolveParams) {
		resolved[pathKey(&p.Info)] = trailOf(p.Context)
	}
	leaf := func(p graphql.ResolveParams) (interface{}, error) {
		record(p)
		return "v", nil
	}
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:   "O",
		Fields: graphql.Fields{"x": {Type: graphql.String, Resolve: leaf}, "y": {Type: graphql.String, Resolve: leaf}},
	})
	var dog *graphql.Object
	pet := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Pet",
		Fields: graphql.Fields{"name": {Type: graphql.String}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			resolved["ResolveType "+pathKey(&p.Info)] = trailOf(p.Context)
			return dog
		},
	})
	dog = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Dog",
		Interfaces: []*graphql.Interface{pet},
		Fields:     graphql.Fields{"name": {Type: graphql.String, Resolve: leaf}},
	})
	object := func(p graphql.ResolveParams) (interface{}, error) {
		record(p)
		return struct{}{}, nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Types:        []graphql.Type{dog},
		Extensions:   []graphql.Extension{ext},
		FieldContext: mode,
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"a": {Type: graphql.String, Resolve: leaf},
				"o": {Type: obj, Resolve: object},
				"t": {Type: obj, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					record(p)
					return func() (interface{}, error) { return struct{}{}, nil }, nil
				}},
				"fail": {Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					record(p)
					return nil, errors.New("fail")
				}},
				"p": {Type: pet, Resolve: object},
				"z": {Type: graphql.String, Resolve: leaf},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestFieldContextScoped(t *testing.T) {
	ext := &trailExtension{seen: map[string]string{}}
	resolved := map[string]string{}
	schema := fieldContextSchema(t, graphql.FieldContextScoped, ext, resolved)
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ a o { x y } t { x } fail p { name } z }`,
	})
	if len(result.Errors) != 1 || result.Errors[0].Message != "fail" {
		t.Fatalf("errors = %v, want only the error of fail", result.Errors)
	}

	wantSeen := map[string]string{
		"a": "", "o": "", "o.x": "/o", "o.y": "/o", "t": "", "t.x": "/t",
		"fail": "", "p": "", "p.name": "/p", "z": "",
	}
	if !reflect.DeepEqual(ext.seen, wantSeen) {
		t.Errorf("ResolveFieldDidStart saw %v, want %v", ext.seen, wantSeen)
	}
	wantResolved := map[string]string{
		"a": "/a", "o": "/o", "o.x": "/o/x", "o.y": "/o/y", "t": "/t", "t.x": "/t/x",
		"fail": "/fail", "p": "/p", "ResolveType p": "/p", "p.name": "/p/name", "z": "/z",
	}
	if !reflect.DeepEqual(resolved, wantResolved) {
		t.Errorf("resolvers saw %v, want %v", resolved, wantResolved)
	}
}

func TestFieldContextShared_IsTheDefault(t *testing.T) {
	ext := &trailExtension{seen: map[string]string{}}
	resolved := map[string]string{}
	schema := fieldContextSchema(t, graphql.FieldContextShared, ext, resolved)
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a o { x } z }`})
	if len(result.Errors) != 0 {
		t.Fatalf("unexpected errors %v", result.Errors)
	}
	wantSeen := map[string]string{"a": "", "o": "/a", "o.x": "/a/o", "z": "/a/o/x"}
	if !reflect.DeepEqual(ext.seen, wantSeen) {
		t.Errorf("ResolveFieldDidStart saw %v, want %v", ext.seen, wantSeen)
	}
	if got := resolved["z"]; got != "/a/o/x/z" {
		t.Errorf("resolver of z saw %q, want %q", got, "/a/o/x/z")
	}
}
