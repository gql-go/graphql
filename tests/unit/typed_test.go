package unit_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

type decodeFormat string

type decodeItem struct {
	SKU      string `graphql:"sku"`
	Quantity int    `json:"quantity,omitempty"`
}

func decodeParams(args map[string]interface{}) graphql.ResolveParams {
	return graphql.ResolveParams{Args: args}
}

func TestArgsAs_FieldNames(t *testing.T) {
	type args struct {
		Tagged     string `graphql:"first" json:"ignored"`
		JSON       string `json:"second,omitempty"`
		OnlyOption string `json:",omitempty"`
		ByName     string
		Skipped    string `graphql:"-"`
		JSONSkip   string `json:"-"`
		unexported string
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"first":      "a",
		"second":     "b",
		"onlyOption": "c",
		"byName":     "d",
		"Skipped":    "e",
		"JSONSkip":   "f",
		"unexported": "g",
		"ignored":    "h",
		"extra":      1,
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := args{Tagged: "a", JSON: "b", OnlyOption: "c", ByName: "d"}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got.unexported != "" {
		t.Errorf("unexported field was set to %q", got.unexported)
	}
}

func TestArgsAs_ExactNameBeforeFold(t *testing.T) {
	type args struct{ Name string }
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"Name": "exact"}))
	if err != nil || got.Name != "exact" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestArgsAs_Scalars(t *testing.T) {
	type args struct {
		Int     int64        `graphql:"int"`
		Small   int8         `graphql:"small"`
		Uint    uint16       `graphql:"uint"`
		FromU   int          `graphql:"fromU"`
		UFromU  uint8        `graphql:"uFromU"`
		Float   float64      `graphql:"float"`
		Float32 float32      `graphql:"float32"`
		FromInt float64      `graphql:"fromInt"`
		FromUF  float64      `graphql:"fromUF"`
		Format  decodeFormat `graphql:"format"`
		Plain   string       `graphql:"plain"`
		Bool    bool         `graphql:"bool"`
		Flag    bool         `graphql:"flag"`
		Any     interface{}  `graphql:"any"`
		When    time.Time    `graphql:"when"`
	}
	type flag bool
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"int":     7,
		"small":   -8,
		"uint":    9,
		"fromU":   uint(10),
		"uFromU":  uint64(11),
		"float":   1.5,
		"float32": 2.5,
		"fromInt": 3,
		"fromUF":  uint(4),
		"format":  "PDF",
		"plain":   decodeFormat("EPUB"),
		"bool":    true,
		"flag":    flag(true),
		"any":     []interface{}{1},
		"when":    when,
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := args{
		Int: 7, Small: -8, Uint: 9, FromU: 10, UFromU: 11, Float: 1.5, Float32: 2.5, FromInt: 3, FromUF: 4,
		Format: "PDF", Plain: "EPUB", Bool: true, Flag: true, Any: []interface{}{1}, When: when,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestArgsAs_Nested(t *testing.T) {
	type input struct {
		Title string                 `graphql:"title"`
		Items []decodeItem           `graphql:"items"`
		First *decodeItem            `graphql:"first"`
		Tags  []string               `graphql:"tags"`
		Refs  []*int                 `graphql:"refs"`
		Raw   map[string]interface{} `graphql:"raw"`
	}
	type args struct {
		Input input `graphql:"input"`
	}
	raw := map[string]interface{}{"k": "v"}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"input": map[string]interface{}{
			"title": "T",
			"items": []interface{}{
				map[string]interface{}{"sku": "a", "quantity": 1},
				map[string]interface{}{"sku": "b"},
			},
			"first": map[string]interface{}{"sku": "c", "quantity": 3},
			"tags":  []interface{}{"x", "y"},
			"refs":  []interface{}{1, nil},
			"raw":   raw,
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	one := 1
	want := args{Input: input{
		Title: "T",
		Items: []decodeItem{{SKU: "a", Quantity: 1}, {SKU: "b"}},
		First: &decodeItem{SKU: "c", Quantity: 3},
		Tags:  []string{"x", "y"},
		Refs:  []*int{&one, nil},
		Raw:   raw,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestArgsAs_NullAndOmitted(t *testing.T) {
	type args struct {
		Null    *string  `graphql:"null"`
		Omitted *string  `graphql:"omitted"`
		List    []string `graphql:"list"`
		Zero    int      `graphql:"zero"`
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"null": nil, "list": nil, "zero": nil,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Null != nil || got.Omitted != nil || got.List != nil || got.Zero != 0 {
		t.Errorf("got %+v, want zero values", got)
	}
	if _, err := graphql.ArgsAs[args](graphql.ResolveParams{}); err != nil {
		t.Errorf("nil Args: %v", err)
	}
}

type DecodeBase struct {
	ID string `graphql:"id"`
}

type decodeLimits struct {
	Max int `graphql:"max"`
}

func TestArgsAs_Embedded(t *testing.T) {
	type args struct {
		DecodeBase
		*decodeLimits
		Page *DecodeBase `graphql:"page"`
		decodeItem
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"id": "1", "sku": "s", "quantity": 2, "max": 5, "page": map[string]interface{}{"id": "p"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "1" || got.SKU != "s" || got.Quantity != 2 || got.Page == nil || got.Page.ID != "p" {
		t.Errorf("got %+v", got)
	}
	if got.decodeLimits != nil {
		t.Errorf("pointer to an unexported embedded struct was allocated: %+v", got.decodeLimits)
	}
}

type DecodeLimits struct {
	Max int `graphql:"max"`
}

type DecodePage struct {
	After graphql.Optional[int] `graphql:"after"`
}

func TestArgsAs_EmbeddedPointer(t *testing.T) {
	type args struct {
		*DecodeLimits
	}
	got, err := graphql.ArgsAs[args](decodeParams(nil))
	if err != nil || got.DecodeLimits != nil {
		t.Errorf("absent: got %+v, %v; want a nil embedded pointer", got, err)
	}
	got, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"max": 5}))
	if err != nil || got.DecodeLimits == nil || got.Max != 5 {
		t.Errorf("present: got %+v, %v", got, err)
	}

	type optionalArgs struct {
		*DecodePage
	}
	withOptional, err := graphql.ArgsAs[optionalArgs](decodeParams(map[string]interface{}{"after": nil}))
	if err != nil || withOptional.DecodePage == nil || withOptional.After.State() != graphql.ArgumentNull {
		t.Errorf("optional: got %+v, %v", withOptional, err)
	}
}

type decodeNode struct {
	*decodeNode
	Name string `graphql:"name"`
}

type DecodeTree struct {
	*DecodeTree
	Name string `graphql:"name"`
}

func TestArgsAs_RecursiveEmbedding(t *testing.T) {
	type args struct {
		decodeNode
		Tree DecodeTree `graphql:"tree"`
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"name": "n", "tree": map[string]interface{}{"name": "t"},
	}))
	if err != nil || got.Name != "n" || got.Tree.Name != "t" {
		t.Errorf("got %+v, %v", got, err)
	}
	if got.decodeNode.decodeNode != nil || got.Tree.DecodeTree != nil {
		t.Errorf("an embedded pointer without arguments was allocated: %+v", got)
	}
}

// A field hides the fields for the same argument in the structs it embeds,
// as Go hides them.
func TestArgsAs_EmbeddedHidden(t *testing.T) {
	type args struct {
		DecodeBase
		ID   string `graphql:"id"`
		Name string
	}
	type base struct{ Name string }
	type outer struct {
		base
		Name string
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"id": "outer", "Name": "n"}))
	if err != nil || got.ID != "outer" || got.DecodeBase.ID != "" || got.Name != "n" {
		t.Errorf("got %+v, %v", got, err)
	}
	other, err := graphql.ArgsAs[outer](decodeParams(map[string]interface{}{"name": "x"}))
	if err != nil || other.Name != "x" || other.base.Name != "" {
		t.Errorf("got %+v, %v", other, err)
	}

	// Two embedded structs with one Go name at the same depth hide each
	// other, as for ObjectOf and ArgsOf, which declare no such argument.
	type otherBase struct {
		ID string `graphql:"id"`
	}
	type ambiguous struct {
		DecodeBase
		otherBase
		Note string
	}
	both, err := graphql.ArgsAs[ambiguous](decodeParams(map[string]interface{}{"id": "x", "Note": "n"}))
	if err != nil || both.DecodeBase.ID != "" || both.otherBase.ID != "" || both.Note != "n" {
		t.Errorf("got %+v, %v", both, err)
	}
	if args := graphql.ArgsOf[ambiguous](graphql.NewTypeRegistry()); len(args) != 1 || args["note"] == nil {
		t.Errorf("ArgsOf: %v", args)
	}
}

func TestArgsAs_InvalidTargets(t *testing.T) {
	type dupTags struct {
		A string `graphql:"x"`
		B string `json:"x"`
	}
	type dupFold struct {
		Name string
		NAME string
	}
	type dupMixed struct {
		Name  string
		Other string `graphql:"name"`
	}
	type nested struct {
		Input dupTags `graphql:"input"`
	}
	tests := []struct {
		name string
		err  func() error
		want string
	}{
		{"not a struct", func() error { _, err := graphql.ArgsAs[int](decodeParams(nil)); return err },
			"graphql: ArgsAs needs a struct type, got int"},
		{"pointer", func() error { _, err := graphql.ArgsAs[*decodeItem](decodeParams(nil)); return err },
			"graphql: ArgsAs needs a struct type, got *unit_test.decodeItem"},
		{"duplicate tags", func() error { _, err := graphql.ArgsAs[dupTags](decodeParams(nil)); return err },
			`has more than one field for argument "x"`},
		{"duplicate names", func() error { _, err := graphql.ArgsAs[dupFold](decodeParams(nil)); return err },
			`has more than one field for argument "Name"`},
		{"duplicate name and tag", func() error { _, err := graphql.ArgsAs[dupMixed](decodeParams(nil)); return err },
			`has more than one field for argument "Name"`},
		{"nested duplicate", func() error {
			_, err := graphql.ArgsAs[nested](decodeParams(map[string]interface{}{"input": map[string]interface{}{}}))
			return err
		}, `has more than one field for argument "x"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.err()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
}

type decodeLoop *decodeLoop

type decodeLoopO *graphql.Optional[decodeLoopO]

type (
	decodeLoopA *decodeLoopB
	decodeLoopB *decodeLoopA
)

func TestArgsAs_ValuesThatDoNotFit(t *testing.T) {
	type args struct {
		Small  int8         `graphql:"small"`
		Uint   uint         `graphql:"uint"`
		UintS  uint8        `graphql:"uintS"`
		IntU   int8         `graphql:"intU"`
		Huge   int64        `graphql:"huge"`
		Int    int          `graphql:"int"`
		Float  float32      `graphql:"float"`
		Wide   float64      `graphql:"float64"`
		Loop   decodeLoop   `graphql:"loop"`
		LoopA  decodeLoopA  `graphql:"loopA"`
		LoopO  decodeLoopO  `graphql:"loopO"`
		Loops  []decodeLoop `graphql:"loops"`
		Str    string       `graphql:"str"`
		Bool   bool         `graphql:"bool"`
		Item   decodeItem   `graphql:"item"`
		Items  []decodeItem `graphql:"items"`
		Ptr    *int         `graphql:"ptr"`
		Nested struct {
			Items []decodeItem `graphql:"items"`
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
		{"overflow", one("small", 300), `graphql: cannot decode argument "small": int 300 does not fit int8`},
		{"negative", one("uint", -1), `graphql: cannot decode argument "uint": int -1 does not fit uint`},
		{"uint overflow", one("uintS", uint(300)), `graphql: cannot decode argument "uintS": uint 300 does not fit uint8`},
		{"uint to int overflow", one("intU", uint(200)), `graphql: cannot decode argument "intU": uint 200 does not fit int8`},
		{"uint beyond int64", one("huge", uint64(1<<63)), `graphql: cannot decode argument "huge": uint64 9223372036854775808 does not fit int64`},
		{"int to uint overflow", one("uintS", 300), `graphql: cannot decode argument "uintS": int 300 does not fit uint8`},
		{"float to int", one("int", 1.5), `graphql: cannot decode argument "int": float64 1.5 does not fit int`},
		{"float overflow", one("float", 1e300), `graphql: cannot decode argument "float": float64 1e+300 does not fit float32`},
		{"int not exact in float32", one("float", 16777217), `graphql: cannot decode argument "float": int 16777217 does not fit float32`},
		{"int64 not exact in float64", one("float64", int64(1<<63-1)), `graphql: cannot decode argument "float64": int64 9223372036854775807 does not fit float64`},
		{"uint64 not exact in float64", one("float64", uint64(1<<64-1)), `graphql: cannot decode argument "float64": uint64 18446744073709551615 does not fit float64`},
		{"pointer cycle", one("loop", "x"), `graphql: cannot decode argument "loop": string does not fit unit_test.decodeLoop`},
		{"longer pointer cycle", one("loopA", "x"), `graphql: cannot decode argument "loopA": string does not fit unit_test.decodeLoopA`},
		{"cycle through an Optional", one("loopO", "x"), `graphql: cannot decode argument "loopO": string does not fit graphql.Optional[github.com/gql-go/graphql/tests/unit_test.decodeLoopO]`},
		{"cycle in a list item", one("loops", []interface{}{"x"}), `graphql: cannot decode argument "loops[0]": string does not fit unit_test.decodeLoop`},
		{"uint not exact in float32", one("float", uint(16777217)), `graphql: cannot decode argument "float": uint 16777217 does not fit float32`},
		{"string to int", one("int", "1"), `graphql: cannot decode argument "int": string does not fit int`},
		{"int to string", one("str", 1), `graphql: cannot decode argument "str": int 1 does not fit string`},
		{"string to bool", one("bool", "true"), `graphql: cannot decode argument "bool": string does not fit bool`},
		{"scalar to struct", one("item", "x"), `graphql: cannot decode argument "item": string does not fit unit_test.decodeItem`},
		{"scalar to slice", one("items", "x"), `graphql: cannot decode argument "items": string does not fit []unit_test.decodeItem`},
		{"through pointer", one("ptr", "x"), `graphql: cannot decode argument "ptr": string does not fit int`},
		{"path", one("nested", one("items", []interface{}{
			map[string]interface{}{"quantity": 1},
			map[string]interface{}{"quantity": "two"},
		})), `graphql: cannot decode argument "nested.items[1].quantity": string does not fit int`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := graphql.ArgsAs[args](decodeParams(tt.args))
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if !reflect.DeepEqual(got, args{}) {
				t.Errorf("got %+v with an error, want the zero value", got)
			}
		})
	}
}

func TestOptional(t *testing.T) {
	var zero graphql.Optional[string]
	if v, ok := zero.Get(); zero.State() != graphql.ArgumentOmitted || ok || v != "" || zero.Value() != "" {
		t.Errorf("zero value: %v %q %v", zero.State(), v, ok)
	}
	null := graphql.OptionalNull[string]()
	if v, ok := null.Get(); null.State() != graphql.ArgumentNull || ok || v != "" {
		t.Errorf("null: %v %q %v", null.State(), v, ok)
	}
	set := graphql.OptionalOf("x")
	if v, ok := set.Get(); set.State() != graphql.ArgumentSet || !ok || v != "x" || set.Value() != "x" {
		t.Errorf("set: %v %q %v", set.State(), v, ok)
	}
	if set != graphql.OptionalOf("x") {
		t.Error("equal Optionals do not compare equal")
	}
}

func TestArgsAs_OptionalOutsideExecution(t *testing.T) {
	type args struct {
		Set     graphql.Optional[string]       `graphql:"set"`
		Null    graphql.Optional[string]       `graphql:"null"`
		Omitted graphql.Optional[string]       `graphql:"omitted"`
		Pointer *graphql.Optional[int]         `graphql:"pointer"`
		List    []graphql.Optional[int]        `graphql:"list"`
		Item    graphql.Optional[decodeItem]   `graphql:"item"`
		Format  graphql.Optional[decodeFormat] `graphql:"format"`
		Bad     graphql.Optional[int]          `graphql:"bad"`
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"set": "x", "null": nil, "pointer": 1, "list": []interface{}{1, nil},
		"item": map[string]interface{}{"sku": "s"}, "format": "PDF",
	}))
	if err != nil {
		t.Fatal(err)
	}
	pointer := graphql.OptionalOf(1)
	want := args{
		Set:     graphql.OptionalOf("x"),
		Null:    graphql.OptionalNull[string](),
		Pointer: &pointer,
		List:    []graphql.Optional[int]{graphql.OptionalOf(1), graphql.OptionalNull[int]()},
		Item:    graphql.OptionalOf(decodeItem{SKU: "s"}),
		Format:  graphql.OptionalOf(decodeFormat("PDF")),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	_, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"bad": "x"}))
	if err == nil || !strings.Contains(err.Error(), `cannot decode argument "bad": string does not fit int`) {
		t.Errorf("got %v", err)
	}
}

type decodePatch struct {
	Title graphql.Optional[string] `graphql:"title"`
	Pages graphql.Optional[int]    `graphql:"pages"`
	Notes graphql.Optional[string] `graphql:"notes"`
}

type decodePatchArgs struct {
	ID      string                   `graphql:"id"`
	Comment graphql.Optional[string] `graphql:"comment"`
	Limit   graphql.Optional[int]    `graphql:"limit"`
	Patch   decodePatch              `graphql:"patch"`
	Patches []decodePatch            `graphql:"patches"`
}

func decodePatchSchema(t *testing.T, mode graphql.CoercionMode, seen *decodePatchArgs) graphql.Schema {
	t.Helper()
	patch := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Patch",
		Fields: graphql.InputObjectConfigFieldMap{
			"title": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"pages": &graphql.InputObjectFieldConfig{Type: graphql.Int},
			"notes": &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Coercion: graphql.CoercionConfig{Mode: mode},
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"update": &graphql.Field{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{
						"id":      &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.ID)},
						"comment": &graphql.ArgumentConfig{Type: graphql.String},
						"limit":   &graphql.ArgumentConfig{Type: graphql.Int, DefaultValue: 5},
						"patch":   &graphql.ArgumentConfig{Type: patch},
						"patches": &graphql.ArgumentConfig{Type: graphql.NewList(patch)},
					},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						args, err := graphql.ArgsAs[decodePatchArgs](p)
						*seen = args
						return err == nil, err
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestArgsAs_OptionalInExecution(t *testing.T) {
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		var seen decodePatchArgs
		schema := decodePatchSchema(t, mode, &seen)
		result := graphql.Do(graphql.Params{
			Schema: schema,
			RequestString: `query ($notes: String, $patch: Patch) {
				update(
					id: "1"
					comment: null
					patch: {title: null, notes: $notes}
					patches: [{title: "a", pages: 3}, $patch]
				)
			}`,
			VariableValues: map[string]interface{}{
				"patch": map[string]interface{}{"notes": nil},
			},
		})
		if len(result.Errors) > 0 {
			t.Fatalf("mode %v: %v", mode, result.Errors)
		}
		if seen.ID != "1" {
			t.Errorf("mode %v: id = %q", mode, seen.ID)
		}
		if len(seen.Patches) != 2 {
			t.Fatalf("mode %v: patches = %+v, want 2", mode, seen.Patches)
		}
		states := map[string][2]graphql.ArgumentState{
			"comment":          {seen.Comment.State(), graphql.ArgumentNull},
			"limit":            {seen.Limit.State(), graphql.ArgumentOmitted},
			"patch.title":      {seen.Patch.Title.State(), graphql.ArgumentNull},
			"patch.pages":      {seen.Patch.Pages.State(), graphql.ArgumentOmitted},
			"patch.notes":      {seen.Patch.Notes.State(), graphql.ArgumentOmitted},
			"patches[0].title": {seen.Patches[0].Title.State(), graphql.ArgumentSet},
			"patches[0].pages": {seen.Patches[0].Pages.State(), graphql.ArgumentSet},
			"patches[0].notes": {seen.Patches[0].Notes.State(), graphql.ArgumentOmitted},
			"patches[1].title": {seen.Patches[1].Title.State(), graphql.ArgumentOmitted},
			"patches[1].notes": {seen.Patches[1].Notes.State(), graphql.ArgumentNull},
		}
		for path, state := range states {
			if state[0] != state[1] {
				t.Errorf("mode %v: %s is %v, want %v", mode, path, state[0], state[1])
			}
		}
		if v, ok := seen.Patches[0].Title.Get(); !ok || v != "a" {
			t.Errorf("mode %v: patches[0].title = %q, %v", mode, v, ok)
		}
		if got := seen.Limit.Value(); got != 5 {
			t.Errorf("mode %v: limit.Value() = %d, want the default 5", mode, got)
		}
		if _, ok := seen.Limit.Get(); ok {
			t.Errorf("mode %v: limit.Get() reports a value for an omitted argument", mode)
		}
		if got := seen.Patches[0].Pages.Value(); got != 3 {
			t.Errorf("mode %v: patches[0].pages = %d", mode, got)
		}
	}
}

func TestArgsAs_Concurrent(t *testing.T) {
	type args struct {
		Items []decodeItem `graphql:"items"`
	}
	params := decodeParams(map[string]interface{}{
		"items": []interface{}{map[string]interface{}{"sku": "a"}},
	})
	done := make(chan error)
	for i := 0; i < 8; i++ {
		go func() {
			got, err := graphql.ArgsAs[args](params)
			if err == nil && (len(got.Items) != 1 || got.Items[0].SKU != "a") {
				t.Errorf("got %+v", got)
			}
			done <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

type sourceBook struct{ Title string }

func TestSourceAs(t *testing.T) {
	book := &sourceBook{Title: "T"}

	if got, err := graphql.SourceAs[*sourceBook](graphql.ResolveParams{Source: book}); err != nil || got != book {
		t.Errorf("exact pointer: %v, %v", got, err)
	}
	if got, err := graphql.SourceAs[sourceBook](graphql.ResolveParams{Source: *book}); err != nil || got != *book {
		t.Errorf("exact value: %v, %v", got, err)
	}
	if got, err := graphql.SourceAs[sourceBook](graphql.ResolveParams{Source: book}); err != nil || got != *book {
		t.Errorf("pointer as value: %v, %v", got, err)
	}
	if got, err := graphql.SourceAs[*sourceBook](graphql.ResolveParams{Source: *book}); err != nil || got == nil || *got != *book {
		t.Errorf("value as pointer: %v, %v", got, err)
	}
	if got, err := graphql.SourceAs[map[string]interface{}](graphql.ResolveParams{Source: map[string]interface{}{}}); err != nil || got == nil {
		t.Errorf("default root: %v, %v", got, err)
	}
	if got, err := graphql.SourceAs[interface{ Error() string }](graphql.ResolveParams{Source: book}); err == nil {
		t.Errorf("interface not implemented: got %v", got)
	}

	if got, err := graphql.SourceAs[*sourceBook](graphql.ResolveParams{Source: (*sourceBook)(nil)}); got != nil ||
		err == nil || err.Error() != "graphql: source is a nil *unit_test.sourceBook, want *unit_test.sourceBook" {
		t.Errorf("nil pointer as pointer: %v, %v", got, err)
	}
	type bookPointer *sourceBook
	if got, err := graphql.SourceAs[bookPointer](graphql.ResolveParams{Source: *book}); err != nil || got == nil || *got != *book {
		t.Errorf("value as a named pointer type: %v, %v", got, err)
	}
	if got, err := graphql.SourceAs[bookPointer](graphql.ResolveParams{Source: book}); err == nil {
		t.Errorf("pointer as a named pointer type: got %v, want an error", got)
	}

	failures := []struct {
		name   string
		source interface{}
		want   string
	}{
		{"nil", nil, "graphql: source is nil, want unit_test.sourceBook"},
		{"other type", "text", "graphql: source is string, want unit_test.sourceBook"},
		{"nil pointer", (*sourceBook)(nil), "graphql: source is a nil *unit_test.sourceBook, want unit_test.sourceBook"},
	}
	for _, tt := range failures {
		got, err := graphql.SourceAs[sourceBook](graphql.ResolveParams{Source: tt.source})
		if err == nil || err.Error() != tt.want || got != (sourceBook{}) {
			t.Errorf("%s: got %v, %v; want %q", tt.name, got, err, tt.want)
		}
	}
}

func TestArgsAs_AmbiguousName(t *testing.T) {
	type args struct{ Name string }
	_, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"name": "a", "NAME": "b"}))
	want := "graphql: field Name matches more than one name in the arguments; name it in a gql tag"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}

	type nested struct {
		Input args `graphql:"input"`
	}
	_, err = graphql.ArgsAs[nested](decodeParams(map[string]interface{}{
		"input": map[string]interface{}{"name": "a", "NAME": "b"},
	}))
	want = `graphql: field Name matches more than one name in "input"; name it in a gql tag`
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}

	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"name": "a", "NAME": "b", "Name": "exact"}))
	if err != nil || got.Name != "exact" {
		t.Errorf("exact key: got %+v, %v", got, err)
	}
}

type decodeUntaggedPatch struct {
	Title graphql.Optional[string]
	Notes graphql.Optional[string]
	Extra struct {
		Code graphql.Optional[string]
	}
}

type decodeUntaggedArgs struct {
	Comment graphql.Optional[string]
	Exact   graphql.Optional[string]
	Patch   decodeUntaggedPatch
	Patches []decodeUntaggedPatch
	Tags    []string
	Scalar  struct{ Name string }
}

// Legacy coercion drops an explicit null from Args, so the name of a field
// without a tag has to come from the schema.
func TestArgsAs_UntaggedOptionalInExecution(t *testing.T) {
	extra := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Extra",
		Fields: graphql.InputObjectConfigFieldMap{"code": &graphql.InputObjectFieldConfig{Type: graphql.String}},
	})
	patch := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Patch",
		Fields: graphql.InputObjectConfigFieldMap{
			"title": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"notes": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"extra": &graphql.InputObjectFieldConfig{Type: extra},
		},
	})
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		var seen decodeUntaggedArgs
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Coercion: graphql.CoercionConfig{Mode: mode},
			Query: graphql.NewObject(graphql.ObjectConfig{
				Name: "Query",
				Fields: graphql.Fields{
					"update": &graphql.Field{
						Type: graphql.Boolean,
						Args: graphql.FieldConfigArgument{
							"comment": &graphql.ArgumentConfig{Type: graphql.String},
							"Exact":   &graphql.ArgumentConfig{Type: graphql.String},
							"exact":   &graphql.ArgumentConfig{Type: graphql.String},
							"patch":   &graphql.ArgumentConfig{Type: graphql.NewNonNull(patch)},
							"patches": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(patch))},
							"tags":    &graphql.ArgumentConfig{Type: graphql.NewList(graphql.String)},
							"scalar":  &graphql.ArgumentConfig{Type: graphql.String},
						},
						Resolve: func(p graphql.ResolveParams) (interface{}, error) {
							args, err := graphql.ArgsAs[decodeUntaggedArgs](p)
							seen = args
							return err == nil, err
						},
					},
				},
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Do(graphql.Params{
			Schema: schema,
			RequestString: `{
				update(
					comment: null
					Exact: null
					exact: "other"
					patch: {title: null, notes: "n", extra: {code: null}}
					patches: [{title: null}]
					tags: ["a"]
				)
			}`,
		})
		if len(result.Errors) > 0 {
			t.Fatalf("mode %v: %v", mode, result.Errors)
		}
		if len(seen.Patches) != 1 {
			t.Fatalf("mode %v: patches = %+v, want 1", mode, seen.Patches)
		}
		states := map[string][2]graphql.ArgumentState{
			"comment":          {seen.Comment.State(), graphql.ArgumentNull},
			"Exact":            {seen.Exact.State(), graphql.ArgumentNull},
			"patch.title":      {seen.Patch.Title.State(), graphql.ArgumentNull},
			"patch.notes":      {seen.Patch.Notes.State(), graphql.ArgumentSet},
			"patch.extra.code": {seen.Patch.Extra.Code.State(), graphql.ArgumentNull},
			"patches[0].title": {seen.Patches[0].Title.State(), graphql.ArgumentNull},
			"patches[0].notes": {seen.Patches[0].Notes.State(), graphql.ArgumentOmitted},
		}
		for path, state := range states {
			if state[0] != state[1] {
				t.Errorf("mode %v: %s is %v, want %v", mode, path, state[0], state[1])
			}
		}
		if len(seen.Tags) != 1 || seen.Tags[0] != "a" || seen.Scalar.Name != "" {
			t.Errorf("mode %v: got %+v", mode, seen)
		}
	}
}

// A struct that does not follow the schema falls back to the keys of Args.
func TestArgsAs_UntaggedOffSchema(t *testing.T) {
	type inner struct{ Name string }
	type args struct {
		Scalar inner
		Tags   []inner
		List   struct{ Inner inner }
		Item   struct{ Inner inner }
		Extra  struct{ Inner inner }
	}
	var seen args
	item := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Item",
		Fields: graphql.InputObjectConfigFieldMap{"other": &graphql.InputObjectFieldConfig{Type: graphql.String}},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{
						"scalar": &graphql.ArgumentConfig{Type: graphql.String},
						"tags":   &graphql.ArgumentConfig{Type: graphql.String},
						"list":   &graphql.ArgumentConfig{Type: graphql.NewList(item)},
						"item":   &graphql.ArgumentConfig{Type: item},
					},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						p.Args = map[string]interface{}{
							"scalar": map[string]interface{}{"name": "s"},
							"tags":   []interface{}{map[string]interface{}{"name": "t"}},
							"list":   map[string]interface{}{"inner": map[string]interface{}{"name": "l"}},
							"item":   map[string]interface{}{"inner": map[string]interface{}{"name": "i"}},
							"extra":  map[string]interface{}{"inner": map[string]interface{}{"name": "e"}},
						}
						args, err := graphql.ArgsAs[args](p)
						seen = args
						return err == nil, err
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if seen.Scalar.Name != "s" || len(seen.Tags) != 1 || seen.Tags[0].Name != "t" || seen.List.Inner.Name != "l" || seen.Item.Inner.Name != "i" ||
		seen.Extra.Inner.Name != "e" {
		t.Errorf("got %+v", seen)
	}
}

// A single value given for a list is the list's item 0, in Args and in the
// state of an Optional inside it.
func TestArgsAs_OptionalInSingleValueForList(t *testing.T) {
	requests := []struct {
		query     string
		variables map[string]interface{}
	}{
		{`{ update(id: "1", patches: {title: "a", notes: null}) }`, nil},
		{`{ update(id: "1", patches: [{title: "a", notes: null}]) }`, nil},
		{`query ($p: [Patch]) { update(id: "1", patches: $p) }`, map[string]interface{}{
			"p": map[string]interface{}{"title": "a", "notes": nil},
		}},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		for _, request := range requests {
			var seen decodePatchArgs
			schema := decodePatchSchema(t, mode, &seen)
			result := graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  request.query,
				VariableValues: request.variables,
			})
			if len(result.Errors) > 0 {
				t.Fatalf("mode %v, %s: %v", mode, request.query, result.Errors)
			}
			if len(seen.Patches) != 1 {
				t.Fatalf("mode %v, %s: patches = %+v", mode, request.query, seen.Patches)
			}
			patch := seen.Patches[0]
			if title, ok := patch.Title.Get(); !ok || title != "a" {
				t.Errorf("mode %v, %s: title = %q, %v", mode, request.query, title, ok)
			}
			if got := patch.Notes.State(); got != graphql.ArgumentNull {
				t.Errorf("mode %v, %s: notes is %v, want null", mode, request.query, got)
			}
			if got := patch.Pages.State(); got != graphql.ArgumentOmitted {
				t.Errorf("mode %v, %s: pages is %v, want omitted", mode, request.query, got)
			}
		}
	}
}

type decodeEmbeddedOptional struct {
	*graphql.Optional[string] `graphql:"title"`
	Count                     int `graphql:"count"`
}

type decodeEmbeddedOptionalValue struct {
	graphql.Optional[string] `graphql:"title"`
	Count                    int `graphql:"count"`
}

// A struct that embeds an Optional has the methods of one, and is still
// decoded as a struct.
func TestArgsAs_EmbeddedOptional(t *testing.T) {
	type args struct {
		Input decodeEmbeddedOptional      `graphql:"input"`
		Value decodeEmbeddedOptionalValue `graphql:"value"`
	}
	got, err := graphql.ArgsAs[args](decodeParams(nil))
	if err != nil || got.Input.Optional != nil || got.Value.State() != graphql.ArgumentOmitted {
		t.Errorf("without arguments: got %+v, %v", got, err)
	}

	got, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"input": map[string]interface{}{"title": "a", "count": 1},
		"value": map[string]interface{}{"title": nil, "count": 2},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Input.Count != 1 || got.Input.Optional == nil || got.Input.Value() != "a" || got.Input.State() != graphql.ArgumentSet {
		t.Errorf("input: got %+v", got.Input)
	}
	if got.Value.Count != 2 || got.Value.State() != graphql.ArgumentNull {
		t.Errorf("value: got %+v", got.Value)
	}
}

func TestArgsAs_ExactIntegersInFloats(t *testing.T) {
	type args struct {
		Min   float64 `graphql:"min"`
		Power float64 `graphql:"power"`
		Deep  **int   `graphql:"deep"`
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"min": int64(-1 << 63), "power": uint64(1 << 63), "deep": 7,
	}))
	if err != nil || got.Min != -(1<<63) || got.Power != 1<<63 || got.Deep == nil || **got.Deep != 7 {
		t.Errorf("got %+v, %v", got, err)
	}
}

// A pointer to an Optional is always set, so that nil does not stand for
// both an omitted value and a null.
func TestArgsAs_PointerToOptional(t *testing.T) {
	type args struct {
		Null    *graphql.Optional[string]   `graphql:"null"`
		Omitted *graphql.Optional[string]   `graphql:"omitted"`
		List    []*graphql.Optional[string] `graphql:"list"`
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"null": nil, "list": []interface{}{nil, "x"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Null == nil || got.Null.State() != graphql.ArgumentNull {
		t.Errorf("null: %+v", got.Null)
	}
	if got.Omitted == nil || got.Omitted.State() != graphql.ArgumentOmitted {
		t.Errorf("omitted: %+v", got.Omitted)
	}
	if len(got.List) != 2 || got.List[0] == nil || got.List[1] == nil {
		t.Fatalf("list: %+v, want two pointers", got.List)
	}
	if got.List[0].State() != graphql.ArgumentNull {
		t.Errorf("list[0] is %v, want null", got.List[0].State())
	}
	if value, ok := got.List[1].Get(); !ok || value != "x" {
		t.Errorf("list[1]: got %q, %v; want x, true", value, ok)
	}
}

func TestSourceAs_PointerToNilInterface(t *testing.T) {
	var none error
	if got, err := graphql.SourceAs[error](graphql.ResolveParams{Source: &none}); err == nil || got != nil {
		t.Errorf("pointer to a nil interface: got %v, %v; want an error", got, err)
	}
	some := error(context.Canceled)
	if got, err := graphql.SourceAs[error](graphql.ResolveParams{Source: &some}); err != nil || got != context.Canceled {
		t.Errorf("pointer to an error: got %v, %v", got, err)
	}
}

// A resolver may replace Args with keys that the schema does not declare; a
// field without a tag still finds the key that matches its name.
func TestArgsAs_UntaggedWithReplacedArgs(t *testing.T) {
	type args struct{ Name string }
	var seen args
	var optional struct{ Name graphql.Optional[string] }
	var failure, exactFailure error
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{
						"name": &graphql.ArgumentConfig{Type: graphql.String},
						"ID":   &graphql.ArgumentConfig{Type: graphql.String},
						"id":   &graphql.ArgumentConfig{Type: graphql.String},
					},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						p.Args = map[string]interface{}{"NAME": "updated"}
						seen, _ = graphql.ArgsAs[args](p)
						optional, _ = graphql.ArgsAs[struct{ Name graphql.Optional[string] }](p)
						// Two declared names match Id, whichever of them Args holds.
						p.Args = map[string]interface{}{"ID": "1"}
						_, failure = graphql.ArgsAs[struct{ Id string }](p)
						// Also when Args holds a key with the field's own name.
						p.Args = map[string]interface{}{"Id": "1"}
						_, exactFailure = graphql.ArgsAs[struct{ Id string }](p)
						return true, nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f(name: "original") }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if seen.Name != "updated" {
		t.Errorf("got %+v, want the value of the NAME key", seen)
	}
	// The state comes from the operation, which names the argument as the
	// schema does.
	if value, ok := optional.Name.Get(); !ok || value != "updated" {
		t.Errorf("Optional: got %q, %v; want the value of the NAME key, set", value, ok)
	}
	want := "graphql: field Id matches more than one name in the arguments; name it in a gql tag"
	if failure == nil || failure.Error() != want {
		t.Errorf("got %v, want %q", failure, want)
	}
	if exactFailure == nil || exactFailure.Error() != want {
		t.Errorf("with an exact key: got %v, want %q", exactFailure, want)
	}
}

func TestArgsAs_UntaggedWithoutArgument(t *testing.T) {
	type args struct{ Missing string }
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"other": "x"}))
	if err != nil || got.Missing != "" {
		t.Errorf("got %+v, %v", got, err)
	}
}

type decodeCycle struct {
	Child *decodeCycle   `graphql:"child"`
	Items []*decodeCycle `graphql:"items"`
}

// Only a custom scalar can put a value that contains itself in Args.
func TestArgsAs_ValueThatContainsItself(t *testing.T) {
	type args struct {
		Node decodeCycle `graphql:"node"`
	}
	object := map[string]interface{}{}
	object["child"] = object
	_, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"node": object}))
	want := `graphql: cannot decode argument "node": nested more than 10000 levels deep`
	if err == nil || err.Error() != want {
		t.Errorf("object: got %v, want %q", err, want)
	}

	list := map[string]interface{}{}
	list["items"] = []interface{}{list}
	_, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"node": list}))
	if err == nil || err.Error() != want {
		t.Errorf("list: got %v, want %q", err, want)
	}
}

// The operation does not describe the parts of a custom scalar's value, so
// the state of an Optional inside it comes from the value.
func TestArgsAs_OptionalInsideCustomScalar(t *testing.T) {
	var parse func(value ast.Value) interface{}
	parse = func(value ast.Value) interface{} {
		switch v := value.(type) {
		case *ast.StringValue:
			return v.Value
		case *ast.ObjectValue:
			fields := map[string]interface{}{}
			for _, field := range v.Fields {
				fields[field.Name.Value] = parse(field.Value)
			}
			return fields
		case *ast.ListValue:
			items := []interface{}{}
			for _, item := range v.Values {
				items = append(items, parse(item))
			}
			return items
		}
		return nil
	}
	raw := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Raw",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: parse,
	})
	type part struct {
		Title graphql.Optional[string] `graphql:"title"`
		Notes graphql.Optional[string] `graphql:"notes"`
		Gone  graphql.Optional[string] `graphql:"gone"`
	}
	type args struct {
		Raw struct {
			part
			Parts []part `graphql:"parts"`
		} `graphql:"raw"`
	}
	var seen args
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{"raw": &graphql.ArgumentConfig{
						Type:         raw,
						DefaultValue: map[string]interface{}{"title": "default"},
					}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						args, err := graphql.ArgsAs[args](p)
						seen = args
						return err == nil, err
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	requests := []struct {
		query     string
		variables map[string]interface{}
	}{
		{`{ f(raw: {title: "a", notes: null, parts: [{title: "b", notes: null}]}) }`, nil},
		{`query ($v: Raw) { f(raw: $v) }`, map[string]interface{}{"v": map[string]interface{}{
			"title": "a", "notes": nil,
			"parts": []interface{}{map[string]interface{}{"title": "b", "notes": nil}},
		}}},
	}
	for _, request := range requests {
		seen = args{}
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: request.query, VariableValues: request.variables})
		if len(result.Errors) > 0 {
			t.Fatalf("%s: %v", request.query, result.Errors)
		}
		if len(seen.Raw.Parts) != 1 {
			t.Fatalf("%s: parts = %+v, want 1", request.query, seen.Raw.Parts)
		}
		for name, got := range map[string]part{"raw": seen.Raw.part, "raw.parts[0]": seen.Raw.Parts[0]} {
			if _, ok := got.Title.Get(); !ok || got.Notes.State() != graphql.ArgumentNull || got.Gone.State() != graphql.ArgumentOmitted {
				t.Errorf("%s, %s: title %v, notes %v, gone %v; want set, null, omitted",
					request.query, name, got.Title.State(), got.Notes.State(), got.Gone.State())
			}
		}
	}
}

// A default value of a custom scalar is not something the operation gave.
func TestArgsAs_OptionalInsideCustomScalarDefault(t *testing.T) {
	raw := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Raw",
		Serialize:    func(value interface{}) interface{} { return value },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	type args struct {
		Raw struct {
			Title graphql.Optional[string] `graphql:"title"`
		} `graphql:"raw"`
	}
	var seen args
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{"raw": &graphql.ArgumentConfig{
						Type:         raw,
						DefaultValue: map[string]interface{}{"title": "default"},
					}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						args, err := graphql.ArgsAs[args](p)
						seen = args
						return err == nil, err
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	title := seen.Raw.Title
	if _, ok := title.Get(); ok || title.State() != graphql.ArgumentOmitted || title.Value() != "default" {
		t.Errorf("got state %v, value %q; want omitted with the default as Value", title.State(), title.Value())
	}
}

// A ResolveParams built by hand answers from Args, also when it names the
// parent type and Args has another letter case than the schema.
func TestArgsAs_OptionalOutsideExecutionWithParentType(t *testing.T) {
	parent := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"f": &graphql.Field{
				Type: graphql.Boolean,
				Args: graphql.FieldConfigArgument{
					"name":  &graphql.ArgumentConfig{Type: graphql.String},
					"notes": &graphql.ArgumentConfig{Type: graphql.String},
					"gone":  &graphql.ArgumentConfig{Type: graphql.String},
				},
			},
		},
	})
	type args struct {
		Name  graphql.Optional[string]
		Notes graphql.Optional[string]
		Gone  graphql.Optional[string]
	}
	got, err := graphql.ArgsAs[args](graphql.ResolveParams{
		Args: map[string]interface{}{"NAME": "updated", "NOTES": nil},
		Info: graphql.ResolveInfo{FieldName: "f", ParentType: parent},
	})
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := got.Name.Get(); !ok || value != "updated" {
		t.Errorf("name: got %q, %v; want updated, true", value, ok)
	}
	if got.Notes.State() != graphql.ArgumentNull || got.Gone.State() != graphql.ArgumentOmitted {
		t.Errorf("notes is %v, gone is %v; want null, omitted", got.Notes.State(), got.Gone.State())
	}
}

// The schema may declare a name with the letter case of the Go field; a
// resolver that replaces Args with another letter case is still read, and a
// key that is another declared argument is not taken for it.
func TestArgsAs_UntaggedExactNameWithReplacedArgs(t *testing.T) {
	type args struct{ Name graphql.Optional[string] }
	var replaced, other, ambiguous args
	var replacedErr, otherErr, failure error
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{
						"Name": &graphql.ArgumentConfig{Type: graphql.String},
						"name": &graphql.ArgumentConfig{Type: graphql.String},
					},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						p.Args = map[string]interface{}{"NAME": "updated"}
						replaced, replacedErr = graphql.ArgsAs[args](p)
						p.Args = map[string]interface{}{"name": "another argument"}
						other, otherErr = graphql.ArgsAs[args](p)
						p.Args = map[string]interface{}{"NAME": "a", "nAME": "b"}
						ambiguous, failure = graphql.ArgsAs[args](p)
						return true, nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f(Name: "original") }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if replacedErr != nil || otherErr != nil {
		t.Fatalf("unexpected errors: %v, %v", replacedErr, otherErr)
	}
	if value, ok := replaced.Name.Get(); !ok || value != "updated" {
		t.Errorf("replaced: got %q, %v; want updated, true", value, ok)
	}
	if value := other.Name.Value(); value != "" {
		t.Errorf("another argument: got %q, want no value", value)
	}
	want := "graphql: field Name matches more than one name in the arguments; name it in a gql tag"
	if failure == nil || failure.Error() != want || ambiguous != (args{}) {
		t.Errorf("ambiguous: got %+v, %v; want %q", ambiguous, failure, want)
	}
}

// A variable sent as a nil pointer is null, not an empty value.
func TestArgsAs_OptionalFromNilPointerVariable(t *testing.T) {
	empty := ""
	cases := []struct {
		variables map[string]interface{}
		want      graphql.ArgumentState
	}{
		{map[string]interface{}{"c": (*string)(nil)}, graphql.ArgumentNull},
		{map[string]interface{}{"c": &empty}, graphql.ArgumentSet},
		{map[string]interface{}{"c": ""}, graphql.ArgumentSet},
		{map[string]interface{}{}, graphql.ArgumentOmitted},
	}
	for _, mode := range []graphql.CoercionMode{graphql.CoercionLegacy, graphql.CoercionSpec} {
		for _, c := range cases {
			var seen decodePatchArgs
			schema := decodePatchSchema(t, mode, &seen)
			result := graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  `query ($c: String) { update(id: "1", comment: $c) }`,
				VariableValues: c.variables,
			})
			if len(result.Errors) > 0 {
				t.Fatalf("mode %v, %v: %v", mode, c.variables, result.Errors)
			}
			if got := seen.Comment.State(); got != c.want {
				t.Errorf("mode %v, %v: comment is %v, want %v", mode, c.variables, got, c.want)
			}
			if _, ok := seen.Comment.Get(); ok != (c.want == graphql.ArgumentSet) {
				t.Errorf("mode %v, %v: Get reports %v", mode, c.variables, ok)
			}
		}
	}
}

// Params built by hand are decoded from Args alone: a nil pointer is null,
// as for ArgumentState, and the parent type is not initialized, so params
// that share a new type can be decoded concurrently.
func TestArgsAs_OutsideExecutionReadsArgsOnly(t *testing.T) {
	initialized := false
	parent := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			initialized = true
			return graphql.Fields{"f": &graphql.Field{Type: graphql.Boolean}}
		}),
	})
	type args struct {
		Null   graphql.Optional[string]
		Empty  graphql.Optional[string]
		Absent graphql.Optional[string]
		Plain  string
		Ptr    *string
		Small  int8
		Item   decodeItem
		Deep   string
	}
	empty := ""
	seven := 7
	item := map[string]interface{}{"sku": "s"}
	var none *string
	params := graphql.ResolveParams{
		Args: map[string]interface{}{
			"null": (*string)(nil), "empty": &empty, "plain": (*string)(nil), "ptr": (*string)(nil),
			"small": &seven, "item": &item, "deep": &none,
		},
		Info: graphql.ResolveInfo{FieldName: "f", ParentType: parent},
	}
	got, err := graphql.ArgsAs[args](params)
	if err != nil {
		t.Fatal(err)
	}
	if got.Null.State() != graphql.ArgumentNull || got.Absent.State() != graphql.ArgumentOmitted {
		t.Errorf("null is %v, absent is %v", got.Null.State(), got.Absent.State())
	}
	if value, ok := got.Empty.Get(); !ok || value != "" {
		t.Errorf("empty: got %q, %v; want an empty string, true", value, ok)
	}
	if got.Plain != "" || got.Ptr != nil || got.Deep != "" {
		t.Errorf("nil pointers: got %+v, want zero values", got)
	}
	if got.Small != 7 || got.Item.SKU != "s" {
		t.Errorf("pointers to values: got %+v", got)
	}
	for _, name := range []string{"null", "empty", "absent"} {
		if state := params.ArgumentState(name); state != map[string]graphql.ArgumentState{
			"null": got.Null.State(), "empty": got.Empty.State(), "absent": got.Absent.State(),
		}[name] {
			t.Errorf("ArgumentState(%s) is %v, which differs from the Optional", name, state)
		}
	}
	if initialized {
		t.Error("ArgsAs initialized the fields of the parent type of hand-built params")
	}
}

type decodeNamedMap map[string]interface{}

func TestArgsAs_NamedMapIntoStruct(t *testing.T) {
	type args struct {
		Input decodeItem `graphql:"input"`
		Named decodeItem `graphql:"named"`
		Other decodeItem `graphql:"other"`
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{
		"input": map[string]interface{}{"sku": "a"},
		"named": decodeNamedMap{"sku": "b"},
	}))
	if err != nil || got.Input.SKU != "a" || got.Named.SKU != "b" {
		t.Errorf("got %+v, %v", got, err)
	}
	_, err = graphql.ArgsAs[args](decodeParams(map[string]interface{}{"other": map[string]string{"sku": "c"}}))
	want := `graphql: cannot decode argument "other": map[string]string does not fit unit_test.decodeItem`
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

// A resolver may change Info so that it names no field; the decoder then
// reads Args without the schema.
func TestArgsAs_InExecutionWithoutFieldDefinition(t *testing.T) {
	type args struct {
		Input struct {
			Title graphql.Optional[string]
		}
	}
	var seen args
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.Boolean,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						p.Info.FieldName = "unknown"
						p.Args = map[string]interface{}{"input": map[string]interface{}{"title": "a"}}
						args, err := graphql.ArgsAs[args](p)
						seen = args
						return err == nil, err
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ f }`}); len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	if got := seen.Input.Title.Value(); got != "a" {
		t.Errorf("got %q, want the value read from Args", got)
	}
}

// nsStrictStatus is a database null type of an enum whose Scan accepts only
// database values, as the sql.Scanner contract allows.
type nsStrictStatus struct {
	V     scStatus
	Valid bool
}

func (n nsStrictStatus) Value() (driver.Value, error) { return string(n.V), nil }

func (n *nsStrictStatus) Scan(value interface{}) error {
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("unsupported %T", value)
	}
	n.V, n.Valid = scStatus(s), true
	return nil
}

// nsNamedStatus is a database null type of an enum whose Scan accepts only
// the enum's Go type.
type nsNamedStatus struct {
	V     scStatus
	Valid bool
}

func (n nsNamedStatus) Value() (driver.Value, error) { return string(n.V), nil }

func (n *nsNamedStatus) Scan(value interface{}) error {
	if n.Valid {
		return fmt.Errorf("scanned into a used value")
	}
	v, ok := value.(scStatus)
	if !ok {
		// A rejected value leaves the target half written.
		n.Valid = true
		return fmt.Errorf("unsupported %T", value)
	}
	n.V, n.Valid = v, true
	return nil
}

// nsNoStatus rejects every value.
type nsNoStatus struct {
	V     scStatus
	Valid bool
}

func (n nsNoStatus) Value() (driver.Value, error) { return string(n.V), nil }

func (n *nsNoStatus) Scan(value interface{}) error { return fmt.Errorf("unsupported %T", value) }

type nsStrictArgs struct {
	S nsStrictStatus
	N nsNamedStatus
	X nsNoStatus
}

// Scan receives a database value: the enum value as its string.
func TestArgsAsScanReceivesDatabaseValue(t *testing.T) {
	reg := scRegistry(t)
	var got nsStrictArgs
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": &graphql.Field{
				Type: graphql.String,
				Args: graphql.ArgsOf[nsStrictArgs](reg),
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					var err error
					got, err = graphql.ArgsAs[nsStrictArgs](p)
					return "ok", err
				},
			},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name  string
		query string
		vars  map[string]interface{}
	}{
		{"literal", `{ x(s: ACTIVE, n: ACTIVE) }`, nil},
		{"variable", `query($s: Status) { x(s: $s, n: $s) }`, map[string]interface{}{"s": "ACTIVE"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got = nsStrictArgs{}
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: tt.query, VariableValues: tt.vars})
			// A scanner written for the enum's Go type still gets it.
			if len(result.Errors) > 0 || got.S != (nsStrictStatus{V: scActive, Valid: true}) || got.N != (nsNamedStatus{V: scActive, Valid: true}) {
				t.Errorf("got %+v, %v", got, result.Errors)
			}
		})
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ x(x: ACTIVE) }`})
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "unsupported string") {
		t.Errorf("a scanner that rejects both values reports the database value's error: %v", result.Errors)
	}
}

// givenSchema returns a schema whose patch field runs resolve, with the
// patch arguments of OpOrder and a default for status and for the street of
// an address, and records what ArgsAsGiven returns.
func givenSchema(t *testing.T, mode graphql.CoercionMode, middleware func(graphql.FieldResolveFn) graphql.FieldResolveFn) (*graphql.Schema, *OpOrder, *graphql.Given) {
	t.Helper()
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[OpAddress](reg, graphql.InputOfConfig{Operation: graphql.Patch, Fields: graphql.InputObjectConfigFieldMap{
		"street": {Type: graphql.String, DefaultValue: "Main"},
	}}); err != nil {
		t.Fatal(err)
	}
	args := graphql.ArgsOf[OpOrder](reg, graphql.Patch)
	args["status"].DefaultValue = "open"
	order, given := &OpOrder{}, &graphql.Given{}
	resolve := func(p graphql.ResolveParams) (interface{}, error) {
		var err error
		*order, *given, err = graphql.ArgsAsGiven[OpOrder](p)
		return "ok", err
	}
	if middleware != nil {
		resolve = middleware(resolve)
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"x": {Type: graphql.String}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: graphql.Fields{
			"patch": {Type: graphql.String, Args: args, Resolve: resolve},
		}}),
		Coercion: graphql.CoercionConfig{Mode: mode},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &schema, order, given
}

func runGiven(t *testing.T, schema *graphql.Schema, query string, vars map[string]interface{}) {
	t.Helper()
	result := graphql.Do(graphql.Params{Schema: *schema, RequestString: query, VariableValues: vars})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
}

func TestArgsAsGiven(t *testing.T) {
	// legacy and spec are the paths in each mode: the default coercion
	// drops an explicit null from Args, or replaces it with the default, so
	// there a null is not given.
	for _, tt := range []struct {
		name         string
		query        string
		vars         map[string]interface{}
		legacy, spec []string
	}{
		{"explicit null, nested input given in part",
			`mutation { patch(id: "1", note: null, address: {city: "Lisbon"}) }`, nil,
			[]string{"ID", "Address", "Address.City"},
			[]string{"ID", "Note", "Address", "Address.City"}},
		{"null through variables, nested null",
			`mutation($note: String, $a: PatchOpAddressInput) { patch(id: "1", note: $note, address: $a) }`,
			map[string]interface{}{"note": nil, "a": map[string]interface{}{"city": nil}},
			[]string{"ID", "Address"},
			[]string{"ID", "Note", "Address", "Address.City"}},
		{"null where there is a default",
			`mutation { patch(id: "1", status: null, address: {street: null}) }`, nil,
			[]string{"ID", "Address"},
			[]string{"ID", "Status", "Address", "Address.Street"}},
		{"null where there is a default, through variables",
			`mutation($s: String, $a: PatchOpAddressInput) { patch(id: "1", status: $s, address: $a) }`,
			map[string]interface{}{"s": nil, "a": map[string]interface{}{"street": nil}},
			[]string{"ID", "Address"},
			[]string{"ID", "Status", "Address", "Address.Street"}},
		{"null through a variable with a default of its own",
			`mutation($n: String = "fallback") { patch(id: "1", note: $n) }`,
			map[string]interface{}{"n": nil},
			[]string{"ID"},
			[]string{"ID", "Note"}},
		{"lists are given as a whole",
			`mutation { patch(id: "1", tags: ["a"], lines: [{product: "p"}]) }`, nil,
			[]string{"ID", "Tags", "Lines"},
			[]string{"ID", "Tags", "Lines"}},
		{"a value sent where there is a default",
			`mutation { patch(id: "1", status: "closed", address: {street: "Elm"}) }`, nil,
			[]string{"ID", "Status", "Address", "Address.Street"},
			[]string{"ID", "Status", "Address", "Address.Street"}},
		{"a null address",
			`mutation { patch(id: "1", address: null) }`, nil,
			[]string{"ID"},
			[]string{"ID", "Address"}},
	} {
		for mode, want := range map[graphql.CoercionMode][]string{graphql.CoercionLegacy: tt.legacy, graphql.CoercionSpec: tt.spec} {
			t.Run(tt.name, func(t *testing.T) {
				schema, _, given := givenSchema(t, mode, nil)
				runGiven(t, schema, tt.query, tt.vars)
				if got := given.Paths(); !slices.Equal(got, want) {
					t.Errorf("mode %d: paths %v, want %v", mode, got, want)
				}
			})
		}
	}

	schema, order, given := givenSchema(t, graphql.CoercionSpec, nil)
	runGiven(t, schema, `mutation { patch(id: "1", note: "n", address: {city: "Lisbon"}) }`, nil)
	// Defaults are decoded but not given.
	if order.Status != "open" || order.Address.Street != "Main" || given.Has("Status") || given.Has("Address.Street") {
		t.Errorf("defaults: %+v %v", order, given.Paths())
	}
	if names := given.Names(); !slices.Equal(names, []string{"ID", "Note", "Address"}) || !given.Has("Address.City") {
		t.Errorf("names %v", names)
	}
	if (graphql.Given{}).Paths() != nil || (graphql.Given{}).Has("ID") {
		t.Error("the zero Given has no field")
	}
}

func TestArgsAsGiven_Middleware(t *testing.T) {
	// A middleware that removes, replaces and adds arguments.
	middleware := func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			args := map[string]interface{}{}
			for name, value := range p.Args {
				args[name] = value
			}
			delete(args, "note")
			args["email"] = "added@example.com"
			args["customer"] = "replaced"
			args["status"] = "over the default"
			if address, ok := args["address"].(map[string]interface{}); ok {
				address = map[string]interface{}{"street": address["street"]}
				args["address"] = address
			}
			// An argument the schema does not declare, with a nested value.
			args["meta"] = map[string]interface{}{"Key": "k"}
			p.Args = args
			return next(p)
		}
	}
	schema, order, given := givenSchema(t, graphql.CoercionSpec, middleware)
	runGiven(t, schema, `mutation { patch(id: "1", note: "secret", address: {city: "Lisbon"}) }`, nil)
	want := []string{"ID", "Customer", "Email", "Address"}
	if got := given.Paths(); !slices.Equal(got, want) {
		t.Errorf("paths %v, want %v", got, want)
	}
	if order.Note != nil || order.Email != "added@example.com" || order.Status != "over the default" || order.Address.City != "" {
		t.Errorf("decoded %+v", order)
	}

	// The same arguments changed by hand in the resolver, with a struct that
	// has the undeclared argument.
	var gotGiven graphql.Given
	reg := graphql.NewTypeRegistry()
	args := graphql.ArgsOf[OpOrder](reg, graphql.Patch)
	schema2, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"patch": {Type: graphql.String, Args: args, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				delete(p.Args["address"].(map[string]interface{}), "city")
				p.Args["meta"] = map[string]interface{}{"Key": "k"}
				var err error
				_, gotGiven, err = graphql.ArgsAsGiven[opOrderWithMeta](p)
				return "ok", err
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	runGiven(t, &schema2, `{ patch(id: "1", address: {city: "Lisbon"}) }`, nil)
	if got := gotGiven.Paths(); !slices.Equal(got, []string{"Meta", "Meta.Key", "ID", "Address"}) {
		t.Errorf("by hand: %v", got)
	}
}

type opOrderWithMeta struct {
	OpOrder
	Meta struct{ Key string }
}

func TestArgsAsGiven_WithoutExecutor(t *testing.T) {
	order, given, err := graphql.ArgsAsGiven[OpOrder](graphql.ResolveParams{Args: map[string]interface{}{
		"id":      "1",
		"note":    nil,
		"address": map[string]interface{}{"city": "Lisbon"},
		"tags":    []interface{}{"a"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := given.Paths(); !slices.Equal(got, []string{"ID", "Note", "Address", "Address.City", "Tags"}) {
		t.Errorf("paths %v", got)
	}
	if order.ID != "1" || order.Address.City != "Lisbon" || given.Has("Address.Street") {
		t.Errorf("decoded %+v", order)
	}
	if _, _, err := graphql.ArgsAsGiven[int](graphql.ResolveParams{}); err == nil {
		t.Error("a non-struct type must be an error")
	}
	if _, given, err := graphql.ArgsAsGiven[OpOrder](graphql.ResolveParams{Args: map[string]interface{}{"id": 1.5}}); err == nil || given.Paths() != nil {
		t.Errorf("a value that does not fit: %v, %v", err, given.Paths())
	}
}

// The parts of a scalar's value are not given fields, nor are those of an
// input field given only by its default.
func TestArgsAsGiven_WholeValues(t *testing.T) {
	point := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Point",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: func(ast.Value) interface{} { return map[string]interface{}{"X": 1} },
	})
	address := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Address", Fields: graphql.InputObjectConfigFieldMap{
		"city": {Type: graphql.String},
	}})
	type args struct {
		P       struct{ X int }
		Address struct{ City string }
	}
	var given graphql.Given
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": {Type: graphql.String, Args: graphql.FieldConfigArgument{
				"p":       {Type: point},
				"address": {Type: address, DefaultValue: map[string]interface{}{"city": "Lisbon"}},
			}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				var err error
				_, given, err = graphql.ArgsAsGiven[args](p)
				return "ok", err
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	runGiven(t, &schema, `{ x(p: "any") }`, nil)
	if got := given.Paths(); !slices.Equal(got, []string{"P"}) {
		t.Errorf("paths %v", got)
	}
}

// A middleware may change the ResolveInfo too: without the field's
// definition, no default is known, so every key present is given, status
// with its default included.
func TestArgsAsGiven_UnknownField(t *testing.T) {
	schema, _, given := givenSchema(t, graphql.CoercionSpec, func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			p.Info.FieldName = "renamed"
			p.Args["email"] = "added@example.com"
			return next(p)
		}
	})
	runGiven(t, schema, `mutation { patch(id: "1") }`, nil)
	if got := given.Paths(); !slices.Equal(got, []string{"ID", "Status", "Email"}) {
		t.Errorf("paths %v", got)
	}
}

// A value that code puts in place of an explicit null is given with
// CoercionSpec; the default coercion may put a default there itself, so
// there it is not.
func TestArgsAsGiven_ReplacedNull(t *testing.T) {
	replace := func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			p.Args["note"] = "replacement"
			p.Args["status"] = "replacement"
			return next(p)
		}
	}
	for mode, want := range map[graphql.CoercionMode][]string{
		graphql.CoercionSpec:   {"ID", "Status", "Note"},
		graphql.CoercionLegacy: {"ID"},
	} {
		schema, order, given := givenSchema(t, mode, replace)
		runGiven(t, schema, `mutation { patch(id: "1", note: null, status: null) }`, nil)
		if got := given.Paths(); !slices.Equal(got, want) || order.Note == nil || *order.Note != "replacement" {
			t.Errorf("mode %d: paths %v, want %v", mode, got, want)
		}
	}
}

// Inside an input that code added, coercion applied no default, so a field
// with a default in the schema was set by code and is given.
func TestArgsAsGiven_AddedInput(t *testing.T) {
	add := func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			p.Args["address"] = map[string]interface{}{"street": "Elm"}
			return next(p)
		}
	}
	schema, order, given := givenSchema(t, graphql.CoercionSpec, add)
	runGiven(t, schema, `mutation { patch(id: "1") }`, nil)
	if got := given.Paths(); !slices.Equal(got, []string{"ID", "Address", "Address.Street"}) || order.Address == nil || order.Address.Street != "Elm" {
		t.Errorf("paths %v", got)
	}
}

// An input that the operation sets to null and code replaces with an object
// gets no default from coercion, so its fields are given; a value put in the
// arguments as a Go struct is given as a whole.
func TestArgsAsGiven_ReplacedInput(t *testing.T) {
	replace := func(next graphql.FieldResolveFn) graphql.FieldResolveFn {
		return func(p graphql.ResolveParams) (interface{}, error) {
			p.Args["address"] = map[string]interface{}{"street": "Elm"}
			return next(p)
		}
	}
	schema, _, given := givenSchema(t, graphql.CoercionSpec, replace)
	runGiven(t, schema, `mutation { patch(id: "1", address: null) }`, nil)
	if got := given.Paths(); !slices.Equal(got, []string{"ID", "Address", "Address.Street"}) {
		t.Errorf("replaced null: %v", got)
	}

	order, given2, err := graphql.ArgsAsGiven[OpOrder](graphql.ResolveParams{Args: map[string]interface{}{
		"address": &OpAddress{Street: "Elm"},
	}})
	if err != nil || order.Address == nil || order.Address.Street != "Elm" || !slices.Equal(given2.Paths(), []string{"Address"}) {
		t.Errorf("Go value: %v, %+v, %v", given2.Paths(), order.Address, err)
	}
}

// OpGeo is decoded field by field, or whole through Scan when a field does
// not fit.
type OpGeo struct {
	Lat  string
	Long int
}

func (g *OpGeo) Scan(value interface{}) error {
	values, ok := value.(map[string]interface{})
	if !ok {
		return fmt.Errorf("unsupported %T", value)
	}
	g.Lat = fmt.Sprint(values["lat"])
	return nil
}

// A value that Scan decodes whole, after a field did not fit, keeps no path
// of the attempt field by field.
func TestArgsAsGiven_ScannedWhole(t *testing.T) {
	type args struct{ Geo OpGeo }
	got, given, err := graphql.ArgsAsGiven[args](graphql.ResolveParams{Args: map[string]interface{}{
		"geo": map[string]interface{}{"lat": "1.5", "long": "not an int"},
	}})
	if err != nil || got.Geo.Lat != "1.5" || !slices.Equal(given.Paths(), []string{"Geo"}) {
		t.Errorf("got %+v, %v, %v", got, given.Paths(), err)
	}
}

// Leaves are the values given as a whole: a nested input given field by
// field contributes its fields, not itself.
func TestGivenLeaves(t *testing.T) {
	for _, tt := range []struct {
		query        string
		paths, leave []string
	}{
		{`mutation { patch(id: "1", note: null, address: {city: "Lisbon"}) }`,
			[]string{"ID", "Note", "Address", "Address.City"}, []string{"ID", "Note", "Address.City"}},
		{`mutation { patch(id: "1", address: {}) }`,
			[]string{"ID", "Address"}, []string{"ID"}},
		{`mutation { patch(id: "1", address: null) }`,
			[]string{"ID", "Address"}, []string{"ID", "Address"}},
		{`mutation { patch(id: "1", lines: [{product: "p"}], tags: []) }`,
			[]string{"ID", "Tags", "Lines"}, []string{"ID", "Tags", "Lines"}},
	} {
		schema, _, given := givenSchema(t, graphql.CoercionSpec, nil)
		runGiven(t, schema, tt.query, nil)
		if !slices.Equal(given.Paths(), tt.paths) || !slices.Equal(given.Leaves(), tt.leave) {
			t.Errorf("%s: paths %v, leaves %v", tt.query, given.Paths(), given.Leaves())
		}
	}

	// A Go value, and a value Scan decodes whole, are leaves.
	_, given, err := graphql.ArgsAsGiven[OpOrder](graphql.ResolveParams{Args: map[string]interface{}{
		"address": OpAddress{Street: "Elm"},
	}})
	if err != nil || !slices.Equal(given.Leaves(), []string{"Address"}) {
		t.Errorf("Go value: %v, %v", given.Leaves(), err)
	}
	type geoArgs struct{ Geo OpGeo }
	_, given, err = graphql.ArgsAsGiven[geoArgs](graphql.ResolveParams{Args: map[string]interface{}{
		"geo": map[string]interface{}{"lat": "1.5", "long": "not an int"},
	}})
	if err != nil || !slices.Equal(given.Leaves(), []string{"Geo"}) {
		t.Errorf("scanned whole: %v, %v", given.Leaves(), err)
	}
	if (graphql.Given{}).Leaves() != nil {
		t.Error("the zero Given has no leaf")
	}
}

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
			`graphql: cannot decode argument "code": string into unit_test.textCode: want PREFIX-NUMBER`},
		{"UnmarshalText takes strings only", one("code", 1),
			`graphql: cannot decode argument "code": int 1 does not fit unit_test.textCode`},
		{"Scan panic", one("panicky", "x"),
			`graphql: cannot decode argument "panicky": string into unit_test.panickyScanner: scanner panicked`},
		{"path", one("nested", one("codes", []interface{}{"AB-1", "bad"})),
			`graphql: cannot decode argument "nested.codes[1]": string into unit_test.textCode: want PREFIX-NUMBER`},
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
	if err == nil || !strings.Contains(err.Error(), `cannot decode argument "list": []interface {} into unit_test.csvList: want bytes`) {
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
	want := `graphql: cannot decode argument "codes[1]": string into unit_test.textCode: want PREFIX-NUMBER`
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
	if err == nil || !strings.Contains(err.Error(), `cannot decode argument "list[0]": string into unit_test.delegatingItem`) {
		t.Errorf("got %v, want the item's rejection", err)
	}
	got, err := graphql.ArgsAs[args](decodeParams(map[string]interface{}{"list": []interface{}{1}}))
	if err != nil || !reflect.DeepEqual(got.List, delegatingList{{N: 1}}) {
		t.Errorf("got %+v, %v", got.List, err)
	}
}

type OpAddress struct {
	Street string `gql:"input"`
	City   string `gql:"input"`
}

type OpLine struct {
	Product string `gql:"input"`
}

type OpOrder struct {
	ID       string         `gql:"key"`
	Customer string         `gql:"create"`
	Status   string         `gql:"update"`
	Note     *string        `gql:"input"`
	Email    string         `gql:"create!;update?"`
	Address  *OpAddress     `gql:"input"`
	Tags     []string       `gql:"input"`
	Lines    []OpLine       `gql:"input"`
	Created  string         // in no operation's input
	Billing  OpBillingInput `gql:"update?"`
}

// OpBillingInput ends with Input already.
type OpBillingInput struct {
	Line string `gql:"input"`
}

func TestArgsAsGiven_SDLNullDefault(t *testing.T) {
	type filter struct {
		Note *string `graphql:"note"`
	}
	type args struct {
		Name   *string `graphql:"name"`
		Filter filter  `graphql:"filter"`
	}
	var gotGiven graphql.Given
	schema, err := graphql.BuildSchema(`
		input Filter { note: String = null }
		type Query { update(name: String = null, filter: Filter = {}): Boolean }
	`, graphql.BuildSchemaOptions{
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
		Fields: map[string]map[string]graphql.SDLFieldResolver{"Query": {
			"update": {Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				_, given, err := graphql.ArgsAsGiven[args](p)
				if err != nil {
					return nil, err
				}
				gotGiven = given
				return true, nil
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Omitted SDL "= null" defaults must not be marked as given.
	res := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ update }`})
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if gotGiven.Has("Name") || gotGiven.Has("Filter") || gotGiven.Has("Filter.Note") {
		t.Fatalf("omitted SDL null defaults were marked as given: %+v", gotGiven)
	}

	// Explicit empty input object must mark Filter as given, but not its omitted "= null" field.
	res = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ update(filter: {}) }`})
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if gotGiven.Has("Name") || !gotGiven.Has("Filter") || gotGiven.Has("Filter.Note") {
		t.Fatalf("omitted SDL null input field default was marked as given: %+v", gotGiven)
	}

	// Explicitly supplied null values must be marked as given.
	res = graphql.Do(graphql.Params{Schema: schema, RequestString: `{ update(name: null, filter: { note: null }) }`})
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if !gotGiven.Has("Name") || !gotGiven.Has("Filter") || !gotGiven.Has("Filter.Note") {
		t.Fatalf("explicitly supplied null values were not marked as given: %+v", gotGiven)
	}
}

var errRejectedCode = errors.New("rejected code")

type rejectedCode struct{}

func (*rejectedCode) UnmarshalText([]byte) error { return errRejectedCode }

// The error of a value that several calls share has the position of each call
// and the cause of the one that found it.
func TestArgsAs_SharedErrorsOfEachCall(t *testing.T) {
	type node struct {
		Left, Right *node
		Codes       []rejectedCode
	}
	type args struct{ Tree *node }
	var tree *graphql.InputObject
	tree = graphql.NewInputObject(graphql.InputObjectConfig{Name: "Tree", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{"left": {Type: tree}, "right": {Type: tree}, "codes": {Type: graphql.NewList(graphql.String)}}
	})})
	var got []error
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Coercion: graphql.CoercionConfig{Mode: graphql.CoercionSpec},
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"tree": {Type: tree}}, Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				_, _, err := graphql.ArgsAsGiven[args](p)
				got = append(got, err)
				return 1, nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema:         schema,
		RequestString:  `query($t: Tree) { a: f(tree: {left: $t}) b: f(tree: {right: {left: $t}}) }`,
		VariableValues: map[string]interface{}{"t": map[string]interface{}{"codes": []interface{}{"x"}}},
	})
	want := []string{
		`graphql: cannot decode argument "tree.left.codes[0]": string into unit_test.rejectedCode: rejected code`,
		`graphql: cannot decode argument "tree.right.left.codes[0]": string into unit_test.rejectedCode: rejected code`,
	}
	if len(result.Errors) != 0 || len(got) != len(want) {
		t.Fatalf("got %v, %v", got, result.Errors)
	}
	for i, err := range got {
		if err == nil || err.Error() != want[i] || !errors.Is(err, errRejectedCode) {
			t.Errorf("got %v, want %s with its cause", err, want[i])
		}
	}
}
