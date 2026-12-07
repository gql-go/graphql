package graphql_test

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
)

type InModel struct {
	ID        uint
	CreatedAt time.Time
}

type inAddress struct {
	Street string
	City   string `gql:"description:City name."`
}

type inUser struct {
	InModel  `gql:"noinput"`
	Name     string
	Password string `json:"-" gql:"nooutput"`
	Hidden   string `json:"-"`
	Login    string `gql:"name:login"`
	Nickname *string
	Age      graphql.Optional[int]
	Note     sql.NullString
	Born     time.Time
	Level    ofLevel
	Tags     []string
	Address  inAddress
	Previous []inAddress
}

func inputFields(t *testing.T, input *graphql.InputObject) graphql.InputObjectFieldMap {
	t.Helper()
	fields := input.Fields()
	if err := input.Error(); err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestInputOf_Fields(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	input := graphql.InputOf[inUser](reg, graphql.InputOfConfig{})
	if input.Name() != "inUserInput" {
		t.Errorf("name %s", input.Name())
	}
	fields := inputFields(t, input)
	want := map[string]string{
		"name":     "String!",
		"password": "String!",
		"login":    "String!",
		"nickname": "String",
		"age":      "Int",
		"note":     "String",
		"born":     "DateTime!",
		"level":    "Int!",
		"tags":     "[String!]",
		"address":  "inAddressInput!",
		"previous": "[inAddressInput!]",
	}
	if len(fields) != len(want) {
		t.Errorf("fields %v, want %v", fields, want)
	}
	for name, typ := range want {
		if field, ok := fields[name]; !ok || field.Type.String() != typ {
			t.Fatalf("%s: got %v, want %s", name, field, typ)
		}
	}
	address := fields["address"].Type.(*graphql.NonNull).OfType.(*graphql.InputObject)
	if address.Fields()["city"].Description() != "City name." {
		t.Errorf("city description %q", address.Fields()["city"].Description())
	}

	// The same struct as an object has its own fields.
	object := ofFields(t, graphql.ObjectOf[inUser](reg, graphql.ObjectOfConfig{}))
	for _, name := range []string{"id", "createdAt", "name", "address"} {
		if _, ok := object[name]; !ok {
			t.Errorf("object field %s is missing", name)
		}
	}
	for _, name := range []string{"password", "hidden"} {
		if _, ok := object[name]; ok {
			t.Errorf("object field %s must be left out", name)
		}
	}
	if got := graphql.InputOf[inUser](reg, graphql.InputOfConfig{}); got != input {
		t.Error("InputOf must return the derived type")
	}
	if got := graphql.InputOf[*inUser](reg, graphql.InputOfConfig{Name: "inUserInput"}); got != input || got.Error() != nil {
		t.Errorf("InputOf with the derived name: %v", got.Error())
	}
}

type UpdateUserInput struct{ Name string }

func TestInputOf_Names(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if got := graphql.InputOf[UpdateUserInput](reg, graphql.InputOfConfig{}).Name(); got != "UpdateUserInput" {
		t.Errorf("a name ending in Input: %s", got)
	}
	if err := graphql.InputOf[ofNode](reg, graphql.InputOfConfig{Name: "UpdateUserInput"}).Error(); err == nil ||
		err.Error() != "graphql: graphql_test.UpdateUserInput as an input and graphql_test.ofNode as an input both derive a type named UpdateUserInput" {
		t.Errorf("name clash: %v", err)
	}
	graphql.ObjectOf[ofTag](reg, graphql.ObjectOfConfig{Name: "Tag"})
	if err := graphql.InputOf[ofTag](reg, graphql.InputOfConfig{Name: "Tag"}).Error(); err == nil ||
		!strings.Contains(err.Error(), "graphql_test.ofTag and graphql_test.ofTag as an input both derive a type named Tag") {
		t.Errorf("an input named as the object of its struct: %v", err)
	}
	if err := graphql.InputOf[struct{ X int }](reg, graphql.InputOfConfig{}).Error(); err == nil ||
		!strings.Contains(err.Error(), "has no name; give it a named type or a Name in InputOfConfig") {
		t.Errorf("anonymous: %v", err)
	}
}

// A struct is decoded by ArgsAs from the input object derived from it, and
// read back through the object derived from it.
func TestInputOf_RoundTrip(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	type args struct {
		User inUser `gql:"name:user"`
	}
	var got inUser
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{
			Name: "Mutation",
			Fields: graphql.Fields{"save": &graphql.Field{
				Type: graphql.ObjectOf[inUser](reg, graphql.ObjectOfConfig{}),
				Args: graphql.ArgsOf[args](reg),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					a, err := graphql.ArgsAs[args](p)
					got = a.User
					return &a.User, err
				},
			}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation {
		save(user: {name: "Ursula", password: "secret", login: "ukl", age: 80, note: "n", born: "1929-10-21T00:00:00Z",
			level: 3, tags: ["a"], address: {street: "S", city: "C"}}) {
			name login nickname age note born level tags address { city }
		}
	}`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	out, _ := json.Marshal(result.Data)
	want := `{"save":{"address":{"city":"C"},"age":80,"born":"1929-10-21T00:00:00Z","level":3,"login":"ukl","name":"Ursula","nickname":null,"note":"n","tags":["a"]}}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
	if got.Password != "secret" || got.Age.Value() != 80 || !got.Note.Valid || got.Hidden != "" {
		t.Errorf("decoded %+v", got)
	}

	// An Optional left out reads as null.
	result = graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation {
		save(user: {name: "N", password: "p", login: "l", born: "2000-01-01T00:00:00Z", level: 1, address: {street: "S", city: "C"}}) { age }
	}`})
	if out, _ := json.Marshal(result); string(out) != `{"data":{"save":{"age":null}}}` {
		t.Errorf("an Optional left out: %s", out)
	}
}

type inArgs struct {
	ID     int `gql:"name:id;description:The user."`
	Filter *string
	Limit  graphql.Optional[int]
	Must   *string `gql:"nonnull"`
}

type inBadArgs struct{ Data map[string]int }

func TestArgsOf(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	args := graphql.ArgsOf[inArgs](reg)
	want := map[string]string{"id": "Int!", "filter": "String", "limit": "Int", "must": "String!"}
	if len(args) != len(want) {
		t.Errorf("args %v", args)
	}
	for name, typ := range want {
		if arg, ok := args[name]; !ok || arg.Type.String() != typ {
			t.Errorf("%s: got %v, want %s", name, arg, typ)
		}
	}
	if args["id"].Description != "The user." {
		t.Errorf("description %q", args["id"].Description)
	}
	if len(graphql.ArgsOf[struct{}](reg)) != 0 {
		t.Error("a struct with no field has no arguments")
	}

	for _, invalid := range []graphql.FieldConfigArgument{graphql.ArgsOf[inBadArgs](reg), graphql.ArgsOf[int](reg)} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"x": &graphql.Field{Type: graphql.String, Args: invalid},
			}}),
		})
		if err == nil || !strings.Contains(err.Error(), "no GraphQL type for map[string]int") && !strings.Contains(err.Error(), "needs a struct type, got int") {
			t.Errorf("NewSchema with invalid arguments: %v", err)
		}
	}
}

type inConfigured struct {
	Name  string
	Count int
	Note  string
}

func TestInputOf_Config(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	input := graphql.InputOf[inConfigured](reg, graphql.InputOfConfig{
		Name:        "NewThing",
		Description: "A new thing.",
		Fields:      graphql.InputObjectConfigFieldMap{"count": {Type: graphql.Int, DefaultValue: 10}},
		Omit:        []string{"note"},
	})
	fields := inputFields(t, input)
	if input.Name() != "NewThing" || input.Description() != "A new thing." || len(fields) != 2 || fields["count"].DefaultValue != 10 {
		t.Errorf("got %s %q %v", input.Name(), input.Description(), fields)
	}
	if err := graphql.InputOf[inConfigured](reg, graphql.InputOfConfig{Description: "Again."}).Error(); err == nil ||
		err.Error() != "graphql: graphql_test.inConfigured as an input is already configured" {
		t.Errorf("configured twice: %v", err)
	}

	tests := []struct {
		name   string
		config graphql.InputOfConfig
		want   string
	}{
		{"unknown omitted field", graphql.InputOfConfig{Omit: []string{"nope"}},
			"graphql: graphql_test.inConfigured as an input has no field nope to omit"},
		{"omitted and given", graphql.InputOfConfig{Omit: []string{"note"}, Fields: graphql.InputObjectConfigFieldMap{"note": {Type: graphql.String}}},
			"graphql: graphql_test.inConfigured as an input both gives and omits the field note"},
		{"everything omitted", graphql.InputOfConfig{Omit: []string{"name", "count", "note"}},
			"graphql: graphql_test.inConfigured as an input has no field to derive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := graphql.InputOf[inConfigured](graphql.NewTypeRegistry(), tt.config).Error(); err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %s", err, tt.want)
			}
		})
	}

	// Omit applies to objects too.
	object := ofFields(t, graphql.ObjectOf[inConfigured](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{Omit: []string{"note"}}))
	if _, ok := object["note"]; ok || len(object) != 2 {
		t.Errorf("object fields %v", object)
	}
	if err := graphql.ObjectOf[inConfigured](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{Omit: []string{"nope"}}).Error(); err == nil ||
		err.Error() != "graphql: graphql_test.inConfigured has no field nope to omit" {
		t.Errorf("object with an unknown omitted field: %v", err)
	}
}

type inHolder struct {
	Address inAddress
}

type inEmbedding struct {
	inAddress
	Zip string
}

func TestConfigureType_Input(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Name: "Addr", Omit: []string{"street"}}); err != nil {
		t.Fatal(err)
	}
	holder := inputFields(t, graphql.InputOf[inHolder](reg, graphql.InputOfConfig{}))
	address := holder["address"].Type.(*graphql.NonNull).OfType.(*graphql.InputObject)
	if address.Name() != "Addr" || len(address.Fields()) != 1 {
		t.Errorf("address %s %v", address.Name(), address.Fields())
	}
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Description: "Late."}); err == nil ||
		err.Error() != "graphql: graphql_test.inAddress as an input is already configured" {
		t.Errorf("configured twice: %v", err)
	}
	if err := address.Error(); err == nil {
		t.Error("a refused configuration must invalidate the input")
	}

	// The object and the input of one struct are configured apart.
	reg = graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[inAddress](reg, graphql.ObjectOfConfig{Description: "Object."}); err != nil {
		t.Fatal(err)
	}
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Description: "Input."}); err != nil {
		t.Errorf("the input of a struct whose object is configured: %v", err)
	}

	// Inputs follow the rules of objects for scalar types, already derived
	// types and promoted fields.
	reg = graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[time.Time](reg, graphql.InputOfConfig{Description: "A time."}); err == nil ||
		err.Error() != "graphql: time.Time as an input maps to a scalar, not to an input object type; give the fields that use it in InputOfConfig.Fields" {
		t.Errorf("scalar: %v", err)
	}
	if err := graphql.InputOf[struct{ T time.Time }](reg, graphql.InputOfConfig{Name: "WithTime"}).Error(); err == nil ||
		!strings.Contains(err.Error(), "time.Time as an input maps to a scalar") {
		t.Errorf("an input with a field of a refused scalar type: %v", err)
	}
	graphql.InputOf[inHolder](reg, graphql.InputOfConfig{})
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Description: "Late."}); err == nil ||
		err.Error() != "graphql: graphql_test.inAddress as an input is already derived as inAddressInput; configure it before deriving the types that use it" {
		t.Errorf("already derived: %v", err)
	}
	reg = graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"city": {Type: graphql.String}}}); err != nil {
		t.Fatal(err)
	}
	if err := graphql.InputOf[inEmbedding](reg, graphql.InputOfConfig{}).Error(); err == nil ||
		err.Error() != "graphql: field City of graphql_test.inEmbedding as an input is promoted from graphql_test.inAddress as an input, whose configuration gives the field city; give it in the InputOfConfig.Fields of graphql_test.inEmbedding as an input too, or leave it out" {
		t.Errorf("promoted: %v", err)
	}
}

type inSelf struct {
	Next *inSelf
	Name string
}

type inChain []inChain

func TestInputOf_Unsupported(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	self := inputFields(t, graphql.InputOf[inSelf](reg, graphql.InputOfConfig{}))
	if got := self["next"].Type.String(); got != "inSelfInput" {
		t.Errorf("a recursive input: %s", got)
	}
	tests := []struct {
		name  string
		input *graphql.InputObject
		want  string
	}{
		{"map", graphql.InputOf[inBadArgs](reg, graphql.InputOfConfig{}),
			`graphql: field Data of graphql_test.inBadArgs: no GraphQL type for map[string]int; leave it out with gql:"-" or give the field in InputOfConfig.Fields`},
		{"list of itself", graphql.InputOf[struct{ C inChain }](reg, graphql.InputOfConfig{Name: "WithChain"}),
			"graphql_test.inChain contains itself, so it has no GraphQL type"},
		{"type pointing to itself", graphql.InputOf[struct{ P ofSelfPointer }](reg, graphql.InputOfConfig{Name: "WithPointer"}),
			"points to itself"},
		{"database null type of itself", graphql.InputOf[struct{ N ofSelfNull }](reg, graphql.InputOfConfig{Name: "WithSelfNull"}),
			"graphql_test.ofSelfNull contains itself"},
		{"invalid nested input", graphql.InputOf[struct{ B inBadArgs }](reg, graphql.InputOfConfig{Name: "WithBad"}),
			"no GraphQL type for map[string]int"},
		{"not a struct", graphql.InputOf[int](reg, graphql.InputOfConfig{}),
			"graphql: a derived type needs a struct type, got int"},
		{"refused configuration", func() *graphql.InputObject {
			graphql.ConfigureType[ofNode](reg, graphql.InputOfConfig{Name: "1bad"})
			return graphql.InputOf[ofNode](reg, graphql.InputOfConfig{})
		}(), "Names must match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.input.Fields()
			if err := tt.input.Error(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
}

type inRoles struct {
	Both    string
	Out     string `gql:"noinput"`
	In      string `json:"-" gql:"nooutput"`
	OutDash string `graphql:"-" gql:"noinput"`
}

type inBothRoles struct {
	X string `gql:"noinput;nooutput"`
}

func TestRoleFlags(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	input := inputFields(t, graphql.InputOf[inRoles](reg, graphql.InputOfConfig{}))
	object := ofFields(t, graphql.ObjectOf[inRoles](reg, graphql.ObjectOfConfig{}))
	if len(input) != 2 || input["both"] == nil || input["in"] == nil {
		t.Errorf("input fields %v", input)
	}
	if len(object) != 3 || object["both"] == nil || object["out"] == nil || object["outDash"] == nil {
		t.Errorf("object fields %v", object)
	}
	if err := graphql.ObjectOf[inBothRoles](reg, graphql.ObjectOfConfig{}).Error(); err == nil ||
		!strings.Contains(err.Error(), `gql tag has both noinput and nooutput; leave the field out with gql:"-"`) {
		t.Errorf("both role flags: %v", err)
	}
}

// ArgsAs and the default resolver read the name in a gql tag first, and
// ignore a gql tag in another format.
type inTagged struct {
	ID      int    `gql:"name:id" json:"identifier"`
	Other   string `gql:"foreign,omitempty" json:"foreign"`
	Secret  string `json:"-" gql:"nooutput"`
	Skipped string `gql:"noinput"`
	Odd     string `gql:"name:other;bogus" json:"weird"`
}

func TestGQLTag_ArgsAsAndDefaultResolver(t *testing.T) {
	p := graphql.ResolveParams{Args: map[string]interface{}{"id": 1, "identifier": 2, "foreign": "f", "Secret": "s", "skipped": "x", "weird": "w", "other": "o"}}
	got, err := graphql.ArgsAs[inTagged](p)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 1 || got.Other != "f" || got.Secret != "s" || got.Skipped != "" || got.Odd != "w" {
		t.Errorf("ArgsAs: %+v", got)
	}

	for field, want := range map[string]interface{}{"id": 7, "foreign": "f", "weird": "w"} {
		value, err := graphql.DefaultResolveFn(graphql.ResolveParams{
			Source: inTagged{ID: 7, Other: "f", Odd: "w"},
			Info:   graphql.ResolveInfo{FieldName: field},
		})
		if err != nil || value != want {
			t.Errorf("DefaultResolveFn %s: got %v, %v", field, value, err)
		}
	}

	// The embedded fields option reads it too.
	type inner struct {
		Code string `gql:"name:code2"`
	}
	type outer struct {
		inner
		Named inner `gql:"name:named"`
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"x": &graphql.Field{
			Type: graphql.NewObject(graphql.ObjectConfig{Name: "Outer", Fields: graphql.Fields{
				"code2": &graphql.Field{Type: graphql.String},
			}}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return outer{inner: inner{Code: "c"}, Named: inner{Code: "n"}}, nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, DefaultResolver: graphql.DefaultResolverConfig{EmbeddedFields: true}})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x { code2 } }`})
	if out, _ := json.Marshal(result); string(out) != `{"data":{"x":{"code2":"c"}}}` {
		t.Errorf("embedded: %s", out)
	}
}

