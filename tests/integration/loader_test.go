package integration_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
)

type loaderBook struct {
	Title  string
	Author string
	Editor string
}

var loaderBooks = []loaderBook{
	{"dune", "herbert", "campbell"},
	{"emma", "austen", "murray"},
	{"persuasion", "austen", "murray"},
}

// keyLog records the keys of each call of a fetch function.
type keyLog struct {
	mu    sync.Mutex
	calls []string
}

func (l *keyLog) add(name string, keys []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, name+": "+strings.Join(keys, " "))
}

func (l *keyLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	calls := l.calls
	l.calls = nil
	return calls
}

// peopleLoader loads the name of a person, in capitals; "nobody" fails.
func peopleLoader(log *keyLog, name string, config graphql.LoaderConfig) *graphql.Loader[string, string] {
	return graphql.NewLoaderWithConfig(func(ctx context.Context, keys []string) []graphql.LoaderResult[string] {
		log.add(name, keys)
		results := make([]graphql.LoaderResult[string], len(keys))
		for i, key := range keys {
			if key == "nobody" {
				results[i].Err = errors.New("nobody is not a person")
				continue
			}
			results[i].Value = strings.ToUpper(key)
		}
		return results
	}, config)
}

// loaderSchema has books whose author and editor are loaded through people,
// and a favorite book whose author is loaded through the same loader.
func loaderSchema(t testing.TB, people *graphql.Loader[string, string], config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"title": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Source.(loaderBook).Title, nil
		}},
		"author": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return people.Load(p, p.Source.(loaderBook).Author)
		}},
		"editor": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return people.Load(p, p.Source.(loaderBook).Editor)
		}},
		"person": &graphql.Field{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{"name": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return people.Load(p, p.Args["name"].(string))
			},
		},
	}})
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return loaderBooks, nil
		}},
		"favorite": &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return loaderBooks[1], nil
		}},
	}})
	return mustSchema(t, config)
}

// The keys of one level are fetched in one call, from every field that loads
// them, each key once; results are kept for the rest of the request.
func TestLoader_OneFetchForALevel(t *testing.T) {
	log := &keyLog{}
	schema := loaderSchema(t, peopleLoader(log, "people", graphql.LoaderConfig{}), graphql.SchemaConfig{})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		books { title author editor }
		favorite { author editor }
	}`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	want := `{"books":[{"author":"HERBERT","editor":"CAMPBELL","title":"dune"},{"author":"AUSTEN","editor":"MURRAY","title":"emma"},{"author":"AUSTEN","editor":"MURRAY","title":"persuasion"}],"favorite":{"author":"AUSTEN","editor":"MURRAY"}}`
	if got := dataJSON(t, result); got != want {
		t.Errorf("data = %s\nwant %s", got, want)
	}
	// The books' items are completed first, and load every key; the
	// favorite, a level above them, waits for the same fetch.
	if got, want := log.take(), []string{"people: herbert campbell austen murray"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}

	// Each request starts with nothing kept.
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ favorite { author } }`})
	if got, want := log.take(), []string{"people: austen"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches of the next request = %q, want %q", got, want)
	}
}

// With NoCache, each level fetches what it loads again; a key repeated in a
// level is still fetched once.
func TestLoader_NoCache(t *testing.T) {
	log := &keyLog{}
	schema := loaderSchema(t, peopleLoader(log, "people", graphql.LoaderConfig{NoCache: true}), graphql.SchemaConfig{})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { author } favorite { author } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if got, want := log.take(), []string{"people: austen", "people: herbert austen"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// Above MaxBatch keys, a level is fetched in several calls.
func TestLoader_MaxBatch(t *testing.T) {
	for _, concurrency := range []graphql.LoaderConcurrency{graphql.LoaderConcurrencyOff, graphql.LoaderConcurrencyOn} {
		log := &keyLog{}
		schema := loaderSchema(t, peopleLoader(log, "people", graphql.LoaderConfig{MaxBatch: 2, Concurrency: concurrency}), graphql.SchemaConfig{})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { author editor } }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		want := `{"books":[{"author":"HERBERT","editor":"CAMPBELL"},{"author":"AUSTEN","editor":"MURRAY"},{"author":"AUSTEN","editor":"MURRAY"}]}`
		if got := dataJSON(t, result); got != want {
			t.Errorf("concurrency %d: data = %s\nwant %s", concurrency, got, want)
		}
		if got, want := unordered(log.take()), []string{"people: austen murray", "people: campbell herbert"}; !reflect.DeepEqual(got, want) {
			t.Errorf("concurrency %d: fetches = %q, want %q", concurrency, got, want)
		}
	}
}

// A key that fails fails its fields only, and its error is kept too.
func TestLoader_ErrorOfAKey(t *testing.T) {
	log := &keyLog{}
	schema := loaderSchema(t, peopleLoader(log, "people", graphql.LoaderConfig{}), graphql.SchemaConfig{})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		favorite { a: person(name: "nobody") b: person(name: "emma") }
		books { person(name: "nobody") }
	}`})
	if got := dataJSON(t, result); got != `{"books":[{"person":null},{"person":null},{"person":null}],"favorite":{"a":null,"b":"EMMA"}}` {
		t.Errorf("data = %s", got)
	}
	want := []string{
		"nobody is not a person at [favorite a]",
		"nobody is not a person at [books 0 person]",
		"nobody is not a person at [books 1 person]",
		"nobody is not a person at [books 2 person]",
	}
	if got := errorList(result); !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q\nwant %q", got, want)
	}
	if got, want := log.take(), []string{"people: nobody emma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// A fetch function that returns another number of results, or panics, fails
// every key of its call.
func TestLoader_FetchFails(t *testing.T) {
	for name, fetch := range map[string]func(context.Context, []string) []graphql.LoaderResult[string]{
		"length": func(context.Context, []string) []graphql.LoaderResult[string] {
			return []graphql.LoaderResult[string]{{Value: "one"}}
		},
		"panic": func(context.Context, []string) []graphql.LoaderResult[string] {
			panic("fetch failed")
		},
	} {
		schema := loaderSchema(t, graphql.NewLoader(fetch), graphql.SchemaConfig{})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ favorite { title author editor } }`})
		if got := dataJSON(t, result); got != `{"favorite":{"author":null,"editor":null,"title":"emma"}}` {
			t.Errorf("%s: data = %s", name, got)
		}
		message := map[string]string{
			"length": "graphql: the fetch function of a Loader[string] returned 1 results for 2 keys",
			"panic":  "fetch failed",
		}[name]
		want := []string{message + " at [favorite author]", message + " at [favorite editor]"}
		if got := errorList(result); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: errors = %q\nwant %q", name, got, want)
		}
	}

	// Outside an execution, a panic of the fetch function reaches the
	// caller, as one of a resolver would.
	defer func() {
		if r := recover(); r != "fetch failed" {
			t.Errorf("Load outside an execution recovered %v, want the panic of fetch", r)
		}
	}()
	_, _ = graphql.NewLoader(func(context.Context, []string) []graphql.LoaderResult[string] {
		panic("fetch failed")
	}).Load(graphql.ResolveParams{}, "emma")
}

