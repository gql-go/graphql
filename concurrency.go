package graphql

import (
	"errors"
	"sync"

	"github.com/gql-go/graphql/gqlerrors"
)

// DefaultMaxConcurrentResolvers is the number of resolvers of one request
// that run at once when ConcurrencyConfig.MaxPerRequest is zero.
const DefaultMaxConcurrentResolvers = 64

// ConcurrencyConfig configures the resolvers that the executor calls in a
// goroutine of their own, so that fields that wait, on a database or on
// another service, wait together. Everything else, the completion of the
// values and the extension hooks included, stays on the goroutine of the
// execution. A resolver that runs this way must be safe to call while other
// resolvers of the same request run.
type ConcurrencyConfig struct {
	// Resolvers makes concurrent every field that has a Resolve or a
	// BatchResolve function, unless its Field.Concurrency is
	// FieldConcurrencyOff. Fields served by
	// the default resolver and introspection fields are not. The root
	// fields of a mutation always run one after the other; the fields below
	// each of them follow this setting.
	Resolvers bool

	// MaxPerRequest is the number of resolvers of one request that run at
	// once. Zero means DefaultMaxConcurrentResolvers and a negative value
	// means no limit. Params.MaxConcurrency replaces it for one request.
	MaxPerRequest int

	// MaxTotal is the number of resolvers that run at once across the
	// requests of the schema. Zero and negative values mean no limit.
	MaxTotal int
}

// FieldConcurrency tells whether the resolver of a field runs in a goroutine
// of its own, as ConcurrencyConfig describes.
type FieldConcurrency int

const (
	// FieldConcurrencyDefault follows ConcurrencyConfig.Resolvers.
	FieldConcurrencyDefault FieldConcurrency = iota
	// FieldConcurrencyOn makes the field concurrent whatever the schema
	// says, a field served by the default resolver included. A root field
	// of a mutation still runs after the one before it is complete.
	FieldConcurrencyOn
	// FieldConcurrencyOff keeps the resolver on the goroutine of the
	// execution, for one that is cheap. Two such resolvers of one request
	// never run at once, but concurrent resolvers that have started may
	// still be running.
	FieldConcurrencyOff
)

// concurrencyOptions is a ConcurrencyConfig as the executor uses it:
// maxPerRequest is zero without a limit, and total, which every copy of the
// schema shares, is nil without one.
type concurrencyOptions struct {
	resolvers     bool
	maxPerRequest int
	total         chan struct{}
}

func newConcurrencyOptions(config ConcurrencyConfig) *concurrencyOptions {
	options := &concurrencyOptions{resolvers: config.Resolvers, maxPerRequest: config.MaxPerRequest}
	switch {
	case config.MaxPerRequest == 0:
		options.maxPerRequest = DefaultMaxConcurrentResolvers
	case config.MaxPerRequest < 0:
		options.maxPerRequest = 0
	}
	if config.MaxTotal > 0 {
		options.total = make(chan struct{}, config.MaxTotal)
	}
	return options
}

// concurrency is the state of the concurrent resolvers of one execution.
type concurrency struct {
	resolvers bool
	// limit is the number of resolvers that run at once, zero for no
	// limit; slots, made for the first of them, holds one value for each
	// that runs, and total does so across the requests of the schema.
	limit int
	slots chan struct{}
	total chan struct{}
	// started are the concurrent fields whose finish hook has not been
	// called.
	started []*concurrentHook
}

// setConcurrency takes the settings of the schema, with requested, an
// ExecuteParams.MaxConcurrency, in place of its limit for one request.
func (eCtx *executionContext) setConcurrency(options *concurrencyOptions, requested int) {
	c := &eCtx.concurrency
	c.limit = DefaultMaxConcurrentResolvers
	if options != nil {
		c.resolvers, c.limit, c.total = options.resolvers, options.maxPerRequest, options.total
	}
	switch {
	case requested > 0:
		c.limit = requested
	case requested < 0:
		c.limit = 0
	}
}

// runsConcurrently reports whether the resolver of field, a field of
// parent, is called in a goroutine of its own.
func (eCtx *executionContext) runsConcurrently(parent *Object, field *FieldDefinition) bool {
	switch field.Concurrency {
	case FieldConcurrencyOn:
		return true
	case FieldConcurrencyOff:
		return false
	}
	return eCtx.concurrency.resolvers && (field.Resolve != nil || field.BatchResolve != nil) && !isIntrospectionObject(parent) &&
		field != SchemaMetaFieldDef && field != TypeMetaFieldDef && field != TypeNameMetaFieldDef
}

