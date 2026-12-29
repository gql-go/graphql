package unit_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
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
		err.Error() != "graphql: unit_test.UpdateUserInput as an input and unit_test.ofNode as an input both derive a type named UpdateUserInput" {
		t.Errorf("name clash: %v", err)
	}
	graphql.ObjectOf[ofTag](reg, graphql.ObjectOfConfig{Name: "Tag"})
	if err := graphql.InputOf[ofTag](reg, graphql.InputOfConfig{Name: "Tag"}).Error(); err == nil ||
		!strings.Contains(err.Error(), "unit_test.ofTag and unit_test.ofTag as an input both derive a type named Tag") {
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
	Must   *string `gql:"!"`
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
		err.Error() != "graphql: unit_test.inConfigured as an input is already configured" {
		t.Errorf("configured twice: %v", err)
	}

	tests := []struct {
		name   string
		config graphql.InputOfConfig
		want   string
	}{
		{"unknown omitted field", graphql.InputOfConfig{Omit: []string{"nope"}},
			"graphql: unit_test.inConfigured as an input has no field nope to omit"},
		{"omitted and given", graphql.InputOfConfig{Omit: []string{"note"}, Fields: graphql.InputObjectConfigFieldMap{"note": {Type: graphql.String}}},
			"graphql: unit_test.inConfigured as an input both gives and omits the field note"},
		{"everything omitted", graphql.InputOfConfig{Omit: []string{"name", "count", "note"}},
			"graphql: unit_test.inConfigured as an input has no field to derive"},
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
		err.Error() != "graphql: unit_test.inConfigured has no field nope to omit" {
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
		err.Error() != "graphql: unit_test.inAddress as an input is already configured" {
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
		err.Error() != "graphql: unit_test.inAddress as an input is already derived as inAddressInput; configure it before deriving the types that use it" {
		t.Errorf("already derived: %v", err)
	}
	reg = graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[inAddress](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{"city": {Type: graphql.String}}}); err != nil {
		t.Fatal(err)
	}
	if err := graphql.InputOf[inEmbedding](reg, graphql.InputOfConfig{}).Error(); err == nil ||
		err.Error() != "graphql: field City of unit_test.inEmbedding as an input is promoted from unit_test.inAddress as an input, whose configuration gives the field city; give it in the InputOfConfig.Fields of unit_test.inEmbedding as an input too, or leave it out" {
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
			`graphql: field Data of unit_test.inBadArgs: no GraphQL type for map[string]int; leave it out with gql:"-" or give the field in InputOfConfig.Fields`},
		{"list of itself", graphql.InputOf[struct{ C inChain }](reg, graphql.InputOfConfig{Name: "WithChain"}),
			"unit_test.inChain contains itself, so it has no GraphQL type"},
		{"type pointing to itself", graphql.InputOf[struct{ P ofSelfPointer }](reg, graphql.InputOfConfig{Name: "WithPointer"}),
			"points to itself"},
		{"database null type of itself", graphql.InputOf[struct{ N ofSelfNull }](reg, graphql.InputOfConfig{Name: "WithSelfNull"}),
			"unit_test.ofSelfNull contains itself"},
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
	} else if arg.Type.(*graphql.InputObject).Fields(); arg.Type.Error() == nil || arg.Type.Error().Error() != "graphql: unit_test.inConfigured as an input is already configured" {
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
	want := "graphql: unit_test.inEmbedding as an input is already derived as arguments; configure it before ArgsOf"
	if err := graphql.InputOf[inEmbedding](reg, graphql.InputOfConfig{Omit: []string{"zip"}}).Error(); err == nil || err.Error() != want {
		t.Errorf("configured after ArgsOf: %v", err)
	}
	if arg := graphql.ArgsOf[inEmbedding](reg)["invalid"]; arg == nil {
		t.Error("the arguments must be invalid after a refused configuration")
	}

	reg = graphql.NewTypeRegistry()
	graphql.ArgsOf[inEmbedding](reg)
	want = "graphql: the fields of unit_test.inAddress as an input are already promoted into unit_test.inEmbedding as arguments; configure it before deriving the types that embed it"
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
	Next *inLoop `gql:"!"`
	Name string
}

type inLoopA struct {
	B *inLoopB `gql:"!"`
}

type inLoopB struct {
	A *inLoopA `gql:"!"`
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
			"graphql: field Pair of unit_test.inArray: no GraphQL input type for the array [2]int; use a slice"},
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
	want := "graphql: field City of unit_test.inEmbedding as arguments is promoted from unit_test.inAddress as an input, whose configuration omits the field city; omit it in the InputOfConfig.Omit of unit_test.inEmbedding as arguments too, or give it"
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

type rdFilter struct{ Term string }

type rdFilterEmbedding struct {
	rdFilter
	Limit int
}

type rdQuery struct {
	Filter rdFilter
	Limit  int
}

func TestReadyInput(t *testing.T) {
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"term": &graphql.InputObjectFieldConfig{Type: graphql.String},
	}})
	reg := graphql.NewTypeRegistry()
	if got := graphql.InputOf[rdFilter](reg, graphql.InputOfConfig{Input: filter}); got != filter {
		t.Fatal("InputOf must return the ready input")
	}
	query := inputFields(t, graphql.InputOf[rdQuery](reg, graphql.InputOfConfig{}))
	if query["filter"].Type.(*graphql.NonNull).OfType != filter {
		t.Errorf("filter is %v", query["filter"].Type)
	}
	if args := graphql.ArgsOf[rdQuery](reg); args["filter"] == nil || args["filter"].Type.(*graphql.NonNull).OfType != filter {
		t.Errorf("args %v", args)
	}
	if arg := graphql.ArgsOf[rdFilter](reg)["invalid"]; arg == nil {
		t.Error("ArgsOf of a struct with a ready input must be invalid")
	} else if arg.Type.(*graphql.InputObject).Fields(); !strings.Contains(arg.Type.Error().Error(), "configured with a ready input object type") {
		t.Errorf("ArgsOf: %v", arg.Type.Error())
	}

	// A ready input configured after ArgsOf derived the arguments is refused.
	reg = graphql.NewTypeRegistry()
	graphql.ArgsOf[rdFilter](reg)
	if err := graphql.ConfigureType[rdFilter](reg, graphql.InputOfConfig{Input: filter}); err == nil ||
		!strings.Contains(err.Error(), "is already derived as arguments") {
		t.Errorf("late: %v", err)
	}

	// A ready input refused for its other fields invalidates the input
	// objects that promoted the derived fields.
	reg = graphql.NewTypeRegistry()
	embedding := graphql.InputOf[rdFilterEmbedding](reg, graphql.InputOfConfig{})
	if err := graphql.ConfigureType[rdFilter](reg, graphql.InputOfConfig{Input: filter, Name: "Other"}); err == nil {
		t.Error("a ready input with a name must be refused")
	}
	if embedding.Fields(); embedding.Error() == nil {
		t.Error("the input that promoted the fields must be invalid")
	}
}

