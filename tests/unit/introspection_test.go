package unit_test

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/testutil"
)

func g(t *testing.T, p graphql.Params) *graphql.Result {
	return graphql.Do(p)
}

func TestIntrospection_ExecutesAnIntrospectionQuery(t *testing.T) {
	emptySchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "QueryRoot",
			Fields: graphql.Fields{
				"onlyField": &graphql.Field{
					Type: graphql.String,
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	expectedDataSubSet := map[string]interface{}{
		"__schema": map[string]interface{}{
			"mutationType":     nil,
			"subscriptionType": nil,
			"queryType": map[string]interface{}{
				"name": "QueryRoot",
			},
			"types": []interface{}{
				map[string]interface{}{
					"kind":          "OBJECT",
					"name":          "QueryRoot",
					"inputFields":   nil,
					"interfaces":    []interface{}{},
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind": "OBJECT",
					"name": "__Schema",
					"fields": []interface{}{
						map[string]interface{}{
							"name": "types",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "LIST",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind": "NON_NULL",
										"name": nil,
										"ofType": map[string]interface{}{
											"kind": "OBJECT",
											"name": "__Type",
										},
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "queryType",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "OBJECT",
									"name": "__Type",
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "mutationType",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "OBJECT",
								"name": "__Type",
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "subscriptionType",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "OBJECT",
								"name": "__Type",
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "directives",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "LIST",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind": "NON_NULL",
										"name": nil,
										"ofType": map[string]interface{}{
											"kind": "OBJECT",
											"name": "__Directive",
										},
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
					},
					"inputFields":   nil,
					"interfaces":    []interface{}{},
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind": "OBJECT",
					"name": "__Type",
					"fields": []interface{}{
						map[string]interface{}{
							"name": "kind",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "ENUM",
									"name":   "__TypeKind",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "name",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "description",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "fields",
							"args": []interface{}{
								map[string]interface{}{
									"name": "includeDeprecated",
									"type": map[string]interface{}{
										"kind":   "SCALAR",
										"name":   "Boolean",
										"ofType": nil,
									},
									"defaultValue": "false",
								},
							},
							"type": map[string]interface{}{
								"kind": "LIST",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "NON_NULL",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind":   "OBJECT",
										"name":   "__Field",
										"ofType": nil,
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "interfaces",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "LIST",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "NON_NULL",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind":   "OBJECT",
										"name":   "__Type",
										"ofType": nil,
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "possibleTypes",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "LIST",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "NON_NULL",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind":   "OBJECT",
										"name":   "__Type",
										"ofType": nil,
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "enumValues",
							"args": []interface{}{
								map[string]interface{}{
									"name": "includeDeprecated",
									"type": map[string]interface{}{
										"kind":   "SCALAR",
										"name":   "Boolean",
										"ofType": nil,
									},
									"defaultValue": "false",
								},
							},
							"type": map[string]interface{}{
								"kind": "LIST",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "NON_NULL",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind":   "OBJECT",
										"name":   "__EnumValue",
										"ofType": nil,
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "inputFields",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "LIST",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "NON_NULL",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind":   "OBJECT",
										"name":   "__InputValue",
										"ofType": nil,
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "ofType",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "OBJECT",
								"name":   "__Type",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
					},
					"inputFields":   nil,
					"interfaces":    []interface{}{},
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind":        "ENUM",
					"name":        "__TypeKind",
					"fields":      nil,
					"inputFields": nil,
					"interfaces":  nil,
					"enumValues": []interface{}{
						map[string]interface{}{
							"name":              "SCALAR",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "OBJECT",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "INTERFACE",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "UNION",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "ENUM",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "INPUT_OBJECT",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "LIST",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "NON_NULL",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
					},
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind":          "SCALAR",
					"name":          "String",
					"fields":        nil,
					"inputFields":   nil,
					"interfaces":    nil,
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind":          "SCALAR",
					"name":          "Boolean",
					"fields":        nil,
					"inputFields":   nil,
					"interfaces":    nil,
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind": "OBJECT",
					"name": "__Field",
					"fields": []interface{}{
						map[string]interface{}{
							"name": "name",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "String",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "description",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "args",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "LIST",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind": "NON_NULL",
										"name": nil,
										"ofType": map[string]interface{}{
											"kind": "OBJECT",
											"name": "__InputValue",
										},
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "type",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "OBJECT",
									"name":   "__Type",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "isDeprecated",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "Boolean",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "deprecationReason",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
					},
					"inputFields":   nil,
					"interfaces":    []interface{}{},
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind": "OBJECT",
					"name": "__InputValue",
					"fields": []interface{}{
						map[string]interface{}{
							"name": "name",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "String",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "description",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "type",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "OBJECT",
									"name":   "__Type",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "defaultValue",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
					},
					"inputFields":   nil,
					"interfaces":    []interface{}{},
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind": "OBJECT",
					"name": "__EnumValue",
					"fields": []interface{}{
						map[string]interface{}{
							"name": "name",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "String",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "description",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "isDeprecated",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "Boolean",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "deprecationReason",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
					},
					"inputFields":   nil,
					"interfaces":    []interface{}{},
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind": "OBJECT",
					"name": "__Directive",
					"fields": []interface{}{
						map[string]interface{}{
							"name": "name",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "String",
									"ofType": nil,
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "description",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "locations",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "LIST",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind": "NON_NULL",
										"name": nil,
										"ofType": map[string]interface{}{
											"kind": "ENUM",
											"name": "__DirectiveLocation",
										},
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "args",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind": "LIST",
									"name": nil,
									"ofType": map[string]interface{}{
										"kind": "NON_NULL",
										"name": nil,
										"ofType": map[string]interface{}{
											"kind": "OBJECT",
											"name": "__InputValue",
										},
									},
								},
							},
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name": "onOperation",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "Boolean",
									"ofType": nil,
								},
							},
							"isDeprecated":      true,
							"deprecationReason": "Use `locations`.",
						},
						map[string]interface{}{
							"name": "onFragment",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "Boolean",
									"ofType": nil,
								},
							},
							"isDeprecated":      true,
							"deprecationReason": "Use `locations`.",
						},
						map[string]interface{}{
							"name": "onField",
							"args": []interface{}{},
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "Boolean",
									"ofType": nil,
								},
							},
							"isDeprecated":      true,
							"deprecationReason": "Use `locations`.",
						},
					},
					"inputFields":   nil,
					"interfaces":    []interface{}{},
					"enumValues":    nil,
					"possibleTypes": nil,
				},
				map[string]interface{}{
					"kind":        "ENUM",
					"name":        "__DirectiveLocation",
					"fields":      nil,
					"inputFields": nil,
					"interfaces":  nil,
					"enumValues": []interface{}{
						map[string]interface{}{
							"name":              "QUERY",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "MUTATION",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "SUBSCRIPTION",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "FIELD",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "FRAGMENT_DEFINITION",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "FRAGMENT_SPREAD",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
						map[string]interface{}{
							"name":              "INLINE_FRAGMENT",
							"isDeprecated":      false,
							"deprecationReason": nil,
						},
					},
					"possibleTypes": nil,
				},
			},
			"directives": []interface{}{
				map[string]interface{}{
					"name": "include",
					"locations": []interface{}{
						"FIELD",
						"FRAGMENT_SPREAD",
						"INLINE_FRAGMENT",
					},
					"args": []interface{}{
						map[string]interface{}{
							"defaultValue": nil,
							"name":         "if",
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "Boolean",
									"ofType": nil,
								},
							},
						},
					},
					// deprecated, but included for coverage till removed
					"onOperation": false,
					"onFragment":  true,
					"onField":     true,
				},
				map[string]interface{}{
					"name": "skip",
					"locations": []interface{}{
						"FIELD",
						"FRAGMENT_SPREAD",
						"INLINE_FRAGMENT",
					},
					"args": []interface{}{
						map[string]interface{}{
							"defaultValue": nil,
							"name":         "if",
							"type": map[string]interface{}{
								"kind": "NON_NULL",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "Boolean",
									"ofType": nil,
								},
							},
						},
					},
					// deprecated, but included for coverage till removed
					"onOperation": false,
					"onFragment":  true,
					"onField":     true,
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        emptySchema,
		RequestString: testutil.IntrospectionQuery,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expectedDataSubSet) {
		t.Fatalf("unexpected, result does not contain subset of expected data")
	}
}

func TestIntrospection_ExecutesAnInputObject(t *testing.T) {

	testInputObject := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInputObject",
		Fields: graphql.InputObjectConfigFieldMap{
			"a": &graphql.InputObjectFieldConfig{
				Type:         graphql.String,
				DefaultValue: "foo",
			},
			"b": &graphql.InputObjectFieldConfig{
				Type: graphql.NewList(graphql.String),
			},
		},
	})
	testType := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestType",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"complex": &graphql.ArgumentConfig{
						Type: testInputObject,
					},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Args["complex"], nil
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: testType,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        __schema {
          types {
            kind
            name
            inputFields {
              name
              type { ...TypeRef }
              defaultValue
            }
          }
        }
      }

      fragment TypeRef on __Type {
        kind
        name
        ofType {
          kind
          name
          ofType {
            kind
            name
            ofType {
              kind
              name
            }
          }
        }
      }
    `
	expectedDataSubSet := map[string]interface{}{
		"__schema": map[string]interface{}{
			"types": []interface{}{
				map[string]interface{}{
					"kind": "INPUT_OBJECT",
					"name": "TestInputObject",
					"inputFields": []interface{}{
						map[string]interface{}{
							"name": "a",
							"type": map[string]interface{}{
								"kind":   "SCALAR",
								"name":   "String",
								"ofType": nil,
							},
							"defaultValue": `"foo"`,
						},
						map[string]interface{}{
							"name": "b",
							"type": map[string]interface{}{
								"kind": "LIST",
								"name": nil,
								"ofType": map[string]interface{}{
									"kind":   "SCALAR",
									"name":   "String",
									"ofType": nil,
								},
							},
							"defaultValue": nil,
						},
					},
				},
			},
		},
	}

	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expectedDataSubSet) {
		t.Fatalf("unexpected, result does not contain subset of expected data")
	}
}

func TestIntrospection_SupportsThe__TypeRootField(t *testing.T) {

	testType := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestType",
		Fields: graphql.Fields{
			"testField": &graphql.Field{
				Type: graphql.String,
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: testType,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        __type(name: "TestType") {
          name
        }
      }
    `
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"__type": map[string]interface{}{
				"name": "TestType",
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.EqualResults(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestIntrospection_IdentifiesDeprecatedFields(t *testing.T) {

	testType := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestType",
		Fields: graphql.Fields{
			"nonDeprecated": &graphql.Field{
				Type: graphql.String,
			},
			"deprecated": &graphql.Field{
				Type:              graphql.String,
				DeprecationReason: "Removed in 1.0",
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: testType,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        __type(name: "TestType") {
          name
          fields(includeDeprecated: true) {
            name
            isDeprecated,
            deprecationReason
          }
        }
      }
    `
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"__type": map[string]interface{}{
				"name": "TestType",
				"fields": []interface{}{
					map[string]interface{}{
						"name":              "nonDeprecated",
						"isDeprecated":      false,
						"deprecationReason": nil,
					},
					map[string]interface{}{
						"name":              "deprecated",
						"isDeprecated":      true,
						"deprecationReason": "Removed in 1.0",
					},
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expected.Data.(map[string]interface{})) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestIntrospection_RespectsTheIncludeDeprecatedParameterForFields(t *testing.T) {

	testType := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestType",
		Fields: graphql.Fields{
			"nonDeprecated": &graphql.Field{
				Type: graphql.String,
			},
			"deprecated": &graphql.Field{
				Type:              graphql.String,
				DeprecationReason: "Removed in 1.0",
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: testType,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        __type(name: "TestType") {
          name
          trueFields: fields(includeDeprecated: true) {
            name
          }
          falseFields: fields(includeDeprecated: false) {
            name
          }
          omittedFields: fields {
            name
          }
        }
      }
    `
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"__type": map[string]interface{}{
				"name": "TestType",
				"trueFields": []interface{}{
					map[string]interface{}{
						"name": "nonDeprecated",
					},
					map[string]interface{}{
						"name": "deprecated",
					},
				},
				"falseFields": []interface{}{
					map[string]interface{}{
						"name": "nonDeprecated",
					},
				},
				"omittedFields": []interface{}{
					map[string]interface{}{
						"name": "nonDeprecated",
					},
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expected.Data.(map[string]interface{})) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestIntrospection_IdentifiesDeprecatedEnumValues(t *testing.T) {

	testEnum := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"NONDEPRECATED": &graphql.EnumValueConfig{
				Value: 0,
			},
			"DEPRECATED": &graphql.EnumValueConfig{
				Value:             1,
				DeprecationReason: "Removed in 1.0",
			},
			"ALSONONDEPRECATED": &graphql.EnumValueConfig{
				Value: 2,
			},
		},
	})
	testType := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestType",
		Fields: graphql.Fields{
			"testEnum": &graphql.Field{
				Type: testEnum,
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: testType,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        __type(name: "TestEnum") {
          name
          enumValues(includeDeprecated: true) {
            name
            isDeprecated,
            deprecationReason
          }
        }
      }
    `
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"__type": map[string]interface{}{
				"name": "TestEnum",
				"enumValues": []interface{}{
					map[string]interface{}{
						"name":              "NONDEPRECATED",
						"isDeprecated":      false,
						"deprecationReason": nil,
					},
					map[string]interface{}{
						"name":              "DEPRECATED",
						"isDeprecated":      true,
						"deprecationReason": "Removed in 1.0",
					},
					map[string]interface{}{
						"name":              "ALSONONDEPRECATED",
						"isDeprecated":      false,
						"deprecationReason": nil,
					},
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expected.Data.(map[string]interface{})) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestIntrospection_RespectsTheIncludeDeprecatedParameterForEnumValues(t *testing.T) {

	testEnum := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"NONDEPRECATED": &graphql.EnumValueConfig{
				Value: 0,
			},
			"DEPRECATED": &graphql.EnumValueConfig{
				Value:             1,
				DeprecationReason: "Removed in 1.0",
			},
			"ALSONONDEPRECATED": &graphql.EnumValueConfig{
				Value: 2,
			},
		},
	})
	testType := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestType",
		Fields: graphql.Fields{
			"testEnum": &graphql.Field{
				Type: testEnum,
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: testType,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        __type(name: "TestEnum") {
          name
          trueValues: enumValues(includeDeprecated: true) {
            name
          }
          falseValues: enumValues(includeDeprecated: false) {
            name
          }
          omittedValues: enumValues {
            name
          }
        }
      }
    `
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"__type": map[string]interface{}{
				"name": "TestEnum",
				"trueValues": []interface{}{
					map[string]interface{}{
						"name": "NONDEPRECATED",
					},
					map[string]interface{}{
						"name": "DEPRECATED",
					},
					map[string]interface{}{
						"name": "ALSONONDEPRECATED",
					},
				},
				"falseValues": []interface{}{
					map[string]interface{}{
						"name": "NONDEPRECATED",
					},
					map[string]interface{}{
						"name": "ALSONONDEPRECATED",
					},
				},
				"omittedValues": []interface{}{
					map[string]interface{}{
						"name": "NONDEPRECATED",
					},
					map[string]interface{}{
						"name": "ALSONONDEPRECATED",
					},
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expected.Data.(map[string]interface{})) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestIntrospection_FailsAsExpectedOnThe__TypeRootFieldWithoutAnArg(t *testing.T) {

	testType := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestType",
		Fields: graphql.Fields{
			"testField": &graphql.Field{
				Type: graphql.String,
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: testType,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        __type {
          name
        }
      }
    `
	expected := &graphql.Result{
		Errors: []gqlerrors.FormattedError{
			{
				Message: `Field "__type" argument "name" of type "String!" ` +
					`is required but not provided.`,
				Locations: []location.SourceLocation{
					{Line: 3, Column: 9},
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.EqualResults(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestIntrospection_ExposesDescriptionsOnTypesAndFields(t *testing.T) {

	queryRoot := graphql.NewObject(graphql.ObjectConfig{
		Name: "QueryRoot",
		Fields: graphql.Fields{
			"onlyField": &graphql.Field{
				Type: graphql.String,
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryRoot,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        schemaType: __type(name: "__Schema") {
          name,
          description,
          fields {
            name,
            description
          }
        }
      }
    `

	expected := &graphql.Result{
		Data: map[string]interface{}{
			"schemaType": map[string]interface{}{
				"name": "__Schema",
				"description": `A GraphQL Schema defines the capabilities of a GraphQL ` +
					`server. It exposes all available types and directives on ` +
					`the server, as well as the entry points for query, mutation, ` +
					`and subscription operations.`,
				"fields": []interface{}{
					map[string]interface{}{
						"name":        "types",
						"description": "A list of all types supported by this server.",
					},
					map[string]interface{}{
						"name":        "queryType",
						"description": "The type that query operations will be rooted at.",
					},
					map[string]interface{}{
						"name": "mutationType",
						"description": "If this server supports mutation, the type that " +
							"mutation operations will be rooted at.",
					},
					map[string]interface{}{
						"name": "subscriptionType",
						"description": "If this server support subscription, the type that " +
							"subscription operations will be rooted at.",
					},
					map[string]interface{}{
						"name":        "directives",
						"description": "A list of all directives supported by this server.",
					},
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expected.Data.(map[string]interface{})) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestIntrospection_ExposesDescriptionsOnEnums(t *testing.T) {

	queryRoot := graphql.NewObject(graphql.ObjectConfig{
		Name: "QueryRoot",
		Fields: graphql.Fields{
			"onlyField": &graphql.Field{
				Type: graphql.String,
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: queryRoot,
	})
	if err != nil {
		t.Fatalf("Error creating Schema: %v", err.Error())
	}
	query := `
      {
        typeKindType: __type(name: "__TypeKind") {
          name,
          description,
          enumValues {
            name,
            description
          }
        }
      }
    `
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"typeKindType": map[string]interface{}{
				"name":        "__TypeKind",
				"description": "An enum describing what kind of type a given `__Type` is.",
				"enumValues": []interface{}{
					map[string]interface{}{
						"name":        "SCALAR",
						"description": "Indicates this type is a scalar.",
					},
					map[string]interface{}{
						"name":        "OBJECT",
						"description": "Indicates this type is an object. `fields` and `interfaces` are valid fields.",
					},
					map[string]interface{}{
						"name":        "INTERFACE",
						"description": "Indicates this type is an interface. `fields` and `possibleTypes` are valid fields.",
					},
					map[string]interface{}{
						"name":        "UNION",
						"description": "Indicates this type is a union. `possibleTypes` is a valid field.",
					},
					map[string]interface{}{
						"name":        "ENUM",
						"description": "Indicates this type is an enum. `enumValues` is a valid field.",
					},
					map[string]interface{}{
						"name":        "INPUT_OBJECT",
						"description": "Indicates this type is an input object. `inputFields` is a valid field.",
					},
					map[string]interface{}{
						"name":        "LIST",
						"description": "Indicates this type is a list. `ofType` is a valid field.",
					},
					map[string]interface{}{
						"name":        "NON_NULL",
						"description": "Indicates this type is a non-null. `ofType` is a valid field.",
					},
				},
			},
		},
	}
	result := g(t, graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expected.Data.(map[string]interface{})) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestIntrospection_SchemaWithMutationAndSubscription(t *testing.T) {
	mutationType := graphql.NewObject(graphql.ObjectConfig{
		Name: "MutationRoot",
		Fields: graphql.Fields{
			"doSomething": &graphql.Field{
				Type: graphql.String,
			},
		},
	})
	subscriptionType := graphql.NewObject(graphql.ObjectConfig{
		Name: "SubscriptionRoot",
		Fields: graphql.Fields{
			"onEvent": &graphql.Field{
				Type: graphql.String,
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "QueryRoot",
			Fields: graphql.Fields{
				"f1": &graphql.Field{Type: graphql.String},
			},
		}),
		Mutation:     mutationType,
		Subscription: subscriptionType,
	})
	if err != nil {
		t.Fatalf("unexpected error creating schema: %v", err)
	}

	query := `
		{
			__schema {
				queryType { name }
				mutationType { name }
				subscriptionType { name }
			}
		}
	`
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"__schema": map[string]interface{}{
				"queryType": map[string]interface{}{
					"name": "QueryRoot",
				},
				"mutationType": map[string]interface{}{
					"name": "MutationRoot",
				},
				"subscriptionType": map[string]interface{}{
					"name": "SubscriptionRoot",
				},
			},
		},
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.EqualResults(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestIntrospection_SchemaWithCustomDirective(t *testing.T) {
	customDirective := graphql.NewDirective(graphql.DirectiveConfig{
		Name:      "customDirective",
		Locations: []string{graphql.DirectiveLocationSubscription},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "QueryRoot",
			Fields: graphql.Fields{
				"f1": &graphql.Field{Type: graphql.String},
			},
		}),
		Directives: append(graphql.SpecifiedDirectives, customDirective),
	})
	if err != nil {
		t.Fatalf("unexpected error creating schema: %v", err)
	}

	query := `
		{
			__schema {
				directives {
					name
					onOperation
					onFragment
					onField
				}
			}
		}
	`
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if result.HasErrors() {
		t.Fatalf("unexpected errors: %v", result.Errors)
	}
	data, ok := result.Data.(map[string]interface{})
	if !ok {
		t.Fatal("expected data map")
	}
	schemaData, ok := data["__schema"].(map[string]interface{})
	if !ok {
		t.Fatal("expected __schema in data")
	}
	directives, ok := schemaData["directives"].([]interface{})
	if !ok {
		t.Fatal("expected directives list")
	}
	found := false
	for _, d := range directives {
		dir, ok := d.(map[string]interface{})
		if !ok {
			continue
		}
		if dir["name"] == "customDirective" {
			found = true
			onOp, ok := dir["onOperation"].(bool)
			if !ok || !onOp {
				t.Fatal("expected onOperation=true for directive with SUBSCRIPTION location")
			}
			if onField, ok := dir["onField"].(bool); !ok || onField {
				t.Fatal("expected onField=false for directive with only the SUBSCRIPTION location")
			}
			break
		}
	}
	if !found {
		t.Fatal("expected customDirective in schema directives")
	}
}

func TestIntrospection_EnumValuesWithDeprecated(t *testing.T) {
	testEnum := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"NONDEPRECATED": &graphql.EnumValueConfig{
				Value: 0,
			},
			"DEPRECATED": &graphql.EnumValueConfig{
				Value:             1,
				DeprecationReason: "Removed in 2.0",
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "QueryRoot",
			Fields: graphql.Fields{
				"testEnum": &graphql.Field{
					Type: testEnum,
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("unexpected error creating schema: %v", err)
	}

	query := `
		{
			__type(name: "TestEnum") {
				enumValues(includeDeprecated: true) {
					name
					isDeprecated
					deprecationReason
				}
			}
		}
	`
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"__type": map[string]interface{}{
				"enumValues": []interface{}{
					map[string]interface{}{
						"name":              "NONDEPRECATED",
						"isDeprecated":      false,
						"deprecationReason": nil,
					},
					map[string]interface{}{
						"name":              "DEPRECATED",
						"isDeprecated":      true,
						"deprecationReason": "Removed in 2.0",
					},
				},
			},
		},
	}
	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: query,
	})
	if !testutil.ContainSubset(result.Data.(map[string]interface{}), expected.Data.(map[string]interface{})) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestIntrospection_DefaultValueIsPrintedWithItsType(t *testing.T) {
	color := graphql.NewEnum(graphql.EnumConfig{Name: "Color", Values: graphql.EnumValueConfigMap{
		"RED":  {Value: 1},
		"BLUE": {Value: 2},
	}})
	size := graphql.NewEnum(graphql.EnumConfig{Name: "Size", Values: graphql.EnumValueConfigMap{
		"SMALL": {}, "LARGE": {},
	}})
	date := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Date",
		Serialize: func(v interface{}) interface{} {
			if d, ok := v.(time.Time); ok {
				return d.Format("2006-01-02")
			}
			return nil
		},
	})
	inner := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Inner", Fields: graphql.InputObjectConfigFieldMap{
		"n": {Type: graphql.Int},
	}})
	filter := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"color": {Type: color, DefaultValue: 2},
		"name":  {Type: graphql.String},
		"inner": {Type: inner},
		"tags":  {Type: graphql.NewList(graphql.String)},
	}})

	tests := []struct {
		name  string
		typ   graphql.Input
		value interface{}
		want  string
	}{
		{"int", graphql.Int, 5, "5"},
		{"int64", graphql.Int, int64(5), "5"},
		{"uint8", graphql.Int, uint8(5), "5"},
		{"float", graphql.Float, 1.5, "1.5"},
		{"floatFromInt", graphql.Float, 5, "5"},
		{"float32", graphql.Float, float32(1.5), "1.5"},
		{"string", graphql.String, `a"b`, `"a\"b"`},
		{"boolean", graphql.Boolean, true, "true"},
		{"id", graphql.ID, "123", `"123"`},
		{"idFromInt", graphql.ID, 123, "123"},
		{"nonNull", graphql.NewNonNull(graphql.Int), 7, "7"},
		{"enumInternalValue", color, 1, "RED"},
		{"enumName", color, "BLUE", "BLUE"},
		{"enumWithoutValues", size, "LARGE", "LARGE"},
		{"customScalar", date, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), `"2026-12-07"`},
		{"list", graphql.NewList(graphql.Int), []int{1, 2}, "[1, 2]"},
		{"listOfEnum", graphql.NewList(color), []interface{}{1, 2}, "[RED, BLUE]"},
		{"singleValueForList", graphql.NewList(graphql.Int), 3, "3"},
		{"inputObject", filter, map[string]interface{}{
			"name":  "x",
			"color": 1,
			"inner": map[string]interface{}{"n": 4},
			"tags":  []string{"a", "b"},
		}, `{color: RED, inner: {n: 4}, name: "x", tags: ["a", "b"]}`},
		{"inputObjectTypedMap", inner, map[string]int{"n": 4}, "{n: 4}"},
		{"inputObjectExplicitNull", filter, map[string]interface{}{"name": nil}, "{name: null}"},
		{"listWithNull", graphql.NewList(graphql.Int), []interface{}{1, nil, 2}, "[1, null, 2]"},
		{"namedIntWithStringer", graphql.Int, stringerInt(5), "5"},
	}

	args := graphql.FieldConfigArgument{}
	for _, tc := range tests {
		args[tc.name] = &graphql.ArgumentConfig{Type: tc.typ, DefaultValue: tc.value}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{AllowInvalidDefaultValues: true, Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"f":      {Type: graphql.String, Args: args},
			"filter": {Type: graphql.String, Args: graphql.FieldConfigArgument{"by": {Type: filter}}},
		},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		query: __type(name: "Query") { fields { name args { name defaultValue } } }
		filter: __type(name: "Filter") { inputFields { name defaultValue } }
	}`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	data := result.Data.(map[string]interface{})
	got := map[string]interface{}{}
	for _, f := range data["query"].(map[string]interface{})["fields"].([]interface{}) {
		if f.(map[string]interface{})["name"] != "f" {
			continue
		}
		for _, a := range f.(map[string]interface{})["args"].([]interface{}) {
			arg := a.(map[string]interface{})
			got[arg["name"].(string)] = arg["defaultValue"]
		}
	}
	for _, tc := range tests {
		if got[tc.name] != tc.want {
			t.Errorf("%s: defaultValue = %v, want %s", tc.name, got[tc.name], tc.want)
		}
	}

	inputFields := map[string]interface{}{}
	for _, f := range data["filter"].(map[string]interface{})["inputFields"].([]interface{}) {
		field := f.(map[string]interface{})
		inputFields[field["name"].(string)] = field["defaultValue"]
	}
	if inputFields["color"] != "BLUE" || inputFields["name"] != nil {
		t.Errorf("input field defaults = %v, want color BLUE and name null", inputFields)
	}
}

// stringerInt is a named integer whose String method is not its number.
type stringerInt int

func (stringerInt) String() string { return "five" }

// __Type.interfaces lists the interfaces an interface implements, and is
// empty, not null, for an interface that implements none.
func TestIntrospection_InterfacesOfInterfaces(t *testing.T) {
	base := graphql.NewInterface(graphql.InterfaceConfig{Name: "Base", Fields: graphql.Fields{"id": {Type: graphql.ID}}})
	child := graphql.NewInterface(graphql.InterfaceConfig{Name: "Child", Fields: graphql.Fields{"id": {Type: graphql.ID}}, Interfaces: []*graphql.Interface{base}})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"child": {Type: child},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		child: __type(name: "Child") { interfaces { name } }
		base: __type(name: "Base") { interfaces { name } }
		query: __type(name: "Query") { interfaces { name } }
		id: __type(name: "ID") { interfaces { name } }
	}`})
	want := map[string]interface{}{
		"child": map[string]interface{}{"interfaces": []interface{}{map[string]interface{}{"name": "Base"}}},
		"base":  map[string]interface{}{"interfaces": []interface{}{}},
		"query": map[string]interface{}{"interfaces": []interface{}{}},
		"id":    map[string]interface{}{"interfaces": nil},
	}
	if len(result.Errors) > 0 || !testutil.EqualResults(&graphql.Result{Data: want}, result) {
		t.Errorf("got %v, %v", result.Data, result.Errors)
	}
}

