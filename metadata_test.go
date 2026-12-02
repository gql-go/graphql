package graphql_test

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/testutil"
)

func meta(key string, value interface{}) graphql.Metadata {
	return graphql.NewMetadata(map[string]interface{}{key: value})
}

func metaValue(t *testing.T, m graphql.Metadata, want interface{}) {
	t.Helper()
	got, ok := m.Get("k")
	if !ok || got != want {
		t.Errorf("Get(%q) = %v, %v; want %v, true", "k", got, ok, want)
	}
}

func TestNewMetadata(t *testing.T) {
	source := map[string]interface{}{"b": 2, "a": 1}
	m := graphql.NewMetadata(source)
	source["a"] = "changed"
	source["c"] = 3

	if got, ok := m.Get("a"); !ok || got != 1 {
		t.Errorf("Get(a) = %v, %v; want 1, true (a copy of the map)", got, ok)
	}
	if _, ok := m.Get("c"); ok {
		t.Error("Get(c) found a key added to the source map after NewMetadata")
	}
	if got := m.Keys(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("Keys() = %v, want [a b]", got)
	}

	for name, empty := range map[string]graphql.Metadata{
		"zero value": {},
		"nil map":    graphql.NewMetadata(nil),
		"empty map":  graphql.NewMetadata(map[string]interface{}{}),
	} {
		if _, ok := empty.Get("a"); ok {
			t.Errorf("%s: Get found a key", name)
		}
		if keys := empty.Keys(); keys != nil {
			t.Errorf("%s: Keys() = %v, want nil", name, keys)
		}
		if empty != (graphql.Metadata{}) {
			t.Errorf("%s: not equal to the zero value", name)
		}
	}

	copied := m
	if copied != m {
		t.Error("a copy of a Metadata value is not equal to it")
	}
	same := map[string]interface{}{"a": 1}
	first, second := graphql.NewMetadata(same), graphql.NewMetadata(same)
	if first == second {
		t.Error("Metadata from different NewMetadata calls compare equal")
	}
}

// The comparable config and definition structs must stay comparable.
var (
	_ = graphql.ArgumentConfig{} == graphql.ArgumentConfig{}
	_ = graphql.Argument{} == graphql.Argument{}
	_ = graphql.EnumValueConfig{} == graphql.EnumValueConfig{}
	_ = graphql.EnumValueDefinition{} == graphql.EnumValueDefinition{}
	_ = graphql.InputObjectConfig{} == graphql.InputObjectConfig{}
	_ = graphql.InputObjectFieldConfig{} == graphql.InputObjectFieldConfig{}
	_ = graphql.InputObjectField{} == graphql.InputObjectField{}
)

func metadataSchema(t *testing.T, withMetadata bool) graphql.Schema {
	t.Helper()
	m := func(v interface{}) graphql.Metadata {
		if !withMetadata {
			return graphql.Metadata{}
		}
		return meta("k", v)
	}
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:     "Node",
		Metadata: m("interface"),
		Fields: graphql.Fields{
			"id": &graphql.Field{Type: graphql.ID, Metadata: m("interface field")},
		},
	})
	color := graphql.NewEnum(graphql.EnumConfig{
		Name:     "Color",
		Metadata: m("enum"),
		Values: graphql.EnumValueConfigMap{
			"RED": &graphql.EnumValueConfig{Value: 1, Metadata: m("enum value")},
		},
	})
	date := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Date",
		Metadata:     m("scalar"),
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: graphql.String.ParseLiteral,
	})
	filter := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:     "Filter",
		Metadata: m("input object"),
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{
				"color": &graphql.InputObjectFieldConfig{Type: color, Metadata: m("input field")},
			}
		}),
	})
	book := graphql.NewObject(graphql.ObjectConfig{
		Name:       "Book",
		Metadata:   m("object"),
		Interfaces: []*graphql.Interface{node},
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			return graphql.Fields{
				"id":        &graphql.Field{Type: graphql.ID, Metadata: m("field")},
				"published": &graphql.Field{Type: date},
			}
		}),
	})
	search := graphql.NewUnion(graphql.UnionConfig{
		Name:     "SearchResult",
		Metadata: m("union"),
		Types:    []*graphql.Object{book},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return book
		},
	})
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"books": &graphql.Field{
				Type: graphql.NewList(book),
				Args: graphql.FieldConfigArgument{
					"filter": &graphql.ArgumentConfig{Type: filter, Metadata: m("argument")},
				},
			},
			"search": &graphql.Field{Type: search},
		},
	})
	query.AddFieldConfig("added", &graphql.Field{Type: graphql.String, Metadata: m("added field")})
	cached := graphql.NewDirective(graphql.DirectiveConfig{
		Name:      "cached",
		Metadata:  m("directive"),
		Locations: []string{graphql.DirectiveLocationField},
		Args: graphql.FieldConfigArgument{
			"ttl": &graphql.ArgumentConfig{Type: graphql.Int, Metadata: m("directive argument")},
		},
	})
	config := graphql.SchemaConfig{
		Query:      query,
		Directives: append(graphql.SpecifiedDirectives, cached),
	}
	if withMetadata {
		config.Metadata = meta("k", "schema")
	}
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestMetadata_SchemaElements(t *testing.T) {
	schema := metadataSchema(t, true)
	book := schema.Type("Book").(*graphql.Object)
	node := schema.Type("Node").(*graphql.Interface)
	color := schema.Type("Color").(*graphql.Enum)
	filter := schema.Type("Filter").(*graphql.InputObject)
	query := schema.QueryType()

	metaValue(t, schema.Metadata(), "schema")
	metaValue(t, book.Metadata(), "object")
	metaValue(t, book.Fields()["id"].Metadata, "field")
	metaValue(t, node.Metadata(), "interface")
	metaValue(t, node.Fields()["id"].Metadata, "interface field")
	metaValue(t, schema.Type("SearchResult").(*graphql.Union).Metadata(), "union")
	metaValue(t, color.Metadata(), "enum")
	metaValue(t, color.Values()[0].Metadata, "enum value")
	metaValue(t, schema.Type("Date").(*graphql.Scalar).Metadata(), "scalar")
	metaValue(t, filter.Metadata(), "input object")
	metaValue(t, filter.Fields()["color"].Metadata, "input field")
	metaValue(t, query.Fields()["books"].Args[0].Metadata, "argument")
	metaValue(t, query.Fields()["added"].Metadata, "added field")
	directive := schema.Directive("cached")
	metaValue(t, directive.Metadata, "directive")
	metaValue(t, directive.Args[0].Metadata, "directive argument")

	if _, ok := book.Fields()["published"].Metadata.Get("k"); ok {
		t.Error("a field without metadata has a value")
	}
	if _, ok := query.Metadata().Get("k"); ok {
		t.Error("an object without metadata has a value")
	}
}