type defListArgs struct {
	Name    string `gql:"description:Name to look for."`
	OrderBy string `gql:"?;default:\"id DESC\";description:Sort order\\; defaults to id DESC."`
	Size    int    `gql:"?;default:10"`
	From    int    `gql:"default:0"`
}

type defColor int

const (
	defRed defColor = iota + 1
	defBlue
)

type defPoint struct {
	X int
	Y int `gql:"default:7"`
}

type defKinds struct {
	Colors  []defColor `gql:"default:[RED, BLUE]"`
	One     []int      `gql:"default:3"`
	Holes   []*int     `gql:"default:[1, null]"`
	Ratio   float64    `gql:"default:1.5"`
	Flag    *bool      `gql:"default:true"`
	Point   defPoint   `gql:"default:{x: 1}"`
	Points  []defPoint `gql:"default:[{x: 2, y: 3}]"`
	Spaced  string     `gql:"default: \"a\\;b\" "`
	Unicode string     `gql:"default:\"caf\\u00e9\""`
	Ignored int        `gql:"default:10, # ten"`
}

// defSchema returns a schema with a field list, whose arguments are args, and
// a field echo, whose argument in is the input object type input.
func defSchema(t *testing.T, args graphql.FieldConfigArgument, input *graphql.InputObject, resolve graphql.FieldResolveFn) graphql.Schema {
	t.Helper()
	fields := graphql.Fields{"list": &graphql.Field{Type: graphql.String, Args: args, Resolve: resolve}}
	if input != nil {
		fields["echo"] = &graphql.Field{Type: graphql.String, Args: graphql.FieldConfigArgument{"in": {Type: input}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				out, err := json.Marshal(p.Args["in"])
				return string(out), err
			}}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields})})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func defDo(t *testing.T, schema graphql.Schema, query string) string {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: query})
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// The arguments ArgsOf derives have the defaults of the gql tag, which
// introspection shows and execution applies before ArgsAs decodes them.
func TestGQLTag_DefaultArgs(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	args := graphql.ArgsOf[defListArgs](reg)
	want := map[string]struct {
		typ string
		def interface{}
	}{
		"name":    {"String!", nil},
		"orderBy": {"String", "id DESC"},
		"size":    {"Int", 10},
		"from":    {"Int!", 0},
	}
	for name, w := range want {
		arg := args[name]
		if arg == nil || arg.Type.String() != w.typ || arg.DefaultValue != w.def {
			t.Errorf("%s: got %+v, want type %s and default %v", name, arg, w.typ, w.def)
		}
	}
	if got := args["orderBy"].Description; got != "Sort order; defaults to id DESC." {
		t.Errorf("description %q", got)
	}

	var got defListArgs
	schema := defSchema(t, args, nil, func(p graphql.ResolveParams) (interface{}, error) {
		var err error
		got, err = graphql.ArgsAs[defListArgs](p)
		return "ok", err
	})
	if out := defDo(t, schema, `{ list(name: "a") }`); out != `{"data":{"list":"ok"}}` {
		t.Fatal(out)
	}
	if want := (defListArgs{Name: "a", OrderBy: "id DESC", Size: 10}); got != want {
		t.Errorf("decoded %+v, want %+v", got, want)
	}
	if out := defDo(t, schema, `{ list(name: "a", size: 2, from: 4, orderBy: "name") }`); out != `{"data":{"list":"ok"}}` {
		t.Fatal(out)
	}
	if want := (defListArgs{Name: "a", OrderBy: "name", Size: 2, From: 4}); got != want {
		t.Errorf("decoded %+v, want %+v", got, want)
	}

	out := defDo(t, schema, `{ __type(name: "Query") { fields { args { name defaultValue } } } }`)
	for _, want := range []string{`{"defaultValue":null,"name":"name"}`, `{"defaultValue":"\"id DESC\"","name":"orderBy"}`,
		`{"defaultValue":"10","name":"size"}`, `{"defaultValue":"0","name":"from"}`} {
		if !strings.Contains(out, want) {
			t.Errorf("introspection lacks %s: %s", want, out)
		}
	}
}

