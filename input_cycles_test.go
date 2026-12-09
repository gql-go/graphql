package graphql_test

import (
	"testing"

	"github.com/gql-go/graphql"
)

// cycleSchema builds a schema whose query takes an argument of type arg.
func cycleSchema(arg graphql.Input) error {
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"x": {Type: graphql.String, Args: graphql.FieldConfigArgument{"in": {Type: arg}}},
		}}),
	})
	return err
}

// selfInput returns an input object with a field next of the type that wrap
// gives the input object itself.
func selfInput(wrap func(*graphql.InputObject) graphql.Input) *graphql.InputObject {
	var node *graphql.InputObject
	node = graphql.NewInputObject(graphql.InputObjectConfig{
		Name: "NodeInput",
		Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
			return graphql.InputObjectConfigFieldMap{
				"label": {Type: graphql.String},
				"next":  {Type: wrap(node)},
			}
		}),
	})
	return node
}

func TestNewSchema_InputCycles(t *testing.T) {
	err := cycleSchema(selfInput(func(node *graphql.InputObject) graphql.Input { return graphql.NewNonNull(node) }))
	if want := `Cannot reference Input Object "NodeInput" within itself through a series of non-null fields: "next".`; err == nil || err.Error() != want {
		t.Errorf("self: got %v, want %s", err, want)
	}

	// Through several types; the cycle is reported for the first type by name
	// that is on it.
	var a, b, c *graphql.InputObject
	a = graphql.NewInputObject(graphql.InputObjectConfig{Name: "A", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{"b": {Type: graphql.NewNonNull(b)}}
	})})
	b = graphql.NewInputObject(graphql.InputObjectConfig{Name: "B", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{"c": {Type: graphql.NewNonNull(c)}}
	})})
	c = graphql.NewInputObject(graphql.InputObjectConfig{Name: "C", Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{"b": {Type: graphql.NewNonNull(b)}, "name": {Type: graphql.String}}
	})})
	if want := `Cannot reference Input Object "B" within itself through a series of non-null fields: "c.b".`; func() bool {
		err := cycleSchema(a)
		return err == nil || err.Error() != want
	}() {
		t.Errorf("several types: got %v, want %s", cycleSchema(a), want)
	}

	// A nullable field or a list ends the chain, so these are valid.
	for name, wrap := range map[string]func(*graphql.InputObject) graphql.Input{
		"nullable": func(node *graphql.InputObject) graphql.Input { return node },
		"list": func(node *graphql.InputObject) graphql.Input {
			return graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(node)))
		},
		"nullable items": func(node *graphql.InputObject) graphql.Input { return graphql.NewList(node) },
	} {
		if err := cycleSchema(selfInput(wrap)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// AppendType rejects such an input object and leaves the schema as it was.
func TestAppendType_InputCycles(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"x": {Type: graphql.String}}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cyclic := selfInput(func(node *graphql.InputObject) graphql.Input { return graphql.NewNonNull(node) })
	if err := schema.AppendType(cyclic); err == nil {
		t.Error("a cyclic input object must be refused")
	}
	if schema.Type("NodeInput") != nil {
		t.Error("the refused type must not stay in the schema")
	}
	if err := schema.AppendType(selfInput(func(node *graphql.InputObject) graphql.Input { return node })); err != nil || schema.Type("NodeInput") == nil {
		t.Errorf("a valid input object: %v", err)
	}
}
