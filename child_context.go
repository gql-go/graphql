package graphql

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
)

// SetChildContext makes ctx the context of the resolvers below the field of p,
// in place of p.Context, from which it is usually derived. The ResolveType and
// IsTypeOf functions that tell the type of the field's value get it too. Call it
// before the resolver, or the function it returned, returns; the last call
// counts. It has no effect on sibling fields, with a nil ctx, in a Subscribe
// function or on a ResolveParams built outside execution, and is safe for
// concurrent use.
//
// A Loader fetches with the context of the first Load of a batch, which may hold
// the keys of several parents. What a fetch depends on, such as a tenant, must
// be part of the key, and not be read from a context set here.
func SetChildContext(p ResolveParams, ctx context.Context) {
	if p.exec == nil || p.path == nil || ctx == nil {
		return
	}
	c := &p.exec.childContexts
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byField == nil {
		c.byField = map[*ResponsePath]context.Context{}
	}
	c.byField[p.path] = ctx
	c.used.Store(true)
}

// childContexts holds the contexts that resolvers set for the fields below
// theirs, by the place of the field in the response, until the value of the
// field is completed.
type childContexts struct {
	// used is set by the first call, so that a request without one pays only
	// for reading it.
	used    atomic.Bool
	mu      sync.Mutex
	byField map[*ResponsePath]context.Context
}

// takeChildContext removes and returns the context set for the fields below the
// one at path, or at the list items that path leads to, or nil when none is. It
// is also called for a value without fields and for a failure, so that none
// stays for the next item of a list.
func (eCtx *executionContext) takeChildContext(path *ResponsePath) context.Context {
	c := &eCtx.childContexts
	if !c.used.Load() {
		return nil
	}
	for path != nil {
		if _, item := path.Key.(int); !item {
			break
		}
		path = path.Prev
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx := c.byField[path]
	delete(c.byField, path)
	return ctx
}

// enterChildContext makes the context that takeChildContext returns that of the
// execution, and returns the function that puts back the one before. It is nil
// when there is none, or when a value of returnType has no fields below it: what
// completes the value, such as Serialize, belongs to the field itself. So does a
// function that value is, for which the context stays set until it returned.
func (eCtx *executionContext) enterChildContext(returnType Type, path *ResponsePath, value interface{}) (leave func()) {
	if !eCtx.childContexts.used.Load() || reflect.ValueOf(value).Kind() == reflect.Func {
		return nil
	}
	ctx := eCtx.takeChildContext(path)
	if ctx == nil || IsLeafType(returnType) {
		return nil
	}
	before := eCtx.Context
	eCtx.Context = ctx
	return func() { eCtx.Context = before }
}
