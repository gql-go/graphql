package unit_test

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/location"
	"github.com/gql-go/graphql/testutil"
)

var blogImage = graphql.NewObject(graphql.ObjectConfig{
	Name: "Image",
	Fields: graphql.Fields{
		"url": &graphql.Field{
			Type: graphql.String,
		},
		"width": &graphql.Field{
			Type: graphql.Int,
		},
		"height": &graphql.Field{
			Type: graphql.Int,
		},
	},
})
var blogAuthor = graphql.NewObject(graphql.ObjectConfig{
	Name: "Author",
	Fields: graphql.Fields{
		"id": &graphql.Field{
			Type: graphql.String,
		},
		"name": &graphql.Field{
			Type: graphql.String,
		},
		"pic": &graphql.Field{
			Type: blogImage,
			Args: graphql.FieldConfigArgument{
				"width": &graphql.ArgumentConfig{
					Type: graphql.Int,
				},
				"height": &graphql.ArgumentConfig{
					Type: graphql.Int,
				},
			},
		},
		"recentArticle": &graphql.Field{},
	},
})
var blogArticle = graphql.NewObject(graphql.ObjectConfig{
	Name: "Article",
	Fields: graphql.Fields{
		"id": &graphql.Field{
			Type: graphql.String,
		},
		"isPublished": &graphql.Field{
			Type: graphql.Boolean,
		},
		"author": &graphql.Field{
			Type: blogAuthor,
		},
		"title": &graphql.Field{
			Type: graphql.String,
		},
		"body": &graphql.Field{
			Type: graphql.String,
		},
	},
})

var blogQuery = graphql.NewObject(graphql.ObjectConfig{
	Name: "Query",
	Fields: graphql.Fields{
		"article": &graphql.Field{
			Type: blogArticle,
			Args: graphql.FieldConfigArgument{
				"id": &graphql.ArgumentConfig{
					Type: graphql.String,
				},
			},
		},
		"feed": &graphql.Field{
			Type: graphql.NewList(blogArticle),
		},
	},
})

var blogMutation = graphql.NewObject(graphql.ObjectConfig{
	Name: "Mutation",
	Fields: graphql.Fields{
		"writeArticle": &graphql.Field{
			Type: blogArticle,
			Args: graphql.FieldConfigArgument{
				"title": &graphql.ArgumentConfig{
					Type: graphql.String,
				},
			},
		},
	},
})

var blogSubscription = graphql.NewObject(graphql.ObjectConfig{
	Name: "Subscription",
	Fields: graphql.Fields{
		"articleSubscribe": &graphql.Field{
			Type: blogArticle,
			Args: graphql.FieldConfigArgument{
				"id": &graphql.ArgumentConfig{
					Type: graphql.String,
				},
			},
		},
	},
})

var objectType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Object",
	IsTypeOf: func(p graphql.IsTypeOfParams) bool {
		return true
	},
})
var interfaceType = graphql.NewInterface(graphql.InterfaceConfig{
	Name: "Interface",
})
var unionType = graphql.NewUnion(graphql.UnionConfig{
	Name: "Union",
	Types: []*graphql.Object{
		objectType,
	},
})
var enumType = graphql.NewEnum(graphql.EnumConfig{
	Name: "Enum",
	Values: graphql.EnumValueConfigMap{
		"foo": &graphql.EnumValueConfig{},
	},
})
var inputObjectType = graphql.NewInputObject(graphql.InputObjectConfig{
	Name: "InputObject",
})

func init() {
	blogAuthor.AddFieldConfig("recentArticle", &graphql.Field{
		Type: blogArticle,
	})
}

func TestTypeSystem_DefinitionExample_DefinesAQueryOnlySchema(t *testing.T) {
	blogSchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: blogQuery,
	})
	if err != nil {
		t.Fatalf("unexpected error, got: %v", err)
	}

	if blogSchema.QueryType() != blogQuery {
		t.Fatalf("expected blogSchema.GetQueryType() == blogQuery")
	}

	articleField, _ := blogQuery.Fields()["article"]
	if articleField == nil {
		t.Fatalf("articleField is nil")
	}
	articleFieldType := articleField.Type
	if articleFieldType != blogArticle {
		t.Fatalf("articleFieldType expected to equal blogArticle, got: %v", articleField.Type)
	}
	if articleFieldType.Name() != "Article" {
		t.Fatalf("articleFieldType.Name expected to equal `Article`, got: %v", articleField.Type.Name())
	}
	if articleField.Name != "article" {
		t.Fatalf("articleField.Name expected to equal `article`, got: %v", articleField.Name)
	}
	articleFieldTypeObject, ok := articleFieldType.(*graphql.Object)
	if !ok {
		t.Fatalf("expected articleFieldType to be graphql.Object`, got: %v", articleField)
	}

	// TODO: expose a Object.GetField(key string), instead of this ghetto way of accessing a field map?
	titleField := articleFieldTypeObject.Fields()["title"]
	if titleField == nil {
		t.Fatalf("titleField is nil")
	}
	if titleField.Name != "title" {
		t.Fatalf("titleField.Name expected to equal title, got: %v", titleField.Name)
	}
	if titleField.Type != graphql.String {
		t.Fatalf("titleField.Type expected to equal graphql.String, got: %v", titleField.Type)
	}
	if titleField.Type.Name() != "String" {
		t.Fatalf("titleField.Type.GetName() expected to equal `String`, got: %v", titleField.Type.Name())
	}

	authorField := articleFieldTypeObject.Fields()["author"]
	if authorField == nil {
		t.Fatalf("authorField is nil")
	}
	authorFieldObject, ok := authorField.Type.(*graphql.Object)
	if !ok {
		t.Fatalf("expected authorField.Type to be Object`, got: %v", authorField)
	}

	recentArticleField := authorFieldObject.Fields()["recentArticle"]
	if recentArticleField == nil {
		t.Fatalf("recentArticleField is nil")
	}
	if recentArticleField.Type != blogArticle {
		t.Fatalf("recentArticleField.Type expected to equal blogArticle, got: %v", recentArticleField.Type)
	}

	feedField := blogQuery.Fields()["feed"]
	feedFieldList, ok := feedField.Type.(*graphql.List)
	if !ok {
		t.Fatalf("expected feedFieldList to be List`, got: %v", authorField)
	}
	if feedFieldList.OfType != blogArticle {
		t.Fatalf("feedFieldList.OfType expected to equal blogArticle, got: %v", feedFieldList.OfType)
	}
	if feedField.Name != "feed" {
		t.Fatalf("feedField.Name expected to equal `feed`, got: %v", feedField.Name)
	}
}

func TestTypeSystem_DefinitionExample_DefinesAMutationScheme(t *testing.T) {
	blogSchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:    blogQuery,
		Mutation: blogMutation,
	})
	if err != nil {
		t.Fatalf("unexpected error, got: %v", err)
	}

	if blogSchema.MutationType() != blogMutation {
		t.Fatalf("expected blogSchema.GetMutationType() == blogMutation")
	}

	writeMutation, _ := blogMutation.Fields()["writeArticle"]
	if writeMutation == nil {
		t.Fatalf("writeMutation is nil")
	}
	writeMutationType := writeMutation.Type
	if writeMutationType != blogArticle {
		t.Fatalf("writeMutationType expected to equal blogArticle, got: %v", writeMutationType)
	}
	if writeMutationType.Name() != "Article" {
		t.Fatalf("writeMutationType.Name expected to equal `Article`, got: %v", writeMutationType.Name())
	}
	if writeMutation.Name != "writeArticle" {
		t.Fatalf("writeMutation.Name expected to equal `writeArticle`, got: %v", writeMutation.Name)
	}
}

func TestTypeSystem_DefinitionExample_DefinesASubscriptionScheme(t *testing.T) {
	blogSchema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        blogQuery,
		Subscription: blogSubscription,
	})
	if err != nil {
		t.Fatalf("unexpected error, got: %v", err)
	}

	if blogSchema.SubscriptionType() != blogSubscription {
		t.Fatalf("expected blogSchema.SubscriptionType() == blogSubscription")
	}

	subMutation, _ := blogSubscription.Fields()["articleSubscribe"]
	if subMutation == nil {
		t.Fatalf("subMutation is nil")
	}
	subMutationType := subMutation.Type
	if subMutationType != blogArticle {
		t.Fatalf("subMutationType expected to equal blogArticle, got: %v", subMutationType)
	}
	if subMutationType.Name() != "Article" {
		t.Fatalf("subMutationType.Name expected to equal `Article`, got: %v", subMutationType.Name())
	}
	if subMutation.Name != "articleSubscribe" {
		t.Fatalf("subMutation.Name expected to equal `articleSubscribe`, got: %v", subMutation.Name)
	}
}

func TestTypeSystem_DefinitionExample_IncludesNestedInputObjectsInTheMap(t *testing.T) {
	nestedInputObject := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "NestedInputObject",
		Fields: graphql.InputObjectConfigFieldMap{
			"value": &graphql.InputObjectFieldConfig{
				Type: graphql.String,
			},
		},
	})
	someInputObject := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "SomeInputObject",
		Fields: graphql.InputObjectConfigFieldMap{
			"nested": &graphql.InputObjectFieldConfig{
				Type: nestedInputObject,
			},
		},
	})
	someMutation := graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeMutation",
		Fields: graphql.Fields{
			"mutateSomething": &graphql.Field{
				Type: blogArticle,
				Args: graphql.FieldConfigArgument{
					"input": &graphql.ArgumentConfig{
						Type: someInputObject,
					},
				},
			},
		},
	})
	someSubscription := graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeSubscription",
		Fields: graphql.Fields{
			"subscribeToSomething": &graphql.Field{
				Type: blogArticle,
				Args: graphql.FieldConfigArgument{
					"input": &graphql.ArgumentConfig{
						Type: someInputObject,
					},
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query:        blogQuery,
		Mutation:     someMutation,
		Subscription: someSubscription,
	})
	if err != nil {
		t.Fatalf("unexpected error, got: %v", err)
	}
	if schema.Type("NestedInputObject") != nestedInputObject {
		t.Fatalf(`schema.GetType("NestedInputObject") expected to equal nestedInputObject, got: %v`, schema.Type("NestedInputObject"))
	}
}

func TestTypeSystem_DefinitionExample_IncludesInterfacesSubTypesInTheTypeMap(t *testing.T) {

	someInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "SomeInterface",
		Fields: graphql.Fields{
			"f": &graphql.Field{
				Type: graphql.Int,
			},
		},
	})

	someSubType := graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeSubtype",
		Fields: graphql.Fields{
			"f": &graphql.Field{
				Type: graphql.Int,
			},
		},
		Interfaces: []*graphql.Interface{someInterface},
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			return true
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"iface": &graphql.Field{
					Type: someInterface,
				},
			},
		}),
		Types: []graphql.Type{someSubType},
	})
	if err != nil {
		t.Fatalf("unexpected error, got: %v", err)
	}
	if schema.Type("SomeSubtype") != someSubType {
		t.Fatalf(`schema.GetType("SomeSubtype") expected to equal someSubType, got: %v`, schema.Type("SomeSubtype"))
	}
}

func TestTypeSystem_DefinitionExample_IncludesInterfacesThunkSubtypesInTheTypeMap(t *testing.T) {

	someInterface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "SomeInterface",
		Fields: graphql.Fields{
			"f": &graphql.Field{
				Type: graphql.Int,
			},
		},
	})

	someSubType := graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeSubtype",
		Fields: graphql.Fields{
			"f": &graphql.Field{
				Type: graphql.Int,
			},
		},
		Interfaces: (graphql.InterfacesThunk)(func() []*graphql.Interface {
			return []*graphql.Interface{someInterface}
		}),
		IsTypeOf: func(p graphql.IsTypeOfParams) bool {
			return true
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"iface": &graphql.Field{
					Type: someInterface,
				},
			},
		}),
		Types: []graphql.Type{someSubType},
	})
	if err != nil {
		t.Fatalf("unexpected error, got: %v", err)
	}
	if schema.Type("SomeSubtype") != someSubType {
		t.Fatalf(`schema.GetType("SomeSubtype") expected to equal someSubType, got: %v`, schema.Type("SomeSubtype"))
	}
}

func TestTypeSystem_DefinitionExample_StringifiesSimpleTypes(t *testing.T) {

	type Test struct {
		ttype    graphql.Type
		expected string
	}
	tests := []Test{
		{graphql.Int, "Int"},
		{blogArticle, "Article"},
		{interfaceType, "Interface"},
		{unionType, "Union"},
		{enumType, "Enum"},
		{inputObjectType, "InputObject"},
		{graphql.NewNonNull(graphql.Int), "Int!"},
		{graphql.NewList(graphql.Int), "[Int]"},
		{graphql.NewNonNull(graphql.NewList(graphql.Int)), "[Int]!"},
		{graphql.NewList(graphql.NewNonNull(graphql.Int)), "[Int!]"},
		{graphql.NewList(graphql.NewList(graphql.Int)), "[[Int]]"},
	}
	for _, test := range tests {
		ttypeStr := fmt.Sprintf("%v", test.ttype)
		if ttypeStr != test.expected {
			t.Fatalf(`expected %v , got: %v`, test.expected, ttypeStr)
		}
	}
}

