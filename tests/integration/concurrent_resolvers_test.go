package integration_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
)

// meeting counts the resolvers that are inside it at once.
type meeting struct {
	mu      sync.Mutex
	arrived *sync.Cond
	inside  int
	most    int
}

func newMeeting() *meeting {
	m := &meeting{}
	m.arrived = sync.NewCond(&m.mu)
	return m
}

// wait blocks until want resolvers are inside at once, and fails after a
// while when they never are, as resolvers that run one after the other.
func (m *meeting) wait(want int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inside++
	m.most = max(m.most, m.inside)
	m.arrived.Broadcast()
	defer func() { m.inside-- }()
	timeout := time.AfterFunc(2*time.Second, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.arrived.Broadcast()
	})
	defer timeout.Stop()
	deadline := time.Now().Add(2 * time.Second)
	for m.most < want {
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%d resolvers ran at once, want %d", m.most, want)
		}
		m.arrived.Wait()
	}
	return nil
}

// forget starts the count again, once no resolver is inside.
func (m *meeting) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.most = 0
}

func (m *meeting) mostAtOnce() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.most
}

// goroutine identifies the calling goroutine.
func goroutine() string {
	stack := make([]byte, 64)
	stack = stack[:runtime.Stack(stack, false)]
	return strings.Fields(string(stack))[1]
}

func mustSchema(t testing.TB, config graphql.SchemaConfig) graphql.Schema {
	t.Helper()
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func together(m *meeting, want int) *graphql.Field {
	return &graphql.Field{
		Type: graphql.String,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Info.FieldName, m.wait(want)
		},
	}
}

func TestConcurrency_SiblingFieldsRunAtOnce(t *testing.T) {
	m := newMeeting()
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"a": together(m, 3), "b": together(m, 3), "c": together(m, 3),
		}}),
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a b c }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	want := map[string]interface{}{"a": "a", "b": "b", "c": "c"}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data %v, want %v", result.Data, want)
	}
}

// Without the option, resolvers run one after the other on one goroutine.
func TestConcurrency_IsOffByDefault(t *testing.T) {
	var goroutines []string
	field := &graphql.Field{
		Type: graphql.String,
		Resolve: func(graphql.ResolveParams) (interface{}, error) {
			goroutines = append(goroutines, goroutine())
			return "v", nil
		},
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": field, "b": field, "c": field}}),
	})
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a b c }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if len(goroutines) != 3 || goroutines[0] != goroutines[1] || goroutines[1] != goroutines[2] {
		t.Errorf("resolvers ran on goroutines %v, want one for the three", goroutines)
	}
}

// The fields of every item of a list run at once, each below a value that
// came from a concurrent resolver.
func TestConcurrency_FieldsOfListItemsRunAtOnce(t *testing.T) {
	m := newMeeting()
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"author": together(m, 4),
	}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{
				Type:    graphql.NewList(book),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return []int{1, 2, 3, 4}, nil },
			},
		}}),
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { author } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	item := map[string]interface{}{"author": "author"}
	want := map[string]interface{}{"books": []interface{}{item, item, item, item}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data %v, want %v", result.Data, want)
	}
}

