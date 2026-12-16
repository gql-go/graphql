package integration_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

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

// inputSchema builds the input objects described by defs, each a type name
// with its fields as a map of field name to type, where a type is a name of
// defs, Int, a name followed by ! for non-null, or one in brackets for a
// list. Names starting with O are OneOf Input Objects. The query takes the
// first one as an argument. It returns NewSchema's error.
func inputSchema(defs [][2]interface{}) error {
	inputs := map[string]*graphql.InputObject{}
	var typeOf func(string) graphql.Input
	typeOf = func(ref string) graphql.Input {
		switch {
		case strings.HasSuffix(ref, "!"):
			return graphql.NewNonNull(typeOf(strings.TrimSuffix(ref, "!")))
		case strings.HasPrefix(ref, "["):
			return graphql.NewList(typeOf(ref[1 : len(ref)-1]))
		case ref == "Int":
			return graphql.Int
		}
		return inputs[ref]
	}
	var types []graphql.Type
	for _, def := range defs {
		name, fields := def[0].(string), def[1].(map[string]string)
		inputs[name] = graphql.NewInputObject(graphql.InputObjectConfig{
			Name:    name,
			IsOneOf: strings.HasPrefix(name, "O"),
			Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
				config := graphql.InputObjectConfigFieldMap{}
				for field, ref := range fields {
					config[field] = &graphql.InputObjectFieldConfig{Type: typeOf(ref)}
				}
				return config
			}),
		})
		types = append(types, inputs[name])
	}
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"arg": {Type: types[0].(graphql.Input)}}},
		}}),
		Types: types,
	})
	return err
}

// An input object whose every value would need another value of itself,
// through OneOf Input Objects, is rejected with graphql-js's message, and one
// with a way out, a scalar, a nullable field or a list, is accepted, as in
// the September 2026 edition of the specification.
func TestNewSchema_OneOfFiniteValues(t *testing.T) {
	type fields = map[string]string
	const prefix = "Input Object "
	const middle = " cannot be provided a finite value because it references itself through fields: "
	for _, tc := range []struct {
		name string
		defs [][2]interface{}
		want string
	}{
		{"OneOf/OneOf with a scalar escape", [][2]interface{}{{"OA", fields{"b": "OB", "escape": "Int"}}, {"OB", fields{"a": "OA"}}}, ""},
		{"OneOf/non-OneOf with a nullable escape", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"a": "OA"}}}, ""},
		{"OneOf/non-OneOf with a scalar escape", [][2]interface{}{{"OA", fields{"b": "B", "escape": "Int"}}, {"B", fields{"a": "OA!"}}}, ""},
		{"OneOf/non-OneOf with a list escape", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"a": "[OA!]!"}}}, ""},
		{"OneOf with a list of itself", [][2]interface{}{{"OA", fields{"self": "[OA]"}}}, ""},
		{"OneOf to a finite input", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"n": "Int!"}}}, ""},
		{"self-referencing OneOf", [][2]interface{}{{"OA", fields{"self": "OA"}}}, prefix + "OA" + middle + "OA.self."},
		{"OneOf/non-OneOf with no escape", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"a": "OA!"}}}, prefix + "B" + middle + "B.a, OA.b."},
		{"input requiring an unbreakable OneOf", [][2]interface{}{{"A", fields{"t": "OT!"}}, {"OT", fields{"self": "OT"}}}, prefix + "OT" + middle + "OT.self."},
		{"two OneOf branches with no escape", [][2]interface{}{{"OA", fields{"b": "B", "c": "C"}}, {"B", fields{"a": "OA!"}}, {"C", fields{"a": "OA!"}}}, prefix + "B" + middle + "B.a, OA.b."},
		{"larger mixed cycle", [][2]interface{}{{"OA", fields{"b": "B"}}, {"B", fields{"c": "OC!", "n": "Int!", "l": "[OA]!"}}, {"OC", fields{"a": "OA"}}}, prefix + "B" + middle + "B.c, OC.a, OA.b."},
		// A cycle of non-null fields alone keeps its own message.
		{"non-null cycle", [][2]interface{}{{"A", fields{"b": "B!"}}, {"B", fields{"a": "A!"}}}, `Cannot reference Input Object "A" within itself through a series of non-null fields: "b.a".`},
	} {
		err := inputSchema(tc.defs)
		if got := fmt.Sprint(err); (tc.want == "" && err != nil) || (tc.want != "" && got != tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
}

// The check is linear in the input objects: a chain of OneOf Input Objects
// whose every field leads to the previous one, which would take 2^n steps to
// follow path by path, is checked at once, accepted when the first one has
// a way out and rejected when it has none.
func TestNewSchema_OneOfFiniteValuesSharedChain(t *testing.T) {
	type fields = map[string]string
	const length = 60
	for _, escape := range []bool{true, false} {
		first := fields{"self": "O0"}
		if escape {
			first["escape"] = "Int"
		}
		defs := make([][2]interface{}, length+1)
		defs[length] = [2]interface{}{"O0", first}
		for i := 1; i <= length; i++ {
			previous := fmt.Sprintf("O%d", i-1)
			defs[length-i] = [2]interface{}{fmt.Sprintf("O%d", i), fields{"a": previous, "b": previous}}
		}
		err := inputSchema(defs)
		if escape && err != nil {
			t.Errorf("with an escape: %v", err)
		}
		if !escape && (err == nil || err.Error() != "Input Object O0 cannot be provided a finite value because it references itself through fields: O0.self.") {
			t.Errorf("without an escape: %v", err)
		}
	}
}

// AppendType checks the input objects it adds the same way.
func TestAppendType_OneOfFiniteValues(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"a": {Type: graphql.String},
	}})})
	if err != nil {
		t.Fatal(err)
	}
	var self *graphql.InputObject
	self = graphql.NewInputObject(graphql.InputObjectConfig{Name: "OSelf", IsOneOf: true, Fields: graphql.InputObjectConfigFieldMapThunk(func() graphql.InputObjectConfigFieldMap {
		return graphql.InputObjectConfigFieldMap{"self": {Type: self}}
	})})
	want := "Input Object OSelf cannot be provided a finite value because it references itself through fields: OSelf.self."
	if err := schema.AppendType(self); err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

// A OneOf Input Object whose fields are all nil has no fields, and is not
// reported as a cycle, as graphql-js does not report one without fields.
func TestNewSchema_OneOfWithoutFields(t *testing.T) {
	empty := graphql.NewInputObject(graphql.InputObjectConfig{Name: "OEmpty", IsOneOf: true, Fields: graphql.InputObjectConfigFieldMap{"a": nil}})
	done := make(chan error, 1)
	go func() {
		_, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {Type: graphql.Int, Args: graphql.FieldConfigArgument{"arg": {Type: empty}}},
		}})})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("NewSchema did not return")
	}
}
