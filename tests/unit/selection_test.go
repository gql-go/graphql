package unit_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
)

// selectionSchema has root fields, book, books, node, any and none, that pass
// their ResolveParams to look.
func selectionSchema(t *testing.T, config graphql.SchemaConfig, look func(p graphql.ResolveParams)) graphql.Schema {
	t.Helper()
	resolve := func(value interface{}) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			look(p)
			return value, nil
		}
	}
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"tags": {Type: graphql.NewList(graphql.String)},
		"min":  {Type: graphql.Int, DefaultValue: 1},
	}})
	broken := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Broken",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { panic("broken literal") },
	})
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "Node",
		Fields: graphql.Fields{
			"id":   {Type: graphql.ID, Metadata: graphql.NewMetadata(map[string]interface{}{"column": "node.id"})},
			"size": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"unit": {Type: graphql.String}}},
		},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return p.Info.Schema.Type(p.Value.(string)).(*graphql.Object)
		},
	})
	var author *graphql.Object
	object := func(name string, fields graphql.Fields) *graphql.Object {
		return graphql.NewObject(graphql.ObjectConfig{
			Name:       name,
			Interfaces: []*graphql.Interface{node},
			Fields: graphql.FieldsThunk(func() graphql.Fields {
				fields["id"] = &graphql.Field{Type: graphql.ID, Metadata: graphql.NewMetadata(map[string]interface{}{"column": strings.ToLower(name) + ".id"})}
				fields["size"] = &graphql.Field{Type: graphql.Int, Args: graphql.FieldConfigArgument{"unit": {Type: graphql.String}}}
				fields["related"] = &graphql.Field{Type: node}
				fields["author"] = &graphql.Field{Type: author}
				return fields
			}),
		})
	}
	book := object("Book", graphql.Fields{
		"title": {Type: graphql.String},
		"reviews": {Type: graphql.NewList(graphql.String), Args: graphql.FieldConfigArgument{
			"first":  {Type: graphql.Int, DefaultValue: 10},
			"filter": {Type: filter},
		}},
		"broken": {Type: graphql.String, Args: graphql.FieldConfigArgument{"b": {Type: broken}}},
	})
	photo := object("Photo", graphql.Fields{"url": {Type: graphql.String}})
	author = graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{
		"name":  {Type: graphql.String},
		"books": {Type: graphql.NewList(graphql.NewNonNull(book))},
	}})
	config.Query = graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"book":  {Type: graphql.NewNonNull(book), Resolve: resolve("Book")},
		"books": {Type: graphql.NewList(book), Resolve: resolve([]string{"a", "b"})},
		"node":  {Type: node, Resolve: resolve("Book")},
		"any": {Type: graphql.NewUnion(graphql.UnionConfig{
			Name:        "Any",
			Types:       []*graphql.Object{book, photo},
			ResolveType: node.ResolveType,
		}), Resolve: resolve("Photo")},
		"none": {Type: graphql.String, Resolve: resolve("none")},
	}})
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// selectionsText writes selections as "key:name(parentless args)" with those
// below them.
func selectionsText(selections []graphql.Selection, onTypes ...string) string {
	var out []string
	for _, s := range selections {
		text := s.Name()
		if s.ResponseKey() != text {
			text = s.ResponseKey() + ":" + text
		}
		args, err := s.Args()
		if err != nil {
			text += "(" + err.Error() + ")"
		} else if len(args) > 0 {
			text += fmt.Sprint(args)[len("map"):]
		}
		if below := selectionsText(s.Selections(onTypes...), onTypes...); below != "" {
			text += "{" + below + "}"
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func TestResolveParams_Selections(t *testing.T) {
	var got string
	var onTypes []string
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		selections := p.Selections(onTypes...)
		if selections != nil && len(selections) == 0 {
			t.Error("no selections are an empty slice, want nil")
		}
		got = selectionsText(selections)
	})
	for _, c := range []struct {
		query     string
		onTypes   []string
		variables map[string]interface{}
		want      string
	}{
		{query: `{ none }`},
		{query: `{ book { __typename } }`},
		{query: `{ book { title @skip(if: true) } }`},
		{query: `{ book { title id } }`, want: "title id"},
		{query: `{ books { t: title author { name } } }`, want: "t:title author{name}"},
		// Fragments merge into the field that they repeat.
		{query: `{ book { author { name } ...F ... on Book { title } ... { id } } } fragment F on Book { title author { books { id } } }`,
			want: "author{name books{id}} title id"},
		{query: `query($yes: Boolean = true, $no: Boolean = false) { book { title @skip(if: $yes) id @include(if: $no) ... @include(if: $yes) { author { name @skip(if: $no) } } } }`,
			want: "author{name}"},
		// One field under two response keys, each with its arguments.
		{query: `query($n: Int) { book { reviews all: reviews(first: $n) some: reviews(first: 2, filter: {tags: ["a"]}) } }`,
			variables: map[string]interface{}{"n": 50},
			want:      "reviews[first:10] all:reviews[first:50] some:reviews[filter:map[min:1 tags:[a]] first:2]"},

		// Without type names, the fields of every type, once for each place.
		{query: `{ node { id ... on Book { title } ... on Photo { url id } ...F } } fragment F on Node { id size(unit: "kb") }`,
			want: "id title url id size[unit:kb]"},
		{query: `{ any { __typename ... on Book { author { name } } ... on Photo { author { books { id } } } } }`,
			want: "author{name} author{books{id}}"},
		{query: `{ any { ... on Book { size(unit: "kb") } ... on Photo { size(unit: "mb") } } }`, want: "size[unit:kb] size[unit:mb]"},
		{query: `{ node { ... on Book { related { ... on Photo { url } id } } } }`, want: "related{url id}"},

		// With type names, what applies to each.
		{query: `{ node { id ... on Book { title } ... on Photo { url id } } }`, onTypes: []string{"Photo"}, want: "id url"},
		{query: `{ node { id ... on Book { title } ... on Photo { url id } } }`, onTypes: []string{"Photo", "Book", "Photo"}, want: "id url id title"},
		{query: `{ node { id } }`, onTypes: []string{"Author", "Node", "Missing"}},
		{query: `{ book { id } }`, onTypes: []string{"Photo"}},
		{query: `{ book { id } }`, onTypes: []string{"Photo", "Book"}, want: "id"},
	} {
		onTypes, got = c.onTypes, "not called"
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: c.query, VariableValues: c.variables})
		if got != c.want {
			t.Errorf("%s on %v: got %q, want %q (errors %v)", c.query, c.onTypes, got, c.want, result.Errors)
		}
	}
}

