package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gql-go/graphql"
)

// batchLog records the calls of batch resolvers: for each, the name of its
// field and what the calls were made for.
type batchLog struct {
	mu      sync.Mutex
	batches []string
}

func (l *batchLog) add(format string, args ...interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.batches = append(l.batches, fmt.Sprintf(format, args...))
}

func (l *batchLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	batches := l.batches
	l.batches = nil
	return batches
}

// sources lists the sources of the calls of a batch.
func sources(calls []graphql.ResolveParams) string {
	var list []string
	for _, call := range calls {
		list = append(list, fmt.Sprint(call.Source))
	}
	return strings.Join(list, " ")
}

// batchSchema has books whose author and publisher are loaded in batches.
// A book is its title; the author of "nobody" is an error, and the
// publisher of a book takes an argument.
func batchSchema(t testing.TB, log *batchLog, config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	books := []string{"dune", "emma", "ulysses"}
	author := graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{
		"name": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Source, nil
		}},
	}})
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"title": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Source, nil
		}},
		"author": &graphql.Field{
			Type: author,
			BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				log.add("author: %s", sources(calls))
				results := make([]graphql.BatchResult, len(calls))
				for i, call := range calls {
					if call.Source == "nobody" {
						results[i].Err = errors.New("nobody has no author")
						continue
					}
					results[i].Value = fmt.Sprint("author of ", call.Source)
				}
				return results
			},
		},
		"publisher": &graphql.Field{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{"in": &graphql.ArgumentConfig{Type: graphql.String, DefaultValue: "print"}},
			BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				log.add("publisher: %s", sources(calls))
				results := make([]graphql.BatchResult, len(calls))
				for i, call := range calls {
					results[i].Value = fmt.Sprint("publisher of ", call.Source, " in ", call.Args["in"])
				}
				return results
			},
		},
	}})
	book.AddFieldConfig("sequel", &graphql.Field{Type: book, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		return fmt.Sprint(p.Source, " 2"), nil
	}})
	book.AddFieldConfig("laterSequel", &graphql.Field{Type: book, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
		return func() (interface{}, error) { return fmt.Sprint(p.Source, " 3"), nil }, nil
	}})
	fields := graphql.Fields{
		"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return books, nil
		}},
		"laterBook": &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) { return "later", nil }, nil
		}},
		"book": &graphql.Field{
			Type: book,
			Args: graphql.FieldConfigArgument{"title": &graphql.ArgumentConfig{Type: graphql.String}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Args["title"], nil
			},
		},
		"featured": &graphql.Field{
			Type: book,
			BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				log.add("featured: %d", len(calls))
				results := make([]graphql.BatchResult, len(calls))
				for i := range calls {
					results[i].Value = "featured"
				}
				return results
			},
		},
	}
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})
	config.Mutation = graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields})
	return mustSchema(t, config)
}

// unordered returns batches with the calls of each one sorted, and sorted.
func unordered(batches []string) []string {
	sorted := make([]string, len(batches))
	for i, b := range batches {
		field, calls, _ := strings.Cut(b, ": ")
		words := strings.Fields(calls)
		sort.Strings(words)
		sorted[i] = field + ": " + strings.Join(words, " ")
	}
	sort.Strings(sorted)
	return sorted
}

