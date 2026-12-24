package unit_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

type connBook struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type connAuthor struct {
	Name string `json:"name"`
}

func TestConnectionOf_Types(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	books := graphql.ConnectionOf[connBook](reg, graphql.ConnectionOfConfig{})
	authors := graphql.ConnectionOf[*connAuthor](reg, graphql.ConnectionOfConfig{Name: "AuthorList"})
	if books.Name() != "connBookConnection" || authors.Name() != "AuthorList" {
		t.Errorf("names = %v, %v", books.Name(), authors.Name())
	}
	if again := graphql.ConnectionOf[connBook](reg, graphql.ConnectionOfConfig{Name: "connBookConnection"}); again != books {
		t.Error("a second ConnectionOf for the same type derived another object")
	}
	edge := graphql.GetNamed(books.Fields()["edges"].Type).(*graphql.Object)
	authorEdge := graphql.GetNamed(authors.Fields()["edges"].Type).(*graphql.Object)
	if edge.Name() != "connBookEdge" || authorEdge.Name() != "AuthorListEdge" {
		t.Errorf("edge names = %v, %v", edge.Name(), authorEdge.Name())
	}
	pageInfo := graphql.GetNamed(books.Fields()["pageInfo"].Type).(*graphql.Object)
	if pageInfo.Name() != "PageInfo" || graphql.GetNamed(authors.Fields()["pageInfo"].Type) != graphql.Named(pageInfo) {
		t.Error("the connections do not share one PageInfo")
	}
	for object, want := range map[*graphql.Object]map[string]string{
		books:    {"edges": "[connBookEdge]", "pageInfo": "PageInfo!", "totalCount": "Int"},
		edge:     {"node": "connBook", "cursor": "String!"},
		pageInfo: {"hasNextPage": "Boolean!", "hasPreviousPage": "Boolean!", "startCursor": "String", "endCursor": "String"},
	} {
		for name, typ := range want {
			if got := object.Fields()[name].Type.String(); got != typ {
				t.Errorf("%s.%s: %s, want %s", object.Name(), name, got, typ)
			}
		}
	}
	if graphql.GetNamed(edge.Fields()["node"].Type) != graphql.ObjectOf[connBook](reg, graphql.ObjectOfConfig{}) {
		t.Error("node does not use the object type of the registry")
	}
	for _, object := range []*graphql.Object{books, authors, edge} {
		if err := object.Error(); err != nil {
			t.Error(err)
		}
	}
}

func TestConnectionOf_Errors(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	graphql.ConnectionOf[connBook](reg, graphql.ConnectionOfConfig{})
	type connBad struct{ C chan int }
	type connShelf struct{ ID int }
	graphql.ObjectOf[connShelf](reg, graphql.ObjectOfConfig{Name: "ShelfEdge"})
	cases := []struct {
		name string
		conn *graphql.Object
		want string
	}{
		{"not a struct", graphql.ConnectionOf[string](reg, graphql.ConnectionOfConfig{}), "string"},
		{"another name", graphql.ConnectionOf[connBook](reg, graphql.ConnectionOfConfig{Name: "Books"}), "already named connBookConnection, not Books"},
		{"invalid item", graphql.ConnectionOf[connBad](reg, graphql.ConnectionOfConfig{}), "chan int"},
		{"name taken", graphql.ConnectionOf[connAuthor](reg, graphql.ConnectionOfConfig{Name: "connBookEdge"}), "both derive a type named connBookEdge"},
		{"connection name of another", graphql.ConnectionOf[connAuthor](reg, graphql.ConnectionOfConfig{Name: "connBookConnection"}), "both derive a type named connBookConnection"},
		{"edge name taken", graphql.ConnectionOf[connAuthor](reg, graphql.ConnectionOfConfig{Name: "ShelfConnection"}), "both derive a type named ShelfEdge"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.conn.Error(); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to contain %q", err, c.want)
			}
		})
	}

	// A failed derivation is not kept: another call derives again, and a
	// connection refused under a taken name is derived under its default.
	first := graphql.ConnectionOf[connBad](reg, graphql.ConnectionOfConfig{})
	second := graphql.ConnectionOf[connBad](reg, graphql.ConnectionOfConfig{})
	if first == second {
		t.Error("the invalid connection was cached")
	}
	if conn := graphql.ConnectionOf[connAuthor](reg, graphql.ConnectionOfConfig{}); conn.Error() != nil || conn.Name() != "connAuthorConnection" {
		t.Errorf("after refused names: %v, %v", conn.Name(), conn.Error())
	}

	// A connection named PageInfo is refused, on a registry that has no
	// PageInfo yet too.
	fresh := graphql.NewTypeRegistry()
	if err := graphql.ConnectionOf[connBook](fresh, graphql.ConnectionOfConfig{Name: "PageInfo"}).Error(); err == nil || !strings.Contains(err.Error(), "both derive a type named PageInfo") {
		t.Errorf("err = %v, want the name PageInfo refused", err)
	}

	// A connection refused for its own name leaves the name PageInfo free.
	free := graphql.NewTypeRegistry()
	graphql.ObjectOf[connAuthor](free, graphql.ObjectOfConfig{Name: "BookConnection"})
	if err := graphql.ConnectionOf[connBook](free, graphql.ConnectionOfConfig{Name: "BookConnection"}).Error(); err == nil {
		t.Fatal("a taken connection name was accepted")
	}
	type pageInfoUser struct{ ID int }
	if err := graphql.ObjectOf[pageInfoUser](free, graphql.ObjectOfConfig{Name: "PageInfo"}).Error(); err != nil {
		t.Errorf("PageInfo taken by a refused connection: %v", err)
	}

	// A type of the registry named PageInfo leaves no name for the one of
	// the connections.
	other := graphql.NewTypeRegistry()
	type PageInfo struct{ Cursor string }
	graphql.ObjectOf[PageInfo](other, graphql.ObjectOfConfig{})
	if err := graphql.ConnectionOf[connBook](other, graphql.ConnectionOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "named PageInfo") {
		t.Errorf("err = %v, want the PageInfo name taken", err)
	}

	// A connection becomes invalid with its object type.
	type connLate struct{ ID int }
	late := graphql.ConnectionOf[connLate](reg, graphql.ConnectionOfConfig{})
	if err := graphql.ConfigureType[connLate](reg, graphql.ScalarOfConfig{Scalar: graphql.String}); err == nil {
		t.Fatal("ConfigureType of a derived type succeeded")
	}
	if late.Error() == nil {
		t.Error("the connection is still valid after its object type was refused")
	}
}

