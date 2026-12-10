package graphql_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

// strictBare has a gql tag that is not in the format of this package: a bare
// word is an option, not a name.
type strictBare struct {
	Pages int `gql:"pages"`
}

type strictBase struct {
	Level int `gql:"level"`
}

// strictEmbedded has the bad tag in a struct it embeds.
type strictEmbedded struct {
	strictBase
	Pages int
}

// strictBadName has a gql name that a GraphQL field cannot have.
type strictBadName struct {
	Pages int `gql:"name:bad-name"`
}

type strictGood struct {
	Pages int `gql:"name:pages"`
}

type strictNested struct {
	Filter strictBare `gql:"name:filter"`
}

func strictTagsSchema(t *testing.T, strict bool, source interface{}) graphql.Schema {
	t.Helper()
	book := graphql.NewObject(graphql.ObjectConfig{Name: "Book", Fields: graphql.Fields{
		"pages": {Type: graphql.Int},
	}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"book": {Type: book, Resolve: func(graphql.ResolveParams) (interface{}, error) {
				return source, nil
			}},
		}}),
		DefaultResolver: graphql.DefaultResolverConfig{StrictTags: strict},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestStrictTags_DefaultResolver(t *testing.T) {
	for name, test := range map[string]struct {
		strict  bool
		source  interface{}
		wantErr string
	}{
		"lenient":           {source: strictBare{Pages: 1}},
		"strict":            {strict: true, source: strictBare{Pages: 1}, wantErr: `field Pages of graphql_test.strictBare: unknown gql tag option "pages"`},
		"strict pointer":    {strict: true, source: &strictBare{Pages: 1}, wantErr: `unknown gql tag option "pages"`},
		"strict embedded":   {strict: true, source: strictEmbedded{Pages: 1}, wantErr: `field Level of graphql_test.strictBase: unknown gql tag option "level"`},
		"lenient embedded":  {source: strictEmbedded{Pages: 1}},
		"strict, valid tag": {strict: true, source: strictGood{Pages: 1}},
		"strict, bad name":  {strict: true, source: strictBadName{Pages: 1}, wantErr: `field Pages of graphql_test.strictBadName: Names must match`},
		"lenient, bad name": {source: strictBadName{Pages: 1}},
		"strict, map":       {strict: true, source: map[string]interface{}{"pages": 1}},
	} {
		schema := strictTagsSchema(t, test.strict, test.source)
		// Twice, so that the second run reads the cached check.
		for range 2 {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ book { pages } }`})
			if test.wantErr == "" {
				want := map[string]interface{}{"book": map[string]interface{}{"pages": 1}}
				if len(result.Errors) > 0 || !reflect.DeepEqual(result.Data, want) {
					t.Errorf("%s: %v %v", name, result.Data, result.Errors)
				}
				continue
			}
			if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, test.wantErr) {
				t.Errorf("%s: errors %v, want %q", name, result.Errors, test.wantErr)
			}
		}
	}
}

func TestStrictTags_ArgsAs(t *testing.T) {
	var got []string
	record := func(err error) {
		if err != nil {
			got = append(got, err.Error())
		} else {
			got = append(got, "")
		}
	}
	for _, strict := range []bool{false, true} {
		schema, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
				"books": {
					Type: graphql.Int,
					Args: graphql.FieldConfigArgument{
						"pages":  {Type: graphql.Int},
						"filter": {Type: graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{"pages": {Type: graphql.Int}}})},
					},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						_, err := graphql.ArgsAs[strictBare](p)
						record(err)
						_, _, err = graphql.ArgsAsGiven[strictBare](p)
						record(err)
						_, err = graphql.ArgsAs[strictNested](p)
						record(err)
						_, err = graphql.ArgsAs[strictGood](p)
						record(err)
						return 1, nil
					},
				},
			}}),
			DefaultResolver: graphql.DefaultResolverConfig{StrictTags: strict},
		})
		if err != nil {
			t.Fatal(err)
		}
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ books(pages: 2, filter: { pages: 3 }) }`})
		if len(result.Errors) > 0 {
			t.Fatal(result.Errors)
		}
	}
	bare := `graphql: field Pages of graphql_test.strictBare: unknown gql tag option "pages"`
	want := []string{"", "", "", "", bare, bare, bare, ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("errors\n got %q\nwant %q", got, want)
	}
	// Without a schema, as on a ResolveParams built by hand, tags are lenient.
	if _, err := graphql.ArgsAs[strictBare](graphql.ResolveParams{Args: map[string]interface{}{"pages": 2}}); err != nil {
		t.Errorf("by hand: %v", err)
	}
}