func dataJSON(t testing.TB, result *graphql.Result) string {
	t.Helper()
	data, err := json.Marshal(result.Data)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func errorList(result *graphql.Result) []string {
	var list []string
	for _, e := range result.Errors {
		list = append(list, fmt.Sprint(e.Message, " at ", e.Path))
	}
	return list
}

// A batch resolver is called once for the calls of its field at one level
// of the result, whatever the fields above them, and each call gets the
// result at its position.
func TestBatchResolve_OneCallForALevel(t *testing.T) {
	log := &batchLog{}
	cases := []struct {
		document    string
		wantData    string
		wantBatches []string
		wantErrors  []string
	}{
		{`{ books { title author { name } } }`,
			`{"books":[{"author":{"name":"author of dune"},"title":"dune"},{"author":{"name":"author of emma"},"title":"emma"},{"author":{"name":"author of ulysses"},"title":"ulysses"}]}`,
			[]string{"author: dune emma ulysses"}, nil},
		// Two fields, each its batch.
		{`{ books { publisher author { name } } }`,
			`{"books":[{"author":{"name":"author of dune"},"publisher":"publisher of dune in print"},{"author":{"name":"author of emma"},"publisher":"publisher of emma in print"},{"author":{"name":"author of ulysses"},"publisher":"publisher of ulysses in print"}]}`,
			[]string{"publisher: dune emma ulysses", "author: dune emma ulysses"}, nil},
		// The same field under aliases and under other fields of the level,
		// a field whose resolver returned a function included.
		{`{ a: book(title: "a") { author { name } writer: author { name } } laterBook { author { name } } b: book(title: "b") { author { name } } }`,
			`{"a":{"author":{"name":"author of a"},"writer":{"name":"author of a"}},"b":{"author":{"name":"author of b"}},"laterBook":{"author":{"name":"author of later"}}}`,
			[]string{"author: a a b later"}, nil},
		// The items of a list are a level below the list.
		{`{ books { author { name } } book(title: "a") { author { name } } }`,
			`{"book":{"author":{"name":"author of a"}},"books":[{"author":{"name":"author of dune"}},{"author":{"name":"author of emma"}},{"author":{"name":"author of ulysses"}}]}`,
			[]string{"author: a", "author: dune emma ulysses"}, nil},
		// Each call has its arguments.
		{`query Q($in: String) { a: book(title: "a") { publisher(in: "paper") } b: book(title: "b") { publisher(in: $in) other: publisher } }`,
			`{"a":{"publisher":"publisher of a in paper"},"b":{"other":"publisher of b in print","publisher":"publisher of b in variable"}}`,
			[]string{"publisher: a b b"}, nil},
		// A level after the other.
		{`{ book(title: "a") { author { name } sequel { author { name } laterSequel { author { name } } } } }`,
			`{"book":{"author":{"name":"author of a"},"sequel":{"author":{"name":"author of a 2"},"laterSequel":{"author":{"name":"author of a 2 3"}}}}}`,
			[]string{"author: a", "author: a 2", "author: a 2 3"}, nil},
		// At the root, and below what it returned.
		{`{ featured { title author { name } } }`,
			`{"featured":{"author":{"name":"author of featured"},"title":"featured"}}`,
			[]string{"featured: 1", "author: featured"}, nil},
		// The error of one call is the error of its field.
		{`{ a: book(title: "a") { author { name } } nobody: book(title: "nobody") { title author { name } } }`,
			`{"a":{"author":{"name":"author of a"}},"nobody":{"author":null,"title":"nobody"}}`,
			[]string{"author: a nobody"}, []string{"nobody has no author at [nobody author]"}},
		// The root fields of a mutation are complete one after the other.
		{`mutation { a: featured { author { name } } b: featured { author { name } } }`,
			`{"a":{"author":{"name":"author of featured"}},"b":{"author":{"name":"author of featured"}}}`,
			[]string{"featured: 1", "author: featured", "featured: 1", "author: featured"}, nil},
	}
	configs := map[string]graphql.SchemaConfig{
		"serial":     {},
		"concurrent": {Concurrency: graphql.ConcurrencyConfig{Resolvers: true}},
	}
	for name, config := range configs {
		schema := batchSchema(t, log, config)
		for _, c := range cases {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.document, VariableValues: map[string]interface{}{"in": "variable"}})
			if got := dataJSON(t, result); got != c.wantData {
				t.Errorf("%s, %s:\ndata %s\nwant %s", name, c.document, got, c.wantData)
			}
			batches, wantBatches := log.take(), c.wantBatches
			if name == "concurrent" {
				// The batches of a level are called at once, and the
				// calls join them as their parents are collected.
				batches, wantBatches = unordered(batches), unordered(wantBatches)
			}
			if !reflect.DeepEqual(batches, wantBatches) {
				t.Errorf("%s, %s:\nbatches %q\nwant    %q", name, c.document, batches, wantBatches)
			}
			if got := errorList(result); !reflect.DeepEqual(got, c.wantErrors) {
				t.Errorf("%s, %s: errors %q, want %q", name, c.document, got, c.wantErrors)
			}
		}
	}
}

// failingBatchSchema has batch fields that fail in the ways a batch
// resolver can.
func failingBatchSchema(t *testing.T, config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	batch := func(fieldType graphql.Output, resolve graphql.BatchResolveFn) *graphql.Field {
		return &graphql.Field{Type: fieldType, BatchResolve: resolve}
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"short": batch(graphql.String, func(calls []graphql.ResolveParams) []graphql.BatchResult {
			return make([]graphql.BatchResult, len(calls)-1)
		}),
		"none": batch(graphql.String, func([]graphql.ResolveParams) []graphql.BatchResult { return nil }),
		"panics": batch(graphql.String, func([]graphql.ResolveParams) []graphql.BatchResult {
			panic("panics panicked")
		}),
		"exits": batch(graphql.String, func([]graphql.ResolveParams) []graphql.BatchResult {
			runtime.Goexit()
			return nil
		}),
		"both": batch(graphql.String, func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i := range results {
				results[i] = graphql.BatchResult{Value: "value", Err: errors.New("both failed")}
			}
			return results
		}),
		"required": batch(graphql.NewNonNull(graphql.String), func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i, call := range calls {
				if call.Source == 2 {
					results[i].Err = errors.New("required failed")
				} else {
					results[i].Value = "required"
				}
			}
			return results
		}),
		"missing": batch(graphql.NewNonNull(graphql.String), func(calls []graphql.ResolveParams) []graphql.BatchResult {
			return make([]graphql.BatchResult, len(calls))
		}),
		"later": batch(graphql.String, func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i := range results {
				results[i].Value = func() (interface{}, error) { return "later", nil }
			}
			return results
		}),
		"fine": batch(graphql.String, func(calls []graphql.ResolveParams) []graphql.BatchResult {
			results := make([]graphql.BatchResult, len(calls))
			for i := range results {
				results[i].Value = "fine"
			}
			return results
		}),
	}})
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": &graphql.Field{Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
			return []int{1, 2}, nil
		}},
	}})
	return mustSchema(t, config)
}