// Each kind of literal becomes the value a query with that literal gets.
func TestGQLTag_DefaultKinds(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[defColor](reg, graphql.EnumOfConfig[defColor]{Name: "DefColor", Values: map[string]defColor{"RED": defRed, "BLUE": defBlue}}); err != nil {
		t.Fatal(err)
	}
	input := graphql.InputOf[defKinds](reg, graphql.InputOfConfig{})
	fields := inputFields(t, input)
	want := map[string]interface{}{
		"colors":  []interface{}{defRed, defBlue},
		"one":     []interface{}{3},
		"holes":   []interface{}{1, nil},
		"ratio":   1.5,
		"flag":    true,
		"point":   map[string]interface{}{"x": 1, "y": 7},
		"points":  []interface{}{map[string]interface{}{"x": 2, "y": 3}},
		"spaced":  "a;b",
		"unicode": "café",
		"ignored": 10,
	}
	for name, w := range want {
		if got := fields[name].DefaultValue; !reflect.DeepEqual(got, w) {
			t.Errorf("%s: default %#v, want %#v", name, got, w)
		}
	}

	var got defKinds
	schema := defSchema(t, graphql.ArgsOf[struct {
		In defKinds `gql:"name:in"`
	}](reg), input, func(p graphql.ResolveParams) (interface{}, error) {
		args, err := graphql.ArgsAs[struct {
			In defKinds `gql:"name:in"`
		}](p)
		got = args.In
		return "ok", err
	})
	if out := defDo(t, schema, `{ list(in: {}) }`); out != `{"data":{"list":"ok"}}` {
		t.Fatal(out)
	}
	if got.Colors[1] != defBlue || got.One[0] != 3 || *got.Holes[0] != 1 || got.Holes[1] != nil || got.Ratio != 1.5 || !*got.Flag ||
		got.Point != (defPoint{X: 1, Y: 7}) || got.Points[0] != (defPoint{X: 2, Y: 3}) || got.Spaced != "a;b" || got.Unicode != "café" {
		t.Errorf("decoded %+v", got)
	}
	out := defDo(t, schema, `{ __type(name: "defKindsInput") { inputFields { name defaultValue } } }`)
	for _, want := range []string{`"[RED, BLUE]"`, `"{x: 1, y: 7}"`, `"\"a;b\""`} {
		if !strings.Contains(out, want) {
			t.Errorf("introspection lacks %s: %s", want, out)
		}
	}
}

type defNode struct {
	Name string
	Next *defNode `gql:"default:{name: \"end\", next: {name: \"last\", next: null}}"`
}

type defLoopA struct {
	B *defLoopB
}

type defLoopB struct {
	A *defLoopA `gql:"default:{b: {a: null}}"`
}

// A default that reaches an input object type still being derived, as in a
// recursive type, is checked once that type is complete.
func TestGQLTag_DefaultRecursive(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	fields := inputFields(t, graphql.InputOf[defNode](reg, graphql.InputOfConfig{}))
	want := map[string]interface{}{"name": "end", "next": map[string]interface{}{"name": "last", "next": nil}}
	if got := fields["next"].DefaultValue; !reflect.DeepEqual(got, want) {
		t.Errorf("default %#v", got)
	}

	inputFields(t, graphql.InputOf[defLoopA](reg, graphql.InputOfConfig{}))
	b := inputFields(t, graphql.InputOf[defLoopB](reg, graphql.InputOfConfig{}))
	if got := b["a"].DefaultValue; !reflect.DeepEqual(got, map[string]interface{}{"b": map[string]interface{}{"a": nil}}) {
		t.Errorf("default %#v", got)
	}

	args := graphql.ArgsOf[struct{ Node defNode }](graphql.NewTypeRegistry())
	if args["node"] == nil || args["node"].Type.String() != "defNodeInput!" {
		t.Errorf("args %v", args)
	}
}

type defOrderA struct {
	B *defOrderB
	Y int `gql:"?;default:3"`
}

type defOrderB struct {
	A *defOrderA `gql:"default:{}"`
}