func TestInputOf_ZeroRegistryAndNilEmbedded(t *testing.T) {
	var reg graphql.TypeRegistry
	type withPointer struct {
		*InModel
		Zip string
	}
	fields := inputFields(t, graphql.InputOf[withPointer](&reg, graphql.InputOfConfig{Name: "WithPointer"}))
	if got := fields["id"].Type.String(); got != "Int" {
		t.Errorf("a field promoted through a pointer is optional: %s", got)
	}

	// ArgsAs cannot allocate an unexported embedded pointer, so an input
	// does not publish the fields behind one.
	type withUnexported struct {
		*inAddress
		Zip string
	}
	fields = inputFields(t, graphql.InputOf[withUnexported](&reg, graphql.InputOfConfig{Name: "WithUnexported"}))
	if len(fields) != 1 || fields["zip"] == nil {
		t.Errorf("fields %v", fields)
	}
}

// ArgsOf uses the configuration of the input object type of its struct.
func TestArgsOf_Config(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[inConfigured](reg, graphql.InputOfConfig{
		Fields: graphql.InputObjectConfigFieldMap{"count": {Type: graphql.Int, DefaultValue: 10}},
		Omit:   []string{"note"},
	}); err != nil {
		t.Fatal(err)
	}
	args := graphql.ArgsOf[*inConfigured](reg)
	if len(args) != 2 || args["name"] == nil || args["count"].DefaultValue != 10 {
		t.Errorf("args %v", args)
	}

	// A refused configuration of the input object type makes the arguments
	// invalid.
	graphql.ConfigureType[inConfigured](reg, graphql.InputOfConfig{Description: "Twice."})
	if arg := graphql.ArgsOf[inConfigured](reg)["invalid"]; arg == nil {
		t.Error("arguments of a refused input object type")
	} else if arg.Type.(*graphql.InputObject).Fields(); arg.Type.Error() == nil || arg.Type.Error().Error() != "graphql: graphql_test.inConfigured as an input is already configured" {
		t.Errorf("error %v", arg.Type.Error())
	}
}