// A batch resolver that returns another number of results than its calls,
// panics or ends its goroutine fails every call; the error of a call, or a
// null for a non-null field, fails that call as it would fail a resolver.
func TestBatchResolve_Failures(t *testing.T) {
	cases := []struct {
		document   string
		wantData   string
		wantErrors []string
		concurrent bool
	}{
		{`{ items { short fine } }`, `{"items":[{"fine":"fine","short":null},{"fine":"fine","short":null}]}`, []string{
			"graphql: BatchResolve of Item.short returned 1 results for 2 calls at [items 0 short]",
			"graphql: BatchResolve of Item.short returned 1 results for 2 calls at [items 1 short]",
		}, false},
		{`{ items { none } }`, `{"items":[{"none":null},{"none":null}]}`, []string{
			"graphql: BatchResolve of Item.none returned 0 results for 2 calls at [items 0 none]",
			"graphql: BatchResolve of Item.none returned 0 results for 2 calls at [items 1 none]",
		}, false},
		{`{ items { panics fine } }`, `{"items":[{"fine":"fine","panics":null},{"fine":"fine","panics":null}]}`, []string{
			"panics panicked at [items 0 panics]", "panics panicked at [items 1 panics]",
		}, false},
		{`{ items { both later } }`, `{"items":[{"both":"value","later":"later"},{"both":"value","later":"later"}]}`, []string{
			"both failed at [items 0 both]", "both failed at [items 1 both]",
		}, false},
		{`{ items { fine required } }`, `{"items":[{"fine":"fine","required":"required"},null]}`, []string{
			"required failed at [items 1 required]",
		}, false},
		{`{ items { missing } }`, `{"items":[null,null]}`, []string{
			"Cannot return null for non-nullable field Item.missing. at [items 0 missing]",
			"Cannot return null for non-nullable field Item.missing. at [items 1 missing]",
		}, false},
		// In a goroutine of its own; on the goroutine of the execution, a
		// resolver that ends it ends the execution.
		{`{ items { exits fine } }`, `{"items":[{"exits":null,"fine":"fine"},{"exits":null,"fine":"fine"}]}`, []string{
			"graphql: the resolver ended its goroutine without returning at [items 0 exits]",
			"graphql: the resolver ended its goroutine without returning at [items 1 exits]",
		}, true},
	}
	serial := failingBatchSchema(t, graphql.SchemaConfig{})
	concurrent := failingBatchSchema(t, graphql.SchemaConfig{Concurrency: graphql.ConcurrencyConfig{Resolvers: true, MaxPerRequest: 1, MaxTotal: 1}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, c := range cases {
		schemas := map[string]graphql.Schema{"concurrent": concurrent}
		if !c.concurrent {
			schemas["serial"] = serial
		}
		for name, schema := range schemas {
			// Twice, so that a place a failing batch kept would be missed.
			for run := 0; run < 2; run++ {
				result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.document, Context: ctx})
				if got := dataJSON(t, result); got != c.wantData {
					t.Errorf("%s, %s:\ndata %s\nwant %s", name, c.document, got, c.wantData)
				}
				if got := errorList(result); !reflect.DeepEqual(got, c.wantErrors) {
					t.Errorf("%s, %s:\nerrors %q\nwant   %q", name, c.document, got, c.wantErrors)
				}
			}
		}
	}
}

// With MaxBatch, a batch resolver receives at most that many calls at a
// time, and each call still gets its result.
func TestBatchResolve_MaxBatch(t *testing.T) {
	for _, limit := range []int{0, -1, 1, 3, 7, 8} {
		var mu sync.Mutex
		var sizes []int
		item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
			"double": &graphql.Field{
				Type:     graphql.Int,
				MaxBatch: limit,
				BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
					mu.Lock()
					sizes = append(sizes, len(calls))
					mu.Unlock()
					results := make([]graphql.BatchResult, len(calls))
					for i, call := range calls {
						results[i].Value = call.Source.(int) * 2
					}
					return results
				},
			},
		}})
		for name, config := range map[string]graphql.ConcurrencyConfig{"serial": {}, "concurrent": {Resolvers: true, MaxPerRequest: 2}} {
			schema := mustSchema(t, graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"items": &graphql.Field{Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return []int{1, 2, 3, 4, 5, 6, 7}, nil
					}},
				}}),
				Concurrency: config,
			})
			sizes = nil
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { double } }`})
			if len(result.Errors) > 0 {
				t.Fatal(result.Errors)
			}
			want := `{"items":[{"double":2},{"double":4},{"double":6},{"double":8},{"double":10},{"double":12},{"double":14}]}`
			if got := dataJSON(t, result); got != want {
				t.Errorf("MaxBatch %d, %s: data %s", limit, name, got)
			}
			wantSizes := map[int][]int{0: {7}, -1: {7}, 1: {1, 1, 1, 1, 1, 1, 1}, 3: {1, 3, 3}, 7: {7}, 8: {7}}[limit]
			sort.Ints(sizes)
			if !reflect.DeepEqual(sizes, wantSizes) {
				t.Errorf("MaxBatch %d, %s: batches of %v, want %v", limit, name, sizes, wantSizes)
			}
		}
	}
}

// With concurrency, the batches of a level, and the parts of a batch that
// MaxBatch divides, are called at once, within the limits; without it, on
// the goroutine of the execution.
func TestBatchResolve_Concurrency(t *testing.T) {
	build := func(m *meeting, want int, where *sync.Map, config graphql.ConcurrencyConfig, setting graphql.FieldConcurrency) graphql.Schema {
		batch := func(max int) *graphql.Field {
			return &graphql.Field{
				Type:        graphql.String,
				MaxBatch:    max,
				Concurrency: setting,
				BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
					where.Store(goroutine(), true)
					err := m.wait(want)
					results := make([]graphql.BatchResult, len(calls))
					for i := range results {
						results[i] = graphql.BatchResult{Value: "v", Err: err}
					}
					return results
				},
			}
		}
		item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
			"a": batch(0), "b": batch(0), "divided": batch(1),
		}})
		return mustSchema(t, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"items": &graphql.Field{
					Type:        graphql.NewList(item),
					Concurrency: graphql.FieldConcurrencyOff,
					Resolve: func(graphql.ResolveParams) (interface{}, error) {
						where.Store(goroutine(), true)
						return []int{1, 2}, nil
					},
				},
			}}),
			Concurrency: config,
		})
	}
	cases := []struct {
		name       string
		config     graphql.ConcurrencyConfig
		setting    graphql.FieldConcurrency
		request    int
		want       int
		goroutines int
	}{
		{"off", graphql.ConcurrencyConfig{}, graphql.FieldConcurrencyDefault, 0, 1, 1},
		{"the schema", graphql.ConcurrencyConfig{Resolvers: true}, graphql.FieldConcurrencyDefault, 0, 4, 5},
		{"the field", graphql.ConcurrencyConfig{}, graphql.FieldConcurrencyOn, 0, 4, 5},
		{"the field is off", graphql.ConcurrencyConfig{Resolvers: true}, graphql.FieldConcurrencyOff, 0, 1, 1},
		{"within the limit of the schema", graphql.ConcurrencyConfig{Resolvers: true, MaxPerRequest: 2}, graphql.FieldConcurrencyDefault, 0, 2, 5},
		{"within the limit of the request", graphql.ConcurrencyConfig{Resolvers: true}, graphql.FieldConcurrencyDefault, 3, 3, 5},
		{"within the total", graphql.ConcurrencyConfig{Resolvers: true, MaxTotal: 2}, graphql.FieldConcurrencyDefault, 0, 2, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newMeeting()
			where := &sync.Map{}
			schema := build(m, c.want, where, c.config, c.setting)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { a b divided } }`, MaxConcurrency: c.request})
			if len(result.Errors) > 0 {
				t.Fatal(result.Errors)
			}
			if got := m.mostAtOnce(); got != c.want {
				t.Errorf("%d batch resolvers ran at once, want %d", got, c.want)
			}
			goroutines := 0
			where.Range(func(interface{}, interface{}) bool { goroutines++; return true })
			if goroutines != c.goroutines {
				t.Errorf("the resolvers ran on %d goroutines, want %d", goroutines, c.goroutines)
			}
		})
	}
}