// Prime keeps a value without a fetch, and Clear lets the next Load fetch
// again, as a mutation that changes what it loaded does.
func TestLoader_PrimeAndClear(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	names := map[string]string{}
	person := graphql.NewObject(graphql.ObjectConfig{Name: "Person", Fields: graphql.Fields{
		"name": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return people.Load(p, p.Source.(string))
		}},
	}})
	key := graphql.FieldConfigArgument{"key": &graphql.ArgumentConfig{Type: graphql.String}}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"person": &graphql.Field{Type: person, Args: key, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Args["key"], nil
			}},
		}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"rename": &graphql.Field{Type: person, Args: key, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				k := p.Args["key"].(string)
				names[k] = "renamed"
				people.Prime(p, k, "ignored, already kept")
				people.Clear(p, k)
				people.Prime(p, k, names[k])
				return k, nil
			}},
			"touch": &graphql.Field{Type: person, Args: key, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				k := p.Args["key"].(string)
				people.Clear(p, k)
				return k, nil
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation {
		first: touch(key: "emma") { name }
		second: rename(key: "emma") { name }
		third: touch(key: "emma") { name }
	}`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if got, want := dataJSON(t, result), `{"first":{"name":"EMMA"},"second":{"name":"renamed"},"third":{"name":"EMMA"}}`; got != want {
		t.Errorf("data = %s, want %s", got, want)
	}
	if got, want := log.take(), []string{"people: emma", "people: emma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}

	// Outside an execution, Load fetches alone and Prime and Clear do
	// nothing.
	people.Prime(graphql.ResolveParams{}, "emma", "primed")
	people.Clear(graphql.ResolveParams{}, "emma")
	if value, err := people.Load(graphql.ResolveParams{}, "emma"); value != "EMMA" || err != nil {
		t.Errorf("Load outside an execution = %v, %v", value, err)
	}
	if _, err := people.Load(graphql.ResolveParams{}, "nobody"); err == nil {
		t.Error("Load outside an execution of a key that fails returned no error")
	}
	if got, want := log.take(), []string{"people: emma", "people: nobody"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches outside an execution = %q, want %q", got, want)
	}
}

// The fetches of two loaders at one level run together when the loaders are
// concurrent, through the schema or their own setting, and one after the
// other when they are not.
func TestLoader_Concurrency(t *testing.T) {
	cases := []struct {
		name     string
		schema   bool
		loader   graphql.LoaderConcurrency
		together bool
	}{
		{"schema", true, graphql.LoaderConcurrencyDefault, true},
		{"loader", false, graphql.LoaderConcurrencyOn, true},
		{"off in a concurrent schema", true, graphql.LoaderConcurrencyOff, false},
		{"default", false, graphql.LoaderConcurrencyDefault, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var running atomic.Int32
			var overlapped atomic.Bool
			fetch := func(ctx context.Context, keys []string) []graphql.LoaderResult[string] {
				if running.Add(1) == 2 {
					overlapped.Store(true)
				}
				defer running.Add(-1)
				// Fetches that run together wait for each other, within a
				// bound for a test that fails.
				for deadline := time.Now().Add(5 * time.Second); c.together && !overlapped.Load() && time.Now().Before(deadline); {
					time.Sleep(time.Millisecond)
				}
				results := make([]graphql.LoaderResult[string], len(keys))
				for i, k := range keys {
					results[i].Value = k
				}
				return results
			}
			config := graphql.LoaderConfig{Concurrency: c.loader}
			authors := graphql.NewLoaderWithConfig(fetch, config)
			editors := graphql.NewLoaderWithConfig(fetch, config)
			book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
				"author": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOff, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return authors.Load(p, p.Source.(loaderBook).Author)
				}},
				"editor": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOff, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return editors.Load(p, p.Source.(loaderBook).Editor)
				}},
			}})
			schema := mustSchema(t, graphql.SchemaConfig{
				Concurrency: graphql.ConcurrencyConfig{Resolvers: c.schema},
				Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"books": &graphql.Field{Type: graphql.NewList(book), Concurrency: graphql.FieldConcurrencyOff, Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return loaderBooks, nil
					}},
				}}),
			})
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { author editor } }`})
			if len(result.Errors) > 0 {
				t.Fatal(result.Errors)
			}
			if got := overlapped.Load(); got != c.together {
				t.Errorf("fetches ran together = %v, want %v", got, c.together)
			}
		})
	}
}

