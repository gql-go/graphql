package graphql_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
)

type embeddedBase struct {
	ID      string `json:"id"`
	Created string
	Shared  string
}

type EmbeddedAudit struct {
	Shared string
	Note   string `graphql:"remark"`
	Hidden string `json:"-"`
}

type embeddedDeep struct {
	Deep string
}

type EmbeddedMiddle struct {
	embeddedDeep
}

type embeddedTagged struct {
	Inside string
}

type embeddedLoop struct {
	*embeddedLoop
	Looped string
}

type EmbeddedPointer struct {
	Pointed string
}

type embeddedRecord struct {
	embeddedBase
	*EmbeddedAudit
	EmbeddedMiddle
	*EmbeddedPointer
	Tagged embeddedTagged `json:"tagged"`
	embeddedLoop
	Name     string `json:"name"`
	internal string
}

func embeddedSchema(t *testing.T, config graphql.DefaultResolverConfig, source interface{}, fields ...string) graphql.Schema {
	t.Helper()
	objectFields := graphql.Fields{}
	for _, name := range fields {
		objectFields[name] = &graphql.Field{Type: graphql.String}
	}
	record := graphql.NewObject(graphql.ObjectConfig{Name: "Record", Fields: objectFields})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"record": &graphql.Field{
					Type: record,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return source, nil
					},
				},
			},
		}),
		DefaultResolver: config,
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func embeddedResult(t *testing.T, schema graphql.Schema, query string) string {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	out, _ := json.Marshal(result.Data)
	return string(out)
}

func TestDefaultResolver_EmbeddedFields(t *testing.T) {
	record := &embeddedRecord{
		embeddedBase:   embeddedBase{ID: "1", Created: "today", Shared: "base"},
		EmbeddedAudit:  &EmbeddedAudit{Shared: "audit", Note: "checked", Hidden: "secret"},
		EmbeddedMiddle: EmbeddedMiddle{embeddedDeep{Deep: "deep"}},
		Tagged:         embeddedTagged{Inside: "inside"},
		embeddedLoop:   embeddedLoop{Looped: "looped"},
		Name:           "Dune",
		internal:       "internal",
	}
	fields := []string{"id", "created", "shared", "remark", "hidden", "deep", "inside", "looped", "pointed", "name", "missing"}
	query := `{ record { id created shared remark hidden deep inside looped pointed name missing } }`

	// Without the option, only direct fields resolve.
	got := embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{}, record, fields...), query)
	want := `{"record":{"created":null,"deep":null,"hidden":null,"id":null,"inside":null,"looped":null,"missing":null,"name":"Dune","pointed":null,"remark":null,"shared":null}}`
	if got != want {
		t.Errorf("without EmbeddedFields:\ngot  %s\nwant %s", got, want)
	}

	// With it: a json tag and a name in an unexported embedded struct, a
	// graphql tag through a pointer, a field two levels down, and a cycle of
	// embedded pointers. Shared is at the same depth in two embedded structs,
	// a json "-" field is skipped, a tagged embedded struct is not flattened,
	// and a nil embedded pointer gives null.
	got = embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, record, fields...), query)
	want = `{"record":{"created":"today","deep":"deep","hidden":null,"id":"1","inside":null,"looped":"looped","missing":null,"name":"Dune","pointed":null,"remark":"checked","shared":null}}`
	if got != want {
		t.Errorf("with EmbeddedFields:\ngot  %s\nwant %s", got, want)
	}

	// Through an unexported embedded pointer, which ends a cycle when it
	// points back to its own type.
	looped := &embeddedRecord{embeddedLoop: embeddedLoop{embeddedLoop: &embeddedLoop{Looped: "inner"}, Looped: "outer"}}
	got = embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, looped, "looped", "missing"), `{ record { looped missing } }`)
	if want := `{"record":{"looped":"outer","missing":null}}`; got != want {
		t.Errorf("cycle:\ngot  %s\nwant %s", got, want)
	}
	unexportedPointer := struct{ *embeddedDeep }{&embeddedDeep{Deep: "pointed deep"}}
	got = embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, unexportedPointer, "deep"), `{ record { deep } }`)
	if want := `{"record":{"deep":"pointed deep"}}`; got != want {
		t.Errorf("unexported embedded pointer: got %s, want %s", got, want)
	}

	// A value source, and a nil pointer in the middle of the path.
	value := embeddedRecord{embeddedBase: embeddedBase{ID: "2"}}
	got = embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, value, "id", "remark"), `{ record { id remark } }`)
	if want := `{"record":{"id":"2","remark":null}}`; got != want {
		t.Errorf("value source:\ngot  %s\nwant %s", got, want)
	}
}

