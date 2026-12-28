package graphql

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
)

type (
	// ParseFinishFunc is called when the parse of the query is done
	ParseFinishFunc func(error)
	// parseFinishFuncHandler handles the call of all the ParseFinishFuncs from the extenisons
	parseFinishFuncHandler func(error) []gqlerrors.FormattedError

	// ValidationFinishFunc is called when the Validation of the query is finished
	ValidationFinishFunc func([]gqlerrors.FormattedError)
	// validationFinishFuncHandler responsible for the call of all the ValidationFinishFuncs
	validationFinishFuncHandler func([]gqlerrors.FormattedError) []gqlerrors.FormattedError

	// ExecutionFinishFunc is called when the execution is done
	ExecutionFinishFunc func(*Result)
	// executionFinishFuncHandler calls all the ExecutionFinishFuncs from each extension
	executionFinishFuncHandler func(*Result) []gqlerrors.FormattedError

	// ResolveFieldFinishFunc is called with the result of the ResolveFn and the error it returned
	ResolveFieldFinishFunc func(interface{}, error)
	// resolveFieldFinishFuncHandler calls the resolveFieldFinishFns for all the extensions
	resolveFieldFinishFuncHandler func(interface{}, error) []gqlerrors.FormattedError
)

// Extension is an interface for extensions in graphql
type Extension interface {
	// Init is used to help you initialize the extension
	Init(context.Context, *Params) context.Context

	// Name returns the name of the extension (make sure it's custom)
	Name() string

	// ParseDidStart is being called before starting the parse
	ParseDidStart(context.Context) (context.Context, ParseFinishFunc)

	// ValidationDidStart is called just before the validation begins
	ValidationDidStart(context.Context) (context.Context, ValidationFinishFunc)

	// ExecutionDidStart notifies about the start of the execution
	ExecutionDidStart(context.Context) (context.Context, ExecutionFinishFunc)

	// ResolveFieldDidStart notifies about the start of the resolving of a field
	ResolveFieldDidStart(context.Context, *ResolveInfo) (context.Context, ResolveFieldFinishFunc)

	// HasResult returns if the extension wants to add data to the result
	HasResult() bool

	// GetResult returns the data that the extension wants to add to the result
	GetResult(context.Context) interface{}
}

// OperationExtension is implemented by an Extension that needs the operation
// of a request, such as to name a span after it, or that has work to do in the
// fields of some requests only.
type OperationExtension interface {
	Extension

	// OperationDidStart is called right before the ExecutionDidStart of the
	// extension, which receives the context it returns; a nil one is ignored.
	// It runs for each execution: also for a plan served by a PlanCache, and for
	// each event of a subscription. A panic in it stops the request, as one in
	// ExecutionDidStart does.
	OperationDidStart(context.Context, OperationInfo) (context.Context, OperationHooks)
}

// OperationInfo describes the operation that an execution runs.
type OperationInfo struct {
	// Type is "query", "mutation" or "subscription".
	Type string

	// Name is the name of the operation, empty for an anonymous one. The client
	// chooses it.
	Name string

	// Definition is the operation in the document, as ResolveInfo.Operation has
	// it. Other requests may share it: do not change it.
	Definition *ast.OperationDefinition
}

// OperationHooks chooses the hooks that an OperationExtension gets in one
// execution. The zero value keeps them all.
type OperationHooks struct {
	// SkipFields leaves out the ResolveFieldDidStart of the extension. When every
	// extension skips it, the fields cost what they do without extensions.
	SkipFields bool
}

// BatchKind is what a call that resolves many fields at once belongs to.
type BatchKind int

const (
	// BatchField is a call of a Field.BatchResolve.
	BatchField BatchKind = iota
	// BatchLoader is a call of the fetch function of a Loader.
	BatchLoader
)

// BatchInfo describes a call that resolves many fields at once.
type BatchInfo struct {
	Kind BatchKind

	// Name is the field of a batch resolver, as "Type.field", or the
	// LoaderConfig.Name of a loader, which may be empty.
	Name string

	// Size is the number of calls the batch resolver receives, or of keys the
	// fetch function does.
	Size int
}

// BatchFinishFunc is called when a batch resolver or a fetch function has
// returned, with the number of its calls or keys that failed and the error of
// the first of them, nil when none did. After a panic all of them failed, and
// the error is a gqlerrors.FormattedError of the kind gqlerrors.KindPanic.
type BatchFinishFunc func(failed int, err error)

