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
