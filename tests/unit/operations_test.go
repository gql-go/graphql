package unit_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

type opProduct struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type opCategory struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type opGetArgs struct {
	ID int `json:"id"`
}

type opListArgs struct {
	Search *string `json:"search"`
	Limit  int     `json:"limit" gql:"default:2"`
}

var opProducts = []opProduct{{1, "Lamp"}, {2, "Desk"}, {3, "Chair"}}

type opContextKey struct{}

func opSchema(t *testing.T, fields graphql.Fields) graphql.Schema {
	t.Helper()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func opDo(t *testing.T, schema graphql.Schema, query string) string {
	t.Helper()
	out, err := json.Marshal(graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
		Context:       context.WithValue(context.Background(), opContextKey{}, "ctx"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func opGet(p graphql.OperationParams[opGetArgs]) (*opProduct, error) {
	if p.Params.Context.Value(opContextKey{}) != "ctx" {
		return nil, errors.New("no context")
	}
	for i := range opProducts {
		if opProducts[i].ID == p.Input.ID {
			return &opProducts[i], nil
		}
	}
	return nil, nil
}

func opList(p graphql.OperationParams[opListArgs]) ([]opProduct, error) {
	var out []opProduct
	for _, product := range opProducts {
		if p.Input.Search != nil && !strings.Contains(product.Name, *p.Input.Search) {
			continue
		}
		if len(out) == p.Input.Limit {
			break
		}
		out = append(out, product)
	}
	return out, nil
}

func opTypedFields(t *testing.T) graphql.Fields {
	t.Helper()
	fields := graphql.Fields{}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[opProduct, opGetArgs, opListArgs]{
			Get:  graphql.OperationConfig[opGetArgs, *opProduct]{Name: "product", Handle: opGet},
			List: graphql.OperationConfig[opListArgs, []opProduct]{Name: "products", Handle: opList},
		})
	if err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestRegisterQueries_Handle(t *testing.T) {
	schema := opSchema(t, opTypedFields(t))
	cases := []struct{ query, want string }{
		{`{ product(id: 2) { id name } }`, `{"data":{"product":{"id":2,"name":"Desk"}}}`},
		{`{ product(id: 9) { id } }`, `{"data":{"product":null}}`},
		{`{ products { name } }`, `{"data":{"products":[{"name":"Lamp"},{"name":"Desk"}]}}`},
		{`{ products(limit: 5, search: "a") { name } }`, `{"data":{"products":[{"name":"Lamp"},{"name":"Chair"}]}}`},
		{`{ products(search: "none") { name } }`, `{"data":{"products":null}}`},
	}
	for _, c := range cases {
		if got := opDo(t, schema, c.query); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.query, got, c.want)
		}
	}
}

func TestRegisterQueries_DefaultTypes(t *testing.T) {
	fields := opTypedFields(t)
	if got := fields["product"].Type.String(); got != "opProduct" {
		t.Errorf("Get type = %v, want opProduct", got)
	}
	if got := fields["products"].Type.String(); got != "[opProduct!]" {
		t.Errorf("List type = %v, want [opProduct!]", got)
	}
	if got := fields["product"].Type; got != graphql.GetNamed(fields["products"].Type) {
		t.Errorf("Get and List use different object types")
	}
	var names []string
	for name := range fields["products"].Args {
		names = append(names, name)
	}
	if len(names) != 2 || fields["products"].Args["limit"] == nil || fields["products"].Args["search"] == nil {
		t.Errorf("List args = %v, want limit and search", names)
	}
}

func TestRegisterQueries_HandleErrors(t *testing.T) {
	fields := graphql.Fields{}
	called := false
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[opProduct, opGetArgs, opListArgs]{
			Get: graphql.OperationConfig[opGetArgs, *opProduct]{
				Name: "product",
				Handle: func(graphql.OperationParams[opGetArgs]) (*opProduct, error) {
					called = true
					return &opProducts[0], errors.New("store down")
				},
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["products"]; ok {
		t.Error("a zero List config added a field")
	}
	got := opDo(t, opSchema(t, fields), `{ product(id: 1) { id } }`)
	if want := `{"data":{"product":null},"errors":[{"message":"store down","locations":[{"line":1,"column":3}],"path":["product"]}]}`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}

	// Arguments that do not fit the struct fail before the handler runs.
	called = false
	_, err = fields["product"].Resolve(graphql.ResolveParams{Args: map[string]interface{}{"id": "one"}})
	if err == nil || called {
		t.Errorf("err = %v, called = %v; want a decoding error and no call", err, called)
	}
}

func TestRegisterQueries_Resolve(t *testing.T) {
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		if _, ok := graphql.GetNullable(p.Info.ReturnType).(*graphql.List); ok {
			return opProducts[:1], nil
		}
		return opProducts[1], nil
	}
	envelope := graphql.NewObject(graphql.ObjectConfig{
		Name:   "ProductPage",
		Fields: graphql.Fields{"total": &graphql.Field{Type: graphql.Int}},
	})
	meta := graphql.NewMetadata(map[string]interface{}{"list": true})
	fields := graphql.Fields{"other": &graphql.Field{Type: graphql.String}}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[opProduct, opGetArgs, opListArgs]{
			Get: graphql.OperationConfig[opGetArgs, *opProduct]{Name: "product", Resolve: resolve},
			List: graphql.OperationConfig[opListArgs, []opProduct]{
				Name:     "productPage",
				Type:     envelope,
				Args:     graphql.FieldConfigArgument{},
				Metadata: meta,
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return map[string]interface{}{"total": 3}, nil
				},
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(fields["product"].Args) != 1 || fields["product"].Args["id"] == nil {
		t.Errorf("Get args = %v, want the derived id", fields["product"].Args)
	}
	if len(fields["productPage"].Args) != 0 || fields["productPage"].Type != envelope {
		t.Errorf("List args = %v, type = %v; want none and ProductPage", fields["productPage"].Args, fields["productPage"].Type)
	}
	if v, _ := graphql.MetadataValue[bool](fields["productPage"].Metadata, "list"); !v {
		t.Error("List metadata not set on the field")
	}
	got := opDo(t, opSchema(t, fields), `{ product(id: 7) { name } productPage { total } }`)
	if want := `{"data":{"product":{"name":"Desk"},"productPage":{"total":3}}}`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// One resolver serves the fields of two models, which it tells apart by
// the metadata of the type the field returns, under list and non-null.
func TestRegisterQueries_SharedResolver(t *testing.T) {
	const modelKey = "model"
	store := map[reflect.Type][]interface{}{
		reflect.TypeFor[opProduct]():  {opProducts[0], opProducts[1]},
		reflect.TypeFor[opCategory](): {opCategory{1, "Home"}},
	}
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		model, ok := graphql.MetadataValue[reflect.Type](p.Info.ReturnTypeMetadata(), modelKey)
		if !ok {
			return nil, errors.New("no model")
		}
		if _, list := graphql.GetNullable(p.Info.ReturnType).(*graphql.List); list {
			return store[model], nil
		}
		return store[model][0], nil
	}
	reg := graphql.NewTypeRegistry()
	fields := graphql.Fields{}
	register := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	graphql.ObjectOf[opProduct](reg, graphql.ObjectOfConfig{
		Metadata: graphql.NewMetadata(map[string]interface{}{modelKey: reflect.TypeFor[opProduct]()}),
	})
	register(t, graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[opProduct, opGetArgs, opGetArgs]{
		Get:  graphql.OperationConfig[opGetArgs, *opProduct]{Name: "product", Resolve: resolve},
		List: graphql.OperationConfig[opGetArgs, []opProduct]{Name: "products", Args: graphql.FieldConfigArgument{}, Resolve: resolve},
	}))
	graphql.ObjectOf[opCategory](reg, graphql.ObjectOfConfig{
		Metadata: graphql.NewMetadata(map[string]interface{}{modelKey: reflect.TypeFor[opCategory]()}),
	})
	register(t, graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[opCategory, opGetArgs, opGetArgs]{
		Get:  graphql.OperationConfig[opGetArgs, *opCategory]{Name: "category", Resolve: resolve},
		List: graphql.OperationConfig[opGetArgs, []opCategory]{Name: "categories", Args: graphql.FieldConfigArgument{}, Resolve: resolve},
	}))
	got := opDo(t, opSchema(t, fields), `{ product(id: 1) { name } products { id } category(id: 1) { title } categories { title } }`)
	want := `{"data":{"categories":[{"title":"Home"}],"category":{"title":"Home"},"product":{"name":"Lamp"},"products":[{"id":1},{"id":2}]}}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestRegisterQueries_ConfigErrors(t *testing.T) {
	type config = graphql.QueriesConfig[opProduct, opGetArgs, opListArgs]
	type get = graphql.OperationConfig[opGetArgs, *opProduct]
	type list = graphql.OperationConfig[opListArgs, []opProduct]
	resolve := func(graphql.ResolveParams) (interface{}, error) { return nil, nil }
	cases := []struct {
		name   string
		fields graphql.Fields
		reg    *graphql.TypeRegistry
		config config
		want   string
	}{
		{"nil fields", nil, graphql.NewTypeRegistry(), config{Get: get{Name: "a", Resolve: resolve}}, "Fields map is nil"},
		{"nil registry", graphql.Fields{}, nil, config{Get: get{Name: "a", Resolve: resolve}}, "TypeRegistry is nil"},
		{"no name", graphql.Fields{}, graphql.NewTypeRegistry(), config{Get: get{Resolve: resolve}}, "the Get field has no name"},
		{"invalid name", graphql.Fields{}, graphql.NewTypeRegistry(), config{List: list{Name: "a-b", Resolve: resolve}}, `the List field name "a-b" is not a valid`},
		{"no callback", graphql.Fields{}, graphql.NewTypeRegistry(), config{Get: get{Name: "a"}}, "sets neither Handle nor Resolve"},
		{"both callbacks", graphql.Fields{}, graphql.NewTypeRegistry(), config{List: list{Name: "a", Resolve: resolve, Handle: opList}}, "sets both Handle and Resolve"},
		{"args with handle", graphql.Fields{}, graphql.NewTypeRegistry(), config{Get: get{Name: "a", Handle: opGet, Args: graphql.FieldConfigArgument{}}}, "sets Args with Handle"},
		{"duplicate", graphql.Fields{}, graphql.NewTypeRegistry(), config{Get: get{Name: "a", Resolve: resolve}, List: list{Name: "a", Resolve: resolve}}, "more than one field is named a"},
		{"existing", graphql.Fields{"b": &graphql.Field{Type: graphql.Int}}, graphql.NewTypeRegistry(), config{Get: get{Name: "a", Resolve: resolve}, List: list{Name: "b", Resolve: resolve}}, "already has a field named b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := maps.Clone(c.fields)
			err := graphql.RegisterQueries(c.fields, c.reg, c.config)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to contain %q", err, c.want)
			}
			if !maps.Equal(c.fields, before) {
				t.Errorf("fields changed: %v", c.fields)
			}
		})
	}
}

// The items of a List are values, so a pointer model, whose slice may hold
// nil items under [T!], is refused.
func TestRegisterQueries_PointerModel(t *testing.T) {
	fields := graphql.Fields{}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[*opProduct, opGetArgs, opListArgs]{
			List: graphql.OperationConfig[opListArgs, []*opProduct]{
				Name:    "products",
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, nil },
			},
		})
	if want := "must be a struct type, got *unit_test.opProduct"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to contain %q", err, want)
	}
	if len(fields) != 0 {
		t.Errorf("fields changed: %v", fields)
	}
}

// A Resolve function is attached as it is: a nil slice it returns completes
// as an empty list, as for any other field.
func TestRegisterQueries_ResolveNilSlice(t *testing.T) {
	fields := graphql.Fields{}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[opProduct, opGetArgs, opListArgs]{
			List: graphql.OperationConfig[opListArgs, []opProduct]{
				Name:    "products",
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return []opProduct(nil), nil },
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	got := opDo(t, opSchema(t, fields), `{ products { id } }`)
	if want := `{"data":{"products":[]}}`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// ArgsAs decodes only into a struct, so Handle with pointer arguments is
// refused when registered rather than failing on every request.
func TestRegisterQueries_HandlePointerArgs(t *testing.T) {
	fields := graphql.Fields{}
	err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[opProduct, *opGetArgs, opListArgs]{
			Get: graphql.OperationConfig[*opGetArgs, *opProduct]{
				Name:   "product",
				Handle: func(graphql.OperationParams[*opGetArgs]) (*opProduct, error) { return nil, nil },
			},
		})
	if want := "needs a struct type for its arguments, got *unit_test.opGetArgs"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to contain %q", err, want)
	}
	if len(fields) != 0 {
		t.Errorf("fields changed: %v", fields)
	}

	// The Resolve path takes them, as ArgsOf does.
	err = graphql.RegisterQueries(fields, graphql.NewTypeRegistry(),
		graphql.QueriesConfig[opProduct, *opGetArgs, opListArgs]{
			Get: graphql.OperationConfig[*opGetArgs, *opProduct]{
				Name:    "product",
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return nil, nil },
			},
		})
	if err != nil || fields["product"].Args["id"] == nil {
		t.Errorf("err = %v, args = %v; want the id argument", err, fields["product"].Args)
	}
}

func TestRegisterQueries_ZeroConfig(t *testing.T) {
	fields := graphql.Fields{}
	if err := graphql.RegisterQueries(fields, graphql.NewTypeRegistry(), graphql.QueriesConfig[opProduct, opGetArgs, opListArgs]{}); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 0 {
		t.Errorf("fields = %v, want none", fields)
	}
}

type opItem struct {
	ID   int     `json:"id" gql:"key"`
	Name string  `json:"name" gql:"input"`
	Note *string `json:"note" gql:"input"`
}

type opItemStore struct {
	items map[int]opItem
	next  int
}

func (s *opItemStore) create(p graphql.OperationParams[opItem]) (opItem, error) {
	s.next++
	item := p.Input
	item.ID = s.next
	s.items[item.ID] = item
	return item, nil
}

func (s *opItemStore) update(p graphql.OperationParams[opItem]) (opItem, error) {
	if _, ok := s.items[p.Input.ID]; !ok {
		return opItem{}, errors.New("no such item")
	}
	s.items[p.Input.ID] = p.Input
	return p.Input, nil
}

func (s *opItemStore) patch(p graphql.OperationParams[opItem]) (opItem, error) {
	item, ok := s.items[p.Input.ID]
	if !ok {
		return opItem{}, errors.New("no such item")
	}
	if p.Given.Has("Name") {
		item.Name = p.Input.Name
	}
	if p.Given.Has("Note") {
		item.Note = p.Input.Note
	}
	s.items[item.ID] = item
	return item, nil
}

func opMutationSchema(t *testing.T, fields graphql.Fields) graphql.Schema {
	t.Helper()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func opItemFields(t *testing.T, store *opItemStore) graphql.Fields {
	t.Helper()
	fields := graphql.Fields{}
	err := graphql.RegisterMutations(fields, graphql.NewTypeRegistry(), graphql.MutationsConfig[opItem]{
		Create: graphql.OperationConfig[opItem, opItem]{Name: "createItem", Handle: store.create},
		Update: graphql.OperationConfig[opItem, opItem]{Name: "updateItem", Handle: store.update},
		Patch:  graphql.OperationConfig[opItem, opItem]{Name: "patchItem", Handle: store.patch},
	})
	if err != nil {
		t.Fatal(err)
	}
	return fields
}

func opArgsString(args graphql.FieldConfigArgument) string {
	var list []string
	for name, arg := range args {
		list = append(list, name+": "+arg.Type.String())
	}
	slices.Sort(list)
	return strings.Join(list, ", ")
}

// The arguments of each field are those ArgsOf derives for its operation,
// and each field returns the object, nullable.
func TestRegisterMutations_Fields(t *testing.T) {
	fields := opItemFields(t, &opItemStore{})
	reg := graphql.NewTypeRegistry()
	for name, op := range map[string]graphql.Operation{"createItem": graphql.Create, "updateItem": graphql.Update, "patchItem": graphql.Patch} {
		if got, want := opArgsString(fields[name].Args), opArgsString(graphql.ArgsOf[opItem](reg, op)); got != want {
			t.Errorf("%s args = %s, want %s", name, got, want)
		}
		if got := fields[name].Type.String(); got != "opItem" {
			t.Errorf("%s type = %s, want opItem", name, got)
		}
	}
	if got := opArgsString(fields["createItem"].Args); got != "name: String!, note: String" {
		t.Errorf("createItem args = %s", got)
	}
	if got := opArgsString(fields["patchItem"].Args); got != "id: Int!, name: String, note: String" {
		t.Errorf("patchItem args = %s", got)
	}
}

func TestRegisterMutations_Handle(t *testing.T) {
	store := &opItemStore{items: map[int]opItem{}}
	schema := opMutationSchema(t, opItemFields(t, store))
	cases := []struct{ query, want string }{
		{`mutation { createItem(name: "Lamp", note: "red") { id name note } }`, `{"data":{"createItem":{"id":1,"name":"Lamp","note":"red"}}}`},
		{`mutation { patchItem(id: 1, name: "Desk lamp") { name note } }`, `{"data":{"patchItem":{"name":"Desk lamp","note":"red"}}}`},
		{`mutation { patchItem(id: 1, note: null) { name note } }`, `{"data":{"patchItem":{"name":"Desk lamp","note":null}}}`},
		{`mutation { updateItem(id: 1, name: "Lamp") { name note } }`, `{"data":{"updateItem":{"name":"Lamp","note":null}}}`},
		// A failed mutation nulls only its own field.
		{
			`mutation { a: updateItem(id: 9, name: "x") { id } b: createItem(name: "Chair") { id } }`,
			`{"data":{"a":null,"b":{"id":2}},"errors":[{"message":"no such item","locations":[{"line":1,"column":12}],"path":["a"]}]}`,
		},
	}
	for _, c := range cases {
		if got := opDo(t, schema, c.query); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.query, got, c.want)
		}
	}
}

func TestRegisterMutations_DecodingError(t *testing.T) {
	called := false
	fields := graphql.Fields{}
	err := graphql.RegisterMutations(fields, graphql.NewTypeRegistry(), graphql.MutationsConfig[opItem]{
		Patch: graphql.OperationConfig[opItem, opItem]{
			Name: "patchItem",
			Handle: func(graphql.OperationParams[opItem]) (opItem, error) {
				called = true
				return opItem{}, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 1 {
		t.Errorf("fields = %v, want only patchItem", fields)
	}
	_, err = fields["patchItem"].Resolve(graphql.ResolveParams{Args: map[string]interface{}{"id": "one"}})
	if err == nil || called {
		t.Errorf("err = %v, called = %v; want a decoding error and no call", err, called)
	}
}

type opTopic struct {
	ID    int    `json:"id" gql:"key"`
	Title string `json:"title" gql:"input"`
}

// One resolver for each operation serves every model, which it finds in the
// metadata of the field or of the type the field returns.
func TestRegisterMutations_SharedResolvers(t *testing.T) {
	const modelKey = "model"
	resolverFor := func(op graphql.Operation) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			model, ok := graphql.MetadataValue[reflect.Type](p.Info.FieldMetadata(), modelKey)
			if !ok {
				model, ok = graphql.MetadataValue[reflect.Type](p.Info.ReturnTypeMetadata(), modelKey)
			}
			if !ok {
				return nil, errors.New("no model")
			}
			if p.Info.ReturnType.Name() == "Payload" {
				return map[string]interface{}{"model": model.Name()}, nil
			}
			// Each model's object reads its own Go type.
			label := fmt.Sprintf("%v %v", op, model.Name())
			switch model {
			case reflect.TypeFor[opItem]():
				return opItem{ID: len(p.Args), Name: label}, nil
			default:
				return opTopic{Title: label}, nil
			}
		}
	}
	create, update := resolverFor(graphql.Create), resolverFor(graphql.Update)
	reg := graphql.NewTypeRegistry()
	fields := graphql.Fields{}
	itemMeta := graphql.NewMetadata(map[string]interface{}{modelKey: reflect.TypeFor[opItem]()})
	graphql.ObjectOf[opItem](reg, graphql.ObjectOfConfig{Metadata: itemMeta})
	graphql.ObjectOf[opTopic](reg, graphql.ObjectOfConfig{Metadata: graphql.NewMetadata(map[string]interface{}{modelKey: reflect.TypeFor[opTopic]()})})
	payload := graphql.NewObject(graphql.ObjectConfig{Name: "Payload", Fields: graphql.Fields{"model": &graphql.Field{Type: graphql.String}}})
	if err := graphql.RegisterMutations(fields, reg, graphql.MutationsConfig[opItem]{
		Create: graphql.OperationConfig[opItem, opItem]{Name: "createItem", Resolve: create},
		Update: graphql.OperationConfig[opItem, opItem]{Name: "updateItemPayload", Type: payload, Metadata: itemMeta, Resolve: update},
	}); err != nil {
		t.Fatal(err)
	}
	if err := graphql.RegisterMutations(fields, reg, graphql.MutationsConfig[opTopic]{
		Create: graphql.OperationConfig[opTopic, opTopic]{Name: "createTopic", Resolve: create},
	}); err != nil {
		t.Fatal(err)
	}
	got := opDo(t, opMutationSchema(t, fields), `mutation {
		createItem(name: "Lamp") { id name }
		createTopic(title: "Go") { title }
		updateItemPayload(id: 1, name: "Desk") { model }
	}`)
	want := `{"data":{"createItem":{"id":1,"name":"Create opItem"},"createTopic":{"title":"Create opTopic"},"updateItemPayload":{"model":"opItem"}}}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestRegisterMutations_ConfigErrors(t *testing.T) {
	type config = graphql.MutationsConfig[opItem]
	type op = graphql.OperationConfig[opItem, opItem]
	resolve := func(graphql.ResolveParams) (interface{}, error) { return nil, nil }
	handle := func(graphql.OperationParams[opItem]) (opItem, error) { return opItem{}, nil }
	cases := []struct {
		name   string
		fields graphql.Fields
		reg    *graphql.TypeRegistry
		config config
		want   string
	}{
		{"nil fields", nil, graphql.NewTypeRegistry(), config{Create: op{Name: "a", Resolve: resolve}}, "Fields map is nil"},
		{"nil registry", graphql.Fields{}, nil, config{Create: op{Name: "a", Resolve: resolve}}, "TypeRegistry is nil"},
		{"no name", graphql.Fields{}, graphql.NewTypeRegistry(), config{Update: op{Resolve: resolve}}, "the Update field has no name"},
		{"no callback", graphql.Fields{}, graphql.NewTypeRegistry(), config{Patch: op{Name: "a"}}, "sets neither Handle nor Resolve"},
		{"args with handle", graphql.Fields{}, graphql.NewTypeRegistry(), config{Create: op{Name: "a", Handle: handle, Args: graphql.FieldConfigArgument{}}}, "sets Args with Handle"},
		{"duplicate", graphql.Fields{}, graphql.NewTypeRegistry(), config{Create: op{Name: "a", Handle: handle}, Patch: op{Name: "a", Handle: handle}}, "more than one field is named a"},
		{"existing", graphql.Fields{"b": &graphql.Field{Type: graphql.Int}}, graphql.NewTypeRegistry(), config{Create: op{Name: "a", Handle: handle}, Update: op{Name: "b", Handle: handle}}, "already has a field named b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := maps.Clone(c.fields)
			err := graphql.RegisterMutations(c.fields, c.reg, c.config)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to contain %q", err, c.want)
			}
			if !maps.Equal(c.fields, before) {
				t.Errorf("fields changed: %v", c.fields)
			}
		})
	}

	fields := graphql.Fields{}
	err := graphql.RegisterMutations(fields, graphql.NewTypeRegistry(), graphql.MutationsConfig[*opItem]{
		Create: graphql.OperationConfig[*opItem, *opItem]{Name: "a", Resolve: resolve},
	})
	if want := "must be a struct type, got *unit_test.opItem"; err == nil || !strings.Contains(err.Error(), want) || len(fields) != 0 {
		t.Errorf("err = %v, fields = %v; want %q and no field", err, fields, want)
	}
	if err := graphql.RegisterMutations(fields, graphql.NewTypeRegistry(), config{}); err != nil || len(fields) != 0 {
		t.Errorf("zero config: err = %v, fields = %v", err, fields)
	}
}

