package unit_test

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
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
	Email    *string `gql:"!"`
	Rank     int     `gql:"?"`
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
	if len(result.Errors) != 1 || result.Errors[0].Message != "graphql: source is unit_test.ofBook, want unit_test.ofAuthor" {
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
	Name string `gql:"!;?"`
}

type ofEmpty struct{ hidden string }

type ofNested struct{ Inner ofUnsupported }

// ofÜnicode is a valid Go name but not a valid GraphQL one.
type ofÜnicode struct{ X int }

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
			"graphql: a derived type needs a struct type, got int"},
		{"unsupported field type", func() *graphql.Object { return graphql.ObjectOf[ofUnsupported](reg, graphql.ObjectOfConfig{}) },
			`graphql: field Data of unit_test.ofUnsupported: no GraphQL type for map[string]string`},
		{"unknown tag option", func() *graphql.Object { return graphql.ObjectOf[ofBadTag](reg, graphql.ObjectOfConfig{}) },
			`graphql: field Name of unit_test.ofBadTag: unknown gql tag option "summary:typo"`},
		{"unknown tag option in an embedded struct", func() *graphql.Object { return graphql.ObjectOf[ofBadEmbedded](reg, graphql.ObjectOfConfig{}) },
			`unknown gql tag option "summary:typo"`},
		{"! and ?", func() *graphql.Object { return graphql.ObjectOf[ofConflict](reg, graphql.ObjectOfConfig{}) },
			"gql tag has more than one ! or ?"},
		{"no field", func() *graphql.Object { return graphql.ObjectOf[ofEmpty](reg, graphql.ObjectOfConfig{}) },
			"graphql: unit_test.ofEmpty has no field to derive"},
		{"nested error", func() *graphql.Object { return graphql.ObjectOf[ofNested](reg, graphql.ObjectOfConfig{}) },
			"graphql: field Inner of unit_test.ofNested: graphql: field Data of unit_test.ofUnsupported: no GraphQL type"},
		{"anonymous struct", func() *graphql.Object { return graphql.ObjectOf[ofAnonymous](reg, graphql.ObjectOfConfig{}) },
			"has no name; give it a named type or a Name in ObjectOfConfig"},
		{"invalid field name", func() *graphql.Object { return graphql.ObjectOf[ofBadName](reg, graphql.ObjectOfConfig{}) },
			`graphql: field Ünicode of unit_test.ofBadName: Names must match`},
		{"invalid name", func() *graphql.Object { return graphql.ObjectOf[ofTag](reg, graphql.ObjectOfConfig{Name: "1bad"}) },
			"Names must match"},
		{"invalid name of the Go type", func() *graphql.Object { return graphql.ObjectOf[ofÜnicode](reg, graphql.ObjectOfConfig{}) },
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
	if err := graphql.ObjectOf[ofTwiceA](reg, graphql.ObjectOfConfig{Name: "Other"}).Error(); err == nil || err.Error() != "graphql: unit_test.ofTwiceA is already configured" {
		t.Errorf("rename: got %v", err)
	}

	// NewSchema rejects an invalid derived type, and a valid one whose field
	// has an invalid derived type.
	for _, object := range []*graphql.Object{
		graphql.ObjectOf[ofUnsupported](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}),
		graphql.ObjectOf[ofNested](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}),
	} {
		_, err := ofSchema(object)
		if err == nil || !strings.Contains(err.Error(), "graphql: field Data of unit_test.ofUnsupported: no GraphQL type for map[string]string") {
			t.Errorf("NewSchema with %s: got %v", object, err)
		}
	}
}

func ofSchema(object *graphql.Object) (graphql.Schema, error) {
	return graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"x": &graphql.Field{Type: object}},
		}),
	})
}

// ofHolder holds types that it derives as its fields.
type ofHolder struct {
	Inner ofUnsupported
	Node  ofNode
}

// ofNodeHolder holds ofNode, which it derives as its field.
type ofNodeHolder struct{ Node ofNode }

// ConfigureType configures a type that another type reaches, before that
// type is derived.
func TestConfigureType(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[*ofUnsupported](reg, graphql.ObjectOfConfig{
		Name:        "Inner",
		Description: "Configured first.",
		Metadata:    graphql.NewMetadata(map[string]interface{}{"k": "v"}),
		Fields:      graphql.Fields{"data": &graphql.Field{Type: graphql.String}},
	}); err != nil {
		t.Fatal(err)
	}
	holder := ofFields(t, graphql.ObjectOf[ofHolder](reg, graphql.ObjectOfConfig{}))
	inner := holder["inner"].Type.(*graphql.NonNull).OfType.(*graphql.Object)
	if inner.Name() != "Inner" || inner.Description() != "Configured first." || inner.Fields()["data"].Type != graphql.String {
		t.Errorf("inner is %v, %q, %v", inner, inner.Description(), inner.Fields())
	}
	if v, _ := inner.Metadata().Get("k"); v != "v" {
		t.Errorf("metadata %v", v)
	}
	if got := graphql.ObjectOf[ofUnsupported](reg, graphql.ObjectOfConfig{}); got != inner {
		t.Error("ObjectOf without a configuration must return the derived type")
	}
	if got := graphql.ObjectOf[ofUnsupported](reg, graphql.ObjectOfConfig{Name: "Inner"}); got != inner || got.Error() != nil {
		t.Errorf("ObjectOf with the configured name: %v", got.Error())
	}
	if _, err := ofSchema(graphql.ObjectOf[ofHolder](reg, graphql.ObjectOfConfig{})); err != nil {
		t.Errorf("NewSchema: %v", err)
	}

	// ObjectOf may repeat the configured name before the type is derived.
	reg = graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Name: "Item", Description: "Configured."}); err != nil {
		t.Fatal(err)
	}
	if got := graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Name: "Item"}); got.Error() != nil || got.Name() != "Item" || got.Description() != "Configured." {
		t.Errorf("ObjectOf with the configured name: %v, %q, %v", got, got.Description(), got.Error())
	}

	// A configuration given to ObjectOf for a new type is recorded the same
	// way, so it cannot be given again.
	reg = graphql.NewTypeRegistry()
	node := graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Description: "First."})
	if err := graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Description: "Second."}); err == nil ||
		err.Error() != "graphql: unit_test.ofNode is already configured" {
		t.Errorf("configured twice: %v", err)
	}
	if node.Error() == nil || node.Description() != "First." {
		t.Errorf("the type configured twice must be invalid and keep its first configuration: %v, %q", node.Error(), node.Description())
	}
}