type embeddedShallow struct {
	embeddedBase
	ID string
}

type embeddedOuter struct {
	embeddedShallow
	EmbeddedMiddle
}

// The shallowest field wins, and a direct field keeps its precedence.
func TestDefaultResolver_EmbeddedFieldsDepth(t *testing.T) {
	source := embeddedOuter{
		embeddedShallow: embeddedShallow{embeddedBase: embeddedBase{ID: "deep id", Created: "created"}, ID: "shallow id"},
	}
	got := embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, source, "id", "created"), `{ record { id created } }`)
	if want := `{"record":{"created":"created","id":"shallow id"}}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	direct := struct {
		embeddedBase
		ID string `json:"id"`
	}{embeddedBase: embeddedBase{ID: "promoted"}, ID: "direct"}
	got = embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, direct, "id"), `{ record { id } }`)
	if want := `{"record":{"id":"direct"}}`; got != want {
		t.Errorf("direct field: got %s, want %s", got, want)
	}
}

type EmbeddedLabel string

// An embedded type that is not a struct promotes nothing.
func TestDefaultResolver_EmbeddedNonStruct(t *testing.T) {
	source := struct {
		EmbeddedLabel
		embeddedDeep
	}{"label", embeddedDeep{Deep: "deep"}}
	got := embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, source, "deep", "len"), `{ record { deep len } }`)
	if want := `{"record":{"deep":"deep","len":null}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

type twiceA struct{ EmbeddedPointer }

type twiceB struct{ EmbeddedPointer }

// The same type embedded twice at one depth makes its fields ambiguous, as in
// Go.
func TestDefaultResolver_EmbeddedFieldsTwice(t *testing.T) {
	source := struct {
		twiceA
		twiceB
	}{twiceA{EmbeddedPointer{"a"}}, twiceB{EmbeddedPointer{"b"}}}
	got := embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, source, "pointed"), `{ record { pointed } }`)
	if want := `{"record":{"pointed":null}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Outside execution, without a schema, DefaultResolveFn reads direct fields
// only, as before.
func TestDefaultResolver_EmbeddedFieldsOutsideExecution(t *testing.T) {
	got, err := graphql.DefaultResolveFn(graphql.ResolveParams{
		Source: embeddedRecord{embeddedBase: embeddedBase{ID: "1"}},
		Info:   graphql.ResolveInfo{FieldName: "id"},
	})
	if err != nil || got != nil {
		t.Errorf("got %v, %v; want nil", got, err)
	}
}

func TestDefaultResolver_Resolve(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	failure := errors.New("no such field")
	config := graphql.DefaultResolverConfig{
		EmbeddedFields: true,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			mu.Lock()
			calls[p.Info.FieldName]++
			mu.Unlock()
			switch p.Info.FieldName {
			case "computed":
				return "from the hook", nil
			case "failing":
				return nil, failure
			}
			return graphql.DefaultResolveFn(p)
		},
	}
	source := &embeddedRecord{embeddedBase: embeddedBase{ID: "1"}, Name: "Dune"}
	schema := embeddedSchema(t, config, source, "id", "name", "computed", "failing")
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ record { id name computed failing } }`})
	out, _ := json.Marshal(result.Data)
	if want := `{"record":{"computed":"from the hook","failing":null,"id":"1","name":"Dune"}}`; string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
	if len(result.Errors) != 1 || result.Errors[0].Message != "no such field" {
		t.Errorf("errors: %v", result.Errors)
	}
	if calls["id"] != 1 || calls["computed"] != 1 || calls["record"] != 0 {
		t.Errorf("calls: %v; want the hook for fields without Resolve only", calls)
	}
}