// acquire waits for a resolver of the request, and of the schema, to be
// allowed to start. It returns the error of the caller's context when that
// ends first.
func (eCtx *executionContext) acquire() error {
	c := &eCtx.concurrency
	done := eCtx.callerContext.Done()
	if c.limit > 0 {
		if c.slots == nil {
			c.slots = make(chan struct{}, c.limit)
		}
		select {
		case c.slots <- struct{}{}:
		case <-done:
			return eCtx.callerContext.Err()
		}
	}
	if c.total != nil {
		select {
		case c.total <- struct{}{}:
		case <-done:
			if c.limit > 0 {
				<-c.slots
			}
			return eCtx.callerContext.Err()
		}
	}
	// A place that was free is taken even when the context has ended.
	if err := eCtx.callerContext.Err(); err != nil {
		if c.limit > 0 {
			<-c.slots
		}
		if c.total != nil {
			<-c.total
		}
		return err
	}
	return nil
}

// resolved is what a concurrent resolver returned, or the value it panicked
// with.
type resolved struct {
	value    interface{}
	err      error
	panicked bool
	panic    interface{}
}

// concurrentHook is the finish hook of the extensions for a concurrent
// field, which is called once.
type concurrentHook struct {
	finish resolveFieldFinishFuncHandler
	called bool
}

func (h *concurrentHook) call(eCtx *executionContext, value interface{}, err error) {
	if h == nil || h.called {
		return
	}
	h.called = true
	if extErrs := h.finish(value, err); len(extErrs) != 0 {
		eCtx.Errors = append(eCtx.Errors, extErrs...)
	}
}

// ErrFieldDiscarded is the error that the ResolveFieldFinishFunc of an
// extension receives for a concurrent field, a field with a BatchResolve,
// or a field whose resolver returned what Loader.Load returned, whose
// result the execution did not wait for, since the
// failure of another field replaced by null the value it was part of. Its
// resolver may still be running.
var ErrFieldDiscarded = errors.New("graphql: the field is not in the result, and its resolver was not waited for")

var errResolverExited = errors.New("graphql: the resolver ended its goroutine without returning")

// finishDiscarded calls the finish hooks of the concurrent fields whose
// result was never collected, since a failure discarded the value they were
// part of.
func (eCtx *executionContext) finishDiscarded() {
	for _, hook := range eCtx.concurrency.started {
		hook.call(eCtx, nil, ErrFieldDiscarded)
	}
	eCtx.concurrency.started = nil
}

// resolveConcurrently calls resolve in a new goroutine, once the limits
// allow, and returns the function that waits for its result and completes
// the value of the field. extInfo and finish are those of the extensions'
// hooks, nil without extensions. It is a function of its own so that what
// the goroutine and the returned function keep moves to the heap only for a
// concurrent field.
//
//go:noinline
func (eCtx *executionContext) resolveConcurrently(resolve FieldResolveFn, params ResolveParams, fp *fieldPlan, path *ResponsePath, extInfo *ResolveInfo, finish resolveFieldFinishFuncHandler) resultFunc {
	c := &eCtx.concurrency
	var hook *concurrentHook
	if finish != nil {
		hook = &concurrentHook{finish: finish}
		c.started = append(c.started, hook)
	}
	if err := eCtx.acquire(); err != nil {
		hook.call(eCtx, nil, err)
		panic(gqlerrors.FormatError(err))
	}
	slot := eCtx.newResolverSlot()
	params.slot = slot
	result := make(chan resolved, 1)
	go func() {
		// A resolver may also leave through runtime.Goexit, as a test
		// helper that fails does; the execution must not wait for it.
		r := resolved{err: errResolverExited}
		defer func() {
			if p := recover(); p != nil {
				r = resolved{panicked: true, panic: p}
			}
			result <- r
			slot.finish()
		}()
		value, err := resolve(params)
		r = resolved{value: value, err: err}
	}()
	return eCtx.awaitResult(result, nil, fp, &params.Info, path, extInfo, hook)
}

// resolverSlot is the place among the concurrent resolvers of the request,
// and of the schema, that a goroutine holds while its resolver runs. A
// resolver that waits for a value it loaded gives the place back for the
// wait, since the fetch it waits for may need it.
type resolverSlot struct {
	mu       sync.Mutex
	slots    chan struct{}
	total    chan struct{}
	done     bool
	released bool
}

// newResolverSlot returns the place that acquire took.
func (eCtx *executionContext) newResolverSlot() *resolverSlot {
	c := &eCtx.concurrency
	s := &resolverSlot{slots: c.slots, total: c.total}
	if c.limit <= 0 {
		s.slots = nil
	}
	return s
}

