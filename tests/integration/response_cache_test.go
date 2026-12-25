package integration_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/parser"
)

type responseCacheStore struct {
	mu     sync.Mutex
	values map[string][]byte
}

func (s *responseCacheStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.values[key]
	return append([]byte(nil), value...), ok, nil
}

func (s *responseCacheStore) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = append([]byte(nil), value...)
	return nil
}

type responseCacheCaller struct{}

// A plan the application keeps runs after Schema.AppendType, with the
// possible types it added, so its cache policy must follow the schema: a
// type appended without a hint may hold data of one caller.
func TestResponseCache_HeldPlanAfterAppendType(t *testing.T) {
	shared := &graphql.CacheHint{MaxAge: time.Minute, Scope: graphql.CacheShared}
	var private *graphql.Object
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.String}},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return private
		},
	})
	country := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Country",
		Interfaces: []*graphql.Interface{node},
		CacheHint:  shared,
		Fields:     graphql.Fields{"id": &graphql.Field{Type: graphql.String}},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"node": &graphql.Field{
				Type:      node,
				CacheHint: shared,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Context.Value(responseCacheCaller{}), nil
				},
			},
		}}),
		Types: []graphql.Type{country},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ node { id } }`})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	if policy := plan.CachePolicy(); !policy.Cacheable() {
		t.Fatalf("policy before AppendType = %+v, want cacheable", policy)
	}

	private = graphql.NewObject(graphql.ObjectConfig{
		Name:       "Private",
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.Fields{"id": &graphql.Field{
			Type: graphql.String,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return "secret of " + p.Source.(string), nil
			},
		}},
	})
	if err := schema.AppendType(private); err != nil {
		t.Fatal(err)
	}
	if policy := plan.CachePolicy(); policy.Blocker != "Private.id" {
		t.Errorf("policy after AppendType = %+v, want the blocker Private.id", policy)
	}

	cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{Store: &responseCacheStore{values: map[string][]byte{}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, caller := range []string{"ana", "bia"} {
		result := graphql.ExecutePlan(plan, graphql.ExecuteParams{
			Context:       context.WithValue(context.Background(), responseCacheCaller{}, caller),
			ResponseCache: cache,
		})
		got, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if want := `{"data":{"node":{"id":"secret of ` + caller + `"}}}`; string(got) != want || result.FromCache() {
			t.Errorf("%s got %s, from the cache: %v", caller, got, result.FromCache())
		}
	}
}