func TestSelection_Definition(t *testing.T) {
	columns := func(selections []graphql.Selection) (out []interface{}) {
		for _, s := range selections {
			column, _ := s.Definition().Metadata.Get("column")
			out = append(out, column)
		}
		return out
	}
	var any, ofBook []interface{}
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		any, ofBook = columns(p.Selections()), columns(p.Selections("Book"))
	})
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ node { id ... on Photo { id } } }`})
	if want := []interface{}{"node.id", "photo.id"}; !reflect.DeepEqual(any, want) {
		t.Errorf("for any type: got %v, want %v", any, want)
	}
	if want := []interface{}{"book.id"}; !reflect.DeepEqual(ofBook, want) {
		t.Errorf("for Book: got %v, want %v", ofBook, want)
	}
}

func TestResolveParams_Lookup(t *testing.T) {
	var p graphql.ResolveParams
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(params graphql.ResolveParams) { p = params })
	graphql.Do(graphql.Params{Schema: schema, RequestString: `{ book { author { books { title } } b: author { books { id } } } }`})
	for _, c := range []struct {
		path []string
		want string
	}{
		{nil, ""},
		{[]string{"title"}, ""},
		{[]string{"b"}, ""},
		{[]string{"author", "name"}, ""},
		{[]string{"author", "books"}, "books{title} books{id}"},
		{[]string{"author", "books", "id"}, "id"},
	} {
		if got := selectionsText(p.Lookup(c.path...)); got != c.want {
			t.Errorf("%v: got %q, want %q", c.path, got, c.want)
		}
	}
	if got := selectionsText(p.Selections()[0].Lookup("books", "title")); got != "title" {
		t.Errorf("below a selection: got %q", got)
	}
}

type selectionReviewArgs struct {
	First  int `gql:"name:first"`
	Filter struct {
		Tags []string              `gql:"name:tags"`
		Min  graphql.Optional[int] `gql:"name:min"`
	} `gql:"name:filter"`
}

func TestSelectionArgsAs(t *testing.T) {
	var p graphql.ResolveParams
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(params graphql.ResolveParams) { p = params })
	graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query($tags: [String]) { book { reviews(filter: {tags: $tags}) } }`,
		VariableValues: map[string]interface{}{"tags": []interface{}{"a", "b"}},
	})
	reviews := p.Lookup("reviews")[0]
	args, err := graphql.SelectionArgsAs[selectionReviewArgs](reviews)
	if err != nil {
		t.Fatal(err)
	}
	if args.First != 10 || !reflect.DeepEqual(args.Filter.Tags, []string{"a", "b"}) {
		t.Errorf("got %+v", args)
	}
	if state := args.Filter.Min.State(); state != graphql.ArgumentOmitted {
		t.Errorf("a default is %v, want omitted", state)
	}
	if _, err := graphql.SelectionArgsAs[int](reviews); err == nil || !strings.Contains(err.Error(), "SelectionArgsAs needs a struct type") {
		t.Errorf("error for an int: %v", err)
	}
}