// An object literal takes the defaults of the fields it leaves out, whichever
// type of a recursive pair is derived first.
func TestGQLTag_DefaultOrder(t *testing.T) {
	want := map[string]interface{}{"y": 3}
	for name, derive := range map[string]func(*graphql.TypeRegistry) *graphql.InputObject{
		"A first": func(reg *graphql.TypeRegistry) *graphql.InputObject {
			inputFields(t, graphql.InputOf[defOrderA](reg, graphql.InputOfConfig{}))
			return graphql.InputOf[defOrderB](reg, graphql.InputOfConfig{})
		},
		"B first": func(reg *graphql.TypeRegistry) *graphql.InputObject {
			return graphql.InputOf[defOrderB](reg, graphql.InputOfConfig{})
		},
	} {
		if got := inputFields(t, derive(graphql.NewTypeRegistry()))["a"].DefaultValue; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: default %#v, want %#v", name, got, want)
		}
	}
}

type defSelf struct {
	Name string
	Next *defSelf `gql:"default:{name: \"end\"}"`
}

type defCycleA struct {
	B *defCycleB `gql:"default:{}"`
}

type defCycleB struct {
	A *defCycleA `gql:"default:{}"`
}

type defUsesBad struct {
	P defBadPoint `gql:"default:{x: 1}"`
}

type defBadPoint struct {
	X int
	Y int `gql:"default:\"y\""`
}

type defBadMid struct {
	Bad defBadType
}

type defOuter struct {
	Mid defBadMid
}

type defOuter2 struct {
	Mid defBadMid
}

// A default that takes itself, or an invalid default, through the fields its
// literal leaves out is invalid, whichever type is derived first; and a type
// derived with one that reaches an invalid default is invalid, as for any
// invalid field type.
func TestGQLTag_DefaultTakesInvalid(t *testing.T) {
	takesSelf := "graphql: field Next of unit_test.defSelf: default {name: \"end\"} takes the default of field Next of unit_test.defSelf, which takes it in turn; give next a value in the literal"
	if err := inputError(graphql.InputOf[defSelf](graphql.NewTypeRegistry(), graphql.InputOfConfig{})); err == nil || err.Error() != takesSelf {
		t.Errorf("got %v", err)
	}
	for _, first := range []bool{true, false} {
		reg := graphql.NewTypeRegistry()
		var a, b *graphql.InputObject
		if first {
			a = graphql.InputOf[defCycleA](reg, graphql.InputOfConfig{})
			b = graphql.InputOf[defCycleB](reg, graphql.InputOfConfig{})
		} else {
			b = graphql.InputOf[defCycleB](reg, graphql.InputOfConfig{})
			a = graphql.InputOf[defCycleA](reg, graphql.InputOfConfig{})
		}
		for _, input := range []*graphql.InputObject{a, b} {
			if err := inputError(input); err == nil || !strings.Contains(err.Error(), "takes the default of field") {
				t.Errorf("A first %v: %s: %v", first, input, err)
			}
		}
	}

	err := inputError(graphql.InputOf[defUsesBad](graphql.NewTypeRegistry(), graphql.InputOfConfig{}))
	if err == nil || err.Error() != `graphql: field P of unit_test.defUsesBad: default {x: 1} takes the default of field Y of unit_test.defBadPoint, which is invalid` {
		t.Errorf("got %v", err)
	}

	// The outer types are derived before the invalid default is checked,
	// and later ones see the invalid type.
	reg := graphql.NewTypeRegistry()
	nested := `field Mid of unit_test.defOuter: graphql: field Bad of unit_test.defBadMid: graphql: field A of unit_test.defBadType: default "1"`
	if err := inputError(graphql.InputOf[defOuter](reg, graphql.InputOfConfig{})); err == nil || !strings.Contains(err.Error(), nested) {
		t.Errorf("outer: %v", err)
	}
	if err := inputError(graphql.InputOf[defOuter2](reg, graphql.InputOfConfig{})); err == nil || !strings.Contains(err.Error(), `field A of unit_test.defBadType: default "1"`) {
		t.Errorf("outer derived later: %v", err)
	}
	args := graphql.ArgsOf[defOuter](graphql.NewTypeRegistry())
	if len(args) != 1 || args["invalid"] == nil || !strings.Contains(args["invalid"].Type.Error().Error(), nested) {
		t.Errorf("arguments: %v", args)
	}
}

func inputError(input *graphql.InputObject) error {
	input.Fields()
	return input.Error()
}

type defKeyed struct {
	ID int `gql:"input"`
}

// A panic while arguments are derived, here in KeyField, leaves the registry
// able to set the defaults of later derivations.
func TestGQLTag_DefaultAfterPanic(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	reg.KeyField = func(reflect.Type, reflect.StructField) bool { panic("key") }
	func() {
		defer func() {
			if r := recover(); r != "key" {
				t.Fatalf("recovered %v, want the KeyField panic", r)
			}
		}()
		graphql.ArgsOf[defKeyed](reg, graphql.Create)
	}()
	reg.KeyField = nil
	if got := graphql.ArgsOf[defListArgs](reg)["size"].DefaultValue; got != 10 {
		t.Errorf("default %v", got)
	}
}

type defOps struct {
	ID    int    `gql:"key;create;default:7"`
	Title string `gql:"input?;default:\"untitled\""`
}

