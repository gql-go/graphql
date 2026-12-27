package graphql

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/internal/errkind"
)

// ClientError is an error with a message meant for clients, which MaskErrors
// shows in place of Error. An empty message is not shown.
type ClientError interface {
	error
	ClientMessage() string
}

// NewClientError returns a ClientError with the given message.
func NewClientError(message string) error {
	return &clientError{err: errors.New(message), message: message}
}

// WrapClientError returns a ClientError that wraps err and shows message to
// clients in its place. It returns nil when err is nil.
func WrapClientError(err error, message string) error {
	if err == nil {
		return nil
	}
	return &clientError{err: err, message: message}
}

type clientError struct {
	err     error
	message string
}

func (e *clientError) Error() string { return e.err.Error() }

func (e *clientError) Unwrap() error { return e.err }

func (e *clientError) ClientMessage() string { return e.message }

// clientMessage returns the message that err has for clients. The methods of
// the application's errors that panic have none.
func clientMessage(err error) (message string, ok bool) {
	defer func() {
		if recover() != nil {
			message, ok = "", false
		}
	}()
	var client ClientError
	if !errors.As(err, &client) {
		return "", false
	}
	message = client.ClientMessage()
	return message, message != ""
}

// MaskErrorsConfig configures MaskErrors.
type MaskErrorsConfig struct {
	// Message replaces the message of a hidden error. Empty means
	// "Internal server error".
	Message string

	// PanicsOnly hides only what comes from panics, those of extension hooks
	// included, and errors of unknown origin, such as one that an extension
	// built by hand. It leaves every other error as it is.
	PanicsOnly bool

	// Hidden, when set, receives each error before it is hidden, for example
	// to log it. A panic in it is ignored. It may run concurrently for
	// different requests.
	Hidden func(ctx context.Context, err gqlerrors.FormattedError)
}

// MaskErrors returns a presenter that hides from clients the errors not meant
// for them: those that a resolver returns, panics and errors of extension hooks,
// unless a ClientError gives the message to show, and those of the library that
// may carry a value from a resolver. Errors about the client's request keep
// their message, without the text of a panic in it. A hidden error keeps its
// Path and Locations, loses its Extensions, and its Cause stays reachable; one
// that only loses the text of a panic loses its Extensions too. Run it before
// other presenters: the error of a ClientError keeps its Extensions, with what
// an earlier presenter put there.
func MaskErrors(config MaskErrorsConfig) ErrorPresenter {
	if config.Message == "" {
		config.Message = "Internal server error"
	}
	return func(ctx context.Context, err gqlerrors.FormattedError) gqlerrors.FormattedError {
		kind := err.Kind()
		// The errors of extension hooks, which are always panics, have no kind.
		panicked := kind == gqlerrors.KindPanic || kind == gqlerrors.KindUnknown
		if panicked || !config.PanicsOnly {
			if message, ok := clientMessage(err.Cause()); ok {
				err.Message = message
				return err
			}
		}
		mask := errkind.MaskOf(&err)
		if len(mask.Panics) > 0 {
			message, hides := withoutPanics(mask)
			if hides {
				config.hide(ctx, err)
			}
			if message != err.Message {
				// A presenter that ran before may have copied the message there.
				err.Extensions = nil
			}
			err.Message = message
			return err
		}
		shown := config.PanicsOnly || kind.IsRequestError() || kind == gqlerrors.KindContext ||
			kind == gqlerrors.KindExecution && !mask.Opaque
		if shown && !panicked {
			return err
		}
		config.hide(ctx, err)
		err.Message = config.Message
		err.Extensions = nil
		return err
	}
}

// withoutPanics returns the message of mask with the client message of each
// panic in place of its text, and whether a panic had none.
func withoutPanics(mask errkind.Mask) (message string, hides bool) {
	lines := slices.Clone(mask.Lines)
	for _, p := range mask.Panics {
		if message, ok := clientMessage(p.Err); ok {
			lines[p.Line] = p.Text + "; " + message
			continue
		}
		lines[p.Line] = p.Text + "."
		hides = true
	}
	return strings.Join(lines, "\n"), hides
}

// hide calls Hidden. A panic in it must not reach presentError, which would
// then keep the message.
func (c *MaskErrorsConfig) hide(ctx context.Context, err gqlerrors.FormattedError) {
	if c.Hidden == nil {
		return
	}
	defer func() { _ = recover() }()
	c.Hidden(ctx, err)
}