func TestTypeSystem_DefinitionExample_IdentifiesInputTypes(t *testing.T) {
	type Test struct {
		ttype    graphql.Type
		expected bool
	}
	tests := []Test{
		{graphql.Int, true},
		{objectType, false},
		{interfaceType, false},
		{unionType, false},
		{enumType, true},
		{inputObjectType, true},
	}
	for _, test := range tests {
		ttypeStr := fmt.Sprintf("%v", test.ttype)
		if graphql.IsInputType(test.ttype) != test.expected {
			t.Fatalf(`expected %v , got: %v`, test.expected, ttypeStr)
		}
		if graphql.IsInputType(graphql.NewList(test.ttype)) != test.expected {
			t.Fatalf(`expected %v , got: %v`, test.expected, ttypeStr)
		}
		if graphql.IsInputType(graphql.NewNonNull(test.ttype)) != test.expected {
			t.Fatalf(`expected %v , got: %v`, test.expected, ttypeStr)
		}
	}
}

func TestTypeSystem_DefinitionExample_IdentifiesOutputTypes(t *testing.T) {
	type Test struct {
		ttype    graphql.Type
		expected bool
	}
	tests := []Test{
		{graphql.Int, true},
		{objectType, true},
		{interfaceType, true},
		{unionType, true},
		{enumType, true},
		{inputObjectType, false},
	}
	for _, test := range tests {
		ttypeStr := fmt.Sprintf("%v", test.ttype)
		if graphql.IsOutputType(test.ttype) != test.expected {
			t.Fatalf(`expected %v , got: %v`, test.expected, ttypeStr)
		}
		if graphql.IsOutputType(graphql.NewList(test.ttype)) != test.expected {
			t.Fatalf(`expected %v , got: %v`, test.expected, ttypeStr)
		}
		if graphql.IsOutputType(graphql.NewNonNull(test.ttype)) != test.expected {
			t.Fatalf(`expected %v , got: %v`, test.expected, ttypeStr)
		}
	}
}

func TestTypeSystem_DefinitionExample_ProhibitsNestingNonNullInsideNonNull(t *testing.T) {
	ttype := graphql.NewNonNull(graphql.NewNonNull(graphql.Int))
	expected := `Can only create NonNull of a Nullable Type but got: Int!.`
	if ttype.Error().Error() != expected {
		t.Fatalf(`expected %v , got: %v`, expected, ttype.Error())
	}
}
func TestTypeSystem_DefinitionExample_ProhibitsNilInNonNull(t *testing.T) {
	ttype := graphql.NewNonNull(nil)
	expected := `Can only create NonNull of a Nullable Type but got: <nil>.`
	if ttype.Error().Error() != expected {
		t.Fatalf(`expected %v , got: %v`, expected, ttype.Error())
	}
}
func TestTypeSystem_DefinitionExample_ProhibitsNilTypeInUnions(t *testing.T) {
	ttype := graphql.NewUnion(graphql.UnionConfig{
		Name:  "BadUnion",
		Types: []*graphql.Object{nil},
	})
	ttype.Types()
	expected := `BadUnion may only contain Object types, it cannot contain: <nil>.`
	if ttype.Error().Error() != expected {
		t.Fatalf(`expected %v , got: %v`, expected, ttype.Error())
	}
}
func TestTypeSystem_DefinitionExample_DoesNotMutatePassedFieldDefinitions(t *testing.T) {
	fields := graphql.Fields{
		"field1": &graphql.Field{
			Type: graphql.String,
		},
		"field2": &graphql.Field{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{
				"id": &graphql.ArgumentConfig{
					Type: graphql.String,
				},
			},
		},
	}
	testObject1 := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Test1",
		Fields: fields,
	})
	testObject2 := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Test2",
		Fields: fields,
	})
	if !reflect.DeepEqual(testObject1.Fields(), testObject2.Fields()) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(testObject1.Fields(), testObject2.Fields()))
	}

	expectedFields := graphql.Fields{
		"field1": &graphql.Field{
			Type: graphql.String,
		},
		"field2": &graphql.Field{
			Type: graphql.String,
			Args: graphql.FieldConfigArgument{
				"id": &graphql.ArgumentConfig{
					Type: graphql.String,
				},
			},
		},
	}
	if !reflect.DeepEqual(fields, expectedFields) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expectedFields, fields))
	}

	inputFields := graphql.InputObjectConfigFieldMap{
		"field1": &graphql.InputObjectFieldConfig{
			Type: graphql.String,
		},
		"field2": &graphql.InputObjectFieldConfig{
			Type: graphql.String,
		},
	}
	expectedInputFields := graphql.InputObjectConfigFieldMap{
		"field1": &graphql.InputObjectFieldConfig{
			Type: graphql.String,
		},
		"field2": &graphql.InputObjectFieldConfig{
			Type: graphql.String,
		},
	}
	testInputObject1 := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Test1",
		Fields: inputFields,
	})
	testInputObject2 := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Test2",
		Fields: inputFields,
	})
	if !reflect.DeepEqual(testInputObject1.Fields(), testInputObject2.Fields()) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(testInputObject1.Fields(), testInputObject2.Fields()))
	}
	if !reflect.DeepEqual(inputFields, expectedInputFields) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expectedInputFields, fields))
	}
}

func TestTypeSystem_DefinitionExample_IncludesFieldsThunk(t *testing.T) {
	var someObject *graphql.Object
	someObject = graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeObject",
		Fields: (graphql.FieldsThunk)(func() graphql.Fields {
			return graphql.Fields{
				"f": &graphql.Field{
					Type: graphql.Int,
				},
				"s": &graphql.Field{
					Type: someObject,
				},
			}
		}),
	})
	fieldMap := someObject.Fields()
	if !reflect.DeepEqual(fieldMap["s"].Type, someObject) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(fieldMap["s"].Type, someObject))
	}
}

func TestTypeSystem_DefinitionExampe_AllowsCyclicFieldTypes(t *testing.T) {
	personType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		Fields: (graphql.FieldsThunk)(func() graphql.Fields {
			return graphql.Fields{
				"name": &graphql.Field{
					Type: graphql.String,
				},
				"bestFriend": &graphql.Field{
					Type: personType,
				},
			}
		}),
	})

	fieldMap := personType.Fields()
	if !reflect.DeepEqual(fieldMap["name"].Type, graphql.String) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(fieldMap["bestFriend"].Type, personType))
	}

}

func TestTypeSystem_DefinitionExample_CanAddInputObjectField(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "inputObject",
		Fields: graphql.InputObjectConfigFieldMap{
			"value": &graphql.InputObjectFieldConfig{
				Type: graphql.String,
			},
		},
	})
	io.AddFieldConfig("newValue", &graphql.InputObjectFieldConfig{
		Type: graphql.Int,
	})
	fieldMap := io.Fields()

	if len(fieldMap) < 2 {
		t.Fatalf("Unexpected result, inputObject should have two fields, has %d", len(fieldMap))
	}
	if _, ok := fieldMap["value"]; !ok {
		t.Fatal("Unexpected result, inputObject should have a field named 'value'")
	}
	if _, ok := fieldMap["newValue"]; !ok {
		t.Fatal("Unexpected result, inputObject should have a field named 'newValue'")
	}
}

func TestTypeSystem_DefinitionExample_IncludesUnionTypesThunk(t *testing.T) {
	someObject := graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeObject",
		Fields: graphql.Fields{
			"f": &graphql.Field{
				Type: graphql.Int,
			},
		},
	})

	someOtherObject := graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeOtherObject",
		Fields: graphql.Fields{
			"g": &graphql.Field{
				Type: graphql.Int,
			},
		},
	})

	someUnion := graphql.NewUnion(graphql.UnionConfig{
		Name: "SomeUnion",
		Types: (graphql.UnionTypesThunk)(func() []*graphql.Object {
			return []*graphql.Object{someObject, someOtherObject}
		}),
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return nil
		},
	})

	unionTypes := someUnion.Types()

	if someUnion.Error() != nil {
		t.Fatalf("unexpected error, got: %v", someUnion.Error().Error())
	}
	if len(unionTypes) != 2 {
		t.Fatalf("Unexpected result, someUnion should have two unionTypes, has %d", len(unionTypes))
	}
}

func TestTypeSystem_DefinitionExample_HandlesInvalidUnionTypes(t *testing.T) {
	someUnion := graphql.NewUnion(graphql.UnionConfig{
		Name: "SomeUnion",
		Types: (graphql.InterfacesThunk)(func() []*graphql.Interface {
			return []*graphql.Interface{}
		}),
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
			return nil
		},
	})

	unionTypes := someUnion.Types()
	expected := "Unknown Union.Types type: graphql.InterfacesThunk"

	if someUnion.Error().Error() != expected {
		t.Fatalf("Unexpected error, got: %v, want: %v", someUnion.Error().Error(), expected)
	}
	if unionTypes != nil {
		t.Fatalf("Unexpected result, got: %v, want: nil", unionTypes)
	}
}

func TestIsAbstractType(t *testing.T) {
	tests := []struct {
		name     string
		ttype    interface{}
		expected bool
	}{
		{
			name:     "Interface type should return true",
			ttype:    graphql.NewInterface(graphql.InterfaceConfig{Name: "TestInterface"}),
			expected: true,
		},
		{
			name:     "Union type should return true",
			ttype:    graphql.NewUnion(graphql.UnionConfig{Name: "TestUnion"}),
			expected: true,
		},
		{
			name:     "Scalar type should return false",
			ttype:    graphql.NewScalar(graphql.ScalarConfig{Name: "TestScalar", Serialize: func(v interface{}) interface{} { return v }}),
			expected: false,
		},
		{
			name:     "Object type should return false",
			ttype:    graphql.NewObject(graphql.ObjectConfig{Name: "TestObject"}),
			expected: false,
		},
		{
			name:     "Enum type should return false",
			ttype:    graphql.NewEnum(graphql.EnumConfig{Name: "TestEnum", Values: graphql.EnumValueConfigMap{"A": &graphql.EnumValueConfig{}}}),
			expected: false,
		},
		{
			name:     "InputObject type should return false",
			ttype:    graphql.NewInputObject(graphql.InputObjectConfig{Name: "TestInputObject"}),
			expected: false,
		},
		{
			name:     "List type should return false",
			ttype:    graphql.NewList(graphql.NewScalar(graphql.ScalarConfig{Name: "TestScalar", Serialize: func(v interface{}) interface{} { return v }})),
			expected: false,
		},
		{
			name:     "NonNull type should return false",
			ttype:    graphql.NewNonNull(graphql.NewScalar(graphql.ScalarConfig{Name: "TestScalar", Serialize: func(v interface{}) interface{} { return v }})),
			expected: false,
		},
		{
			name:     "nil type should return false",
			ttype:    nil,
			expected: false,
		},
		{
			name:     "string type should return false",
			ttype:    "not a type",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := graphql.IsAbstractType(tt.ttype)
			if result != tt.expected {
				t.Errorf("IsAbstractType(%v) = %v; want %v", tt.ttype, result, tt.expected)
			}
		})
	}
}

func TestGetNullable(t *testing.T) {
	scalarType := graphql.NewScalar(graphql.ScalarConfig{Name: "TestScalar", Serialize: func(v interface{}) interface{} { return v }})
	objectType := graphql.NewObject(graphql.ObjectConfig{Name: "TestObject"})
	listType := graphql.NewList(scalarType)

	tests := []struct {
		name     string
		ttype    graphql.Type
		expected graphql.Type
	}{
		{
			name:     "NonNull Scalar should return Scalar",
			ttype:    graphql.NewNonNull(scalarType),
			expected: scalarType,
		},
		{
			name:     "NonNull Object should return Object",
			ttype:    graphql.NewNonNull(objectType),
			expected: objectType,
		},
		{
			name:     "NonNull List should return List",
			ttype:    graphql.NewNonNull(listType),
			expected: listType,
		},
		{
			name:     "Scalar should return Scalar",
			ttype:    scalarType,
			expected: scalarType,
		},
		{
			name:     "Object should return Object",
			ttype:    objectType,
			expected: objectType,
		},
		{
			name:     "List should return List",
			ttype:    listType,
			expected: listType,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := graphql.GetNullable(tt.ttype)
			if result != tt.expected {
				t.Errorf("GetNullable(%v) = %v; want %v", tt.ttype, result, tt.expected)
			}
		})
	}
}

