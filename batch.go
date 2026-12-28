package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gql-go/graphql/gqlerrors"
)

// BatchResult is the result of one call of a field in a batch: the value
// that Resolve would have returned for it, and its error.
type BatchResult struct {
	Value interface{}
	Err   error
}

// BatchResolveFn resolves every call of a field at one level of the result
// at once, such as the author of each book of a list, so that they can be
// loaded together. It returns one result for each call, in the order of the
// calls; a result of another length fails every call. A panic is recovered
// and fails every call too.
type BatchResolveFn func(calls []ResolveParams) []BatchResult

// batchKey identifies a batch: the calls of one field, or the keys of one
// loader, at one depth of the result.
type batchKey struct {
	field  *FieldDefinition
	loader interface{}
	depth  int
}

// batch gathers the calls of a field until the execution reaches their
// depth, where the batch resolver is called, once for each part of at most
// Field.MaxBatch calls. Its fields are read and written with the lock of
// its execution's batching, but for concurrent, size and the parts, which
// do not change once they are set.
type batch struct {
	exec       *executionContext
	key        batchKey
	parent     Composite
	concurrent bool
	calls      []ResolveParams
	// load holds the keys of a loader's batch, which has no calls.
	load   loadBatch
	called bool
	size   int
	parts  []batchPart
}

// loadBatch is the batch of a loader, as batch calls it: count is the
// number of its keys, and fetch fetches those from from to to. takeLoads
// returns where each key was first loaded, for a panic handler, and drops it.
type loadBatch interface {
	count() int
	maxBatch() int
	fetch(ctx context.Context, from, to int, report panicReport) []resolved
	// name is LoaderConfig.Name, and context that of the first Load.
	name() string
	context() context.Context
	takeLoads() []panicReport
}

// batchPart is one call of a batch resolver: results is what each of its
// calls resolved to, once ready is closed.
type batchPart struct {
	ready   chan struct{}
	results []resolved
	// A part waits for its turn, and a concurrent one for a place, before
	// it runs. taken is closed when a waiter of the part runs it instead,
	// such as a fetch of an earlier part, or a resolver with the place the
	// part waits for; state, partWaiting until then, tells who runs it.
	taken    chan struct{}
	state    atomic.Int32
	calls    []ResolveParams
	from, to int
	// report is where a panic of the part is reported, nil without a handler.
	report *panicReport
	// hooks holds the errors of the batch hooks of extensions, set before ready
	// is closed, and nil without one. waiter is the execution that called the
	// part, when it waits for every resolver and so takes them at once.
	hooks  *hookErrors
	waiter *executionContext
	// extensions are the batch extensions of the execution that called the part.
	extensions []BatchExtension
	owner      *hookOwner
}

// hookErrors are the errors of the hooks of a part, and those of the parts that
// its batch resolver received, with Thunk. collected tells that an execution took
// them.
type hookErrors struct {
	errs      []gqlerrors.FormattedError
	nested    []*hookErrors
	collected atomic.Bool
	// owner is that of the execution that called the part, the only one whose
	// result gets the errors.
	owner *hookOwner
}

// hookOwner tells an execution apart for a part that field middleware keeps, which
// must not keep the execution itself. It has a size, since pointers to variables
// without one may be equal.
type hookOwner struct{ _ byte }

// close lets the waiters of the part read its results. A batch call that
// field middleware keeps must not keep the calls, nor the context of the
// request that ran them.
func (part *batchPart) close() {
	part.calls, part.report, part.waiter, part.extensions = nil, nil, nil, nil
	close(part.ready)
}

const (
	partWaiting int32 = iota
	partRunByExecution
	partRunByWaiter
)

// batchCall is what the resolver of a batch field returns to the executor,
// through the field middleware of the schema: a place in a batch, which
// stands for the result of the call.
type batchCall struct {
	batch *batch
	index int
}