func TestSelection_ArgsAreOfTheCaller(t *testing.T) {
	var p graphql.ResolveParams
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(params graphql.ResolveParams) { p = params })
	for _, query := range []string{
		`{ book { reviews(first: 2) } }`,
		`{ book { reviews(first: 2, filter: {tags: ["a"]}) } }`,
	} {
		graphql.Do(graphql.Params{Schema: schema, RequestString: query})
		first, _ := p.Lookup("reviews")[0].Args()
		first["first"] = "changed"
		if again, _ := p.Lookup("reviews")[0].Args(); again["first"] != 2 {
			t.Errorf("%s: a change of the map is seen by the next call: %v", query, again)
		}
	}
}

// The arguments follow the coercion mode, and what cannot be coerced is an
// error and not a panic.
func TestSelection_ArgsCoercion(t *testing.T) {
	document := `query($n: Int, $f: Filter) { book { reviews(first: $n, filter: $f) broken(b: 1) } }`
	for name, c := range map[string]struct {
		mode graphql.CoercionMode
		want map[string]interface{}
	}{
		"legacy": {graphql.CoercionLegacy, map[string]interface{}{"first": 10}},
		"spec":   {graphql.CoercionSpec, map[string]interface{}{"first": nil}},
	} {
		var p graphql.ResolveParams
		var panics []graphql.PanicInfo
		schema := selectionSchema(t, graphql.SchemaConfig{
			Coercion:     graphql.CoercionConfig{Mode: c.mode},
			PanicHandler: func(_ context.Context, info graphql.PanicInfo) { panics = append(panics, info) },
		}, func(params graphql.ResolveParams) { p = params })
		doc, err := parser.Parse(parser.ParseParams{Source: document})
		if err != nil {
			t.Fatal(err)
		}
		graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, Args: map[string]interface{}{"n": nil}})
		if args, err := p.Lookup("reviews")[0].Args(); err != nil || !reflect.DeepEqual(args, c.want) {
			t.Errorf("%s: got %v, %v, want %v", name, args, err, c.want)
		}
		panics = nil
		if args, err := p.Lookup("broken")[0].Args(); err == nil || !strings.Contains(err.Error(), `arguments of field "broken"`) || args != nil {
			t.Errorf("%s: got %v, %v, want the panic as an error", name, args, err)
		}
		if len(panics) != 1 || panics[0].Value != "broken literal" || !reflect.DeepEqual(panics[0].Path, []interface{}{"book"}) {
			t.Errorf("%s: the handler was told %v, want the panic once at book", name, panics)
		}
		if _, err := graphql.SelectionArgsAs[struct{}](p.Lookup("broken")[0]); err == nil {
			t.Errorf("%s: SelectionArgsAs returned no error", name)
		}
	}
}

