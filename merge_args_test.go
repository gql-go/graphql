package graphql

import "testing"

// The copy keeps the fields that only the package sets, such as an explicit
// null default and how SDL deprecated the argument.
func TestMergeArgsKeepsUnexportedFields(t *testing.T) {
	arg := &ArgumentConfig{Type: Int, hasNullDefault: true, sdlDeprecation: sdlDeprecationKind(1)}
	args, err := MergeArgs(FieldConfigArgument{"a": arg})
	if err != nil {
		t.Fatal(err)
	}
	if got := args["a"]; got == arg || !got.hasNullDefault || got.sdlDeprecation != arg.sdlDeprecation {
		t.Errorf("copy = %+v", got)
	}
}
