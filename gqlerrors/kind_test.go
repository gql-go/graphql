package gqlerrors_test

import (
	"errors"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
)

func TestKind_IsRequestError(t *testing.T) {
	for kind, want := range map[gqlerrors.Kind]bool{
		gqlerrors.KindUnknown:    false,
		gqlerrors.KindSyntax:     true,
		gqlerrors.KindValidation: true,
		gqlerrors.KindOperation:  true,
		gqlerrors.KindVariables:  true,
		gqlerrors.KindResolver:   false,
		gqlerrors.KindPanic:      false,
		gqlerrors.KindExecution:  false,
		gqlerrors.KindContext:    false,
	} {
		if got := kind.IsRequestError(); got != want {
			t.Errorf("kind %d: got %v, want %v", kind, got, want)
		}
	}
}

func TestFormattedError_BuiltByHandHasNoKind(t *testing.T) {
	for _, err := range []gqlerrors.FormattedError{
		{Message: "literal"},
		gqlerrors.NewFormattedError("message"),
		gqlerrors.FormatError(errors.New("plain")),
		gqlerrors.FormatError(gqlerrors.NewError("located", nil, "", nil, nil, nil)),
	} {
		if err.Kind() != gqlerrors.KindUnknown || err.Rule() != "" {
			t.Errorf("%q has kind %d and rule %q", err.Message, err.Kind(), err.Rule())
		}
	}
}
