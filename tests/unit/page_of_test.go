package unit_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

type pageBook struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type pageAuthor struct {
	Name string `json:"name"`
}

func pageDo(t *testing.T, fields graphql.Fields, query string) string {
	t.Helper()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: fields}),
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(graphql.Do(graphql.Params{Schema: schema, RequestString: query}))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestPageOf_Types(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	books := graphql.PageOf[pageBook](reg, graphql.PageOfConfig{})
	authors := graphql.PageOf[*pageAuthor](reg, graphql.PageOfConfig{})
	if books.Name() != "pageBookPage" || authors.Name() != "pageAuthorPage" {
		t.Errorf("names = %v, %v", books.Name(), authors.Name())
	}
	if again := graphql.PageOf[pageBook](reg, graphql.PageOfConfig{}); again != books {
		t.Error("a second PageOf for the same type derived another object")
	}
	if again := graphql.PageOf[pageBook](reg, graphql.PageOfConfig{Name: "pageBookPage"}); again != books {
		t.Error("the same name derived another object")
	}
	fields := books.Fields()
	for name, want := range map[string]string{"items": "[pageBook!]!", "hasNextPage": "Boolean!", "totalCount": "Int"} {
		if got := fields[name].Type.String(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if item := graphql.GetNamed(fields["items"].Type); item != graphql.ObjectOf[pageBook](reg, graphql.ObjectOfConfig{}) {
		t.Error("items do not use the object type of the registry")
	}
	if err := books.Error(); err != nil {
		t.Error(err)
	}
}

func TestPageOf_Name(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	if err := graphql.ConfigureType[pageBook](reg, graphql.ObjectOfConfig{Name: "Book"}); err != nil {
		t.Fatal(err)
	}
	if got := graphql.PageOf[pageBook](reg, graphql.PageOfConfig{}).Name(); got != "BookPage" {
		t.Errorf("default name = %s, want BookPage after the item type", got)
	}
	named := graphql.PageOf[pageAuthor](reg, graphql.PageOfConfig{Name: "AuthorList"})
	if named.Name() != "AuthorList" || named.Error() != nil {
		t.Errorf("explicit name = %s, err = %v", named.Name(), named.Error())
	}
}

func TestPageOf_Errors(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	graphql.PageOf[pageBook](reg, graphql.PageOfConfig{})
	type pageBookPage struct{ ID int }
	cases := []struct {
		name string
		page *graphql.Object
		want string
	}{
		{"not a struct", graphql.PageOf[int](reg, graphql.PageOfConfig{}), "int"},
		{"another name", graphql.PageOf[pageBook](reg, graphql.PageOfConfig{Name: "Books"}), "already named pageBookPage, not Books"},
		{"name taken", graphql.PageOf[pageAuthor](reg, graphql.PageOfConfig{Name: "pageBook"}), "both derive a type named pageBook"},
		{"invalid name", graphql.PageOf[pageAuthor](reg, graphql.PageOfConfig{Name: "a-b"}), "a-b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.page.Error(); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to contain %q", err, c.want)
			}
		})
	}
	// A refused name is not kept: the page of pageAuthor is derived under its
	// default name afterwards.
	if page := graphql.PageOf[pageAuthor](reg, graphql.PageOfConfig{}); page.Error() != nil || page.Name() != "pageAuthorPage" {
		t.Errorf("after a refused name: %v, %v", page.Name(), page.Error())
	}
	// An invalid object type of the items makes the page invalid, with its
	// error, and nothing is kept for it.
	type pageBad struct{ C chan int }
	first := graphql.PageOf[pageBad](reg, graphql.PageOfConfig{})
	second := graphql.PageOf[pageBad](reg, graphql.PageOfConfig{})
	if first == second {
		t.Error("the invalid page was cached")
	}
	for i, page := range []*graphql.Object{first, second} {
		if err := page.Error(); err == nil || !strings.Contains(err.Error(), "chan int") {
			t.Errorf("call %d: err = %v, want the item's error", i, err)
		}
	}
	type pageLeaf struct{ V string }
	if err := graphql.ConfigureType[pageLeaf](reg, graphql.ScalarOfConfig{Scalar: graphql.String}); err != nil {
		t.Fatal(err)
	}
	if err := graphql.PageOf[pageLeaf](reg, graphql.PageOfConfig{Name: "LeafPage"}).Error(); err == nil || !strings.Contains(err.Error(), "scalar or enum") {
		t.Errorf("err = %v, want the item configured as a scalar", err)
	}

	// A page becomes invalid with its object type, when the type is
	// configured afterwards.
	type pageLate struct{ ID int }
	late := graphql.PageOf[pageLate](reg, graphql.PageOfConfig{})
	if late.Error() != nil {
		t.Fatal(late.Error())
	}
	if err := graphql.ConfigureType[pageLate](reg, graphql.ScalarOfConfig{Scalar: graphql.String}); err == nil {
		t.Fatal("ConfigureType of a derived type succeeded")
	}
	if late.Error() == nil {
		t.Error("the page is still valid after its object type was refused")
	}

	// A struct derived later under the name of a page is refused.
	if err := graphql.ObjectOf[pageBookPage](reg, graphql.ObjectOfConfig{}).Error(); err == nil || !strings.Contains(err.Error(), "pageBookPage") {
		t.Errorf("err = %v, want the name taken by the page", err)
	}
}