func (s *resolverSlot) free() {
	if s.slots != nil {
		<-s.slots
	}
	if s.total != nil {
		<-s.total
	}
}

// finish gives the place back once the resolver has returned, unless it
// was given back for a wait.
func (s *resolverSlot) finish() {
	s.mu.Lock()
	s.done = true
	held := !s.released
	s.mu.Unlock()
	if held {
		s.free()
	}
}

// release gives the place back while the resolver waits, and reports
// whether it did: not once the resolver has returned.
func (s *resolverSlot) release() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done || s.released {
		return false
	}
	s.released = true
	s.free()
	return true
}

// retake takes a place again once the wait is over, or returns the error of
// the caller's context when that ends first. Once the resolver has returned,
// it takes none.
func (s *resolverSlot) retake(eCtx *executionContext) error {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done {
		return nil
	}
	err := eCtx.acquire()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		return err
	}
	if s.done {
		s.free()
		return nil
	}
	s.released = false
	return nil
}

// awaitResult returns the function that waits for what the resolver of the
// field fp resolved to, from result or as the result of call, and completes
// the value of the field.
func (eCtx *executionContext) awaitResult(result chan resolved, call *batchCall, fp *fieldPlan, info *ResolveInfo, path *ResponsePath, extInfo *ResolveInfo, hook *concurrentHook) resultFunc {
	eCtx.thunks = true
	// The value is completed after the field returns, so the function
	// carries the field's context, which extensions may have set, for the
	// sub-fields.
	fieldCtx := eCtx.Context
	return func() interface{} {
		parentCtx := eCtx.Context
		eCtx.Context = fieldCtx
		defer func() { eCtx.Context = parentCtx }()
		return completeConcurrentValueCatchingError(eCtx, result, call, fp, *info, path, extInfo, hook)
	}
}

// receive waits for what a resolver resolved to, sent to result by a
// concurrent resolver or held by its batch for call, and returns the error
// of the caller's context when that ends first.
func (eCtx *executionContext) receive(result chan resolved, call *batchCall) (resolved, error) {
	done := eCtx.callerContext.Done()
	if call != nil {
		ready, r, err := call.result(eCtx)
		if err != nil {
			return resolved{}, err
		}
		select {
		case <-ready:
			return *r, nil
		case <-done:
		}
		// A result that is there is taken, as a resolver that is not
		// concurrent would have returned it.
		select {
		case <-ready:
			return *r, nil
		default:
			return resolved{}, eCtx.callerContext.Err()
		}
	}
	select {
	case r := <-result:
		return r, nil
	case <-done:
	}
	select {
	case r := <-result:
		return r, nil
	default:
		return resolved{}, eCtx.callerContext.Err()
	}
}

// completeConcurrentValueCatchingError waits for the result of a concurrent
// resolver or of a call in a batch, or for the caller's context to end, and
// goes on as resolvePlannedField does once a resolver has returned.
func completeConcurrentValueCatchingError(eCtx *executionContext, result chan resolved, call *batchCall, fp *fieldPlan, info ResolveInfo, path *ResponsePath, extInfo *ResolveInfo, hook *concurrentHook) (completed interface{}) {
	noted := eCtx.noted
	defer func() {
		if r := recover(); r != nil {
			eCtx.forgetNotedSince(noted)
			handleFieldError(r, FieldASTsToNodeASTs(fp.fieldASTs), path, fp.returnType, eCtx)
		}
	}()
	r, err := eCtx.receive(result, call)
	// A concurrent resolver, or a batch resolver, may resolve to what
	// Loader.Load returned: the field's value is the value loaded.
	for err == nil && !r.panicked {
		loaded, ok := r.value.(*batchCall)
		if !ok {
			break
		}
		if r.err != nil {
			// With an error, the place in a batch is not a value.
			r.value = nil
			break
		}
		r, err = eCtx.receive(nil, loaded)
	}
	if err != nil {
		hook.call(eCtx, nil, err)
		panic(gqlerrors.FormatError(err))
	}
	if r.panicked {
		// As for a resolver that is not concurrent, a panic leaves the
		// field without a call of its finish hook.
		if hook != nil {
			hook.called = true
		}
		panic(r.panic)
	}
	hook.call(eCtx, r.value, r.err)
	if extInfo != nil {
		info = *extInfo
	}
	if r.err != nil {
		// A nullable field keeps the value its resolver returned with the
		// error, as resolvePlannedField leaves it.
		completed = r.value
		panic(r.err)
	}
	return completePlannedThunkValueCatchingError(eCtx, fp.returnType, fp, info, path, r.value)
}