// A refused configuration makes the type invalid for good, so that the types
// using it fail instead of using it without the configuration.
func TestConfigureType_Refused(t *testing.T) {
	tests := []struct {
		name string
		// configure configures ofNode in reg, which has derived ofTwiceA as
		// Code and may have derived ofNodeHolder, and with it ofNode.
		configure func(reg *graphql.TypeRegistry) error
		derived   bool
		want      string
	}{
		{"already derived", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Description: "Late."})
		}, true, "graphql: unit_test.ofNode is already derived as ofNode; configure it before deriving the types that use it"},
		{"already derived, through ObjectOf", func(reg *graphql.TypeRegistry) error {
			return graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Description: "Late."}).Error()
		}, true, "graphql: unit_test.ofNode is already derived as ofNode; configure it before deriving the types that use it"},
		{"renamed after it was derived", func(reg *graphql.TypeRegistry) error {
			return graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Name: "Renamed"}).Error()
		}, true, "graphql: unit_test.ofNode is already derived as ofNode; configure it before deriving the types that use it"},
		{"configured twice", func(reg *graphql.TypeRegistry) error {
			graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Description: "First."})
			return graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Description: "Second."})
		}, false, "graphql: unit_test.ofNode is already configured"},
		{"configured twice, through ObjectOf", func(reg *graphql.TypeRegistry) error {
			graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Description: "First."})
			return graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Description: "Second."}).Error()
		}, false, "graphql: unit_test.ofNode is already configured"},
		{"name taken", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Name: "Code"})
		}, false, "graphql: unit_test.ofTwiceA and unit_test.ofNode both derive a type named Code"},
		{"invalid name", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Name: "1bad"})
		}, false, "Names must match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := graphql.NewTypeRegistry()
			graphql.ObjectOf[ofTwiceA](reg, graphql.ObjectOfConfig{Name: "Code"})
			var holder *graphql.Object
			if tt.derived {
				holder = graphql.ObjectOf[ofNodeHolder](reg, graphql.ObjectOfConfig{})
			}
			if err := tt.configure(reg); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want an error with %q", err, tt.want)
			}
			// Building the fields and interfaces does not clear the error, the
			// types using it fail, and no later configuration applies.
			node := graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{})
			check := func(step string) {
				t.Helper()
				if err := node.Error(); err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("ofNode after %s: got %v, want an error with %q", step, err, tt.want)
				}
			}
			node.Fields()
			check("Fields")
			node.Interfaces()
			check("Interfaces")
			if holder == nil {
				holder = graphql.ObjectOf[ofNodeHolder](reg, graphql.ObjectOfConfig{})
			}
			if _, err := ofSchema(holder); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("NewSchema: got %v, want an error with %q", err, tt.want)
			}
			if err := graphql.ConfigureType[ofNode](reg, graphql.ObjectOfConfig{Description: "Again."}); err == nil {
				t.Error("a configuration after a refused one was accepted")
			}
			check("another configuration")
		})
	}

	if err := graphql.ConfigureType[int](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}); err == nil ||
		err.Error() != "graphql: a derived type needs a struct type, got int" {
		t.Errorf("not a struct: %v", err)
	}
	if err := graphql.ConfigureType[struct{ X int }](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}); err == nil ||
		!strings.Contains(err.Error(), "has no name") {
		t.Errorf("anonymous: %v", err)
	}
}

// ofSelfNull is a database null type whose value is itself.
type ofSelfNull struct {
	V     *ofSelfNull
	Valid bool
}

func (n ofSelfNull) Value() (driver.Value, error) { return nil, nil }

func (n *ofSelfNull) Scan(interface{}) error { return nil }

// ofChildren is a list of objects that hold it, which is a finite shape.
type ofChildren []ofTreeNode

type ofTreeNode struct {
	Name     string
	Children ofChildren
}

type ofTree struct{ Roots ofChildren }

// A list type of objects that use it is valid, whichever is derived first.
func TestObjectOf_RecursiveList(t *testing.T) {
	tree := ofFields(t, graphql.ObjectOf[ofTree](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}))
	if got := typeString(tree["roots"].Type); got != "[ofTreeNode!]" {
		t.Errorf("roots is %s", got)
	}
	node := ofFields(t, graphql.ObjectOf[ofTreeNode](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}))
	if got := typeString(node["children"].Type); got != "[ofTreeNode!]" {
		t.Errorf("children is %s", got)
	}
}

// A refused configuration of a type that maps to a scalar fails the types
// that use it too.
func TestConfigureType_RefusedScalar(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[time.Time](reg, graphql.ObjectOfConfig{Description: "A time."}); err == nil {
		t.Fatal("ConfigureType accepted time.Time")
	}
	if err := graphql.ObjectOf[ofBase](reg, graphql.ObjectOfConfig{}).Error(); err == nil ||
		!strings.Contains(err.Error(), "field CreatedAt of unit_test.ofBase: graphql: time.Time maps to a scalar") {
		t.Errorf("got %v", err)
	}
}

// ofSelfPointer points to itself.
type ofSelfPointer *ofSelfPointer

// ofChain is a list of itself, as ofChainPointer is through pointers.
type ofChain []ofChain

type ofChainPointer []*ofChainPointer

type ofReservedField struct {
	Name string `json:"__name"`
}

