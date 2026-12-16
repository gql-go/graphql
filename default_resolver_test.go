package graphql

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

// Concurrent first lookups of one name keep it once and take one place of
// the bound.
func TestDirectFieldIndex_ConcurrentSameName(t *testing.T) {
	type source struct{ A, B string }
	typ := reflect.TypeFor[source]()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			<-start
			if i := directFieldIndex(typ, "b", nil); i != 1 {
				t.Errorf("index %d", i)
			}
		})
	}
	close(start)
	wg.Wait()
	cached, _ := directFields.Load(typ)
	if n := cached.(*directFieldIndexes).count.Load(); n != 1 {
		t.Errorf("count %d", n)
	}
}

// Every field of a schema type is kept, even when the type has many more
// fields than the struct that resolves them.
func TestDirectFieldIndex_KeepsFieldsOfParent(t *testing.T) {
	type narrow struct{ A string }
	fields := Fields{}
	for i := range 300 {
		fields[fmt.Sprint("f", i)] = &Field{Type: String}
	}
	parent := NewObject(ObjectConfig{Name: "Wide", Fields: fields})
	typ := reflect.TypeFor[narrow]()
	for name := range parent.Fields() {
		if i := directFieldIndex(typ, name, parent); i != -1 {
			t.Fatalf("%s: %d", name, i)
		}
	}
	cached, _ := directFields.Load(typ)
	if n := cached.(*directFieldIndexes).count.Load(); n != 300 {
		t.Errorf("kept %d of 300 names", n)
	}
}
