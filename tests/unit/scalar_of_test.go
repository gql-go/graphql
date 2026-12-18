package unit_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

type scMoney int64

type scLevel int8

type scPoint struct{ Lat, Lng float64 }

func (p scPoint) MarshalText() ([]byte, error) {
	if p.Lat > 90 {
		return nil, fmt.Errorf("latitude out of range")
	}
	return []byte(fmt.Sprintf("%g,%g", p.Lat, p.Lng)), nil
}

func (p *scPoint) UnmarshalText(text []byte) error {
	_, err := fmt.Sscanf(string(text), "%g,%g", &p.Lat, &p.Lng)
	return err
}

type scStatus string

const (
	scActive   scStatus = "active"
	scInactive scStatus = "inactive"
)

type scThing struct {
	Price    scMoney
	Prices   []scMoney
	Level    scLevel
	Where    scPoint
	Maybe    *scPoint
	Status   scStatus
	Was      sql.Null[scStatus]
	When     time.Time
	Deleted  sql.NullTime
	Optional graphql.Optional[scMoney]
}

type scArgs struct {
	Thing scThing `gql:"name:thing"`
}

var scDate = graphql.NewScalar(graphql.ScalarConfig{
	Name: "Date",
	Serialize: func(value interface{}) interface{} {
		if t, ok := value.(time.Time); ok {
			return t.Format(time.DateOnly)
		}
		return nil
	},
	ParseValue: func(value interface{}) interface{} {
		t, err := time.Parse(time.DateOnly, fmt.Sprint(value))
		if err != nil {
			return nil
		}
		return t
	},
	ParseLiteral: func(valueAST ast.Value) interface{} {
		if s, ok := valueAST.(*ast.StringValue); ok {
			if t, err := time.Parse(time.DateOnly, s.Value); err == nil {
				return t
			}
		}
		return nil
	},
})

