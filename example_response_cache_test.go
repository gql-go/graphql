package graphql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gql-go/graphql"
)

// exampleResponseStore keeps values in memory and ignores their time to
// live; an application would use the key-value store it already runs.
type exampleResponseStore struct {
	mu     sync.Mutex
	values map[string][]byte
}

func (s *exampleResponseStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.values[key]
	// A copy: the caller owns what Get returns.
	return append([]byte(nil), value...), ok, nil
}

func (s *exampleResponseStore) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = append([]byte(nil), value...)
	return nil
}

type exampleCallerKey struct{}

// A balance is cached for each caller, under a key that carries the version
// of the Account type, so that a deposit made anywhere, by this server or
// by another program, only has to increment that version.
func ExampleResponseCache() {
	balances := map[string]int{"ana": 100, "bia": 250}
	versions := map[string]int{}

	account := graphql.NewObject(graphql.ObjectConfig{
		Name: "Account",
		// The hint of the type is the default of its fields. Its Scope is
		// the zero value, CachePerCaller.
		CacheHint: &graphql.CacheHint{MaxAge: 30 * time.Second},
		Fields:    graphql.Fields{"balance": &graphql.Field{Type: graphql.Int}},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"account": &graphql.Field{
				Type:      account,
				CacheHint: &graphql.CacheHint{MaxAge: 30 * time.Second},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					caller := p.Context.Value(exampleCallerKey{}).(string)
					return map[string]interface{}{"balance": balances[caller]}, nil
				},
			},
		}}),
	})
	if err != nil {
		panic(err)
	}

	cache, err := graphql.NewResponseCache(graphql.ResponseCacheConfig{
		Store: &exampleResponseStore{values: map[string][]byte{}},
		Scopes: map[graphql.CacheScope]func(context.Context) (string, bool){
			// Without a caller the request is not cached.
			graphql.CachePerCaller: func(ctx context.Context) (string, bool) {
				caller, ok := ctx.Value(exampleCallerKey{}).(string)
				return caller, ok
			},
		},
		Version: func(_ context.Context, selection graphql.CacheSelection) (string, error) {
			var version strings.Builder
			for _, name := range selection.Types {
				fmt.Fprintf(&version, "%s=%d;", name, versions[name])
			}
			return version.String(), nil
		},
	})
	if err != nil {
		panic(err)
	}
	// Fails at startup when the schema uses a scope without a function.
	if err := cache.CheckSchema(&schema); err != nil {
		panic(err)
	}

	balance := func(caller string) {
		result := graphql.Do(graphql.Params{
			Schema:        schema,
			RequestString: `{ account { balance } }`,
			Context:       context.WithValue(context.Background(), exampleCallerKey{}, caller),
			ResponseCache: cache,
		})
		// Data is a map after an execution and the stored JSON, as a
		// json.RawMessage, when it comes from the cache: both encode alike.
		data, _ := json.Marshal(result.Data)
		fmt.Printf("%s: %s from the cache: %v\n", caller, data, result.FromCache())
	}

	balance("ana")
	balance("ana")
	balance("bia")

	balances["ana"] += 50
	versions["Account"]++
	balance("ana")

	// Output:
	// ana: {"account":{"balance":100}} from the cache: false
	// ana: {"account":{"balance":100}} from the cache: true
	// bia: {"account":{"balance":250}} from the cache: false
	// ana: {"account":{"balance":150}} from the cache: false
}