// Go types with no finite GraphQL shape and reserved names are errors, not
// endless recursions.
func TestObjectOf_Unsupported(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	tests := []struct {
		name   string
		object *graphql.Object
		want   string
	}{
		{"type pointing to itself", graphql.ObjectOf[ofSelfPointer](reg, graphql.ObjectOfConfig{}),
			"graphql: unit_test.ofSelfPointer points to itself"},
		{"field pointing to itself", graphql.ObjectOf[struct{ P ofSelfPointer }](reg, graphql.ObjectOfConfig{Name: "WithPointer"}),
			"graphql: field P of struct { P unit_test.ofSelfPointer }: graphql: unit_test.ofSelfPointer points to itself"},
		{"list of itself", graphql.ObjectOf[struct{ C ofChain }](reg, graphql.ObjectOfConfig{Name: "WithChain"}),
			"unit_test.ofChain contains itself, so it has no GraphQL type"},
		{"list of pointers to itself", graphql.ObjectOf[struct{ C ofChainPointer }](reg, graphql.ObjectOfConfig{Name: "WithChainPointer"}),
			"unit_test.ofChainPointer contains itself, so it has no GraphQL type"},
		{"database null type of itself", graphql.ObjectOf[struct{ N ofSelfNull }](reg, graphql.ObjectOfConfig{Name: "WithSelfNull"}),
			"unit_test.ofSelfNull contains itself, so it has no GraphQL type"},
		{"reserved field name", graphql.ObjectOf[ofReservedField](reg, graphql.ObjectOfConfig{}),
			`graphql: field Name of unit_test.ofReservedField: name "__name" must not begin with "__", which is reserved by GraphQL introspection`},
		{"reserved type name", graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Name: "__Node"}),
			`graphql: unit_test.ofNode: name "__Node" must not begin with "__"`},
		{"time.Time", graphql.ObjectOf[*time.Time](reg, graphql.ObjectOfConfig{Description: "A time."}),
			"graphql: time.Time maps to a scalar, not to an object type; give the fields that use it in ObjectOfConfig.Fields"},
		{"database null type", graphql.ObjectOf[sql.NullString](reg, graphql.ObjectOfConfig{Description: "A string."}),
			"graphql: sql.NullString maps to a scalar"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.object.Error(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
	if err := graphql.ConfigureType[ofSelfPointer](reg, graphql.ObjectOfConfig{}); err == nil || !strings.Contains(err.Error(), "points to itself") {
		t.Errorf("ConfigureType of a type pointing to itself: %v", err)
	}
}

// An invalid derived type is rejected by NewSchema behind a list or non-null
// type too, although it may have no name of its own.
func TestObjectOf_InvalidWrapped(t *testing.T) {
	invalid := graphql.ObjectOf[int](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{})
	for _, typ := range []graphql.Output{invalid, graphql.NewList(invalid), graphql.NewNonNull(invalid)} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"x": &graphql.Field{Type: typ}}}),
		})
		if err == nil || err.Error() != "graphql: a derived type needs a struct type, got int" {
			t.Errorf("%v: got %v", typ, err)
		}
	}
}

// The zero TypeRegistry is ready to use, and the registry keeps its own copy
// of a configuration.
func TestTypeRegistry_Zero(t *testing.T) {
	var reg graphql.TypeRegistry
	fields := graphql.Fields{"data": &graphql.Field{Type: graphql.String}}
	if err := graphql.ConfigureType[ofUnsupported](&reg, graphql.ObjectOfConfig{Fields: fields}); err != nil {
		t.Fatal(err)
	}
	delete(fields, "data")
	object := graphql.ObjectOf[ofUnsupported](&reg, graphql.ObjectOfConfig{})
	if err := object.Error(); err != nil {
		t.Fatalf("changing the fields after ConfigureType must have no effect: %v", err)
	}
	if object.Fields()["data"].Type != graphql.String {
		t.Errorf("fields %v", object.Fields())
	}
}

type ofNilSlices struct {
	Plain     []float64
	Converted []ofLevel
	Nested    [][]int
	Name      string
}

