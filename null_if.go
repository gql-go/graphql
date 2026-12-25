package graphql

import "reflect"

// NullIf returns a resolver that calls resolve and returns null when absent
// reports that its result is absent, as when a model holds a missing
// relationship as a struct value with an empty key. absent runs only on a
// result of type T exactly: an error, a nil result, a nil pointer and a
// value of another type, such as *T for NullIf[T], a function the executor
// calls later or a batched result, are returned as resolve returned them.
// resolve and absent must not be nil. A null on a non-null field is an error,
// as for any resolver.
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
