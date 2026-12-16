package gqlerrors_test

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
)

var errTooBig = fmt.Errorf("%w: too big", gqlerrors.ErrLimit)

func TestLimitIs(t *testing.T) {
	located := gqlerrors.NewError("too big", nil, "", nil, nil, errTooBig)
	for name, err := range map[string]error{
		"*Error":                  located,
		"FormattedError":          gqlerrors.FormatError(located),
		"FormatError of an Error": gqlerrors.FormatError(*located),
		"FormatError of an error": gqlerrors.FormatError(errTooBig),
		"nested":                  gqlerrors.FormatError(gqlerrors.NewError("outer", nil, "", nil, nil, gqlerrors.FormatError(located))),
	} {
		if !errors.Is(err, errTooBig) || !errors.Is(err, gqlerrors.ErrLimit) {
			t.Errorf("%s does not match its limit", name)
		}
	}
}

// TestLimitIsOtherErrors checks that errors.Is matches errors other than
// limits on the gqlerrors types as it did before they had an Is method: by
// equality only.
func TestLimitIsOtherErrors(t *testing.T) {
	located := gqlerrors.NewError("eof", nil, "", nil, nil, io.EOF)
	formatted := gqlerrors.FormatError(located)
	for name, err := range map[string]error{"*Error": located, "FormattedError": formatted} {
		if errors.Is(err, io.EOF) || errors.Is(err, gqlerrors.ErrLimit) {
			t.Errorf("%s matches its cause", name)
		}
	}
	if !errors.Is(located, located) {
		t.Error("an *Error does not match itself")
	}
	if errors.Is(gqlerrors.NewError("none", nil, "", nil, nil, nil), gqlerrors.ErrLimit) || errors.Is(gqlerrors.NewFormattedError("none"), gqlerrors.ErrLimit) || errors.Is(gqlerrors.FormattedError{}, gqlerrors.ErrLimit) {
		t.Error("an error without a cause matches ErrLimit")
	}
	var nilError *gqlerrors.Error
	if nilError.Is(gqlerrors.ErrLimit) {
		t.Error("a nil *Error matches ErrLimit")
	}
}