// Create and Update inputs have the default, and Patch inputs leave it out,
// since a field left out of a patch keeps its value. A key has it only in
// Create inputs, since a client always selects the record to change.
func TestGQLTag_DefaultOperations(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	for op, want := range map[graphql.Operation][2]interface{}{
		0:              {7, "untitled"},
		graphql.Create: {7, "untitled"},
		graphql.Update: {nil, "untitled"},
		graphql.Patch:  {nil, nil},
	} {
		fields := inputFields(t, graphql.InputOf[defOps](reg, graphql.InputOfConfig{Operation: op}))
		args := graphql.ArgsOf[defOps](reg, op)
		for i, name := range []string{"id", "title"} {
			if got := fields[name].DefaultValue; got != want[i] {
				t.Errorf("%v %s: default %v, want %v", op, name, got, want[i])
			}
			if got := args[name].DefaultValue; got != want[i] {
				t.Errorf("%v arguments %s: default %v, want %v", op, name, got, want[i])
			}
		}
	}
}

type defKeyedArgs struct {
	ID int `gql:"key"`
}

// ArgsOf called while the registry derives another type, as from KeyField,
// returns arguments with their defaults.
func TestGQLTag_DefaultNestedArgsOf(t *testing.T) {
	refused := "was called while the registry derives another type, as from KeyField, with defaults of the gql tag"
	tests := []struct {
		name   string
		outer  func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		hookOn reflect.Type
		nested func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		want   string
	}{
		{"no defaults", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			return graphql.ArgsOf[defKeyedArgs](reg, graphql.Update)
		},
			reflect.TypeFor[defKeyedArgs](), argsOf[struct{ N int }], ""},
		{"defaults of its own", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			return graphql.ArgsOf[defKeyedArgs](reg, graphql.Update)
		},
			reflect.TypeFor[defKeyedArgs](), argsOf[defListArgs], refused},
		{"defaults pending outside", func(reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
			return graphql.ArgsOf[defNestOuter](reg, graphql.Update)
		},
			reflect.TypeFor[defNestC](), argsOf[struct{ N int }], refused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := graphql.NewTypeRegistry()
			var nested graphql.FieldConfigArgument
			reg.KeyField = func(owner reflect.Type, _ reflect.StructField) bool {
				if owner == tt.hookOn && nested == nil {
					nested = tt.nested(reg)
				}
				return false
			}
			if outer := tt.outer(reg); outer["invalid"] != nil {
				t.Fatalf("outer: %v", outer["invalid"].Type.Error())
			}
			switch {
			case tt.want == "" && (nested["n"] == nil || nested["invalid"] != nil):
				t.Errorf("nested %v", nested)
			case tt.want != "" && (nested["invalid"] == nil || !strings.Contains(nested["invalid"].Type.Error().Error(), tt.want)):
				t.Errorf("nested %v", nested)
			}
		})
	}
}

type defNestB struct {
	X int `gql:"update?;default:7"`
}

type defNestC struct {
	ID int `gql:"key"`
}

type defNestOuter struct {
	ID int      `gql:"key"`
	B  defNestB `gql:"update"`
	C  defNestC `gql:"update"`
}

type defReplaced struct {
	Size int `gql:"default:oops"`
	Page int `gql:"default:1"`
}

// A field given in InputOfConfig.Fields replaces the derived one, default
// included, and its tag is not read.
func TestGQLTag_DefaultReplacedByConfig(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[defReplaced](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{
		"size": {Type: graphql.Int, DefaultValue: 20},
	}}); err != nil {
		t.Fatal(err)
	}
	args := graphql.ArgsOf[defReplaced](reg)
	if args["size"].DefaultValue != 20 || args["page"].DefaultValue != 1 {
		t.Errorf("size %v, page %v", args["size"].DefaultValue, args["page"].DefaultValue)
	}
	fields := inputFields(t, graphql.InputOf[defReplaced](reg, graphql.InputOfConfig{}))
	if fields["size"].DefaultValue != 20 || fields["page"].DefaultValue != 1 {
		t.Errorf("size %v, page %v", fields["size"].DefaultValue, fields["page"].DefaultValue)
	}
}

type (
	defBadSyntax struct {
		A int `gql:"default:{"`
	}
	defBadTrailing struct {
		A int `gql:"default:1 2"`
	}
	defBadVariable struct {
		A []int `gql:"default:[1, $v]"`
	}
	defBadObjectVar struct {
		P defPoint `gql:"default:{x: $v}"`
	}
	defBadNull struct {
		A *int `gql:"default:null"`
	}
	defBadType struct {
		A int `gql:"default:\"1\""`
	}
	defBadIntRange struct {
		A int64 `gql:"?;default:5000000000"`
	}
	defBadEmpty struct {
		A int `gql:"default:"`
	}
	defBadField struct {
		P defPoint `gql:"default:{z: 1}"`
	}
	defBadNested struct {
		In defBadType
	}
	defBadTwice struct {
		A int `gql:"default:x"`
		M map[string]int
	}
	defBadInList struct {
		Ps []defBadPoint `gql:"default:[{x: 1}]"`
	}
	defBadWrap struct {
		P defBadPoint
	}
	defBadInObject struct {
		W defBadWrap `gql:"default:{p: {x: 1}}"`
	}
	defNotObject struct {
		P defPoint `gql:"default:1"`
	}
	defBadDup struct {
		Ps []defPoint `gql:"default:[{x: 1, x: 2}]"`
	}
)