// A key loaded by a resolver that runs in a goroutine of its own, or by a
// function a resolver returned, after its level was fetched, is fetched when
// the execution waits for it.
func TestLoader_LateLoads(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"concurrent": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return people.Load(p, p.Source.(loaderBook).Author)
		}},
		"later": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) {
				return people.Load(p, p.Source.(loaderBook).Editor)
			}, nil
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks, nil
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { concurrent later } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	want := `{"books":[{"concurrent":"HERBERT","later":"CAMPBELL"},{"concurrent":"AUSTEN","later":"MURRAY"},{"concurrent":"AUSTEN","later":"MURRAY"}]}`
	if got := dataJSON(t, result); got != want {
		t.Errorf("data = %s\nwant %s", got, want)
	}
	// Every key is fetched once, whichever batch it ended in.
	fetched := map[string]int{}
	for _, call := range log.take() {
		_, keys, _ := strings.Cut(call, ": ")
		for _, k := range strings.Fields(keys) {
			fetched[k]++
		}
	}
	if want := map[string]int{"herbert": 1, "austen": 1, "campbell": 1, "murray": 1}; !reflect.DeepEqual(fetched, want) {
		t.Errorf("keys fetched = %v, want %v", fetched, want)
	}
}

// Field middleware receives what Load returns from the resolver it wraps,
// and the extensions' finish hook gets the field's value once it is fetched.
func TestLoader_FieldMiddlewareAndExtensions(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		log := &keyLog{}
		ext := &hookExtension{where: map[string]bool{}}
		var wrapped atomic.Int32
		schema := loaderSchema(t, peopleLoader(log, "people", graphql.LoaderConfig{}), graphql.SchemaConfig{
			Concurrency: graphql.ConcurrencyConfig{Resolvers: concurrent},
			Extensions:  []graphql.Extension{ext},
			FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
				return func(p graphql.ResolveParams) (interface{}, error) {
					wrapped.Add(1)
					return next(p)
				}, nil
			}},
		})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ favorite { author editor } }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		if got := dataJSON(t, result); got != `{"favorite":{"author":"AUSTEN","editor":"MURRAY"}}` {
			t.Errorf("concurrent %v: data = %s", concurrent, got)
		}
		// A resolver in a goroutine of its own may load after its level was
		// fetched, in a batch of its own.
		if got, want := log.take(), []string{"people: austen murray"}; !concurrent && !reflect.DeepEqual(got, want) {
			t.Errorf("fetches = %q, want %q", got, want)
		}
		if wrapped.Load() != 3 {
			t.Errorf("concurrent %v: middleware ran %d times, want 3", concurrent, wrapped.Load())
		}
		for _, event := range []string{"author finished with AUSTEN, <nil>", "editor finished with MURRAY, <nil>"} {
			if !ext.recorded(event) {
				t.Errorf("concurrent %v: no event %q in %q", concurrent, event, ext.events)
			}
		}
	}
}

// The fetch function gets the context of the first Load of its batch.
func TestLoader_FetchContext(t *testing.T) {
	type key struct{}
	var got []interface{}
	people := graphql.NewLoader(func(ctx context.Context, keys []string) []graphql.LoaderResult[string] {
		got = append(got, ctx.Value(key{}))
		return make([]graphql.LoaderResult[string], len(keys))
	})
	// Field middleware gives each field a context of its own, which the
	// call of its resolver carries.
	schema := loaderSchema(t, people, graphql.SchemaConfig{
		FieldMiddleware: []graphql.FieldMiddleware{func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) {
				p.Context = context.WithValue(p.Context, key{}, field.Name)
				return next(p)
			}, nil
		}},
	})
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ favorite { author editor } }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if want := []interface{}{"author"}; !reflect.DeepEqual(got, want) {
		t.Errorf("context values = %v, want %v", got, want)
	}
}