// BatchExtension is implemented by an Extension that observes the calls that
// resolve many fields at once: those of a Field.BatchResolve and the fetches
// of a Loader, one for each part when MaxBatch splits a batch.
type BatchExtension interface {
	Extension

	// BatchDidStart is called right before such a call, on its goroutine: for
	// concurrent batches, it runs concurrently. The context is that of the first
	// call, or of the first Load, of the batch. The fetch function receives the
	// one that it returns. The calls of a batch resolver may have several parents,
	// so each keeps its own, deadline included, with the values that the hook
	// added or replaced. A nil context is ignored. A panic in the hook, or in the
	// function it returns, adds an error to the result, unless the failure of
	// another field discarded all that the call resolved and WaitForResolvers is
	// not set.
	BatchDidStart(context.Context, BatchInfo) (context.Context, BatchFinishFunc)
}

// handleExtensionsInits handles all the init functions for all the extensions in the schema
func handleExtensionsInits(p *Params) gqlerrors.FormattedErrors {
	errs := gqlerrors.FormattedErrors{}
	for _, ext := range p.Schema.extensions {
		func() {
			// catch panic from an extension init fn
			defer func() {
				if r := recover(); r != nil {
					errs = append(errs, gqlerrors.FormatError(fmt.Errorf("%s.Init: %v", ext.Name(), r)))
				}
			}()
			// update context
			p.Context = ext.Init(p.Context, p)
		}()
	}
	return errs
}

// The finish handlers of a schema without extensions, which have nothing to
// call and report no errors.
func noParseFinish(error) []gqlerrors.FormattedError                           { return nil }
func noValidationFinish([]gqlerrors.FormattedError) []gqlerrors.FormattedError { return nil }
func noExecutionFinish(*Result) []gqlerrors.FormattedError                     { return nil }

// handleExtensionsParseDidStart runs the ParseDidStart functions for each extension
func handleExtensionsParseDidStart(p *Params) ([]gqlerrors.FormattedError, parseFinishFuncHandler) {
	if len(p.Schema.extensions) == 0 {
		return nil, noParseFinish
	}
	fs := map[string]ParseFinishFunc{}
	errs := gqlerrors.FormattedErrors{}
	for _, ext := range p.Schema.extensions {
		var (
			ctx      context.Context
			finishFn ParseFinishFunc
		)
		// catch panic from an extension's parseDidStart functions
		func() {
			defer func() {
				if r := recover(); r != nil {
					errs = append(errs, gqlerrors.FormatError(fmt.Errorf("%s.ParseDidStart: %v", ext.Name(), r)))
				}
			}()
			ctx, finishFn = ext.ParseDidStart(p.Context)
			// update context
			p.Context = ctx
			fs[ext.Name()] = finishFn
		}()
	}
	return errs, func(err error) []gqlerrors.FormattedError {
		errs := gqlerrors.FormattedErrors{}
		for name, fn := range fs {
			func() {
				// catch panic from a finishFn
				defer func() {
					if r := recover(); r != nil {
						errs = append(errs, gqlerrors.FormatError(fmt.Errorf("%s.ParseFinishFunc: %v", name, r)))
					}
				}()
				fn(err)
			}()
		}
		return errs
	}
}

// handleExtensionsValidationDidStart notifies the extensions about the start of the validation process
func handleExtensionsValidationDidStart(p *Params) ([]gqlerrors.FormattedError, validationFinishFuncHandler) {
	if len(p.Schema.extensions) == 0 {
		return nil, noValidationFinish
	}
	fs := map[string]ValidationFinishFunc{}
	errs := gqlerrors.FormattedErrors{}
	for _, ext := range p.Schema.extensions {
		var (
			ctx      context.Context
			finishFn ValidationFinishFunc
		)
		// catch panic from an extension's validationDidStart function
		func() {
			defer func() {
				if r := recover(); r != nil {
					errs = append(errs, gqlerrors.FormatError(fmt.Errorf("%s.ValidationDidStart: %v", ext.Name(), r)))
				}
			}()
			ctx, finishFn = ext.ValidationDidStart(p.Context)
			// update context
			p.Context = ctx
			fs[ext.Name()] = finishFn
		}()
	}
	return errs, func(errs []gqlerrors.FormattedError) []gqlerrors.FormattedError {
		extErrs := gqlerrors.FormattedErrors{}
		for name, finishFn := range fs {
			func() {
				// catch panic from a finishFn
				defer func() {
					if r := recover(); r != nil {
						extErrs = append(extErrs, gqlerrors.FormatError(fmt.Errorf("%s.ValidationFinishFunc: %v", name, r)))
					}
				}()
				finishFn(errs)
			}()
		}
		return extErrs
	}
}