// Field.Concurrency turns one field on in a schema that is off, and off in a
// schema that is on; fields served by the default resolver follow only the
// first.
func TestConcurrency_FieldSetting(t *testing.T) {
	type row struct {
		Name string `json:"name"`
	}
	var executor string
	var ran sync.Map
	record := func(p graphql.ResolveParams) (interface{}, error) {
		ran.Store(p.Info.FieldName, goroutine())
		return "v", nil
	}
	build := func(resolvers bool) graphql.Schema {
		rowType := graphql.NewObject(graphql.ObjectConfig{Name: "Row", Fields: graphql.Fields{
			"name": &graphql.Field{Type: graphql.String},
		}})
		return mustSchema(t, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"here": &graphql.Field{
					Type:        graphql.String,
					Concurrency: graphql.FieldConcurrencyOff,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						executor = goroutine()
						return "v", nil
					},
				},
				"on":      &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOn, Resolve: record},
				"off":     &graphql.Field{Type: graphql.String, Concurrency: graphql.FieldConcurrencyOff, Resolve: record},
				"follows": &graphql.Field{Type: graphql.String, Resolve: record},
				"row": &graphql.Field{
					Type:        rowType,
					Concurrency: graphql.FieldConcurrencyOff,
					Resolve:     func(graphql.ResolveParams) (interface{}, error) { return row{Name: "r"}, nil },
				},
			}}),
			Concurrency: graphql.ConcurrencyConfig{Resolvers: resolvers},
		})
	}
	for _, resolvers := range []bool{false, true} {
		result := graphql.Do(graphql.Params{Schema: build(resolvers), RequestString: `{ here on off follows row { name } }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
		for field, wantElsewhere := range map[string]bool{"on": true, "off": false, "follows": resolvers} {
			where, _ := ran.Load(field)
			if elsewhere := where != executor; elsewhere != wantElsewhere {
				t.Errorf("Resolvers %v: %q ran in a goroutine of its own: %v, want %v", resolvers, field, elsewhere, wantElsewhere)
			}
		}
		if name := result.Data.(map[string]interface{})["row"].(map[string]interface{})["name"]; name != "r" {
			t.Errorf("Resolvers %v: row.name = %v, want r", resolvers, name)
		}
	}
}

func TestConcurrency_Limits(t *testing.T) {
	const fields = 8
	// Each resolver waits until as many as the limit allows are running,
	// so the test fails when fewer run at once, and when more do.
	build := func(m *meeting, config graphql.ConcurrencyConfig, want int) graphql.Schema {
		queryFields := graphql.Fields{}
		for i := 0; i < fields; i++ {
			queryFields[fmt.Sprintf("f%d", i)] = &graphql.Field{
				Type: graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return "v", m.wait(want)
				},
			}
		}
		config.Resolvers = true
		return mustSchema(t, graphql.SchemaConfig{
			Query:       graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: queryFields}),
			Concurrency: config,
		})
	}
	const document = `{ f0 f1 f2 f3 f4 f5 f6 f7 }`
	cases := []struct {
		name     string
		config   graphql.ConcurrencyConfig
		request  int
		requests int
		want     int
	}{
		{"the default allows them all", graphql.ConcurrencyConfig{}, 0, 1, fields},
		{"per request", graphql.ConcurrencyConfig{MaxPerRequest: 2}, 0, 1, 2},
		{"per request, one", graphql.ConcurrencyConfig{MaxPerRequest: 1}, 0, 1, 1},
		{"the request raises it", graphql.ConcurrencyConfig{MaxPerRequest: 2}, 5, 1, 5},
		{"the request lowers it", graphql.ConcurrencyConfig{}, 3, 1, 3},
		{"the request removes it", graphql.ConcurrencyConfig{MaxPerRequest: 2}, -1, 1, fields},
		{"no limit", graphql.ConcurrencyConfig{MaxPerRequest: -1, MaxTotal: -1}, 0, 1, fields},
		{"each request has its own", graphql.ConcurrencyConfig{MaxPerRequest: 2}, 0, 3, 6},
		{"total across requests", graphql.ConcurrencyConfig{MaxTotal: 3}, 0, 3, 3},
		{"total and per request", graphql.ConcurrencyConfig{MaxPerRequest: 2, MaxTotal: 3}, 0, 3, 3},
		{"the request does not replace the total", graphql.ConcurrencyConfig{MaxTotal: 3}, -1, 2, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newMeeting()
			schema := build(m, c.config, c.want)
			var wg sync.WaitGroup
			for i := 0; i < c.requests; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					// A copy of the schema shares its limit.
					copied := schema
					result := graphql.Do(graphql.Params{Schema: copied, RequestString: document, MaxConcurrency: c.request})
					if len(result.Errors) > 0 {
						t.Error(result.Errors)
					}
				}()
			}
			wg.Wait()
			if got := m.mostAtOnce(); got != c.want {
				t.Errorf("%d resolvers ran at once, want %d", got, c.want)
			}
		})
	}
}

// concurrencyCases builds a schema whose resolvers succeed and fail in the
// ways a resolver can, with or without concurrency.
func concurrencyCases(t *testing.T, config graphql.ConcurrencyConfig) graphql.Schema {
	t.Helper()
	value := func(fieldType graphql.Output, v interface{}, err error) *graphql.Field {
		return &graphql.Field{
			Type:    fieldType,
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return v, err },
		}
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"name":     value(graphql.String, "name", nil),
		"fails":    value(graphql.String, nil, errors.New("fails failed")),
		"required": value(graphql.NewNonNull(graphql.String), nil, errors.New("required failed")),
		"missing":  value(graphql.NewNonNull(graphql.String), nil, nil),
		"panics": &graphql.Field{
			Type:    graphql.String,
			Resolve: func(graphql.ResolveParams) (interface{}, error) { panic("panics panicked") },
		},
		"both": value(graphql.String, "value", errors.New("both failed")),
		"panicsWithError": &graphql.Field{
			Type:    graphql.String,
			Resolve: func(graphql.ResolveParams) (interface{}, error) { panic(errors.New("an error")) },
		},
		"later": value(graphql.String, func() (interface{}, error) { return "later", nil }, nil),
		"laterFails": value(graphql.NewNonNull(graphql.String),
			func() (interface{}, error) { return nil, errors.New("laterFails failed") }, nil),
		"tags":  value(graphql.NewList(graphql.String), []string{"a", "b"}, nil),
		"wrong": value(graphql.NewList(graphql.String), "not a list", nil),
		"echo": &graphql.Field{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{"text": &graphql.ArgumentConfig{Type: graphql.String}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return fmt.Sprint(p.Args["text"], " of ", p.Source, " at ", p.Info.Path.AsArray()), nil
			},
		},
	}})
	item.AddFieldConfig("child", value(item, "child", nil))
	item.AddFieldConfig("strictChild", value(graphql.NewNonNull(item), "strictChild", nil))
	item.AddFieldConfig("children", value(graphql.NewList(item), []string{"x", "y"}, nil))
	item.AddFieldConfig("strictChildren", value(graphql.NewList(graphql.NewNonNull(item)), []string{"x", "y"}, nil))
	fields := graphql.Fields{
		"item":   value(item, "item", nil),
		"strict": value(graphql.NewNonNull(item), "strict", nil),
		"items":  value(graphql.NewList(item), []string{"1", "2", "3"}, nil),
		"none":   value(item, nil, nil),
		"fails":  value(item, nil, errors.New("root failed")),
	}
	return mustSchema(t, graphql.SchemaConfig{
		Query:       graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
		Mutation:    graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
		Concurrency: config,
	})
}

// A request gives the same data with concurrent resolvers as without them,
// and the same errors unless a non-null field failed: the errors of the
// fields inside the value that such a failure replaced by null are then left
// out when they had not been collected. The order of the errors is the same
// in every run.
func TestConcurrency_GivesTheSameResult(t *testing.T) {
	serial := concurrencyCases(t, graphql.ConcurrencyConfig{})
	concurrent := concurrencyCases(t, graphql.ConcurrencyConfig{Resolvers: true})
	limited := concurrencyCases(t, graphql.ConcurrencyConfig{Resolvers: true, MaxPerRequest: 1, MaxTotal: 1})
	selections := []string{
		`name`, `fails`, `required`, `missing`, `panics`, `panicsWithError`, `both`, `later`, `laterFails`, `tags`, `wrong`,
		`echo(text: "a")`, `alias: echo(text: $text)`, `__typename`,
		`child { name fails }`, `child { required name }`, `child { child { missing } name }`,
		`strictChild { name later }`, `strictChild { required }`, `strictChild { strictChild { laterFails } }`,
		`children { name echo(text: "c") }`, `children { required }`, `strictChildren { name missing }`,
		`children { children { name panics } }`, `...F`, `... on Item { name child { name } }`,
	}
	var documents []string
	for _, root := range []string{`item`, `strict`, `items`, `none`, `fails`} {
		for i, selection := range selections {
			other := selections[(i+7)%len(selections)]
			for _, operation := range []string{`query`, `mutation`} {
				documents = append(documents, fmt.Sprintf(
					`%s Q($text: String) { %s { %s } second: %s { %s %s } used: item { echo(text: $text) ...F } } fragment F on Item { name fails child { name } }`,
					operation, root, selection, root, other, selection))
			}
		}
	}
	documents = append(documents, `{ __schema { queryType { name fields { name } } } __typename }`)
	normalize := func(result *graphql.Result) (string, []string) {
		data, err := json.Marshal(result.Data)
		if err != nil {
			t.Fatal(err)
		}
		var errs []string
		for _, e := range result.Errors {
			errs = append(errs, fmt.Sprint(e.Message, " at ", e.Path, " ", e.Locations))
		}
		sort.Strings(errs)
		return string(data), errs
	}
	nonNullFailed := func(errs []string) bool {
		for _, e := range errs {
			if strings.HasPrefix(e, "required failed") || strings.HasPrefix(e, "laterFails failed") || strings.HasPrefix(e, "Cannot return null") {
				return true
			}
		}
		return false
	}
	variables := map[string]interface{}{"text": "variable"}
	withData, sameErrors := 0, 0
	for _, document := range documents {
		want := graphql.Do(graphql.Params{Schema: serial, RequestString: document, VariableValues: variables})
		wantData, wantErrors := normalize(want)
		if want.Data != nil {
			withData++
		}
		for name, schema := range map[string]graphql.Schema{"concurrent": concurrent, "limited": limited} {
			var first []string
			for run := 0; run < 3; run++ {
				got := graphql.Do(graphql.Params{Schema: schema, RequestString: document, VariableValues: variables})
				gotData, gotErrors := normalize(got)
				if gotData != wantData {
					t.Fatalf("%s, %s:\ndata %s\nwant %s", name, document, gotData, wantData)
				}
				if nonNullFailed(wantErrors) {
					if len(gotErrors) == 0 {
						t.Fatalf("%s, %s: no errors, want some of %q", name, document, wantErrors)
					}
				} else {
					if !reflect.DeepEqual(gotErrors, wantErrors) {
						t.Fatalf("%s, %s:\nerrors %q\nwant   %q", name, document, gotErrors, wantErrors)
					}
					sameErrors++
				}
				var order []string
				for _, e := range got.Errors {
					order = append(order, fmt.Sprint(e.Path))
				}
				if run == 0 {
					first = order
				} else if !reflect.DeepEqual(order, first) {
					t.Fatalf("%s, %s: errors in the order %v, then %v", name, document, first, order)
				}
			}
		}
	}
	// The documents are valid and most of them run.
	if withData < len(documents)*3/4 || sameErrors < len(documents)*3 {
		t.Errorf("%d of %d documents gave data, and the errors of %d runs were compared", withData, len(documents), sameErrors)
	}
}

// A panic in a concurrent resolver is recovered and becomes the error of its
// field, and a resolver that ends its goroutine without returning fails its
// field instead of keeping the request waiting.
func TestConcurrency_ResolverPanicsOrExits(t *testing.T) {
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"panics": &graphql.Field{
				Type:    graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { panic("panics panicked") },
			},
			"exits": &graphql.Field{
				Type: graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					runtime.Goexit()
					return "unreachable", nil
				},
			},
			"fine": &graphql.Field{
				Type:    graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "fine", nil },
			},
		}}),
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true, MaxPerRequest: 1, MaxTotal: 1},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Twice, so that a place a failing resolver kept would be missed.
	for run := 0; run < 2; run++ {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ panics exits fine }`, Context: ctx})
		wantData := map[string]interface{}{"panics": nil, "exits": nil, "fine": "fine"}
		if !reflect.DeepEqual(result.Data, wantData) {
			t.Errorf("data %v, want %v", result.Data, wantData)
		}
		var errs []string
		for _, e := range result.Errors {
			errs = append(errs, fmt.Sprint(e.Message, " at ", e.Path))
		}
		wantErrors := []string{
			"panics panicked at [panics]",
			"graphql: the resolver ended its goroutine without returning at [exits]",
		}
		if !reflect.DeepEqual(errs, wantErrors) {
			t.Errorf("errors %q, want %q", errs, wantErrors)
		}
	}
}