func BenchmarkLoader(b *testing.B) {
	books := make([]loaderBook, 20)
	for i := range books {
		books[i] = loaderBook{Author: fmt.Sprint("author ", i%5)}
	}
	slow := func(context.Context, string) string {
		time.Sleep(time.Millisecond)
		return "author"
	}
	authors := graphql.NewLoader(func(ctx context.Context, keys []string) []graphql.LoaderResult[string] {
		time.Sleep(time.Millisecond)
		results := make([]graphql.LoaderResult[string], len(keys))
		for i := range results {
			results[i].Value = "author"
		}
		return results
	})
	build := func(resolve graphql.FieldResolveFn) graphql.Schema {
		book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
			"author": &graphql.Field{Type: graphql.String, Resolve: resolve},
		}})
		return mustSchema(b, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return books, nil
				}},
			}}),
		})
	}
	schemas := map[string]graphql.Schema{
		"resolve": build(func(p graphql.ResolveParams) (interface{}, error) {
			return slow(p.Context, p.Source.(loaderBook).Author), nil
		}),
		"loader": build(func(p graphql.ResolveParams) (interface{}, error) {
			return authors.Load(p, p.Source.(loaderBook).Author)
		}),
	}
	for name, schema := range schemas {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { author } }`}); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
	}
}

// The items of a list may each be what Load returned: the keys of the list
// are one batch, with those of the other fields of its level.
func TestLoader_ListOfLoads(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"people": &graphql.Field{Type: graphql.NewList(graphql.String), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			b := p.Source.(loaderBook)
			var list []interface{}
			for _, key := range []string{b.Author, b.Editor, "nobody"} {
				value, err := people.Load(p, key)
				if err != nil {
					return nil, err
				}
				list = append(list, value)
			}
			return list, nil
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks[:2], nil
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { people } }`})
	if got, want := dataJSON(t, result), `{"books":[{"people":["HERBERT","CAMPBELL",null]},{"people":["AUSTEN","MURRAY",null]}]}`; got != want {
		t.Errorf("data = %s\nwant %s", got, want)
	}
	if got, want := errorList(result), []string{"nobody is not a person at [books 0 people 2]", "nobody is not a person at [books 1 people 2]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q\nwant %q", got, want)
	}
	if got, want := log.take(), []string{"people: herbert campbell nobody austen murray"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// Items of a list of objects may each be what Load returned.
func TestLoader_ListOfObjects(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	person := graphql.NewObject(graphql.ObjectConfig{Name: "Person", Fields: graphql.Fields{
		"name": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Source, nil
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"people": &graphql.Field{Type: graphql.NewList(person), Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				a, _ := people.Load(p, "austen")
				b, _ := people.Load(p, "herbert")
				return []interface{}{a, b}, nil
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ people { name } }`})
	if got, want := dataJSON(t, result), `{"people":[{"name":"AUSTEN"},{"name":"HERBERT"}]}`; got != want || len(result.Errors) > 0 {
		t.Errorf("data = %s, %v; want %s", got, result.Errors, want)
	}
	if got, want := log.take(), []string{"people: austen herbert"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// Thunk lets a resolver use the values it loads: a part of one, or values of
// several keys, still fetched with the other keys of the level.
func TestLoader_Thunk(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"initial": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, p.Source.(loaderBook).Author)
			return func() (interface{}, error) {
				name, err := get()
				if err != nil {
					return nil, err
				}
				return name[:1], nil
			}, nil
		}},
		"credits": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			b := p.Source.(loaderBook)
			author, editor := people.Thunk(p, b.Author), people.Thunk(p, b.Editor)
			return func() (interface{}, error) {
				a, err := author()
				if err != nil {
					return nil, err
				}
				e, err := editor()
				return a + " and " + e, err
			}, nil
		}},
		"failing": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, "nobody")
			return func() (interface{}, error) { return get() }, nil
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks[:2], nil
			}},
			"now": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				// Called before the resolver returns, the function fetches
				// the batch at once.
				return people.Thunk(p, "emma")()
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { initial credits failing } }`})
	want := `{"books":[{"credits":"HERBERT and CAMPBELL","failing":null,"initial":"H"},{"credits":"AUSTEN and MURRAY","failing":null,"initial":"A"}]}`
	if got := dataJSON(t, result); got != want {
		t.Errorf("data = %s\nwant %s", got, want)
	}
	if got, want := errorList(result), []string{"nobody is not a person at [books 0 failing]", "nobody is not a person at [books 1 failing]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q\nwant %q", got, want)
	}
	if got, want := log.take(), []string{"people: herbert campbell nobody austen murray"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}

	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ now }`})
	if got := dataJSON(t, result); got != `{"now":"EMMA"}` || len(result.Errors) > 0 {
		t.Errorf("data = %s, %v", got, result.Errors)
	}
	if got, want := log.take(), []string{"people: emma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}

	// Outside an execution, the function fetches its key alone.
	if name, err := people.Thunk(graphql.ResolveParams{}, "emma")(); name != "EMMA" || err != nil {
		t.Errorf("Thunk outside an execution = %q, %v", name, err)
	}
	if _, err := people.Thunk(graphql.ResolveParams{}, "nobody")(); err == nil {
		t.Error("Thunk outside an execution of a key that fails returned no error")
	}
}

// When the context of the request ends in a resolver that loads, the fetch
// is not called and the fields fail with the error of the context, whether
// the loader is concurrent or not.
func TestLoader_ContextEnds(t *testing.T) {
	for _, concurrency := range []graphql.LoaderConcurrency{graphql.LoaderConcurrencyOff, graphql.LoaderConcurrencyOn} {
		log := &keyLog{}
		people := peopleLoader(log, "people", graphql.LoaderConfig{Concurrency: concurrency})
		ctx, cancel := context.WithCancel(context.Background())
		schema := mustSchema(t, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"person": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					defer cancel()
					return people.Load(p, "emma")
				}},
			}}),
		})
		result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, RequestString: `{ person }`})
		if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, context.Canceled.Error()) {
			t.Errorf("concurrency %d: errors = %v, want the error of the context", concurrency, result.Errors)
		}
		if got := log.take(); len(got) != 0 {
			t.Errorf("concurrency %d: fetches = %q, want none", concurrency, got)
		}
	}
}

// A key loaded late, from a function a resolver returned, fails its field
// with its error, or with the panic of the fetch function.
func TestLoader_LateLoadFailures(t *testing.T) {
	fail := graphql.NewLoader(func(context.Context, []string) []graphql.LoaderResult[string] {
		panic("fetch failed")
	})
	people := peopleLoader(&keyLog{}, "people", graphql.LoaderConfig{})
	late := func(load func(graphql.ResolveParams, string) (interface{}, error), key string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) { return load(p, key) }, nil
		}}
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"nobody":   late(people.Load, "nobody"),
			"panicked": late(fail.Load, "emma"),
			"emma":     late(people.Load, "emma"),
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ nobody panicked emma }`})
	if got := dataJSON(t, result); got != `{"emma":"EMMA","nobody":null,"panicked":null}` {
		t.Errorf("data = %s", got)
	}
	if got, want := errorList(result), []string{"nobody is not a person at [nobody]", "fetch failed at [panicked]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q\nwant %q", got, want)
	}
}