// A tagged embedded struct is a named field: its fields are not promoted.
func TestDefaultResolver_TaggedEmbeddedStruct(t *testing.T) {
	source := struct {
		embeddedTagged `json:"tagged"`
		EmbeddedMiddle `graphql:"middle"`
	}{embeddedTagged{Inside: "inside"}, EmbeddedMiddle{embeddedDeep{Deep: "deep"}}}
	got := embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, source, "inside", "deep"), `{ record { inside deep } }`)
	if want := `{"record":{"deep":null,"inside":null}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}

	// A tag with options only gives no name, so the fields are promoted.
	optionsOnly := struct {
		embeddedTagged `json:",omitempty"`
	}{embeddedTagged{Inside: "inside"}}
	got = embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, optionsOnly, "inside"), `{ record { inside } }`)
	if want := `{"record":{"inside":"inside"}}`; got != want {
		t.Errorf("options only: got %s, want %s", got, want)
	}
}

type diamondLeaf struct{ Leaf string }

type diamondL0 struct{ *diamondLeaf }
type diamondR0 struct{ *diamondLeaf }
type diamondL1 struct {
	*diamondL0
	*diamondR0
}
type diamondR1 struct {
	*diamondL0
	*diamondR0
}
type diamondL2 struct {
	*diamondL1
	*diamondR1
}
type diamondR2 struct {
	*diamondL1
	*diamondR1
}

// A type reached through many paths at one depth is searched once, and its
// fields are ambiguous.
func TestDefaultResolver_EmbeddedDiamond(t *testing.T) {
	// Every path holds a leaf, so a lookup that picked one path instead of
	// seeing the ambiguity would return a value.
	leaf := &diamondLeaf{Leaf: "leaf"}
	l1 := &diamondL1{&diamondL0{leaf}, &diamondR0{leaf}}
	r1 := &diamondR1{&diamondL0{leaf}, &diamondR0{leaf}}
	source := struct {
		*diamondL2
		*diamondR2
		Own string
	}{&diamondL2{l1, r1}, &diamondR2{l1, r1}, "own"}
	got := embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, source, "leaf", "own", "missing"), `{ record { leaf own missing } }`)
	if want := `{"record":{"leaf":null,"missing":null,"own":"own"}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}

	// Reached through one path only, the same field is found.
	single := struct{ diamondL0 }{diamondL0{&diamondLeaf{Leaf: "leaf"}}}
	got = embeddedResult(t, embeddedSchema(t, graphql.DefaultResolverConfig{EmbeddedFields: true}, single, "leaf"), `{ record { leaf } }`)
	if want := `{"record":{"leaf":"leaf"}}`; got != want {
		t.Errorf("single path: got %s, want %s", got, want)
	}
}

// The hook does not reach the fields of the introspection types, whose
// sources are the library's own.
func TestDefaultResolver_ResolveSkipsIntrospection(t *testing.T) {
	var mu sync.Mutex
	var reached []string
	config := graphql.DefaultResolverConfig{
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			mu.Lock()
			reached = append(reached, p.Info.ParentType.Name()+"."+p.Info.FieldName)
			mu.Unlock()
			return nil, errors.New("denied")
		},
	}
	schema := embeddedSchema(t, config, &embeddedRecord{Name: "Dune"}, "name")
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		__schema { queryType { name fields { name args { name } type { name kind } } } }
		__type(name: "Record") { name fields { name } }
	}`})
	if len(result.Errors) > 0 {
		t.Fatalf("introspection failed: %v", result.Errors)
	}
	if len(reached) != 0 {
		t.Errorf("the hook was called for %v", reached)
	}
	out, _ := json.Marshal(result.Data)
	if want := `"__type":{"fields":[{"name":"name"}],"name":"Record"}`; !strings.Contains(string(out), want) {
		t.Errorf("got %s", out)
	}

	// An application type whose name starts with "__" is not introspection.
	reached = nil
	underscored := graphql.NewObject(graphql.ObjectConfig{Name: "__Audit", Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}}})
	auditSchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"audit": &graphql.Field{
				Type:    underscored,
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return map[string]interface{}{"name": "a"}, nil },
			}},
		}),
		DefaultResolver: config,
	})
	if err != nil {
		t.Fatal(err)
	}
	graphql.Do(graphql.Params{Schema: auditSchema, RequestString: `{ audit { name } }`})
	if len(reached) != 1 || reached[0] != "__Audit.name" {
		t.Errorf("hook calls %v; want __Audit.name", reached)
	}

	reached = nil
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ record { name } }`})
	if len(result.Errors) != 1 || result.Errors[0].Message != "denied" || len(reached) != 1 || reached[0] != "Record.name" {
		t.Errorf("errors %v, hook calls %v; want the hook for Record.name", result.Errors, reached)
	}
}

