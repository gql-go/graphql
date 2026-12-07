package graphql_test

import (
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// textCode parses itself from text.
type textCode struct{ prefix, number string }

func (c *textCode) UnmarshalText(text []byte) error {
	prefix, number, ok := strings.Cut(string(text), "-")
	if !ok {
		return errors.New("want PREFIX-NUMBER")
	}
	*c = textCode{prefix, number}
	return nil
}

// bothMethods has Scan and UnmarshalText; Scan is used.
type bothMethods struct{ via string }

func (b *bothMethods) Scan(value interface{}) error {
	*b = bothMethods{"scan"}
	return nil
}

func (b *bothMethods) UnmarshalText([]byte) error {
	*b = bothMethods{"text"}
	return nil
}

// panickyScanner panics in Scan.
type panickyScanner struct{}

func (*panickyScanner) Scan(interface{}) error { panic("scanner panicked") }

var errScanSentinel = errors.New("sentinel")

// errorPanicScanner panics with an error value.
type errorPanicScanner struct{}

func (*errorPanicScanner) Scan(interface{}) error { panic(errScanSentinel) }

// csvList is a slice type that scans itself from comma separated bytes, as
// database array types do.
type csvList []string

func (l *csvList) Scan(value interface{}) error {
	b, ok := value.([]byte)
	if !ok {
		return errors.New("want bytes")
	}
	*l = strings.Split(string(b), ",")
	return nil
}

func TestArgsAs_Methods(t *testing.T) {
	type args struct {
		Name     sql.NullString                   `graphql:"name"`
		Count    sql.NullInt64                    `graphql:"count"`
		Ratio    sql.NullFloat64                  `graphql:"ratio"`
		Flag     sql.NullBool                     `graphql:"flag"`
		Deleted  sql.NullTime                     `graphql:"deleted"`
		Missing  sql.NullString                   `graphql:"missing"`
		Null     sql.NullString                   `graphql:"null"`
		Pointer  *sql.NullString                  `graphql:"pointer"`
		Optional graphql.Optional[sql.NullString] `graphql:"optional"`
		Codes    []textCode                       `graphql:"codes"`
		When     time.Time                        `graphql:"when"`
		Both     bothMethods                      `graphql:"both"`
		Plain    string                           `graphql:"plain"`
	}
	deleted := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"name":     "Dune",
		"count":    3,
		"ratio":    1.5,
		"flag":     true,
		"deleted":  deleted,
		"null":     nil,
		"pointer":  "pointed",
		"optional": "optional",
		"codes":    []interface{}{"AB-1", "CD-2"},
		"when":     "2026-12-04T08:00:00Z",
		"both":     "x",
		"plain":    "plain",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := args{
		Name:     sql.NullString{String: "Dune", Valid: true},
		Count:    sql.NullInt64{Int64: 3, Valid: true},
		Ratio:    sql.NullFloat64{Float64: 1.5, Valid: true},
		Flag:     sql.NullBool{Bool: true, Valid: true},
		Deleted:  sql.NullTime{Time: deleted, Valid: true},
		Pointer:  &sql.NullString{String: "pointed", Valid: true},
		Optional: graphql.OptionalOf(sql.NullString{String: "optional", Valid: true}),
		Codes:    []textCode{{"AB", "1"}, {"CD", "2"}},
		When:     time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC),
		Both:     bothMethods{"scan"},
		Plain:    "plain",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestArgsAs_MethodErrors(t *testing.T) {
	type args struct {
		Count   sql.NullInt64  `graphql:"count"`
		Code    textCode       `graphql:"code"`
		Panicky panickyScanner `graphql:"panicky"`
		Nested  struct {
			Codes []textCode `graphql:"codes"`
		} `graphql:"nested"`
	}
	one := func(key string, value interface{}) map[string]interface{} {
		return map[string]interface{}{key: value}
	}
	tests := []struct {
		name string
		args map[string]interface{}
		want string
	}{
		{"Scan error", one("count", "many"),
			`graphql: cannot decode argument "count": string into sql.NullInt64: converting driver.Value type string ("many") to a int64: invalid syntax`},
		{"UnmarshalText error", one("code", "AB1"),
			`graphql: cannot decode argument "code": string into graphql_test.textCode: want PREFIX-NUMBER`},
		{"UnmarshalText takes strings only", one("code", 1),
			`graphql: cannot decode argument "code": int 1 does not fit graphql_test.textCode`},
		{"Scan panic", one("panicky", "x"),
			`graphql: cannot decode argument "panicky": string into graphql_test.panickyScanner: scanner panicked`},
		{"path", one("nested", one("codes", []interface{}{"AB-1", "bad"})),
			`graphql: cannot decode argument "nested.codes[1]": string into graphql_test.textCode: want PREFIX-NUMBER`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := graphql.ArgsAs[args](decodeParams(tt.args))
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v\nwant %s", err, tt.want)
			}
			if !reflect.DeepEqual(got, args{}) {
				t.Errorf("got %+v with an error, want the zero value", got)
			}
		})
	}
}