// ArgsOf derives the arguments with the configuration the struct has then,
// so configuring their fields afterwards is refused, as is configuring an
// embedded struct whose fields they promote; the arguments are invalid from
// then on.
func TestArgsOf_ConfiguredAfter(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	graphql.ArgsOf[inEmbedding](reg)
	if err := graphql.ConfigureType[inEmbedding](reg, graphql.InputOfConfig{Description: "Only a description."}); err != nil {
		t.Errorf("a configuration without fields: %v", err)
	}
	reg = graphql.NewTypeRegistry()
	graphql.ArgsOf[inEmbedding](reg)
	want := "graphql: graphql_test.inEmbedding as an input is already derived as arguments; configure it before ArgsOf"
	if err := graphql.InputOf[inEmbedding](reg, graphql.InputOfConfig{Omit: []string{"zip"}}).Error(); err == nil || err.Error() != want {
		t.Errorf("configured after ArgsOf: %v", err)
	}
	if arg := graphql.ArgsOf[inEmbedding](reg)["invalid"]; arg == nil {
		t.Error("the arguments must be invalid after a refused configuration")
	}

	reg = graphql.NewTypeRegistry()
	graphql.ArgsOf[inEmbedding](reg)
	want = "graphql: the fields of graphql_test.inAddress as an input are already promoted into graphql_test.inEmbedding as arguments; configure it before deriving the types that embed it"
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"city": {Type: graphql.String}}}); err == nil || err.Error() != want {
		t.Fatalf("got %v", err)
	}
	if arg := graphql.ArgsOf[inEmbedding](reg)["invalid"]; arg == nil {
		t.Error("the arguments must be invalid")
	}

	// A failed derivation records nothing it read.
	type failing struct {
		inAddress
		Data map[string]int
	}
	reg = graphql.NewTypeRegistry()
	if arg := graphql.ArgsOf[failing](reg)["invalid"]; arg == nil {
		t.Fatal("the arguments must be invalid")
	}
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"city": {Type: graphql.String}}}); err != nil {
		t.Errorf("configuring a struct read by a failed derivation: %v", err)
	}

	// A nil configured field is left out of the arguments.
	reg = graphql.NewTypeRegistry()
	graphql.ConfigureType[inConfigured](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"note": nil}})
	if args := graphql.ArgsOf[inConfigured](reg); len(args) != 2 || args["note"] != nil {
		t.Errorf("args %v", args)
	}
	if fields := inputFields(t, graphql.InputOf[inConfigured](reg, graphql.InputOfConfig{})); len(fields) != 2 {
		t.Errorf("input fields %v", fields)
	}
}