// The limit of a request reaches the execution from Do with a plan cache,
// from Execute and from each event of a subscription, and a field added to a
// type after it was created keeps its setting.
func TestConcurrency_OnEveryPath(t *testing.T) {
	// The schema allows one resolver at a time and each request three,
	// which the three fields wait for.
	m := newMeeting()
	event := graphql.NewObject(graphql.ObjectConfig{Name: "Event", Fields: graphql.Fields{
		"a": together(m, 3), "b": together(m, 3), "c": together(m, 3),
	}})
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": together(m, 3), "b": together(m, 3), "c": together(m, 3),
	}})
	late := newMeeting()
	query.AddFieldConfig("late", &graphql.Field{
		Type: graphql.String, Concurrency: graphql.FieldConcurrencyOff,
		Resolve: func(graphql.ResolveParams) (interface{}, error) { return "late", late.wait(1) },
	})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: query,
		Subscription: graphql.NewObject(graphql.ObjectConfig{Name: "Subscription", Fields: graphql.Fields{
			"events": &graphql.Field{
				Type: event,
				Subscribe: func(graphql.ResolveParams) (interface{}, error) {
					events := make(chan interface{}, 1)
					events <- "event"
					close(events)
					return events, nil
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) { return p.Source, nil },
			},
		}}),
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true, MaxPerRequest: 1},
	})
	check := func(path string, result *graphql.Result) {
		t.Helper()
		if result == nil || len(result.Errors) > 0 {
			t.Fatalf("%s: %v", path, result)
		}
		if got := m.mostAtOnce(); got != 3 {
			t.Errorf("%s: %d resolvers ran at once, want the 3 of MaxConcurrency", path, got)
		}
		m.forget()
	}
	const document = `{ a b c late }`
	cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
	for run := 0; run < 2; run++ {
		check("Do with a plan cache", graphql.Do(graphql.Params{Schema: schema, RequestString: document, PlanCache: cache, MaxConcurrency: 3}))
	}
	if got := late.mostAtOnce(); got != 1 {
		t.Errorf("the field added later ran %d at once, want 1", got)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: document})
	if err != nil {
		t.Fatal(err)
	}
	check("Execute", graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, MaxConcurrency: 3}))
	results := graphql.Subscribe(graphql.Params{Schema: schema, RequestString: `subscription { events { a b c } }`, MaxConcurrency: 3})
	check("Subscribe", <-results)
}

