package graphql_test

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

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
		!strings.Contains(err.Error(), "use EnumOfConfig[graphql_test.scStatus]") {
		t.Errorf("pointer enum: %v", err)
	}
	_ = scHiddenNull{}.v
}