// With the embedded fields option, the default resolver does not promote
// the fields of an embedded struct that a gql tag leaves out of object types.
func TestDefaultResolver_EmbeddedLeftOut(t *testing.T) {
	type secret struct {
		Token string `gql:"name:code"`
	}
	type outer struct {
		secret `gql:"nooutput"`
		Name   string
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"x": &graphql.Field{
			Type: graphql.NewObject(graphql.ObjectConfig{Name: "Outer", Fields: graphql.Fields{
				"code":  &graphql.Field{Type: graphql.String},
				"token": &graphql.Field{Type: graphql.String},
			}}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return outer{secret: secret{Token: "t"}, Name: "n"}, nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, DefaultResolver: graphql.DefaultResolverConfig{EmbeddedFields: true}})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x { code token } }`})
	if out, _ := json.Marshal(result); string(out) != `{"data":{"x":{"code":null,"token":null}}}` {
		t.Errorf("got %s", out)
	}
}

type inLoop struct {
	Next *inLoop `gql:"nonnull"`
	Name string
}

type inLoopA struct {
	B *inLoopB `gql:"nonnull"`
}

type inLoopB struct {
	A *inLoopA `gql:"nonnull"`
}

type inArray struct{ Pair [2]int }

func TestInputOf_InvalidShapes(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	tests := []struct {
		name  string
		input *graphql.InputObject
		want  string
	}{
		{"non-null cycle", graphql.InputOf[inLoop](reg, graphql.InputOfConfig{}),
			"graphql: cannot reference input object inLoopInput within itself through a series of non-null fields: next"},
		{"non-null cycle through another type", graphql.InputOf[inLoopA](reg, graphql.InputOfConfig{}),
			"graphql: cannot reference input object inLoopAInput within itself through a series of non-null fields: b.a"},
		{"array", graphql.InputOf[inArray](reg, graphql.InputOfConfig{}),
			"graphql: field Pair of graphql_test.inArray: no GraphQL input type for the array [2]int; use a slice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.input.Fields()
			if err := tt.input.Error(); err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %s", err, tt.want)
			}
		})
	}
	// An array is a list in an object type.
	if fields := ofFields(t, graphql.ObjectOf[inArray](reg, graphql.ObjectOfConfig{})); fields["pair"].Type.String() != "[Int!]!" {
		t.Errorf("pair is %s", fields["pair"].Type)
	}
}

// The default resolver reads the gql name as written for ObjectOf, and not
// that of a field left out of object types.
type inResolved struct {
	Code   int    `gql:"name : publicCode" json:"identifier"`
	Secret string `gql:"name:token;nooutput"`
	Token  string `json:"token"`
}

func TestGQLTag_DefaultResolverNames(t *testing.T) {
	source := inResolved{Code: 7, Secret: "s", Token: "t"}
	for field, want := range map[string]interface{}{"publicCode": 7, "token": "t"} {
		value, err := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: field}})
		if err != nil || value != want {
			t.Errorf("%s: got %v, %v, want %v", field, value, err, want)
		}
	}
}

// A field promoted through an embedded struct left out of object types still
// hides others and makes them ambiguous, as for ObjectOf, and resolves to
// null.
func TestDefaultResolver_EmbeddedLeftOutHides(t *testing.T) {
	type hidden struct{ Code string }
	type visible struct{ Code string }
	type leaf struct {
		Secret string `gql:"-"`
	}
	type outer struct {
		hidden `gql:"nooutput"`
		visible
		leaf
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"x": &graphql.Field{
			Type: graphql.NewObject(graphql.ObjectConfig{Name: "Outer", Fields: graphql.Fields{
				"code":   &graphql.Field{Type: graphql.String},
				"secret": &graphql.Field{Type: graphql.String},
			}}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return outer{hidden{"h"}, visible{"v"}, leaf{"s"}}, nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, DefaultResolver: graphql.DefaultResolverConfig{EmbeddedFields: true}})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x { code secret } }`})
	if out, _ := json.Marshal(result); string(out) != `{"data":{"x":{"code":null,"secret":null}}}` {
		t.Errorf("got %s", out)
	}
}

