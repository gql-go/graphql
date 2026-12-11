package graphql

import (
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
			if i := directFieldIndex(typ, "b"); i != 1 {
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