// benchJSONItem is a struct read through its json tags, the most common
// source of DefaultResolveFn.
type benchJSONItem struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	Phone     string  `json:"phone"`
	Street    string  `json:"street"`
	City      string  `json:"city"`
	Country   string  `json:"country"`
	Score     float64 `json:"score"`
	Active    bool    `json:"active"`
	CreatedAt string  `json:"created_at"`
}

// benchGQLItem is a struct read through its gql tags.
type benchGQLItem struct {
	ID        string  `gql:"name:id"`
	Name      string  `gql:"name:name"`
	Email     string  `gql:"name:email"`
	Phone     string  `gql:"name:phone"`
	Street    string  `gql:"name:street"`
	City      string  `gql:"name:city"`
	Country   string  `gql:"name:country"`
	Score     float64 `gql:"name:score"`
	Active    bool    `gql:"name:active"`
	CreatedAt string  `gql:"name:created_at"`
}

func benchDefaultResolve(b *testing.B, source interface{}, field string) {
	b.Helper()
	params := graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: field}}
	b.ReportAllocs()
	for b.Loop() {
		if value, err := graphql.DefaultResolveFn(params); err != nil || value != "x" {
			b.Fatal(value, err)
		}
	}
}

// The last field is the one that costs most to find.
func BenchmarkDefaultResolveFn(b *testing.B) {
	b.Run("json", func(b *testing.B) { benchDefaultResolve(b, &benchJSONItem{CreatedAt: "x"}, "created_at") })
	b.Run("gql", func(b *testing.B) { benchDefaultResolve(b, &benchGQLItem{CreatedAt: "x"}, "created_at") })
	b.Run("name", func(b *testing.B) { benchDefaultResolve(b, &benchJSONItem{CreatedAt: "x"}, "CreatedAt") })
	b.Run("map", func(b *testing.B) {
		benchDefaultResolve(b, map[string]interface{}{"id": "1", "name": "n", "created_at": "x"}, "created_at")
	})
}

// A list of structs resolved by DefaultResolveFn alone.
func BenchmarkDefaultResolveFn_List1K(b *testing.B) {
	items := make([]*benchJSONItem, 1000)
	for i := range items {
		items[i] = &benchJSONItem{ID: fmt.Sprint(i), Name: "n", Email: "e", City: "c", Score: 1, Active: true, CreatedAt: "t"}
	}
	item := graphql.NewObject(graphql.ObjectConfig{Name: "Item", Fields: graphql.Fields{
		"id":         {Type: graphql.String},
		"name":       {Type: graphql.String},
		"email":      {Type: graphql.String},
		"city":       {Type: graphql.String},
		"score":      {Type: graphql.Float},
		"active":     {Type: graphql.Boolean},
		"created_at": {Type: graphql.String},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"items": {
			Type:    graphql.NewList(item),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return items, nil },
		},
	}})})
	if err != nil {
		b.Fatal(err)
	}
	request := `{ items { id name email city score active created_at } }`
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: request})
	got, _ := result.Data.(map[string]interface{})["items"].([]interface{})
	if len(got) != len(items) {
		b.Fatalf("%d items, %v", len(got), result.Errors)
	}
	for i, item := range got {
		want := fmt.Sprintf("map[active:true city:c created_at:t email:e id:%d name:n score:1]", i)
		if fmt.Sprint(item) != want {
			b.Fatalf("item %d: %v", i, item)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: request}); len(result.Errors) > 0 {
			b.Fatal(result.Errors)
		}
	}
}

// cacheOrder has several fields that could stand for one name, so that the
// first in declaration order must win, whatever was looked up before.
type cacheOrder struct {
	hidden    string //nolint:unused // An unexported field is skipped.
	Title     string `json:"name"`
	Name      string
	Label     string `gql:"name:title"`
	Untagged  string
	Other     string `json:"other,omitempty" graphql:"alias"`
	Skipped   string `gql:"-" json:"skipped"`
	LastTitle string `json:"title"`
	NoOutput  string `gql:"name:secret;nooutput"`
}

