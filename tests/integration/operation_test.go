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