// A typed field accepts a type with Scan or UnmarshalText for a scalar
// argument when the schema is built, and decodes it at run time.
func TestTypedField_Methods(t *testing.T) {
	type args struct {
		Name sql.NullString `graphql:"name"`
		Code *textCode      `graphql:"code"`
	}
	var seen args
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": graphql.TypedField(graphql.TypedFieldConfig[any, args, bool]{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{
						"name": &graphql.ArgumentConfig{Type: graphql.String},
						"code": &graphql.ArgumentConfig{Type: graphql.ID},
					},
					Resolve: func(p graphql.TypedParams[any, args]) (bool, error) {
						seen = p.Args
						return true, nil
					},
				}),
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f(name: "Dune", code: "AB-1") }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if seen.Name != (sql.NullString{String: "Dune", Valid: true}) || seen.Code == nil || *seen.Code != (textCode{"AB", "1"}) {
		t.Errorf("got %+v", seen)
	}

	// A type with UnmarshalText only takes strings: it is rejected for Int,
	// Boolean and an enum with int values, and accepted for ID, a custom
	// scalar and an enum with string values.
	level := graphql.NewEnum(graphql.EnumConfig{Name: "Level", Values: graphql.EnumValueConfigMap{"HIGH": &graphql.EnumValueConfig{Value: 2}}})
	kind := graphql.NewEnum(graphql.EnumConfig{Name: "Kind", Values: graphql.EnumValueConfigMap{"A": &graphql.EnumValueConfig{}}})
	raw := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Raw",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	for _, tc := range []struct {
		typ graphql.Input
		ok  bool
	}{
		{graphql.Int, false}, {graphql.Boolean, false}, {level, false}, {graphql.NewList(graphql.String), false},
		{graphql.ID, true}, {raw, true}, {kind, true}, {graphql.NewNonNull(graphql.String), true},
	} {
		_, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{
				Name: "Query",
				Fields: graphql.Fields{
					"f": graphql.TypedField(graphql.TypedFieldConfig[any, struct {
						Code textCode `graphql:"code"`
					}, bool]{
						Type: graphql.Boolean,
						Args: graphql.FieldConfigArgument{"code": &graphql.ArgumentConfig{Type: tc.typ}},
					}),
				},
			}),
		})
		if (err == nil) != tc.ok {
			t.Errorf("textCode for %v: got %v, want accepted %v", tc.typ, err, tc.ok)
		}
	}

	// For an input object, the struct is still checked field by field.
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Input",
		Fields: graphql.InputObjectConfigFieldMap{"title": &graphql.InputObjectFieldConfig{Type: graphql.String}},
	})
	_, err = graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": graphql.TypedField(graphql.TypedFieldConfig[any, struct {
					Input sql.NullString `graphql:"input"`
				}, bool]{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{"input": &graphql.ArgumentConfig{Type: input}},
				}),
			},
		}),
	})
	if err == nil || !strings.Contains(err.Error(), "has no field") {
		t.Errorf("a Scanner for an input object: got %v", err)
	}
}