func scRegistry(t *testing.T) *graphql.TypeRegistry {
	t.Helper()
	reg := graphql.NewTypeRegistry()
	for _, err := range []error{
		graphql.ConfigureType[*scMoney](reg, graphql.ScalarOfConfig{Name: "Money", Description: "An amount in cents."}),
		graphql.ConfigureType[scLevel](reg, graphql.ScalarOfConfig{}),
		graphql.ConfigureType[scPoint](reg, graphql.ScalarOfConfig{Name: "Point"}),
		graphql.ConfigureType[scStatus](reg, graphql.EnumOfConfig[scStatus]{
			Name:   "Status",
			Values: map[string]scStatus{"ACTIVE": scActive, "INACTIVE": scInactive},
		}),
		graphql.ConfigureType[time.Time](reg, graphql.ScalarOfConfig{Scalar: scDate}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

func TestConfigureType_ScalarsAndEnums(t *testing.T) {
	reg := scRegistry(t)
	object := ofFields(t, graphql.ObjectOf[scThing](reg, graphql.ObjectOfConfig{}))
	want := map[string]string{
		"price": "Money!", "prices": "[Money!]", "level": "scLevel!", "where": "Point!", "maybe": "Point",
		"status": "Status!", "was": "Status", "when": "Date!", "deleted": "Date", "optional": "Money",
	}
	for name, typ := range want {
		if field, ok := object[name]; !ok || field.Type.String() != typ {
			t.Errorf("object %s: got %v, want %s", name, field, typ)
		}
	}
	if money := object["price"].Type.(*graphql.NonNull).OfType.(*graphql.Scalar); money.Description() != "An amount in cents." {
		t.Errorf("description %q", money.Description())
	}
	input := inputFields(t, graphql.InputOf[scThing](reg, graphql.InputOfConfig{}))
	if got := input["where"].Type.String(); got != "Point!" {
		t.Errorf("input where: %s", got)
	}

	var got scThing
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"save": &graphql.Field{
				Type: graphql.ObjectOf[scThing](reg, graphql.ObjectOfConfig{}),
				Args: graphql.ArgsOf[scArgs](reg),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					args, err := graphql.ArgsAs[scArgs](p)
					got = args.Thing
					return args.Thing, err
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation($where: Point!) {
		save(thing: {price: 150, prices: [1, 2], level: 3, where: $where, maybe: "3,4", status: ACTIVE, was: INACTIVE,
			when: "2026-12-08", deleted: "2026-01-02", optional: 7}) {
			price prices level where maybe status was when deleted optional
		}
	}`, VariableValues: map[string]interface{}{"where": "1.5,2.5"}})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	out, _ := json.Marshal(result.Data)
	wantJSON := `{"save":{"deleted":"2026-01-02","level":3,"maybe":"3,4","optional":7,"price":150,"prices":[1,2],"status":"ACTIVE","was":"INACTIVE","when":"2026-12-08","where":"1.5,2.5"}}`
	if string(out) != wantJSON {
		t.Errorf("got  %s\nwant %s", out, wantJSON)
	}
	if got.Price != 150 || got.Where != (scPoint{1.5, 2.5}) || got.Status != scActive || got.Was.V != scInactive || !got.Deleted.Valid {
		t.Errorf("decoded %+v", got)
	}
}

// Values that do not fit a derived scalar are rejected.
func TestConfigureType_DerivedScalarValues(t *testing.T) {
	reg := scRegistry(t)
	type args struct {
		Level scLevel
		Where scPoint
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{
				Type: graphql.ObjectOf[scThing](reg, graphql.ObjectOfConfig{}),
				Args: graphql.ArgsOf[args](reg),
				Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return scThing{Maybe: &scPoint{Lat: 100}, Price: 5}, nil
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`{ x(level: 300, where: "1,2") { price } }`,
		`{ x(level: 1, where: 3) { price } }`,
		`{ x(level: 1, where: "not a point") { price } }`,
	} {
		if result := graphql.Do(graphql.Params{Schema: schema, RequestString: query}); len(result.Errors) == 0 {
			t.Errorf("%s: no error", query)
		}
	}
	vars := graphql.Do(graphql.Params{Schema: schema, RequestString: `query($l: scLevel!, $w: Point!) { x(level: $l, where: $w) { price } }`,
		VariableValues: map[string]interface{}{"l": 300, "w": 4}})
	if len(vars.Errors) == 0 {
		t.Error("variables that do not fit: no error")
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x(level: 1, where: "1,2") { price maybe } }`})
	if out, _ := json.Marshal(result.Data); string(out) != `{"x":{"maybe":null,"price":5}}` {
		t.Errorf("a value whose MarshalText fails: %s", out)
	}
}

type scOther string

type scBad struct{ A, B string }

type scHolder struct{ Status scStatus }

func TestConfigureType_LeafRefusals(t *testing.T) {
	badScalar := graphql.NewScalar(graphql.ScalarConfig{Name: "Bad"})
	other := graphql.TypedEnum(graphql.TypedEnumConfig[scOther]{Name: "Other", Values: map[string]graphql.TypedEnumValue[scOther]{"A": {Value: "a"}}})
	tests := []struct {
		name      string
		configure func(*graphql.TypeRegistry) error
		want      string
	}{
		{"ready scalar with a name", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[scMoney](reg, graphql.ScalarOfConfig{Name: "M", Scalar: scDate})
		}, "a ready Scalar has its own name and description"},
		{"invalid ready scalar", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[scMoney](reg, graphql.ScalarOfConfig{Scalar: badScalar})
		}, `must provide "serialize" function`},
		{"ready enum with values", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[scOther](reg, graphql.EnumOfConfig[scOther]{Enum: other, Values: map[string]scOther{}})
		}, "a ready Enum has its own name, description and values"},
		{"ready enum of another type", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[scStatus](reg, graphql.EnumOfConfig[scStatus]{Enum: other})
		}, "enum Other has values of type unit_test.scOther"},
		{"enum without values", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[scStatus](reg, graphql.EnumOfConfig[scStatus]{})
		}, "Status values must be an object"},
		{"enum of a type that is not comparable", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[[]int](reg, graphql.EnumOfConfig[[]int]{Name: "Ints"})
		}, "is not comparable"},
		{"struct without text methods", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[scBad](reg, graphql.ScalarOfConfig{})
		}, "has no scalar to derive; give it MarshalText and UnmarshalText, or a ready Scalar"},
		{"interface type", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[fmt.Stringer](reg, graphql.ScalarOfConfig{})
		}, "is an interface type"},
		{"database null type", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[sql.NullString](reg, graphql.ScalarOfConfig{})
		}, "only makes a field optional; configure the type of its value instead"},
		{"Optional", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[graphql.Optional[scMoney]](reg, graphql.ScalarOfConfig{})
		}, "only makes a field optional"},
		{"configured twice", func(reg *graphql.TypeRegistry) error {
			graphql.ConfigureType[scMoney](reg, graphql.ScalarOfConfig{})
			return graphql.ConfigureType[scMoney](reg, graphql.ScalarOfConfig{})
		}, "unit_test.scMoney as a scalar or enum is already configured"},
		{"configured as an object", func(reg *graphql.TypeRegistry) error {
			graphql.ConfigureType[scPoint](reg, graphql.ObjectOfConfig{Description: "A point."})
			return graphql.ConfigureType[scPoint](reg, graphql.ScalarOfConfig{})
		}, "is already configured or derived as an object or input object type"},
		{"name taken", func(reg *graphql.TypeRegistry) error {
			graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Name: "Money"})
			return graphql.ConfigureType[scMoney](reg, graphql.ScalarOfConfig{Name: "Money"})
		}, "both derive a type named Money"},
		{"invalid name", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[scMoney](reg, graphql.ScalarOfConfig{Name: "1bad"})
		}, "Names must match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.configure(graphql.NewTypeRegistry()); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}

	// A type already used by derived fields is refused, and so are those
	// types; a refused type fails the types derived afterwards.
	reg := graphql.NewTypeRegistry()
	holder := graphql.ObjectOf[scHolder](reg, graphql.ObjectOfConfig{})
	if err := graphql.ConfigureType[scStatus](reg, graphql.EnumOfConfig[scStatus]{Values: map[string]scStatus{"A": scActive}}); err == nil ||
		!strings.Contains(err.Error(), "is already the type of fields of unit_test.scHolder; configure it before deriving the types that use it") {
		t.Errorf("used before: %v", err)
	}
	if err := holder.Error(); err == nil {
		t.Error("the type using it must be invalid")
	}
	if err := graphql.InputOf[scHolder](reg, graphql.InputOfConfig{}).Error(); err == nil {
		t.Error("a type derived after the refusal must be invalid")
	}

	// A type configured as a scalar or enum is not derived as an object or
	// an input, nor configured as one.
	reg = scRegistry(t)
	if err := graphql.ObjectOf[scPoint](reg, graphql.ObjectOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "is configured as a scalar or enum, not as an object type") {
		t.Errorf("ObjectOf: %v", err)
	}
	if err := graphql.InputOf[scPoint](reg, graphql.InputOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "not as an input object type") {
		t.Errorf("InputOf: %v", err)
	}
	if err := graphql.ConfigureType[scPoint](reg, graphql.ObjectOfConfig{Description: "A point."}); err == nil || !strings.Contains(err.Error(), "is configured as a scalar or enum") {
		t.Errorf("ConfigureType object: %v", err)
	}
}

