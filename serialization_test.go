package graphql

import "testing"

// The executor never passes nil or an uncomparable value here, since the
// lookup before it handles them, but the function stays safe for them.
func TestSerializeConverted_ValuesWithoutAKey(t *testing.T) {
	enum := NewEnum(EnumConfig{Name: "E", Values: EnumValueConfigMap{"A": &EnumValueConfig{Value: "a"}}})
	for _, value := range []interface{}{nil, []int{1}} {
		if name, ambiguous := enum.serializeConverted(value); name != nil || ambiguous != nil {
			t.Errorf("serializeConverted(%#v) = %v, %v", value, name, ambiguous)
		}
	}
}