// Nil slices are null, whether or not their items are converted.
func TestObjectOf_NilSlices(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"x": &graphql.Field{
				Type: graphql.ObjectOf[ofNilSlices](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}),
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return ofNilSlices{Nested: [][]int{nil, {}, {1}}}, nil
				},
			}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x { plain converted nested } }`}))
	if want := `{"data":{"x":{"converted":null,"nested":[null,[],[1]],"plain":null}}}`; string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

type ofEnabled bool

type ofLevel int16

type ofLabel string

type ofScore float32

type ofDefined struct {
	Enabled  ofEnabled
	Level    *ofLevel
	Label    ofLabel
	Score    ofScore
	Levels   []ofLevel
	Label2   sql.Null[ofLabel]
	Flag2    sql.Null[ofEnabled]
	Level2   sql.Null[ofLevel]
	Disabled ofEnabled `gql:"?"`
}

// Values of defined types reach the scalars as their predeclared types.
func TestObjectOf_DefinedTypes(t *testing.T) {
	level := ofLevel(3)
	source := ofDefined{Enabled: true, Level: &level, Label: "l", Score: 1.5, Levels: []ofLevel{1, 2}, Label2: sql.Null[ofLabel]{V: "m", Valid: true},
		Flag2: sql.Null[ofEnabled]{V: true, Valid: true}, Level2: sql.Null[ofLevel]{V: 7, Valid: true}}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"x": &graphql.Field{
				Type:    graphql.ObjectOf[ofDefined](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return source, nil },
			}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x { enabled level label score levels label2 flag2 level2 disabled } }`})
	got, _ := json.Marshal(result)
	want := `{"data":{"x":{"disabled":false,"enabled":true,"flag2":true,"label":"l","label2":"m","level":3,"level2":7,"levels":[1,2],"score":1.5}}}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

type ofShadowBase struct {
	Password string
	Secret   string
}

type ofShadow struct {
	ofShadowBase
	Password string `json:"-"`
	Secret   string `gql:"-"`
}

type ofTagA struct {
	Code string `gql:"name:a"`
}

type ofTagB struct {
	Code string `gql:"name:b"`
}

type ofGoAmbiguous struct {
	ofTagA
	ofTagB
}

// ofOmittedBranch leaves out an embedded struct whose Code makes Code
// ambiguous in Go.
type ofOmittedBranch struct {
	ofTagA `json:"-"`
	ofTagB
	Other string
}

// OfCodeA is exported, so that it can be embedded as a field of its own.
type OfCodeA struct{ Code string }

// ofNamedBranch publishes an embedded struct as a field of its own, whose
// Code still makes Code ambiguous in Go.
type ofNamedBranch struct {
	OfCodeA `json:"base"`
	ofTagB
	Other string
}

type ofOmittedNamedBranch struct {
	ofTagA `gql:"-" json:"base"`
	ofTagB
	Other string
}

type ofGraphQLClash struct {
	Name  string
	Title string `json:"name"`
}

// Fields are selected by Go name, as Go selects them, before GraphQL names
// apply.
func TestObjectOf_GoPromotion(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	shadow := graphql.ObjectOf[ofShadow](reg, graphql.ObjectOfConfig{Fields: graphql.Fields{"extra": &graphql.Field{Type: graphql.Int}}})
	fields := ofFields(t, shadow)
	for _, name := range []string{"password", "secret"} {
		if _, ok := fields[name]; ok {
			t.Errorf("%s is hidden by a field left out at a shallower depth", name)
		}
	}

	if _, err := ofSchema(graphql.ObjectOf[ofGoAmbiguous](reg, graphql.ObjectOfConfig{})); err == nil ||
		!strings.Contains(err.Error(), "has no field to derive") {
		t.Errorf("Code is ambiguous in Go, so neither a nor b is a field: %v", err)
	}
	branch := ofFields(t, graphql.ObjectOf[ofOmittedBranch](reg, graphql.ObjectOfConfig{}))
	if len(branch) != 1 || branch["other"] == nil {
		t.Errorf("leaving out an embedded struct keeps Code ambiguous: %v", branch)
	}
	named := ofFields(t, graphql.ObjectOf[ofNamedBranch](reg, graphql.ObjectOfConfig{}))
	if len(named) != 2 || named["base"] == nil || named["other"] == nil {
		t.Errorf("an embedded struct with a name of its own keeps Code ambiguous: %v", named)
	}
	omittedNamed := ofFields(t, graphql.ObjectOf[ofOmittedNamedBranch](reg, graphql.ObjectOfConfig{}))
	if len(omittedNamed) != 1 || omittedNamed["other"] == nil {
		t.Errorf("an embedded struct left out despite its name keeps Code ambiguous: %v", omittedNamed)
	}

	if err := graphql.ObjectOf[ofGraphQLClash](reg, graphql.ObjectOfConfig{}).Error(); err == nil ||
		err.Error() != "graphql: fields Name and Title of unit_test.ofGraphQLClash both have the GraphQL name name" {
		t.Errorf("GraphQL name clash: %v", err)
	}
	reg = graphql.NewTypeRegistry()
	clash := graphql.ObjectOf[ofGraphQLClash](reg, graphql.ObjectOfConfig{Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}}})
	if err := clash.Error(); err != nil {
		t.Errorf("a given field takes the place of the clashing ones: %v", err)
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

type OfSecretBase struct {
	Token string
}

type OfAccountModel struct {
	OfSecretBase
	ID uint
}

type ofAccount struct {
	OfAccountModel
	Name string
}

type ofAccountWithout struct {
	OfAccountModel `gql:"-"`
	Name           string
}

// A field promoted from an embedded struct whose configuration gives a field
// with its name must be given by the embedding type too, since the configured
// field does not apply to it.
func TestConfigureType_Promoted(t *testing.T) {
	hidden := graphql.Fields{"token": &graphql.Field{Type: graphql.String}}
	configured := func(t *testing.T, config graphql.ObjectOfConfig) *graphql.TypeRegistry {
		t.Helper()
		reg := graphql.NewTypeRegistry()
		if err := graphql.ConfigureType[OfAccountModel](reg, config); err != nil {
			t.Fatal(err)
		}
		return reg
	}

	reg := configured(t, graphql.ObjectOfConfig{Fields: hidden})
	want := "graphql: field Token of unit_test.ofAccount is promoted from unit_test.OfAccountModel, whose configuration gives the field token; give it in the ObjectOfConfig.Fields of unit_test.ofAccount too, or leave it out"
	if err := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{}).Error(); err == nil || err.Error() != want {
		t.Errorf("promoted through the configured type: %v", err)
	}
	if err := graphql.ObjectOf[ofAccountWithout](reg, graphql.ObjectOfConfig{}).Error(); err != nil {
		t.Errorf("an embedded struct left out promotes nothing: %v", err)
	}
	reg = configured(t, graphql.ObjectOfConfig{Fields: hidden})
	if err := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{Fields: hidden}).Error(); err != nil {
		t.Errorf("the embedding type gives the field: %v", err)
	}
	reg = configured(t, graphql.ObjectOfConfig{Fields: graphql.Fields{"other": &graphql.Field{Type: graphql.String}}})
	if err := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{}).Error(); err != nil {
		t.Errorf("a configured field that is not promoted: %v", err)
	}
	reg = configured(t, graphql.ObjectOfConfig{Description: "No fields."})
	if err := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{}).Error(); err != nil {
		t.Errorf("a configuration without fields: %v", err)
	}

	// A refused configuration of an embedded type fails the embedding types.
	reg = configured(t, graphql.ObjectOfConfig{})
	graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Description: "Twice."})
	if err := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{}).Error(); err == nil ||
		err.Error() != "graphql: field ID of unit_test.ofAccount is promoted from unit_test.OfAccountModel: graphql: unit_test.OfAccountModel is already configured" {
		t.Errorf("promoted from a refused type: %v", err)
	}

	// Configuring the fields of an embedded type after its fields were
	// promoted is refused, and invalidates the types they went into.
	reg = graphql.NewTypeRegistry()
	account := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{})
	if err := graphql.ConfigureType[OfSecretBase](reg, graphql.ObjectOfConfig{Description: "Only a description."}); err != nil {
		t.Errorf("a configuration without fields is not refused: %v", err)
	}
	want = "graphql: the fields of unit_test.OfAccountModel are already promoted into unit_test.ofAccount; configure it before deriving the types that embed it"
	if err := graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Fields: hidden}); err == nil || err.Error() != want {
		t.Errorf("configured after promotion: %v", err)
	}
	if err := account.Error(); err == nil || err.Error() != want {
		t.Errorf("the embedding type: %v", err)
	}

	// A configuration refused after the embedded struct was derived as an
	// object fails the types that embed it, derived afterwards.
	reg = graphql.NewTypeRegistry()
	graphql.ObjectOf[OfAccountModel](reg, graphql.ObjectOfConfig{})
	want = "graphql: unit_test.OfAccountModel is already derived as OfAccountModel; configure it before deriving the types that use it"
	if err := graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Fields: hidden}); err == nil || err.Error() != want {
		t.Fatalf("configured after it was derived: %v", err)
	}
	account = graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{})
	if _, err := ofSchema(account); err == nil || !strings.Contains(err.Error(), "is promoted from unit_test.OfAccountModel: "+want) {
		t.Errorf("an embedding type derived after the refusal: %v", err)
	}
}

// A refused configuration with fields fails the types that the fields of the
// configured type were promoted into, whatever the reason for the refusal.
func TestConfigureType_RefusedReaders(t *testing.T) {
	hidden := graphql.Fields{"token": &graphql.Field{Type: graphql.String}}
	tests := []struct {
		name  string
		setup func(reg *graphql.TypeRegistry)
		want  string
	}{
		{"configured before", func(reg *graphql.TypeRegistry) {
			graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Description: "No fields."})
		}, "graphql: unit_test.OfAccountModel is already configured"},
		{"derived before", func(reg *graphql.TypeRegistry) {
			graphql.ObjectOf[OfAccountModel](reg, graphql.ObjectOfConfig{})
		}, "graphql: unit_test.OfAccountModel is already derived as OfAccountModel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := graphql.NewTypeRegistry()
			tt.setup(reg)
			account := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{})
			if err := account.Error(); err != nil {
				t.Fatal(err)
			}
			if err := graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Fields: hidden}); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want an error with %q", err, tt.want)
			}
			if _, err := ofSchema(account); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("NewSchema: got %v, want an error with %q", err, tt.want)
			}
		})
	}

	// A refused configuration without fields leaves the embedding types valid.
	reg := graphql.NewTypeRegistry()
	graphql.ObjectOf[OfAccountModel](reg, graphql.ObjectOfConfig{})
	account := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{})
	if err := graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Description: "Late."}); err == nil {
		t.Error("a configuration after the type was derived was accepted")
	}
	if err := account.Error(); err != nil {
		t.Errorf("an embedding type of a refused configuration without fields: %v", err)
	}

	// A type that gives every promoted field itself does not read the
	// embedded struct, so configuring that struct later leaves it valid.
	reg = graphql.NewTypeRegistry()
	own := graphql.Fields{"token": &graphql.Field{Type: graphql.String}, "id": &graphql.Field{Type: graphql.Int}}
	account = graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{Fields: own})
	if err := graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Fields: hidden}); err != nil {
		t.Errorf("configuring a struct whose promoted fields are all given: %v", err)
	}
	if err := account.Error(); err != nil {
		t.Errorf("the type giving every promoted field: %v", err)
	}
}

// A refused configuration of a type that maps to a scalar fails the types
// with a field of that type, whether derived before or after the refusal.
func TestConfigureType_RefusedScalarReaders(t *testing.T) {
	for _, configure := range []func(*graphql.TypeRegistry) error{
		func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[time.Time](reg, graphql.ObjectOfConfig{Description: "A time."})
		},
		func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[sql.NullTime](reg, graphql.ObjectOfConfig{Description: "A time."})
		},
	} {
		reg := graphql.NewTypeRegistry()
		base := graphql.ObjectOf[ofBase](reg, graphql.ObjectOfConfig{})
		if err := base.Error(); err != nil {
			t.Fatal(err)
		}
		err := configure(reg)
		if err == nil || !strings.Contains(err.Error(), "maps to a scalar") {
			t.Fatalf("got %v", err)
		}
		if _, schemaErr := ofSchema(base); schemaErr == nil || schemaErr.Error() != err.Error() {
			t.Errorf("a type derived before the refusal: %v, want %v", schemaErr, err)
		}
	}
}

type ofSuffix struct {
	Alpha *string `gql:"name:alpha!"`
	Beta  int     `gql:"name:beta?"`
	Gamma *string `gql:"description:Is it set?"`
	Delta string  `gql:"deprecated:Gone!;?"`
	Eps   *string `gql:"name:first!;name:eps"`
}

// A ! or ? at the end of a name sets the nullability; at the end of a
// description or a deprecation reason it is text.
func TestObjectOf_NullabilitySuffix(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	fields := ofFields(t, graphql.ObjectOf[ofSuffix](reg, graphql.ObjectOfConfig{}))
	for name, want := range map[string]string{"alpha": "String!", "beta": "Int", "gamma": "String", "delta": "String", "eps": "String"} {
		if got := fields[name]; got == nil || got.Type.String() != want {
			t.Errorf("%s: got %v, want %s", name, got, want)
		}
	}
	if fields["gamma"].Description != "Is it set?" || fields["delta"].DeprecationReason != "Gone!" {
		t.Errorf("texts: %q %q", fields["gamma"].Description, fields["delta"].DeprecationReason)
	}
	inputs := inputFields(t, graphql.InputOf[ofSuffix](reg, graphql.InputOfConfig{}))
	if inputs["alpha"].Type.String() != "String!" || inputs["beta"].Type.String() != "Int" {
		t.Errorf("inputs: %v %v", inputs["alpha"].Type, inputs["beta"].Type)
	}

	for _, tt := range []struct {
		object *graphql.Object
		want   string
	}{
		{graphql.ObjectOf[struct {
			X string `gql:"name:x;!"`
		}](reg, graphql.ObjectOfConfig{Name: "BareWithName"}), "gql tag has ! and a name; put it on the name, as name:x!"},
		{graphql.ObjectOf[struct {
			X string `gql:"name:;!"`
		}](reg, graphql.ObjectOfConfig{Name: "BareWithEmptyName"}), "gql tag has ! and a name; put it on the name, as name:!"},
		{graphql.ObjectOf[struct {
			X string `gql:"name:!"`
		}](reg, graphql.ObjectOfConfig{Name: "EmptyName"}), `gql tag has ! on "", which is not a GraphQL name`},
		{graphql.ObjectOf[struct {
			X string `gql:"name:-?"`
		}](reg, graphql.ObjectOfConfig{Name: "DashName"}), `gql tag has ? on "-", which is not a GraphQL name`},
		{graphql.ObjectOf[struct {
			X string `gql:"name:x!!"`
		}](reg, graphql.ObjectOfConfig{Name: "Twice"}), "gql tag has more than one ! or ? on the name"},
		{graphql.ObjectOf[struct {
			X string `gql:"name:x!?"`
		}](reg, graphql.ObjectOfConfig{Name: "Both"}), "gql tag has more than one ! or ? on the name"},
		{graphql.ObjectOf[struct {
			X string `gql:"!;!"`
		}](reg, graphql.ObjectOfConfig{Name: "Repeated"}), "gql tag has more than one ! or ?"},
		{graphql.ObjectOf[struct {
			X string `gql:"nonnull"`
		}](reg, graphql.ObjectOfConfig{Name: "NonNullWord"}), `unknown gql tag option "nonnull"`},
		{graphql.ObjectOf[struct {
			X string `gql:"nullable"`
		}](reg, graphql.ObjectOfConfig{Name: "NullableWord"}), `unknown gql tag option "nullable"`},
	} {
		if err := tt.object.Error(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want %q", tt.object.Name(), err, tt.want)
		}
	}
}

type rdAuthor struct{ Name string }

type rdBook struct {
	Title  string
	Author rdAuthor
	Editor *rdAuthor
	Others []rdAuthor
}

type rdEmbedding struct {
	rdAuthor
	Title string
}

// A Go type configured with a ready object is that object in every derived
// field, and its resolvers receive the field's value as declared.
func TestReadyObject(t *testing.T) {
	kind := func(p graphql.ResolveParams) (interface{}, error) {
		switch p.Source.(type) {
		case rdAuthor:
			return "value", nil
		case *rdAuthor:
			return "pointer", nil
		}
		return fmt.Sprintf("%T", p.Source), nil
	}
	author := graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{
		"name": &graphql.Field{Type: graphql.String, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
			if a, ok := p.Source.(rdAuthor); ok {
				return strings.ToUpper(a.Name), nil
			}
			return strings.ToUpper(p.Source.(*rdAuthor).Name), nil
		}},
		"kind": &graphql.Field{Type: graphql.String, Resolve: kind},
	}})
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: author}); err != nil {
		t.Fatal(err)
	}
	if got := graphql.ObjectOf[rdAuthor](reg, graphql.ObjectOfConfig{}); got != author {
		t.Error("ObjectOf must return the ready object")
	}
	book := graphql.ObjectOf[rdBook](reg, graphql.ObjectOfConfig{})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"book": &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return rdBook{Title: "t", Author: rdAuthor{"ursula"}, Editor: &rdAuthor{"ed"}, Others: []rdAuthor{{"o"}}}, nil
			}},
			"noEditor": &graphql.Field{Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return rdBook{}, nil
			}},
			// The ready object is also used by hand, in the same schema.
			"author": &graphql.Field{Type: author, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return rdAuthor{"direct"}, nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		book { author { name kind } editor { name kind } others { name kind } }
		author { name }
		noEditor { editor { name } }
	}`})
	want := `{"data":{"author":{"name":"DIRECT"},"book":{"author":{"kind":"value","name":"URSULA"},"editor":{"kind":"pointer","name":"ED"},"others":[{"kind":"value","name":"O"}]},"noEditor":{"editor":null}}}`
	if out, _ := json.Marshal(result); string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}

	// Fields promoted from an embedded struct configured with a ready type
	// are not derived silently.
	if err := graphql.ObjectOf[rdEmbedding](reg, graphql.ObjectOfConfig{}).Error(); err == nil ||
		!strings.Contains(err.Error(), "which is configured with a ready type whose fields may differ") {
		t.Errorf("embedding: %v", err)
	}
	if err := graphql.ObjectOf[rdEmbedding](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}).Error(); err != nil {
		t.Errorf("the same struct without the ready type: %v", err)
	}

	// A ready object configured after its fields were promoted is refused,
	// with the types that promoted them.
	reg = graphql.NewTypeRegistry()
	embedding := graphql.ObjectOf[rdEmbedding](reg, graphql.ObjectOfConfig{})
	if err := graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: author}); err == nil ||
		!strings.Contains(err.Error(), "are already promoted into") {
		t.Errorf("late: %v", err)
	}
	if embedding.Fields(); embedding.Error() == nil {
		t.Error("the type that promoted the fields must be invalid")
	}

	// So is a ready object refused for its other fields.
	reg = graphql.NewTypeRegistry()
	embedding = graphql.ObjectOf[rdEmbedding](reg, graphql.ObjectOfConfig{})
	if err := graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: author, Name: "Other"}); err == nil {
		t.Error("a ready object with a name must be refused")
	}
	if embedding.Fields(); embedding.Error() == nil {
		t.Error("the type that promoted the fields must be invalid after an early refusal")
	}
}