// A document that was not validated may name fields, types and fragments that do
// not exist.
func TestResolveParams_SelectionsOfAnInvalidDocument(t *testing.T) {
	var got string
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) { got = selectionsText(p.Selections()) })
	for query, want := range map[string]string{
		`{ book { missing id } }`: "id",
		`{ node { missing id ...Missing ... on Missing { id } ...F } } fragment F on Node { size ...F }`: "id size",
		`{ any { id ... on Photo { url } } }`: "url",
	} {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
		if got != want {
			t.Errorf("%s: got %q, want %q", query, got, want)
		}
	}
}

// Past the depth that execution accepts, the look-ahead fails the field as
// execution does.
func TestResolveParams_SelectionsTooDeep(t *testing.T) {
	query := `{ node { ...F0 } }`
	for i := range parser.DefaultMaxDepth + 1 {
		query += fmt.Sprintf(" fragment F%d on Node { ...F%d }", i, i+1)
	}
	query += fmt.Sprintf(" fragment F%d on Node { id }", parser.DefaultMaxDepth+1)
	doc, err := parser.Parse(parser.ParseParams{Source: query})
	if err != nil {
		t.Fatal(err)
	}
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) { p.Selections() })
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "nested deeper than") {
		t.Errorf("errors: %v", result.Errors)
	}
}

// A document built by hand may leave out names and selection sets.
func TestResolveParams_SelectionsOfIncompleteNodes(t *testing.T) {
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(graphql.ResolveParams) {})
	selections := &ast.SelectionSet{Selections: []ast.Selection{
		&ast.Field{}, &ast.InlineFragment{}, &ast.FragmentSpread{}, &ast.Field{Name: &ast.Name{Value: "id"}},
	}}
	p := graphql.ResolveParams{Info: graphql.ResolveInfo{
		Schema:     schema,
		ReturnType: schema.Type("Node").(graphql.Output),
		FieldASTs:  []*ast.Field{nil, {}, {SelectionSet: selections}},
	}}
	if got := selectionsText(p.Selections()); got != "id" {
		t.Errorf("got %q, want id", got)
	}
}

// A walk below interfaces stops at a number of selections, which a document may
// pass with fragments spread in many places.
func TestResolveParams_SelectionsLimit(t *testing.T) {
	var onTypes []string
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		for _, s := range p.Selections(onTypes...) {
			s.Selections(onTypes...)
		}
	})
	document := func(n int) string {
		var related, ids strings.Builder
		for i := range n {
			fmt.Fprintf(&related, "r%d: related { ...F } ", i)
			fmt.Fprintf(&ids, "i%d: id ", i)
		}
		return fmt.Sprintf("{ node { ... on Book { %s } } } fragment F on Node { %s }", related.String(), ids.String())
	}
	for _, types := range [][]string{nil, {"Book"}} {
		onTypes = types
		for n, want := range map[int]int{100: 0, 330: 1} {
			doc, err := parser.Parse(parser.ParseParams{Source: document(n)})
			if err != nil {
				t.Fatal(err)
			}
			result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
			if len(result.Errors) != want || want == 1 && !strings.Contains(result.Errors[0].Message, "more than 100000 selections") {
				t.Errorf("%d by %d on %v: errors %v, want %d", n, n, types, result.Errors, want)
			}
		}
	}
}

// Repeated and skipped selections count too, and what is planned counts once
// however often a resolver looks at it.
func TestResolveParams_SelectionsLimitCountsWhatIsExamined(t *testing.T) {
	rows := 0
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		for range rows {
			for _, s := range p.Selections() {
				s.Selections()
			}
		}
	})
	for _, c := range []struct{ rows, related, ids, want int }{
		{rows: 2, related: 60, ids: 1000, want: 0},
		{rows: 2000, related: 10, ids: 10, want: 0},
		{rows: 1, related: 110, ids: 1000, want: 1},
	} {
		rows = c.rows
		query := "{ node { ... on Book { "
		for i := range c.related {
			query += fmt.Sprintf("r%d: related { ...F } ", i)
		}
		query += "} } } fragment F on Node { " + strings.Repeat("id id @skip(if: true) ", c.ids/2) + "}"
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		if result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc}); len(result.Errors) != c.want {
			t.Errorf("%+v: errors %v", c, result.Errors)
		}
	}
}