func TestNewScalar(t *testing.T) {
	tests := []struct {
		name          string
		config        graphql.ScalarConfig
		expectedError bool
	}{
		{
			name: "empty name should error",
			config: graphql.ScalarConfig{
				Name:      "",
				Serialize: func(v interface{}) interface{} { return v },
			},
			expectedError: true,
		},
		{
			name: "invalid name starting with number should error",
			config: graphql.ScalarConfig{
				Name:      "123Invalid",
				Serialize: func(v interface{}) interface{} { return v },
			},
			expectedError: true,
		},
		{
			name: "invalid name with special characters should error",
			config: graphql.ScalarConfig{
				Name:      "Invalid-Name",
				Serialize: func(v interface{}) interface{} { return v },
			},
			expectedError: true,
		},
		{
			name: "valid scalar with underscore should succeed",
			config: graphql.ScalarConfig{
				Name:      "_ValidScalar",
				Serialize: func(v interface{}) interface{} { return v },
			},
			expectedError: false,
		},
		{
			name: "valid scalar with alphanumeric should succeed",
			config: graphql.ScalarConfig{
				Name:      "ValidScalar123",
				Serialize: func(v interface{}) interface{} { return v },
			},
			expectedError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scalar := graphql.NewScalar(tt.config)
			if tt.expectedError && scalar.Error() == nil {
				t.Errorf("NewScalar(%v) expected error but got none", tt.config.Name)
			}
			if !tt.expectedError && scalar.Error() != nil {
				t.Errorf("NewScalar(%v) unexpected error: %v", tt.config.Name, scalar.Error())
			}
		})
	}
}

func TestScalarParseLiteral_WithParseLiteralFn(t *testing.T) {
	parseLiteralFn := func(valueAST ast.Value) interface{} {
		if enum, ok := valueAST.(*ast.EnumValue); ok {
			return "parsed:" + enum.Value
		}
		return nil
	}
	scalar := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "CustomScalar",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return v },
		ParseLiteral: parseLiteralFn,
	})
	result := scalar.ParseLiteral(&ast.EnumValue{Value: "FOO"})
	if result != "parsed:FOO" {
		t.Fatalf("expected parsed:FOO, got: %v", result)
	}
}

func TestNewObject_EmptyName(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: ""})
	if obj.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestNewObject_InvalidName(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: "123invalid"})
	if obj.Error() == nil {
		t.Fatal("expected error for invalid name")
	}
}

func TestObjectAddFieldConfig_EmptyFieldName(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestObject",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	obj.AddFieldConfig("", &graphql.Field{Type: graphql.Int})
	if _, ok := obj.Fields()[""]; ok {
		t.Fatal("expected no field added with empty name")
	}
}

func TestObjectAddFieldConfig_NilFieldConfig(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestObject",
		Fields: graphql.Fields{
			"a": &graphql.Field{Type: graphql.String},
		},
	})
	obj.AddFieldConfig("b", nil)
	if _, ok := obj.Fields()["b"]; ok {
		t.Fatal("expected no field added with nil config")
	}
}

func TestObjectDescription(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:        "TestObject",
		Description: "an object",
	})
	if obj.Description() != "an object" {
		t.Fatalf("expected 'an object', got: %q", obj.Description())
	}
}

func TestObjectInterfaces_UnknownType(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:       "TestObject",
		Interfaces: "not an interface type",
	})
	obj.Interfaces()
	if obj.Error() == nil {
		t.Fatal("expected error for unknown interfaces type")
	}
}

func TestDefineInterfaces_WithResolveType(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "Named",
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestObject",
		Interfaces: []*graphql.Interface{
			iface,
		},
	})
	ifaces := obj.Interfaces()
	if len(ifaces) != 1 {
		t.Fatalf("expected 1 interface, got: %d", len(ifaces))
	}
}

func TestDefineFieldMap_NilField(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"a": nil,
			},
		}),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	queryType := schema.QueryType()
	fieldMap := queryType.Fields()
	if _, ok := fieldMap["a"]; ok {
		t.Fatal("expected nil field to be skipped")
	}
}

func TestDefineFieldMap_ArgTypeIsNil(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"input": &graphql.ArgumentConfig{
						Type: nil,
					},
				},
			},
		},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
	})
	if err == nil {
		t.Fatal("expected error for nil argument type")
	}
}

func TestArgumentDescriptionStringError(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"input": &graphql.ArgumentConfig{
						Type:        graphql.String,
						Description: "an input",
					},
				},
			},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	field := schema.QueryType().Fields()["field"]
	arg := field.Args[0]
	if arg.Name() != "input" {
		t.Fatalf("expected 'input', got: %q", arg.Name())
	}
	if arg.Description() != "an input" {
		t.Fatalf("expected 'an input', got: %q", arg.Description())
	}
	if arg.String() != "input" {
		t.Fatalf("expected 'input', got: %q", arg.String())
	}
	if arg.Error() != nil {
		t.Fatalf("expected nil error, got: %v", arg.Error())
	}
}

func TestNewInterface_EmptyName(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: ""})
	if iface.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestInterfaceAddFieldConfig_EmptyFieldName(t *testing.T) {
	config := graphql.Fields{
		"a": &graphql.Field{Type: graphql.String},
	}
	iface := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "TestInterface",
		Fields: config,
	})
	iface.AddFieldConfig("", &graphql.Field{Type: graphql.Int})
	if _, ok := config[""]; ok || len(config) != 1 {
		t.Fatalf("expected the config to keep only field a, got: %v", config)
	}
	fields := iface.Fields()
	if _, ok := fields["a"]; !ok || len(fields) != 1 {
		t.Fatalf("expected only field a, got: %v", fields)
	}
	if err := iface.Error(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInterfaceAddFieldConfig_NilFieldConfig(t *testing.T) {
	config := graphql.Fields{
		"a": &graphql.Field{Type: graphql.String},
	}
	iface := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "TestInterface",
		Fields: config,
	})
	iface.AddFieldConfig("b", nil)
	if _, ok := config["b"]; ok || len(config) != 1 {
		t.Fatalf("expected the config to keep only field a, got: %v", config)
	}
	fields := iface.Fields()
	if _, ok := fields["a"]; !ok || len(fields) != 1 {
		t.Fatalf("expected only field a, got: %v", fields)
	}
	if err := iface.Error(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInterfaceDescription(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{
		Name:        "TestInterface",
		Description: "an interface",
	})
	if iface.Description() != "an interface" {
		t.Fatalf("expected 'an interface', got: %q", iface.Description())
	}
}

func TestNewUnion_EmptyName(t *testing.T) {
	u := graphql.NewUnion(graphql.UnionConfig{Name: ""})
	if u.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestUnionDescription(t *testing.T) {
	u := graphql.NewUnion(graphql.UnionConfig{
		Name:        "TestUnion",
		Description: "a union",
	})
	if u.Description() != "a union" {
		t.Fatalf("expected 'a union', got: %q", u.Description())
	}
}

func TestNewEnum_InvalidName(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:   "123invalid",
		Values: graphql.EnumValueConfigMap{"A": &graphql.EnumValueConfig{}},
	})
	if e.Error() == nil {
		t.Fatal("expected error for invalid name")
	}
}

func TestEnumDefineEnumValues_EmptyValueMap(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:   "TestEnum",
		Values: graphql.EnumValueConfigMap{},
	})
	if e.Error() == nil {
		t.Fatal("expected error for empty value map")
	}
}

func TestEnumDefineEnumValues_NilValueConfig(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": nil,
		},
	})
	if e.Error() == nil {
		t.Fatal("expected error for nil value config")
	}
}

func TestEnumSerialize_PointerValue(t *testing.T) {
	val := "internalFoo"
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo"},
		},
	})
	result := e.Serialize(&val)
	if result != "FOO" {
		t.Fatalf("expected 'FOO', got: %v", result)
	}
}

func TestEnumSerialize_NilPointer(t *testing.T) {
	var val *string
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo"},
		},
	})
	result := e.Serialize(val)
	if result != nil {
		t.Fatalf("expected nil, got: %v", result)
	}
}

func TestEnumParseValue_PointerString(t *testing.T) {
	val := "FOO"
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo"},
		},
	})
	result := e.ParseValue(&val)
	if result != "internalFoo" {
		t.Fatalf(`expected 'internalFoo', got: %v`, result)
	}
}

func TestEnumParseValue_NonStringType(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo"},
		},
	})
	result := e.ParseValue(42)
	if result != nil {
		t.Fatalf("expected nil, got: %v", result)
	}
}

func TestEnumParseValue_UnknownName(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo"},
		},
	})
	result := e.ParseValue("BAR")
	if result != nil {
		t.Fatalf("expected nil, got: %v", result)
	}
}

func TestEnumDescription(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:        "TestEnum",
		Description: "an enum",
		Values: graphql.EnumValueConfigMap{
			"A": &graphql.EnumValueConfig{},
		},
	})
	if e.Description() != "an enum" {
		t.Fatalf("expected 'an enum', got: %q", e.Description())
	}
}

func TestInputObjectFieldGetters(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"field": &graphql.InputObjectFieldConfig{
				Type:        graphql.String,
				Description: "a field",
			},
		},
	})
	field := io.Fields()["field"]
	if field.Name() != "field" {
		t.Fatalf("expected 'field', got: %q", field.Name())
	}
	if field.Description() != "a field" {
		t.Fatalf("expected 'a field', got: %q", field.Description())
	}
	if field.String() != "field" {
		t.Fatalf("expected 'field', got: %q", field.String())
	}
	if field.Error() != nil {
		t.Fatalf("expected nil error, got: %v", field.Error())
	}
}

func TestNewInputObject_EmptyName(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{Name: ""})
	if io.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestInputObjectDefineFieldMap_NilFieldConfig(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"a": nil,
		},
	})
	fields := io.Fields()
	if _, ok := fields["a"]; ok {
		t.Fatal("expected nil field config to be skipped")
	}
}

func TestInputObjectDefineFieldMap_InvalidFieldName(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"123invalid": &graphql.InputObjectFieldConfig{
				Type: graphql.String,
			},
			"valid": &graphql.InputObjectFieldConfig{
				Type: graphql.String,
			},
		},
	})
	fields := io.Fields()
	if _, ok := fields["123invalid"]; ok {
		t.Fatal("expected invalid field name to be skipped")
	}
	if _, ok := fields["valid"]; !ok {
		t.Fatal("expected valid field to be present")
	}
}

func TestInputObjectAddFieldConfig_WithThunk(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: (graphql.InputObjectConfigFieldMapThunk)(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{
				"a": &graphql.InputObjectFieldConfig{Type: graphql.String},
			}
		}),
	})
	io.AddFieldConfig("b", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if io.Error() == nil {
		t.Fatal("expected error when adding field to thunk-based input object")
	}
}

func TestInputObjectDescription(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:        "TestInput",
		Description: "an input",
	})
	if io.Description() != "an input" {
		t.Fatalf("expected 'an input', got: %q", io.Description())
	}
}

func TestInputObjectError(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{Name: ""})
	if io.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestListDescription(t *testing.T) {
	l := graphql.NewList(graphql.String)
	if l.Description() != "" {
		t.Fatalf("expected empty description, got: %q", l.Description())
	}
}

func TestListString_NilOfType(t *testing.T) {
	l := &graphql.List{}
	str := fmt.Sprintf("%v", l)
	if str != "" {
		t.Fatalf("expected empty string, got: %q", str)
	}
}

func TestNonNullDescription(t *testing.T) {
	nn := graphql.NewNonNull(graphql.String)
	if nn.Description() != "" {
		t.Fatalf("expected empty description, got: %q", nn.Description())
	}
}

func TestNonNullString_NilOfType(t *testing.T) {
	nn := &graphql.NonNull{}
	str := fmt.Sprintf("%v", nn)
	if str != "" {
		t.Fatalf("expected empty string, got: %q", str)
	}
}

func TestEnumParseLiteral(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo"},
		},
	})
	result := e.ParseLiteral(&ast.EnumValue{Value: "FOO"})
	if result != "internalFoo" {
		t.Fatalf("expected 'internalFoo', got: %v", result)
	}
	result = e.ParseLiteral(&ast.EnumValue{Value: "BAR"})
	if result != nil {
		t.Fatalf("expected nil for unknown value, got: %v", result)
	}
	result = e.ParseLiteral(&ast.StringValue{Value: "FOO"})
	if result != nil {
		t.Fatalf("expected nil for non-enum value, got: %v", result)
	}
}

func TestEnumValues(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo", DeprecationReason: "old", Description: "a value"},
		},
	})
	vals := e.Values()
	if len(vals) != 1 {
		t.Fatalf("expected 1 value, got: %d", len(vals))
	}
	if vals[0].Name != "FOO" {
		t.Fatalf("expected 'FOO', got: %q", vals[0].Name)
	}
	if vals[0].Value != "internalFoo" {
		t.Fatalf("expected 'internalFoo', got: %v", vals[0].Value)
	}
	if vals[0].DeprecationReason != "old" {
		t.Fatalf("expected 'old', got: %q", vals[0].DeprecationReason)
	}
	if vals[0].Description != "a value" {
		t.Fatalf("expected 'a value', got: %q", vals[0].Description)
	}
}