// nsSecret looks like a database null type, but hides its value.
type nsSecret struct {
	S     string `gql:"-"`
	Valid bool
}

func (n nsSecret) Value() (driver.Value, error) { return n.S, nil }

func (n *nsSecret) Scan(interface{}) error { return nil }

// nwSecret wraps a database null type, but hides it from object types.
type nwSecret struct {
	sql.NullString `gql:"nooutput"`
}

func (n nwSecret) Value() (driver.Value, error) { return n.NullString.Value() }

func (n *nwSecret) Scan(v interface{}) error { return n.NullString.Scan(v) }

type nsSecrets struct {
	Secret  nsSecret
	Visible nwString
}

// A struct whose tags leave a field out is derived field by field, so that
// the value it hides is not published through the scalar of a database null
// type.
func TestNullTypeHiddenByTags(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	fields := ofFields(t, graphql.ObjectOf[nsSecrets](reg, graphql.ObjectOfConfig{}))
	if got := fields["visible"].Type.String(); got != "String" {
		t.Errorf("visible: %s", got)
	}
	if got := fields["secret"].Type.String(); got != "nsSecret!" {
		t.Errorf("secret: %s", got)
	}
	secret := ofFields(t, graphql.ObjectOf[nsSecret](reg, graphql.ObjectOfConfig{}))
	if _, ok := secret["s"]; ok || secret["valid"] == nil {
		t.Errorf("secret fields: %v", secret)
	}
	// A field of the wrapper is derived as an object, which has no field left.
	if err := graphql.ObjectOf[struct{ W nwSecret }](reg, graphql.ObjectOfConfig{Name: "WrappedSecret"}).Error(); err == nil ||
		!strings.Contains(err.Error(), "nwSecret has no field to derive") {
		t.Errorf("wrapped: %v", err)
	}
}