func TestArgsAs_MethodsWholeValue(t *testing.T) {
	type args struct {
		List   csvList           `graphql:"list"`
		Plain  csvList           `graphql:"plain"`
		Broken errorPanicScanner `graphql:"broken"`
	}
	// Bytes do not decode item by item into strings, so Scan takes them
	// whole; a list of strings still decodes item by item.
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"list":  []byte("a,b"),
		"plain": []interface{}{"c", "d"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.List, csvList{"a", "b"}) || !reflect.DeepEqual(got.Plain, csvList{"c", "d"}) {
		t.Errorf("got %+v", got)
	}

	// An error a method panics with keeps its identity.
	_, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"broken": "x"}))
	if !errors.Is(err, errScanSentinel) {
		t.Errorf("got %v, want an error that wraps the one Scan panicked with", err)
	}

	// A slice that fails item by item and whose Scan fails reports Scan.
	_, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"list": []interface{}{1}}))
	if err == nil || !strings.Contains(err.Error(), `cannot decode argument "list": []interface {} into graphql_test.csvList: want bytes`) {
		t.Errorf("got %v", err)
	}
}

// mapScanner is a struct whose Scan takes a map whole.
type mapScanner struct {
	N    int `graphql:"n"`
	Seen interface{}
}

func (m *mapScanner) Scan(value interface{}) error {
	if m.N != 0 {
		return errors.New("Scan saw a partial result")
	}
	*m = mapScanner{Seen: value}
	return nil
}

// codeList scans itself whole, and its items parse themselves from text.
type codeList []textCode

func (l *codeList) Scan(value interface{}) error {
	*l = codeList{{"scanned", "whole"}}
	return nil
}

func TestArgsAs_MethodsWholeStructAndItems(t *testing.T) {
	type args struct {
		Struct mapScanner `graphql:"struct"`
		Codes  codeList   `graphql:"codes"`
	}
	// A map whose fields do not fit goes to Scan whole, on a fresh value.
	value := map[string]interface{}{"n": "one", "extra": 2}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"struct": value}))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Struct, mapScanner{Seen: value}) {
		t.Errorf("struct: got %+v", got.Struct)
	}
	value = map[string]interface{}{"n": 1, "seen": "x"}
	got, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"struct": value}))
	if err != nil || got.Struct.N != 1 {
		t.Errorf("a map that fits field by field: got %+v, %v", got.Struct, err)
	}

	// An item that its own UnmarshalText rejects is an error, even though the
	// slice could Scan the value whole.
	_, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"codes": []interface{}{"AB-1", "bad"}}))
	want := `graphql: cannot decode argument "codes[1]": string into graphql_test.textCode: want PREFIX-NUMBER`
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
	// Items of another shape go to Scan.
	got, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"codes": []interface{}{1}}))
	if err != nil || !reflect.DeepEqual(got.Codes, codeList{{"scanned", "whole"}}) {
		t.Errorf("items of another shape: got %+v, %v", got.Codes, err)
	}
}

// delegatingItem decodes itself with ArgsAs, whose shape error it returns.
type delegatingItem struct{ N int }

func (d *delegatingItem) Scan(value interface{}) error {
	decoded, err := graphql.ArgsAs[struct {
		N int `graphql:"n"`
	}](graphql.ResolveParams{Args: map[string]interface{}{"n": value}})
	d.N = decoded.N
	return err
}

// delegatingList scans itself whole.
type delegatingList []delegatingItem

func (l *delegatingList) Scan(interface{}) error {
	*l = delegatingList{{N: 99}}
	return nil
}

// An item method that returns a shape error from its own decoding rejects
// the value; the list's Scan does not take it over.
func TestArgsAs_MethodsKeepWrappedShapeErrors(t *testing.T) {
	type args struct {
		List delegatingList `graphql:"list"`
	}
	_, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"list": []interface{}{"one"}}))
	if err == nil || !strings.Contains(err.Error(), `cannot decode argument "list[0]": string into graphql_test.delegatingItem`) {
		t.Errorf("got %v, want the item's rejection", err)
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"list": []interface{}{1}}))
	if err != nil || !reflect.DeepEqual(got.List, delegatingList{{N: 1}}) {
		t.Errorf("got %+v, %v", got.List, err)
	}
}
