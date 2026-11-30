package gqlerrors_test

import (
	"errors"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
)

type sampleError struct {
	detail string
}

func (e *sampleError) Error() string {
	return e.detail
}

func TestFormattedErrorUnwrap(t *testing.T) {
	if err := (gqlerrors.FormattedError{Message: "plain"}).Unwrap(); err != nil {
		t.Fatalf("expected nil unwrap, got: %v", err)
	}

	sentinel := errors.New("root cause")
	custom := &sampleError{detail: "custom cause"}
	gqlErr := gqlerrors.NewError(custom.Error(), nil, "", nil, nil, custom)

	formattedSentinel := gqlerrors.FormatError(sentinel)
	if !errors.Is(formattedSentinel, sentinel) {
		t.Fatalf("expected errors.Is to match sentinel error")
	}

	formattedGQL := gqlerrors.FormatError(gqlErr)
	if !errors.Is(formattedGQL, custom) {
		t.Fatalf("expected errors.Is to match underlying custom error")
	}

	var gotSample *sampleError
	if !errors.As(formattedGQL, &gotSample) || gotSample.detail != "custom cause" {
		t.Fatalf("expected errors.As to match *sampleError, got: %+v", gotSample)
	}
}

func TestErrorUnwrap(t *testing.T) {
	if err := (gqlerrors.Error{Message: "no original"}).Unwrap(); err != nil {
		t.Fatalf("expected nil unwrap, got: %v", err)
	}

	sentinel := errors.New("underlying")
	gqlErr := gqlerrors.NewError(sentinel.Error(), nil, "", nil, nil, sentinel)
	if !errors.Is(gqlErr, sentinel) {
		t.Fatalf("expected errors.Is to match underlying sentinel error")
	}
}