// A field promoted from an embedded struct whose configuration omits it must
// be omitted, or given, by the embedding type too.
func TestConfigureType_PromotedOmitted(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Omit: []string{"city"}}); err != nil {
		t.Fatal(err)
	}
	want := "graphql: field City of graphql_test.inEmbedding as arguments is promoted from graphql_test.inAddress as an input, whose configuration omits the field city; omit it in the InputOfConfig.Omit of graphql_test.inEmbedding as arguments too, or give it"
	if arg := graphql.ArgsOf[inEmbedding](reg)["invalid"]; arg == nil {
		t.Fatal("the arguments must be invalid")
	} else if arg.Type.(*graphql.InputObject).Fields(); arg.Type.Error() == nil || arg.Type.Error().Error() != want {
		t.Errorf("got %v", arg.Type.Error())
	}
	if fields := inputFields(t, graphql.InputOf[inEmbedding](reg, graphql.InputOfConfig{Omit: []string{"city"}})); len(fields) != 2 || fields["city"] != nil {
		t.Errorf("fields %v", fields)
	}
	object := graphql.NewTypeRegistry()
	graphql.ConfigureType[OfAccountModel](object, graphql.ObjectOfConfig{Omit: []string{"id"}})
	if err := graphql.ObjectOf[ofAccount](object, graphql.ObjectOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "whose configuration omits the field id") {
		t.Errorf("object: %v", err)
	}
}

