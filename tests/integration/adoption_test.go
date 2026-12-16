package integration_test

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// Null wrappers embed a database null type, as null libraries define them.
type nwString struct{ sql.NullString }

type nwInt struct{ sql.NullInt64 }

type nwHolder struct {
	Name  nwString
	Count nwInt
	Ptr   *nwString
}

type nwArgs struct {
	Name  nwString
	Count nwInt
}

func TestNullWrappers(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	object := ofFields(t, graphql.ObjectOf[nwHolder](reg, graphql.ObjectOfConfig{}))
	input := inputFields(t, graphql.InputOf[nwHolder](reg, graphql.InputOfConfig{}))
	args := graphql.ArgsOf[nwArgs](reg)
	for name, want := range map[string]string{"name": "String", "count": "Int", "ptr": "String"} {
		if got := object[name].Type.String(); got != want {
			t.Errorf("object %s: %s, want %s", name, got, want)
		}
		if got := input[name].Type.String(); got != want {
			t.Errorf("input %s: %s, want %s", name, got, want)
		}
	}
	if args["name"].Type.String() != "String" || args["count"].Type.String() != "Int" {
		t.Errorf("args %v", args)
	}

	var got nwArgs
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{
				Type: graphql.ObjectOf[nwHolder](reg, graphql.ObjectOfConfig{}),
				Args: args,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					var err error
					got, err = graphql.ArgsAs[nwArgs](p)
					return nwHolder{Name: got.Name, Count: got.Count}, err
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x(name: "n", count: 3) { name count ptr } }`})
	if out, _ := json.Marshal(result); string(out) != `{"data":{"x":{"count":3,"name":"n","ptr":null}}}` {
		t.Errorf("got %s", out)
	}
	if !got.Name.Valid || got.Name.String != "n" || got.Count.Int64 != 3 {
		t.Errorf("decoded %+v", got)
	}
}

// nullStringScalar is a ready scalar for sql.NullString as older schemas
// write them: it returns a plain string for a literal and a sql.NullString
// for a variable.
var nullStringScalar = graphql.NewScalar(graphql.ScalarConfig{
	Name: "NullString",
	Serialize: func(value interface{}) interface{} {
		switch v := value.(type) {
		case sql.NullString:
			if !v.Valid {
				return nil
			}
			return "value:" + v.String
		case *sql.NullString:
			if !v.Valid {
				return nil
			}
			return "pointer:" + v.String
		}
		return nil
	},
	ParseValue: func(value interface{}) interface{} {
		if s, ok := value.(string); ok {
			return sql.NullString{String: s, Valid: true}
		}
		return nil
	},
	ParseLiteral: func(valueAST ast.Value) interface{} {
		if s, ok := valueAST.(*ast.StringValue); ok {
			return s.Value
		}
		return nil
	},
})

type nsHolder struct {
	Nick    sql.NullString
	NickPtr *sql.NullString
	Wrapped nwString
	Deep    sql.Null[*sql.NullString]
}

type nsArgs struct {
	Nick    sql.NullString
	Wrapped nwString
}

// A database null type configured with a ready scalar keeps that scalar,
// stays nullable, and its scalar receives the field's value as declared;
// ArgsAs decodes what the scalar parses, the null type or the type of its
// value, through Scan.
func TestNullTypeWithReadyScalar(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	for _, err := range []error{
		graphql.ConfigureType[sql.NullString](reg, graphql.ScalarOfConfig{Scalar: nullStringScalar}),
		graphql.ConfigureType[nwString](reg, graphql.ScalarOfConfig{Scalar: graphql.NewScalar(graphql.ScalarConfig{
			Name:      "WrappedString",
			Serialize: func(v interface{}) interface{} { return v.(nwString).String },
			ParseValue: func(v interface{}) interface{} {
				return nwString{sql.NullString{String: fmt.Sprint(v), Valid: true}}
			},
			ParseLiteral: func(valueAST ast.Value) interface{} { return nullStringScalar.ParseLiteral(valueAST) },
		})}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	fields := ofFields(t, graphql.ObjectOf[nsHolder](reg, graphql.ObjectOfConfig{}))
	for name, want := range map[string]string{"nick": "NullString", "nickPtr": "NullString", "wrapped": "WrappedString", "deep": "NullString"} {
		if got := fields[name].Type.String(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	// The value of a null type whose value is itself configured reaches its
	// scalar as declared, a pointer here.
	deep := &sql.NullString{String: "d", Valid: true}
	if got, err := fields["deep"].Resolve(graphql.ResolveParams{Source: nsHolder{Deep: sql.Null[*sql.NullString]{V: deep, Valid: true}}}); err != nil || got != deep {
		t.Errorf("deep: got %#v, %v", got, err)
	}

	var got nsArgs
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{
				Type: graphql.ObjectOf[nsHolder](reg, graphql.ObjectOfConfig{}),
				Args: graphql.ArgsOf[nsArgs](reg),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					var err error
					got, err = graphql.ArgsAs[nsArgs](p)
					return &nsHolder{Nick: got.Nick, NickPtr: &got.Nick, Wrapped: got.Wrapped}, err
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		query string
		vars  map[string]interface{}
	}{
		{"literal, parsed as a string", `{ x(nick: "a", wrapped: "w") { nick nickPtr wrapped } }`, nil},
		{"variable, parsed as the null type", `query($n: NullString, $w: WrappedString) { x(nick: $n, wrapped: $w) { nick nickPtr wrapped } }`,
			map[string]interface{}{"n": "a", "w": "w"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got = nsArgs{}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tt.query, VariableValues: tt.vars})
			if out, _ := json.Marshal(result); string(out) != `{"data":{"x":{"nick":"value:a","nickPtr":"pointer:a","wrapped":"w"}}}` {
				t.Errorf("got %s", out)
			}
			if got.Nick != (sql.NullString{String: "a", Valid: true}) || got.Wrapped.String != "w" || !got.Wrapped.Valid {
				t.Errorf("decoded %+v", got)
			}
		})
	}

	// Without a ready scalar, a null type is still refused.
	if err := graphql.ConfigureType[sql.NullInt64](reg, graphql.ScalarOfConfig{Name: "NullInt"}); err == nil ||
		!strings.Contains(err.Error(), "configure the type of its value instead, or give a ready Scalar") {
		t.Errorf("derived: %v", err)
	}
}

func TestReadyTypeRefusals(t *testing.T) {
	ready := graphql.NewObject(graphql.ObjectConfig{Name: "Author", Fields: graphql.Fields{"name": &graphql.Field{Type: graphql.String}}})
	broken := graphql.NewObject(graphql.ObjectConfig{Name: "1bad"})
	readyInput := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{"term": {Type: graphql.String}}})
	tests := []struct {
		name string
		err  func(*graphql.TypeRegistry) error
		want string
	}{
		{"object with a name", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: ready, Name: "Other"})
		}, "a ready Object has its own name"},
		{"invalid object", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: broken})
		}, "Names must match"},
		{"input with fields", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdFilter](reg, graphql.InputOfConfig{Input: readyInput, Omit: []string{"term"}})
		}, "a ready InputObject has its own name"},
		{"invalid input", func(reg *graphql.TypeRegistry) error {
			return graphql.ConfigureType[rdFilter](reg, graphql.InputOfConfig{Input: graphql.NewInputObject(graphql.InputObjectConfig{})})
		}, "Type must be named"},
		{"name taken", func(reg *graphql.TypeRegistry) error {
			graphql.ObjectOf[ofNode](reg, graphql.ObjectOfConfig{Name: "Author"})
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: ready})
		}, "both derive a type named Author"},
		{"already derived", func(reg *graphql.TypeRegistry) error {
			graphql.ObjectOf[rdBook](reg, graphql.ObjectOfConfig{})
			return graphql.ConfigureType[rdAuthor](reg, graphql.ObjectOfConfig{Object: ready})
		}, "is already derived as rdAuthor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.err(graphql.NewTypeRegistry())
			if tt.want == "" {
				if err != nil {
					t.Errorf("got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
}

func ofFields(t *testing.T, object *graphql.Object) map[string]*graphql.FieldDefinition {
	t.Helper()
	if err := object.Error(); err != nil {
		t.Fatal(err)
	}
	return object.Fields()
}

func inputFields(t *testing.T, input *graphql.InputObject) graphql.InputObjectFieldMap {
	t.Helper()
	fields := input.Fields()
	if err := input.Error(); err != nil {
		t.Fatal(err)
	}
	return fields
}

type ofNode struct {
	ID int
}

type rdAuthor struct{ Name string }

type rdBook struct {
	Title  string
	Author rdAuthor
	Editor *rdAuthor
	Others []rdAuthor
}

type rdFilter struct{ Term string }

type scBlob []byte

type scBlobHolder struct{ B scBlob }

type scRecursive []scRecursive

type scBytes []byte

type scLeafHolder struct {
	R scRecursive
	B scBytes
}

// scPtrNull is a database null type whose value is a pointer.
type scPtrNull struct {
	V     *scStatus
	Valid bool
}

func (n scPtrNull) Value() (driver.Value, error) {
	if !n.Valid || n.V == nil {
		return nil, nil
	}
	return string(*n.V), nil
}

func (n *scPtrNull) Scan(interface{}) error { return nil }

type scFlags struct{ Valid bool }

// scPromotedValid is a database null type whose Valid is promoted.
type scPromotedValid struct {
	Code scStatus
	scFlags
}

func (n scPromotedValid) Value() (driver.Value, error) { return string(n.Code), nil }

func (n *scPromotedValid) Scan(interface{}) error { return nil }

// scPtrFlags is a database null type whose Valid is promoted through a
// pointer.
type scPtrFlags struct {
	Code scStatus
	*scFlags
}

func (n scPtrFlags) Value() (driver.Value, error) { return string(n.Code), nil }

func (n *scPtrFlags) Scan(interface{}) error { return nil }

// scHiddenNull looks like a database null type, but its value is private.
type scHiddenNull struct {
	v     scStatus
	Valid bool
}

func (n scHiddenNull) Value() (driver.Value, error) { return string(n.v), nil }

func (n *scHiddenNull) Scan(interface{}) error { return nil }

// scHiddenWrap wraps a database null type of an unexported type.
type scHiddenWrap struct{ scValidFirst }

// scValidFirst is a database null type that declares Valid first.
type scValidFirst struct {
	Valid bool
	V     scStatus
}

func (n scValidFirst) Value() (driver.Value, error) { return string(n.V), nil }

func (n *scValidFirst) Scan(interface{}) error { return nil }

// scWrappedStatus wraps a database null type of a configured enum.
type scWrappedStatus struct{ sql.Null[scStatus] }

// scTriple has Value and Scan but no Valid: it is an object type.
type scTriple struct{ A, B, C string }

func (scTriple) Value() (driver.Value, error) { return nil, nil }

func (*scTriple) Scan(interface{}) error { return nil }

// scOptNull is a database null type whose value is an Optional.
type scOptNull struct {
	V     graphql.Optional[scStatus]
	Valid bool
}

func (n scOptNull) Value() (driver.Value, error) {
	v, _ := n.V.Get()
	return string(v), nil
}

func (n *scOptNull) Scan(interface{}) error { return nil }

// scOptString is a database null type of an Optional of a built-in type,
// whose Value redacts it.
type scOptString struct {
	V     graphql.Optional[string]
	Valid bool
}

func (n scOptString) Value() (driver.Value, error) { return "redacted", nil }

func (n *scOptString) Scan(interface{}) error { return nil }

type scAddr struct{ City string }

// scAddrNull is a database null type of a struct, whose Value encodes it.
type scAddrNull struct {
	V     scAddr
	Valid bool
}

func (n scAddrNull) Value() (driver.Value, error) { return `{"city":"x"}`, nil }

func (n *scAddrNull) Scan(interface{}) error { return nil }

// scListNull is a database null type of a list, whose Value encodes it.
type scListNull struct {
	V     []string
	Valid bool
}

func (n scListNull) Value() (driver.Value, error) { return `["a","b"]`, nil }

func (n *scListNull) Scan(interface{}) error { return nil }

type scNullStatuses struct {
	List     scListNull
	OptStr   scOptString
	Addr     scAddrNull
	Opt      scOptNull
	Nested   sql.Null[sql.Null[scStatus]]
	Ptr      scPtrNull
	Promoted scPromotedValid
	NoFlags  scPtrFlags
	Flags    scPtrFlags
	First    scValidFirst
	Wrapped  scWrappedStatus
	Triple   scTriple
}

func TestConfigureType_LeafEdges(t *testing.T) {
	// A type already mapped through a list is refused as a scalar, with the
	// types that read it.
	reg := graphql.NewTypeRegistry()
	holder := graphql.ObjectOf[scBlobHolder](reg, graphql.ObjectOfConfig{})
	if err := graphql.ConfigureType[scBlob](reg, graphql.ScalarOfConfig{Scalar: scDate}); err == nil || !strings.Contains(err.Error(), "is already the type of fields of") {
		t.Errorf("late: %v", err)
	}
	if holder.Fields(); holder.Error() == nil {
		t.Error("the type reading it must be invalid")
	}

	// A refused scalar invalidates an input already derived from the type.
	reg = graphql.NewTypeRegistry()
	point := graphql.InputOf[scPoint](reg, graphql.InputOfConfig{})
	if err := graphql.ConfigureType[scPoint](reg, graphql.ScalarOfConfig{}); err == nil {
		t.Fatal("must be refused")
	}
	if point.Fields(); point.Error() == nil {
		t.Error("the derived input must be invalid")
	}

	// A recursive list configured as a scalar ends the mapping, and a slice
	// configured as a scalar stays nullable.
	reg = graphql.NewTypeRegistry()
	graphql.ConfigureType[scRecursive](reg, graphql.ScalarOfConfig{Scalar: scDate})
	graphql.ConfigureType[scBytes](reg, graphql.ScalarOfConfig{Scalar: graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Bytes",
		Serialize:    func(v interface{}) interface{} { return string(v.(scBytes)) },
		ParseValue:   func(v interface{}) interface{} { return scBytes(fmt.Sprint(v)) },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})})
	leaves := ofFields(t, graphql.ObjectOf[scLeafHolder](reg, graphql.ObjectOfConfig{}))
	if leaves["r"].Type.String() != "Date" || leaves["b"].Type.String() != "Bytes" {
		t.Errorf("leaves %v %v", leaves["r"].Type, leaves["b"].Type)
	}
	if in := inputFields(t, graphql.InputOf[scLeafHolder](reg, graphql.InputOfConfig{})); in["b"].Type.String() != "Bytes" {
		t.Errorf("input %v", in["b"].Type)
	}

	// Database null types around a configured enum are read directly, also
	// through a pointer value and a promoted Valid.
	reg = scRegistry(t)
	statuses := ofFields(t, graphql.ObjectOf[scNullStatuses](reg, graphql.ObjectOfConfig{}))
	active := scActive
	source := scNullStatuses{
		OptStr:   scOptString{V: graphql.OptionalOf("secret"), Valid: true},
		Addr:     scAddrNull{V: scAddr{City: "Lisbon"}, Valid: true},
		Opt:      scOptNull{V: graphql.OptionalOf(scInactive), Valid: true},
		Nested:   sql.Null[sql.Null[scStatus]]{V: sql.Null[scStatus]{V: scActive, Valid: true}, Valid: true},
		Ptr:      scPtrNull{V: &active, Valid: true},
		Promoted: scPromotedValid{Code: scInactive, scFlags: scFlags{Valid: true}},
		NoFlags:  scPtrFlags{Code: scActive},
		Flags:    scPtrFlags{Code: scActive, scFlags: &scFlags{Valid: true}},
		First:    scValidFirst{Valid: true, V: scActive},
		Wrapped:  scWrappedStatus{sql.Null[scStatus]{V: scInactive, Valid: true}},
	}
	if got := statuses["triple"].Type.String(); got != "scTriple!" {
		t.Errorf("triple is %s", got)
	}
	if got, err := statuses["list"].Resolve(graphql.ResolveParams{Source: scNullStatuses{List: scListNull{V: []string{"a", "b"}, Valid: true}}}); err != nil ||
		!reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("list: got %#v, %v", got, err)
	}
	for name, want := range map[string]interface{}{"optStr": "redacted", "addr": scAddr{City: "Lisbon"}, "opt": scInactive, "nested": scActive, "ptr": scActive, "promoted": scInactive, "noFlags": nil, "flags": scActive, "first": scActive, "wrapped": scInactive} {
		if got, err := statuses[name].Resolve(graphql.ResolveParams{Source: source}); err != nil || got != want {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
	// A private value stays private: the type is an object.
	if hidden := ofFields(t, graphql.ObjectOf[struct{ H scHiddenNull }](reg, graphql.ObjectOfConfig{Name: "Hidden"})); hidden["h"].Type.String() != "scHiddenNull!" {
		t.Errorf("private value: %v", hidden["h"].Type)
	}
	// An exported value behind an unexported embedded type cannot be read.
	if err := graphql.ObjectOf[struct{ H scHiddenWrap }](reg, graphql.ObjectOfConfig{Name: "HiddenWrap"}).Error(); err == nil ||
		!strings.Contains(err.Error(), "cannot be read for Status, configured for its value") {
		t.Errorf("unreadable: %v", err)
	}

	// Reserved names, and enums of pointers, are refused.
	for _, err := range []error{
		graphql.ConfigureType[scMoney](graphql.NewTypeRegistry(), graphql.ScalarOfConfig{Name: "__Money"}),
		graphql.ConfigureType[scStatus](graphql.NewTypeRegistry(), graphql.EnumOfConfig[scStatus]{Name: "__Status", Values: map[string]scStatus{"A": scActive}}),
	} {
		if err == nil || !strings.Contains(err.Error(), `must not begin with "__"`) {
			t.Errorf("reserved: %v", err)
		}
	}
	if err := graphql.ConfigureType[*scStatus](graphql.NewTypeRegistry(), graphql.EnumOfConfig[*scStatus]{Values: map[string]*scStatus{"A": &active}}); err == nil ||
		!strings.Contains(err.Error(), "use EnumOfConfig[integration_test.scStatus]") {
		t.Errorf("pointer enum: %v", err)
	}
	_ = scHiddenNull{}.v
}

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
