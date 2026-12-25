package graphql

import "reflect"

// NullIf returns a resolver that calls resolve and returns null when absent
// reports that its result is absent, as when a model holds a missing
// relationship as a struct value with an empty key. absent runs only on a
// result that holds a T, a value of that type or, for an interface T, one
// that implements it. Everything else is returned as resolve returned it: an
// error, a nil result or pointer, a value of another type, such as *T for
// NullIf[T], and, whatever T is, a function the executor calls later or a
// batched call. resolve and absent must not be nil. A null on a non-null
// field is an error, as for any resolver.
func NullIf[T any](resolve FieldResolveFn, absent func(T) bool) FieldResolveFn {
	return func(p ResolveParams) (interface{}, error) {
		result, err := resolve(p)
		if err != nil || result == nil {
			return result, err
		}
		// A function to call later and a batched call are the executor's,
		// even when T is an interface that every value satisfies.
		if _, batched := result.(*batchCall); batched {
			return result, nil
		}
		v := reflect.ValueOf(result)
		if v.Kind() == reflect.Func || v.Kind() == reflect.Pointer && v.IsNil() {
			return result, nil
		}
		value, ok := result.(T)
		if !ok {
			return result, nil
		}
		if absent(value) {
			return nil, nil
		}
		return result, nil
	}
}
