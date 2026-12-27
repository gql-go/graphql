package graphql

import (
	"errors"
	"testing"
)

var errRejectedCode = errors.New("rejected code")

type rejectedCode struct{}

func (*rejectedCode) UnmarshalText([]byte) error { return errRejectedCode }

// The error of a value that several calls share has the position of each call
// and the cause of the one that found it.
func TestArgsAs_SharedErrorsOfEachCall(t *testing.T) {
	type node struct {
		Left, Right *node
		Codes       []rejectedCode
		Count       int
	}
	type args struct{ Tree *node }
	var tree *InputObject
	tree = NewInputObject(InputObjectConfig{Name: "Tree", Fields: InputObjectConfigFieldMapThunk(func() InputObjectConfigFieldMap {
		return InputObjectConfigFieldMap{"left": {Type: tree}, "right": {Type: tree}, "codes": {Type: NewList(String)}, "count": {Type: Int}}
	})})
	var got []error
	schema, err := NewSchema(SchemaConfig{
		Coercion: CoercionConfig{Mode: CoercionSpec},
		Query: NewObject(ObjectConfig{Name: "Query", Fields: Fields{
			"f": {Type: Int, Args: FieldConfigArgument{"tree": {Type: tree}}, Resolve: func(p ResolveParams) (interface{}, error) {
				_, _, err := argsAsGiven[args](p, true)
				got = append(got, err)
				return 1, nil
			}},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		value map[string]interface{}
		want  []string
		cause error
	}{
		{
			value: map[string]interface{}{"codes": []interface{}{"x"}},
			want: []string{
				`graphql: cannot decode argument "tree.left.codes[0]": string into graphql.rejectedCode: rejected code`,
				`graphql: cannot decode argument "tree.right.left.codes[0]": string into graphql.rejectedCode: rejected code`,
			},
			cause: errRejectedCode,
		},
		{
			value: map[string]interface{}{"count": nil},
			want: []string{
				`graphql: argument tree.left.count cannot be null: field Tree.Left.Count of type int has no null`,
				`graphql: argument tree.right.left.count cannot be null: field Tree.Right.Left.Count of type int has no null`,
			},
		},
	} {
		got = nil
		result := Do(Params{
			Schema:         schema,
			RequestString:  `query($t: Tree) { a: f(tree: {left: $t}) b: f(tree: {right: {left: $t}}) }`,
			VariableValues: map[string]interface{}{"t": c.value},
		})
		if len(result.Errors) != 0 || len(got) != len(c.want) {
			t.Fatalf("got %v, %v", got, result.Errors)
		}
		for i, err := range got {
			if err == nil || err.Error() != c.want[i] {
				t.Errorf("got %v, want %s", err, c.want[i])
			}
			if c.cause != nil && !errors.Is(err, c.cause) {
				t.Errorf("the cause of %v is not kept", err)
			}
		}
	}
}