// DefaultResolveFn reads the same field for a name every time, the first
// cached or not, and each name of a type independently.
func TestDefaultResolveFn_CachedLookup(t *testing.T) {
	source := &cacheOrder{
		hidden: "hidden", Title: "by json name", Name: "by Go name", Label: "by gql name",
		Untagged: "untagged", Other: "other", Skipped: "skipped", LastTitle: "last", NoOutput: "secret",
	}
	cases := []struct {
		field string
		want  interface{}
	}{
		{"name", "by json name"},
		{"NAME", "by Go name"},
		{"title", "by json name"},
		{"untagged", "untagged"},
		{"other", "other"},
		{"alias", "other"},
		{"skipped", "skipped"},
		{"hidden", nil},
		{"missing", nil},
		// A gql name left out of the output does not match.
		{"secret", nil},
		// An empty name matches the first exported field without a name
		// in a gql tag, as it always has.
		{"", "by json name"},
	}
	for round := range 2 {
		for _, c := range cases {
			got, err := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: c.field}})
			if err != nil || got != c.want {
				t.Errorf("round %d, %q: got %v, %v, want %v", round, c.field, got, err, c.want)
			}
		}
	}
	// A value and a pointer of the type share the lookup.
	if got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: *source, Info: graphql.ResolveInfo{FieldName: "name"}}); got != "by json name" {
		t.Errorf("value: %v", got)
	}
}

// Names beyond what the cache keeps for a type are still looked up, with
// the same result.
func TestDefaultResolveFn_CachedLookupLimit(t *testing.T) {
	type small struct{ A, B string }
	source := small{A: "a", B: "b"}
	for i := range 200 {
		got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: fmt.Sprint("missing", i)}})
		if got != nil {
			t.Fatalf("missing%d: %v", i, got)
		}
	}
	for _, name := range []string{"a", "B", "b"} {
		if got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: name}}); got != strings.ToLower(name) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// cacheWide has many fields, looked up concurrently by name.
type cacheWide struct {
	F0, F1, F2, F3, F4, F5, F6, F7, F8, F9 int
}

// Concurrent first lookups of different names of one type each get their
// own field.
func TestDefaultResolveFn_CachedLookupConcurrent(t *testing.T) {
	source := cacheWide{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	var wg sync.WaitGroup
	for g := range 20 {
		wg.Go(func() {
			for i := range 10 {
				name := fmt.Sprintf("f%d", (i+g)%10)
				got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: name}})
				if got != (i+g)%10 {
					t.Errorf("%s: %v", name, got)
				}
			}
		})
	}
	wg.Wait()
}

type unexportedOnly struct {
	isbn string
}

type unexportedThenTagged struct {
	isbn   string
	ISBN13 string `json:"isbn"`
}

type unexportedThenGraphQLTag struct {
	title string
	Name  string `graphql:"title"`
}

func TestDefaultResolveFn_SkipsUnexportedFields(t *testing.T) {
	book := func(name string, source interface{}) *graphql.Field {
		return &graphql.Field{
			Type: graphql.NewObject(graphql.ObjectConfig{Name: name, Fields: graphql.Fields{
				"isbn":  &graphql.Field{Type: graphql.String},
				"title": &graphql.Field{Type: graphql.String},
			}}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return source, nil },
		}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"only":    book("Only", unexportedOnly{isbn: "hidden"}),
			"tagged":  book("Tagged", &unexportedThenTagged{isbn: "hidden", ISBN13: "978-0"}),
			"graphql": book("GraphQLTag", unexportedThenGraphQLTag{title: "hidden", Name: "Earthsea"}),
		},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		only { isbn }
		tagged { isbn }
		graphql { title }
	}`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	want := map[string]interface{}{
		"only":    map[string]interface{}{"isbn": nil},
		"tagged":  map[string]interface{}{"isbn": "978-0"},
		"graphql": map[string]interface{}{"title": "Earthsea"},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data = %v, want %v", result.Data, want)
	}
}