func TestMetadata_SchemaWithoutMetadata(t *testing.T) {
	schema := metadataSchema(t, false)
	if _, ok := schema.Metadata().Get("k"); ok {
		t.Error("a schema without metadata has a value")
	}
}

func TestMetadata_ReadInResolver(t *testing.T) {
	var got []interface{}
	record := func(m graphql.Metadata) {
		v, _ := m.Get("k")
		got = append(got, v)
	}
	item := graphql.NewObject(graphql.ObjectConfig{
		Name:     "Item",
		Metadata: meta("k", "item type"),
		Fields:   graphql.Fields{"name": &graphql.Field{Type: graphql.String}},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Metadata: meta("k", "schema"),
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"items": &graphql.Field{
					Type:     graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(item))),
					Metadata: meta("k", "items field"),
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						record(graphql.GetNamed(p.Info.ReturnType).(*graphql.Object).Metadata())
						record(p.Info.ParentType.(*graphql.Object).Fields()[p.Info.FieldName].Metadata)
						record(p.Info.Schema.Metadata())
						return []interface{}{}, nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ items { name } }`}); len(r.Errors) > 0 {
		t.Fatal(r.Errors)
	}
	if want := []interface{}{"item type", "items field", "schema"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMetadata_NotInIntrospection(t *testing.T) {
	// Introspection lists types and fields in random order (#64), so lists
	// are sorted before comparing.
	introspect := func(schema graphql.Schema) string {
		r := graphql.Do(graphql.Params{Schema: schema, RequestString: testutil.IntrospectionQuery})
		if len(r.Errors) > 0 {
			t.Fatal(r.Errors)
		}
		b, err := json.Marshal(r.Data)
		if err != nil {
			t.Fatal(err)
		}
		var data interface{}
		if err := json.Unmarshal(b, &data); err != nil {
			t.Fatal(err)
		}
		b, err = json.Marshal(sortedLists(data))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	with, without := introspect(metadataSchema(t, true)), introspect(metadataSchema(t, false))
	if with != without {
		t.Error("introspection differs when metadata is set")
	}
}

// sortedLists returns v with every list sorted by the JSON of its items.
func sortedLists(v interface{}) interface{} {
	switch v := v.(type) {
	case map[string]interface{}:
		for k, item := range v {
			v[k] = sortedLists(item)
		}
	case []interface{}:
		keys := make([]string, len(v))
		for i, item := range v {
			v[i] = sortedLists(item)
			b, _ := json.Marshal(v[i])
			keys[i] = string(b)
		}
		sort.Sort(byKey{keys: keys, items: v})
	}
	return v
}

type byKey struct {
	keys  []string
	items []interface{}
}

func (s byKey) Len() int           { return len(s.keys) }
func (s byKey) Less(i, j int) bool { return s.keys[i] < s.keys[j] }
func (s byKey) Swap(i, j int) {
	s.keys[i], s.keys[j] = s.keys[j], s.keys[i]
	s.items[i], s.items[j] = s.items[j], s.items[i]
}

func TestMetadata_NotInJSON(t *testing.T) {
	values := []interface{}{
		graphql.ArgumentConfig{Type: graphql.Int, Metadata: meta("k", 1)},
		graphql.Argument{PrivateName: "a", Metadata: meta("k", 1)},
		graphql.InputObjectFieldConfig{Type: graphql.Int, Metadata: meta("k", 1)},
		graphql.EnumValueConfig{Value: 1, Metadata: meta("k", 1)},
		graphql.FieldDefinition{Name: "f", Metadata: meta("k", 1)},
	}
	for _, v := range values {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(b)), "metadata") {
			t.Errorf("%T marshals its metadata: %s", v, b)
		}
	}
}
