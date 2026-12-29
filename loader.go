package graphql

import (
	"context"
	"fmt"
)

// LoaderResult is the result of one key that a loader fetched: its value,
// and its error.
type LoaderResult[V any] struct {
	Value V
	Err   error
}

// LoaderConcurrency tells whether the fetch function of a loader runs in a
// goroutine of its own, as ConcurrencyConfig describes for resolvers.
type LoaderConcurrency int

const (
	// LoaderConcurrencyDefault follows ConcurrencyConfig.Resolvers.
	LoaderConcurrencyDefault LoaderConcurrency = iota
	// LoaderConcurrencyOn runs the fetch function in a goroutine of its own
	// whatever the schema says.
	LoaderConcurrencyOn
	// LoaderConcurrencyOff gives the fetch function no goroutine of its own:
	// it runs on the goroutine that needs its keys, that of the execution or
	// of whatever waits for them through Thunk, such as a concurrent resolver
	// or a concurrent fetch, so two fetches of the loader may run at once.
	LoaderConcurrencyOff
)

// LoaderConfig configures a loader. The zero value caches results for the
// request, fetches any number of keys at once and follows the concurrency
// of the schema.
type LoaderConfig struct {
	// Name identifies the loader to a BatchExtension, as BatchInfo.Name. Nothing
	// else reads it.
	Name string

	// NoCache fetches a key again in each batch that asks for it, instead
	// of keeping its result for the rest of the request. Keys repeated
	// within one batch are fetched once either way.
	NoCache bool

	// MaxBatch is the largest number of keys of one call of the fetch
	// function; a batch with more is fetched in several calls, at once when
	// the loader is concurrent. Zero means no limit.
	MaxBatch int

	// Concurrency tells whether the fetch function runs in a goroutine of
	// its own. A concurrent fetch counts as one resolver within the limits
	// of ConcurrencyConfig and Params.MaxConcurrency.
	Concurrency LoaderConcurrency
}

// Loader fetches values by key in batches: the keys that the resolvers of
// one level of the result load, from any field, are fetched together once
// the execution reaches that level, as Field.BatchResolve does for the
// calls of one field. A Loader is declared once and is safe for concurrent
// use; what it has pending and what it keeps belong to each execution, and
// end with it.
type Loader[K comparable, V any] struct {
	fetch  func(ctx context.Context, keys []K) []LoaderResult[V]
	config LoaderConfig
}

// NewLoader returns a Loader that fetches with fetch and the zero
// LoaderConfig. fetch returns one result for each key, in the order of the
// keys, which are distinct; a result of another length fails every key, and
// so does a panic, which is recovered. Its context is that of the first
// call of Load in the batch.
func NewLoader[K comparable, V any](fetch func(ctx context.Context, keys []K) []LoaderResult[V]) *Loader[K, V] {
	return NewLoaderWithConfig(fetch, LoaderConfig{})
}

// NewLoaderWithConfig returns a Loader that fetches with fetch, as
// NewLoader describes, and config.
func NewLoaderWithConfig[K comparable, V any](fetch func(ctx context.Context, keys []K) []LoaderResult[V], config LoaderConfig) *Loader[K, V] {
	return &Loader[K, V]{fetch: fetch, config: config}
}

// Load adds key to the batch of the level of p, the parameters of the
// resolver that calls it, and returns what the resolver returns for the
// value of key: the executor completes the field with that value, or fails
// it with its error, once the batch is fetched. Field middleware receives
// that return value from the resolver it wraps and must return it as it
// is. With p from outside an execution, such as one a test built, Load
// fetches key alone and returns its value.
//
// A resolver that runs in a goroutine of its own, or a call made after its
// resolver returned, may load after its level was fetched: its keys are
// then fetched in a batch of their own when the execution waits for them.
func (l *Loader[K, V]) Load(p ResolveParams, key K) (interface{}, error) {
	// The execution of a subscription's Subscribe calls no batches.
	if p.exec == nil || p.exec.callerContext == nil {
		r := l.fetchAlone(p, key)
		return r.value, r.err
	}
	return l.enqueue(p, key), nil
}