// Field middleware runs for each call of a batch field, before the call
// joins its batch: it may change the call, or answer in its place.
func TestBatchResolve_FieldMiddleware(t *testing.T) {
	log := &batchLog{}
	middleware := func(parent *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.Name != "publisher" && field.Name != "author" {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			switch p.Source {
			case "forbidden":
				return nil, errors.New("forbidden")
			case "cached":
				return "from the middleware", nil
			}
			if field.Name == "publisher" {
				p.Args["in"] = "middleware"
			}
			return next(p)
		}, nil
	}
	schema := batchSchema(t, log, graphql.SchemaConfig{FieldMiddleware: []graphql.FieldMiddleware{middleware}})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		a: book(title: "a") { publisher author { name } }
		forbidden: book(title: "forbidden") { publisher author { name } }
		cached: book(title: "cached") { publisher }
		b: book(title: "b") { publisher }
	}`})
	want := `{"a":{"author":{"name":"author of a"},"publisher":"publisher of a in middleware"},"b":{"publisher":"publisher of b in middleware"},"cached":{"publisher":"from the middleware"},"forbidden":{"author":null,"publisher":null}}`
	if got := dataJSON(t, result); got != want {
		t.Errorf("data %s\nwant %s", got, want)
	}
	wantErrors := []string{"forbidden at [forbidden publisher]", "forbidden at [forbidden author]"}
	if got := errorList(result); !reflect.DeepEqual(got, wantErrors) {
		t.Errorf("errors %q, want %q", got, wantErrors)
	}
	wantBatches := []string{"publisher: a b", "author: a"}
	if got := log.take(); !reflect.DeepEqual(got, wantBatches) {
		t.Errorf("batches %q, want %q", got, wantBatches)
	}
}

// The hooks of a batch field run for each call: the start when the call
// joins its batch, with the context the sub-fields see, and the finish
// when its result is collected, with the value and the error of the call.
func TestBatchResolve_ExtensionHooks(t *testing.T) {
	ext := &hookExtension{where: map[string]bool{}}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{}})
	item.AddFieldConfig("seen", &graphql.Field{
		Type:    graphql.String,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Context.Value(hookKey{}), nil },
	})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"loaded": &graphql.Field{
				Type: item,
				Args: graphql.FieldConfigArgument{"fail": &graphql.ArgumentConfig{Type: graphql.Boolean}},
				BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
					results := make([]graphql.BatchResult, len(calls))
					for i, call := range calls {
						if call.Args["fail"] == true {
							results[i].Err = errors.New("loaded failed")
						} else {
							results[i].Value = fmt.Sprint("item for ", call.Context.Value(hookKey{}))
						}
					}
					return results
				},
			},
		}}),
		Extensions: []graphql.Extension{ext},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ loaded { seen } failed: loaded(fail: true) { seen } }`})
	want := `{"failed":null,"loaded":{"seen":"/loaded/seen"}}`
	if got := dataJSON(t, result); got != want {
		t.Errorf("data %s\nwant %s", got, want)
	}
	wantEvents := []string{
		"loaded finished with item for /loaded, <nil>",
		"seen finished with /loaded/seen, <nil>",
		"loaded finished with <nil>, loaded failed",
		"execution finished",
	}
	if !reflect.DeepEqual(ext.events, wantEvents) {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(ext.events, "\n"), strings.Join(wantEvents, "\n"))
	}
}