func TestEnumDefaultValue(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{},
		},
	})
	vals := e.Values()
	if vals[0].Value != "FOO" {
		t.Fatalf("expected default value 'FOO', got: %v", vals[0].Value)
	}
}

func TestEnumSerialize_ValueLookupMiss(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"FOO": &graphql.EnumValueConfig{Value: "internalFoo"},
		},
	})
	result := e.Serialize("nonexistent")
	if result != nil {
		t.Fatalf("expected nil, got: %v", result)
	}
}

func TestObjectFieldsThunk(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name: "Test",
		Fields: (graphql.FieldsThunk)(func() graphql.Fields {
			return graphql.Fields{
				"a": &graphql.Field{Type: graphql.String},
			}
		}),
	})
	fields := obj.Fields()
	if len(fields) != 1 {
		t.Fatalf("expected 1 field, got: %d", len(fields))
	}
}

func TestObjectInterfacesThunk(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "Named"})
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name: "TestObject",
		Interfaces: (graphql.InterfacesThunk)(func() []*graphql.Interface {
			return []*graphql.Interface{iface}
		}),
		IsTypeOf: func(p graphql.IsTypeOfParams) bool { return true },
	})
	ifaces := obj.Interfaces()
	if len(ifaces) != 1 {
		t.Fatalf("expected 1 interface, got: %d", len(ifaces))
	}
}

func TestUnionTypes_Thunk(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: "SomeObject"})
	u := graphql.NewUnion(graphql.UnionConfig{
		Name: "TestUnion",
		Types: (graphql.UnionTypesThunk)(func() []*graphql.Object {
			return []*graphql.Object{obj}
		}),
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	types := u.Types()
	if len(types) != 1 {
		t.Fatalf("expected 1 type, got: %d", len(types))
	}
}

func TestUnionTypes_Nil(t *testing.T) {
	u := graphql.NewUnion(graphql.UnionConfig{
		Name: "TestUnion",
	})
	u.Types()
	if u.Error() == nil {
		t.Fatal("expected error for missing types")
	}
}

func TestDefineUnionTypes_WithResolveType(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:     "SomeObject",
		IsTypeOf: func(p graphql.IsTypeOfParams) bool { return true },
	})
	u := graphql.NewUnion(graphql.UnionConfig{
		Name:        "TestUnion",
		Types:       []*graphql.Object{obj},
		ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object { return nil },
	})
	types := u.Types()
	if len(types) != 1 {
		t.Fatalf("expected 1 type, got: %d", len(types))
	}
}

func TestDefineUnionTypes_NoResolveTypeNoIsTypeOf(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name: "SomeObject",
	})
	u := graphql.NewUnion(graphql.UnionConfig{
		Name:  "TestUnion",
		Types: []*graphql.Object{obj},
	})
	u.Types()
	if u.Error() == nil {
		t.Fatal("expected error when neither ResolveType nor IsTypeOf is provided")
	}
}

func TestDefineFieldMap_NilFieldType(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: nil,
			},
		},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
	})
	if err == nil {
		t.Fatal("expected error for nil field type")
	}
}

func TestDefineFieldMap_FieldTypeWithError(t *testing.T) {
	badType := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "",
		Serialize: func(v interface{}) interface{} { return v },
	})
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: badType,
			},
		},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
	})
	if err == nil {
		t.Fatal("expected error for field type with error")
	}
}

func TestDefineFieldMap_InvalidFieldName(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"123invalid": &graphql.Field{
				Type: graphql.String,
			},
		},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
	})
	if err == nil {
		t.Fatal("expected error for invalid field name")
	}
}

func TestDefineFieldMap_InvalidArgName(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"123invalid": &graphql.ArgumentConfig{
						Type: graphql.String,
					},
				},
			},
		},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
	})
	if err == nil {
		t.Fatal("expected error for invalid argument name")
	}
}

func TestDefineFieldMap_NilArg(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"field": &graphql.Field{
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{
					"input": nil,
				},
			},
		},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
	})
	if err == nil {
		t.Fatal("expected error for nil argument")
	}
}

func TestObjectName(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: "Foo"})
	if obj.Name() != "Foo" {
		t.Fatalf("expected 'Foo', got: %q", obj.Name())
	}
}

func TestObjectString(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: "Foo"})
	if obj.String() != "Foo" {
		t.Fatalf("expected 'Foo', got: %q", obj.String())
	}
}

func TestInterfaceName(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "Bar"})
	if iface.Name() != "Bar" {
		t.Fatalf("expected 'Bar', got: %q", iface.Name())
	}
}

func TestInterfaceString(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "Bar"})
	if iface.String() != "Bar" {
		t.Fatalf("expected 'Bar', got: %q", iface.String())
	}
}

func TestUnionName(t *testing.T) {
	u := graphql.NewUnion(graphql.UnionConfig{Name: "Baz"})
	if u.Name() != "Baz" {
		t.Fatalf("expected 'Baz', got: %q", u.Name())
	}
}

func TestUnionString(t *testing.T) {
	u := graphql.NewUnion(graphql.UnionConfig{Name: "Baz"})
	if u.String() != "Baz" {
		t.Fatalf("expected 'Baz', got: %q", u.String())
	}
}

func TestEnumString(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:   "Color",
		Values: graphql.EnumValueConfigMap{"RED": &graphql.EnumValueConfig{}},
	})
	if e.String() != "Color" {
		t.Fatalf("expected 'Color', got: %q", e.String())
	}
}

func TestInputObjectString(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Input"})
	if io.String() != "Input" {
		t.Fatalf("expected 'Input', got: %q", io.String())
	}
}

func TestInputObjectName(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Input"})
	if io.Name() != "Input" {
		t.Fatalf("expected 'Input', got: %q", io.Name())
	}
}

func TestListName(t *testing.T) {
	l := graphql.NewList(graphql.String)
	if l.Name() != "[String]" {
		t.Fatalf("expected '[String]', got: %q", l.Name())
	}
}

func TestListError(t *testing.T) {
	l := graphql.NewList(nil)
	if l.Error() == nil {
		t.Fatal("expected error for nil OfType")
	}
}

func TestNonNullName(t *testing.T) {
	nn := graphql.NewNonNull(graphql.String)
	if nn.Name() != "String!" {
		t.Fatalf("expected 'String!', got: %q", nn.Name())
	}
}

func TestNonNullError(t *testing.T) {
	nn := graphql.NewNonNull(nil)
	if nn.Error() == nil {
		t.Fatal("expected error for nil OfType")
	}
}

func TestInterfaceFields_Thunk(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{
		Name: "TestInterface",
		Fields: (graphql.FieldsThunk)(func() graphql.Fields {
			return graphql.Fields{
				"a": &graphql.Field{Type: graphql.String},
			}
		}),
	})
	fields := iface.Fields()
	if len(fields) != 1 {
		t.Fatalf("expected 1 field, got: %d", len(fields))
	}
}

func TestInputObjectDefineFieldMap_FieldTypeNil(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"field": &graphql.InputObjectFieldConfig{
				Type: nil,
			},
		},
	})
	io.Fields()
	if io.Error() == nil {
		t.Fatal("expected error for nil field type")
	}
}

func TestInputObjectDefineFieldMap_EmptyFieldMap(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "TestInput",
		Fields: graphql.InputObjectConfigFieldMap{},
	})
	io.Fields()
	if io.Error() == nil {
		t.Fatal("expected error for empty field map")
	}
}

func TestInputObjectFields_WithThunk(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: (graphql.InputObjectConfigFieldMapThunk)(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{
				"a": &graphql.InputObjectFieldConfig{Type: graphql.String},
			}
		}),
	})
	fields := io.Fields()
	if len(fields) != 1 {
		t.Fatalf("expected 1 field, got: %d", len(fields))
	}
}

func TestScalarParseLiteral_NilFn(t *testing.T) {
	scalar := graphql.NewScalar(graphql.ScalarConfig{
		Name:      "Test",
		Serialize: func(v interface{}) interface{} { return v },
	})
	result := scalar.ParseLiteral(&ast.StringValue{Value: "hello"})
	if result != nil {
		t.Fatalf("expected nil, got: %v", result)
	}
}

func TestDefineFieldMap_EmptyFields(t *testing.T) {
	query := graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{},
	})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: query,
	})
	if err == nil {
		t.Fatal("expected error for empty field map")
	}
}

func TestObjectError(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: ""})
	if obj.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestInterfaceError(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: ""})
	if iface.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestUnionError(t *testing.T) {
	u := graphql.NewUnion(graphql.UnionConfig{Name: ""})
	if u.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestEnumError(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:   "123bad",
		Values: graphql.EnumValueConfigMap{"A": &graphql.EnumValueConfig{}},
	})
	if e.Error() == nil {
		t.Fatal("expected error for invalid name")
	}
}

func TestNewEnum_EmptyName(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:   "",
		Values: graphql.EnumValueConfigMap{"A": &graphql.EnumValueConfig{}},
	})
	if e.Error() == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestNewInterface_InvalidName(t *testing.T) {
	iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "123invalid"})
	if iface.Error() == nil {
		t.Fatal("expected error for invalid name")
	}
}

func TestNewUnion_InvalidName(t *testing.T) {
	u := graphql.NewUnion(graphql.UnionConfig{Name: "123invalid"})
	if u.Error() == nil {
		t.Fatal("expected error for invalid name")
	}
}

func TestEnumDefineEnumValues_InvalidValueName(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name: "TestEnum",
		Values: graphql.EnumValueConfigMap{
			"123invalid": &graphql.EnumValueConfig{},
		},
	})
	if e.Error() == nil {
		t.Fatal("expected error for invalid value name")
	}
}

func TestInputObjectAddFieldConfig_EmptyName(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"a": &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	io.AddFieldConfig("", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if io.Error() != nil {
		t.Fatalf("unexpected error: %v", io.Error())
	}
}

func TestInputObjectAddFieldConfig_NilConfig(t *testing.T) {
	io := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "TestInput",
		Fields: graphql.InputObjectConfigFieldMap{
			"a": &graphql.InputObjectFieldConfig{Type: graphql.String},
		},
	})
	io.AddFieldConfig("b", nil)
	if io.Error() != nil {
		t.Fatalf("unexpected error: %v", io.Error())
	}
}

func TestListNewList_NilType(t *testing.T) {
	l := graphql.NewList(nil)
	if l.Error() == nil {
		t.Fatal("expected error for nil OfType")
	}
}

func TestNonNullNewNonNull_NilType(t *testing.T) {
	nn := graphql.NewNonNull(nil)
	if nn.Error() == nil {
		t.Fatal("expected error for nil OfType")
	}
}

func TestNonNullNewNonNull_WrapsNonNull(t *testing.T) {
	nn := graphql.NewNonNull(graphql.NewNonNull(graphql.String))
	if nn.Error() == nil {
		t.Fatal("expected error for wrapping NonNull in NonNull")
	}
}

func TestScalarParseValue_WithParseValueFn(t *testing.T) {
	scalar := graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Custom",
		Serialize:    func(v interface{}) interface{} { return v },
		ParseValue:   func(v interface{}) interface{} { return "parsed:" + v.(string) },
		ParseLiteral: func(v ast.Value) interface{} { return nil },
	})
	result := scalar.ParseValue("hello")
	if result != "parsed:hello" {
		t.Fatalf("expected 'parsed:hello', got: %v", result)
	}
}

func TestScalarMissingSerialize(t *testing.T) {
	scalar := graphql.NewScalar(graphql.ScalarConfig{
		Name: "Test",
	})
	if scalar.Error() == nil {
		t.Fatal("expected error when Serialize is nil")
	}
}

func TestScalarMissingBothParseFn(t *testing.T) {
	scalar := graphql.NewScalar(graphql.ScalarConfig{
		Name:       "Test",
		Serialize:  func(v interface{}) interface{} { return v },
		ParseValue: func(v interface{}) interface{} { return v },
	})
	if scalar.Error() == nil {
		t.Fatal("expected error when only ParseValue is provided without ParseLiteral")
	}
}