func TestPageOf_Resolve(t *testing.T) {
	reg := graphql.NewTypeRegistry()
	page := graphql.PageOf[pageBook](reg, graphql.PageOfConfig{})
	zero, three := 0, 3
	// Items behind pointers to pointers resolve too.
	book := &pageBook{4, "Kim"}
	if graphql.PageOf[**pageBook](reg, graphql.PageOfConfig{}) != page {
		t.Error("a pointer to a pointer derived another page")
	}
	value := func(v interface{}) *graphql.Field {
		return &graphql.Field{Type: page, Resolve: func(graphql.ResolveParams) (interface{}, error) { return v, nil }}
	}
	fields := graphql.Fields{
		"empty":    value(graphql.Page[pageBook]{}),
		"zero":     value(graphql.Page[pageBook]{Items: []pageBook{}, TotalCount: &zero}),
		"full":     value(&graphql.Page[pageBook]{Items: []pageBook{{1, "Dune"}}, HasNextPage: true, TotalCount: &three}),
		"fromMap":  value(map[string]interface{}{"items": []pageBook{{2, "Emma"}}, "hasNextPage": false}),
		"pointers": value(graphql.Page[**pageBook]{Items: []**pageBook{&book}}),
	}
	got := pageDo(t, fields, `{
		empty { items { id } hasNextPage totalCount }
		zero { items { id } totalCount }
		full { items { id title } hasNextPage totalCount }
		fromMap { items { title } hasNextPage totalCount }
		pointers { items { id title } }
	}`)
	want := `{"data":{"empty":{"hasNextPage":false,"items":[],"totalCount":null},` +
		`"fromMap":{"hasNextPage":false,"items":[{"title":"Emma"}],"totalCount":null},` +
		`"full":{"hasNextPage":true,"items":[{"id":1,"title":"Dune"}],"totalCount":3},` +
		`"pointers":{"items":[{"id":4,"title":"Kim"}]},` +
		`"zero":{"items":[],"totalCount":0}}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A total outside the Int range is serialized as any Int: a field error
// with strict serialization.
func TestPageOf_TotalCountRange(t *testing.T) {
	page := graphql.PageOf[pageBook](graphql.NewTypeRegistry(), graphql.PageOfConfig{})
	big := 1 << 31
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"books": &graphql.Field{Type: page, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return graphql.Page[pageBook]{TotalCount: &big}, nil
			}},
		}}),
		Serialization: graphql.SerializationConfig{Mode: graphql.SerializationStrict},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books { totalCount } }`})
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "2147483648") {
		t.Errorf("errors = %v, want one for the total out of range", result.Errors)
	}
}
