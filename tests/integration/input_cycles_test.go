package integration_test

import (
	"fmt"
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

// chainInput returns the first of n input objects, each with a non-null
// field next of the following one; the last one's next is the type last
// gives the first, or a String when last is nil.
func chainInput(n int, last func(first *graphql.InputObject) graphql.Input) *graphql.InputObject {
	inputs := make([]*graphql.InputObject, n)
	for i := range inputs {
		inputs[i] = graphql.NewInputObject(graphql.InputObjectConfig{
			Name: fmt.Sprintf("Link%05d", i),
			Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
				fields := graphql.InputObjectConfigFieldMap{"next": {Type: graphql.String}}
				switch {
				case i+1 < n:
					fields["next"] = &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(inputs[i+1])}
					// Every link also reaches the last one, which is walked once.
					fields["other"] = &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(inputs[n-1])}
				case last != nil:
					fields["next"] = &graphql.InputObjectFieldConfig{Type: last(inputs[0])}
				}
				return fields
			}),
		})
	}
	return inputs[0]
}

// A long chain is walked once, and a cycle that closes at its end is found.
func TestNewSchema_LongInputChains(t *testing.T) {
	if err := cycleSchema(chainInput(5000, nil)); err != nil {
		t.Errorf("valid chain: %v", err)
	}
	err := cycleSchema(chainInput(3, func(first *graphql.InputObject) graphql.Input { return graphql.NewNonNull(first) }))
	if want := `Cannot reference Input Object "Link00000" within itself through a series of non-null fields: "next.next.next".`; err == nil || err.Error() != want {
		t.Errorf("cycle: got %v, want %s", err, want)
	}
}