func inputOf[T any](reg *graphql.TypeRegistry) *graphql.InputObject {
	return graphql.InputOf[T](reg, graphql.InputOfConfig{})
}

func argsOf[T any](reg *graphql.TypeRegistry) graphql.FieldConfigArgument {
	return graphql.ArgsOf[T](reg)
}

// An invalid default makes the derived type or arguments invalid, so that
// NewSchema rejects them.
func TestGQLTag_DefaultErrors(t *testing.T) {
	tests := []struct {
		name  string
		input func(*graphql.TypeRegistry) *graphql.InputObject
		args  func(*graphql.TypeRegistry) graphql.FieldConfigArgument
		want  string
	}{
		{"syntax", inputOf[defBadSyntax], argsOf[defBadSyntax],
			"graphql: field A of unit_test.defBadSyntax: default { is not a GraphQL value"},
		{"trailing", inputOf[defBadTrailing], argsOf[defBadTrailing],
			`default 1 2 is not a single GraphQL value: " 2" follows it`},
		{"variable", inputOf[defBadVariable], argsOf[defBadVariable],
			"default [1, $v] has the variable $v; a default is a constant"},
		{"variable in object", inputOf[defBadObjectVar], argsOf[defBadObjectVar],
			"has the variable $v"},
		{"null", inputOf[defBadNull], argsOf[defBadNull],
			"default null is the same as no default; leave it out"},
		{"type", inputOf[defBadType], argsOf[defBadType],
			`default "1" is not a valid Int!: Expected type "Int", found "1".`},
		{"Int past 32 bits", inputOf[defBadIntRange], argsOf[defBadIntRange],
			`default 5000000000 is not a valid Int: Expected type "Int", found 5000000000.`},
		{"empty", inputOf[defBadEmpty], argsOf[defBadEmpty],
			"gql tag option default has no value; write a GraphQL value, as default:10"},
		{"unknown field", inputOf[defBadField], argsOf[defBadField],
			`In field "z": Unknown field.`},
		{"nested", inputOf[defBadNested], argsOf[defBadNested],
			`field A of unit_test.defBadType: default "1"`},
		{"first error wins", inputOf[defBadTwice], argsOf[defBadTwice],
			"no GraphQL type for map[string]int"},
		{"invalid default in a list item", inputOf[defBadInList], argsOf[defBadInList],
			"default [{x: 1}] takes the default of field Y of unit_test.defBadPoint, which is invalid"},
		{"invalid default in a nested object", inputOf[defBadInObject], argsOf[defBadInObject],
			"default {p: {x: 1}} takes the default of field Y of unit_test.defBadPoint, which is invalid"},
		{"not an object", inputOf[defNotObject], argsOf[defNotObject],
			`default 1 is not a valid defPointInput!: Expected "defPointInput", found not an object.`},
		{"field given twice", inputOf[defBadDup], argsOf[defBadDup],
			"default [{x: 1, x: 2}] gives the field x more than once"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A nested type with an invalid default is invalid itself, and
			// the schema that reaches it is rejected.
			for role, args := range map[string]graphql.FieldConfigArgument{
				"InputOf": {"in": {Type: tt.input(graphql.NewTypeRegistry())}},
				"ArgsOf":  tt.args(graphql.NewTypeRegistry()),
			} {
				_, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
					"x": &graphql.Field{Type: graphql.String, Args: args},
				}})})
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("%s: got %v, want %q", role, err, tt.want)
				}
			}
		})
	}
}

type defRetryA struct {
	X int `gql:"update?;default:7"`
}

type defRetryB struct {
	A *defRetryA `gql:"update;default:{}"`
}

type defRetryN struct {
	B defRetryB `gql:"update"`
}

// A nested ArgsOf refused for its defaults leaves the types it derived to
// the outer derivation, which sets their defaults once its own types are
// complete, so a later ArgsOf succeeds.
func TestGQLTag_DefaultNestedArgsOfRetry(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	var nested graphql.FieldConfigArgument
	reg.KeyField = func(owner reflect.Type, _ reflect.StructField) bool {
		if owner == reflect.TypeFor[defRetryA]() && nested == nil {
			nested = graphql.ArgsOf[defRetryN](reg, graphql.Update)
		}
		return false
	}
	inputFields(t, graphql.InputOf[defRetryA](reg, graphql.InputOfConfig{Operation: graphql.Update}))
	if nested["invalid"] == nil {
		t.Fatalf("nested %v", nested)
	}
	args := graphql.ArgsOf[defRetryN](reg, graphql.Update)
	if args["invalid"] != nil {
		t.Fatal(args["invalid"].Type.Error())
	}
	b := inputFields(t, graphql.InputOf[defRetryB](reg, graphql.InputOfConfig{Operation: graphql.Update}))
	if got := b["a"].DefaultValue; !reflect.DeepEqual(got, map[string]interface{}{"x": 7}) {
		t.Errorf("default %#v", got)
	}
}