// Concurrent fetches count within the limit of concurrent resolvers of the
// request.
func TestLoader_MaxConcurrency(t *testing.T) {
	var running atomic.Int32
	var overlapped atomic.Bool
	fetch := func(ctx context.Context, keys []string) []graphql.LoaderResult[string] {
		if running.Add(1) > 1 {
			overlapped.Store(true)
		}
		defer running.Add(-1)
		time.Sleep(5 * time.Millisecond)
		return make([]graphql.LoaderResult[string], len(keys))
	}
	config := graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn}
	authors, editors := graphql.NewLoaderWithConfig(fetch, config), graphql.NewLoaderWithConfig(fetch, config)
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"author": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return authors.Load(p, p.Source.(loaderBook).Author)
		}},
		"editor": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return editors.Load(p, p.Source.(loaderBook).Editor)
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks, nil
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, MaxConcurrency: 1, RequestString: `{ books { author editor } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if overlapped.Load() {
		t.Error("two fetches ran together with MaxConcurrency 1")
	}
}

// The function of Thunk fails its field with the panic of the fetch function,
// and with the error of the context when it ended before the fetch.
func TestLoader_ThunkFailures(t *testing.T) {
	fail := graphql.NewLoader(func(context.Context, []string) []graphql.LoaderResult[string] {
		panic("fetch failed")
	})
	people := peopleLoader(&keyLog{}, "people", graphql.LoaderConfig{})
	ctx, cancel := context.WithCancel(context.Background())
	thunk := func(get func() (string, error)) (interface{}, error) {
		return func() (interface{}, error) { return get() }, nil
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"panicked": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return thunk(fail.Thunk(p, "emma"))
			}},
			"canceled": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				defer cancel()
				return thunk(people.Thunk(p, "emma"))
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ panicked }`})
	if got, want := errorList(result), []string{"fetch failed at [panicked]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
	result = graphql.Do(graphql.Params{Schema: schema, Context: ctx, RequestString: `{ canceled }`})
	if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, context.Canceled.Error()) {
		t.Errorf("errors = %v, want the error of the context", result.Errors)
	}
}

// A resolver that returns what Load returned with an error fails its field
// with that error, and its value is null, not the place in the batch.
func TestLoader_LoadReturnedWithAnError(t *testing.T) {
	for _, concurrency := range []graphql.FieldConcurrency{graphql.FieldConcurrencyOff, graphql.FieldConcurrencyOn} {
		ext := &hookExtension{where: map[string]bool{}}
		people := peopleLoader(&keyLog{}, "people", graphql.LoaderConfig{})
		schema := mustSchema(t, graphql.SchemaConfig{
			Extensions: []graphql.Extension{ext},
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"x": &graphql.Field{Type: graphql.String, Concurrency: concurrency, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					v, _ := people.Load(p, "emma")
					return v, errors.New("partial")
				}},
			}}),
		})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x }`})
		if got := dataJSON(t, result); got != `{"x":null}` {
			t.Errorf("concurrency %d: data = %s", concurrency, got)
		}
		if got, want := errorList(result), []string{"partial at [x]"}; !reflect.DeepEqual(got, want) {
			t.Errorf("concurrency %d: errors = %q, want %q", concurrency, got, want)
		}
		if !ext.recorded("x finished with <nil>, partial") {
			t.Errorf("concurrency %d: events = %q", concurrency, ext.events)
		}
	}
}

// The function of Thunk works in a subscription's Subscribe, which runs
// before any level: it fetches its key alone.
func TestLoader_ThunkInSubscribe(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"greetings": &graphql.Field{
				Type: graphql.String,
				Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
					name, err := people.Thunk(p, "emma")()
					if err != nil {
						return nil, err
					}
					events := make(chan interface{}, 1)
					events <- "hello " + name
					close(events)
					return events, nil
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil },
			},
		}}),
	})
	var got []string
	for r := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { greetings }`}) {
		if len(r.Errors) > 0 {
			t.Fatal(r.Errors)
		}
		got = append(got, dataJSON(t, r))
	}
	if want := []string{`{"greetings":"hello EMMA"}`}; !reflect.DeepEqual(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
	if got, want := log.take(), []string{"people: emma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// A resolver in a goroutine of its own, or a concurrent batch resolver, that
// waits for a value it loaded before it returns runs the fetch itself when
// the fetch waits for the place the resolver holds: with a limit of one, the
// request still ends.
func TestLoader_ThunkWaitRunsTheFetch(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"author": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, p.Source.(loaderBook).Author)
			// Long enough for the executor to start the fetch, which waits
			// for this resolver's place.
			time.Sleep(20 * time.Millisecond)
			return get()
		}},
		"editor": &graphql.Field{
			Type:        graphql.String,
			Concurrency: graphql.FieldConcurrencyOn,
			BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				results := make([]graphql.BatchResult, len(calls))
				for i, call := range calls {
					results[i].Value, results[i].Err = people.Thunk(call, call.Source.(loaderBook).Editor)()
				}
				return results
			},
		},
		"slow": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			time.Sleep(10 * time.Millisecond)
			return "slow", nil
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks[:1], nil
			}},
		}}),
	})
	for _, query := range []string{`{ books { author slow } }`, `{ books { editor slow } }`} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, MaxConcurrency: 1, RequestString: query})
		cancel()
		if len(result.Errors) > 0 {
			t.Errorf("%s: %v", query, result.Errors)
		}
	}
	if got, want := log.take(), []string{"people: herbert", "people: campbell"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// The function of Thunk leaves the limits as they were when it is called
// after the resolver returned, twice, or from a goroutine that outlives the
// resolver, and a context that ends during the wait, or before it, fails the
// field.
func TestLoader_ThunkWaitPlaces(t *testing.T) {
	people := peopleLoader(&keyLog{}, "people", graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn})
	// cancel ends the context of the request that runs, set below.
	cancel := func() {}
	ending := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		cancel()
		return make([]graphql.LoaderResult[string], len(keys))
	}, graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn})
	outlived := make(chan string, 1)
	concurrent := func(resolve graphql.FieldResolveFn) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: resolve}
	}
	slow := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		time.Sleep(10 * time.Millisecond)
		return make([]graphql.LoaderResult[string], len(keys))
	}, graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn})
	// A field resolved at once after the others keeps the execution busy
	// until their level is fetched, so that they wait for the fetch.
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"slow": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			time.Sleep(5 * time.Millisecond)
			return "slow", nil
		}},
		"later": concurrent(func(p graphql.ResolveParams) (interface{}, error) {
			get := slow.Thunk(p, "emma")
			return func() (interface{}, error) {
				if _, err := get(); err != nil {
					return nil, err
				}
				return get()
			}, nil
		}),
		"twice": concurrent(func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, "emma")
			time.Sleep(10 * time.Millisecond)
			if _, err := get(); err != nil {
				return nil, err
			}
			return get()
		}),
		"outlived": concurrent(func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, "emma")
			go func() {
				v, _ := get()
				outlived <- v
			}()
			time.Sleep(10 * time.Millisecond)
			return "returned", nil
		}),
		"ending": concurrent(func(p graphql.ResolveParams) (interface{}, error) {
			get := ending.Thunk(p, "emma")
			time.Sleep(10 * time.Millisecond)
			return get()
		}),
		"ended": concurrent(func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, "emma")
			cancel()
			return get()
		}),
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Concurrency: graphql.ConcurrencyConfig{MaxTotal: 1},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks[:1], nil
			}},
		}}),
	})
	run := func(query string, c context.Context) *graphql.Result {
		t.Helper()
		c, stop := context.WithTimeout(c, 5*time.Second)
		defer stop()
		return graphql.Do(graphql.Params{Schema: schema, Context: c, RequestString: query})
	}
	for _, query := range []string{`{ books { later slow } }`, `{ books { twice slow } }`, `{ books { outlived slow } }`} {
		if result := run(query, context.Background()); len(result.Errors) > 0 {
			t.Errorf("%s: %v", query, result.Errors)
		}
	}
	select {
	case got := <-outlived:
		if got != "EMMA" {
			t.Errorf("value in a goroutine that outlived its resolver = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the goroutine did not return a value")
	}
	// With a limit of one across requests, the next request still runs.
	if result := run(`{ books { twice slow } }`, context.Background()); len(result.Errors) > 0 {
		t.Errorf("request after the outlived wait: %v", result.Errors)
	}
	for _, query := range []string{`{ books { ending slow } }`, `{ books { ended slow } }`} {
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		result := run(query, ctx)
		cancel()
		if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, context.Canceled.Error()) {
			t.Errorf("%s: errors = %v, want the error of the context", query, result.Errors)
		}
	}
}