// batching is the state of the batch resolvers of one execution. mu guards
// it, since field middleware may call the resolver it wraps from another
// goroutine.
type batching struct {
	// used is set once a call joined a batch, so that a request without
	// batch fields does not take the lock.
	used atomic.Bool
	mu   sync.Mutex
	// open are the batches that have not been called, and byDepth lists
	// them by depth in the order they were opened.
	open    map[batchKey]*batch
	byDepth [][]*batch
	// loaders holds the state of each Loader used in the execution.
	loaders map[interface{}]interface{}
	// hookErrors are the errors of the batch hooks of extensions, from the
	// parts whose results the execution received.
	hookErrors []gqlerrors.FormattedError
	// unaccepted holds, for each field whose result the execution waits for, such
	// errors of the parts that its resolver received, with Thunk. A batch
	// resolver has one key for all of its calls, which is not the path of a field.
	unaccepted map[*ResponsePath][]*hookErrors
	// ended is set once the result has the errors it gets.
	ended bool
}

// collectHookErrors takes hooks, those of a part that is ready, once.
// Those of a part whose results were all discarded are left out, whether or not
// it ends before the execution, unless the execution waits for it. path is that
// of the field whose resolver received the part, nil for the execution.
func (eCtx *executionContext) collectHookErrors(hooks *hookErrors, path *ResponsePath) {
	if hooks == nil || hooks.owner != eCtx.hookOwner {
		return
	}
	batching := &eCtx.batching
	batching.mu.Lock()
	defer batching.mu.Unlock()
	if batching.ended {
		return
	}
	if held, ok := batching.unaccepted[path]; ok {
		batching.unaccepted[path] = append(held, hooks)
		return
	}
	batching.takeHookErrorsOf(hooks)
}

func (batching *batching) takeHookErrorsOf(hooks *hookErrors) {
	if !hooks.collected.CompareAndSwap(false, true) {
		return
	}
	batching.hookErrors = append(batching.hookErrors, hooks.errs...)
	for _, nested := range hooks.nested {
		batching.takeHookErrorsOf(nested)
	}
}

// holdHookErrors keeps the errors of the parts that the resolver of the field at
// path receives from now on, until acceptHookErrors takes them with its result.
func (eCtx *executionContext) holdHookErrors(path *ResponsePath) {
	if len(eCtx.batchExtensions) == 0 {
		return
	}
	batching := &eCtx.batching
	batching.mu.Lock()
	defer batching.mu.Unlock()
	if batching.ended {
		return
	}
	if batching.unaccepted == nil {
		batching.unaccepted = map[*ResponsePath][]*hookErrors{}
	}
	batching.unaccepted[path] = nil
}

func (eCtx *executionContext) acceptHookErrors(path *ResponsePath) {
	if len(eCtx.batchExtensions) == 0 {
		return
	}
	batching := &eCtx.batching
	batching.mu.Lock()
	defer batching.mu.Unlock()
	for _, hooks := range batching.unaccepted[path] {
		batching.takeHookErrorsOf(hooks)
	}
	delete(batching.unaccepted, path)
}

// releaseHookErrors returns what is held for path.
func (eCtx *executionContext) releaseHookErrors(path *ResponsePath) []*hookErrors {
	batching := &eCtx.batching
	batching.mu.Lock()
	defer batching.mu.Unlock()
	held := batching.unaccepted[path]
	delete(batching.unaccepted, path)
	return held
}

// takeHookErrors returns the errors that collectHookErrors took, by message,
// since concurrent resolvers may receive parts in any order.
func (eCtx *executionContext) takeHookErrors() []gqlerrors.FormattedError {
	batching := &eCtx.batching
	batching.mu.Lock()
	defer batching.mu.Unlock()
	errs := batching.hookErrors
	batching.hookErrors, batching.unaccepted, batching.ended = nil, nil, true
	slices.SortStableFunc(errs, func(a, b gqlerrors.FormattedError) int { return strings.Compare(a.Message, b.Message) })
	return errs
}

// openBatch adds b to the open batches, for the execution to call it when
// it reaches its depth. The caller holds the lock.
func (batching *batching) openBatch(b *batch) {
	if batching.open == nil {
		batching.open = map[batchKey]*batch{}
	}
	batching.open[b.key] = b
	for len(batching.byDepth) <= b.key.depth {
		batching.byDepth = append(batching.byDepth, nil)
	}
	batching.byDepth[b.key.depth] = append(batching.byDepth[b.key.depth], b)
}