// A context that ends while a batch resolver runs in its goroutine ends the
// request with the error of the context.
func TestBatchResolve_ContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"slow": &graphql.Field{
				Type: graphql.String,
				BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
					cancel()
					<-release
					return make([]graphql.BatchResult, len(calls))
				},
			},
		}}),
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
	})
	finished := make(chan *graphql.Result, 1)
	go func() {
		finished <- graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow other: slow }`, Context: ctx})
	}()
	select {
	case result := <-finished:
		// One error for the request when Do returns as the context ends,
		// or one for each call when the execution ended first.
		got := errorList(result)
		requestError := []string{"context canceled at []"}
		callErrors := []string{"context canceled at [slow]", "context canceled at [other]"}
		if !reflect.DeepEqual(got, requestError) && !reflect.DeepEqual(unordered(got), unordered(callErrors)) {
			t.Errorf("errors %q, want %q or %q", got, requestError, callErrors)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request did not end with its context")
	}
}

// A field has a resolver or a batch resolver, not both.
func TestBatchResolve_WithResolveIsAnError(t *testing.T) {
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"both": &graphql.Field{
				Type:         graphql.String,
				Resolve:      func(graphql.ResolveParams) (interface{}, error) { return nil, nil },
				BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult { return nil },
			},
		}}),
	})
	want := "Query.both has both Resolve and BatchResolve; a field has one or the other"
	if err == nil || err.Error() != want {
		t.Errorf("NewSchema returned %v, want %q", err, want)
	}
}

// BenchmarkBatchResolve loads the author of each of twenty books, which
// takes a millisecond for one author or for all of them, with a resolver
// and with a batch resolver.
func BenchmarkBatchResolve(b *testing.B) {
	books := make([]int, 20)
	build := func(author *graphql.Field) graphql.Schema {
		book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{"author": author}})
		return mustSchema(b, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return books, nil
				}},
			}}),
		})
	}
	schemas := map[string]graphql.Schema{
		"resolve": build(&graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
			time.Sleep(time.Millisecond)
			return "author", nil
		}}),
		"batch": build(&graphql.Field{Type: graphql.String, BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			time.Sleep(time.Millisecond)
			results := make([]graphql.BatchResult, len(calls))
			for i := range results {
				results[i].Value = "author"
			}
			return results
		}}),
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

// Field middleware may use what next returns for a batch field in ways the
// executor does not expect: return it from a function, call next in a
// goroutine, keep it and return it again, or change the path of the call.
// Each call still resolves to its result, and the request ends.
func TestBatchResolve_FieldMiddlewareUses(t *testing.T) {
	type answer struct {
		value interface{}
		err   error
	}
	uses := map[string]func(next graphql.FieldResolveFn) graphql.FieldResolveFn{
		"from a function": func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
			return func(p graphql.ResolveParams) (interface{}, error) {
				return func() (interface{}, error) { return next(p) }, nil
			}
		},
		"from a goroutine": func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
			return func(p graphql.ResolveParams) (interface{}, error) {
				answered := make(chan answer, 1)
				go func() {
					value, err := next(p)
					answered <- answer{value, err}
				}()
				return func() (interface{}, error) {
					a := <-answered
					return a.value, a.err
				}, nil
			}
		},
		"kept and returned again": func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
			kept := map[interface{}]answer{}
			return func(p graphql.ResolveParams) (interface{}, error) {
				if _, ok := kept[p.Source]; !ok {
					value, err := next(p)
					kept[p.Source] = answer{value, err}
				}
				return kept[p.Source].value, kept[p.Source].err
			}
		},
		"with another path": func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
			return func(p graphql.ResolveParams) (interface{}, error) {
				p.Info.Path = &graphql.ResponsePath{Key: "elsewhere"}
				return next(p)
			}
		},
	}
	const document = `{ books { author { name } again: author { name } } nobody: book(title: "nobody") { author { name } } }`
	const want = `{"books":[` +
		`{"again":{"name":"author of dune"},"author":{"name":"author of dune"}},` +
		`{"again":{"name":"author of emma"},"author":{"name":"author of emma"}},` +
		`{"again":{"name":"author of ulysses"},"author":{"name":"author of ulysses"}}],` +
		`"nobody":{"author":null}}`
	for name, use := range uses {
		for _, concurrency := range []graphql.ConcurrencyConfig{{}, {Resolvers: true}} {
			log := &batchLog{}
			middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
				if field.Name != "author" {
					return next, nil
				}
				return use(next), nil
			}
			schema := batchSchema(t, log, graphql.SchemaConfig{
				FieldMiddleware: []graphql.FieldMiddleware{middleware},
				Concurrency:     concurrency,
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: document, Context: ctx})
			cancel()
			if got := dataJSON(t, result); got != want {
				t.Errorf("%s, %+v:\ndata %s\nwant %s", name, concurrency, got, want)
			}
			if got, want := errorList(result), []string{"nobody has no author at [nobody author]"}; !reflect.DeepEqual(got, want) {
				t.Errorf("%s, %+v: errors %q, want %q", name, concurrency, got, want)
			}
			// A call made in time is in the batch of its level, whatever
			// the middleware did to it; a call made late is alone, or,
			// from a goroutine, in the batch the executor was filling.
			batches := unordered(log.take())
			wantBatches := []string{"author: dune dune emma emma ulysses ulysses", "author: nobody"}
			switch name {
			case "from a function":
				wantBatches = []string{"author: dune", "author: dune", "author: emma", "author: emma", "author: nobody", "author: ulysses", "author: ulysses"}
			case "kept and returned again":
				wantBatches = []string{"author: dune emma ulysses", "author: nobody"}
			case "from a goroutine":
				// Every call is in one batch, whichever.
				var calls []string
				for _, b := range batches {
					calls = append(calls, strings.Fields(strings.TrimPrefix(b, "author: "))...)
				}
				sort.Strings(calls)
				batches = []string{"author: " + strings.Join(calls, " ")}
				wantBatches = []string{"author: dune dune emma emma nobody ulysses ulysses"}
			}
			if !reflect.DeepEqual(batches, wantBatches) {
				t.Errorf("%s, %+v:\nbatches %q\nwant    %q", name, concurrency, batches, wantBatches)
			}
		}
	}
}

// A field with a batch resolver added to a type with AddFieldConfig, after
// the type was created, goes through the field middleware of the schema,
// and the finish hook of an extension is called for a call that the
// middleware answered.
func TestBatchResolve_FieldAddedWithAddFieldConfig(t *testing.T) {
	ext := &hookExtension{where: map[string]bool{}, failOn: "late finished with <nil>, not for 2"}
	var wrapped []string
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		wrapped = append(wrapped, field.Name)
		return func(p graphql.ResolveParams) (interface{}, error) {
			if p.Source == 2 {
				return nil, errors.New("not for 2")
			}
			return next(p)
		}, nil
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"id": &graphql.Field{Type: graphql.Int, Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil }},
	}})
	var batches []int
	item.AddFieldConfig("late", &graphql.Field{
		Type: graphql.String,
		BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
			batches = append(batches, len(calls))
			results := make([]graphql.BatchResult, len(calls))
			for i, call := range calls {
				results[i].Value = fmt.Sprint("late ", call.Source)
			}
			return results
		},
	})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"items": &graphql.Field{Type: graphql.NewList(item), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []int{1, 2, 3}, nil
			}},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{middleware},
		Extensions:      []graphql.Extension{ext},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { late } }`})
	want := `{"items":[{"late":"late 1"},{"late":null},{"late":"late 3"}]}`
	if got := dataJSON(t, result); got != want {
		t.Errorf("data %s\nwant %s", got, want)
	}
	if got, want := errorList(result), []string{"hooks.ResolveFieldFinishFunc: the hook of late failed at []", "not for 2 at [items 1 late]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors %q, want %q", got, want)
	}
	if !reflect.DeepEqual(batches, []int{2}) {
		t.Errorf("batches of %v calls, want one of 2", batches)
	}
	if !slices.Contains(wrapped, "late") {
		t.Errorf("the middleware wrapped %v, want late among them", wrapped)
	}
	for _, event := range []string{"late finished with late 1, <nil>", "late finished with <nil>, not for 2", "late finished with late 3, <nil>"} {
		if !ext.recorded(event) {
			t.Errorf("no event %q in %q", event, ext.events)
		}
	}
}