func TestOffsetCursor(t *testing.T) {
	// The cursors of graphql-relay-js.
	if got := graphql.OffsetCursor(0); got != "YXJyYXljb25uZWN0aW9uOjA=" {
		t.Errorf("OffsetCursor(0) = %s", got)
	}
	if got, err := graphql.CursorOffset("YXJyYXljb25uZWN0aW9uOjQ="); got != 4 || err != nil {
		t.Errorf("CursorOffset = %d, %v; want 4", got, err)
	}
	for _, offset := range []int{0, 1, 99, 123456} {
		if got, err := graphql.CursorOffset(graphql.OffsetCursor(offset)); got != offset || err != nil {
			t.Errorf("round trip of %d: %d, %v", offset, got, err)
		}
	}
	for _, cursor := range []string{"", "not base64!", "Zm9vOjE=", "YXJyYXljb25uZWN0aW9uOng="} {
		if _, err := graphql.CursorOffset(cursor); err == nil || !strings.Contains(err.Error(), "invalid cursor") {
			t.Errorf("CursorOffset(%q): err = %v, want an invalid cursor", cursor, err)
		}
	}
}

func connPage(c graphql.Connection[string]) string {
	var nodes []string
	for _, edge := range c.Edges {
		nodes = append(nodes, edge.Node)
	}
	cursor := func(s *string) string {
		if s == nil {
			return "-"
		}
		offset, err := graphql.CursorOffset(*s)
		if err != nil {
			return "<invalid cursor>"
		}
		return string(rune('0' + offset))
	}
	return strings.Join(nodes, "") + " prev=" + map[bool]string{true: "y", false: "n"}[c.PageInfo.HasPreviousPage] +
		" next=" + map[bool]string{true: "y", false: "n"}[c.PageInfo.HasNextPage] +
		" " + cursor(c.PageInfo.StartCursor) + cursor(c.PageInfo.EndCursor)
}

