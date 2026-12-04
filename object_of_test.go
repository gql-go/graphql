package graphql_test

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
)

type ofBase struct {
	ID        uint `gql:"description:Database identifier."`
	CreatedAt time.Time
	DeletedAt sql.NullTime
}

type OfAudit struct {
	By     string
	Shared string
}

type ofTag struct {
	Name string
}

type ofAuthor struct {
	ofBase
	*OfAudit
	Shared   string `json:"shared"`
	Tag      ofTag  `json:"tag"`
	Name     string `gql:"description:Full name, as shown, with a colon: here."`
	Nickname sql.NullString
	Handle   string  `gql:"name:login;deprecated:Use nickname, not the login."`
	Email    *string `gql:"nonnull"`
	Rank     int     `gql:"nullable"`
	URLPath  string
	Ratio    float32
	Active   bool
	Small    int8
	Big      uint64
	Scores   []float64
	Fixed    [2]int
	Notes    []sql.NullString
	Count    sql.NullInt64
	Flag     sql.NullBool
	Weight   sql.NullFloat64
	Generic  sql.Null[int16]
	Books    []*ofBook
	Mentor   *ofAuthor
	Hidden   string `gql:"-"`
	Ignored  string `graphql:"-"`
	Password string `json:"-"`
	internal string
}

type ofBook struct {
	Title  string    `graphql:"title"`
	Author *ofAuthor `json:"author"`
}

func typeString(t graphql.Type) string { return t.String() }

func ofFields(t *testing.T, object *graphql.Object) map[string]*graphql.FieldDefinition {
	t.Helper()
	if err := object.Error(); err != nil {
		t.Fatal(err)
	}
	return object.Fields()
}

func TestObjectOf_Fields(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	author := graphql.ObjectOf[*ofAuthor](reg, graphql.ObjectOfConfig{Description: "A writer."})
	if author.Name() != "ofAuthor" || author.Description() != "A writer." {
		t.Errorf("name %q, description %q", author.Name(), author.Description())
	}
	fields := ofFields(t, author)
	want := map[string]string{
		"id":        "Int!",
		"createdAt": "DateTime!",
		"deletedAt": "DateTime",
		"by":        "String",
		"shared":    "String!",
		"tag":       "ofTag!",
		"name":      "String!",
		"nickname":  "String",
		"login":     "String!",
		"email":     "String!",
		"rank":      "Int",
		"urlPath":   "String!",
		"ratio":     "Float!",
		"active":    "Boolean!",
		"small":     "Int!",
		"big":       "Int!",
		"scores":    "[Float!]",
		"fixed":     "[Int!]!",
		"notes":     "[String]",
		"count":     "Int",
		"flag":      "Boolean",
		"weight":    "Float",
		"generic":   "Int",
		"books":     "[ofBook]",
		"mentor":    "ofAuthor",
	}
	for name, typ := range want {
		field, ok := fields[name]
		if !ok {
			t.Errorf("missing field %s", name)
			continue
		}
		if got := typeString(field.Type); got != typ {
			t.Errorf("%s: type %s, want %s", name, got, typ)
		}
	}
	if len(fields) != len(want) {
		names := []string{}
		for name := range fields {
			names = append(names, name)
		}
		t.Errorf("fields %v, want %d", names, len(want))
	}
	if d := fields["id"].Description; d != "Database identifier." {
		t.Errorf("id description %q", d)
	}
	if d := fields["name"].Description; d != "Full name, as shown, with a colon: here." {
		t.Errorf("name description %q", d)
	}
	if r := fields["login"].DeprecationReason; r != "Use nickname, not the login." {
		t.Errorf("login deprecation %q", r)
	}

	// Nested and recursive types are derived once.
	book := fields["books"].Type.(*graphql.List).OfType.(*graphql.Object)
	if book.Fields()["author"].Type != author || fields["mentor"].Type != author {
		t.Error("the recursive references are not the same object")
	}
	if again := graphql.ObjectOf[ofAuthor](reg, graphql.ObjectOfConfig{}); again != author {
		t.Error("deriving the same Go type again gives another object")
	}
}