// endingContext is a context that a test ends, and whose Done is never
// ready, so that the request goes on to its end and shows what the
// execution does once the context has ended.
type endingContext struct {
	context.Context
	ended atomic.Bool
}

func (c *endingContext) Done() <-chan struct{} { return nil }

func (c *endingContext) Err() error {
	if c.ended.Load() {
		return context.Canceled
	}
	return nil
}

// A batch resolver is not called once the context of the request has
// ended, on the goroutine of the execution or after a part of its batch
// waited for a place: the calls it would have received fail with the error
// of the context.
func TestBatchResolve_NotCalledAfterTheContextEnds(t *testing.T) {
	cases := map[string]graphql.ConcurrencyConfig{
		"on the goroutine of the execution": {},
		"waiting for a place":               {Resolvers: true, MaxPerRequest: 1},
		"without a limit for the request":   {Resolvers: true, MaxPerRequest: -1, MaxTotal: 1},
	}
	for name, config := range cases {
		ctx := &endingContext{Context: context.Background()}
		var calls atomic.Int32
		item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
			"batched": &graphql.Field{
				Type:     graphql.String,
				MaxBatch: 1,
				BatchResolve: func(batch []graphql.ResolveParams) []graphql.BatchResult {
					calls.Add(1)
					ctx.ended.Store(true)
					return []graphql.BatchResult{{Value: "resolved"}}
				},
			},
		}})
		schema := mustSchema(t, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"items": &graphql.Field{
					Type:        graphql.NewList(item),
					Concurrency: graphql.FieldConcurrencyOff,
					Resolve:     func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2, 3}, nil },
				},
			}}),
			Concurrency: config,
		})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { batched } }`, Context: ctx})
		if got := calls.Load(); got != 1 {
			t.Errorf("%s: the batch resolver was called %d times, want once", name, got)
		}
		want := `{"items":[{"batched":"resolved"},{"batched":null},{"batched":null}]}`
		if got := dataJSON(t, result); got != want {
			t.Errorf("%s:\ndata %s\nwant %s", name, got, want)
		}
		wantErrors := []string{"context canceled at [items 1 batched]", "context canceled at [items 2 batched]"}
		if got := errorList(result); !reflect.DeepEqual(got, wantErrors) {
			t.Errorf("%s: errors %q, want %q", name, got, wantErrors)
		}
	}
}

// What a batch resolver returned reaches the executor through a function
// that field middleware returned as it would reach it directly: a value
// that is a function is called, and a panic fails the field.
func TestBatchResolve_ResultsThroughAFunction(t *testing.T) {
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.BatchResolve == nil {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			// The call is made in time and its result returned late.
			placeholder, err := next(p)
			return func() (interface{}, error) { return placeholder, err }, nil
		}, nil
	}
	for _, concurrency := range []graphql.ConcurrencyConfig{{}, {Resolvers: true}} {
		schema := failingBatchSchema(t, graphql.SchemaConfig{
			FieldMiddleware: []graphql.FieldMiddleware{middleware},
			Concurrency:     concurrency,
		})
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { later panics both fine } }`})
		want := `{"items":[{"both":null,"fine":"fine","later":"later","panics":null},{"both":null,"fine":"fine","later":"later","panics":null}]}`
		if got := dataJSON(t, result); got != want {
			t.Errorf("%+v:\ndata %s\nwant %s", concurrency, got, want)
		}
		wantErrors := []string{
			"panics panicked at [items 0 panics]", "both failed at [items 0 both]",
			"panics panicked at [items 1 panics]", "both failed at [items 1 both]",
		}
		if got := errorList(result); !reflect.DeepEqual(got, wantErrors) {
			t.Errorf("%+v:\nerrors %q\nwant   %q", concurrency, got, wantErrors)
		}
	}
}