// The error of Args for a panic leaves out its text, which a resolver that returns
// it would show to clients, and what Selections panics with is an error.
func TestSelection_PanicsForTheResolver(t *testing.T) {
	document := func(query string) *ast.Document {
		doc, err := parser.Parse(parser.ParseParams{Source: query})
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	literal := interface{}("secret")
	broken := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Broken",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { panic(literal) },
	})
	child := graphql.NewObject(graphql.ObjectConfig{Name: "Child", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"b": {Type: broken}}},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"child": {Type: child, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			_, err := p.Selections()[0].Args()
			return nil, fmt.Errorf("loading: %w", err)
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []interface{}{"secret", secretError{}} {
		literal = value
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: document(`{ child { f(b: 1) } }`)})
		if len(result.Errors) != 1 || result.Errors[0].Message != `loading: graphql: coercing the arguments of field "f" panicked` {
			t.Fatalf("errors: %v", result.Errors)
		}
		if result.Errors[0].Extensions != nil {
			t.Errorf("extensions: %v", result.Errors[0].Extensions)
		}
	}

	var recovered interface{}
	deep := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		defer func() { recovered = recover() }()
		p.Selections()
	})
	graphql.Execute(graphql.ExecuteParams{Schema: deep, AST: document("{ node { " + strings.Repeat("id ", 100_001) + "} }")})
	if err, ok := recovered.(error); !ok || !strings.Contains(err.Error(), "more than 100000 selections") {
		t.Errorf("recovered %v, want an error", recovered)
	}
}

type secretError struct{}

func (secretError) Error() string { return "secret" }

func (secretError) Extensions() map[string]interface{} {
	return map[string]interface{}{"query": "secret"}
}

// The limit is of each request: one passes it or not whatever the others that
// share its plan looked at, and in whichever order.
func TestResolveParams_SelectionsLimitOfEachRequest(t *testing.T) {
	var onTypes []string
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		for range 3 {
			for _, s := range p.Selections(onTypes...) {
				s.Selections()
			}
		}
	})
	var query strings.Builder
	query.WriteString("{ node { ")
	for _, name := range []string{"Book", "Photo"} {
		fmt.Fprintf(&query, "... on %s { ", name)
		for i := range 60 {
			fmt.Fprintf(&query, "%s%d: related { ...F } ", name, i)
		}
		query.WriteString("} ")
	}
	query.WriteString("} } fragment F on Node { " + strings.Repeat("id ", 1000) + "}")
	doc, err := parser.Parse(parser.ParseParams{Source: query.String()})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := graphql.PlanQuery(&schema, doc, "")
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		onTypes []string
		want    int
	}{
		{[]string{"Book"}, 0}, {[]string{"Photo"}, 0}, {[]string{"Book", "Photo"}, 1}, {[]string{"Photo", "Book"}, 1}, {[]string{"Photo"}, 0}, {[]string{"Book"}, 0}, {nil, 1},
	} {
		onTypes = c.onTypes
		if result := graphql.ExecutePlan(plan, graphql.ExecuteParams{}); len(result.Errors) != c.want {
			t.Errorf("request %d on %v: errors %v, want %d", i, c.onTypes, result.Errors, c.want)
		}
	}
}