func TestScalarSerialize(t *testing.T) {
	serializeFn := func(value interface{}) interface{} {
		if intVal, ok := value.(int); ok && intVal%2 == 1 {
			return intVal
		}
		return nil
	}

	tests := []struct {
		name     string
		config   graphql.ScalarConfig
		input    interface{}
		expected interface{}
	}{
		{
			name: "Serialize with custom function should call function",
			config: graphql.ScalarConfig{
				Name:      "OddInt",
				Serialize: serializeFn,
			},
			input:    3,
			expected: 3,
		},
		{
			name: "Serialize with custom function returns nil for even number",
			config: graphql.ScalarConfig{
				Name:      "OddInt",
				Serialize: serializeFn,
			},
			input:    4,
			expected: nil,
		},
		{
			name: "Serialize with nil function should return input value",
			config: graphql.ScalarConfig{
				Name:      "TestScalar",
				Serialize: nil,
			},
			input:    "test",
			expected: "test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scalar := graphql.NewScalar(tt.config)
			result := scalar.Serialize(tt.input)
			if result != tt.expected {
				t.Errorf("Serialize(%v) = %v; want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestScalarParseValue(t *testing.T) {
	parseValueFn := func(value interface{}) interface{} {
		if strVal, ok := value.(string); ok {
			return "parsed:" + strVal
		}
		return nil
	}
	parseLiteralFn := func(valueAST ast.Value) interface{} { return nil }

	tests := []struct {
		name     string
		config   graphql.ScalarConfig
		input    interface{}
		expected interface{}
	}{
		{
			name: "ParseValue with custom function should parse string",
			config: graphql.ScalarConfig{
				Name:         "StringScalar",
				Serialize:    func(v interface{}) interface{} { return v },
				ParseValue:   parseValueFn,
				ParseLiteral: parseLiteralFn,
			},
			input:    "hello",
			expected: "parsed:hello",
		},
		{
			name: "ParseValue with custom function rejects non-string",
			config: graphql.ScalarConfig{
				Name:         "StringScalar",
				Serialize:    func(v interface{}) interface{} { return v },
				ParseValue:   parseValueFn,
				ParseLiteral: parseLiteralFn,
			},
			input:    123,
			expected: nil,
		},
		{
			name: "ParseValue with nil function should return input value as-is",
			config: graphql.ScalarConfig{
				Name:      "TestScalar",
				Serialize: func(v interface{}) interface{} { return v },
			},
			input:    "test",
			expected: "test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scalar := graphql.NewScalar(tt.config)
			if err := scalar.Error(); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			result := scalar.ParseValue(tt.input)
			if result != tt.expected {
				t.Errorf("ParseValue(%v) = %v; want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestScalarDescription(t *testing.T) {
	tests := []struct {
		name        string
		description string
		expected    string
	}{
		{
			name:        "Description should return provided description",
			description: "A custom scalar type",
			expected:    "A custom scalar type",
		},
		{
			name:        "Description should return empty string when not provided",
			description: "",
			expected:    "",
		},
		{
			name:        "Description should return long description",
			description: "This is a longer description for a scalar type that can span multiple lines",
			expected:    "This is a longer description for a scalar type that can span multiple lines",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scalar := graphql.NewScalar(graphql.ScalarConfig{
				Name:        "TestScalar",
				Description: tt.description,
				Serialize:   func(v interface{}) interface{} { return v },
			})
			result := scalar.Description()
			if result != tt.expected {
				t.Errorf("Description() = %q; want %q", result, tt.expected)
			}
		})
	}
}

// TestEnum_ConcurrentFirstUse runs the first serializations and parses of an
// enum concurrently. Run with -race, it fails if the lookup maps are built
// without synchronization.
func TestEnum_ConcurrentFirstUse(t *testing.T) {
	color := graphql.NewEnum(graphql.EnumConfig{
		Name: "Color",
		Values: graphql.EnumValueConfigMap{
			"RED":  {Value: 0},
			"BLUE": {Value: 1},
		},
	})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"color": {
					Type: color,
					Args: graphql.FieldConfigArgument{"c": {Type: color}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return p.Args["c"], nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	const n = 8
	var wg sync.WaitGroup
	errs := make(chan string, 2*n)
	for i := 0; i < n; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ color(c: BLUE) }`})
			if len(result.Errors) != 0 || result.Data.(map[string]interface{})["color"] != "BLUE" {
				errs <- "literal: unexpected result"
			}
		}()
		go func() {
			defer wg.Done()
			result := graphql.Do(graphql.Params{
				Schema:         schema,
				RequestString:  `query ($c: Color) { color(c: $c) }`,
				VariableValues: map[string]interface{}{"c": "RED"},
			})
			if len(result.Errors) != 0 || result.Data.(map[string]interface{})["color"] != "RED" {
				errs <- "variable: unexpected result"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestEnum_UnhashableValuePanicsOnEveryUse(t *testing.T) {
	e := graphql.NewEnum(graphql.EnumConfig{
		Name:   "E",
		Values: graphql.EnumValueConfigMap{"A": {Value: []int{1}}},
	})
	for i := 0; i < 2; i++ {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Serialize call %d: want a panic building the lookup of an unhashable value", i+1)
				}
			}()
			// A hashable argument: only building the lookup can panic, so a
			// second call that returns means an empty map was cached.
			e.Serialize(0)
		}()
	}
	// The name lookup does not hash values and keeps working.
	if got, ok := e.ParseValue("A").([]int); !ok || len(got) != 1 || got[0] != 1 {
		t.Errorf("ParseValue(A) = %v, want [1]", e.ParseValue("A"))
	}
	if got := e.ParseLiteral(&ast.EnumValue{Value: "A"}); got == nil {
		t.Errorf("ParseLiteral(A) = nil, want [1]")
	}
}

func TestEnum_ZeroValueHasNoValues(t *testing.T) {
	var e graphql.Enum
	for i := 0; i < 2; i++ {
		if got := e.Serialize("A"); got != nil {
			t.Errorf("Serialize = %v, want nil", got)
		}
		if got := e.ParseValue("A"); got != nil {
			t.Errorf("ParseValue = %v, want nil", got)
		}
	}
}

// Interfaces returns the interfaces of InterfaceConfig.Interfaces, given as a
// list or a thunk, and reports a nil entry or a value of another type in
// Error.
func TestInterface_Interfaces(t *testing.T) {
	base := graphql.NewInterface(graphql.InterfaceConfig{Name: "Base", Fields: graphql.Fields{"id": {Type: graphql.ID}}})
	for _, config := range []interface{}{
		[]*graphql.Interface{base},
		graphql.InterfacesThunk(func() []*graphql.Interface { return []*graphql.Interface{base} }),
	} {
		iface := graphql.NewInterface(graphql.InterfaceConfig{Name: "Child", Interfaces: config, Fields: graphql.Fields{"id": {Type: graphql.ID}}})
		if got := iface.Interfaces(); len(got) != 1 || got[0] != base || iface.Error() != nil {
			t.Errorf("%T: %v, %v", config, got, iface.Error())
		}
	}
	if got := base.Interfaces(); got == nil || len(got) != 0 {
		t.Errorf("none: %#v", got)
	}
	withNil := graphql.NewInterface(graphql.InterfaceConfig{Name: "WithNil", Interfaces: []*graphql.Interface{nil}, Fields: graphql.Fields{"id": {Type: graphql.ID}}})
	if withNil.Interfaces(); withNil.Error() == nil || withNil.Error().Error() != `WithNil may only implement Interface types, it cannot implement: <nil>.` {
		t.Errorf("nil entry: %v", withNil.Error())
	}
	// Defining the fields afterwards keeps the error.
	if withNil.Fields(); withNil.Error() == nil {
		t.Error("the fields cleared the error of the interfaces")
	}
	wrong := graphql.NewInterface(graphql.InterfaceConfig{Name: "Wrong", Interfaces: "Base", Fields: graphql.Fields{"id": {Type: graphql.ID}}})
	if got := wrong.Interfaces(); got != nil || wrong.Error() == nil || wrong.Error().Error() != `unknown Interface.Interfaces type: string` {
		t.Errorf("wrong type: %v, %v", got, wrong.Error())
	}
}

var enumTypeTestColorType = graphql.NewEnum(graphql.EnumConfig{
	Name: "Color",
	Values: graphql.EnumValueConfigMap{
		"RED": &graphql.EnumValueConfig{
			Value: 0,
		},
		"GREEN": &graphql.EnumValueConfig{
			Value: 1,
		},
		"BLUE": &graphql.EnumValueConfig{
			Value: 2,
		},
	},
})
var enumTypeTestQueryType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Query",
	Fields: graphql.Fields{
		"colorEnum": &graphql.Field{
			Type: enumTypeTestColorType,
			Args: graphql.FieldConfigArgument{
				"fromEnum": &graphql.ArgumentConfig{
					Type: enumTypeTestColorType,
				},
				"fromInt": &graphql.ArgumentConfig{
					Type: graphql.Int,
				},
				"fromString": &graphql.ArgumentConfig{
					Type: graphql.String,
				},
			},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if fromInt, ok := p.Args["fromInt"]; ok {
					return fromInt, nil
				}
				if fromString, ok := p.Args["fromString"]; ok {
					return fromString, nil
				}
				if fromEnum, ok := p.Args["fromEnum"]; ok {
					return fromEnum, nil
				}
				return nil, nil
			},
		},
		"colorInt": &graphql.Field{
			Type: graphql.Int,
			Args: graphql.FieldConfigArgument{
				"fromEnum": &graphql.ArgumentConfig{
					Type: enumTypeTestColorType,
				},
				"fromInt": &graphql.ArgumentConfig{
					Type: graphql.Int,
				},
			},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if fromInt, ok := p.Args["fromInt"]; ok {
					return fromInt, nil
				}
				if fromEnum, ok := p.Args["fromEnum"]; ok {
					return fromEnum, nil
				}
				return nil, nil
			},
		},
	},
})
var enumTypeTestMutationType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Mutation",
	Fields: graphql.Fields{
		"favoriteEnum": &graphql.Field{
			Type: enumTypeTestColorType,
			Args: graphql.FieldConfigArgument{
				"color": &graphql.ArgumentConfig{
					Type: enumTypeTestColorType,
				},
			},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if color, ok := p.Args["color"]; ok {
					return color, nil
				}
				return nil, nil
			},
		},
	},
})

var enumTypeTestSubscriptionType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Subscription",
	Fields: graphql.Fields{
		"subscribeToEnum": &graphql.Field{
			Type: enumTypeTestColorType,
			Args: graphql.FieldConfigArgument{
				"color": &graphql.ArgumentConfig{
					Type: enumTypeTestColorType,
				},
			},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if color, ok := p.Args["color"]; ok {
					return color, nil
				}
				return nil, nil
			},
		},
	},
})

var enumTypeTestSchema, _ = graphql.NewSchema(graphql.SchemaConfig{
	Query:        enumTypeTestQueryType,
	Mutation:     enumTypeTestMutationType,
	Subscription: enumTypeTestSubscriptionType,
})

func executeEnumTypeTest(t *testing.T, query string) *graphql.Result {
	result := g(t, graphql.Params{
		Schema:        enumTypeTestSchema,
		RequestString: query,
	})
	return result
}
func executeEnumTypeTestWithParams(t *testing.T, query string, params map[string]interface{}) *graphql.Result {
	result := g(t, graphql.Params{
		Schema:         enumTypeTestSchema,
		RequestString:  query,
		VariableValues: params,
	})
	return result
}
func TestTypeSystem_EnumValues_AcceptsEnumLiteralsAsInput(t *testing.T) {
	query := "{ colorInt(fromEnum: GREEN) }"
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"colorInt": 1,
		},
	}
	result := executeEnumTypeTest(t, query)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestTypeSystem_EnumValues_EnumMayBeOutputType(t *testing.T) {
	query := "{ colorEnum(fromInt: 1) }"
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"colorEnum": "GREEN",
		},
	}
	result := executeEnumTypeTest(t, query)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_EnumMayBeBothInputAndOutputType(t *testing.T) {
	query := "{ colorEnum(fromEnum: GREEN) }"
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"colorEnum": "GREEN",
		},
	}
	result := executeEnumTypeTest(t, query)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_DoesNotAcceptStringLiterals(t *testing.T) {
	query := `{ colorEnum(fromEnum: "GREEN") }`
	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			{
				Message: "Argument \"fromEnum\" has invalid value \"GREEN\".\nExpected type \"Color\", found \"GREEN\".",
				Locations: []location.SourceLocation{
					{Line: 1, Column: 23},
				},
			},
		},
	}
	result := executeEnumTypeTest(t, query)
	if !testutil.EqualErrorMessage(expected, result, 0) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_DoesNotAcceptIncorrectInternalValue(t *testing.T) {
	query := `{ colorEnum(fromString: "GREEN") }`
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"colorEnum": nil,
		},
	}
	result := executeEnumTypeTest(t, query)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_DoesNotAcceptInternalValueInPlaceOfEnumLiteral(t *testing.T) {
	query := `{ colorEnum(fromEnum: 1) }`
	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			{
				Message: "Argument \"fromEnum\" has invalid value 1.\nExpected type \"Color\", found 1.",
				Locations: []location.SourceLocation{
					{Line: 1, Column: 23},
				},
			},
		},
	}
	result := executeEnumTypeTest(t, query)
	if !testutil.EqualErrorMessage(expected, result, 0) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestTypeSystem_EnumValues_DoesNotAcceptEnumLiteralInPlaceOfInt(t *testing.T) {
	query := `{ colorEnum(fromInt: GREEN) }`
	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			{
				Message: "Argument \"fromInt\" has invalid value GREEN.\nExpected type \"Int\", found GREEN.",
				Locations: []location.SourceLocation{
					{Line: 1, Column: 23},
				},
			},
		},
	}
	result := executeEnumTypeTest(t, query)
	if !testutil.EqualErrorMessage(expected, result, 0) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestTypeSystem_EnumValues_AcceptsJSONStringAsEnumVariable(t *testing.T) {
	query := `query test($color: Color!) { colorEnum(fromEnum: $color) }`
	params := map[string]interface{}{
		"color": "BLUE",
	}
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"colorEnum": "BLUE",
		},
	}
	result := executeEnumTypeTestWithParams(t, query, params)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestTypeSystem_EnumValues_AcceptsEnumLiteralsAsInputArgumentsToMutations(t *testing.T) {
	query := `mutation x($color: Color!) { favoriteEnum(color: $color) }`
	params := map[string]interface{}{
		"color": "GREEN",
	}
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"favoriteEnum": "GREEN",
		},
	}
	result := executeEnumTypeTestWithParams(t, query, params)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestTypeSystem_EnumValues_AcceptsEnumLiteralsAsInputArgumentsToSubscriptions(t *testing.T) {
	query := `subscription x($color: Color!) { subscribeToEnum(color: $color) }`
	params := map[string]interface{}{
		"color": "GREEN",
	}
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"subscribeToEnum": "GREEN",
		},
	}
	result := executeEnumTypeTestWithParams(t, query, params)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_DoesNotAcceptInternalValueAsEnumVariable(t *testing.T) {
	query := `query test($color: Color!) { colorEnum(fromEnum: $color) }`
	params := map[string]interface{}{
		"color": 2,
	}
	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			{
				Message: "Variable \"$color\" got invalid value 2.\nExpected type \"Color\", found \"2\".",
				Locations: []location.SourceLocation{
					{Line: 1, Column: 12},
				},
			},
		},
	}
	result := executeEnumTypeTestWithParams(t, query, params)
	if !testutil.EqualErrorMessage(expected, result, 0) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_DoesNotAcceptStringVariablesAsEnumInput(t *testing.T) {
	query := `query test($color: String!) { colorEnum(fromEnum: $color) }`
	params := map[string]interface{}{
		"color": "BLUE",
	}
	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			{
				Message: `Variable "$color" of type "String!" used in position expecting type "Color".`,
			},
		},
	}
	result := executeEnumTypeTestWithParams(t, query, params)
	if !testutil.EqualErrorMessage(expected, result, 0) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_DoesNotAcceptInternalValueVariableAsEnumInput(t *testing.T) {
	query := `query test($color: Int!) { colorEnum(fromEnum: $color) }`
	params := map[string]interface{}{
		"color": 2,
	}
	expected := &graphql.Result{
		Data: nil,
		Errors: []gqlerrors.FormattedError{
			{
				Message: `Variable "$color" of type "Int!" used in position expecting type "Color".`,
			},
		},
	}
	result := executeEnumTypeTestWithParams(t, query, params)
	if !testutil.EqualErrorMessage(expected, result, 0) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_EnumValueMayHaveAnInternalValueOfZero(t *testing.T) {
	query := `{
        colorEnum(fromEnum: RED)
        colorInt(fromEnum: RED)
      }`
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"colorEnum": "RED",
			"colorInt":  0,
		},
	}
	result := executeEnumTypeTest(t, query)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}
func TestTypeSystem_EnumValues_EnumValueMayBeNullable(t *testing.T) {
	query := `{
        colorEnum
        colorInt
      }`
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"colorEnum": nil,
			"colorInt":  nil,
		},
	}
	result := executeEnumTypeTest(t, query)
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestTypeSystem_EnumValues_EnumValueMayBePointer(t *testing.T) {
	var enumTypeTestSchema, _ = graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"query": &graphql.Field{
					Type: graphql.NewObject(graphql.ObjectConfig{
						Name: "query",
						Fields: graphql.Fields{
							"color": &graphql.Field{
								Type: enumTypeTestColorType,
							},
							"foo": &graphql.Field{
								Description: "foo field",
								Type:        graphql.Int,
							},
						},
					}),
					Resolve: func(_ graphql.ResolveParams) (interface{}, error) {
						one := 1
						return struct {
							Color *int `graphql:"color"`
							Foo   *int `graphql:"foo"`
						}{&one, &one}, nil
					},
				},
			},
		}),
	})
	query := "{ query { color foo } }"
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"query": map[string]interface{}{
				"color": "GREEN",
				"foo":   1}}}
	result := g(t, graphql.Params{
		Schema:        enumTypeTestSchema,
		RequestString: query,
	})
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

func TestTypeSystem_EnumValues_EnumValueMayBeNilPointer(t *testing.T) {
	var enumTypeTestSchema, _ = graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"query": &graphql.Field{
					Type: graphql.NewObject(graphql.ObjectConfig{
						Name: "query",
						Fields: graphql.Fields{
							"color": &graphql.Field{
								Type: enumTypeTestColorType,
							},
						},
					}),
					Resolve: func(_ graphql.ResolveParams) (interface{}, error) {
						return struct {
							Color *int `graphql:"color"`
						}{nil}, nil
					},
				},
			},
		}),
	})
	query := "{ query { color } }"
	expected := &graphql.Result{
		Data: map[string]interface{}{
			"query": map[string]interface{}{
				"color": nil,
			}},
	}
	result := g(t, graphql.Params{
		Schema:        enumTypeTestSchema,
		RequestString: query,
	})
	if !reflect.DeepEqual(expected, result) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(expected, result))
	}
}

// An input object field with an invalid name makes the type invalid, as it
// does for an object field, so the schema is rejected instead of being built
// without the field.
func TestInputObject_InvalidFieldNameRejectsTheSchema(t *testing.T) {
	newInput := func(fields graphql.InputObjectConfigFieldMap) *graphql.InputObject {
		return graphql.NewInputObject(graphql.InputObjectConfig{Name: "Patch", Fields: fields})
	}
	newSchema := func(input *graphql.InputObject) error {
		_, err := graphql.NewSchema(graphql.SchemaConfig{
			Query: graphql.NewObject(graphql.ObjectConfig{
				Name: "Query",
				Fields: graphql.Fields{
					"update": &graphql.Field{
						Type: graphql.Boolean,
						Args: graphql.FieldConfigArgument{"patch": &graphql.ArgumentConfig{Type: input}},
					},
				},
			}),
		})
		return err
	}

	tests := []struct {
		name   string
		fields graphql.InputObjectConfigFieldMap
		want   string
	}{
		{"leading digit", graphql.InputObjectConfigFieldMap{
			"1bad":  &graphql.InputObjectFieldConfig{Type: graphql.String},
			"title": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"1bad" does not`},
		{"dash", graphql.InputObjectConfigFieldMap{
			"first-name": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"first-name" does not`},
		{"empty", graphql.InputObjectConfigFieldMap{
			"":      &graphql.InputObjectFieldConfig{Type: graphql.String},
			"title": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"" does not`},
		{"empty before other invalid names", graphql.InputObjectConfigFieldMap{
			"a-a": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"":    &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"" does not`},
		{"the first of several in name order", graphql.InputObjectConfigFieldMap{
			"b-b": &graphql.InputObjectFieldConfig{Type: graphql.String},
			"a-a": &graphql.InputObjectFieldConfig{Type: graphql.String},
		}, `"a-a" does not`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := newInput(tt.fields)
			input.Fields()
			if err := input.Error(); err == nil || !strings.Contains(err.Error(), "Names must match") || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Error() = %v, want one with %q", err, tt.want)
			}
			if err := newSchema(newInput(tt.fields)); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("NewSchema: got %v, want an error with %q", err, tt.want)
			}
		})
	}

	thunk := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "Patch",
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{"1bad": &graphql.InputObjectFieldConfig{Type: graphql.String}}
		}),
	})
	if err := newSchema(thunk); err == nil || !strings.Contains(err.Error(), `"1bad" does not`) {
		t.Errorf("fields from a thunk: got %v", err)
	}

	valid := newInput(graphql.InputObjectConfigFieldMap{
		"title":  &graphql.InputObjectFieldConfig{Type: graphql.String},
		"_draft": &graphql.InputObjectFieldConfig{Type: graphql.Boolean},
	})
	if err := newSchema(valid); err != nil {
		t.Errorf("valid names: %v", err)
	}
}

func TestInputObject_InvalidFieldNameRejectsAppendType(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name:   "Query",
			Fields: graphql.Fields{"ok": &graphql.Field{Type: graphql.Boolean}},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Patch",
		Fields: graphql.InputObjectConfigFieldMap{"1bad": &graphql.InputObjectFieldConfig{Type: graphql.String}},
	})
	if err := schema.AppendType(input); err == nil || !strings.Contains(err.Error(), `"1bad" does not`) {
		t.Errorf("got %v", err)
	}
	if schema.Type("Patch") != nil {
		t.Error("the rejected input object is in the schema")
	}
}

// withinTime fails the test when f does not return in time, as when defining
// fields waits for itself.
func withinTime(t *testing.T, name string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not return", name)
	}
}

// A thunk may call AddFieldConfig on its own type, which has no effect on a
// type whose fields come from a thunk.
func TestAddFieldConfig_FromOwnThunk(t *testing.T) {
	var object *graphql.Object
	object = graphql.NewObject(graphql.ObjectConfig{Name: "Thunked", Fields: graphql.FieldsThunk(func() graphql.Fields {
		object.AddFieldConfig("extra", &graphql.Field{Type: graphql.String})
		return graphql.Fields{"a": {Type: graphql.String}}
	})})
	var iface *graphql.Interface
	iface = graphql.NewInterface(graphql.InterfaceConfig{Name: "ThunkedNode", Fields: graphql.FieldsThunk(func() graphql.Fields {
		iface.AddFieldConfig("extra", &graphql.Field{Type: graphql.String})
		return graphql.Fields{"a": {Type: graphql.String}}
	})})
	var input *graphql.InputObject
	input = graphql.NewInputObject(graphql.InputObjectConfig{Name: "ThunkedInput", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		input.AddFieldConfig("extra", &graphql.InputObjectFieldConfig{Type: graphql.String})
		return graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}}
	})})
	withinTime(t, "Object.Fields", func() {
		if got := len(object.Fields()); got != 1 {
			t.Errorf("object fields %d", got)
		}
	})
	withinTime(t, "Interface.Fields", func() {
		if got := len(iface.Fields()); got != 1 {
			t.Errorf("interface fields %d", got)
		}
	})
	withinTime(t, "InputObject.Fields", func() {
		if got := len(input.Fields()); got != 1 {
			t.Errorf("input fields %d", got)
		}
	})
}

// AddFieldConfig on one input object may run from several goroutines.
func TestInputObjectAddFieldConfig_Concurrent(t *testing.T) {
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Concurrent",
		Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}},
	})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			input.AddFieldConfig(fmt.Sprintf("f%d", i), &graphql.InputObjectFieldConfig{Type: graphql.String})
		}()
	}
	wg.Wait()
	if got := len(input.Fields()); got != 9 || input.Error() != nil {
		t.Errorf("%d fields, error %v", got, input.Error())
	}
}

// A thunk may read the fields of its own type, guarded so that it does not
// recurse forever, as defining them does not hold a lock.
func TestFields_ReadFromOwnThunk(t *testing.T) {
	var object *graphql.Object
	inside := false
	object = graphql.NewObject(graphql.ObjectConfig{Name: "Reading", Fields: graphql.FieldsThunk(func() graphql.Fields {
		if !inside {
			inside = true
			object.Fields()
			inside = false
		}
		return graphql.Fields{"a": {Type: graphql.String}}
	})})
	withinTime(t, "Object.Fields", func() {
		if got := len(object.Fields()); got != 1 {
			t.Errorf("fields %d", got)
		}
	})

	// The outer definition completes last and is the one kept, even when the
	// nested read defined other fields.
	var partial *graphql.Object
	nested := false
	partial = graphql.NewObject(graphql.ObjectConfig{Name: "Partial", Fields: graphql.FieldsThunk(func() graphql.Fields {
		if nested {
			return graphql.Fields{"a": {Type: graphql.String}}
		}
		nested = true
		partial.Fields()
		nested = false
		return graphql.Fields{"a": {Type: graphql.String}, "b": {Type: graphql.String}}
	})})
	withinTime(t, "Object.Fields", func() {
		if got := len(partial.Fields()); got != 2 {
			t.Errorf("first read: %d fields", got)
		}
		if got := len(partial.Fields()); got != 2 {
			t.Errorf("second read: %d fields", got)
		}
	})
}

// An invalid field added while requests define and read a type's fields
// and error does not race, and the type reports it.
func TestAddFieldConfig_InvalidWhileReading(t *testing.T) {
	object := graphql.NewObject(graphql.ObjectConfig{Name: "Reported", Fields: graphql.Fields{"a": {Type: graphql.String}}})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "ReportedInput", Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}}})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if i == 0 {
				object.AddFieldConfig("broken", &graphql.Field{})
				input.AddFieldConfig("broken", &graphql.InputObjectFieldConfig{})
			}
			object.AddFieldConfig(fmt.Sprintf("f%d", i), &graphql.Field{Type: graphql.String})
			input.AddFieldConfig(fmt.Sprintf("f%d", i), &graphql.InputObjectFieldConfig{Type: graphql.String})
		}()
		go func() {
			defer wg.Done()
			object.Fields()
			_ = object.Error()
			input.Fields()
			_ = input.Error()
		}()
	}
	wg.Wait()
	object.Fields()
	input.Fields()
	if object.Error() == nil || input.Error() == nil {
		t.Errorf("errors %v, %v", object.Error(), input.Error())
	}
}

// An input object that has been defined keeps the fields of a later
// definition that fails, as it always did, so that every read returns the
// same map until its config changes again.
func TestInputObjectAddFieldConfig_InvalidKeepsOneMap(t *testing.T) {
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:   "Kept",
		Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}},
	})
	input.Fields()
	input.AddFieldConfig("broken", &graphql.InputObjectFieldConfig{})
	if input.Error() == nil {
		t.Fatal("no error for a field without a type")
	}
	first, second := input.Fields(), input.Fields()
	if reflect.ValueOf(first).Pointer() != reflect.ValueOf(second).Pointer() {
		t.Error("each read defined the fields again")
	}
}

func TestEnum_SharedValueSerializesAsTheLastName(t *testing.T) {
	for i := 0; i < 20; i++ {
		e := graphql.NewEnum(graphql.EnumConfig{Name: "E", Values: graphql.EnumValueConfigMap{
			"C": {Value: 1}, "A": {Value: 1}, "B": {Value: 1}, "D": {Value: 2},
		}})
		if got := e.Serialize(1); got != "C" {
			t.Fatalf("Serialize(1) = %v, want C", got)
		}
		for _, name := range []string{"A", "B", "C"} {
			if got := e.ParseValue(name); got != 1 {
				t.Fatalf("ParseValue(%s) = %v, want 1", name, got)
			}
		}
	}
}

type testNamedType interface {
}
type testPet interface {
}
type testDog2 struct {
	Name  string `json:"name"`
	Barks bool   `json:"barks"`
}

type testCat2 struct {
	Name  string `json:"name"`
	Meows bool   `json:"meows"`
}

type testPerson struct {
	Name    string          `json:"name"`
	Pets    []testPet       `json:"pets"`
	Friends []testNamedType `json:"friends"`
}

var namedType = graphql.NewInterface(graphql.InterfaceConfig{
	Name: "Named",
	Fields: graphql.Fields{
		"name": &graphql.Field{
			Type: graphql.String,
		},
	},
})
var dogType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Dog",
	Interfaces: []*graphql.Interface{
		namedType,
	},
	Fields: graphql.Fields{
		"name": &graphql.Field{
			Type: graphql.String,
		},
		"barks": &graphql.Field{
			Type: graphql.Boolean,
		},
	},
	IsTypeOf: func(p graphql.IsTypeOfParams) bool {
		_, ok := p.Value.(*testDog2)
		return ok
	},
})
var catType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Cat",
	Interfaces: []*graphql.Interface{
		namedType,
	},
	Fields: graphql.Fields{
		"name": &graphql.Field{
			Type: graphql.String,
		},
		"meows": &graphql.Field{
			Type: graphql.Boolean,
		},
	},
	IsTypeOf: func(p graphql.IsTypeOfParams) bool {
		_, ok := p.Value.(*testCat2)
		return ok
	},
})
var petType = graphql.NewUnion(graphql.UnionConfig{
	Name: "Pet",
	Types: []*graphql.Object{
		dogType, catType,
	},
	ResolveType: func(p graphql.ResolveTypeParams) *graphql.Object {
		if _, ok := p.Value.(*testCat2); ok {
			return catType
		}
		if _, ok := p.Value.(*testDog2); ok {
			return dogType
		}
		return nil
	},
})
var personType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Person",
	Interfaces: []*graphql.Interface{
		namedType,
	},
	Fields: graphql.Fields{
		"name": &graphql.Field{
			Type: graphql.String,
		},
		"pets": &graphql.Field{
			Type: graphql.NewList(petType),
		},
		"friends": &graphql.Field{
			Type: graphql.NewList(namedType),
		},
	},
	IsTypeOf: func(p graphql.IsTypeOfParams) bool {
		_, ok := p.Value.(*testPerson)
		return ok
	},
})

// oneOfSchema has a OneOf Input Object By, an argument of that type on f and
// a non-null one on g; both fields return their argument printed.
func oneOfSchema(t *testing.T, mode graphql.CoercionMode) graphql.Schema {
	t.Helper()
	by := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:    "By",
		IsOneOf: true,
		Fields: graphql.InputObjectConfigFieldMap{
			"id":   {Type: graphql.ID},
			"name": {Type: graphql.String},
		},
	})
	echo := func(p graphql.ResolveParams) (interface{}, error) {
		return fmt.Sprint(p.Args["by"]), nil
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"by": {Type: by}}, Resolve: echo},
			"g": {Type: graphql.String, Args: graphql.FieldConfigArgument{"by": {Type: graphql.NewNonNull(by)}}, Resolve: echo},
		}}),
		Coercion: graphql.CoercionConfig{Mode: mode},
	})
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// IsOneOf reports InputObjectConfig.IsOneOf, false by default.
func TestInputObject_IsOneOf(t *testing.T) {
	schema := oneOfSchema(t, graphql.CoercionLegacy)
	if by := schema.Type("By").(*graphql.InputObject); !by.IsOneOf() {
		t.Error("By is not OneOf")
	}
	plain := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Plain", Fields: graphql.InputObjectConfigFieldMap{"a": {Type: graphql.String}}})
	if plain.IsOneOf() {
		t.Error("Plain is OneOf")
	}
}

// The DeprecationReason of an argument or input field config reaches the
// Argument and InputObjectField that NewObject, NewDirective and
// NewInputObject define.
func TestDeprecationReason_ArgumentsAndInputFields(t *testing.T) {
	object := graphql.NewObject(graphql.ObjectConfig{Name: "Obj", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{
			"old": {Type: graphql.Int, DeprecationReason: "Use new."},
		}},
	}})
	if got := object.Fields()["f"].Args[0].DeprecationReason; got != "Use new." {
		t.Errorf("field argument: %q", got)
	}
	directive := graphql.NewDirective(graphql.DirectiveConfig{Name: "d", Locations: []string{graphql.DirectiveLocationField}, Args: graphql.FieldConfigArgument{
		"old": {Type: graphql.Int, DeprecationReason: "Use new."},
	}})
	if got := directive.Args[0].DeprecationReason; got != "Use new." {
		t.Errorf("directive argument: %q", got)
	}
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
		"old": {Type: graphql.Int, DeprecationReason: "Use new."},
	}})
	if got := input.Fields()["old"].DeprecationReason; got != "Use new." {
		t.Errorf("input field: %q", got)
	}
}

func TestObjectAddFieldConfigThunk(t *testing.T) {
	calls := 0
	original := graphql.Fields{"value": &graphql.Field{Type: graphql.String}}
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:                     "DeferredOutput",
		AllowThunkFieldAdditions: true,
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			calls++
			return original
		}),
	})
	obj.AddFieldConfig("before", &graphql.Field{Type: graphql.Int})
	if calls != 0 {
		t.Fatalf("AddFieldConfig evaluated the thunk eagerly (%d calls)", calls)
	}
	if fields := obj.Fields(); fields["before"] == nil || fields["value"] == nil {
		t.Errorf("fields after lazy initialization: %v", fields)
	}
	obj.AddFieldConfig("after", &graphql.Field{Type: graphql.Boolean})
	if fields := obj.Fields(); fields["after"] == nil || fields["before"] == nil {
		t.Errorf("fields after a second addition: %v", fields)
	}
	if calls != 1 || len(original) != 1 {
		t.Fatalf("thunk calls = %d; original fields = %v", calls, original)
	}
}

func TestInputObjectAddFieldConfigThunk(t *testing.T) {
	calls := 0
	original := graphql.InputObjectConfigFieldMap{"value": &graphql.InputObjectFieldConfig{Type: graphql.String}}
	obj := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:                     "DeferredInput",
		AllowThunkFieldAdditions: true,
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			calls++
			return original
		}),
	})
	obj.AddFieldConfig("before", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if calls != 0 || obj.Error() != nil {
		t.Errorf("before Fields: thunk calls = %d; error = %v", calls, obj.Error())
	}
	if fields := obj.Fields(); fields["before"] == nil || fields["value"] == nil {
		t.Errorf("fields after lazy initialization: %v", fields)
	}
	obj.AddFieldConfig("after", &graphql.InputObjectFieldConfig{Type: graphql.Boolean})
	if fields := obj.Fields(); fields["after"] == nil || fields["before"] == nil {
		t.Errorf("fields after a second addition: %v", fields)
	}
	if calls != 1 || len(original) != 1 {
		t.Fatalf("thunk calls = %d; original fields = %v", calls, original)
	}
}

func TestAddFieldConfigThunkWithoutOption(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:   "IgnoredAddition",
		Fields: graphql.FieldsThunk(func() graphql.Fields { return graphql.Fields{"value": {Type: graphql.String}} }),
	})
	obj.AddFieldConfig("added", &graphql.Field{Type: graphql.Int})
	if fields := obj.Fields(); fields["added"] != nil || fields["value"] == nil || obj.Error() != nil {
		t.Errorf("object fields = %v, error = %v", fields, obj.Error())
	}

	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "RejectedAddition",
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{"value": {Type: graphql.String}}
		}),
	})
	input.AddFieldConfig("added", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if err := input.Error(); err == nil || err.Error() != "Cannot add field to a thunk" {
		t.Errorf("input object error = %v", err)
	}
}

func TestAddFieldConfigThunkInSchema(t *testing.T) {
	calls := 0
	filter := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:                     "Filter",
		AllowThunkFieldAdditions: true,
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{"name": {Type: graphql.String}}
		}),
	})
	filter.AddFieldConfig("limit", &graphql.InputObjectFieldConfig{Type: graphql.Int, DefaultValue: 10})
	item := graphql.NewObject(graphql.ObjectConfig{
		Name:                     "Item",
		AllowThunkFieldAdditions: true,
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			calls++
			return graphql.Fields{
				"name": {Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
					return "from thunk", nil
				}},
			}
		}),
	})
	item.AddFieldConfig("name", &graphql.Field{Type: graphql.String, Resolve: func(graphql.ResolveParams) (interface{}, error) {
		return "added", nil
	}})
	query := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{"item": {
			Type: item,
			Args: graphql.FieldConfigArgument{"filter": {Type: filter}},
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Args["filter"], nil
			},
		}},
	})
	item.AddFieldConfig("limit", &graphql.Field{Type: graphql.Int})
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ item(filter: {name: "a"}) { name limit } }`})
	if len(result.Errors) > 0 {
		t.Fatal(result.Errors)
	}
	want := map[string]interface{}{"item": map[string]interface{}{"name": "added", "limit": 10}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data = %v, want %v", result.Data, want)
	}
	if calls != 1 {
		t.Errorf("thunk calls = %d, want 1", calls)
	}
}

func TestAddFieldConfigThunkConcurrently(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{
		Name:                     "ConcurrentAdditions",
		AllowThunkFieldAdditions: true,
		Fields:                   graphql.FieldsThunk(func() graphql.Fields { return graphql.Fields{"value": {Type: graphql.String}} }),
	})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			obj.AddFieldConfig(fmt.Sprintf("added%d", i), &graphql.Field{Type: graphql.Int})
		}()
		go func() {
			defer wg.Done()
			_ = obj.Fields()
		}()
	}
	wg.Wait()
	if fields := obj.Fields(); len(fields) != 9 {
		t.Errorf("fields = %v, want value and 8 added", fields)
	}
}

func TestInputObjectAddFieldConfigThunkAfterFailedDefinition(t *testing.T) {
	registry := graphql.InputObjectConfigFieldMap{}
	calls := 0
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:                     "Registered",
		AllowThunkFieldAdditions: true,
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			calls++
			return maps.Clone(registry)
		}),
	})
	if fields := input.Fields(); len(fields) != 0 || input.Error() == nil {
		t.Fatalf("fields of an empty thunk = %v, error = %v", fields, input.Error())
	}
	registry["value"] = &graphql.InputObjectFieldConfig{Type: graphql.String}
	if fields := input.Fields(); fields["value"] == nil || input.Error() != nil {
		t.Fatalf("fields after the registry is filled = %v, error = %v", fields, input.Error())
	}
	input.AddFieldConfig("added", &graphql.InputObjectFieldConfig{Type: graphql.Int})
	if fields := input.Fields(); fields["added"] == nil || fields["value"] == nil || calls != 2 {
		t.Errorf("fields after an addition = %v, thunk calls = %d, want 2", fields, calls)
	}
}

func TestInputObjectAddFieldConfigThunkInvalidField(t *testing.T) {
	input := graphql.NewInputObject(graphql.InputObjectConfig{
		Name:                     "InvalidAddition",
		AllowThunkFieldAdditions: true,
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{"value": {Type: graphql.String}}
		}),
	})
	input.AddFieldConfig("added", &graphql.InputObjectFieldConfig{})
	if err := input.Error(); err != nil {
		t.Fatalf("error before the fields are read = %v", err)
	}
	input.Fields()
	if err := input.Error(); err == nil || !strings.Contains(err.Error(), "InvalidAddition.added field type must be Input Type") {
		t.Errorf("error after the fields are read = %v", err)
	}
}

