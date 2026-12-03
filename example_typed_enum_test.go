package graphql_test

import (
	"encoding/json"
	"fmt"

	"github.com/gql-go/graphql"
)

type exampleStatus string

const (
	exampleDraft     exampleStatus = "draft"
	examplePublished exampleStatus = "published"
)

// Every value has the Go type of the enum, so a value of another type, such
// as the plain string "published", does not compile.
func ExampleTypedEnum() {
	statusType := graphql.TypedEnum(graphql.TypedEnumConfig[exampleStatus]{
		Name: "Status",
		Values: map[string]graphql.TypedEnumValue[exampleStatus]{
			"DRAFT":     {Value: exampleDraft},
			"PUBLISHED": {Value: examplePublished, Description: "Visible to readers."},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"status": &graphql.Field{
					Type: statusType,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return examplePublished, nil
					},
				},
			},
		}),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ status }`})
	out, _ := json.Marshal(result)
	fmt.Println(string(out))
	// Output:
	// {"data":{"status":"PUBLISHED"}}
}