// A goroutine that waits for a load and outlives its resolver needs no place
// for the value: with a limit of one across requests, it gets the value while
// another request holds that place.
func TestLoader_ThunkWaitOutlivesTheResolver(t *testing.T) {
	people := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		time.Sleep(30 * time.Millisecond)
		results := make([]graphql.LoaderResult[string], len(keys))
		for i, key := range keys {
			results[i].Value = strings.ToUpper(key)
		}
		return results
	}, graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn})
	outlived := make(chan string, 1)
	holding, release := make(chan struct{}), make(chan struct{})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"outlived": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, "emma")
			go func() {
				// Late enough for the fetch to have started, which the
				// goroutine then waits for.
				time.Sleep(7 * time.Millisecond)
				v, _ := get()
				outlived <- v
			}()
			time.Sleep(12 * time.Millisecond)
			return "returned", nil
		}},
		"slow": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			time.Sleep(5 * time.Millisecond)
			return "slow", nil
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Concurrency: graphql.ConcurrencyConfig{MaxTotal: 1},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks[:1], nil
			}},
			"hold": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				close(holding)
				<-release
				return "held", nil
			}},
		}}),
	})
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { outlived slow } }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	// Another request takes the only place once the fetch frees it, and
	// keeps it until the value of the goroutine is in.
	other := make(chan *graphql.Result, 1)
	go func() { other <- graphql.Do(graphql.Params{Schema: schema, RequestString: `{ hold }`}) }()
	defer func() {
		close(release)
		if result := <-other; len(result.Errors) > 0 {
			t.Error(result.Errors)
		}
	}()
	select {
	case <-holding:
	case <-time.After(5 * time.Second):
		t.Fatal("the other request got no place")
	}
	select {
	case v := <-outlived:
		if v != "EMMA" {
			t.Errorf("value in the goroutine = %q, want EMMA", v)
		}
	case <-time.After(time.Second):
		t.Fatal("the goroutine waited for a place after its resolver returned")
	}
}