// handleExecutionDidStart handles the ExecutionDidStart functions, and before
// each the OperationDidStart of an extension that has one. It sets in p the
// extensions whose field and batch hooks run in this execution.
func handleExtensionsExecutionDidStart(p *ExecuteParams, operation *ast.OperationDefinition) ([]gqlerrors.FormattedError, executionFinishFuncHandler) {
	if len(p.Schema.extensions) == 0 {
		return nil, noExecutionFinish
	}
	fs := map[string]ExecutionFinishFunc{}
	errs := gqlerrors.FormattedErrors{}
	p.fieldExtensions = p.Schema.extensions
	skipped := false
	for i, ext := range p.Schema.extensions {
		skip := false
		if ext, ok := ext.(OperationExtension); ok {
			var extErrs []gqlerrors.FormattedError
			if skip, extErrs = operationDidStart(ext, p, operation); len(extErrs) != 0 {
				errs = append(errs, extErrs...)
				continue
			}
		}
		switch {
		case skip && !skipped:
			skipped = true
			p.fieldExtensions = append([]Extension(nil), p.Schema.extensions[:i]...)
		case !skip && skipped:
			p.fieldExtensions = append(p.fieldExtensions, ext)
		}
		if ext, ok := ext.(BatchExtension); ok {
			p.batchExtensions = append(p.batchExtensions, ext)
		}

		var (
			ctx      context.Context
			finishFn ExecutionFinishFunc
		)
		// catch panic from an extension's executionDidStart function
		func() {
			defer func() {
				if r := recover(); r != nil {
					errs = append(errs, gqlerrors.FormatError(fmt.Errorf("%s.ExecutionDidStart: %v", ext.Name(), r)))
				}
			}()
			ctx, finishFn = ext.ExecutionDidStart(p.Context)
			// update context
			p.Context = ctx
			fs[ext.Name()] = finishFn
		}()
	}
	return errs, func(result *Result) []gqlerrors.FormattedError {
		extErrs := gqlerrors.FormattedErrors{}
		for name, finishFn := range fs {
			func() {
				// catch panic from a finishFn
				defer func() {
					if r := recover(); r != nil {
						extErrs = append(extErrs, gqlerrors.FormatError(fmt.Errorf("%s.ExecutionFinishFunc: %v", name, r)))
					}
				}()
				finishFn(result)
			}()
		}
		return extErrs
	}
}

// operationDidStart calls the OperationDidStart of ext and reports whether the
// field hooks of ext are left out of the execution.
func operationDidStart(ext OperationExtension, p *ExecuteParams, operation *ast.OperationDefinition) (skipFields bool, errs []gqlerrors.FormattedError) {
	defer func() {
		if r := recover(); r != nil {
			errs = []gqlerrors.FormattedError{gqlerrors.FormatError(fmt.Errorf("%s.OperationDidStart: %v", ext.Name(), r))}
		}
	}()
	info := OperationInfo{Type: operation.Operation, Definition: operation}
	if operation.Name != nil {
		info.Name = operation.Name.Value
	}
	ctx, hooks := ext.OperationDidStart(p.Context, info)
	if ctx != nil {
		p.Context = ctx
	}
	return hooks.SkipFields, nil
}

// handleResolveFieldDidStart notifies exts about the start of a resolve function.
func handleExtensionsResolveFieldDidStart(exts []Extension, p *executionContext, i *ResolveInfo) ([]gqlerrors.FormattedError, resolveFieldFinishFuncHandler) {
	type startedField struct {
		ext    Extension
		finish ResolveFieldFinishFunc
	}
	fs := make([]startedField, 0, len(exts))
	errs := gqlerrors.FormattedErrors{}
	for _, ext := range exts {
		// catch panic from an extension's resolveFieldDidStart function
		func() {
			defer func() {
				if r := recover(); r != nil {
					errs = append(errs, gqlerrors.FormatError(fmt.Errorf("%s.ResolveFieldDidStart: %v", ext.Name(), r)))
				}
			}()
			ctx, finishFn := ext.ResolveFieldDidStart(p.Context, i)
			// update context
			p.Context = ctx
			fs = append(fs, startedField{ext: ext, finish: finishFn})
		}()
	}
	return errs, func(val interface{}, err error) []gqlerrors.FormattedError {
		extErrs := gqlerrors.FormattedErrors{}
		for _, started := range fs {
			func() {
				// catch panic from a finishFn
				defer func() {
					if r := recover(); r != nil {
						extErrs = append(extErrs, gqlerrors.FormatError(fmt.Errorf("%s.ResolveFieldFinishFunc: %v", started.ext.Name(), r)))
					}
				}()
				started.finish(val, err)
			}()
		}
		return extErrs
	}
}