// __DirectiveLocation has VARIABLE_DEFINITION.
func TestIntrospection_VariableDefinitionLocation(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __type(name: "__DirectiveLocation") { enumValues { name description } } }`})
	for _, value := range result.Data.(map[string]interface{})["__type"].(map[string]interface{})["enumValues"].([]interface{}) {
		value := value.(map[string]interface{})
		if value["name"] == "VARIABLE_DEFINITION" {
			if value["description"] != "Location adjacent to a variable definition." {
				t.Errorf("description %v", value["description"])
			}
			return
		}
	}
	t.Error("VARIABLE_DEFINITION missing")
}

// __Type.isOneOf is true for a OneOf Input Object, false for another input
// object and null for other types.
func TestIntrospection_IsOneOf(t *testing.T) {
	plain := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Plain", Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}}})
	schema := oneOfSchema(t, graphql.CoercionLegacy)
	if err := schema.AppendType(plain); err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		by: __type(name: "By") { isOneOf }
		plain: __type(name: "Plain") { isOneOf }
		query: __type(name: "Query") { isOneOf }
	}`})
	if got, want := fmt.Sprint(result.Data), "map[by:map[isOneOf:true] plain:map[isOneOf:false] query:map[isOneOf:<nil>]]"; got != want || len(result.Errors) > 0 {
		t.Errorf("got %s (errors %v), want %s", got, result.Errors, want)
	}
}

