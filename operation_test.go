package graphql_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

// OpRows has a field for each row of the combinations of operation tokens.
type OpRows struct {
	InputReq      *string `gql:"input!"`
	InputOpt      string  `gql:"input?"`
	InputVal      string  `gql:"input"`
	InputPtr      *string `gql:"input"`
	CreateReq     *string `gql:"create!"`
	CreateOpt     string  `gql:"create?"`
	CreateVal     string  `gql:"create"`
	UpdateReq     *string `gql:"update!"`
	UpdateOpt     string  `gql:"update?"`
	UpdatePtr     *string `gql:"update"`
	Mixed         *string `gql:"create!;update?"`
	MixedBack     string  `gql:"create?;update!"`
	Key           string  `gql:"key"`
	KeyCreate     *string `gql:"key;create"`
	None          string
	OwnReq        *string `gql:"!"`
	OwnOpt        string  `gql:"?"`
	OwnWithToken  *string `gql:"!;input"`
	OwnWithSuffix string  `gql:"?;input!"`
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

func TestOperationInputs(t *testing.T) {
	create := map[string]string{
		"inputReq": "String!", "inputOpt": "String", "inputVal": "String!", "inputPtr": "String",
		"createReq": "String!", "createOpt": "String", "createVal": "String!",
		"mixed": "String!", "mixedBack": "String", "keyCreate": "String",
		"ownWithToken": "String", "ownWithSuffix": "String!",
	}
	update := map[string]string{
		"inputReq": "String!", "inputOpt": "String", "inputVal": "String!", "inputPtr": "String",
		"updateReq": "String!", "updateOpt": "String", "updatePtr": "String",
		"mixed": "String", "mixedBack": "String!", "key": "String!", "keyCreate": "String!",
		"ownWithToken": "String", "ownWithSuffix": "String!",
	}
	patch := map[string]string{}
	for name := range update {
		patch[name] = "String"
	}
	patch["key"], patch["keyCreate"] = "String!", "String!"

	for _, tt := range []struct {
		op   graphql.Operation
		name string
		want map[string]string
	}{
		{graphql.Create, "CreateOpRowsInput", create},
		{graphql.Update, "UpdateOpRowsInput", update},
		{graphql.Patch, "PatchOpRowsInput", patch},
	} {
		t.Run(tt.op.String(), func(t *testing.T) {
			reg := graphql.NewTypeRegistry()
			if got := argTypes(t, graphql.ArgsOf[OpRows](reg, tt.op)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("args\ngot  %v\nwant %v", got, tt.want)
			}
			input := graphql.InputOf[OpRows](reg, graphql.InputOfConfig{Operation: tt.op})
			if input.Name() != tt.name {
				t.Errorf("name %s, want %s", input.Name(), tt.name)
			}
			got := map[string]string{}
			for name, field := range inputFields(t, input) {
				got[name] = field.Type.String()
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("input\ngot  %v\nwant %v", got, tt.want)
			}
		})
	}

	// The field's own ! and ? set object types and inputs without an
	// operation; the tokens play no part there.
	reg := graphql.NewTypeRegistry()
	fields := ofFields(t, graphql.ObjectOf[OpRows](reg, graphql.ObjectOfConfig{}))
	for name, want := range map[string]string{"ownReq": "String!", "ownOpt": "String", "ownWithToken": "String!", "ownWithSuffix": "String", "inputReq": "String", "none": "String!"} {
		if got := fields[name].Type.String(); got != want {
			t.Errorf("output %s: %s, want %s", name, got, want)
		}
	}
	plain := argTypes(t, graphql.ArgsOf[OpRows](reg))
	if len(plain) != 19 || plain["inputReq"] != "String" || plain["ownWithToken"] != "String!" || plain["none"] != "String!" {
		t.Errorf("arguments without an operation: %v", plain)
	}
	if name := graphql.InputOf[OpRows](reg, graphql.InputOfConfig{}).Name(); name != "OpRowsInput" {
		t.Errorf("input without an operation: %s", name)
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

func TestOperationInputs_NestedAndNames(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[OpAddress](reg, graphql.InputOfConfig{Operation: graphql.Update, Name: "AddressChange"}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		op                graphql.Operation
		address, billing  string
		addressField, has string
	}{
		{graphql.Create, "CreateOpAddressInput", "", "street", "customer"},
		{graphql.Update, "AddressChange", "UpdateOpBillingInput", "city", "status"},
		{graphql.Patch, "PatchOpAddressInput", "PatchOpBillingInput", "street", "status"},
	} {
		fields := inputFields(t, graphql.InputOf[OpOrder](reg, graphql.InputOfConfig{Operation: tt.op}))
		address := fields["address"].Type.(*graphql.InputObject)
		if address.Name() != tt.address || inputFields(t, address)[tt.addressField] == nil {
			t.Errorf("%v: address %s", tt.op, address.Name())
		}
		if lines := fields["lines"].Type.String(); lines != "["+tt.op.String()+"OpLineInput!]" {
			t.Errorf("%v: lines %s", tt.op, lines)
		}
		if billing := fields["billing"]; tt.billing == "" && billing != nil ||
			tt.billing != "" && (billing == nil || graphql.GetNamed(billing.Type).String() != tt.billing) {
			t.Errorf("%v: billing %v", tt.op, billing)
		}
		if fields[tt.has] == nil || fields["created"] != nil {
			t.Errorf("%v: fields %v", tt.op, fields)
		}
	}
	if name := graphql.InputOf[OpAddress](reg, graphql.InputOfConfig{}).Name(); name != "OpAddressInput" {
		t.Errorf("without an operation: %s", name)
	}
	// Each operation is configured on its own.
	if err := graphql.ConfigureType[OpAddress](reg, graphql.InputOfConfig{Operation: graphql.Update, Name: "Again"}); err == nil ||
		!strings.Contains(err.Error(), "OpAddress as an update input is already configured") {
		t.Errorf("twice: %v", err)
	}
	if err := graphql.ConfigureType[OpLine](graphql.NewTypeRegistry(), graphql.InputOfConfig{Operation: graphql.Operation(9)}); err == nil ||
		!strings.Contains(err.Error(), "Operation(9) is not an operation") {
		t.Errorf("invalid operation: %v", err)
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
		{graphql.ArgsOf[OpModelOtherKey](reg, graphql.Update), "field Code of graphql_test.OpModelOtherKey has the key option, but KeyField reports other keys"},
		{graphql.ArgsOf[OpModelHookedUpdate](reg, graphql.Update), "field ID of graphql_test.OpModelHookedUpdate is a key by KeyField, so it is in update and patch inputs already"},
		{graphql.ArgsOf[OpModelHookedNoInput](reg, graphql.Patch), "field ID of graphql_test.OpModelHookedNoInput is a key by KeyField, which noinput leaves out of every input"},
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

type OpEmbeddedTokens struct {
	OpAddress `gql:"input"`
}

func TestOperationInputs_Errors(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	for _, tt := range []struct {
		input *graphql.InputObject
		want  string
	}{
		{graphql.InputOf[struct {
			X string `gql:"create*"`
		}](reg, graphql.InputOfConfig{Name: "UnknownSuffix", Operation: graphql.Create}), `gql tag option "create*" has an unknown suffix`},
		{graphql.InputOf[struct {
			X string `gql:"input!!"`
		}](reg, graphql.InputOfConfig{Name: "DoubleSuffix", Operation: graphql.Create}), `gql tag option "input!!" has an unknown suffix`},
		{graphql.InputOf[struct {
			X string `gql:"createx"`
		}](reg, graphql.InputOfConfig{Name: "UnknownToken", Operation: graphql.Create}), `unknown gql tag option "createx"`},
		{graphql.InputOf[struct {
			X string `gql:"key!"`
		}](reg, graphql.InputOfConfig{Name: "KeySuffix", Operation: graphql.Update}), "gql tag option key takes no suffix"},
		{graphql.InputOf[struct {
			X string `gql:"create;create?"`
		}](reg, graphql.InputOfConfig{Name: "Repeated", Operation: graphql.Create}), "gql tag has create more than once"},
		{graphql.InputOf[struct {
			X string `gql:"input;input!"`
		}](reg, graphql.InputOfConfig{Name: "RepeatedInput", Operation: graphql.Create}), "gql tag has input more than once"},
		{graphql.InputOf[struct {
			X string `gql:"input;create"`
		}](reg, graphql.InputOfConfig{Name: "InputCreate", Operation: graphql.Create}), "gql tag has input with create or update"},
		{graphql.InputOf[struct {
			X string `gql:"update;input"`
		}](reg, graphql.InputOfConfig{Name: "UpdateInput", Operation: graphql.Create}), "gql tag has input with create or update"},
		{graphql.InputOf[struct {
			X string `gql:"key;input"`
		}](reg, graphql.InputOfConfig{Name: "KeyInput", Operation: graphql.Update}), "gql tag has key with input or update"},
		{graphql.InputOf[struct {
			X string `gql:"key;update"`
		}](reg, graphql.InputOfConfig{Name: "KeyUpdate", Operation: graphql.Update}), "gql tag has key with input or update"},
		{graphql.InputOf[struct {
			X string `gql:"noinput;create"`
		}](reg, graphql.InputOfConfig{Name: "NoInputCreate", Operation: graphql.Create}), "gql tag has noinput with create"},
		{graphql.InputOf[struct {
			X string `gql:"key;noinput"`
		}](reg, graphql.InputOfConfig{Name: "NoInputKey", Operation: graphql.Update}), "gql tag has noinput with key"},
		{graphql.InputOf[OpEmbeddedTokens](reg, graphql.InputOfConfig{Operation: graphql.Create}), "field OpAddress of graphql_test.OpEmbeddedTokens embeds a struct whose fields are promoted"},
		{graphql.InputOf[struct {
			X string
		}](reg, graphql.InputOfConfig{Name: "NoToken", Operation: graphql.Create}), "has no field to derive"},
		{graphql.InputOf[OpLine](reg, graphql.InputOfConfig{Operation: -1}), "Operation(-1) is not an operation"},
	} {
		tt.input.Fields()
		if err := tt.input.Error(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want %q", tt.input.Name(), err, tt.want)
		}
	}
	// The errors of a tag apply to object types too.
	if err := graphql.ObjectOf[struct {
		X string `gql:"key;update"`
	}](reg, graphql.ObjectOfConfig{Name: "KeyUpdateObject"}).Error(); err == nil {
		t.Error("an object type must report the tag's error")
	}
	for name, args := range map[string]graphql.FieldConfigArgument{
		"two operations":     graphql.ArgsOf[OpLine](reg, graphql.Create, graphql.Update),
		"not an operation":   graphql.ArgsOf[OpLine](reg, graphql.Operation(4)),
		"not a struct":       graphql.ArgsOf[int](reg, graphql.Create),
		"no field to derive": graphql.ArgsOf[struct{ X string }](reg, graphql.Patch),
		"ready input":        readyArgs(),
		"refused input":      refusedArgs(),
	} {
		invalid := args["invalid"]
		if invalid == nil {
			t.Errorf("%s: %v", name, args)
			continue
		}
		invalid.Type.(*graphql.InputObject).Fields()
		if invalid.Type.Error() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func readyArgs() graphql.FieldConfigArgument {
	reg := graphql.NewTypeRegistry()
	ready := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Line", Fields: graphql.InputObjectConfigFieldMap{"product": {Type: graphql.String}}})
	graphql.ConfigureType[OpLine](reg, graphql.InputOfConfig{Operation: graphql.Create, Input: ready})
	if graphql.InputOf[OpLine](reg, graphql.InputOfConfig{Operation: graphql.Create}) != ready {
		panic("the ready input must be used")
	}
	return graphql.ArgsOf[OpLine](reg, graphql.Create)
}

func refusedArgs() graphql.FieldConfigArgument {
	reg := graphql.NewTypeRegistry()
	graphql.ArgsOf[OpLine](reg, graphql.Create)
	// Fields given after ArgsOf are refused, for that operation only.
	graphql.ConfigureType[OpLine](reg, graphql.InputOfConfig{Operation: graphql.Create, Omit: []string{"product"}})
	if graphql.InputOf[OpLine](reg, graphql.InputOfConfig{Operation: graphql.Patch}).Error() != nil {
		panic("another operation must not be refused")
	}
	return graphql.ArgsOf[OpLine](reg, graphql.Create)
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
