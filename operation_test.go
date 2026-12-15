package graphql_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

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