type opAddress struct {
	City string  `json:"city" gql:"input"`
	Zip  *string `json:"zip" gql:"input"`
}

type opLine struct {
	Name string  `json:"name" gql:"input"`
	Note *string `json:"note" gql:"input"`
	Unit string  `json:"unit" gql:"create;update?"`
}

type opRecord struct {
	ID      int                      `json:"id" gql:"key"`
	Name    string                   `json:"name" gql:"input"`
	Code    sql.NullString           `json:"code" gql:"input"`
	Tag     graphql.Optional[string] `json:"tag" gql:"input"`
	Address opAddress                `json:"address" gql:"input"`
	Lines   []opLine                 `json:"lines" gql:"input"`
}

// A patch gives a null only to fields that can hold one: a null for a
// field whose Go type has none is a field error before Handle runs, instead
// of its zero value.
func TestRegisterMutations_PatchNull(t *testing.T) {
	var given []string
	register := func(t *testing.T, mode graphql.CoercionMode) graphql.Schema {
		t.Helper()
		fields := graphql.Fields{}
		reg := graphql.NewTypeRegistry()
		err := graphql.RegisterMutations(fields, reg, graphql.MutationsConfig[opRecord]{
			Patch: graphql.OperationConfig[opRecord, opRecord]{
				Name: "patchRecord",
				Handle: func(p graphql.OperationParams[opRecord]) (opRecord, error) {
					given = p.Given.Leaves()
					return p.Input, nil
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		// The raw path decodes with ArgsAsGiven, which keeps the zero value.
		fields["rawPatch"] = &graphql.Field{
			Type: graphql.String,
			Args: graphql.ArgsOf[opRecord](reg, graphql.Patch),
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				record, g, err := graphql.ArgsAsGiven[opRecord](p)
				return fmt.Sprintf("%q %v", record.Name, g.Leaves()), err
			},
		}
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}}}),
			Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
			Coercion: graphql.CoercionConfig{Mode: mode},
		})
		if err != nil {
			t.Fatal(err)
		}
		return schema
	}
	spec := register(t, graphql.CoercionSpec)
	cases := []struct {
		query, want string
		given       []string
	}{
		{
			`mutation { patchRecord(id: 1, name: null) { id } }`,
			`{"data":{"patchRecord":null},"errors":[{"message":"graphql: argument name cannot be null: field Name of type string has no null","locations":[{"line":1,"column":12}],"path":["patchRecord"]}]}`,
			nil,
		},
		{
			`mutation { patchRecord(id: 1, address: {city: null}) { id } }`,
			`{"data":{"patchRecord":null},"errors":[{"message":"graphql: argument address.city cannot be null: field Address.City of type string has no null","locations":[{"line":1,"column":12}],"path":["patchRecord"]}]}`,
			nil,
		},
		{
			`mutation { patchRecord(id: 1, address: null) { id } }`,
			`{"data":{"patchRecord":null},"errors":[{"message":"graphql: argument address cannot be null: field Address of type unit_test.opAddress has no null","locations":[{"line":1,"column":12}],"path":["patchRecord"]}]}`,
			nil,
		},
		{
			`mutation { patchRecord(id: 1, lines: [{name: "a"}, {name: "b", unit: null}]) { id } }`,
			`{"data":{"patchRecord":null},"errors":[{"message":"graphql: argument lines[1].unit cannot be null: field Lines.Unit of type string has no null","locations":[{"line":1,"column":12}],"path":["patchRecord"]}]}`,
			nil,
		},
		{
			`mutation { patchRecord(id: 1, lines: [{name: "a"}, {name: null}]) { id } }`,
			`{"data":null,"errors":[{"message":"Argument \"lines\" has invalid value [{name: \"a\"}, {name: null}].\nIn element #1: In field \"name\": Expected \"String!\", found null.","locations":[{"line":1,"column":38}]}]}`,
			nil,
		},
		{
			`mutation { patchRecord(id: 1, lines: [{note: "a"}]) { id } }`,
			`{"data":null,"errors":[{"message":"Argument \"lines\" has invalid value [{note: \"a\"}].\nIn element #0: In field \"name\": Expected \"String!\", found null.","locations":[{"line":1,"column":38}]}]}`,
			nil,
		},
		{
			`mutation { patchRecord(id: 1, lines: [{name: "a", note: null}]) { id } }`,
			`{"data":{"patchRecord":{"id":1}}}`,
			[]string{"ID", "Lines"},
		},
		{
			`mutation { patchRecord(id: 1, code: null, tag: null, address: {zip: null}) { id } }`,
			`{"data":{"patchRecord":{"id":1}}}`,
			[]string{"ID", "Code", "Tag", "Address.Zip"},
		},
		{
			`mutation { rawPatch(id: 1, name: null) }`,
			`{"data":{"rawPatch":"\"\" [ID Name]"}}`,
			nil,
		},
	}
	for _, c := range cases {
		given = nil
		if got := opDo(t, spec, c.query); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.query, got, c.want)
		}
		if !slices.Equal(given, c.given) {
			t.Errorf("%s: given = %v, want %v", c.query, given, c.given)
		}
	}

	// The default coercion drops the null, so the field is not given.
	given = nil
	got := opDo(t, register(t, graphql.CoercionLegacy), `mutation { patchRecord(id: 1, name: null) { id } }`)
	if want := `{"data":{"patchRecord":{"id":1}}}`; got != want || !slices.Equal(given, []string{"ID"}) {
		t.Errorf("legacy: got %s, given %v", got, given)
	}
}