// batchTicket is what the executor gives a call of a batch field, in its
// ResolveParams, for the resolver of the field to add the call to the batch
// of its level: the depth of the call in the result, and whether the batch
// resolver runs in a goroutine of its own. It is used once the resolver,
// with the field middleware around it, has returned.
type batchTicket struct {
	depth      int
	concurrent bool
	used       atomic.Bool
}

// batchResolver returns the resolver that field middleware wraps for a
// field with a BatchResolve.
func batchResolver(field *FieldDefinition) FieldResolveFn {
	return func(p ResolveParams) (interface{}, error) {
		return enqueueBatchCall(field, p)
	}
}

// callBatchField calls resolve, the field middleware around the resolver of
// the batch field, or that resolver when resolve is nil, for a call at
// depth. The call that it adds to a batch while it runs is one of that
// depth, and of a batch whose resolver runs as concurrent says.
func callBatchField(field *FieldDefinition, resolve FieldResolveFn, p ResolveParams, depth int, concurrent bool) (interface{}, error) {
	ticket := &batchTicket{depth: depth, concurrent: concurrent}
	p.batch = ticket
	defer ticket.used.Store(true)
	if resolve == nil {
		return enqueueBatchCall(field, p)
	}
	return resolve(p)
}

// enqueueBatchCall adds a call of field to the batch of its depth and
// returns its place there. Outside an execution, as when a test calls a
// resolver that middleware returned, it calls the batch resolver for this
// call alone.
func enqueueBatchCall(field *FieldDefinition, p ResolveParams) (interface{}, error) {
	eCtx := p.exec
	if eCtx == nil {
		r := callBatchResolver(field, p.Info.ParentType, []ResolveParams{p}, panicReport{})[0]
		if r.panicked {
			panic(r.panic)
		}
		return r.value, r.err
	}
	ticket := p.batch
	if ticket == nil || ticket.used.Load() {
		// A call that field middleware makes once the executor has left
		// the field, as from a function it returned, or with parameters
		// of its own: a batch of its own, called on the goroutine that
		// waits for its result.
		b := &batch{exec: eCtx, key: batchKey{field: field}, parent: p.Info.ParentType, calls: []ResolveParams{p}}
		return &batchCall{batch: b}, nil
	}
	batching := &eCtx.batching
	batching.used.Store(true)
	batching.mu.Lock()
	defer batching.mu.Unlock()
	key := batchKey{field: field, depth: ticket.depth}
	b := batching.open[key]
	if b == nil {
		b = &batch{exec: eCtx, key: key, parent: p.Info.ParentType, concurrent: ticket.concurrent}
		batching.openBatch(b)
	}
	b.calls = append(b.calls, p)
	return &batchCall{batch: b, index: len(b.calls) - 1}, nil
}

// callBatchResolver calls the batch resolver of field for calls and returns
// what each call resolved to. A panic is reported to report, at the
// first call, and with its context unless report has one.
func callBatchResolver(field *FieldDefinition, parent Composite, calls []ResolveParams, report panicReport) (results []resolved) {
	results = make([]resolved, len(calls))
	// Read before the resolver, which may change calls.
	report.path = calls[0].Info.Path
	if report.ctx == nil {
		report.ctx = calls[0].Context
	}
	defer func() {
		if p := recover(); p != nil {
			p = report.of(p)
			for i := range results {
				results[i] = resolved{panicked: true, panic: p}
			}
		}
	}()
	returned := field.BatchResolve(calls)
	if len(returned) != len(calls) {
		err := fmt.Errorf("graphql: BatchResolve of %v.%v returned %d results for %d calls", parent, field.Name, len(returned), len(calls))
		for i := range results {
			results[i] = resolved{err: err, kind: kindOpaque}
		}
		return results
	}
	for i, r := range returned {
		results[i] = resolved{value: r.Value, err: r.Err}
	}
	return results
}

// callBatches calls the batch resolvers of the batches open at depth,
// before the execution waits for any of their calls: in goroutines of
// their own for a concurrent field, so that the batches of a level wait
// together.
func (eCtx *executionContext) callBatches(depth int) {
	batching := &eCtx.batching
	if !batching.used.Load() {
		return
	}
	batching.mu.Lock()
	var batches []*batch
	if depth < len(batching.byDepth) {
		batches = batching.byDepth[depth]
		batching.byDepth[depth] = nil
	}
	batching.mu.Unlock()
	for _, b := range batches {
		_ = b.call(b.concurrent, eCtx.callerContext)
	}
}