// Introspection reports the deprecation of arguments and input fields, and
// lists deprecated ones in __Field.args, __Directive.args and
// __Type.inputFields only with includeDeprecated: true.
func TestIntrospection_DeprecatedArgumentsAndInputFields(t *testing.T) {
	args := graphql.FieldConfigArgument{
		"new": {Type: graphql.Int},
		"old": {Type: graphql.Int, DeprecationReason: "Use new."},
	}
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
		"new": {Type: graphql.Int},
		"old": {Type: graphql.Int, DeprecationReason: "Use new."},
	}})
	directive := graphql.NewDirective(graphql.DirectiveConfig{Name: "d", Locations: []string{graphql.DirectiveLocationField}, Args: args})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.String, Args: args},
			"g": {Type: graphql.String, Args: graphql.FieldConfigArgument{"in": {Type: input}}},
		}}),
		Directives: []*graphql.Directive{directive},
	})
	if err != nil {
		t.Fatal(err)
	}
	const inputValue = `{ name isDeprecated deprecationReason }`
	for _, tc := range []struct{ query, want string }{
		{
			`{ __type(name: "Query") { fields { name args ` + inputValue + ` } } }`,
			`map[__type:map[fields:[map[args:[map[deprecationReason:<nil> isDeprecated:false name:new]] name:f] map[args:[map[deprecationReason:<nil> isDeprecated:false name:in]] name:g]]]]`,
		},
		{
			`{ __type(name: "Query") { fields { name args(includeDeprecated: true) ` + inputValue + ` } } }`,
			`map[__type:map[fields:[map[args:[map[deprecationReason:<nil> isDeprecated:false name:new] map[deprecationReason:Use new. isDeprecated:true name:old]] name:f] map[args:[map[deprecationReason:<nil> isDeprecated:false name:in]] name:g]]]]`,
		},
		{
			`{ __type(name: "In") { inputFields ` + inputValue + ` } }`,
			`map[__type:map[inputFields:[map[deprecationReason:<nil> isDeprecated:false name:new]]]]`,
		},
		{
			`{ __type(name: "In") { inputFields(includeDeprecated: true) ` + inputValue + ` } }`,
			`map[__type:map[inputFields:[map[deprecationReason:<nil> isDeprecated:false name:new] map[deprecationReason:Use new. isDeprecated:true name:old]]]]`,
		},
		{
			`{ __schema { directives { args ` + inputValue + ` } } }`,
			`map[__schema:map[directives:[map[args:[map[deprecationReason:<nil> isDeprecated:false name:new]]]]]]`,
		},
		{
			`{ __schema { directives { args(includeDeprecated: true) ` + inputValue + ` } } }`,
			`map[__schema:map[directives:[map[args:[map[deprecationReason:<nil> isDeprecated:false name:new] map[deprecationReason:Use new. isDeprecated:true name:old]]]]]]`,
		},
		{
			`{ __type(name: "Query") { inputFields(includeDeprecated: true) { name } } }`,
			`map[__type:map[inputFields:<nil>]]`,
		},
	} {
		result := graphql.Do(graphql.Params{Schema: schema, RequestString: tc.query})
		if got := fmt.Sprint(result.Data); got != tc.want || len(result.Errors) > 0 {
			t.Errorf("%s:\ngot  %s (errors %v)\nwant %s", tc.query, got, result.Errors, tc.want)
		}
	}
}

