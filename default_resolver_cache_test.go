package graphql_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/gql-go/graphql"
)

// cacheOrder has several fields that could stand for one name, so that the
// first in declaration order must win, whatever was looked up before.
type cacheOrder struct {
	hidden    string //nolint:unused // An unexported field is skipped.
	Title     string `json:"name"`
	Name      string
	Label     string `gql:"name:title"`
	Untagged  string
	Other     string `json:"other,omitempty" graphql:"alias"`
	Skipped   string `gql:"-" json:"skipped"`
	LastTitle string `json:"title"`
	NoOutput  string `gql:"name:secret;nooutput"`
}

// DefaultResolveFn reads the same field for a name every time, the first
// cached or not, and each name of a type independently.
func TestDefaultResolveFn_CachedLookup(t *testing.T) {
	source := &cacheOrder{
		hidden: "hidden", Title: "by json name", Name: "by Go name", Label: "by gql name",
		Untagged: "untagged", Other: "other", Skipped: "skipped", LastTitle: "last", NoOutput: "secret",
	}
	cases := []struct {
		field string
		want  interface{}
	}{
		{"name", "by json name"},
		{"NAME", "by Go name"},
		{"title", "by json name"},
		{"untagged", "untagged"},
		{"other", "other"},
		{"alias", "other"},
		{"skipped", "skipped"},
		{"hidden", nil},
		{"missing", nil},
		// A gql name left out of the output does not match.
		{"secret", nil},
		// An empty name matches the first exported field without a name
		// in a gql tag, as it always has.
		{"", "by json name"},
	}
	for round := range 2 {
		for _, c := range cases {
			got, err := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: c.field}})
			if err != nil || got != c.want {
				t.Errorf("round %d, %q: got %v, %v, want %v", round, c.field, got, err, c.want)
			}
		}
	}
	// A value and a pointer of the type share the lookup.
	if got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: *source, Info: graphql.ResolveInfo{FieldName: "name"}}); got != "by json name" {
		t.Errorf("value: %v", got)
	}
}

// Names beyond what the cache keeps for a type are still looked up, with
// the same result.
func TestDefaultResolveFn_CachedLookupLimit(t *testing.T) {
	type small struct{ A, B string }
	source := small{A: "a", B: "b"}
	for i := range 200 {
		got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: fmt.Sprint("missing", i)}})
		if got != nil {
			t.Fatalf("missing%d: %v", i, got)
		}
	}
	for _, name := range []string{"a", "B", "b"} {
		if got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: name}}); got != strings.ToLower(name) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// cacheWide has many fields, looked up concurrently by name.
type cacheWide struct {
	F0, F1, F2, F3, F4, F5, F6, F7, F8, F9 int
}

// Concurrent first lookups of different names of one type each get their
// own field.
func TestDefaultResolveFn_CachedLookupConcurrent(t *testing.T) {
	source := cacheWide{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	var wg sync.WaitGroup
	for g := range 20 {
		wg.Go(func() {
			for i := range 10 {
				name := fmt.Sprintf("f%d", (i+g)%10)
				got, _ := graphql.DefaultResolveFn(graphql.ResolveParams{Source: source, Info: graphql.ResolveInfo{FieldName: name}})
				if got != (i+g)%10 {
					t.Errorf("%s: %v", name, got)
				}
			}
		})
	}
	wg.Wait()
}