// The root fields of a mutation run one after the other, each complete
// before the next starts, and the fields below each of them run at once.
func TestConcurrency_MutationRootFieldsAreSerial(t *testing.T) {
	var mu sync.Mutex
	var events []string
	event := func(format string, args ...interface{}) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, fmt.Sprintf(format, args...))
	}
	m := newMeeting()
	done := graphql.NewObject(graphql.ObjectConfig{Name: "Done", Fields: graphql.Fields{
		"a": together(m, 2), "b": together(m, 2),
		"end": &graphql.Field{
			Type:        graphql.String,
			Concurrency: graphql.FieldConcurrencyOff,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				event("end %v", p.Source)
				return "end", nil
			},
		},
	}})
	change := &graphql.Field{
		Type: done,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			event("start %s", p.Info.FieldName)
			time.Sleep(5 * time.Millisecond)
			return p.Info.FieldName, nil
		},
	}
	schema := mustSchema(t, graphql.SchemaConfig{
		Query:       graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"q": {Type: graphql.String}}}),
		Mutation:    graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{"first": change, "second": change, "third": change}}),
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { third { a b end } first { a b end } second { a b end } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	want := []string{"start third", "end third", "start first", "end first", "start second", "end second"}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events %v, want %v", events, want)
	}
}

