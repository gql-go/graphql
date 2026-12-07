package graphql_test

import (
	"encoding/json"
	"errors"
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