// Adding a field to an invalid derived type does not clear its error.
func TestInputOf_AddFieldKeepsError(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	input := graphql.InputOf[inBadArgs](reg, graphql.InputOfConfig{})
	input.AddFieldConfig("extra", &graphql.InputObjectFieldConfig{Type: graphql.String})
	if err := input.Error(); err == nil || !strings.Contains(err.Error(), "no GraphQL type for map[string]int") {
		t.Errorf("input: %v", err)
	}
	object := graphql.ObjectOf[ofUnsupported](reg, graphql.ObjectOfConfig{})
	object.AddFieldConfig("extra", &graphql.Field{Type: graphql.String})
	object.Fields()
	if err := object.Error(); err == nil || !strings.Contains(err.Error(), "no GraphQL type for map[string]string") {
		t.Errorf("object: %v", err)
	}
}

// ArgsOf and ArgsAs hide the fields of an embedded struct the same way.
func TestArgsOf_EmbeddedHidden(t *testing.T) {
	type base struct {
		ID   int
		Name string
	}
	type args struct {
		base
		Name string
	}
	reg := graphql.NewTypeRegistry()
	declared := graphql.ArgsOf[args](reg)
	if len(declared) != 2 || declared["id"] == nil || declared["name"] == nil {
		t.Fatalf("args %v", declared)
	}
	got, err := graphql.ArgsAs[args](graphql.ResolveParams{Args: map[string]interface{}{"id": 1, "name": "outer"}})
	if err != nil || got.ID != 1 || got.Name != "outer" || got.base.Name != "" {
		t.Errorf("got %+v, %v", got, err)
	}
}

type sameBase struct {
	Password string
	Code     string
}

type sameOther struct{ Code string }

type sameTitle struct {
	Title string `json:"label"`
}

type sameLabel struct{ Label string }

// One case per rule of promotion, each with the field its GraphQL name
// stands for; ObjectOf, ArgsOf, ArgsAs and the default resolver must agree on
// which field that is, if any.
// sameMiddle leaves out its Password, which hides that of sameBase; the
// field left out is promoted too, since the default resolver matches direct
// fields by the rules it had before ObjectOf.
type sameMiddle struct {
	sameBase
	Password string `json:"-"`
}

type sameOmitted struct {
	sameMiddle
	Name string
}

// SameNamed is embedded with a name of its own.
type SameNamed struct {
	Password string
	Code     string
}

type sameAmbiguous struct {
	sameBase
	sameOther
	Name string
}

type sameNamedEmbedded struct {
	SameNamed `json:"base"`
	sameOther
	Name string
}

type sameTagClash struct {
	sameTitle
	sameLabel
	Name string
}

func TestPromotion_SameRules(t *testing.T) {
	tests := []struct {
		name   string
		object func(*graphql.TypeRegistry) *graphql.Object
		args   func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		decode func(map[string]interface{}) (interface{}, error)
		source interface{}
		field  string
		// want is the value of field, or nil when no field stands for it.
		want interface{}
	}{
		{"a field left out still hides", func(reg *graphql.TypeRegistry) *graphql.Object {
			return graphql.ObjectOf[sameOmitted](reg, graphql.ObjectOfConfig{})
		},
			func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument { return graphql.ArgsOf[sameOmitted](reg) },
			func(args map[string]interface{}) (interface{}, error) {
				v, err := graphql.ArgsAs[sameOmitted](graphql.ResolveParams{Args: args})
				return v.sameBase.Password + v.Password, err
			},
			sameOmitted{sameMiddle: sameMiddle{sameBase: sameBase{Password: "inner"}, Password: "middle"}}, "password", nil},
		{"two at one depth hide each other", func(reg *graphql.TypeRegistry) *graphql.Object {
			return graphql.ObjectOf[sameAmbiguous](reg, graphql.ObjectOfConfig{})
		},
			func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument { return graphql.ArgsOf[sameAmbiguous](reg) },
			func(args map[string]interface{}) (interface{}, error) {
				v, err := graphql.ArgsAs[sameAmbiguous](graphql.ResolveParams{Args: args})
				return v.sameBase.Code + v.sameOther.Code, err
			},
			sameAmbiguous{sameBase: sameBase{Code: "a"}, sameOther: sameOther{Code: "b"}}, "code", nil},
		{"an embedded struct with a name still hides", func(reg *graphql.TypeRegistry) *graphql.Object {
			return graphql.ObjectOf[sameNamedEmbedded](reg, graphql.ObjectOfConfig{Omit: []string{"base"}})
		},
			func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
				if err := graphql.ConfigureType[sameNamedEmbedded](reg, graphql.InputOfConfig{Omit: []string{"base"}}); err != nil {
					t.Fatal(err)
				}
				return graphql.ArgsOf[sameNamedEmbedded](reg)
			},
			func(args map[string]interface{}) (interface{}, error) {
				v, err := graphql.ArgsAs[sameNamedEmbedded](graphql.ResolveParams{Args: args})
				return v.sameOther.Code, err
			},
			sameNamedEmbedded{SameNamed: SameNamed{Code: "a"}, sameOther: sameOther{Code: "b"}}, "code", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := graphql.NewTypeRegistry()
			if _, ok := ofFields(t, tt.object(reg))[tt.field]; ok != (tt.want != nil) {
				t.Errorf("ObjectOf has %s: %v", tt.field, ok)
			}
			args := tt.args(reg)
			if args["invalid"] != nil || args["name"] == nil {
				t.Fatalf("ArgsOf: %v", args)
			}
			if _, ok := args[tt.field]; ok != (tt.want != nil) {
				t.Errorf("ArgsOf has %s: %v", tt.field, ok)
			}
			decoded, err := tt.decode(map[string]interface{}{tt.field: "sent", "name": "n"})
			if err != nil || (tt.want == nil) != (decoded == "") {
				t.Errorf("ArgsAs: %v, %v", decoded, err)
			}
			query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"x": &graphql.Field{
					Type: graphql.NewObject(graphql.ObjectConfig{Name: "X", Fields: graphql.Fields{
						tt.field: &graphql.Field{Type: graphql.String},
					}}),
					Resolve: func(graphql.ResolveParams) (interface{}, error) { return tt.source, nil },
				},
			}})
			schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, DefaultResolver: graphql.DefaultResolverConfig{EmbeddedFields: true}})
			if err != nil {
				t.Fatal(err)
			}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ x { " + tt.field + " } }"})
			if len(result.Errors) > 0 {
				t.Fatalf("default resolver: %v", result.Errors)
			}
			if got := result.Data.(map[string]interface{})["x"].(map[string]interface{})[tt.field]; got != tt.want {
				t.Errorf("default resolver: got %v, want %v", got, tt.want)
			}
		})
	}

	// Two selected fields with one GraphQL name are an error where a type is
	// derived or arguments are decoded, and resolve to null.
	reg := graphql.NewTypeRegistry()
	if err := graphql.ObjectOf[sameTagClash](reg, graphql.ObjectOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "both have the GraphQL name label") {
		t.Errorf("ObjectOf: %v", err)
	}
	if _, err := graphql.ArgsAs[sameTagClash](graphql.ResolveParams{Args: map[string]interface{}{}}); err == nil || !strings.Contains(err.Error(), `more than one field for argument "label"`) {
		t.Errorf("ArgsAs: %v", err)
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"x": &graphql.Field{
			Type: graphql.NewObject(graphql.ObjectConfig{Name: "X", Fields: graphql.Fields{"label": &graphql.Field{Type: graphql.String}}}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return sameTagClash{sameTitle: sameTitle{Title: "t"}, sameLabel: sameLabel{Label: "l"}}, nil
			},
		},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, DefaultResolver: graphql.DefaultResolverConfig{EmbeddedFields: true}})
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: "{ x { label } }"})); string(out) != `{"data":{"x":{"label":null}}}` {
		t.Errorf("default resolver: %s", out)
	}
}