// A context that ends while resolvers run, while a resolver waits for its
// turn in the request or in the schema, or while the execution waits for a
// resolver that does not watch the context, ends the request with the error
// of the context.
func TestConcurrency_ContextEnds(t *testing.T) {
	cases := []struct {
		name    string
		config  graphql.ConcurrencyConfig
		watches bool
	}{
		{"while resolvers run", graphql.ConcurrencyConfig{}, true},
		{"waiting for a place in the request", graphql.ConcurrencyConfig{MaxPerRequest: 1}, true},
		{"waiting for a place in the schema", graphql.ConcurrencyConfig{MaxTotal: 1}, true},
		{"waiting for a resolver", graphql.ConcurrencyConfig{}, false},
		{"waiting for a resolver and a place", graphql.ConcurrencyConfig{MaxPerRequest: 1, MaxTotal: 1}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			release := make(chan struct{})
			var started sync.Once
			field := &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					started.Do(cancel)
					select {
					case <-release:
						return "late", nil
					default:
					}
					if c.watches {
						<-p.Context.Done()
						return nil, p.Context.Err()
					}
					<-release
					return "late", nil
				},
			}
			c.config.Resolvers = true
			schema := mustSchema(t, graphql.SchemaConfig{
				Query:       graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": field, "b": field, "c": field}}),
				Concurrency: c.config,
			})
			finished := make(chan *graphql.Result, 1)
			go func() {
				finished <- graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a b c }`, Context: ctx})
			}()
			select {
			case result := <-finished:
				// One error for the request, or one for each field when
				// the execution ended as early as the request.
				if len(result.Errors) == 0 {
					t.Error("no errors, want the context's")
				}
				for _, err := range result.Errors {
					if err.Message != context.Canceled.Error() {
						t.Errorf("errors %v, want the context's", result.Errors)
					}
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the request did not end with its context")
			}
			// The resolvers still running return, and their places are
			// free for the next request.
			close(release)
			next, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ a }`, Context: next})
			if len(result.Errors) > 0 || !reflect.DeepEqual(result.Data, map[string]interface{}{"a": "late"}) {
				t.Errorf("after the request that was cancelled: %v, %v", result.Data, result.Errors)
			}
		})
	}
}