func TestObjectAddFieldConfigThunkReadsItsOwnFields(t *testing.T) {
	calls := 0
	var obj *graphql.Object
	obj = graphql.NewObject(graphql.ObjectConfig{
		Name:                     "SelfReading",
		AllowThunkFieldAdditions: true,
		Fields: graphql.FieldsThunk(func() graphql.Fields {
			calls++
			if calls == 1 {
				// The nested read defines the fields from a second run,
				// which the outer definition then replaces.
				obj.Fields()
				return graphql.Fields{"outer": {Type: graphql.String}}
			}
			return graphql.Fields{"inner": {Type: graphql.String}}
		}),
	})
	if fields := obj.Fields(); fields["outer"] == nil {
		t.Fatalf("fields after the first read = %v", fields)
	}
	obj.AddFieldConfig("added", &graphql.Field{Type: graphql.Int})
	fields := obj.Fields()
	if fields["outer"] == nil || fields["added"] == nil || fields["inner"] != nil {
		t.Errorf("fields after an addition = %v, want outer and added", fields)
	}
	if calls != 2 {
		t.Errorf("thunk calls = %d, want 2", calls)
	}
}

func TestInputObjectAddFieldConfigThunkFailsWhileAdding(t *testing.T) {
	calls := 0
	var input *graphql.InputObject
	input = graphql.NewInputObject(graphql.InputObjectConfig{
		Name:                     "AddingWhileEmpty",
		AllowThunkFieldAdditions: true,
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			calls++
			if calls == 1 {
				// An addition from another goroutine while the thunk runs,
				// made here so that the order is fixed.
				input.AddFieldConfig("added", &graphql.InputObjectFieldConfig{Type: graphql.Int})
				return graphql.InputObjectConfigFieldMap{}
			}
			return graphql.InputObjectConfigFieldMap{"late": {Type: graphql.String}}
		}),
	})
	input.Fields()
	if fields := input.Fields(); fields["late"] == nil || fields["added"] == nil || input.Error() != nil {
		t.Errorf("fields = %v, error = %v, want late and added", fields, input.Error())
	}
}

