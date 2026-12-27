package integration_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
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
		item := tt.op
		if item == graphql.Patch {
			// A list is given as a whole.
			item = graphql.Update
		}
		if lines := fields["lines"].Type.String(); lines != "["+item.String()+"OpLineInput!]" {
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
		{graphql.InputOf[OpEmbeddedTokens](reg, graphql.InputOfConfig{Operation: graphql.Create}), "field OpAddress of integration_test.OpEmbeddedTokens embeds a struct whose fields are promoted"},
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
		"after Delete":       graphql.ArgsOf[OpLine](reg, graphql.Delete+1),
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

type WholePart struct {
	Name string `gql:"input"`
}

type WholeItem struct {
	SKU      string                `gql:"key"`
	Name     string                `gql:"input"`
	Qty      int                   `gql:"input;default:1"`
	Unit     string                `gql:"create;update?"`
	Note     *string               `gql:"input"`
	Discount graphql.Optional[int] `gql:"input"`
	Part     WholePart             `gql:"input"`
	Parts    []WholePart           `gql:"input"`
}

type WholeKey struct {
	Shop   string `gql:"input"`
	Number int    `gql:"input"`
}

type WholeModel struct {
	ID    WholeKey                       `gql:"key"`
	Title string                         `gql:"input"`
	Main  WholeItem                      `gql:"input"`
	Items []WholeItem                    `gql:"input"`
	More  graphql.Optional[[]*WholeItem] `gql:"input"`
}

// HookedModel has a struct key that only KeyField finds.
type HookedModel struct {
	ID    WholeKey
	Title string `gql:"input"`
}

// WholeTree is a type that has a list of its own.
type WholeTree struct {
	ID       int         `gql:"key"`
	Name     string      `gql:"input"`
	Parent   *WholeTree  `gql:"input"`
	Children []WholeTree `gql:"input"`
}

// In a patch, a value given as a whole, an item of a list or a struct key,
// has the input it has in an update; a nested input is a patch of its own.
func TestOperationInputs_PatchWholeValues(t *testing.T) {
	whole := map[string]string{
		"sku": "String!", "name": "String!", "qty": "Int!", "unit": "String", "note": "String",
		"discount": "Int", "part": "UpdateWholePartInput!", "parts": "[UpdateWholePartInput!]",
	}
	patched := map[string]string{
		"sku": "String!", "name": "String", "qty": "Int", "unit": "String", "note": "String",
		"discount": "Int", "part": "PatchWholePartInput", "parts": "[UpdateWholePartInput!]",
	}
	model := map[string]string{
		"id": "UpdateWholeKeyInput!", "title": "String", "main": "PatchWholeItemInput",
		"items": "[UpdateWholeItemInput!]", "more": "[UpdateWholeItemInput]",
	}
	types := func(input graphql.Type) map[string]string {
		got := map[string]string{}
		for name, field := range inputFields(t, graphql.GetNamed(input).(*graphql.InputObject)) {
			got[name] = field.Type.String()
		}
		return got
	}
	reg := graphql.NewTypeRegistry()
	args := graphql.ArgsOf[WholeModel](reg, graphql.Patch)
	if got := argTypes(t, args); !reflect.DeepEqual(got, model) {
		t.Errorf("args\ngot  %v\nwant %v", got, model)
	}
	if got := types(graphql.InputOf[WholeModel](reg, graphql.InputOfConfig{Operation: graphql.Patch})); !reflect.DeepEqual(got, model) {
		t.Errorf("input\ngot  %v\nwant %v", got, model)
	}
	if got := types(args["items"].Type); !reflect.DeepEqual(got, whole) {
		t.Errorf("item of a list\ngot  %v\nwant %v", got, whole)
	}
	if got := types(args["main"].Type); !reflect.DeepEqual(got, patched) {
		t.Errorf("nested input\ngot  %v\nwant %v", got, patched)
	}
	if got, want := types(args["id"].Type), map[string]string{"shop": "String!", "number": "Int!"}; !reflect.DeepEqual(got, want) {
		t.Errorf("struct key\ngot  %v\nwant %v", got, want)
	}

	hooked := graphql.NewTypeRegistry()
	hooked.KeyField = func(_ reflect.Type, field reflect.StructField) bool { return field.Name == "ID" }
	want := map[string]string{"id": "UpdateWholeKeyInput!", "title": "String"}
	if got := argTypes(t, graphql.ArgsOf[HookedModel](hooked, graphql.Patch)); !reflect.DeepEqual(got, want) {
		t.Errorf("args with KeyField\ngot  %v\nwant %v", got, want)
	}
	if got := types(graphql.InputOf[HookedModel](hooked, graphql.InputOfConfig{Operation: graphql.Patch})); !reflect.DeepEqual(got, want) {
		t.Errorf("input with KeyField\ngot  %v\nwant %v", got, want)
	}

	tree := argTypes(t, graphql.ArgsOf[WholeTree](graphql.NewTypeRegistry(), graphql.Patch))
	if want := map[string]string{"id": "Int!", "name": "String", "parent": "PatchWholeTreeInput", "children": "[UpdateWholeTreeInput!]"}; !reflect.DeepEqual(tree, want) {
		t.Errorf("recursive type\ngot  %v\nwant %v", tree, want)
	}
}

// RegisterMutations refuses a patch with a part of an item or of a struct
// key, and gives an item the defaults of the fields it leaves out.
func TestRegisterMutations_PatchWholeValues(t *testing.T) {
	var got WholeModel
	fields := graphql.Fields{}
	err := graphql.RegisterMutations(fields, graphql.NewTypeRegistry(), graphql.MutationsConfig[WholeModel]{
		Patch: graphql.OperationConfig[WholeModel, WholeModel]{
			Name: "patch",
			Handle: func(p graphql.OperationParams[WholeModel]) (WholeModel, error) {
				got = p.Input
				return p.Input, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"ok": {Type: graphql.Boolean}}}),
		Mutation: graphql.NewObject(graphql.ObjectConfig{Name: "Mutation", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	const key = `id: {shop: "s", number: 1}`
	for _, tc := range []struct{ args, wantErr string }{
		{key + `, items: [{sku: "a", name: "Lamp", part: {name: "p"}}]`, ""},
		{key + `, main: {sku: "a"}`, ""},
		{key + `, items: [{sku: "a", part: {name: "p"}}]`, `In field "name": Expected "String!", found null.`},
		{key + `, items: [{sku: "a", name: "Lamp", part: {}}]`, `In field "name": Expected "String!", found null.`},
		{`id: {shop: "s"}, title: "t"`, `In field "number": Expected "Int!", found null.`},
	} {
		got = WholeModel{}
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `mutation { patch(` + tc.args + `) { title } }`})
		if tc.wantErr != "" {
			if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, tc.wantErr) {
				t.Errorf("%s: errors %v, want %q", tc.args, result.Errors, tc.wantErr)
			}
			continue
		}
		if len(result.Errors) != 0 || got.ID != (WholeKey{Shop: "s", Number: 1}) {
			t.Errorf("%s: errors %v, input %+v", tc.args, result.Errors, got)
		}
		if strings.Contains(tc.args, "items:") && (len(got.Items) != 1 || got.Items[0].Name != "Lamp" || got.Items[0].Qty != 1) {
			t.Errorf("%s: items %+v, want one with the default qty, 1", tc.args, got.Items)
		}
	}
}