// A context that ends while the execution waits, in a function that field
// middleware returned, for a batch resolver running in its goroutine ends
// the request with the error of the context. Do returns it whatever the
// execution does then, so this only runs that wait: without it the
// execution would stay blocked after the request, with nothing to show it.
func TestBatchResolve_ContextEndsWaitingThroughAFunction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.BatchResolve == nil {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			placeholder, err := next(p)
			return func() (interface{}, error) { return placeholder, err }, nil
		}, nil
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"slow": &graphql.Field{
				Type: graphql.String,
				BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
					cancel()
					<-release
					return make([]graphql.BatchResult, len(calls))
				},
			},
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{middleware},
		Concurrency:     graphql.ConcurrencyConfig{Resolvers: true},
	})
	finished := make(chan *graphql.Result, 1)
	go func() {
		finished <- graphql.Do(graphql.Params{Schema: schema, RequestString: `{ slow }`, Context: ctx})
	}()
	select {
	case result := <-finished:
		if len(result.Errors) != 1 || result.Errors[0].Message != context.Canceled.Error() {
			t.Errorf("errors %v, want the context's", result.Errors)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request did not end with its context")
	}
}

// A call that field middleware makes while the executor resolves another
// batch field does not join that field's level or take its concurrency: it
// is resolved alone, on the goroutine of the execution.
func TestBatchResolve_LateCallKeepsItsOwnConcurrency(t *testing.T) {
	type answer struct {
		value interface{}
		err   error
	}
	var executor, ranOn string
	otherReached, lateCalled := make(chan struct{}), make(chan struct{})
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		switch field.Name {
		case "late":
			return func(p graphql.ResolveParams) (interface{}, error) {
				answered := make(chan answer, 1)
				go func() {
					<-otherReached
					value, err := next(p)
					answered <- answer{value, err}
					close(lateCalled)
				}()
				return func() (interface{}, error) {
					a := <-answered
					return a.value, a.err
				}, nil
			}, nil
		case "other":
			return func(p graphql.ResolveParams) (interface{}, error) {
				close(otherReached)
				<-lateCalled
				return next(p)
			}, nil
		}
		return next, nil
	}
	batch := func(setting graphql.FieldConcurrency, ran *string) *graphql.Field {
		return &graphql.Field{
			Type:        graphql.String,
			Concurrency: setting,
			BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				if ran != nil {
					*ran = goroutine()
				}
				results := make([]graphql.BatchResult, len(calls))
				for i := range results {
					results[i].Value = "v"
				}
				return results
			},
		}
	}
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"late": batch(graphql.FieldConcurrencyOff, &ranOn),
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"inner": &graphql.Field{Type: inner, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				executor = goroutine()
				return 1, nil
			}},
			"other": batch(graphql.FieldConcurrencyOn, nil),
		}}),
		FieldMiddleware: []graphql.FieldMiddleware{middleware},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ inner { late } other }`, Context: ctx})
	if got, want := dataJSON(t, result), `{"inner":{"late":"v"},"other":"v"}`; got != want || len(result.Errors) > 0 {
		t.Fatalf("data %s, errors %v; want %s", got, result.Errors, want)
	}
	if ranOn != executor {
		t.Errorf("the batch resolver of a field that is not concurrent ran on goroutine %s, the execution on %s", ranOn, executor)
	}
}

// Calls that field middleware makes once it has returned are resolved
// alone, even when they are of one field and one level and are all made
// before the result of any of them is waited for.
func TestBatchResolve_LateCallsAreResolvedAlone(t *testing.T) {
	type answer struct {
		value interface{}
		err   error
	}
	log := &batchLog{}
	start := make(chan struct{})
	var once sync.Once
	var called sync.WaitGroup
	called.Add(2)
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.Name != "author" {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			answered := make(chan answer, 1)
			go func() {
				<-start
				value, err := next(p)
				called.Done()
				called.Wait()
				answered <- answer{value, err}
			}()
			return func() (interface{}, error) {
				// The first function the executor calls: both calls of
				// the middleware have returned by then.
				once.Do(func() { close(start) })
				a := <-answered
				return a.value, a.err
			}, nil
		}, nil
	}
	schema := batchSchema(t, log, graphql.SchemaConfig{FieldMiddleware: []graphql.FieldMiddleware{middleware}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ a: book(title: "a") { author { name } } b: book(title: "b") { author { name } } }`,
		Context:       ctx,
	})
	want := `{"a":{"author":{"name":"author of a"}},"b":{"author":{"name":"author of b"}}}`
	if got := dataJSON(t, result); got != want || len(result.Errors) > 0 {
		t.Fatalf("data %s, errors %v; want %s", got, result.Errors, want)
	}
	if got, want := unordered(log.take()), []string{"author: a", "author: b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("batches %q, want %q", got, want)
	}
}