// call calls the batch resolver of b for the calls it has, unless it was
// called already, in a goroutine for each part when concurrent is set and
// in the calling goroutine otherwise. When !concurrent and ctx, the context
// of the request that calls it, has ended, b is left uncalled and ctx.Err()
// is returned so another request sharing a retained batchCall is not
// poisoned by this waiter's cancellation.
func (b *batch) call(concurrent bool, ctx context.Context) error {
	return b.callFor(b.exec, concurrent, ctx)
}

// callFor is call by waiter, which panics of the batch are reported to.
func (b *batch) callFor(waiter *executionContext, concurrent bool, ctx context.Context) error {
	batching := &b.exec.batching
	batching.mu.Lock()
	if b.called {
		batching.mu.Unlock()
		return nil
	}
	if !concurrent {
		if err := ctx.Err(); err != nil {
			batching.mu.Unlock()
			return err
		}
	}
	b.called = true
	if batching.open[b.key] == b {
		delete(batching.open, b.key)
	}
	calls := b.calls
	b.calls = nil
	n, limit := len(calls), 0
	var loads []panicReport
	if b.load != nil {
		n, limit = b.load.count(), b.load.maxBatch()
		loads = b.load.takeLoads()
	} else {
		limit = b.key.field.MaxBatch
	}
	b.size = n
	if limit > 0 && limit < b.size {
		b.size = limit
	}
	var collector *executionContext
	if waiter.waits {
		collector = waiter
	}
	for from := 0; from < n; from += b.size {
		var report *panicReport
		if waiter.panicHandler != nil {
			report = &panicReport{}
			if len(loads) > 0 {
				*report = loads[from]
			}
			report.handler = waiter.panicHandler
			// For a call that field middleware kept from another request.
			if waiter != b.exec {
				report.ctx = waiter.callerContext
			}
		}
		b.parts = append(b.parts, batchPart{
			ready:   make(chan struct{}),
			results: make([]resolved, min(b.size, n-from)),
			calls:   calls,
			from:    from,
			to:      min(from+b.size, n),
			taken:   make(chan struct{}),
			report:  report,
			waiter:  collector,

			extensions: waiter.batchExtensions,
			owner:      waiter.hookOwner,
		})
	}
	batching.mu.Unlock()

	// A fetch that leaves its goroutine through runtime.Goexit stops this
	// loop: the parts it did not reach fail, so that their waiters return.
	next := 0
	defer func() {
		for ; next < len(b.parts); next++ {
			part := &b.parts[next]
			if part.state.CompareAndSwap(partWaiting, partRunByExecution) {
				for i := range part.results {
					part.results[i] = resolved{err: errResolverExited, kind: gqlerrors.KindExecution}
				}
				part.close()
			}
		}
	}()
	for ; next < len(b.parts); next++ {
		b.callPart(&b.parts[next], concurrent, ctx)
	}
	return nil
}

// resolvePart calls the batch resolver of b for the calls of part, or the
// fetch function of its loader for its keys, between the batch hooks of the
// extensions.
func (b *batch) resolvePart(part *batchPart) (results []resolved) {
	if len(part.extensions) == 0 {
		return b.invokePart(part, nil)
	}
	info := BatchInfo{Size: part.to - part.from}
	var ctx context.Context
	if b.load != nil {
		info.Kind, info.Name, ctx = BatchLoader, b.load.name(), b.load.context()
	} else {
		info.Kind, info.Name = BatchField, fmt.Sprintf("%v.%v", b.parent, b.key.field.Name)
		ctx = part.calls[part.from].Context
	}
	hooks := startBatchHooks(part.extensions, ctx, info)
	// Deferred for a resolver that ends its goroutine; a panic is in results.
	defer func() {
		if hooks.finish(results); len(hooks.errs) != 0 {
			if part.hooks == nil {
				part.hooks = &hookErrors{owner: part.owner}
			}
			part.hooks.errs = hooks.errs
		}
		if part.waiter != nil {
			part.waiter.collectHookErrors(part.hooks, nil)
		}
	}()
	return b.invokePart(part, hooks)
}