// InputOf does not apply the deprecated option of the gql tag; a field given
// in InputOfConfig.Fields deprecates a derived field.
func TestInputOf_Deprecated(t *testing.T) {
	type Filter struct {
		Name  *string `gql:"deprecated:Use title."`
		Title *string
	}
	reg := graphql.NewTypeRegistry()
	input := graphql.InputOf[Filter](reg, graphql.InputOfConfig{})
	if reason := input.Fields()["name"].DeprecationReason; reason != "" {
		t.Errorf("tag applied: %q", reason)
	}
	reg = graphql.NewTypeRegistry()
	input = graphql.InputOf[Filter](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{
		"name": {Type: graphql.String, DeprecationReason: "Use title."},
	}})
	if err := input.Error(); err != nil {
		t.Fatal(err)
	}
	if reason := input.Fields()["name"].DeprecationReason; reason != "Use title." {
		t.Errorf("given field: %q", reason)
	}

	// ArgsOf keeps the deprecation of a field given in the configuration.
	reg = graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[Filter](reg, graphql.InputOfConfig{Fields: graphql.InputObjectConfigFieldMap{
		"name": {Type: graphql.String, DeprecationReason: "Use title."},
	}}); err != nil {
		t.Fatal(err)
	}
	args := graphql.ArgsOf[Filter](reg)
	if reason := args["name"].DeprecationReason; reason != "Use title." {
		t.Errorf("argument: %q", reason)
	}
	if reason := graphql.ArgsOf[Filter](graphql.NewTypeRegistry())["name"].DeprecationReason; reason != "" {
		t.Errorf("tag applied to an argument: %q", reason)
	}
}

type inDeprecatedPart struct {
	Promoted *string `gql:"deprecated:Promoted."`
}

type inDeprecatedNested struct {
	City *string `gql:"deprecated:City."`
}

type inDeprecated struct {
	inDeprecatedPart
	ID       string                `gql:"key"`
	Kept     *string               `gql:"input"`
	Pointer  *string               `gql:"input;deprecated:Pointer."`
	Null     sql.NullString        `gql:"input;deprecated:Null."`
	Optional graphql.Optional[int] `gql:"input;deprecated:Optional."`
	List     []string              `gql:"input;deprecated:List."`
	Tagged   int                   `gql:"input;?;deprecated:Tagged."`
	Default  int                   `gql:"input;default:1;deprecated:Default."`
	Nested   *inDeprecatedNested   `gql:"input;deprecated:Nested."`
}

func deprecationReasons(fields map[string]string) map[string]string {
	for name, reason := range fields {
		if reason == "" {
			delete(fields, name)
		}
	}
	return fields
}

func argReasons(t *testing.T, args graphql.FieldConfigArgument) map[string]string {
	t.Helper()
	if invalid := args["invalid"]; invalid != nil {
		t.Fatal(invalid.Type.Error())
	}
	reasons := map[string]string{}
	for name, arg := range args {
		reasons[name] = arg.DeprecationReason
	}
	return deprecationReasons(reasons)
}

func inputReasons(t *testing.T, input *graphql.InputObject) map[string]string {
	t.Helper()
	reasons := map[string]string{}
	for name, field := range inputFields(t, input) {
		reasons[name] = field.DeprecationReason
	}
	return deprecationReasons(reasons)
}

// With DeprecateInputs, the deprecated option applies to each optional field of
// the type, as an input object and as arguments, and to no other type.
func TestInputOf_DeprecateInputs(t *testing.T) {
	want := map[string]string{
		"promoted": "Promoted.", "pointer": "Pointer.", "null": "Null.", "optional": "Optional.", "list": "List.",
		"tagged": "Tagged.", "default": "Default.", "nested": "Nested.",
	}
	reg := graphql.NewTypeRegistry()
	input := graphql.InputOf[inDeprecated](reg, graphql.InputOfConfig{DeprecateInputs: true})
	if got := inputReasons(t, input); !reflect.DeepEqual(got, want) {
		t.Errorf("input: got %v, want %v", got, want)
	}
	if got := inputReasons(t, graphql.InputOf[inDeprecatedNested](reg, graphql.InputOfConfig{})); len(got) != 0 {
		t.Errorf("the type of a field: %v, want none", got)
	}
	args := graphql.ArgsOf[inDeprecated](reg)
	if got := argReasons(t, args); !reflect.DeepEqual(got, want) {
		t.Errorf("arguments: got %v, want %v", got, want)
	}
	// NewSchema accepts them, and prints them.
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"byArgs":  {Type: graphql.String, Args: args},
		"byInput": {Type: graphql.String, Args: graphql.FieldConfigArgument{"input": {Type: input}}},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	if sdl := graphql.PrintSchema(schema); strings.Count(sdl, `default: Int! = 1 @deprecated(reason: "Default.")`) != 2 {
		t.Errorf("the schema is\n%s", sdl)
	}

	// Without it, nothing is deprecated, in an embedding type neither.
	reg = graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[inDeprecatedPart](reg, graphql.InputOfConfig{DeprecateInputs: true}); err != nil {
		t.Fatal(err)
	}
	if got := inputReasons(t, graphql.InputOf[inDeprecated](reg, graphql.InputOfConfig{})); len(got) != 0 {
		t.Errorf("without the option: %v, want none", got)
	}
	if got := argReasons(t, graphql.ArgsOf[inDeprecated](reg)); len(got) != 0 {
		t.Errorf("arguments without the option: %v, want none", got)
	}
	if got := argReasons(t, graphql.ArgsOf[inDeprecatedPart](reg)); !reflect.DeepEqual(got, map[string]string{"promoted": "Promoted."}) {
		t.Errorf("the embedded type: %v", got)
	}
}