func TestObjectOf_Execution(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	author := graphql.ObjectOf[ofAuthor](reg, graphql.ObjectOfConfig{
		Fields: graphql.Fields{
			"greeting": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					a, err := graphql.SourceAs[*ofAuthor](p)
					if err != nil {
						return nil, err
					}
					return "Hello, " + a.Name, nil
				},
			},
			// Replaces the derived field.
			"rank": &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) { return "top", nil }},
		},
	})
	email := "ursula@example.com"
	ursula := &ofAuthor{
		ofBase:   ofBase{ID: 7, CreatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		Shared:   "direct",
		Name:     "Ursula",
		Nickname: sql.NullString{String: "UKL", Valid: true},
		Handle:   "ukl",
		Email:    &email,
		Scores:   []float64{1.5},
		Notes:    []sql.NullString{{String: "a", Valid: true}, {}},
		Count:    sql.NullInt64{Int64: 3, Valid: true},
		Generic:  sql.Null[int16]{V: 4, Valid: true},
	}
	ursula.Books = []*ofBook{{Title: "Earthsea", Author: ursula}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"author": &graphql.Field{Type: author, Resolve: func(graphql.ResolveParams) (interface{}, error) { return ursula, nil }},
				"value":  &graphql.Field{Type: author, Resolve: func(graphql.ResolveParams) (interface{}, error) { return *ursula, nil }},
				"wrong":  &graphql.Field{Type: author, Resolve: func(graphql.ResolveParams) (interface{}, error) { return ofBook{}, nil }},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		author {
			id createdAt deletedAt by shared name nickname login email rank greeting
			scores notes count flag generic mentor { name }
			books { title author { name } }
		}
		value { id name }
		wrong { name }
	}`})
	out, _ := json.Marshal(result.Data)
	want := `{"author":{"books":[{"author":{"name":"Ursula"},"title":"Earthsea"}],"by":null,"count":3,"createdAt":"2026-01-02T00:00:00Z","deletedAt":null,"email":"ursula@example.com","flag":null,"generic":4,"greeting":"Hello, Ursula","id":7,"login":"ukl","mentor":null,"name":"Ursula","nickname":"UKL","notes":["a",null],"rank":"top","scores":[1.5],"shared":"direct"},"value":{"id":7,"name":"Ursula"},"wrong":null}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
	// "by" comes through the nil *OfAudit, so it is nullable; "wrong" has a
	// source of another type.
	if len(result.Errors) != 1 || result.Errors[0].Message != "graphql: source is graphql_test.ofBook, want graphql_test.ofAuthor" {
		t.Errorf("errors %v", result.Errors)
	}

	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		__type(name: "ofAuthor") { description fields(includeDeprecated: true) { name description isDeprecated deprecationReason } }
	}`})
	out, _ = json.Marshal(result.Data)
	for _, want := range []string{
		`{"deprecationReason":"Use nickname, not the login.","description":"","isDeprecated":true,"name":"login"}`,
		`{"deprecationReason":null,"description":"Database identifier.","isDeprecated":false,"name":"id"}`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("introspection %s\nwant it to contain %s", out, want)
		}
	}
}

type ofShallow struct {
	ofBase
	ID string
}

type ofTwiceA struct{ Code string }

type ofTwiceB struct{ Code string }

type ofEmbedding struct {
	ofShallow
	ofTwiceA
	ofTwiceB
	Named ofTwiceA `gql:"name:named"`
}

// Embedded structs follow Go's promotion rules.
func TestObjectOf_Embedded(t *testing.T) {
	fields := ofFields(t, graphql.ObjectOf[ofEmbedding](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}))
	if got := typeString(fields["id"].Type); got != "String!" {
		t.Errorf("id is %s, want the shallower String!", got)
	}
	if _, ok := fields["code"]; ok {
		t.Error("code is ambiguous at one depth and must be left out")
	}
	if got := typeString(fields["named"].Type); got != "ofTwiceA!" {
		t.Errorf("named is %s", got)
	}
	if _, ok := fields["createdAt"]; !ok {
		t.Error("createdAt from two levels down is missing")
	}
}

func TestLowerCamelNames(t *testing.T) {
	type names struct {
		ID         int
		URLPath    int
		HTTPServer int
		UserID     int
		A          int
	}
	fields := ofFields(t, graphql.ObjectOf[names](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}))
	for _, name := range []string{"id", "urlPath", "httpServer", "userID", "a"} {
		if _, ok := fields[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
}

type ofUnsupported struct{ Data map[string]string }

type ofBadTag struct {
	Name string `gql:"summary:typo"`
}

type ofConflict struct {
	Name string `gql:"nonnull;nullable"`
}

type ofEmpty struct{ hidden string }

type ofNested struct{ Inner ofUnsupported }

type ofAnonymous struct {
	Inner struct{ X int }
}

type ofBadEmbedded struct {
	ofBadTag
}

type ofBadName struct {
	Ünicode int
}

func TestObjectOf_Errors(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	tests := []struct {
		name   string
		object func() *graphql.Object
		want   string
	}{
		{"not a struct", func() *graphql.Object { return graphql.ObjectOf[int](reg, graphql.ObjectOfConfig{}) },
			"graphql: ObjectOf needs a struct type, got int"},
		{"unsupported field type", func() *graphql.Object { return graphql.ObjectOf[ofUnsupported](reg, graphql.ObjectOfConfig{}) },
			`graphql: field Data of graphql_test.ofUnsupported: no GraphQL type for map[string]string`},
		{"unknown tag option", func() *graphql.Object { return graphql.ObjectOf[ofBadTag](reg, graphql.ObjectOfConfig{}) },
			`graphql: field Name of graphql_test.ofBadTag: unknown gql tag option "summary:typo"`},
		{"unknown tag option in an embedded struct", func() *graphql.Object { return graphql.ObjectOf[ofBadEmbedded](reg, graphql.ObjectOfConfig{}) },
			`unknown gql tag option "summary:typo"`},
		{"nonnull and nullable", func() *graphql.Object { return graphql.ObjectOf[ofConflict](reg, graphql.ObjectOfConfig{}) },
			"gql tag has both nonnull and nullable"},
		{"no field", func() *graphql.Object { return graphql.ObjectOf[ofEmpty](reg, graphql.ObjectOfConfig{}) },
			"graphql: graphql_test.ofEmpty has no field to derive"},
		{"nested error", func() *graphql.Object { return graphql.ObjectOf[ofNested](reg, graphql.ObjectOfConfig{}) },
			"graphql: field Inner of graphql_test.ofNested: graphql: field Data of graphql_test.ofUnsupported: no GraphQL type"},
		{"anonymous struct", func() *graphql.Object { return graphql.ObjectOf[ofAnonymous](reg, graphql.ObjectOfConfig{}) },
			"has no name; give it a named type or a Name in ObjectOfConfig"},
		{"invalid field name", func() *graphql.Object { return graphql.ObjectOf[ofBadName](reg, graphql.ObjectOfConfig{}) },
			`graphql: field Ünicode of graphql_test.ofBadName: Names must match`},
		{"invalid name", func() *graphql.Object { return graphql.ObjectOf[ofTag](reg, graphql.ObjectOfConfig{Name: "1bad"}) },
			"Names must match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.object().Error()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}

	// Two Go types cannot derive one name, and a derived type keeps its name.
	reg = graphql.NewTypeRegistry()
	graphql.ObjectOf[ofTwiceA](reg, graphql.ObjectOfConfig{Name: "Code"})
	if err := graphql.ObjectOf[ofTwiceB](reg, graphql.ObjectOfConfig{Name: "Code"}).Error(); err == nil || !strings.Contains(err.Error(), "both derive a type named Code") {
		t.Errorf("name clash: got %v", err)
	}
	if err := graphql.ObjectOf[ofTwiceA](reg, graphql.ObjectOfConfig{Name: "Other"}).Error(); err == nil || !strings.Contains(err.Error(), "is already derived as Code, not Other") {
		t.Errorf("rename: got %v", err)
	}

	// NewSchema rejects an invalid derived type.
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"x": &graphql.Field{Type: graphql.ObjectOf[ofUnsupported](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{})}},
		}),
	})
	if err == nil || !strings.Contains(err.Error(), "no GraphQL type for map[string]string") {
		t.Errorf("NewSchema: got %v", err)
	}
}

type ofNode struct {
	ID int
}

func TestObjectOf_Config(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": &graphql.Field{Type: graphql.NewNonNull(graphql.Int)}},
	})
	isTypeOf := func(p graphql.IsTypeOfParams) bool { return true }
	object := graphql.ObjectOf[ofNode](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{
		Name:       "Item",
		Interfaces: []*graphql.Interface{node},
		IsTypeOf:   isTypeOf,
		Metadata:   graphql.NewMetadata(map[string]interface{}{"table": "items"}),
	})
	if object.Name() != "Item" || len(object.Interfaces()) != 1 || object.IsTypeOf == nil {
		t.Errorf("got %v", object)
	}
	if table, _ := object.Metadata().Get("table"); table != "items" {
		t.Errorf("metadata %v", table)
	}
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"node": &graphql.Field{Type: node}}}),
		Types: []graphql.Type{object},
	})
	if err != nil {
		t.Errorf("an implementation of Node: %v", err)
	}
}

type ofLoop struct {
	*ofLoop
	Name string
}

type ofUnsupportedItems struct{ Data []map[string]int }

// ofPair has Scan and Value but no Valid field: it is an object, not a null
// type.
type ofPair struct{ A, B string }

func (p ofPair) Value() (driver.Value, error) { return p.A + p.B, nil }

func (p *ofPair) Scan(interface{}) error { return nil }

// ofFailing is a null type whose Value fails.
type ofFailing struct {
	V     string
	Valid bool
}

func (f ofFailing) Value() (driver.Value, error) { return nil, errors.New("value failed") }

func (f *ofFailing) Scan(interface{}) error { return nil }

type ofEdges struct {
	Pair    ofPair
	Failing []ofFailing
	Notes   []sql.NullString
	One     ofFailing
}

func TestObjectOf_EdgeCases(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	fields := ofFields(t, graphql.ObjectOf[ofLoop](reg, graphql.ObjectOfConfig{}))
	if len(fields) != 1 || fields["name"] == nil {
		t.Errorf("a type embedding a pointer to itself: %v", fields)
	}
	if err := graphql.ObjectOf[ofUnsupportedItems](reg, graphql.ObjectOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "no GraphQL type for map[string]int") {
		t.Errorf("unsupported items: %v", err)
	}

	edges := ofFields(t, graphql.ObjectOf[ofEdges](reg, graphql.ObjectOfConfig{}))
	if got := typeString(edges["pair"].Type); got != "ofPair!" {
		t.Errorf("pair is %s", got)
	}
	resolve := func(field string, source interface{}) (interface{}, error) {
		return edges[field].Resolve(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: field}})
	}
	if got, err := resolve("notes", &ofEdges{}); got != nil || err != nil {
		t.Errorf("a nil slice: got %v, %v", got, err)
	}
	for _, source := range []interface{}{nil, (*ofEdges)(nil)} {
		if got, err := resolve("notes", source); got != nil || err != nil {
			t.Errorf("source %#v: got %v, %v", source, got, err)
		}
	}
	if _, err := resolve("failing", ofEdges{Failing: []ofFailing{{}}}); err == nil || err.Error() != "value failed" {
		t.Errorf("an item whose Value fails: %v", err)
	}
	if _, err := resolve("one", ofEdges{}); err == nil || err.Error() != "value failed" {
		t.Errorf("a field whose Value fails: %v", err)
	}
}

// ofValidFirst is a null type that declares Valid before its value.
type ofValidFirst struct {
	Valid bool
	V     int
}

func (v ofValidFirst) Value() (driver.Value, error) {
	if !v.Valid {
		return nil, nil
	}
	return int64(v.V), nil
}

func (v *ofValidFirst) Scan(interface{}) error { return nil }

func TestObjectOf_NullTypeFieldOrder(t *testing.T) {
	type holder struct{ Count ofValidFirst }
	fields := ofFields(t, graphql.ObjectOf[holder](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}))
	if got := typeString(fields["count"].Type); got != "Int" {
		t.Errorf("count is %s, want Int", got)
	}
}

// The unexported fields and the embedded loop exist to be left out.
var _ = []interface{}{ofAuthor{}.internal, ofEmpty{}.hidden, ofLoop{}.ofLoop}