// The arguments are what the resolver of the field gets, also for a value of
// another type in a document that was not validated, and what CoercionSpec
// rejects is an error.
func TestSelection_ArgsAreThoseOfTheResolver(t *testing.T) {
	var selected, received map[string]interface{}
	var selectedErr error
	child := graphql.NewObject(graphql.ObjectConfig{Name: "Child", Fields: graphql.Fields{"f": {
		Type: graphql.String,
		Args: graphql.FieldConfigArgument{"first": {Type: graphql.Int, DefaultValue: 10}, "id": {Type: graphql.NewNonNull(graphql.ID)}},
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			received = p.Args
			return nil, nil
		},
	}}})
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"child": {
		Type: child,
		Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			selected, selectedErr = p.Selections()[0].Args()
			return struct{}{}, nil
		},
	}}})
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, Coercion: graphql.CoercionConfig{Mode: mode}})
		if err != nil {
			t.Fatal(err)
		}
		for _, args := range []string{`id: "1"`, `id: "1", first: "many"`, `id: "1", first: null`, `id: null`} {
			doc, err := parser.Parse(parser.ParseParams{Source: "{ child { f(" + args + ") } }"})
			if err != nil {
				t.Fatal(err)
			}
			received = nil
			result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc})
			rejected := mode == graphql.CoercionSpec && args == `id: null`
			if (selectedErr != nil) != rejected || (len(result.Errors) != 0) != rejected {
				t.Errorf("mode %v, %s: Args returned %v, the field %v", mode, args, selectedErr, result.Errors)
			}
			if !reflect.DeepEqual(selected, received) {
				t.Errorf("mode %v, %s: selected %v, the resolver got %v", mode, args, selected, received)
			}
		}
	}
}

// A handler that asks for the arguments whose coercion panicked gets the error,
// and neither waits for itself nor is told again.
func TestSelection_PanicHandlerReadsTheArguments(t *testing.T) {
	broken := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Broken",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { panic("broken") },
	})
	child := graphql.NewObject(graphql.ObjectConfig{Name: "Child", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"b": {Type: graphql.NewList(broken)}, "one": {Type: broken}}},
	}})
	var selection graphql.Selection
	var told []error
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"child": {Type: child, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				selection = p.Selections()[0]
				_, err := selection.Args()
				return nil, err
			}},
		}}),
		PanicHandler: func(context.Context, graphql.PanicInfo) {
			if len(told) > 3 {
				return
			}
			told = append(told, nil)
			_, told[len(told)-1] = selection.Args()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, argument := range []string{`b: [1]`, `one: 1`} {
		doc, err := parser.Parse(parser.ParseParams{Source: `{ child { f(` + argument + `) } }`})
		if err != nil {
			t.Fatal(err)
		}
		told = nil
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, Context: ctx})
		cancel()
		if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, `field "f" panicked`) || len(told) != 1 || told[0] == nil {
			t.Fatalf("%s: errors %v; the handler got %v, want the error once", argument, result.Errors, told)
		}
	}
}

// A scalar that looks ahead while its literal is coerced does not wait for the
// look-ahead that led to it.
func TestSelection_ScalarLooksAhead(t *testing.T) {
	var other []graphql.Selection
	looked := 0
	looking := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Looking",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
		ParseLiteral: func(v ast.Value) interface{} {
			for _, s := range other {
				looked += len(s.Selections())
			}
			return v.GetValue()
		},
	})
	var node *graphql.Interface
	node = graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.FieldsThunk(func() graphql.Fields {
		return graphql.Fields{"next": {Type: node}, "f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"l": {Type: looking}}}}
	})})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"node": {Type: node, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			other = p.Lookup("next")
			for _, s := range p.Lookup("next", "f") {
				if _, err := s.Args(); err != nil {
					return nil, err
				}
			}
			return nil, nil
		}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Parse(parser.ParseParams{Source: `{ node { next { f(l: 1) next { f(l: 2) } } } }`})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc, Context: ctx})
	if len(result.Errors) != 0 || looked == 0 {
		t.Errorf("errors %v, looked at %d selections", result.Errors, looked)
	}
}

// An object whose selections are all skipped is planned, and costs nothing of
// the limit.
func TestResolveParams_SelectionsAllSkipped(t *testing.T) {
	called := false
	schema := selectionSchema(t, graphql.SchemaConfig{}, func(p graphql.ResolveParams) {
		called = true
		if got := p.Selections(); got != nil {
			t.Errorf("%d selections, want nil", len(got))
		}
	})
	doc, err := parser.Parse(parser.ParseParams{Source: "{ book { " + strings.Repeat("id @skip(if: true) ", 100_001) + "} }"})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Execute(graphql.ExecuteParams{Schema: schema, AST: doc}); len(result.Errors) != 0 || !called {
		t.Errorf("called %v, errors %v", called, result.Errors)
	}
}