// A field given or omitted by the configuration is not that of the tag.
func TestInputOf_DeprecateInputsWithFields(t *testing.T) {
	type Filter struct {
		Required string  `gql:"deprecated:Tag."`
		Omitted  string  `gql:"deprecated:Tag."`
		Name     *string `gql:"deprecated:Tag."`
	}
	config := graphql.InputOfConfig{
		DeprecateInputs: true,
		Fields:          graphql.InputObjectConfigFieldMap{"required": {Type: graphql.NewNonNull(graphql.String)}},
		Omit:            []string{"omitted"},
	}
	if got := inputReasons(t, graphql.InputOf[Filter](graphql.NewTypeRegistry(), config)); !reflect.DeepEqual(got, map[string]string{"name": "Tag."}) {
		t.Errorf("got %v, want name alone", got)
	}
}

// A required field cannot be deprecated: the error names it and the input, for
// the operations in which it is required.
func TestInputOf_DeprecateInputsRequired(t *testing.T) {
	type Product struct {
		ID    string `gql:"key"`
		Price int    `gql:"input;deprecated:Use cost."`
		Stock int    `gql:"input;default:1;deprecated:Use units."`
	}
	const message = "graphql: field Price of unit_test.Product as %s is required, so InputOfConfig.DeprecateInputs cannot deprecate it; make it optional or give it in InputOfConfig.Fields"
	for _, c := range []struct {
		op          graphql.Operation
		input, args string
		want        map[string]string
	}{
		{0, "an input", "arguments", nil},
		{graphql.Create, "a create input", "create arguments", nil},
		{graphql.Update, "an update input", "update arguments", nil},
		{graphql.Patch, "", "", map[string]string{"price": "Use cost.", "stock": "Use units."}},
		{graphql.Delete, "", "", map[string]string{}},
	} {
		reg := graphql.NewTypeRegistry()
		input := graphql.InputOf[Product](reg, graphql.InputOfConfig{Operation: c.op, DeprecateInputs: true})
		args := graphql.ArgsOf[Product](reg, c.op)
		if c.want != nil {
			if got := inputReasons(t, input); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%v: input %v, want %v", c.op, got, c.want)
			}
			if got := argReasons(t, args); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%v: arguments %v, want %v", c.op, got, c.want)
			}
			continue
		}
		if err := input.Error(); err == nil || err.Error() != fmt.Sprintf(message, c.input) {
			t.Errorf("%v: input: %v", c.op, err)
		}
		if arg := args["invalid"]; arg == nil || arg.Type.Error() == nil || arg.Type.Error().Error() != fmt.Sprintf(message, c.args) {
			t.Errorf("%v: arguments: %v", c.op, args)
		}
	}
}

// The option is part of the configuration: it is refused once the type was
// derived without it, and with a ready input object type.
func TestConfigureType_DeprecateInputsRefused(t *testing.T) {
	type Filter struct {
		Name *string `gql:"deprecated:Use title."`
	}
	type Embedding struct{ Filter }
	config := graphql.InputOfConfig{DeprecateInputs: true}

	reg := graphql.NewTypeRegistry()
	graphql.ArgsOf[Filter](reg)
	want := "graphql: unit_test.Filter as an input is already derived as arguments; configure it before ArgsOf"
	if err := graphql.ConfigureType[Filter](reg, config); err == nil || err.Error() != want {
		t.Errorf("after ArgsOf: %v", err)
	}
	if graphql.ArgsOf[Filter](reg)["invalid"] == nil {
		t.Error("the arguments must be invalid after a refused configuration")
	}

	reg = graphql.NewTypeRegistry()
	graphql.InputOf[Filter](reg, graphql.InputOfConfig{})
	if err := graphql.InputOf[Filter](reg, config).Error(); err == nil || !strings.Contains(err.Error(), "already derived as FilterInput") {
		t.Errorf("after InputOf: %v", err)
	}

	// It does not apply to the fields that another type promoted.
	reg = graphql.NewTypeRegistry()
	embedding := graphql.InputOf[Embedding](reg, graphql.InputOfConfig{})
	if err := graphql.ConfigureType[Filter](reg, config); err != nil || embedding.Error() != nil {
		t.Errorf("after an embedding type: %v, %v", err, embedding.Error())
	}

	ready := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Ready", Fields: graphql.InputObjectConfigFieldMap{"name": {Type: graphql.String}}})
	if err := graphql.ConfigureType[Filter](graphql.NewTypeRegistry(), graphql.InputOfConfig{Input: ready, DeprecateInputs: true}); err == nil || !strings.Contains(err.Error(), "leave the other fields of InputOfConfig empty") {
		t.Errorf("with a ready input: %v", err)
	}
}
