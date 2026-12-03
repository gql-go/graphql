package graphql_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
)

type enumFormat int

const (
	enumUnknown enumFormat = iota
	enumHardcover
	enumPaperback
)

func enumFormatType() *graphql.Enum {
	return graphql.TypedEnum(graphql.TypedEnumConfig[enumFormat]{
		Name:        "Format",
		Description: "How a book is published.",
		Metadata:    graphql.NewMetadata(map[string]interface{}{"k": "type"}),
		Values: map[string]graphql.TypedEnumValue[enumFormat]{
			"UNKNOWN":   {Value: enumUnknown},
			"HARDCOVER": {Value: enumHardcover, Description: "Bound in boards."},
			"PAPERBACK": {
				Value:             enumPaperback,
				DeprecationReason: "No longer printed.",
				Metadata:          graphql.NewMetadata(map[string]interface{}{"k": "value"}),
			},
		},
	})
}

func TestTypedEnum_Config(t *testing.T) {
	format := enumFormatType()
	if err := format.Error(); err != nil {
		t.Fatal(err)
	}
	if format.Name() != "Format" || format.Description() != "How a book is published." {
		t.Errorf("name %q, description %q", format.Name(), format.Description())
	}
	if value, _ := format.Metadata().Get("k"); value != "type" {
		t.Errorf("metadata: %v", value)
	}
	values := map[string]*graphql.EnumValueDefinition{}
	for _, value := range format.Values() {
		values[value.Name] = value
	}
	if len(values) != 3 {
		t.Fatalf("values: %v", values)
	}
	if values["HARDCOVER"].Value != enumHardcover || values["HARDCOVER"].Description != "Bound in boards." {
		t.Errorf("HARDCOVER: %+v", values["HARDCOVER"])
	}
	if values["PAPERBACK"].DeprecationReason != "No longer printed." {
		t.Errorf("PAPERBACK: %+v", values["PAPERBACK"])
	}
	if value, _ := values["PAPERBACK"].Metadata.Get("k"); value != "value" {
		t.Errorf("PAPERBACK metadata: %v", value)
	}
}

// The zero value of the type is a value like any other, not the name.
func TestTypedEnum_ZeroValue(t *testing.T) {
	format := enumFormatType()
	if got := format.Serialize(enumUnknown); got != "UNKNOWN" {
		t.Errorf("Serialize(0) = %v", got)
	}
	if got := format.ParseValue("UNKNOWN"); got != enumUnknown {
		t.Errorf("ParseValue(UNKNOWN) = %#v", got)
	}
	empty := graphql.TypedEnum(graphql.TypedEnumConfig[string]{
		Name:   "Empty",
		Values: map[string]graphql.TypedEnumValue[string]{"NONE": {}, "SOME": {Value: "some"}},
	})
	if got := empty.ParseValue("NONE"); got != "" {
		t.Errorf("ParseValue(NONE) = %#v, want an empty string", got)
	}
	if got := empty.Serialize(""); got != "NONE" {
		t.Errorf("Serialize of an empty string = %v", got)
	}

	// A nil interface stands for the name, as in NewEnum.
	named := graphql.TypedEnum(graphql.TypedEnumConfig[any]{
		Name:   "Named",
		Values: map[string]graphql.TypedEnumValue[any]{"ASC": {}},
	})
	if got := named.ParseValue("ASC"); got != "ASC" {
		t.Errorf("ParseValue(ASC) = %#v, want the name", got)
	}
}

func TestTypedEnum_Errors(t *testing.T) {
	none := graphql.TypedEnum(graphql.TypedEnumConfig[enumFormat]{Name: "Format"})
	if err := none.Error(); err == nil || !strings.Contains(err.Error(), "Format values must be an object with value names as keys") {
		t.Errorf("no values: %v", err)
	}
	badName := graphql.TypedEnum(graphql.TypedEnumConfig[enumFormat]{
		Name:   "Format",
		Values: map[string]graphql.TypedEnumValue[enumFormat]{"1bad": {Value: enumHardcover}},
	})
	if err := badName.Error(); err == nil || !strings.Contains(err.Error(), "Names must match") {
		t.Errorf("invalid value name: %v", err)
	}
	unnamed := graphql.TypedEnum(graphql.TypedEnumConfig[enumFormat]{
		Values: map[string]graphql.TypedEnumValue[enumFormat]{"A": {Value: enumHardcover}},
	})
	if err := unnamed.Error(); err == nil {
		t.Error("an enum without a name has no error")
	}
}

type enumBookArgs struct {
	Format enumFormat                   `graphql:"format"`
	Other  graphql.Optional[enumFormat] `graphql:"other"`
}

// A typed enum gives resolvers its Go type, in arguments and in results, and
// fits the arguments struct of a typed field.
func TestTypedEnum_InASchema(t *testing.T) {
	format := enumFormatType()
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"next": graphql.TypedField(graphql.TypedFieldConfig[any, enumBookArgs, enumFormat]{
					Type: format,
					Args: graphql.FieldConfigArgument{
						"format": &graphql.ArgumentConfig{Type: graphql.NewNonNull(format)},
						"other":  &graphql.ArgumentConfig{Type: format},
					},
					Resolve: func(p graphql.TypedParams[any, enumBookArgs]) (enumFormat, error) {
						if other, ok := p.Args.Other.Get(); ok {
							return other, nil
						}
						return p.Args.Format + 1, nil
					},
				}),
				"untyped": &graphql.Field{
					Type: format,
					Args: graphql.FieldConfigArgument{"format": &graphql.ArgumentConfig{Type: format}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return p.Args["format"].(enumFormat), nil
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{
		Schema: schema,
		RequestString: `query ($f: Format!) {
			a: next(format: HARDCOVER)
			b: next(format: $f)
			c: next(format: HARDCOVER, other: UNKNOWN)
			d: untyped(format: PAPERBACK)
		}`,
		VariableValues: map[string]interface{}{"f": "UNKNOWN"},
	})
	out, _ := json.Marshal(result)
	want := `{"data":{"a":"PAPERBACK","b":"HARDCOVER","c":"UNKNOWN","d":"PAPERBACK"}}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}

	// The check of a typed field sees the Go type of the values.
	_, err = graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"f": graphql.TypedField(graphql.TypedFieldConfig[any, struct {
					Format string `graphql:"format"`
				}, bool]{
					Type: graphql.Boolean,
					Args: graphql.FieldConfigArgument{"format": &graphql.ArgumentConfig{Type: format}},
				}),
			},
		}),
	})
	if err == nil || !strings.Contains(err.Error(), `has type string, which cannot hold argument "format" of type Format`) {
		t.Errorf("got %v", err)
	}
}
