package graphql

import (
	"context"
	"reflect"
	"runtime"
	"runtime/debug"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
)

// PanicHandler is told about a panic of the application's code during the
// execution of a request, for logging or crash reporting: in a resolver, a
// batch resolver, a Subscribe function, the fetch function of a loader, field
// middleware, ResolveType, IsTypeOf or a scalar. The panic still becomes an
// error of the result. The hooks of extensions and a ParseLiteral that panics
// in validation are not reported.
//
// It is called once for each panic, in a goroutine that the execution waits
// for. It may run concurrently, and after the call returned for a resolver whose
// result was discarded, unless WaitForResolvers is set. A panic in it, or
// runtime.Goexit, is ignored.
type PanicHandler func(ctx context.Context, p PanicInfo)

// PanicInfo describes a panic to a PanicHandler.
type PanicInfo struct {
	// Value is what the code panicked with. The error of the result is made
	// from it, so a handler must not change what it points to.
	Value interface{}

	// Stack is the stack of the goroutine that panicked, as debug.Stack
	// formats it.
	Stack []byte

	// Path is the response path of the field. It is that of the first field
	// for a batch resolver or a fetch function, and nil outside a field, as
	// for the ParseValue of a variable before the fields run.
	Path []interface{}
}

func (gq *Schema) panicHandler() PanicHandler {
	if gq.options == nil || gq.options.panicHandler == nil {
		return nil
	}
	return *gq.options.panicHandler
}

// reportPanic is the function reportPanic with the handler of the execution.
func (eCtx *executionContext) reportPanic(ctx context.Context, r interface{}, path *ResponsePath) interface{} {
	return reportPanic(ctx, eCtx.panicHandler, r, path)
}

// reportPanic tells handler, when there is one, about r, which the deferred
// function that calls it recovered. It returns what to go on with: r marked as
// reported, for the functions above that recover it too.
func reportPanic(ctx context.Context, handler PanicHandler, r interface{}, path *ResponsePath) interface{} {
	if handler == nil {
		return r
	}
	switch r.(type) {
	case raised, errPlanTooDeep, errTooManySelections:
		return r
	}
	if !raisedAgain() {
		if ctx == nil {
			ctx = context.Background()
		}
		info := PanicInfo{Value: r, Stack: debug.Stack(), Path: path.AsArray()}
		done := make(chan struct{})
		// In a goroutine of its own, since runtime.Goexit, as t.Fatal in a
		// test, would end this one before the execution has its result.
		go func() {
			defer close(done)
			defer func() { _ = recover() }()
			handler(ctx, info)
		}()
		<-done
	}
	return raised{value: r, kind: gqlerrors.KindPanic}
}

// panicReport is where a panic is reported: to handler, if not nil, as one of
// the field at path, with its context. nodes are those of the field, for an
// error that is not located.
type panicReport struct {
	handler PanicHandler
	ctx     context.Context
	path    *ResponsePath
	nodes   []ast.Node
}

// at returns p with the context and the path of the field below that failed
// with r, if any.
func (p panicReport) at(r interface{}) panicReport {
	if failed, ok := r.(raised); ok && failed.path != nil {
		p.ctx, p.path = failed.ctx, failed.path
	}
	return p
}

func (p panicReport) of(r interface{}) interface{} {
	return reportPanic(p.ctx, p.handler, r, p.path)
}

// raiseAgain panics with the value of a panic already reported, on its way
// through the code of a resolver, which may recover it and must not see a
// value of this package.
//
//go:noinline
func raiseAgain(value interface{}) {
	panic(value)
}

var raiseAgainEntry = reflect.ValueOf(raiseAgain).Pointer()

// raisedAgain reports whether the panic being recovered is one of raiseAgain.
func raisedAgain() bool {
	var pcs [32]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	// The function that panicked is the one that called the runtime's.
	for panicked := false; ; {
		frame, more := frames.Next()
		if panicked || !more {
			return panicked && frame.Entry == raiseAgainEntry
		}
		panicked = frame.Function == "runtime.gopanic"
	}
}