// Thunk adds key to the batch of the level of p, as Load does, and returns
// a function that waits for the value of key and returns it, or its error.
// A resolver returns a function that calls it, to use the value, such as a
// part of it or values of several keys: the executor calls that function
// once the level is fetched. Calling it before the resolver returns fetches
// the batch at once, with the keys it has then. With p from outside an
// execution, the function fetches key alone.
func (l *Loader[K, V]) Thunk(p ResolveParams, key K) func() (V, error) {
	eCtx := p.exec
	// The execution of a subscription's Subscribe calls no batches.
	if eCtx == nil || eCtx.callerContext == nil {
		return func() (V, error) {
			return loaded[V](l.fetchAlone(p, key))
		}
	}
	call := l.enqueue(p, key)
	receiver := p.path
	if p.received != nil {
		receiver = p.received
	}
	return func() (V, error) {
		// A fetch that has not started is run here, since the caller may
		// hold what it waits for: a place, or its turn in its batch.
		call.takeIfWaiting(eCtx)
		r, err := eCtx.receiveFor(receiver, nil, call)
		if err == nil {
			// The value of key may be what Load returned for another key.
			var chain loadChain
			r, err = eCtx.follow(r, &chain, call, true, receiver)
		}
		if err != nil {
			var zero V
			return zero, err
		}
		return loaded[V](r)
	}
}

// loaded returns the value of key that r holds, or its error, and panics
// with the panic of the fetch function.
func loaded[V any](r resolved) (V, error) {
	if r.panicked {
		r.raise()
	}
	value, _ := r.value.(V)
	return value, r.err
}

// fetchAlone fetches key alone, for p from outside an execution, and panics
// with the panic of the fetch function.
func (l *Loader[K, V]) fetchAlone(p ResolveParams, key K) resolved {
	report := panicReport{ctx: p.Context, path: p.Info.Path}
	if p.exec != nil {
		report.handler = p.exec.panicHandler
	}
	r := l.fetchKeys(p.Context, []K{key}, report)[0]
	if r.panicked {
		r.raise()
	}
	return r
}

// enqueue adds key to the batch of the level of p, unless l keeps a result
// for it, and returns its place there.
func (l *Loader[K, V]) enqueue(p ResolveParams, key K) *batchCall {
	eCtx := p.exec
	batching := &eCtx.batching
	batching.used.Store(true)
	batching.mu.Lock()
	defer batching.mu.Unlock()
	state := l.state(batching)
	if call, ok := state.cache[key]; ok {
		return call
	}
	bk := batchKey{loader: l, depth: pathDepth(p.Info.Path)}
	b := batching.open[bk]
	if b != nil && state.cache != nil {
		// A key in the open batch but not in the cache was cleared after
		// it was loaded: it is fetched again, in a batch of its own level.
		if _, loaded := b.load.(*loaderBatch[K, V]).index[key]; loaded {
			b = nil
		}
	}
	if b == nil {
		b = &batch{exec: eCtx, key: bk, concurrent: l.concurrent(eCtx), load: &loaderBatch[K, V]{loader: l, ctx: p.Context, index: map[K]int{}}}
		batching.openBatch(b)
	}
	lb := b.load.(*loaderBatch[K, V])
	index, ok := lb.index[key]
	if !ok {
		index = len(lb.keys)
		lb.index[key] = index
		lb.keys = append(lb.keys, key)
		if eCtx.panicHandler != nil {
			lb.loads = append(lb.loads, panicReport{ctx: p.Context, path: p.Info.Path})
		}
	}
	call := &batchCall{batch: b, index: index}
	if state.cache != nil {
		state.cache[key] = call
	}
	return call
}

// Clear drops what l keeps for key in the execution of p, so that the next
// Load of key fetches it again, as a mutation that changed it needs. Outside
// an execution, or with LoaderConfig.NoCache, it does nothing.
func (l *Loader[K, V]) Clear(p ResolveParams, key K) {
	if p.exec == nil || l.config.NoCache {
		return
	}
	batching := &p.exec.batching
	batching.mu.Lock()
	defer batching.mu.Unlock()
	delete(l.state(batching).cache, key)
}