// hookExtension records the calls of the field hooks.
type hookExtension struct {
	mu        sync.Mutex
	events    []string
	where     map[string]bool
	discarded []string
	// failOn is an event whose finish hook fails.
	failOn string
}

type hookKey struct{}

func (e *hookExtension) Init(ctx context.Context, _ *graphql.Params) context.Context { return ctx }
func (e *hookExtension) Name() string                                                { return "hooks" }
func (e *hookExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	return ctx, func(error) {}
}
func (e *hookExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	return ctx, func([]gqlerrors.FormattedError) {}
}
func (e *hookExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(*graphql.Result) { e.record("execution finished") }
}
func (e *hookExtension) ResolveFieldDidStart(ctx context.Context, info *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	field := info.FieldName
	e.mu.Lock()
	e.where[goroutine()] = true
	e.mu.Unlock()
	above, _ := ctx.Value(hookKey{}).(string)
	return context.WithValue(ctx, hookKey{}, above+"/"+field), func(value interface{}, err error) {
		e.mu.Lock()
		e.where[goroutine()] = true
		e.mu.Unlock()
		event := fmt.Sprintf("%s finished with %v, %v", field, value, err)
		e.record(event)
		if e.failOn == event {
			panic("the hook of " + field + " failed")
		}
		if errors.Is(err, graphql.ErrFieldDiscarded) {
			e.discarded = append(e.discarded, field)
			panic("the hook of " + field + " failed")
		}
	}
}
func (e *hookExtension) HasResult() bool                       { return false }
func (e *hookExtension) GetResult(context.Context) interface{} { return nil }

func (e *hookExtension) record(event string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, event)
}

func (e *hookExtension) recorded(event string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Contains(e.events, event)
}