// finishField calls finish, the finish hooks of a field, and keeps their errors.
func (eCtx *executionContext) finishField(finish resolveFieldFinishFuncHandler, value interface{}, err error) {
	if extErrs := finish(value, err); len(extErrs) != 0 {
		eCtx.Errors = append(eCtx.Errors, extErrs...)
	}
}

// hookFailure returns the error that a finish hook receives when the code it
// observes panicked with r, or, for a nil r, ended its goroutine.
func hookFailure(r interface{}) (failure error) {
	// The Error method of what it panicked with may panic too, and a batch has
	// no caller that recovers it.
	defer func() {
		if recover() != nil {
			failure = formatKind(errors.New("graphql: the resolver panicked with an error that panics"), gqlerrors.KindPanic)
		}
	}()
	if r == nil {
		return errResolverExited
	}
	value, kind := failureOf(r)
	err, ok := value.(error)
	if !ok {
		err = fmt.Errorf("%v", value)
	}
	// The error of the context, which the executor raises formatted.
	if formatted, ok := err.(gqlerrors.FormattedError); ok && kind == gqlerrors.KindContext && formatted.OriginalError() != nil {
		return formatted.OriginalError()
	}
	return formatKind(err, kind)
}

// handleExtensionsBatchDidStart notifies the extensions of eCtx about the start
// of a batch. It returns the context that they left and the function to call with
// the results, which returns the errors of the hooks.
func handleExtensionsBatchDidStart(exts []BatchExtension, ctx context.Context, info BatchInfo) (_ context.Context, finish func([]resolved) []gqlerrors.FormattedError) {
	type startedBatch struct {
		ext    Extension
		finish BatchFinishFunc
	}
	var errs []gqlerrors.FormattedError
	recovered := func(ext Extension, hook string) {
		if r := recover(); r != nil {
			errs = append(errs, gqlerrors.FormatError(fmt.Errorf("%s.%s: %v", ext.Name(), hook, r)))
		}
	}
	fs := make([]startedBatch, 0, len(exts))
	for _, ext := range exts {
		func() {
			defer recovered(ext, "BatchDidStart")
			returned, finish := ext.BatchDidStart(ctx, info)
			if returned != nil {
				ctx = returned
			}
			fs = append(fs, startedBatch{ext: ext, finish: finish})
		}()
	}
	return ctx, func(results []resolved) []gqlerrors.FormattedError {
		failed, err := batchFailures(results, info.Size)
		for _, started := range fs {
			func() {
				defer recovered(started.ext, "BatchFinishFunc")
				started.finish(failed, err)
			}()
		}
		return errs
	}
}

// batchFailures returns how many of results failed and the first error. Nil
// results are those of a call that ended its goroutine.
func batchFailures(results []resolved, size int) (failed int, first error) {
	if results == nil {
		return size, hookFailure(nil)
	}
	for i := range results {
		r := &results[i]
		if !r.panicked && r.err == nil {
			continue
		}
		failed++
		if first != nil {
			continue
		}
		if first = r.err; r.panicked {
			first = hookFailure(r.panic)
		}
	}
	return failed, first
}

// observedContext is the context of a call of a batch resolver: its own, with the
// values that the batch hooks changed between given, the context they received,
// and returned.
type observedContext struct {
	context.Context
	given, returned context.Context
}

func (c *observedContext) Value(key interface{}) interface{} {
	value := c.returned.Value(key)
	if value == nil || sameContextValue(value, c.given.Value(key)) {
		return c.Context.Value(key)
	}
	// The key with which the context package finds the context that cancels one
	// is an *int: the end of the call's context is its own.
	if _, ok := key.(*int); ok {
		if _, ok := value.(context.Context); ok {
			return c.Context.Value(key)
		}
	}
	return value
}

// sameContextValue reports whether a and b are equal. Two of one type that == cannot
// compare are taken for equal, so that a call never gets the value of another.
func sameContextValue(a, b interface{}) bool {
	if reflect.TypeOf(a) != reflect.TypeOf(b) {
		return false
	}
	return !reflect.ValueOf(a).Comparable() || !reflect.ValueOf(b).Comparable() || a == b
}

func addExtensionResults(p *ExecuteParams, result *Result) {
	if len(p.Schema.extensions) != 0 {
		for _, ext := range p.Schema.extensions {
			func() {
				defer func() {
					if r := recover(); r != nil {
						result.Errors = append(result.Errors, gqlerrors.FormatError(fmt.Errorf("%s.GetResult: %v", ext.Name(), r)))
					}
				}()
				if ext.HasResult() {
					if result.Extensions == nil {
						result.Extensions = make(map[string]interface{})
					}
					result.Extensions[ext.Name()] = ext.GetResult(p.Context)
				}
			}()
		}
	}
}