// A goroutine that a resolver starts, and that waits for a value the resolver
// loaded, lets no other resolver run beyond the limits while the resolver
// still runs.
func TestLoader_ThunkWaitKeepsTheLimits(t *testing.T) {
	people := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		time.Sleep(20 * time.Millisecond)
		return make([]graphql.LoaderResult[string], len(keys))
	}, graphql.LoaderConfig{Concurrency: graphql.LoaderConcurrencyOn})
	var running, most atomic.Int32
	work := func(d time.Duration) {
		n := running.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(d)
		running.Add(-1)
	}
	waited := make(chan struct{})
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"r2": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			work(50 * time.Millisecond)
			return "r2", nil
		}},
	}})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"inner": &graphql.Field{Type: inner, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) { return "inner", nil }, nil
		}},
		"r": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			get := people.Thunk(p, "emma")
			go func() {
				defer close(waited)
				time.Sleep(7 * time.Millisecond)
				_, _ = get()
			}()
			work(100 * time.Millisecond)
			return "r", nil
		}},
		"slow": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			time.Sleep(5 * time.Millisecond)
			return "slow", nil
		}},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return loaderBooks[:1], nil
			}},
		}}),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, MaxConcurrency: 1, RequestString: `{ books { inner { r2 } r slow } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		t.Fatal("the goroutine got no value")
	}
	if most.Load() > 1 {
		t.Errorf("%d resolvers ran at once with MaxConcurrency 1", most.Load())
	}
}

// Clear before the level is fetched makes the next Load of the key fetch it
// again, as after the fetch.
func TestLoader_ClearBeforeTheFetch(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"rename": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				_, _ = people.Load(p, "emma")
				people.Clear(p, "emma")
				return people.Load(p, "emma")
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { rename }`})
	if got := dataJSON(t, result); got != `{"rename":"EMMA"}` || len(result.Errors) > 0 {
		t.Errorf("data = %s, %v", got, result.Errors)
	}
	if got, want := log.take(), []string{"people: emma", "people: emma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// A fetch function that appends to the keys it receives does not change the
// keys of the next part of a batch that MaxBatch divides.
func TestLoader_FetchAppendsToItsKeys(t *testing.T) {
	people := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		results := make([]graphql.LoaderResult[string], len(keys))
		for i, key := range keys {
			results[i].Value = strings.ToUpper(key)
		}
		_ = append(keys, "intruder")
		return results
	}, graphql.LoaderConfig{MaxBatch: 1})
	schema := loaderSchema(t, people, graphql.SchemaConfig{})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ favorite { author editor } }`})
	if got := dataJSON(t, result); got != `{"favorite":{"author":"AUSTEN","editor":"MURRAY"}}` || len(result.Errors) > 0 {
		t.Errorf("data = %s, %v", got, result.Errors)
	}
}

// Load in a subscription's Subscribe, which runs before any level, fetches
// its key alone and returns its value.
func TestLoader_LoadInSubscribe(t *testing.T) {
	log := &keyLog{}
	people := peopleLoader(log, "people", graphql.LoaderConfig{})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		}}),
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"greetings": &graphql.Field{
				Type: graphql.String,
				Subscribe: func(p graphql.ResolveParams) (interface{}, error) {
					name, err := people.Load(p, "emma")
					if err != nil {
						return nil, err
					}
					events := make(chan interface{}, 1)
					events <- fmt.Sprint("hello ", name)
					close(events)
					return events, nil
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil },
			},
		}}),
	})
	var got []string
	for r := range graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { greetings }`}) {
		if len(r.Errors) > 0 {
			t.Fatal(r.Errors)
		}
		got = append(got, dataJSON(t, r))
	}
	if want := []string{`{"greetings":"hello EMMA"}`}; !reflect.DeepEqual(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
	if got, want := log.take(), []string{"people: emma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fetches = %q, want %q", got, want)
	}
}

// A loaded value that, through the loads it forwards, waits for itself fails
// its field instead of waiting forever.
func TestLoader_CycleOfLoads(t *testing.T) {
	var saved graphql.ResolveParams
	var aliases *graphql.Loader[string, interface{}]
	aliases = graphql.NewLoader(func(_ context.Context, keys []string) []graphql.LoaderResult[interface{}] {
		results := make([]graphql.LoaderResult[interface{}], len(keys))
		for i, key := range keys {
			next := map[string]string{"self": "self", "a": "b", "b": "a", "c": "end"}[key]
			if next == "end" {
				results[i].Value = "end of c"
				continue
			}
			results[i].Value, results[i].Err = aliases.Load(saved, next)
		}
		return results
	})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"alias": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"key": &graphql.ArgumentConfig{Type: graphql.String}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					saved = p
					return aliases.Load(p, p.Args["key"].(string))
				},
			},
			"later": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				saved = p
				return func() (interface{}, error) { return aliases.Load(p, "self") }, nil
			}},
		}}),
	})
	for query, want := range map[string]string{
		`{ alias(key: "self") }`: `{"alias":null}`,
		`{ alias(key: "a") }`:    `{"alias":null}`,
		`{ alias(key: "c") }`:    `{"alias":"end of c"}`,
		`{ later }`:              `{"later":null}`,
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, RequestString: query})
		cancel()
		if got := dataJSON(t, result); got != want {
			t.Errorf("%s: data = %s, want %s", query, got, want)
		}
		if strings.HasSuffix(want, `:null}`) && (len(result.Errors) != 1 || result.Errors[0].Message != "graphql: a loaded value waits for itself") {
			t.Errorf("%s: errors = %v, want the cycle", query, result.Errors)
		}
	}
}