// A ready enum with values of the Go type, or with no Go type, is accepted.
func TestConfigureType_ReadyEnum(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	typed := graphql.TypedEnum(graphql.TypedEnumConfig[scStatus]{Name: "Status", Values: map[string]graphql.TypedEnumValue[scStatus]{
		"ACTIVE": {Value: scActive, Description: "Can log in."},
	}})
	if err := graphql.ConfigureType[scStatus](reg, graphql.EnumOfConfig[scStatus]{Enum: typed}); err != nil {
		t.Fatal(err)
	}
	if got := ofFields(t, graphql.ObjectOf[scHolder](reg, graphql.ObjectOfConfig{}))["status"].Type.String(); got != "Status!" {
		t.Errorf("status %s", got)
	}
	plain := graphql.NewEnum(graphql.EnumConfig{Name: "Plain", Values: graphql.EnumValueConfigMap{"A": {Value: "a"}}})
	if err := graphql.ConfigureType[scOther](graphql.NewTypeRegistry(), graphql.EnumOfConfig[scOther]{Enum: plain}); err != nil {
		t.Errorf("an enum without a Go type: %v", err)
	}
}

type scUint uint8

type scFloat float32

type scString string

type scBool bool

type scConversions struct {
	Money  scMoney
	Point  scPoint
	Uint   scUint
	Float  scFloat
	String scString
	Bool   scBool
	Was    sql.Null[scStatus]
}