// invokePart is resolvePart without calling the hooks, which are nil without
// extensions, but for what they add to the contexts.
func (b *batch) invokePart(part *batchPart, hooks *batchHooks) []resolved {
	var report panicReport
	if part.report != nil {
		report = *part.report
	}
	from, to := part.from, part.to
	if b.load != nil {
		ctx := b.load.context()
		if hooks != nil {
			ctx = hooks.first
		}
		return b.load.fetch(ctx, from, to, report)
	}
	// Capped, so that a batch resolver that appends to its calls cannot
	// write over those of the next part.
	calls := part.calls[from:to:to]
	if hooks != nil {
		calls[0].Context = hooks.first
		for i := range calls[1:] {
			calls[i+1].Context = hooks.contextOf(calls[i+1].Context)
		}
	}
	if len(b.exec.batchExtensions) > 0 {
		// What the resolver receives with any of the calls belongs to all.
		all := &ResponsePath{}
		for i := range calls {
			calls[i].received = all
		}
		b.exec.holdHookErrors(all)
		defer func() {
			if nested := b.exec.releaseHookErrors(all); len(nested) != 0 {
				part.hooks = &hookErrors{nested: nested, owner: part.owner}
			}
		}()
	}
	return callBatchResolver(b.key.field, b.parent, calls, report)
}

// callPart calls the batch resolver of b for the calls of part, or fetches
// its keys, and closes the part with their results, which are read only once
// it is closed. When ctx has ended, the calls fail with its error instead.
func (b *batch) callPart(part *batchPart, concurrent bool, ctx context.Context) {
	eCtx := b.exec
	fail := func(err error) {
		for i := range part.results {
			part.results[i] = resolved{err: gqlerrors.FormatError(err), kind: gqlerrors.KindContext}
		}
		part.close()
	}
	if !concurrent {
		// A fetch of an earlier part may have waited for this one and run
		// it already.
		if !part.state.CompareAndSwap(partWaiting, partRunByExecution) {
			return
		}
		if err := ctx.Err(); err != nil {
			fail(err)
			return
		}
		b.runPart(part)
		return
	}
	taken, err := eCtx.acquireUnless(part.taken)
	if taken {
		return
	}
	c := &eCtx.concurrency
	slots, total := c.slots, c.total
	if c.limit <= 0 {
		slots = nil
	}
	free := func() {
		if slots != nil {
			<-slots
		}
		if total != nil {
			<-total
		}
	}
	if !part.state.CompareAndSwap(partWaiting, partRunByExecution) {
		// A waiter took the part once the place was there.
		if err == nil {
			free()
		}
		return
	}
	if err != nil {
		fail(err)
		return
	}
	c.running.Add(1)
	go func() {
		defer c.running.Done()
		defer free()
		b.runPart(part)
	}()
}

// runPart calls the batch resolver, or the fetch function, for part on the
// calling goroutine, and closes the part with the results.
func (b *batch) runPart(part *batchPart) {
	// A resolver may also leave through runtime.Goexit; see
	// resolveConcurrently.
	for i := range part.results {
		part.results[i] = resolved{err: errResolverExited, kind: gqlerrors.KindExecution}
	}
	defer part.close()
	copy(part.results, b.resolvePart(part))
}

// takeIfWaiting runs the part of call on the calling goroutine when it has
// not started, since the caller may hold what it waits for.
func (call *batchCall) takeIfWaiting(waiter *executionContext) {
	ready, _, err := call.result(waiter)
	if err != nil {
		return
	}
	select {
	case <-ready:
	default:
		call.take(waiter)
	}
}

// take runs the part of call on the calling goroutine when the part has not
// started, for a waiter that may hold what the part waits for: its turn, as
// a fetch of an earlier part of the batch, or a place, as a resolver in a
// goroutine of its own. It reports whether it ran it.
func (call *batchCall) take(waiter *executionContext) bool {
	b := call.batch
	part := &b.parts[call.index/b.size]
	if part.taken == nil || waiter.callerContext.Err() != nil || !part.state.CompareAndSwap(partWaiting, partRunByWaiter) {
		return false
	}
	close(part.taken)
	b.runPart(part)
	return true
}