// The hooks of a concurrent field run on the goroutine of the execution:
// the start before the resolver, which receives the context it returns, as
// the fields below it do, and
// the finish when the result of the resolver is collected, with its value
// and error. A field whose value was discarded before that is finished with
// ErrFieldDiscarded before the execution is, and a failure of that call is
// in the result. A resolver that panics is finished with the panic.
func TestConcurrency_ExtensionHooks(t *testing.T) {
	ext := &hookExtension{where: map[string]bool{}}
	release := make(chan struct{})
	inner := graphql.NewObject(graphql.ObjectConfig{Name: "Inner", Fields: graphql.Fields{
		"required": &graphql.Field{
			Type:    graphql.NewNonNull(graphql.String),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errors.New("required failed") },
		},
		"slow": &graphql.Field{
			Type: graphql.String,
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				<-release
				return "slow", nil
			},
		},
	}})
	seen := &graphql.Field{
		Type: graphql.String,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			return p.Context.Value(hookKey{}), nil
		},
	}
	outer := graphql.NewObject(graphql.ObjectConfig{Name: "Outer", Fields: graphql.Fields{"seen": seen}})
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"seen": seen,
			"outer": &graphql.Field{
				Type:    outer,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
			},
			"fails": &graphql.Field{
				Type:    graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, errors.New("fails failed") },
			},
			"panics": &graphql.Field{
				Type:    graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { panic("panics panicked") },
			},
			"inner": &graphql.Field{
				Type:    inner,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return 1, nil },
			},
		}}),
		Extensions:  []graphql.Extension{ext},
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ seen fails panics inner { required slow } outer { seen } }`})
	close(release)

	wantData := map[string]interface{}{
		"seen": "/seen", "fails": nil, "panics": nil, "inner": nil,
		"outer": map[string]interface{}{"seen": "/outer/seen"},
	}
	if !reflect.DeepEqual(result.Data, wantData) {
		t.Errorf("data %v, want %v", result.Data, wantData)
	}
	wantEvents := []string{
		"seen finished with /seen, <nil>",
		"fails finished with <nil>, fails failed",
		"panics finished with <nil>, panics panicked",
		"inner finished with 1, <nil>",
		"outer finished with 1, <nil>",
		"required finished with <nil>, required failed",
		"seen finished with /outer/seen, <nil>",
		"slow finished with <nil>, graphql: the field is not in the result, and its resolver was not waited for",
		"execution finished",
	}
	if !reflect.DeepEqual(ext.discarded, []string{"slow"}) {
		t.Errorf("fields finished with ErrFieldDiscarded: %v, want slow", ext.discarded)
	}
	var messages []string
	for _, e := range result.Errors {
		messages = append(messages, e.Message)
	}
	wantMessages := []string{"fails failed", "panics panicked", "required failed", "hooks.ResolveFieldFinishFunc: the hook of slow failed"}
	if !reflect.DeepEqual(messages, wantMessages) {
		t.Errorf("errors %q, want %q", messages, wantMessages)
	}
	if !reflect.DeepEqual(ext.events, wantEvents) {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(ext.events, "\n"), strings.Join(wantEvents, "\n"))
	}
	if len(ext.where) != 1 {
		t.Errorf("the hooks ran on %d goroutines, want one", len(ext.where))
	}
}

// When the context ends, the field that waits for its turn and the field
// whose resolver has not returned are finished with the error of the
// context.
func TestConcurrency_ExtensionHooksWhenTheContextEnds(t *testing.T) {
	ext := &hookExtension{where: map[string]bool{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"running": &graphql.Field{
				Type: graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					<-release
					return "late", nil
				},
			},
			"waiting": &graphql.Field{
				Type:    graphql.String,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "never", nil },
			},
		}}),
		Extensions:  []graphql.Extension{ext},
		Concurrency: graphql.ConcurrencyConfig{Resolvers: true, MaxPerRequest: 1},
	})
	finished := make(chan *graphql.Result, 1)
	go func() {
		finished <- graphql.Do(graphql.Params{Schema: schema, RequestString: `{ running waiting }`, Context: ctx})
	}()
	// The context ends once the second field waits for its turn: a
	// goroutine blocked in acquire, which the first field only passes.
	deadline := time.Now().Add(5 * time.Second)
	stacks := make([]byte, 1<<20)
	blocked := func() bool {
		for _, g := range strings.Split(string(stacks[:runtime.Stack(stacks, true)]), "\n\n") {
			if strings.Contains(g, "executionContext).acquire") && strings.Contains(strings.SplitN(g, "\n", 2)[0], "[select") {
				return true
			}
		}
		return false
	}
	for !blocked() {
		if time.Now().After(deadline) {
			t.Fatal("the second field never waited for its turn")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if result := <-finished; len(result.Errors) == 0 {
		t.Error("no errors, want the context's")
	}
	// The execution goes on after Do has returned with the context's error.
	for _, want := range []string{
		"waiting finished with <nil>, context canceled",
		"running finished with <nil>, context canceled",
	} {
		for !ext.recorded(want) {
			if time.Now().After(deadline) {
				t.Fatalf("no event %q", want)
			}
			time.Sleep(time.Millisecond)
		}
	}
}

// tracedString is a value that records in readOn the goroutines it is read on.
type tracedString struct{ sql.NullString }

var readOn sync.Map

func (s tracedString) Value() (driver.Value, error) {
	readOn.Store(goroutine(), true)
	return s.NullString.Value()
}

// With ConcurrencyConfig.Resolvers, the fields that ObjectOf derives are read
// on one goroutine, that of the execution, unless a field middleware wraps
// them or their resolver was replaced, also after the plan was made.
func TestConcurrentResolvers_DerivedFields(t *testing.T) {
	type item struct{ A, B tracedString }
	same := func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		return next, nil
	}
	wrap := func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
		return func(p graphql.ResolveParams) (interface{}, error) { return next(p) }, nil
	}
	for name, test := range map[string]struct {
		middleware []graphql.FieldMiddleware
		replace    bool
		goroutines int
	}{
		"derived":                          {nil, false, 1},
		"middleware that returns next":     {[]graphql.FieldMiddleware{same}, false, 1},
		"middleware that wraps":            {[]graphql.FieldMiddleware{wrap}, false, 6},
		"resolver replaced after the plan": {nil, true, 4},
	} {
		t.Run(name, func(t *testing.T) {
			readOn.Clear()
			object := graphql.ObjectOf[item](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{})
			v := tracedString{sql.NullString{String: "v", Valid: true}}
			schema := mustSchema(t, graphql.SchemaConfig{
				Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"items": {Type: graphql.NewList(object), Resolve: func(graphql.ResolveParams) (interface{}, error) {
						return []item{{v, v}, {v, v}, {v, v}}, nil
					}},
				}}),
				Concurrency:     graphql.ConcurrencyConfig{Resolvers: true},
				FieldMiddleware: test.middleware,
			})
			doc, err := parser.Parse(parser.ParseParams{Source: `{ items { a b } }`})
			if err != nil {
				t.Fatal(err)
			}
			plan, err := graphql.PlanQuery(&schema, doc, "")
			if err != nil {
				t.Fatal(err)
			}
			if test.replace {
				field := object.Fields()["b"]
				read := field.Resolve
				field.Resolve = func(p graphql.ResolveParams) (interface{}, error) { return read(p) }
			}
			result := graphql.ExecutePlan(plan, graphql.ExecuteParams{})
			if got := dataJSON(t, result); got != `{"items":[{"a":"v","b":"v"},{"a":"v","b":"v"},{"a":"v","b":"v"}]}` || len(result.Errors) > 0 {
				t.Errorf("data = %s, errors = %v", got, result.Errors)
			}
			goroutines := 0
			readOn.Range(func(any, any) bool { goroutines++; return true })
			if goroutines != test.goroutines {
				t.Errorf("the fields were read on %d goroutines, want %d", goroutines, test.goroutines)
			}
		})
	}
}

// BenchmarkConcurrentResolvers_DerivedFields runs a list of values whose type
// ObjectOf derives, without and with concurrent resolvers.
func BenchmarkConcurrentResolvers_DerivedFields(b *testing.B) {
	type item struct{ A, B string }
	items := make([]item, 200)
	for name, config := range map[string]graphql.ConcurrencyConfig{
		"serial":     {},
		"concurrent": {Resolvers: true},
	} {
		schema := mustSchema(b, graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"items": {
					Type:    graphql.NewList(graphql.ObjectOf[item](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{})),
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return items, nil },
				},
			}}),
			Concurrency: config,
		})
		cache := graphql.NewPlanCache(graphql.PlanCacheOptions{})
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { a b } }`, PlanCache: cache}); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
	}
}

// BenchmarkConcurrentResolvers runs a request of ten fields that each wait
// a millisecond, as a resolver that calls a database does, without and with
// concurrent resolvers.
func BenchmarkConcurrentResolvers(b *testing.B) {
	fields := graphql.Fields{}
	document := "{"
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("f%d", i)
		fields[name] = &graphql.Field{
			Type: graphql.String,
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				time.Sleep(time.Millisecond)
				return "v", nil
			},
		}
		document += " " + name
	}
	document += " }"
	for name, config := range map[string]graphql.ConcurrencyConfig{
		"serial":     {},
		"concurrent": {Resolvers: true},
	} {
		schema := mustSchema(b, graphql.SchemaConfig{
			Query:       graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
			Concurrency: config,
		})
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if result := graphql.Do(graphql.Params{Schema: schema, RequestString: document}); len(result.Errors) > 0 {
					b.Fatal(result.Errors)
				}
			}
		})
	}
}