func TestIntrospectionAndPrintSchema_StructAndCompositeDefaults(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	intPtr := func(n int) *int { return &n }

	type Embedded struct {
		Promoted string `json:"promoted"`
	}
	type Nested struct {
		Label string `gql:"name:label"`
	}
	type Options struct {
		Embedded
		Name       string                    `json:"name"`
		Count      *int                      `graphql:"count"`
		Tags       []string                  `json:"tags"`
		Nested     *Nested                   `json:"nested"`
		OptSet     graphql.Optional[string]  `json:"optSet"`
		OptNull    graphql.Optional[string]  `json:"optNull"`
		OptOmit    graphql.Optional[string]  `json:"optOmit"`
		OptPtrSet  *graphql.Optional[string] `json:"optPtrSet"`
		OptPtrNull *graphql.Optional[string] `json:"optPtrNull"`
		OptPtrOmit *graphql.Optional[string] `json:"optPtrOmit"`
		OptPtrNil  *graphql.Optional[string] `json:"optPtrNil"`
		ignored    string
	}
	type OneOfFilter struct {
		ID   *string  `json:"id"`
		Name *string  `json:"name"`
		Tags []string `json:"tags"`
	}
	type CyclicNode struct {
		Name string      `json:"name"`
		Next *CyclicNode `json:"next"`
	}

	nestedInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Nested",
		Fields: graphql.InputObjectConfigFieldMap{
			"label": &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	var nilNested *Nested
	optionsInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Options",
		Fields: graphql.InputObjectConfigFieldMap{
			"promoted": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"name":     &graphql.InputObjectFieldConfig{Type: graphql.String},
			"count":    &graphql.InputObjectFieldConfig{Type: graphql.Int},
			"tags":     &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.String)},
			"nested": &graphql.InputObjectFieldConfig{
				Type:         nestedInput,
				DefaultValue: nilNested,
			},
			"optSet":     &graphql.InputObjectFieldConfig{Type: graphql.String},
			"optNull":    &graphql.InputObjectFieldConfig{Type: graphql.String},
			"optOmit":    &graphql.InputObjectFieldConfig{Type: graphql.String},
			"optPtrSet":  &graphql.InputObjectFieldConfig{Type: graphql.String},
			"optPtrNull": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"optPtrOmit": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"optPtrNil":  &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	oneOfInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:    "OneOfFilter",
		IsOneOf: true,
		Fields: graphql.InputObjectConfigFieldMap{
			"id":   &graphql.InputObjectFieldConfig{Type: graphql.ID},
			"name": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"tags": &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.String)},
		},
	})
	cyclicInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "CyclicNode",
		Fields: graphql.InputObjectConfigFieldMap{
			"name": &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	cyclicInput.AddFieldConfig("next", &graphql.InputObjectFieldConfig{Type: cyclicInput})

	simpleStruct := struct{ Name string }{Name: "demo"}
	optPtrSet := graphql.OptionalOf("ptr-set")
	optPtrNull := graphql.OptionalNull[string]()
	optPtrOmit := graphql.Optional[string]{}
	opts := &Options{
		Embedded:   Embedded{Promoted: "from-embed"},
		Name:       "demo",
		Count:      intPtr(3),
		Nested:     &Nested{Label: "inner"},
		OptSet:     graphql.OptionalOf("set"),
		OptNull:    graphql.OptionalNull[string](),
		OptPtrSet:  &optPtrSet,
		OptPtrNull: &optPtrNull,
		OptPtrOmit: &optPtrOmit,
		ignored:    "secret",
	}
	optsPtr := &opts
	var anyStruct interface{} = simpleStruct
	var anyNil interface{}
	cycle := &CyclicNode{Name: "root"}
	cycle.Next = cycle

	queryType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"simple": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"options": &graphql.ArgumentConfig{
						Type:         optionsInput,
						DefaultValue: simpleStruct,
					},
				},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return p.Args["options"].(struct{ Name string }).Name, nil
				},
			},
			"full": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"options": &graphql.ArgumentConfig{
						Type:         graphql.NewNonNull(optionsInput),
						DefaultValue: optsPtr,
					},
				},
			},
			"listOfOne": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"items": &graphql.ArgumentConfig{
						Type:         graphql.NewList(nestedInput),
						DefaultValue: &Nested{Label: "single"},
					},
				},
			},
			"arrayArg": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"tags": &graphql.ArgumentConfig{
						Type:         graphql.NewList(graphql.String),
						DefaultValue: [2]string{"a", "b"},
					},
					"nodes": &graphql.ArgumentConfig{
						Type:         graphql.NewList(nestedInput),
						DefaultValue: [2]Nested{{Label: "first"}, {Label: "second"}},
					},
				},
			},
			"oneOfArg": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"filter": &graphql.ArgumentConfig{
						Type:         oneOfInput,
						DefaultValue: OneOfFilter{ID: strPtr("123")},
					},
				},
			},
			"idPtrArg": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"id": &graphql.ArgumentConfig{
						Type:         graphql.ID,
						DefaultValue: strPtr("abc"),
					},
					"numId": &graphql.ArgumentConfig{
						Type:         graphql.ID,
						DefaultValue: intPtr(42),
					},
				},
			},
			"cyclicArg": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"node": &graphql.ArgumentConfig{
						Type:         cyclicInput,
						DefaultValue: cycle,
					},
				},
			},
			"anyPtrArg": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"val": &graphql.ArgumentConfig{
						Type:         optionsInput,
						DefaultValue: &anyStruct,
					},
					"empty": &graphql.ArgumentConfig{
						Type:         optionsInput,
						DefaultValue: &anyNil,
					},
				},
			},
		},
	})

	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType, AllowInvalidDefaultValues: true})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	// Execution still receives the original struct default.
	execRes := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ simple }`})
	if len(execRes.Errors) > 0 {
		t.Fatalf("execution errors: %v", execRes.Errors)
	}
	if got := execRes.Data.(map[string]interface{})["simple"]; got != "demo" {
		t.Fatalf("simple = %v, want demo", got)
	}

	// PrintSchema must emit valid SDL that ValidateSDL accepts.
	sdl := graphql.PrintSchema(schema)
	doc, err := parser.ParseSDL(parser.ParseParams{Source: sdl})
	if err != nil {
		t.Fatalf("ParseSDL failed: %v\nSDL:\n%s", err, sdl)
	}
	if val := graphql.ValidateSDL(nil, doc, nil); len(val.Errors) > 0 {
		t.Fatalf("ValidateSDL failed: %v\nSDL:\n%s", val.Errors, sdl)
	}

	wantSDLSubstrings := []string{
		`simple(options: Options = {name: "demo"}): String`,
		`full(options: Options! = {count: 3, name: "demo", nested: {label: "inner"}, optNull: null, optPtrNull: null, optPtrSet: "ptr-set", optSet: "set", promoted: "from-embed"}): String`,
		`listOfOne(items: [Nested] = {label: "single"}): String`,
		`arrayArg(nodes: [Nested] = [{label: "first"}, {label: "second"}], tags: [String] = ["a", "b"]): String`,
		`oneOfArg(filter: OneOfFilter = {id: "123"}): String`,
		`idPtrArg(id: ID = "abc", numId: ID = 42): String`,
		`cyclicArg(node: CyclicNode = {name: "root"}): String`,
		`anyPtrArg(empty: Options, val: Options = {name: "demo"}): String`,
	}
	for _, want := range wantSDLSubstrings {
		if !strings.Contains(sdl, want) {
			t.Errorf("PrintSchema missing %q\nSDL:\n%s", want, sdl)
		}
	}

	// Introspection reports matching defaultValue literals, and nil for typed-nil InputObjectField default.
	introRes := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `{
			q: __type(name: "Query") { fields { name args { name defaultValue } } }
			o: __type(name: "Options") { inputFields { name defaultValue } }
		}`,
	})
	if len(introRes.Errors) > 0 {
		t.Fatalf("introspection errors: %v", introRes.Errors)
	}
	data := introRes.Data.(map[string]interface{})
	qFields := data["q"].(map[string]interface{})["fields"].([]interface{})
	argDefaults := map[string]interface{}{}
	for _, rawField := range qFields {
		f := rawField.(map[string]interface{})
		fname := f["name"].(string)
		for _, rawArg := range f["args"].([]interface{}) {
			a := rawArg.(map[string]interface{})
			argDefaults[fname+"."+a["name"].(string)] = a["defaultValue"]
		}
	}
	wantIntro := map[string]interface{}{
		"simple.options":  `{name: "demo"}`,
		"full.options":    `{count: 3, name: "demo", nested: {label: "inner"}, optNull: null, optPtrNull: null, optPtrSet: "ptr-set", optSet: "set", promoted: "from-embed"}`,
		"listOfOne.items": `{label: "single"}`,
		"arrayArg.tags":   `["a", "b"]`,
		"arrayArg.nodes":  `[{label: "first"}, {label: "second"}]`,
		"oneOfArg.filter": `{id: "123"}`,
		"idPtrArg.id":     `"abc"`,
		"idPtrArg.numId":  `42`,
		"cyclicArg.node":  `{name: "root"}`,
		"anyPtrArg.val":   `{name: "demo"}`,
		"anyPtrArg.empty": nil,
	}
	for k, want := range wantIntro {
		if got := argDefaults[k]; got != want {
			t.Errorf("introspection %s defaultValue = %#v, want %#v", k, got, want)
		}
	}
	oFields := data["o"].(map[string]interface{})["inputFields"].([]interface{})
	for _, rawField := range oFields {
		f := rawField.(map[string]interface{})
		if f["name"] == "nested" && f["defaultValue"] != nil {
			t.Errorf("Options.nested defaultValue = %#v, want nil", f["defaultValue"])
		}
	}

	// FindDangerousChanges treats equivalent struct and map defaults as equal.
	mapSchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"simple": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"options": &graphql.ArgumentConfig{
							Type:         optionsInput,
							DefaultValue: map[string]interface{}{"name": "demo"},
						},
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("NewSchema(map): %v", err)
	}
	structOnlySchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"simple": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"options": &graphql.ArgumentConfig{
							Type:         optionsInput,
							DefaultValue: simpleStruct,
						},
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("NewSchema(struct): %v", err)
	}
	if changes := graphql.FindDangerousChanges(mapSchema, structOnlySchema); len(changes) != 0 {
		t.Errorf("FindDangerousChanges(map, struct) = %v, want empty", changes)
	}
	differentStructSchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"simple": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"options": &graphql.ArgumentConfig{
							Type:         optionsInput,
							DefaultValue: struct{ Name string }{Name: "other"},
						},
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("NewSchema(different struct): %v", err)
	}
	if changes := graphql.FindDangerousChanges(mapSchema, differentStructSchema); len(changes) != 1 {
		t.Errorf("FindDangerousChanges(map, different struct) = %v, want 1 change", changes)
	}

	// Regression checks for Copilot findings: [16]byte Stringer in [String],
	// **string in String, tag precedence + nooutput, anonymous embedded nested field,
	// and nil field overriding an InputObjectField default.
	s := "demo"
	sPtr := &s
	var anyStr interface{} = "any-demo"
	type TagPrecedence struct {
		Name   string `json:"alias"`
		Alias  string `json:"name"`
		Secret string `gql:"name:token;nooutput"`
	}
	type NestedEmbed struct {
		Nested
		WithDefault *string `json:"withDefault"`
	}
	tagInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TagPrecedence",
		Fields: graphql.InputObjectConfigFieldMap{
			"name":  &graphql.InputObjectFieldConfig{Type: graphql.String},
			"alias": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"token": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String)},
		},
	})
	nestedEmbedInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "NestedEmbed",
		Fields: graphql.InputObjectConfigFieldMap{
			"nested": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(nestedInput)},
			"withDefault": &graphql.InputObjectFieldConfig{
				Type:         graphql.String,
				DefaultValue: "fallback",
			},
		},
	})
	edgeSchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"uuidList": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"ids": &graphql.ArgumentConfig{
							Type:         graphql.NewList(graphql.String),
							DefaultValue: testUUID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
						},
					},
				},
				"ptrStr": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"dbl": &graphql.ArgumentConfig{
							Type:         graphql.String,
							DefaultValue: &sPtr,
						},
						"iface": &graphql.ArgumentConfig{
							Type:         graphql.String,
							DefaultValue: &anyStr,
						},
					},
				},
				"tags": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"in": &graphql.ArgumentConfig{
							Type:         tagInput,
							DefaultValue: TagPrecedence{Name: "from-name", Alias: "from-alias", Secret: "tok"},
						},
					},
				},
				"embed": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"in": &graphql.ArgumentConfig{
							Type:         nestedEmbedInput,
							DefaultValue: NestedEmbed{Nested: Nested{Label: "inner"}},
						},
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("NewSchema(edge): %v", err)
	}
	edgeSDL := graphql.PrintSchema(edgeSchema)
	edgeDoc, err := parser.ParseSDL(parser.ParseParams{Source: edgeSDL})
	if err != nil {
		t.Fatalf("ParseSDL(edge): %v\n%s", err, edgeSDL)
	}
	if val := graphql.ValidateSDL(nil, edgeDoc, nil); len(val.Errors) > 0 {
		t.Fatalf("ValidateSDL(edge): %v\n%s", val.Errors, edgeSDL)
	}
	for _, want := range []string{
		`uuidList(ids: [String] = "01020304-0506-0708-090a-0b0c0d0e0f10"): String`,
		`ptrStr(dbl: String = "demo", iface: String = "any-demo"): String`,
		`tags(in: TagPrecedence = {alias: "from-name", name: "from-alias", token: "tok"}): String`,
		`embed(in: NestedEmbed = {nested: {label: "inner"}, withDefault: null}): String`,
	} {
		if !strings.Contains(edgeSDL, want) {
			t.Errorf("edge PrintSchema missing %q\nSDL:\n%s", want, edgeSDL)
		}
	}
}

func TestIntrospectionAndPrintSchema_DefaultEdgeCases(t *testing.T) {
	type derefVal struct{ text string }
	type selfPtr *selfPtr
	var cycPtr selfPtr
	cycPtr = &cycPtr
	var nilIface interface{}

	derefScalar := graphql.NewScalar(graphql.ScalarConfig{
		Name: "DerefScalar",
		Serialize: func(value interface{}) interface{} {
			if v, ok := value.(derefVal); ok {
				return v.text
			}
			return nil
		},
	})
	nilIfaceScalar := graphql.NewScalar(graphql.ScalarConfig{
		Name: "NilIfaceScalar",
		Serialize: func(value interface{}) interface{} {
			return &nilIface
		},
	})
	cycPtrScalar := graphql.NewScalar(graphql.ScalarConfig{
		Name: "CycPtrScalar",
		Serialize: func(value interface{}) interface{} {
			return cycPtr
		},
	})

	type Inner struct {
		Label string `json:"label"`
	}
	type OmittedEmbed struct {
		Hidden string
	}
	type BadTagEmbed struct {
		Keep string `json:"keep"`
	}
	type EdgeStruct struct {
		*Inner
		OmittedEmbed `gql:"-"`
		BadTagEmbed  `gql:"not-a-valid-tag"`
		OptNilPtr    graphql.Optional[*string] `json:"optNilPtr"`
	}

	cyclicInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "CyclicMapInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"name": &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	cyclicInput.AddFieldConfig("next", &graphql.InputObjectFieldConfig{Type: cyclicInput})

	edgeInput := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "EdgeStructInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"label":     &graphql.InputObjectFieldConfig{Type: graphql.String},
			"optNilPtr": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"missing":   &graphql.InputObjectFieldConfig{Type: graphql.String, DefaultValue: &nilIface},
		},
	})

	cycSlice := make([]interface{}, 1)
	cycSlice[0] = cycSlice
	cycMap := map[string]interface{}{"name": "m"}
	cycMap["next"] = cycMap

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		AllowInvalidDefaultValues: true,
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"edges": &graphql.Field{
					Type: graphql.String,
					Args: graphql.FieldConfigArgument{
						"cycSlice": &graphql.ArgumentConfig{
							Type:         graphql.NewList(graphql.NewList(graphql.String)),
							DefaultValue: cycSlice,
						},
						"cycMap": &graphql.ArgumentConfig{
							Type:         cyclicInput,
							DefaultValue: cycMap,
						},
						"deref": &graphql.ArgumentConfig{
							Type:         derefScalar,
							DefaultValue: &derefVal{text: "ok"},
						},
						"nilIface": &graphql.ArgumentConfig{
							Type:         nilIfaceScalar,
							DefaultValue: "x",
						},
						"cycPtr": &graphql.ArgumentConfig{
							Type:         cycPtrScalar,
							DefaultValue: "x",
						},
						"structEdge": &graphql.ArgumentConfig{
							Type:         edgeInput,
							DefaultValue: EdgeStruct{OptNilPtr: graphql.OptionalOf[*string](nil)},
						},
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	sdl := graphql.PrintSchema(schema)
	for _, want := range []string{
		`cycSlice: [[String]] = [null]`,
		`cycMap: CyclicMapInput = {name: "m", next: null}`,
		`deref: DerefScalar = "ok"`,
		`structEdge: EdgeStructInput = {optNilPtr: null}`,
	} {
		if !strings.Contains(sdl, want) {
			t.Errorf("PrintSchema missing %q\nSDL:\n%s", want, sdl)
		}
	}

	res := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `{
			q: __type(name: "Query") { fields { args { name defaultValue } } }
			e: __type(name: "EdgeStructInput") { inputFields { name defaultValue } }
		}`,
	})
	if len(res.Errors) > 0 {
		t.Fatalf("introspection errors: %v", res.Errors)
	}
	data := res.Data.(map[string]interface{})
	for _, rawField := range data["e"].(map[string]interface{})["inputFields"].([]interface{}) {
		f := rawField.(map[string]interface{})
		if f["name"] == "missing" && f["defaultValue"] != nil {
			t.Errorf("EdgeStructInput.missing defaultValue = %#v, want nil", f["defaultValue"])
		}
	}
}

// stringerIDs is a list whose text is a number.
type stringerIDs []int

func (stringerIDs) String() string { return "42" }

// A default that holds a value its type cannot represent, such as the zero
// value of a string-based enum, is left out of PrintSchema and introspection
// instead of being printed as a literal that ValidateSDL rejects.
func TestIntrospectionAndPrintSchema_UnrepresentableDefaults(t *testing.T) {
	type Dialect string
	const postgres Dialect = "postgres"
	type Clause struct {
		Dialect Dialect `json:"dialect,omitempty"`
	}
	type ClauseNoOmit struct {
		Dialect Dialect `json:"dialect"`
	}
	type OptionalClause struct {
		Dialect graphql.Optional[Dialect] `json:"dialect"`
	}
	type Order struct {
		Column string  `json:"column"`
		Sort   Dialect `json:"sort"`
	}
	type Strict struct {
		Dialect Dialect `json:"dialect"`
		Name    string  `json:"name"`
	}
	type Pick struct {
		Dialect *Dialect `json:"dialect"`
		Name    *string  `json:"name"`
	}
	type WithList struct {
		Dialects []Dialect `json:"dialects"`
		Name     string    `json:"name"`
	}
	type Loop struct {
		Dialect Dialect `json:"dialect"`
		Self    []Loop  `json:"self"`
	}

	dialect := graphql.NewEnum(graphql.EnumConfig{Name: "Dialect", Values: graphql.EnumValueConfigMap{
		"POSTGRES": {Value: postgres},
	}})
	color := graphql.NewEnum(graphql.EnumConfig{Name: "Color", Values: graphql.EnumValueConfigMap{
		"RED":  {Value: 1},
		"BLUE": {Value: 2},
	}})
	clause := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Clause", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: dialect, DefaultValue: postgres},
	}})
	order := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Order", Fields: graphql.InputObjectConfigFieldMap{
		"column": {Type: graphql.String},
		"sort":   {Type: dialect},
	}})
	required := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Required", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect)},
		"name":    {Type: graphql.String},
	}})
	requiredWithDefault := graphql.NewInputObject(graphql.InputObjectConfig{Name: "RequiredWithDefault", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect), DefaultValue: postgres},
		"name":    {Type: graphql.String},
	}})
	pick := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Pick", IsOneOf: true, Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: dialect},
		"name":    {Type: graphql.String},
	}})
	requiredBadDefault := graphql.NewInputObject(graphql.InputObjectConfig{Name: "RequiredBadDefault", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect), DefaultValue: Dialect("")},
		"name":    {Type: graphql.String},
	}})
	withList := graphql.NewInputObject(graphql.InputObjectConfig{Name: "WithList", Fields: graphql.InputObjectConfigFieldMap{
		"dialects": {Type: graphql.NewList(dialect)},
		"name":     {Type: graphql.String},
	}})
	// Loop.self defaults to a value whose own self is unrepresentable, so
	// deciding whether self can be left out leads back to that default.
	loop := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Loop", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect)},
	}})
	loop.AddFieldConfig("self", &graphql.InputObjectFieldConfig{
		Type:         graphql.NewNonNull(graphql.NewList(loop)),
		DefaultValue: []Loop{{Dialect: postgres, Self: []Loop{{}}}},
	})
	// The same, with a struct default that reaches itself through the list
	// of one, so no slice or pointer of it is ever visited twice.
	structLoop := graphql.NewInputObject(graphql.InputObjectConfig{Name: "StructLoop", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect)},
	}})
	structLoopDefault := Loop{Dialect: postgres, Self: []Loop{{Dialect: "bad"}}}
	structLoop.AddFieldConfig("self", &graphql.InputObjectFieldConfig{
		Type:         graphql.NewNonNull(graphql.NewList(structLoop)),
		DefaultValue: structLoopDefault,
	})
	// R.dialect relies on its default, which is not printed, so a default
	// that does not set it is not printed either.
	relies := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Relies", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect), DefaultValue: Dialect("bad")},
		"name":    {Type: graphql.String},
	}})
	type NameOnly struct {
		Name string `json:"name"`
	}
	// A.g and B.f default to values that leave each other out: once the
	// unprinted parts are dropped, neither can be printed without a cycle.
	cycleA := graphql.NewInputObject(graphql.InputObjectConfig{Name: "CycleA", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect)},
	}})
	cycleB := graphql.NewInputObject(graphql.InputObjectConfig{Name: "CycleB", Fields: graphql.InputObjectConfigFieldMap{
		"dialect": {Type: graphql.NewNonNull(dialect)},
	}})
	badA := map[string]interface{}{"dialect": "bad"}
	badB := map[string]interface{}{"dialect": "bad"}
	cycleADefault := map[string]interface{}{"dialect": postgres, "f": []interface{}{badA}}
	cycleBDefault := map[string]interface{}{"dialect": postgres, "h": map[string]interface{}{"dialect": postgres, "g": badB}}
	cycleA.AddFieldConfig("g", &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(cycleB), DefaultValue: cycleADefault})
	cycleA.AddFieldConfig("h", &graphql.InputObjectFieldConfig{Type: cycleA})
	cycleB.AddFieldConfig("f", &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.NewList(cycleA)), DefaultValue: cycleBDefault})
	cyclicMap := map[string]interface{}{}
	cyclicMap["self"] = cyclicMap
	numbers := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Numbers", Fields: graphql.InputObjectConfigFieldMap{
		"id":   {Type: graphql.Int64},
		"size": {Type: graphql.Uint64},
	}})
	empty := Dialect("")

	tests := []struct {
		name  string
		typ   graphql.Input
		value interface{}
		want  interface{}
	}{
		{"structOmitEmpty", clause, Clause{}, "{}"},
		{"structZero", clause, ClauseNoOmit{}, "{}"},
		{"structValid", clause, Clause{Dialect: postgres}, "{dialect: POSTGRES}"},
		{"structOptional", clause, OptionalClause{Dialect: graphql.OptionalOf(empty)}, "{}"},
		{"mapZero", clause, map[string]interface{}{"dialect": empty}, "{}"},
		{"enumZero", dialect, empty, nil},
		{"enumUnknownValue", color, 99, nil},
		{"enumUnknownName", color, "not a color", nil},
		{"listWithUnknownEnum", graphql.NewList(color), []interface{}{1, 99}, nil},
		{"listOfObjects", graphql.NewList(order), []Order{{Column: "id"}}, `[{column: "id"}]`},
		{"requiredField", required, Strict{Name: "x"}, nil},
		{"requiredMapField", required, map[string]interface{}{"dialect": empty, "name": "x"}, nil},
		{"requiredFieldWithDefault", requiredWithDefault, Strict{Name: "x"}, `{name: "x"}`},
		{"oneOf", pick, Pick{Dialect: &empty}, nil},
		{"nonNullEnum", graphql.NewNonNull(dialect), empty, nil},
		{"intFromString", graphql.Int, "abc", nil},
		{"intOutOfRange", graphql.Int, int64(1) << 40, nil},
		{"floatFromString", graphql.Float, "abc", nil},
		{"floatInfinite", graphql.Float, math.Inf(1), nil},
		{"idFromBool", graphql.ID, true, nil},
		{"idFromInt", graphql.ID, 7, "7"},
		{"idFromWholeFloat", graphql.ID, 2.0, "2"},
		{"idFromFloat", graphql.ID, 2.5, nil},
		{"requiredFieldWithUnprintedDefault", requiredBadDefault, Strict{Name: "x"}, nil},
		{"listFieldWithUnknownItem", withList, WithList{Dialects: []Dialect{postgres, empty}, Name: "x"}, `{name: "x"}`},
		{"circularDefault", loop, Loop{Dialect: postgres, Self: []Loop{{}}}, nil},
		{"circularStructDefault", structLoop, structLoopDefault, nil},
		{"absentMapField", relies, map[string]interface{}{"name": "x"}, nil},
		{"absentStructField", relies, NameOnly{Name: "x"}, nil},
		{"mutualCycleA", cycleA, cycleBDefault, nil},
		{"mutualCycleB", cycleB, cycleADefault, nil},
		{"int64FromString", graphql.Int64, "9007199254740993", "9007199254740993"},
		{"int64FromText", graphql.Int64, "abc", nil},
		{"int64FromFraction", graphql.Int64, 1.5, nil},
		{"int64FromRoundedFloat", graphql.Int64, float64(1 << 60), nil},
		{"int64Infinite", graphql.Int64, math.Inf(1), nil},
		{"nonNullInt64Infinite", graphql.NewNonNull(graphql.Int64), math.Inf(1), nil},
		{"uint64Infinite32", graphql.Uint64, float32(math.Inf(-1)), nil},
		{"int64FromMap", graphql.Int64, map[string]interface{}{"a": 1}, nil},
		{"int64FromCyclicMap", graphql.Int64, cyclicMap, nil},
		{"int64FromStringer", graphql.Int64, stringerIDs{1, 2}, nil},
		{"int64FromNullWrapper", graphql.Int64, sql.NullInt64{}, nil},
		{"int64OutOfRange", graphql.Int64, uint64(math.MaxUint64), nil},
		{"uint64Max", graphql.Uint64, uint64(math.MaxUint64), "18446744073709551615"},
		{"uint64FromNegative", graphql.Uint64, -1, nil},
		{"uint64FromNegativeWrapper", graphql.Uint64, sql.NullInt64{Int64: -1, Valid: true}, nil},
		{"nonNullInt64", graphql.NewNonNull(graphql.Int64), "abc", nil},
		{"listWithTextForInt64", graphql.NewList(graphql.Int64), []interface{}{1, "abc"}, nil},
		{"listOfInt64", graphql.NewList(graphql.Int64), []interface{}{1, "2"}, "[1, 2]"},
		{"int64Field", numbers, map[string]interface{}{"id": "abc", "size": 7}, "{size: 7}"},
	}

	args := graphql.FieldConfigArgument{}
	for _, tc := range tests {
		args[tc.name] = &graphql.ArgumentConfig{Type: tc.typ, DefaultValue: tc.value}
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{AllowInvalidDefaultValues: true, Query: graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{"f": {Type: graphql.String, Args: args}},
	})})
	if err != nil {
		t.Fatal(err)
	}

	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{
		__type(name: "Query") { fields { args { name defaultValue } } }
	}`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	got := map[string]interface{}{}
	fields := result.Data.(map[string]interface{})["__type"].(map[string]interface{})["fields"].([]interface{})
	for _, a := range fields[0].(map[string]interface{})["args"].([]interface{}) {
		arg := a.(map[string]interface{})
		got[arg["name"].(string)] = arg["defaultValue"]
	}

	sdl := graphql.PrintSchema(schema)
	doc, err := parser.ParseSDL(parser.ParseParams{Source: sdl})
	if err != nil {
		t.Fatalf("ParseSDL: %v\n%s", err, sdl)
	}
	if val := graphql.ValidateSDL(nil, doc, nil); len(val.Errors) > 0 {
		t.Fatalf("ValidateSDL: %v\n%s", val.Errors, sdl)
	}

	for _, tc := range tests {
		if _, ok := got[tc.name]; !ok {
			t.Errorf("%s: argument missing from introspection", tc.name)
		}
		if got[tc.name] != tc.want {
			t.Errorf("%s: defaultValue = %v, want %v", tc.name, got[tc.name], tc.want)
		}
		printed := fmt.Sprintf("%s: %s", tc.name, tc.typ)
		if tc.want != nil {
			printed += fmt.Sprintf(" = %s", tc.want)
		}
		if !strings.Contains(sdl, printed+", ") && !strings.Contains(sdl, printed+")") {
			t.Errorf("%s: PrintSchema has no line %q\nSDL:\n%s", tc.name, printed, sdl)
		}
	}
}