// The value of a key that is what Load returned for another key is followed,
// by the field and by the function of Thunk, through a long chain too.
func TestLoader_Aliases(t *testing.T) {
	var saved graphql.ResolveParams
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var aliases *graphql.Loader[int, interface{}]
	aliases = graphql.NewLoader(func(_ context.Context, keys []int) []graphql.LoaderResult[interface{}] {
		results := make([]graphql.LoaderResult[interface{}], len(keys))
		for i, key := range keys {
			switch key {
			case 0:
				results[i].Value = "zero"
				continue
			case 100:
				// The keys from 130 down to 100 lead back to 130.
				key = 131
			case 200:
				// The request ends before the key it leads to is fetched.
				cancel()
				key = 1
			}
			results[i].Value, results[i].Err = aliases.Load(saved, key-1)
		}
		return results
	})
	key := graphql.FieldConfigArgument{"key": &graphql.ArgumentConfig{Type: graphql.Int}}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"alias": &graphql.Field{Type: graphql.String, Args: key, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				saved = p
				return aliases.Load(p, p.Args["key"].(int))
			}},
			"upper": &graphql.Field{Type: graphql.String, Args: key, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				saved = p
				get := aliases.Thunk(p, p.Args["key"].(int))
				return func() (interface{}, error) {
					v, err := get()
					if err != nil {
						return nil, err
					}
					return strings.ToUpper(v.(string)), nil
				}, nil
			}},
		}}),
	})
	// Long enough for the chain to be kept in a set.
	var result *graphql.Result
	for _, query := range []string{`{ alias(key: 130) }`, `{ upper(key: 130) }`} {
		result = graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		if len(result.Errors) != 1 || result.Errors[0].Message != "graphql: a loaded value waits for itself" {
			t.Errorf("%s: errors = %v, want the cycle", query, result.Errors)
		}
	}
	for query, want := range map[string]string{
		`{ alias(key: 3) }`:  `{"alias":"zero"}`,
		`{ alias(key: 40) }`: `{"alias":"zero"}`,
		`{ upper(key: 40) }`: `{"upper":"ZERO"}`,
	} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		if got := dataJSON(t, result); got != want || len(result.Errors) > 0 {
			t.Errorf("%s: data = %s, %v; want %s", query, got, result.Errors, want)
		}
	}
	// Last, since the execution of a request that ended may still run the
	// fetch, which reads saved.
	result = graphql.Do(graphql.Params{Schema: schema, Context: ctx, RequestString: `{ alias(key: 200) }`})
	if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, context.Canceled.Error()) {
		t.Errorf("a chain that outlives the request: errors = %v, want the error of the context", result.Errors)
	}
}

// The function of Thunk, in a resolver that holds the only place, follows an
// alias to a part that waits for that place by running it, as for its first
// key.
func TestLoader_ThunkFollowsAnAliasInItsPlace(t *testing.T) {
	var saved graphql.ResolveParams
	var aliases *graphql.Loader[string, interface{}]
	aliases = graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[interface{}] {
		results := make([]graphql.LoaderResult[interface{}], len(keys))
		for i, key := range keys {
			if key == "a" {
				results[i].Value, results[i].Err = aliases.Load(saved, "b")
				continue
			}
			results[i].Value = "value of " + key
		}
		return results
	}, graphql.LoaderConfig{MaxBatch: 1, Concurrency: graphql.LoaderConcurrencyOn})
	field := func(key string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOff, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			saved = p
			return aliases.Load(p, key)
		}}
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"p1": field("a"),
			"p2": field("b"),
			"t": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				get := aliases.Thunk(p, "a")
				// Long enough for the execution to call the level's batch,
				// whose parts wait for this resolver's place.
				time.Sleep(50 * time.Millisecond)
				return get()
			}},
		}}),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, MaxConcurrency: 1, RequestString: `{ p1 p2 t }`})
	if got, want := dataJSON(t, result), `{"p1":"value of b","p2":"value of b","t":"value of b"}`; got != want || len(result.Errors) > 0 {
		t.Errorf("data = %s, %v; want %s", got, result.Errors, want)
	}
}

// A fetch that waits, through Thunk, for a key queued in a later part of its
// own batch runs that part, instead of waiting for the execution to reach it.
func TestLoader_FetchWaitsForALaterPart(t *testing.T) {
	var saved graphql.ResolveParams
	var people *graphql.Loader[string, string]
	people = graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		results := make([]graphql.LoaderResult[string], len(keys))
		for i, key := range keys {
			if key == "a" {
				b, err := people.Thunk(saved, "b")()
				results[i] = graphql.LoaderResult[string]{Value: "a after " + b, Err: err}
				continue
			}
			results[i].Value = "value of " + key
		}
		return results
	}, graphql.LoaderConfig{MaxBatch: 1, Concurrency: graphql.LoaderConcurrencyOff})
	field := func(key string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			saved = p
			return people.Load(p, key)
		}}
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": field("a"),
			"b": field("b"),
		}}),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, RequestString: `{ a b }`})
	if got, want := dataJSON(t, result), `{"a":"a after value of b","b":"value of b"}`; got != want || len(result.Errors) > 0 {
		t.Errorf("data = %s, %v; want %s", got, result.Errors, want)
	}
}

// A fetch that leaves its goroutine through runtime.Goexit, run by a resolver
// that waits for it before the execution reaches its level, fails the keys of
// its part and of the parts it did not reach, so that their fields return.
func TestLoader_FetchExitsItsGoroutine(t *testing.T) {
	people := graphql.NewLoaderWithConfig(func(_ context.Context, keys []string) []graphql.LoaderResult[string] {
		if keys[0] == "x" {
			runtime.Goexit()
		}
		return make([]graphql.LoaderResult[string], len(keys))
	}, graphql.LoaderConfig{MaxBatch: 1})
	load := func(key string) *graphql.Field {
		return &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return people.Load(p, key)
		}}
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": load("x"),
			"y": load("y"),
			"early": &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return people.Thunk(p, "x")()
			}},
			"slow": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				time.Sleep(50 * time.Millisecond)
				return "slow", nil
			}},
		}}),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := graphql.Do(graphql.Params{Schema: schema, Context: ctx, RequestString: `{ x y early slow }`})
	if got, want := dataJSON(t, result), `{"early":null,"slow":"slow","x":null,"y":null}`; got != want {
		t.Errorf("data = %s, want %s", got, want)
	}
	for _, e := range result.Errors {
		if strings.Contains(e.Message, context.DeadlineExceeded.Error()) {
			t.Errorf("a field waited until the deadline: %v", result.Errors)
		}
	}
}