// nsAmbiguous has Value, Scan and a promoted Valid, but Valid comes with a
// value of its own, so the other field is not its value.
type nsAmbiguous struct {
	sql.NullString
	Extra string
}

func TestNullTypeAmbiguousValid(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	fields := ofFields(t, graphql.ObjectOf[struct{ A nsAmbiguous }](reg, graphql.ObjectOfConfig{Name: "Ambiguous"}))
	if got := fields["a"].Type.String(); got != "nsAmbiguous!" {
		t.Errorf("a: %s", got)
	}
}

// nsPrivate looks like a database null type, but keeps its value private.
type nsPrivate struct {
	s     string
	Valid bool
}

func (n nsPrivate) Value() (driver.Value, error) { return n.s, nil }

func (n *nsPrivate) Scan(interface{}) error { return nil }

// NwPrivate wraps it.
type NwPrivate struct{ nsPrivate }

// A value that an object type would not publish is not published through
// Value either, directly or through a wrapper.
func TestNullTypePrivateValue(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	fields := ofFields(t, graphql.ObjectOf[struct {
		P nsPrivate
		W NwPrivate
	}](reg, graphql.ObjectOfConfig{Name: "Private"}))
	if fields["p"].Type.String() != "nsPrivate!" || fields["w"].Type.String() != "NwPrivate!" {
		t.Errorf("got %v, %v", fields["p"].Type, fields["w"].Type)
	}
	if w := ofFields(t, graphql.ObjectOf[NwPrivate](reg, graphql.ObjectOfConfig{})); w["s"] != nil || w["valid"] == nil {
		t.Errorf("wrapper fields: %v", w)
	}
}

