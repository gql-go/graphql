package graphql

import "sync"

// SetResponseExtension sets key in the "extensions" entry of the response to
// value, which must encode as JSON and not change after the call. The last call
// for a key wins, which with concurrent resolvers may vary between runs. It is
// safe for concurrent use.
//
// It does nothing and returns false for a key that is the Name of an extension
// of the schema, outside an execution, in a Subscribe function and once the
// execution or the context of the request has ended. A ResponseCache does not
// store a result with an entry.
func SetResponseExtension(p ResolveParams, key string, value interface{}) bool {
	return p.writeResponseExtension(key, func(entry *responseExtension) bool {
		*entry = responseExtension{value: value, set: true}
		return true
	})
}

// AppendResponseExtension adds value, which must encode as JSON and not change
// after the call, to the list at key in the "extensions" entry of the response.
// With concurrent resolvers, the order of the list may vary between runs. It is
// safe for concurrent use.
//
// It does nothing and returns false when SetResponseExtension does, and for a
// key that SetResponseExtension set, whose value replaces the list.
func AppendResponseExtension(p ResolveParams, key string, value interface{}) bool {
	return p.writeResponseExtension(key, func(entry *responseExtension) bool {
		if entry.set {
			return false
		}
		entry.list = append(entry.list, value)
		return true
	})
}

// responseExtensions holds what the resolvers of an execution add to the
// "extensions" entry of its response.
type responseExtensions struct {
	mu      sync.Mutex
	entries map[string]*responseExtension
	// taken is set once the entries are in the result, which a resolver that
	// is still running must not change.
	taken bool
}

// responseExtension is a value, or the list of those appended.
type responseExtension struct {
	set   bool
	value interface{}
	list  []interface{}
}

func (p ResolveParams) writeResponseExtension(key string, write func(entry *responseExtension) bool) bool {
	// The execution of a Subscribe function, which has no plan, has no result,
	// and that of a request whose context ended is the error of the context.
	if p.exec == nil || p.exec.plan == nil || p.exec.callerContext.Err() != nil {
		return false
	}
	for _, ext := range p.exec.Schema.extensions {
		if ext.Name() == key {
			return false
		}
	}
	e := &p.exec.responseExtensions
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.taken {
		return false
	}
	entry, ok := e.entries[key]
	if !ok {
		entry = &responseExtension{}
		if e.entries == nil {
			e.entries = map[string]*responseExtension{}
		}
		e.entries[key] = entry
	}
	return write(entry)
}

// take returns the entries for the result, nil when there are none, and refuses
// later ones.
func (e *responseExtensions) take() map[string]interface{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.taken = true
	if len(e.entries) == 0 {
		return nil
	}
	extensions := make(map[string]interface{}, len(e.entries))
	for key, entry := range e.entries {
		if entry.set {
			extensions[key] = entry.value
		} else {
			extensions[key] = entry.list
		}
	}
	// A resolver that is still running must not keep them.
	e.entries = nil
	return extensions
}