// A graphql name keeps a field tagged json:"-" in GraphQL, everywhere.
type inGraphQLNamed struct {
	Password string `graphql:"password" json:"-"`
	Hidden   string `json:"-"`
	Name     string
}

func TestGraphQLNameWinsOverJSONDash(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if fields := ofFields(t, graphql.ObjectOf[inGraphQLNamed](reg, graphql.ObjectOfConfig{})); fields["password"] == nil || fields["hidden"] != nil {
		t.Errorf("object fields %v", fields)
	}
	if args := graphql.ArgsOf[inGraphQLNamed](reg); args["password"] == nil || args["hidden"] != nil {
		t.Errorf("args %v", args)
	}
	got, err := graphql.ArgsAs[inGraphQLNamed](graphql.ResolveParams{Args: map[string]interface{}{"password": "p", "Hidden": "h"}})
	if err != nil || got.Password != "p" || got.Hidden != "" {
		t.Errorf("ArgsAs: %+v, %v", got, err)
	}
}

// Input names that differ only in case cannot be told apart by ArgsAs.
type inCase struct {
	UserID int
	UserId int
}

type inCaseTagged struct {
	UserID int `json:"userID"`
	UserId int `json:"userId"`
}

func TestInputOf_NamesDifferingInCase(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if arg := graphql.ArgsOf[inCase](reg)["invalid"]; arg == nil {
		t.Fatal("the arguments must be invalid")
	} else if arg.Type.(*graphql.InputObject).Fields(); arg.Type.Error() == nil || !strings.Contains(arg.Type.Error().Error(), `has more than one field for argument "UserID"`) {
		t.Errorf("got %v", arg.Type.Error())
	}
	if args := graphql.ArgsOf[inCaseTagged](reg); len(args) != 2 {
		t.Errorf("tagged names: %v", args)
	}
	if _, err := graphql.ArgsAs[inCaseTagged](graphql.ResolveParams{Args: map[string]interface{}{"userID": 1}}); err != nil {
		t.Errorf("ArgsAs: %v", err)
	}
	// Object types have no such limit.
	if fields := ofFields(t, graphql.ObjectOf[inCase](reg, graphql.ObjectOfConfig{})); len(fields) != 2 {
		t.Errorf("object fields %v", fields)
	}
}

// The default resolver does not read an unexported field by its gql name.
func TestGQLTag_UnexportedField(t *testing.T) {
	type source struct {
		value string `gql:"name:public"`
	}
	got, err := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source{value: "v"}, Info: graphql.ResolveInfo{FieldName: "public"}})
	if err != nil || got != nil {
		t.Errorf("got %v, %v", got, err)
	}
	_ = source{}.value
}

// A diamond of embedded structs is searched once per type and depth.
type inD0 struct{ Leaf string }
type inD1A struct{ inD0 }
type inD1B struct{ inD0 }
type inD1 struct {
	inD1A
	inD1B
	Leaf string
}
type inD2A struct{ inD1 }
type inD2B struct{ inD1 }
type inD2 struct {
	inD2A
	inD2B
}
type inD3A struct{ inD2 }
type inD3B struct{ inD2 }
type inD3 struct {
	inD3A
	inD3B
}
type inD4A struct{ inD3 }
type inD4B struct{ inD3 }
type inDiamond struct {
	inD4A
	inD4B
	Name string
}