func TestOperationInputs_ScalarRefusesInputs(t *testing.T) {
	// A Go type already derived as an operation's input cannot become a scalar,
	// and that input is invalidated.
	reg := graphql.NewTypeRegistry()
	input := graphql.InputOf[OpLine](reg, graphql.InputOfConfig{Operation: graphql.Patch})
	if err := graphql.ConfigureType[OpLine](reg, graphql.ScalarOfConfig{Scalar: graphql.String}); err == nil {
		t.Fatal("must be refused")
	}
	if input.Fields(); input.Error() == nil {
		t.Error("the patch input must be invalid")
	}
}

type defObject struct {
	Name  string `gql:"default:{;deprecated:Use title\\; or label."`
	Title string `gql:"description:One\\;two"`
}

// ObjectOf ignores the default option, even an invalid one, so that one struct
// serves as object and input, and unescapes semicolons in its values.
func TestGQLTag_DefaultIgnoredByObjectOf(t *testing.T) {
	object := graphql.ObjectOf[defObject](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{})
	fields := object.Fields()
	if err := object.Error(); err != nil {
		t.Fatal(err)
	}
	if got := fields["name"].DeprecationReason; got != "Use title; or label." {
		t.Errorf("deprecation %q", got)
	}
	if got := fields["title"].Description; got != "One;two" {
		t.Errorf("description %q", got)
	}
}

// A name in the gql tag wins over a graphql tag of "-", as its other options
// do.
func TestGQLTag_NameWinsOverGraphQLDash(t *testing.T) {
	type tagged struct {
		Note string `gql:"name:note" graphql:"-"`
	}
	object := graphql.ObjectOf[tagged](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{Name: "Tagged"})
	if got := sortedKeys(object.Fields()); !reflect.DeepEqual(got, []string{"note"}) {
		t.Errorf("fields %v", got)
	}
}

type OpModel struct {
	ID   uint   `db:"id,pk"`
	Name string `gql:"input"`
}

type OpBase struct {
	ID uint `db:"id,pk"`
}

type OpEmbeddingModel struct {
	OpBase
	Name string `gql:"input"`
}

type OpModelOtherKey struct {
	ID   uint   `db:"id,pk"`
	Code string `gql:"key"`
}

type OpModelHookedUpdate struct {
	ID   uint   `db:"id,pk" gql:"update"`
	Name string `gql:"input"`
}