// TestObjectInterfacesErrorSurvivesFieldDefinition checks that an error of
// an object's interfaces stays after its fields are defined again, so that
// every NewSchema with the object rejects it.
func TestObjectInterfacesErrorSurvivesFieldDefinition(t *testing.T) {
	tests := []struct {
		name       string
		interfaces interface{}
	}{
		{name: "unknown type", interfaces: 42},
		{name: "nil interface", interfaces: []*graphql.Interface{nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := graphql.NewObject(graphql.ObjectConfig{
				Name:       "Query",
				Interfaces: tt.interfaces,
				Fields:     graphql.Fields{"a": {Type: graphql.String}},
			})
			_, first := graphql.NewSchema(graphql.SchemaConfig{Query: query})
			if first == nil {
				t.Fatal("NewSchema accepted the object")
			}
			query.AddFieldConfig("b", &graphql.Field{Type: graphql.String})
			query.Fields()
			if err := query.Error(); err == nil || err.Error() != first.Error() {
				t.Errorf("Error() after defining the fields again = %v, want %v", err, first)
			}
			if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: query}); err == nil || err.Error() != first.Error() {
				t.Errorf("second NewSchema error = %v, want %v", err, first)
			}
		})
	}
}

// TestObjectFieldsErrorSurvivesInterfaces checks that defining an object's
// interfaces without error keeps the error of its fields.
func TestObjectFieldsErrorSurvivesInterfaces(t *testing.T) {
	obj := graphql.NewObject(graphql.ObjectConfig{Name: "Empty", Fields: graphql.Fields{}})
	obj.Fields()
	want := obj.Error()
	if want == nil {
		t.Fatal("an object without fields has no error")
	}
	obj.Interfaces()
	if err := obj.Error(); err == nil || err.Error() != want.Error() {
		t.Errorf("Error() after defining the interfaces = %v, want %v", err, want)
	}
	if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: obj}); err == nil {
		t.Error("NewSchema accepted an object without fields")
	}
}

