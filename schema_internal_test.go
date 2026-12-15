package graphql

import "testing"

func TestPossibleTypeIndex_Load(t *testing.T) {
	var nilIndex *possibleTypeIndex
	if nilIndex.load() != nil {
		t.Error("a nil index returned a map")
	}
	if (&possibleTypeIndex{}).load() != nil {
		t.Error("an index without a published map returned one")
	}
}