type OpModelHookedNoInput struct {
	ID   uint   `db:"id,pk" gql:"noinput"`
	Name string `gql:"input"`
}

// tagKey reports the fields whose db tag marks them pk, as the guide shows.
func tagKey(t reflect.Type, f reflect.StructField) bool {
	return slices.Contains(strings.Split(f.Tag.Get("db"), ","), "pk")
}

func TestOperationInputs_KeyField(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	reg.KeyField = tagKey
	for name, args := range map[string]graphql.FieldConfigArgument{
		"update":   graphql.ArgsOf[OpModel](reg, graphql.Update),
		"patch":    graphql.ArgsOf[OpModel](reg, graphql.Patch),
		"embedded": graphql.ArgsOf[OpEmbeddingModel](reg, graphql.Update),
	} {
		if got := argTypes(t, args); got["id"] != "Int!" || got["name"] == "" {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := argTypes(t, graphql.ArgsOf[OpModel](reg, graphql.Create)); got["id"] != "" {
		t.Errorf("create: %v", got)
	}
	for _, tt := range []struct {
		args graphql.FieldConfigArgument
		want string
	}{
		{graphql.ArgsOf[OpModelOtherKey](reg, graphql.Update), "field Code of unit_test.OpModelOtherKey has the key option, but KeyField reports other keys"},
		{graphql.ArgsOf[OpModelHookedUpdate](reg, graphql.Update), "field ID of unit_test.OpModelHookedUpdate is a key by KeyField, so it is in update and patch inputs already"},
		{graphql.ArgsOf[OpModelHookedNoInput](reg, graphql.Patch), "field ID of unit_test.OpModelHookedNoInput is a key by KeyField, which noinput leaves out of every input"},
	} {
		invalid := tt.args["invalid"]
		if invalid == nil {
			t.Errorf("want %q, got %v", tt.want, tt.args)
			continue
		}
		invalid.Type.(*graphql.InputObject).Fields()
		if err := invalid.Type.Error(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("got %v, want %q", err, tt.want)
		}
	}
	// Without the hook, the key option alone says it.
	if got := argTypes(t, graphql.ArgsOf[OpModelOtherKey](graphql.NewTypeRegistry(), graphql.Update)); got["code"] != "String!" || got["id"] != "" {
		t.Errorf("without the hook: %v", got)
	}
}

type OpDeleteModel struct {
	ID     int     `gql:"key"`
	Tenant string  `gql:"key;default:\"main\""`
	Name   string  `gql:"input"`
	Note   *string `gql:"update"`
}

type OpOrderKey struct {
	Shop   string `gql:"input"`
	Number int    `gql:"input"`
}

type OpOrderModel struct {
	Key  OpOrderKey `gql:"key"`
	Name string     `gql:"input"`
}

type OpNoKeyModel struct {
	Name string `gql:"input"`
}

// The input of Delete has the keys only, all required and without defaults.
func TestOperationInputs_Delete(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if got := argTypes(t, graphql.ArgsOf[OpDeleteModel](reg, graphql.Delete)); len(got) != 2 || got["id"] != "Int!" || got["tenant"] != "String!" {
		t.Errorf("delete args: %v", got)
	}
	if arg := graphql.ArgsOf[OpDeleteModel](reg, graphql.Delete)["tenant"]; arg == nil {
		t.Error("delete args are missing tenant")
	} else if arg.DefaultValue != nil {
		t.Errorf("tenant default = %v, want none", arg.DefaultValue)
	}
	input := graphql.InputOf[OpDeleteModel](reg, graphql.InputOfConfig{Operation: graphql.Delete})
	if input.Name() != "DeleteOpDeleteModelInput" || len(input.Fields()) != 2 {
		t.Errorf("delete input %s with %v", input.Name(), sortedKeys(input.Fields()))
	}
	if graphql.Delete.String() != "Delete" {
		t.Errorf("Delete.String() = %q", graphql.Delete.String())
	}

	// A struct key takes the input it has in Update.
	deleteKey := graphql.ArgsOf[OpOrderModel](reg, graphql.Delete)
	if got := argTypes(t, deleteKey); len(got) != 1 || got["key"] != "UpdateOpOrderKeyInput!" {
		t.Errorf("delete args of a struct key: %v", got)
	}
	deleteArg := deleteKey["key"]
	updateArg := graphql.ArgsOf[OpOrderModel](reg, graphql.Update)["key"]
	if deleteArg == nil || updateArg == nil {
		t.Error("delete or update is missing the key argument")
	} else if graphql.GetNamed(deleteArg.Type) != graphql.GetNamed(updateArg.Type) {
		t.Error("delete and update take different key types")
	}

	hooked := graphql.NewTypeRegistry()
	hooked.KeyField = tagKey
	if got := argTypes(t, graphql.ArgsOf[OpModel](hooked, graphql.Delete)); len(got) != 1 || got["id"] != "Int!" {
		t.Errorf("delete args by KeyField: %v", got)
	}

	invalid := graphql.ArgsOf[OpNoKeyModel](reg, graphql.Delete)["invalid"]
	if invalid == nil {
		t.Fatal("a model without keys derived delete arguments")
	}
	invalid.Type.(*graphql.InputObject).Fields()
	if err := invalid.Type.Error(); err == nil || !strings.Contains(err.Error(), "mark the keys of unit_test.OpNoKeyModel with key") {
		t.Errorf("err = %v, want the keys asked for", err)
	}
}

// Null wrappers embed a database null type, as null libraries define them.
type nwString struct{ sql.NullString }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// argTypes returns the type of each argument, by name.
func argTypes(t *testing.T, args graphql.FieldConfigArgument) map[string]string {
	t.Helper()
	if invalid := args["invalid"]; invalid != nil {
		invalid.Type.(*graphql.InputObject).Fields()
		t.Fatal(invalid.Type.Error())
	}
	types := map[string]string{}
	for name, arg := range args {
		types[name] = arg.Type.String()
	}
	return types
}