// Derived scalars convert between the Go type and the built-in scalar it is
// defined from, and reject what does not fit.
func TestConfigureType_DerivedScalarConversions(t *testing.T) {
	reg := scRegistry(t)
	for _, err := range []error{
		graphql.ConfigureType[scUint](reg, graphql.ScalarOfConfig{}),
		graphql.ConfigureType[scFloat](reg, graphql.ScalarOfConfig{}),
		graphql.ConfigureType[scString](reg, graphql.ScalarOfConfig{}),
		graphql.ConfigureType[scBool](reg, graphql.ScalarOfConfig{}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	fields := ofFields(t, graphql.ObjectOf[scConversions](reg, graphql.ObjectOfConfig{}))
	scalar := func(name string) *graphql.Scalar {
		return fields[name].Type.(*graphql.NonNull).OfType.(*graphql.Scalar)
	}
	money := scMoney(7)
	checks := []struct {
		name      string
		got, want interface{}
	}{
		{"money from a pointer", scalar("money").Serialize(&money), 7},
		{"money from another kind", scalar("money").Serialize("x"), nil},
		{"money from nil", scalar("money").Serialize(nil), nil},
		{"money from a string", scalar("money").ParseValue("x"), nil},
		{"point from a number", scalar("point").Serialize(5), nil},
		{"point parsed from a number", scalar("point").ParseValue(5), nil},
		{"uint", scalar("uint").ParseValue(5), scUint(5)},
		{"negative uint", scalar("uint").ParseValue(-1), nil},
		{"uint overflow", scalar("uint").ParseValue(300), nil},
		{"float", scalar("float").ParseValue(1.5), scFloat(1.5)},
		{"float overflow", scalar("float").ParseValue(1e40), nil},
		{"string", scalar("string").ParseValue("s"), scString("s")},
		{"bool", scalar("bool").ParseLiteral(&ast.BooleanValue{Value: true}), scBool(true)},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s: got %#v, want %#v", c.name, c.got, c.want)
		}
	}

	// A database null type of a configured type is read without Value.
	was := fields["was"].Resolve
	for source, want := range map[*scConversions]interface{}{
		{Was: sql.Null[scStatus]{V: scActive, Valid: true}}: scActive,
		{}: nil,
	} {
		if got, err := was(graphql.ResolveParams{Source: source}); err != nil || got != want {
			t.Errorf("was: got %v, %v, want %v", got, err, want)
		}
	}
}

// A refused configuration fails the types derived afterwards, and stays.
func TestConfigureType_LeafRefusalStays(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[scStatus](reg, graphql.EnumOfConfig[scStatus]{Name: "1bad", Values: map[string]scStatus{"A": scActive}}); err == nil {
		t.Fatal("the configuration must be refused")
	}
	if err := graphql.ConfigureType[scStatus](reg, graphql.EnumOfConfig[scStatus]{Values: map[string]scStatus{"A": scActive}}); err == nil {
		t.Error("a configuration after a refused one was accepted")
	}
	if err := graphql.ObjectOf[scHolder](reg, graphql.ObjectOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "Names must match") {
		t.Errorf("a type using the refused one: %v", err)
	}
	if err := graphql.ConfigureType[ofSelfPointer](reg, graphql.ScalarOfConfig{}); err == nil || !strings.Contains(err.Error(), "points to itself") {
		t.Errorf("a type pointing to itself: %v", err)
	}
}

// A scalar derived from an integer type parses as Int does, so a literal past
// the signed 32-bit range fails validation, as a variable with that value
// fails coercion, whatever the size of the Go type.
func TestConfigureType_DerivedIntScalarRange(t *testing.T) {
	type bigInt int64
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[bigInt](reg, graphql.ScalarOfConfig{Name: "BigInt"}); err != nil {
		t.Fatal(err)
	}
	type args struct {
		A bigInt `json:"a"`
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{Type: graphql.String, Args: graphql.ArgsOf[args](reg),
				Resolve: func(graphql.ResolveParams) (interface{}, error) { return "ok", nil }},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ x(a: 2147483647) }"}); len(result.Errors) > 0 {
		t.Errorf("the largest Int: %v", result.Errors)
	}
	literal := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ x(a: 5000000000) }"})
	if len(literal.Errors) != 1 || !strings.Contains(literal.Errors[0].Message, `Argument "a" has invalid value 5000000000.`) {
		t.Errorf("a literal past 32 bits: %v", literal.Errors)
	}
	variable := graphql.Do(graphql.Params{Schema: schema, RequestString: "query($a: BigInt!) { x(a: $a) }",
		VariableValues: map[string]interface{}{"a": 5000000000}})
	if len(variable.Errors) == 0 {
		t.Error("a variable past 32 bits: no error")
	}
}