// A ResolveParams that field middleware kept from a request whose context
// has ended, and passes to next in another request, is resolved for that
// request: the context that ended is not the one that counts.
func TestBatchResolve_KeptParamsInALaterRequest(t *testing.T) {
	log := &batchLog{}
	kept := map[interface{}]graphql.ResolveParams{}
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.Name != "author" {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			if _, ok := kept[p.Source]; !ok {
				kept[p.Source] = p
			}
			return next(kept[p.Source])
		}, nil
	}
	schema := batchSchema(t, log, graphql.SchemaConfig{FieldMiddleware: []graphql.FieldMiddleware{middleware}})
	const document = `{ books { author { name } } }`
	want := `{"books":[{"author":{"name":"author of dune"}},{"author":{"name":"author of emma"}},{"author":{"name":"author of ulysses"}}]}`
	first, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, ctx := range []context.Context{first, context.Background()} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: document, Context: ctx})
		if got := dataJSON(t, result); got != want || len(result.Errors) > 0 {
			t.Errorf("data %s, errors %v; want %s", got, result.Errors, want)
		}
		cancel()
	}
}

// A call that field middleware makes late, once the context of the request
// has ended, does not call the batch resolver: the call fails with the
// error of the context.
func TestBatchResolve_LateCallAfterTheContextEnds(t *testing.T) {
	log := &batchLog{}
	ctx := &endingContext{Context: context.Background()}
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.Name != "author" {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			return func() (interface{}, error) {
				ctx.ended.Store(true)
				return next(p)
			}, nil
		}, nil
	}
	schema := batchSchema(t, log, graphql.SchemaConfig{FieldMiddleware: []graphql.FieldMiddleware{middleware}})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ book(title: "a") { author { name } } }`, Context: ctx})
	if got := log.take(); len(got) != 0 {
		t.Errorf("batch resolvers called after the context ended: %q", got)
	}
	if got, want := dataJSON(t, result), `{"book":{"author":null}}`; got != want {
		t.Errorf("data %s, want %s", got, want)
	}
	if got, want := errorList(result), []string{"context canceled at [book author]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors %q, want %q", got, want)
	}
}

// When middleware reuses a retained batchCall across requests and a canceled
// request waits on it first, the batch stays uncalled so a later active
// request still invokes BatchResolve and receives its result.
func TestBatchResolve_RetainedCallAfterCanceledWaiter(t *testing.T) {
	log := &batchLog{}
	canceled := &endingContext{Context: context.Background()}
	var saved interface{}
	var saveErr error
	middleware := func(_ *graphql.Object, field *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		if field.Name != "author" {
			return next, nil
		}
		return func(p graphql.ResolveParams) (interface{}, error) {
			if saved == nil {
				// Return a thunk that creates the late batchCall and ends
				// the first request's context before the executor waits on it.
				return func() (interface{}, error) {
					saved, saveErr = next(p)
					canceled.ended.Store(true)
					return saved, saveErr
				}, nil
			}
			return saved, saveErr
		}, nil
	}
	schema := batchSchema(t, log, graphql.SchemaConfig{FieldMiddleware: []graphql.FieldMiddleware{middleware}})

	first := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ book(title: "a") { author { name } } }`, Context: canceled})
	if saved == nil || saveErr != nil {
		t.Fatalf("saved = %v, %v; want a retained batchCall", saved, saveErr)
	}
	if got := log.take(); len(got) != 0 {
		t.Fatalf("batch resolvers called for canceled waiter: %q", got)
	}
	if got, want := errorList(first), []string{"context canceled at [book author]"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first errors %q, want %q", got, want)
	}

	second := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ book(title: "a") { author { name } } }`})
	if got, want := log.take(), []string{"author: a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("second calls %q, want %q", got, want)
	}
	if got, want := dataJSON(t, second), `{"book":{"author":{"name":"author of a"}}}`; got != want {
		t.Errorf("second data %s, want %s", got, want)
	}
	if len(second.Errors) != 0 {
		t.Errorf("second errors %v, want none", second.Errors)
	}
}

// A batch resolver that appends to the calls it receives does not change the
// calls of the next part of a batch that MaxBatch divides.
func TestBatchResolve_AppendsToItsCalls(t *testing.T) {
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"title": &graphql.Field{
			Type:     graphql.String,
			MaxBatch: 1,
			BatchResolve: func(calls []graphql.ResolveParams) []graphql.BatchResult {
				results := make([]graphql.BatchResult, len(calls))
				for i, call := range calls {
					results[i].Value = call.Source
				}
				_ = append(calls, graphql.ResolveParams{Source: "intruder"})
				return results
			},
		},
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: graphql.NewList(book), Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return []string{"dune", "emma"}, nil
			}},
		}}),
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { title } }`})
	if got := dataJSON(t, result); got != `{"books":[{"title":"dune"},{"title":"emma"}]}` || len(result.Errors) > 0 {
		t.Errorf("data = %s, %v", got, result.Errors)
	}
}