// Deciding whether a required field can be left out prints its default,
// which may hold required fields of its own; each field is decided once, so
// a chain of them costs linear time instead of doubling at each level.
func TestIntrospection_RequiredDefaultChainCostIsLinear(t *testing.T) {
	color := graphql.NewEnum(graphql.EnumConfig{Name: "Color", Values: graphql.EnumValueConfigMap{
		"RED": {Value: "red"},
	}})
	testutil.ExpectLinearCost(t, 16, func(n int) func() {
		bad := map[string]interface{}{"e": "bad"}
		types := make([]*graphql.InputObject, n+1)
		types[n] = graphql.NewInputObject(graphql.InputObjectConfig{
			Name:   fmt.Sprintf("T%d", n),
			Fields: graphql.InputObjectConfigFieldMap{"e": {Type: graphql.NewNonNull(color)}},
		})
		value := map[string]interface{}{"e": "red", "a": bad, "b": bad}
		for i := n - 1; i >= 0; i-- {
			next := types[i+1]
			fields := graphql.InputObjectConfigFieldMap{"e": {Type: graphql.NewNonNull(color)}}
			for _, name := range []string{"a", "b"} {
				fields[name] = &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(next), DefaultValue: value}
			}
			types[i] = graphql.NewInputObject(graphql.InputObjectConfig{Name: fmt.Sprintf("T%d", i), Fields: fields})
		}
		schema, err := graphql.NewSchema(graphql.SchemaConfig{AllowInvalidDefaultValues: true, Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{"f": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"x": {Type: types[0], DefaultValue: value}},
			}},
		})})
		if err != nil {
			t.Fatal(err)
		}
		return func() {
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ __type(name: "Query") { fields { args { defaultValue } } } }`})
			if len(result.Errors) != 0 {
				t.Fatal(result.Errors)
			}
		}
	})
}