func TestPromotion_Diamond(t *testing.T) {
	fields := ofFields(t, graphql.ObjectOf[inDiamond](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{}))
	if len(fields) != 1 || fields["name"] == nil {
		t.Errorf("fields %v", fields)
	}
}

// Configurations that could not apply are refused, and so is a gql name of
// "-".
func TestConfigureType_MoreRefusals(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[graphql.Optional[int]](reg, graphql.ObjectOfConfig{Description: "An int."}); err == nil ||
		!strings.Contains(err.Error(), "maps to the type of its value; configure that type instead") {
		t.Errorf("Optional: %v", err)
	}
	type dashName struct {
		X string `gql:"name:-"`
	}
	if err := graphql.ObjectOf[dashName](reg, graphql.ObjectOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "Names must match") {
		t.Errorf("gql name of -: %v", err)
	}

	// A refused configuration of an embedded struct, retried with fields,
	// also invalidates the types its fields were promoted into.
	reg = graphql.NewTypeRegistry()
	account := graphql.ObjectOf[ofAccount](reg, graphql.ObjectOfConfig{})
	graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Name: "1bad"})
	if err := account.Error(); err != nil {
		t.Fatalf("a refused name only: %v", err)
	}
	if err := graphql.ConfigureType[OfAccountModel](reg, graphql.ObjectOfConfig{Omit: []string{"id"}}); err == nil {
		t.Fatal("the retry must be refused")
	}
	if err := account.Error(); err == nil || !strings.Contains(err.Error(), "Names must match") {
		t.Errorf("the embedding type after a retry with fields: %v", err)
	}

	// ArgsAs decodes every field, so names that differ only in case are an
	// error even when the configuration omits one of them.
	type caseOmitted struct {
		UserID int `json:"userID"`
		UserId int
	}
	reg = graphql.NewTypeRegistry()
	graphql.ConfigureType[caseOmitted](reg, graphql.InputOfConfig{Omit: []string{"userID"}})
	if arg := graphql.ArgsOf[caseOmitted](reg)["invalid"]; arg == nil {
		t.Error("the arguments must be invalid")
	}
}

// Two fields with one name are an error for inputs and arguments even when
// the configuration gives or omits that name, since ArgsAs decodes both.
func TestArgsOf_SameNameConfigured(t *testing.T) {
	for _, config := range []graphql.InputOfConfig{
		{Omit: []string{"label"}},
		{Fields: graphql.InputObjectConfigFieldMap{"label": {Type: graphql.String}}},
	} {
		reg := graphql.NewTypeRegistry()
		if err := graphql.ConfigureType[sameTagClash](reg, config); err != nil {
			t.Fatal(err)
		}
		arg := graphql.ArgsOf[sameTagClash](reg)["invalid"]
		if arg == nil {
			t.Fatalf("%+v: the arguments must be invalid", config)
		}
		arg.Type.(*graphql.InputObject).Fields()
		if err := arg.Type.Error(); err == nil || !strings.Contains(err.Error(), `has more than one field for argument "label"`) {
			t.Errorf("%+v: %v", config, err)
		}
	}
}

// A declaration that ArgsAs could not decode back is an error where it is
// derived, with the matching of ArgsAs itself.
func TestArgsOf_Decodable(t *testing.T) {
	type dotted struct {
		İD   int
		Name string
	}
	type withName struct{ Name string }
	type nested struct{ Inner withName }
	type dashOmitted struct {
		Code  string `gql:"name:-"`
		Other string `json:"code"`
	}
	tests := []struct {
		name string
		args func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		want string
	}{
		{"a derived name ArgsAs does not match", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			return graphql.ArgsOf[dotted](reg)
		}, "is declared as id, which ArgsAs would not decode into it; give it a name in a tag"},
		{"a configured name in another case", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			graphql.ConfigureType[withName](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"NAME": {Type: graphql.String}}})
			return graphql.ArgsOf[withName](reg)
		}, "matches the names NAME, name, which ArgsAs cannot tell apart"},
		{"a configured name in another case, nested", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			graphql.ConfigureType[withName](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"NAME": {Type: graphql.String}}})
			return graphql.ArgsOf[nested](reg)
		}, "matches the names NAME, name"},
		{"a configured name equal to the Go name", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			graphql.ConfigureType[withName](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"Name": {Type: graphql.String}}})
			return graphql.ArgsOf[withName](reg)
		}, "is declared as name, which ArgsAs would not decode into it"},
		{"an invalid gql name, omitted", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			graphql.ConfigureType[dashOmitted](reg, graphql.InputOfConfig{Omit: []string{"-"}})
			return graphql.ArgsOf[dashOmitted](reg)
		}, "Names must match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			arg := tt.args(graphql.NewTypeRegistry())["invalid"]
			if arg == nil {
				t.Fatal("the arguments must be invalid")
			}
			arg.Type.(*graphql.InputObject).Fields()
			if err := arg.Type.Error(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}

	// A configured name that no field takes is decodable.
	reg := graphql.NewTypeRegistry()
	graphql.ConfigureType[withName](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"role": {Type: graphql.String}}})
	if args := graphql.ArgsOf[withName](reg); len(args) != 2 || args["invalid"] != nil {
		t.Errorf("args %v", args)
	}
}