// TestInterfacesPublishedWithTheirError checks that when concurrent callers
// define the interfaces of an object or interface from a thunk that returns
// different lists, the interfaces and their error come from the same
// definition, the first one published.
func TestInterfacesPublishedWithTheirError(t *testing.T) {
	node := graphql.NewInterface(graphql.InterfaceConfig{
		Name:   "Node",
		Fields: graphql.Fields{"id": {Type: graphql.ID}},
	})
	kinds := []struct {
		name  string
		build func(graphql.InterfacesThunk) (interfaces func() []*graphql.Interface, err func() error)
	}{
		{name: "object", build: func(thunk graphql.InterfacesThunk) (func() []*graphql.Interface, func() error) {
			obj := graphql.NewObject(graphql.ObjectConfig{
				Name:       "Item",
				Fields:     graphql.Fields{"id": {Type: graphql.ID}},
				Interfaces: thunk,
			})
			return obj.Interfaces, obj.Error
		}},
		{name: "interface", build: func(thunk graphql.InterfacesThunk) (func() []*graphql.Interface, func() error) {
			iface := graphql.NewInterface(graphql.InterfaceConfig{
				Name:       "Entity",
				Fields:     graphql.Fields{"id": {Type: graphql.ID}},
				Interfaces: thunk,
			})
			return iface.Interfaces, iface.Error
		}},
	}
	orders := []struct {
		name       string
		slow, fast []*graphql.Interface
		wantLen    int
		wantErr    bool
	}{
		{name: "valid list first", slow: []*graphql.Interface{nil}, fast: []*graphql.Interface{node}, wantLen: 1},
		{name: "failing list first", slow: []*graphql.Interface{node}, fast: []*graphql.Interface{nil}, wantErr: true},
	}
	for _, kind := range kinds {
		for _, tt := range orders {
			t.Run(kind.name+"/"+tt.name, func(t *testing.T) {
				entered, released := make(chan struct{}), make(chan struct{})
				release := sync.OnceFunc(func() { close(released) })
				defer release()
				var mu sync.Mutex
				calls := 0
				interfaces, typeErr := kind.build(func() []*graphql.Interface {
					mu.Lock()
					calls++
					n := calls
					mu.Unlock()
					if n == 1 {
						close(entered)
						<-released
						return tt.slow
					}
					return tt.fast
				})
				read := func() <-chan []*graphql.Interface {
					result := make(chan []*graphql.Interface, 1)
					go func() { result <- interfaces() }()
					return result
				}
				wait := func(caller string, result <-chan []*graphql.Interface) []*graphql.Interface {
					t.Helper()
					select {
					case got := <-result:
						return got
					case <-time.After(10 * time.Second):
						t.Fatalf("the %s call of Interfaces() did not return", caller)
						return nil
					}
				}
				slow := read()
				select {
				case <-entered:
				case <-time.After(10 * time.Second):
					t.Fatal("Interfaces() did not call the thunk")
				}
				published := wait("fast", read())
				release()
				if got := wait("slow", slow); len(got) != len(published) {
					t.Errorf("slow Interfaces() = %v, want the first published, %v", got, published)
				}
				if got := interfaces(); len(got) != len(published) {
					t.Errorf("Interfaces() = %v after both definitions, want the first published, %v", got, published)
				}
				if len(published) != tt.wantLen {
					t.Errorf("first published Interfaces() = %v, want %d interfaces", published, tt.wantLen)
				}
				if err := typeErr(); (err != nil) != tt.wantErr {
					t.Errorf("Error() = %v, want error: %v", err, tt.wantErr)
				}
			})
		}
	}
}

// TestObjectOfErrorSurvivesInterfacesError checks that an object derived
// with ObjectOf keeps its own error when its interfaces fail too.
func TestObjectOfErrorSurvivesInterfacesError(t *testing.T) {
	obj := graphql.ObjectOf[ofEmpty](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{
		Interfaces: []*graphql.Interface{nil},
	})
	const want = "graphql: unit_test.ofEmpty has no field to derive"
	obj.Interfaces()
	if err := obj.Error(); err == nil || err.Error() != want {
		t.Errorf("Error() = %v, want %q", err, want)
	}
	if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: obj}); err == nil || err.Error() != want {
		t.Errorf("NewSchema error = %v, want %q", err, want)
	}
}

func TestFieldDefinition_HasResolver(t *testing.T) {
	type person struct {
		Name     string `json:"name"`
		Replaced string `json:"replaced"`
		Batched  string `json:"batched"`
	}
	resolve := func(graphql.ResolveParams) (interface{}, error) { return nil, nil }
	batch := func(calls []graphql.ResolveParams) []graphql.BatchResult {
		return make([]graphql.BatchResult, len(calls))
	}
	derived := graphql.ObjectOf[person](graphql.NewTypeRegistry(), graphql.ObjectOfConfig{Name: "Person"})
	bound := graphql.NewObject(graphql.ObjectConfig{Name: "Bound", Fields: graphql.BindFields(person{})})
	for _, object := range []*graphql.Object{derived, bound} {
		object.Fields()["replaced"].Resolve = resolve
		object.Fields()["batched"].BatchResolve = batch
	}
	query := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"resolve": {Type: graphql.String, Resolve: resolve},
		"batch":   {Type: graphql.String, BatchResolve: batch},
		"plain":   {Type: graphql.String},
		"typed": graphql.TypedField(graphql.TypedFieldConfig[interface{}, struct{}, string]{
			Type:    graphql.String,
			Resolve: func(graphql.TypedParams[interface{}, struct{}]) (string, error) { return "", nil },
		}),
		"derived": {Type: derived},
		"bound":   {Type: bound},
	}})
	// Middleware wraps every resolver, and changes no answer.
	if _, err := graphql.NewSchema(graphql.SchemaConfig{Query: query, FieldMiddleware: []graphql.FieldMiddleware{
		func(_ *graphql.Object, _ *graphql.FieldDefinition, next graphql.FieldResolveFn) (graphql.FieldResolveFn, error) {
			return func(p graphql.ResolveParams) (interface{}, error) { return next(p) }, nil
		},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		object *graphql.Object
		want   map[string]bool
	}{
		{query, map[string]bool{"resolve": true, "batch": true, "plain": false, "typed": true, "derived": false, "bound": false}},
		{derived, map[string]bool{"name": false, "replaced": true, "batched": true}},
		{bound, map[string]bool{"name": false, "replaced": true, "batched": true}},
	} {
		got := map[string]bool{}
		for name, field := range test.object.Fields() {
			got[name] = field.HasResolver()
		}
		if !maps.Equal(got, test.want) {
			t.Errorf("%s: %v, want %v", test.object.Name(), got, test.want)
		}
	}
	for _, object := range []*graphql.Object{
		graphql.SchemaType, graphql.TypeType, graphql.FieldType, graphql.InputValueType, graphql.EnumValueType, graphql.DirectiveType,
	} {
		for name, field := range object.Fields() {
			if field.HasResolver() {
				t.Errorf("%s.%s has a resolver", object.Name(), name)
			}
		}
	}
	for _, field := range []*graphql.FieldDefinition{nil, graphql.SchemaMetaFieldDef, graphql.TypeMetaFieldDef, graphql.TypeNameMetaFieldDef} {
		if field.HasResolver() {
			t.Errorf("%v has a resolver", field)
		}
	}
}

// GetNamed has no named type to return for a nil list or non-null.
func TestGetNamed_NilWrappers(t *testing.T) {
	for _, wrapper := range []graphql.Type{
		(*graphql.List)(nil),
		(*graphql.NonNull)(nil),
		&graphql.List{OfType: (*graphql.NonNull)(nil)},
	} {
		if named := graphql.GetNamed(wrapper); named != nil {
			t.Errorf("GetNamed(%T) = %T, want nil", wrapper, named)
		}
	}
}