type opDims struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type opShape struct {
	ID   int      `json:"id" gql:"key"`
	Dims []opDims `json:"dims" gql:"input"`
}

// The value of a scalar is the scalar's to define: a null inside it, even in
// list items, decodes as before.
func TestRegisterMutations_PatchNullInScalar(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	dims := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Dims",
		Serialize: func(value interface{}) interface{} { return value },
		ParseValue: func(value interface{}) interface{} {
			return value
		},
		ParseLiteral: func(valueAST ast.Value) interface{} {
			return map[string]interface{}{"width": 3, "height": nil}
		},
	})
	if err := graphql.ConfigureType[opDims](reg, graphql.ScalarOfConfig{Scalar: dims}); err != nil {
		t.Fatal(err)
	}
	var got []opDims
	fields := graphql.Fields{}
	err := graphql.RegisterMutations(fields, reg, graphql.MutationsConfig[opShape]{
		Patch: graphql.OperationConfig[opShape, opShape]{
			Name: "patchShape",
			Type: graphql.Boolean,
			Handle: func(p graphql.OperationParams[opShape]) (opShape, error) {
				got = p.Input.Dims
				return p.Input, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := opDo(t, opMutationSchema(t, fields), `mutation { patchShape(id: 1, dims: [x]) }`)
	if !strings.Contains(out, `"data":{"patchShape":`) || strings.Contains(out, "errors") || len(got) != 1 || got[0] != (opDims{Width: 3}) {
		t.Errorf("got %s, dims %v", out, got)
	}
}

type opHooked struct {
	ID   int      `json:"id" gql:"key"`
	Name string   `json:"name" gql:"input"`
	Hook func()   `json:"hook" gql:"input"`
	Done chan int `json:"done" gql:"input"`
}

// Every Go type whose zero value is nil takes a null, such as the func and
// chan types a custom scalar may give a field.
func TestRegisterMutations_PatchNullNilKinds(t *testing.T) {
	fields := graphql.Fields{}
	err := graphql.RegisterMutations(fields, graphql.NewTypeRegistry(), graphql.MutationsConfig[opHooked]{
		Patch: graphql.OperationConfig[opHooked, opHooked]{
			Name:   "patchHooked",
			Handle: func(p graphql.OperationParams[opHooked]) (opHooked, error) { return p.Input, nil },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolve := fields["patchHooked"].Resolve
	if _, err := resolve(graphql.ResolveParams{Args: map[string]interface{}{"id": 1, "hook": nil, "done": nil}}); err != nil {
		t.Errorf("null func and chan: %v", err)
	}
	if _, err := resolve(graphql.ResolveParams{Args: map[string]interface{}{"id": 1, "name": nil}}); err == nil {
		t.Error("null string: want an error")
	}
}

type opPageArgs struct {
	Offset int `json:"offset" gql:"default:0"`
	Limit  int `json:"limit" gql:"default:2"`
}

func opPage(p graphql.OperationParams[opPageArgs]) (graphql.Page[opProduct], error) {
	end := min(p.Input.Offset+p.Input.Limit, len(opProducts))
	total := len(opProducts)
	return graphql.Page[opProduct]{
		Items:       opProducts[min(p.Input.Offset, end):end],
		HasNextPage: end < len(opProducts),
		TotalCount:  &total,
	}, nil
}

func TestRegisterQueries_Page(t *testing.T) {
	fields := graphql.Fields{}
	reg := graphql.NewTypeRegistry()
	err := graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[opProduct, opGetArgs, opPageArgs]{
		List: graphql.OperationConfig[opPageArgs, []opProduct]{
			Name: "productList",
			Handle: func(graphql.OperationParams[opPageArgs]) ([]opProduct, error) {
				return opProducts, nil
			},
		},
		Page: graphql.OperationConfig[opPageArgs, graphql.Page[opProduct]]{Name: "products", Handle: opPage},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := fields["products"].Type; got != graphql.PageOf[opProduct](reg, graphql.PageOfConfig{}) {
		t.Errorf("Page type = %v, want the nullable page of PageOf", got)
	}
	if got := fields["productList"].Type.String(); got != "[opProduct!]" {
		t.Errorf("List type = %v", got)
	}
	if got := opArgsString(fields["products"].Args); got != "limit: Int!, offset: Int!" {
		t.Errorf("Page args = %s", got)
	}
	schema := opSchema(t, fields)
	cases := []struct{ query, want string }{
		{`{ products { items { id } hasNextPage totalCount } }`, `{"data":{"products":{"hasNextPage":true,"items":[{"id":1},{"id":2}],"totalCount":3}}}`},
		{`{ products(offset: 2) { items { name } hasNextPage } }`, `{"data":{"products":{"hasNextPage":false,"items":[{"name":"Chair"}]}}}`},
		{`{ products(offset: 5) { items { name } } }`, `{"data":{"products":{"items":[]}}}`},
	}
	for _, c := range cases {
		if got := opDo(t, schema, c.query); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.query, got, c.want)
		}
	}

	err = graphql.RegisterQueries(graphql.Fields{}, reg, graphql.QueriesConfig[opProduct, opGetArgs, opPageArgs]{
		Page: graphql.OperationConfig[opPageArgs, graphql.Page[opProduct]]{Handle: opPage},
	})
	if err == nil || !strings.Contains(err.Error(), "the Page field has no name") {
		t.Errorf("err = %v, want a Page config error", err)
	}
}

// One page resolver serves two models, which it finds in the metadata of
// the field, since the type it returns is the page.
func TestRegisterQueries_PageSharedResolver(t *testing.T) {
	const modelKey = "model"
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		model, ok := graphql.MetadataValue[reflect.Type](p.Info.FieldMetadata(), modelKey)
		switch {
		case !ok:
			return nil, errors.New("no model")
		case model == reflect.TypeFor[opCategory]():
			return graphql.Page[opCategory]{Items: []opCategory{{1, "Home"}}}, nil
		}
		return graphql.Page[opProduct]{Items: opProducts[:1], HasNextPage: true}, nil
	}
	fields := graphql.Fields{}
	reg := graphql.NewTypeRegistry()
	meta := func(model reflect.Type) graphql.Metadata {
		return graphql.NewMetadata(map[string]interface{}{modelKey: model})
	}
	if err := graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[opProduct, graphql.NoArgs, opPageArgs]{
		Page: graphql.OperationConfig[opPageArgs, graphql.Page[opProduct]]{Name: "products", Metadata: meta(reflect.TypeFor[opProduct]()), Resolve: resolve},
	}); err != nil {
		t.Fatal(err)
	}
	if err := graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[opCategory, graphql.NoArgs, opPageArgs]{
		Page: graphql.OperationConfig[opPageArgs, graphql.Page[opCategory]]{Name: "categories", Metadata: meta(reflect.TypeFor[opCategory]()), Resolve: resolve},
	}); err != nil {
		t.Fatal(err)
	}
	if fields["products"].Type.Name() != "opProductPage" || fields["categories"].Type.Name() != "opCategoryPage" {
		t.Errorf("page types = %v, %v", fields["products"].Type, fields["categories"].Type)
	}
	got := opDo(t, opSchema(t, fields), `{ products { items { name } hasNextPage } categories { items { title } hasNextPage } }`)
	want := `{"data":{"categories":{"hasNextPage":false,"items":[{"title":"Home"}]},"products":{"hasNextPage":true,"items":[{"name":"Lamp"}]}}}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

type opConnArgs struct {
	graphql.ConnectionArgs
	Search *string `json:"search"`
}

type opConnBase struct{ graphql.ConnectionArgs }

// The fields of ConnectionArgs reach the arguments through embedded structs
// and pointers, but not through a named field or past a field that shadows
// them.
func TestRegisterQueries_ConnectionArgsShapes(t *testing.T) {
	type nested struct{ opConnBase }
	type pointer struct{ *graphql.ConnectionArgs }
	type named struct {
		graphql.ConnectionArgs `json:"page"`
	}
	type shadowed struct {
		graphql.ConnectionArgs
		First string
	}
	type hidden struct {
		graphql.ConnectionArgs `gql:"-"`
	}
	resolve := func(graphql.ResolveParams) (interface{}, error) { return nil, nil }
	accepted := func(err error) bool { return err == nil }
	refused := func(err error) bool {
		return err != nil && strings.Contains(err.Error(), "do not embed ConnectionArgs")
	}
	register := func(t *testing.T, ok func(error) bool, err error, fields graphql.Fields) {
		t.Helper()
		if !ok(err) {
			t.Fatalf("err = %v", err)
		}
		if err == nil && opArgsString(fields["c"].Args) != "after: String, before: String, first: Int, last: Int" {
			t.Errorf("args = %s", opArgsString(fields["c"].Args))
		}
	}
	t.Run("nested", func(t *testing.T) {
		fields := graphql.Fields{}
		register(t, accepted, graphql.RegisterQueries(fields, graphql.NewTypeRegistry(), graphql.QueriesConfig[opProduct, graphql.NoArgs, nested]{
			Connection: graphql.OperationConfig[nested, graphql.Connection[opProduct]]{Name: "c", Resolve: resolve},
		}), fields)
	})
	t.Run("pointer", func(t *testing.T) {
		fields := graphql.Fields{}
		register(t, accepted, graphql.RegisterQueries(fields, graphql.NewTypeRegistry(), graphql.QueriesConfig[opProduct, graphql.NoArgs, pointer]{
			Connection: graphql.OperationConfig[pointer, graphql.Connection[opProduct]]{Name: "c", Resolve: resolve},
		}), fields)
	})
	t.Run("named", func(t *testing.T) {
		register(t, refused, graphql.RegisterQueries(graphql.Fields{}, graphql.NewTypeRegistry(), graphql.QueriesConfig[opProduct, graphql.NoArgs, named]{
			Connection: graphql.OperationConfig[named, graphql.Connection[opProduct]]{Name: "c", Resolve: resolve},
		}), nil)
	})
	t.Run("shadowed", func(t *testing.T) {
		register(t, refused, graphql.RegisterQueries(graphql.Fields{}, graphql.NewTypeRegistry(), graphql.QueriesConfig[opProduct, graphql.NoArgs, shadowed]{
			Connection: graphql.OperationConfig[shadowed, graphql.Connection[opProduct]]{Name: "c", Resolve: resolve},
		}), nil)
	})
	t.Run("hidden", func(t *testing.T) {
		register(t, refused, graphql.RegisterQueries(graphql.Fields{}, graphql.NewTypeRegistry(), graphql.QueriesConfig[opProduct, graphql.NoArgs, hidden]{
			Connection: graphql.OperationConfig[hidden, graphql.Connection[opProduct]]{Name: "c", Resolve: resolve},
		}), nil)
	})
}

func TestRegisterQueries_Connection(t *testing.T) {
	fields := graphql.Fields{}
	reg := graphql.NewTypeRegistry()
	err := graphql.RegisterQueries(fields, reg, graphql.QueriesConfig[opProduct, graphql.NoArgs, opConnArgs]{
		Connection: graphql.OperationConfig[opConnArgs, graphql.Connection[opProduct]]{
			Name: "products",
			Handle: func(p graphql.OperationParams[opConnArgs]) (graphql.Connection[opProduct], error) {
				var found []opProduct
				for _, product := range opProducts {
					if p.Input.Search == nil || strings.Contains(product.Name, *p.Input.Search) {
						found = append(found, product)
					}
				}
				return graphql.ConnectionFromSlice(found, p.Input.ConnectionArgs)
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := fields["products"].Type; got != graphql.ConnectionOf[opProduct](reg, graphql.ConnectionOfConfig{}) {
		t.Errorf("Connection type = %v, want the nullable connection of ConnectionOf", got)
	}
	if got := opArgsString(fields["products"].Args); got != "after: String, before: String, first: Int, last: Int, search: String" {
		t.Errorf("Connection args = %s", got)
	}
	schema := opSchema(t, fields)
	cases := []struct{ query, want string }{
		{`{ products(first: 2) { edges { node { id } } pageInfo { hasNextPage endCursor } } }`,
			`{"data":{"products":{"edges":[{"node":{"id":1}},{"node":{"id":2}}],"pageInfo":{"endCursor":"YXJyYXljb25uZWN0aW9uOjE=","hasNextPage":true}}}}`},
		{`{ products(first: 2, after: "YXJyYXljb25uZWN0aW9uOjE=") { edges { node { name } } pageInfo { hasNextPage } } }`,
			`{"data":{"products":{"edges":[{"node":{"name":"Chair"}}],"pageInfo":{"hasNextPage":false}}}}`},
		{`{ products(search: "a", last: 1) { edges { node { name } } pageInfo { hasPreviousPage } } }`,
			`{"data":{"products":{"edges":[{"node":{"name":"Chair"}}],"pageInfo":{"hasPreviousPage":true}}}}`},
		{`{ products(after: "x") { edges { cursor } } }`,
			`{"data":{"products":null},"errors":[{"message":"graphql: invalid cursor \"x\"","locations":[{"line":1,"column":3}],"path":["products"]}]}`},
	}
	for _, c := range cases {
		if got := opDo(t, schema, c.query); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.query, got, c.want)
		}
	}

	resolve := func(graphql.ResolveParams) (interface{}, error) { return nil, nil }
	err = graphql.RegisterQueries(graphql.Fields{}, reg, graphql.QueriesConfig[opProduct, graphql.NoArgs, opPageArgs]{
		Connection: graphql.OperationConfig[opPageArgs, graphql.Connection[opProduct]]{Name: "products", Resolve: resolve},
	})
	if want := "the arguments of field products, unit_test.opPageArgs, do not embed ConnectionArgs"; err == nil || err.Error() != "graphql: "+want {
		t.Errorf("err = %v, want %q", err, want)
	}
	err = graphql.RegisterQueries(graphql.Fields{}, reg, graphql.QueriesConfig[opProduct, graphql.NoArgs, int]{
		Connection: graphql.OperationConfig[int, graphql.Connection[opProduct]]{Name: "products", Resolve: resolve},
	})
	if err == nil || !strings.Contains(err.Error(), "int, do not embed ConnectionArgs") {
		t.Errorf("err = %v, want arguments that are not a struct refused", err)
	}
	err = graphql.RegisterQueries(graphql.Fields{}, reg, graphql.QueriesConfig[opProduct, graphql.NoArgs, opConnArgs]{
		Connection: graphql.OperationConfig[opConnArgs, graphql.Connection[opProduct]]{Resolve: resolve},
	})
	if err == nil || !strings.Contains(err.Error(), "the Connection field has no name") {
		t.Errorf("err = %v, want a Connection config error", err)
	}
}

// Delete takes the keys of the model and returns the deleted record, or
// null when nothing matched.
func TestRegisterMutations_Delete(t *testing.T) {
	store := &opItemStore{items: map[int]opItem{1: {ID: 1, Name: "Lamp"}}}
	fields := graphql.Fields{}
	reg := graphql.NewTypeRegistry()
	err := graphql.RegisterMutations(fields, reg, graphql.MutationsConfig[opItem]{
		Delete: graphql.OperationConfig[opItem, *opItem]{
			Name: "deleteItem",
			Handle: func(p graphql.OperationParams[opItem]) (*opItem, error) {
				item, ok := store.items[p.Input.ID]
				if !ok {
					return nil, nil
				}
				delete(store.items, item.ID)
				return &item, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := opArgsString(fields["deleteItem"].Args), opArgsString(graphql.ArgsOf[opItem](reg, graphql.Delete)); got != want || got != "id: Int!" {
		t.Errorf("args = %s, want %s and id: Int!", got, want)
	}
	if got := fields["deleteItem"].Type.String(); got != "opItem" {
		t.Errorf("type = %s, want opItem", got)
	}
	schema := opMutationSchema(t, fields)
	cases := []struct{ query, want string }{
		{`mutation { deleteItem(id: 1) { id name } }`, `{"data":{"deleteItem":{"id":1,"name":"Lamp"}}}`},
		{`mutation { deleteItem(id: 1) { id } }`, `{"data":{"deleteItem":null}}`},
	}
	for _, c := range cases {
		if got := opDo(t, schema, c.query); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.query, got, c.want)
		}
	}
	if _, err := fields["deleteItem"].Resolve(graphql.ResolveParams{Args: map[string]interface{}{"id": "one"}}); err == nil {
		t.Error("an id that does not fit decoded")
	}

	resolve := func(p graphql.ResolveParams) (interface{}, error) { return opItem{ID: 7}, nil }
	raw := graphql.Fields{}
	if err := graphql.RegisterMutations(raw, graphql.NewTypeRegistry(), graphql.MutationsConfig[opItem]{
		Delete: graphql.OperationConfig[opItem, *opItem]{Name: "deleteItem", Resolve: resolve},
	}); err != nil {
		t.Fatal(err)
	}
	if got := opDo(t, opMutationSchema(t, raw), `mutation { deleteItem(id: 7) { id } }`); got != `{"data":{"deleteItem":{"id":7}}}` {
		t.Errorf("raw delete: %s", got)
	}
	err = graphql.RegisterMutations(graphql.Fields{}, graphql.NewTypeRegistry(), graphql.MutationsConfig[opItem]{
		Delete: graphql.OperationConfig[opItem, *opItem]{Resolve: resolve},
	})
	if err == nil || !strings.Contains(err.Error(), "the Delete field has no name") {
		t.Errorf("err = %v, want a Delete config error", err)
	}
}
