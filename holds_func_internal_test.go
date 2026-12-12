package graphql

import "testing"

func TestHoldsFunc(t *testing.T) {
	fn := func() interface{} { return nil }
	wide := make([]interface{}, 1000)
	for i := range wide {
		wide[i] = map[string]interface{}{"a": []interface{}{i}}
	}
	withFunc := append(append([]interface{}{}, wide...), map[string]interface{}{"b": []interface{}{1, fn}})
	cases := []struct {
		name  string
		value interface{}
		want  bool
	}{
		{"nil", nil, false},
		{"string", "s", false},
		{"func", fn, true},
		{"other func", func() {}, false},
		{"empty map", map[string]interface{}{}, false},
		{"map with func", map[string]interface{}{"a": 1, "b": fn}, true},
		{"list with func", []interface{}{1, fn}, true},
		{"wide without func", wide, false},
		{"wide with func last", withFunc, true},
		{"deep", map[string]interface{}{"a": []interface{}{map[string]interface{}{"b": []interface{}{fn}}}}, true},
	}
	for _, c := range cases {
		if got := holdsFunc(c.value); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// Walking a wide map allocates nothing per entry.
func TestHoldsFunc_WideMapAllocations(t *testing.T) {
	wide := map[string]interface{}{}
	for i := range 100 {
		wide[string(rune('a'+i%26))+string(rune('0'+i/26))] = i
	}
	value := []interface{}{wide}
	if n := testing.AllocsPerRun(10, func() { holdsFunc(value) }); n > 5 {
		t.Errorf("%v allocations", n)
	}
}