// result returns where the result of call is, once ready is closed. A
// batch that was not called by then, which is that of a call that field
// middleware made late or returned from somewhere else, is called here, for
// waiter, the execution that waits for it: a call kept from a request that
// has ended counts for the request that uses it.
func (call *batchCall) result(waiter *executionContext) (ready chan struct{}, r *resolved, err error) {
	b := call.batch
	if err := b.callFor(waiter, false, waiter.callerContext); err != nil {
		return nil, nil, err
	}
	part := &b.parts[call.index/b.size]
	return part.ready, &part.results[call.index%b.size], nil
}

// errLoadCycle fails a field whose value is a place in a batch that, through
// the values loaded, waits for itself.
var errLoadCycle = errors.New("graphql: a loaded value waits for itself")

// loadChain holds the places in batches that one value went through, to
// stop at a cycle instead of waiting forever. A short chain is searched in
// order; a long one, past loadChainScan places, through a set.
type loadChain struct {
	list []batchCall
	set  map[batchCall]struct{}
}

const loadChainScan = 16

func (c *loadChain) empty() bool { return len(c.list) == 0 }

func (c *loadChain) visit(call *batchCall) error {
	place := batchCall{batch: call.batch, index: call.index}
	if c.set != nil {
		if _, ok := c.set[place]; ok {
			return errLoadCycle
		}
		c.set[place] = struct{}{}
		return nil
	}
	for _, seen := range c.list {
		if seen == place {
			return errLoadCycle
		}
	}
	c.list = append(c.list, place)
	if len(c.list) > loadChainScan {
		c.set = make(map[batchCall]struct{}, 2*len(c.list))
		for _, seen := range c.list {
			c.set[seen] = struct{}{}
		}
	}
	return nil
}

// follow waits for the value that r leads to when r holds a place in a
// batch, as Loader.Load returns for a key whose value is another key's. A
// waiter that may hold a place, the function of Thunk, sets taking: it runs
// each part it waits for that still waits for a place, as for its first. path is
// that of receiveFor.
func (eCtx *executionContext) follow(r resolved, chain *loadChain, first *batchCall, taking bool, path *ResponsePath) (resolved, error) {
	for !r.panicked {
		loaded, ok := r.value.(*batchCall)
		if !ok {
			break
		}
		if r.err != nil {
			// With an error, the place in a batch is not a value.
			r.value = nil
			break
		}
		// The chain is kept only once a value leads to another place.
		if chain.empty() && first != nil {
			_ = chain.visit(first)
		}
		if err := chain.visit(loaded); err != nil {
			return resolved{}, err
		}
		if taking {
			loaded.takeIfWaiting(eCtx)
		}
		var err error
		if r, err = eCtx.receiveFor(path, nil, loaded); err != nil {
			return resolved{}, err
		}
	}
	return r, nil
}

// resolveBatched returns the function that waits for the result of call, a
// call of the batch field fp, and completes the value of the field. It is
// a function of its own for the reason resolveConcurrently is.
//
//go:noinline
func (eCtx *executionContext) resolveBatched(call *batchCall, fp *fieldPlan, info ResolveInfo, path *ResponsePath, extInfo *ResolveInfo, finish resolveFieldFinishFuncHandler) resultFunc {
	var hook *concurrentHook
	if finish != nil {
		hook = &concurrentHook{finish: finish}
		eCtx.concurrency.started = append(eCtx.concurrency.started, hook)
	}
	eCtx.holdHookErrors(path)
	return eCtx.awaitResult(nil, call, fp, &info, path, extInfo, hook)
}

// batchCallValue waits for the result of call, which reached the executor
// as the value of a function instead of the value of its field, and returns
// its value. It panics with its error, as the completion of a function
// does.
func (eCtx *executionContext) batchCallValue(call *batchCall) interface{} {
	r, err := eCtx.receive(nil, call)
	if err != nil {
		panic(raised{value: gqlerrors.FormatError(err), kind: waitErrorKind(err)})
	}
	if r.panicked {
		panic(r.panic)
	}
	if r.err != nil {
		panic(raised{value: gqlerrors.FormatError(r.err), kind: r.errorKind()})
	}
	return r.value
}
