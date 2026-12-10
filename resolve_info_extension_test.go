package graphql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// infoExtension changes the ResolveInfo of the field "renamed": its
// ResolveFieldDidStart sets RootValue, which the resolver reads, and its
// finish function sets FieldName, which completing the field reads.
type infoExtension struct{}

func (infoExtension) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (infoExtension) Name() string                                                { return "info" }
func (infoExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (infoExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (infoExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) {}
}
func (infoExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	if info.FieldName != "renamed" {
		return ctx, func(interface{}, error) {}
	}
	info.RootValue = "set by the hook"
	return ctx, func(interface{}, error) { info.FieldName = "changedByFinish" }
}
func (infoExtension) HasResult() bool                       { return false }
func (infoExtension) GetResult(context.Context) interface{} { return nil }

// The changes extensions make to the ResolveInfo they receive reach the
// resolver, from ResolveFieldDidStart, and the completion of the field, from
// the finish function.
func TestExtensions_ChangeResolveInfo(t *testing.T) {
	var seen interface{}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"renamed": {
				Type: graphql.NewNonNull(graphql.String),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					seen = p.Info.RootValue
					return nil, nil
				},
			},
		}}),
		Extensions: []graphql.Extension{infoExtension{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ renamed }`})
	if seen != "set by the hook" {
		t.Errorf("resolver saw RootValue %v", seen)
	}
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "Query.changedByFinish") {
		t.Errorf("errors %v", result.Errors)
	}
}
