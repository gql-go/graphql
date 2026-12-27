package unit_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

func TestClientError(t *testing.T) {
	cause := errors.New("cause")
	if graphql.WrapClientError(nil, "message") != nil {
		t.Error("a nil error got a client message")
	}
	for name, c := range map[string]struct {
		err           error
		text, message string
	}{
		"new":  {graphql.NewClientError("not found"), "not found", "not found"},
		"wrap": {graphql.WrapClientError(cause, "try again"), "cause", "try again"},
	} {
		var client graphql.ClientError
		if !errors.As(fmt.Errorf("outside: %w", c.err), &client) || client.ClientMessage() != c.message || c.err.Error() != c.text {
			t.Errorf("%s: got %q, want the text %q and the message %q", name, c.err, c.text, c.message)
		}
	}
	if !errors.Is(graphql.WrapClientError(cause, "try again"), cause) {
		t.Error("WrapClientError does not wrap")
	}
}

type badClientError struct{}

func (badClientError) Error() string { return "secret" }

func (badClientError) ClientMessage() string { panic("client message") }

// Errors that no request produced, and how the presenter treats what the
// application's functions do.
func TestMaskErrors_ByHand(t *testing.T) {
	path := []interface{}{"a", 1}
	byHand := gqlerrors.FormattedError{Message: "secret", Path: path, Extensions: map[string]interface{}{"code": "A"}}
	var logged []string
	log := func(_ context.Context, err gqlerrors.FormattedError) { logged = append(logged, err.Message) }
	for name, c := range map[string]struct {
		config graphql.MaskErrorsConfig
		err    gqlerrors.FormattedError
		want   string
		logged int
	}{
		"unknown":              {graphql.MaskErrorsConfig{Hidden: log}, byHand, "Internal server error", 1},
		"with a message":       {graphql.MaskErrorsConfig{Message: "failed"}, byHand, "failed", 0},
		"panics only":          {graphql.MaskErrorsConfig{PanicsOnly: true, Hidden: log}, byHand, "Internal server error", 1},
		"panics only, marked":  {graphql.MaskErrorsConfig{PanicsOnly: true}, gqlerrors.FormatError(graphql.NewClientError("shown")), "shown", 0},
		"marked":               {graphql.MaskErrorsConfig{Hidden: log}, gqlerrors.FormatError(graphql.WrapClientError(errors.New("secret"), "shown")), "shown", 0},
		"empty client message": {graphql.MaskErrorsConfig{}, gqlerrors.FormatError(graphql.WrapClientError(errors.New("secret"), "")), "Internal server error", 0},
		"message that panics":  {graphql.MaskErrorsConfig{}, gqlerrors.FormatError(badClientError{}), "Internal server error", 0},
		"hidden that panics":   {graphql.MaskErrorsConfig{Hidden: func(context.Context, gqlerrors.FormattedError) { panic("log") }}, byHand, "Internal server error", 0},
	} {
		logged = nil
		got := graphql.MaskErrors(c.config)(context.Background(), c.err)
		if got.Message != c.want || len(logged) != c.logged || !reflect.DeepEqual(got.Path, c.err.Path) {
			t.Errorf("%s: got %+v, logged %q; want %q", name, got, logged, c.want)
		}
		if hidden := c.want == "Internal server error" || c.want == "failed"; hidden && got.Extensions != nil {
			t.Errorf("%s: a hidden error kept the extensions %v", name, got.Extensions)
		}
		if got.Cause() != c.err.Cause() {
			t.Errorf("%s: the error lost its cause", name)
		}
	}
}