// The cases of connectionFromArray in graphql-relay-js, over A to E.
func TestConnectionFromSlice(t *testing.T) {
	letters := []string{"A", "B", "C", "D", "E"}
	n := func(v int) *int { return &v }
	c := func(offset int) *string { s := graphql.OffsetCursor(offset); return &s }
	cases := []struct {
		name string
		args graphql.ConnectionArgs
		want string
	}{
		{"all", graphql.ConnectionArgs{}, "ABCDE prev=n next=n 04"},
		{"first 2", graphql.ConnectionArgs{First: n(2)}, "AB prev=n next=y 01"},
		{"first 10", graphql.ConnectionArgs{First: n(10)}, "ABCDE prev=n next=n 04"},
		{"last 2", graphql.ConnectionArgs{Last: n(2)}, "DE prev=y next=n 34"},
		{"last 10", graphql.ConnectionArgs{Last: n(10)}, "ABCDE prev=n next=n 04"},
		{"first 2 after A", graphql.ConnectionArgs{First: n(2), After: c(0)}, "BC prev=n next=y 12"},
		{"first 6 after A", graphql.ConnectionArgs{First: n(6), After: c(0)}, "BCDE prev=n next=n 14"},
		{"first 2 before E", graphql.ConnectionArgs{First: n(2), Before: c(4)}, "AB prev=n next=y 01"},
		{"first 6 before E", graphql.ConnectionArgs{First: n(6), Before: c(4)}, "ABCD prev=n next=n 03"},
		{"last 2 before E", graphql.ConnectionArgs{Last: n(2), Before: c(4)}, "CD prev=y next=n 23"},
		{"last 6 before E", graphql.ConnectionArgs{Last: n(6), Before: c(4)}, "ABCD prev=n next=n 03"},
		{"last 2 after A", graphql.ConnectionArgs{Last: n(2), After: c(0)}, "DE prev=y next=n 34"},
		{"first 2 after A before E", graphql.ConnectionArgs{First: n(2), After: c(0), Before: c(4)}, "BC prev=n next=y 12"},
		{"first 4 after A before E", graphql.ConnectionArgs{First: n(4), After: c(0), Before: c(4)}, "BCD prev=n next=n 13"},
		{"last 2 after A before E", graphql.ConnectionArgs{Last: n(2), After: c(0), Before: c(4)}, "CD prev=y next=n 23"},
		{"first 3 last 2", graphql.ConnectionArgs{First: n(3), Last: n(2)}, "BC prev=y next=y 12"},
		{"first 0", graphql.ConnectionArgs{First: n(0)}, " prev=n next=y --"},
		{"after out of range", graphql.ConnectionArgs{First: n(2), After: c(1000)}, "AB prev=n next=y 01"},
		{"before out of range", graphql.ConnectionArgs{Last: n(2), Before: c(-1)}, "DE prev=y next=n 34"},
		{"first MaxInt after A", graphql.ConnectionArgs{First: n(math.MaxInt), After: c(0)}, "BCDE prev=n next=n 14"},
		{"last 1 after MaxInt", graphql.ConnectionArgs{Last: n(1), After: c(math.MaxInt)}, "E prev=n next=n 44"},
	}
	for _, tc := range cases {
		got, err := graphql.ConnectionFromSlice(letters, tc.args)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if s := connPage(got); s != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, s, tc.want)
		}
		if got.TotalCount != nil {
			t.Errorf("%s: TotalCount = %d, want nil", tc.name, *got.TotalCount)
		}
	}

	empty, err := graphql.ConnectionFromSlice([]string(nil), graphql.ConnectionArgs{First: n(2)})
	if err != nil || empty.Edges == nil || len(empty.Edges) != 0 || connPage(empty) != " prev=n next=n --" {
		t.Errorf("empty: %+v, %v", empty, err)
	}

	bad := "nope"
	for name, args := range map[string]graphql.ConnectionArgs{
		`"first" must be a non-negative`: {First: n(-1)},
		`"last" must be a non-negative`:  {Last: n(-1)},
		`invalid cursor "nope"`:          {After: &bad},
		`invalid cursor`:                 {Before: &bad},
	} {
		if _, err := graphql.ConnectionFromSlice(letters, args); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("err = %v, want it to contain %s", err, name)
		}
	}
}

func TestConnectionOf_Resolve(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	conn := graphql.ConnectionOf[connBook](reg, graphql.ConnectionOfConfig{})
	three := 3
	value := func(v interface{}) *graphql.Field {
		return &graphql.Field{Type: conn, Resolve: func(graphql.ResolveParams) (interface{}, error) { return v, nil }}
	}
	page, err := graphql.ConnectionFromSlice([]connBook{{1, "Dune"}, {2, "Emma"}}, graphql.ConnectionArgs{})
	if err != nil {
		t.Fatal(err)
	}
	page.TotalCount = &three
	fields := graphql.Fields{
		"empty": value(graphql.Connection[connBook]{}),
		"books": value(&page),
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		empty { edges { cursor } pageInfo { hasNextPage startCursor } totalCount }
		books { edges { cursor node { title } } pageInfo { hasNextPage hasPreviousPage startCursor endCursor } totalCount }
	}`}))
	want := `{"data":{"books":{"edges":[{"cursor":"YXJyYXljb25uZWN0aW9uOjA=","node":{"title":"Dune"}},{"cursor":"YXJyYXljb25uZWN0aW9uOjE=","node":{"title":"Emma"}}],` +
		`"pageInfo":{"endCursor":"YXJyYXljb25uZWN0aW9uOjE=","hasNextPage":false,"hasPreviousPage":false,"startCursor":"YXJyYXljb25uZWN0aW9uOjA="},"totalCount":3},` +
		`"empty":{"edges":[],"pageInfo":{"hasNextPage":false,"startCursor":null},"totalCount":null}}}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
}