// Prime keeps value as the result of key in the execution of p, unless l
// keeps one for key already, so that Load returns it without a fetch. Call
// Clear first to replace a result. Outside an execution, or with
// LoaderConfig.NoCache, it does nothing.
func (l *Loader[K, V]) Prime(p ResolveParams, key K, value V) {
	if p.exec == nil || l.config.NoCache {
		return
	}
	batching := &p.exec.batching
	batching.used.Store(true)
	batching.mu.Lock()
	defer batching.mu.Unlock()
	state := l.state(batching)
	if _, ok := state.cache[key]; ok {
		return
	}
	ready := make(chan struct{})
	close(ready)
	b := &batch{exec: p.exec, called: true, size: 1, parts: []batchPart{{ready: ready, results: []resolved{{value: value}}}}}
	state.cache[key] = &batchCall{batch: b}
}

// loaderState is what a loader keeps in one execution: the call of each key
// loaded so far, nil with LoaderConfig.NoCache.
type loaderState[K comparable, V any] struct {
	cache map[K]*batchCall
}

// state returns the state of l in the execution of batching, whose lock
// the caller holds.
func (l *Loader[K, V]) state(batching *batching) *loaderState[K, V] {
	if s, ok := batching.loaders[l]; ok {
		return s.(*loaderState[K, V])
	}
	s := &loaderState[K, V]{}
	if !l.config.NoCache {
		s.cache = map[K]*batchCall{}
	}
	if batching.loaders == nil {
		batching.loaders = map[interface{}]interface{}{}
	}
	batching.loaders[l] = s
	return s
}

// concurrent reports whether the fetch function of l runs in a goroutine of
// its own in eCtx.
func (l *Loader[K, V]) concurrent(eCtx *executionContext) bool {
	switch l.config.Concurrency {
	case LoaderConcurrencyOn:
		return true
	case LoaderConcurrencyOff:
		return false
	}
	return eCtx.concurrency.resolvers
}

// fetchKeys calls the fetch function of l for keys and returns what each key
// resolved to. A panic is reported to report.
func (l *Loader[K, V]) fetchKeys(ctx context.Context, keys []K, report panicReport) (results []resolved) {
	results = make([]resolved, len(keys))
	defer func() {
		if p := recover(); p != nil {
			p = report.of(p)
			for i := range results {
				results[i] = resolved{panicked: true, panic: p}
			}
		}
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	returned := l.fetch(ctx, keys)
	if len(returned) != len(keys) {
		err := fmt.Errorf("graphql: the fetch function of a Loader[%T] returned %d results for %d keys", *new(K), len(returned), len(keys))
		for i := range results {
			results[i] = resolved{err: err, kind: kindOpaque}
		}
		return results
	}
	for i, r := range returned {
		if r.Err != nil {
			// The zero value of V that comes with an error is not a value.
			results[i] = resolved{err: r.Err}
			continue
		}
		results[i] = resolved{value: r.Value}
	}
	return results
}

// loaderBatch is the part of a batch that only a loader has: the distinct
// keys loaded, in order, and the context of the first Load.
type loaderBatch[K comparable, V any] struct {
	loader *Loader[K, V]
	ctx    context.Context
	keys   []K
	index  map[K]int
	// loads holds, for a panic handler, the context and path of the field that
	// first loaded each key.
	loads []panicReport
}

func (lb *loaderBatch[K, V]) count() int    { return len(lb.keys) }
func (lb *loaderBatch[K, V]) maxBatch() int { return lb.loader.config.MaxBatch }
func (lb *loaderBatch[K, V]) name() string  { return lb.loader.config.Name }

func (lb *loaderBatch[K, V]) context() context.Context { return lb.ctx }

func (lb *loaderBatch[K, V]) takeLoads() []panicReport {
	loads := lb.loads
	lb.loads = nil
	return loads
}

func (lb *loaderBatch[K, V]) fetch(ctx context.Context, from, to int, report panicReport) []resolved {
	// Capped, so that a fetch function that appends to its keys cannot
	// write over those of the next part.
	return lb.loader.fetchKeys(ctx, lb.keys[from:to:to], report)
}
