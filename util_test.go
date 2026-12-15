package graphql_test

import (
	"encoding/json"
	"log"
	"reflect"
	"testing"
	"time"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/testutil"
)

type Person struct {
	Human
	Name    string   `json:"name"`
	Home    Address  `json:"home"`
	Hobbies []string `json:"hobbies"`
	Friends []Friend `json:"friends"`
}

type Human struct {
	Alive  bool      `json:"alive,omitempty"`
	Age    int       `json:"age"`
	Weight float64   `json:"weight"`
	DoB    time.Time `json:"dob"`
}

type Friend struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type Address struct {
	Street string `json:"street"`
	City   string `json:"city"`
	Test   string `json:",omitempty"`
}

var personSource = Person{
	Human: Human{
		Age:    24,
		Weight: 70.1,
		Alive:  true,
		DoB:    time.Date(2019, 01, 01, 01, 01, 01, 0, time.UTC),
	},
	Name: "John Doe",
	Home: Address{
		Street: "Jl. G1",
		City:   "Jakarta",
	},
	Friends: friendSource,
	Hobbies: []string{"eat", "sleep", "code"},
}

var friendSource = []Friend{
	{Name: "Arief", Address: "palembang"},
	{Name: "Al", Address: "semarang"},
}

func TestBindFields(t *testing.T) {
	// create person type based on Person struct
	personType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Person",
		// pass empty Person struct to bind all of it's fields
		Fields: graphql.BindFields(Person{}),
	})
	fields := graphql.Fields{
		"person": &graphql.Field{
			Type: personType,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return personSource, nil
			},
		},
	}
	rootQuery := graphql.ObjectConfig{Name: "RootQuery", Fields: fields}
	schemaConfig := graphql.SchemaConfig{Query: graphql.NewObject(rootQuery)}
	schema, err := graphql.NewSchema(schemaConfig)
	if err != nil {
		log.Fatalf("failed to create new schema, error: %v", err)
	}

	// Query
	query := `
		{
			person{
				name,
				dob,
				home{street,city},
				friends{name,address},
				age,
				weight,
				alive,
				hobbies
			}
		}
	`
	params := graphql.Params{Schema: schema, RequestString: query}
	r := graphql.Do(params)
	if len(r.Errors) > 0 {
		log.Fatalf("failed to execute graphql operation, errors: %+v", r.Errors)
	}

	rJSON, _ := json.Marshal(r)
	data := struct {
		Data struct {
			Person Person `json:"person"`
		} `json:"data"`
	}{}
	err = json.Unmarshal(rJSON, &data)
	if err != nil {
		log.Fatalf("failed to unmarshal. error: %v", err)
	}

	newPerson := data.Data.Person
	if !reflect.DeepEqual(newPerson, personSource) {
		t.Fatalf("Unexpected result, Diff: %v", testutil.Diff(personSource, newPerson))
	}
}

func TestBindArg(t *testing.T) {
	var friendObj = graphql.NewObject(graphql.ObjectConfig{
		Name:   "friend",
		Fields: graphql.BindFields(Friend{}),
	})

	fields := graphql.Fields{
		"friend": &graphql.Field{
			Type: friendObj,
			//it can be added more than one since it's a slice
			Args: graphql.BindArg(Friend{}, "name"),
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				if name, ok := p.Args["name"].(string); ok {
					for _, friend := range friendSource {
						if friend.Name == name {
							return friend, nil
						}
					}
				}
				return nil, nil
			},
		},
	}
	rootQuery := graphql.ObjectConfig{Name: "RootQuery", Fields: fields}
	schemaConfig := graphql.SchemaConfig{Query: graphql.NewObject(rootQuery)}
	schema, err := graphql.NewSchema(schemaConfig)
	if err != nil {
		log.Fatalf("failed to create new schema, error: %v", err)
	}

	// Query
	query := `
		{
			friend(name:"Arief"){
				address
			}
		}
	`
	params := graphql.Params{Schema: schema, RequestString: query}
	r := graphql.Do(params)
	if len(r.Errors) > 0 {
		log.Fatalf("failed to execute graphql operation, errors: %+v", r.Errors)
	}

	rJSON, _ := json.Marshal(r)

	data := struct {
		Data struct {
			Friend Friend `json:"friend"`
		} `json:"data"`
	}{}
	err = json.Unmarshal(rJSON, &data)
	if err != nil {
		log.Fatalf("failed to unmarshal. error: %v", err)
	}

	expectedAddress := "palembang"
	newFriend := data.Data.Friend
	if newFriend.Address != expectedAddress {
		t.Fatalf("Unexpected result, expected address to be %s but got %s", expectedAddress, newFriend.Address)
	}
}

type integerSlices struct {
	Int16s  []int16  `json:"int16s"`
	Uints   []uint   `json:"uints"`
	Uint8s  []uint8  `json:"uint8s"`
	Uint16s []uint16 `json:"uint16s"`
	Uint32s []uint32 `json:"uint32s"`
	Uint64s []uint64 `json:"uint64s"`
	Small   int16    `json:"small"`
	Count   uint     `json:"count"`
}

func TestBindFields_IntegerSlices(t *testing.T) {
	fields := graphql.BindFields(integerSlices{})
	for _, name := range []string{"int16s", "uints", "uint8s", "uint16s", "uint32s", "uint64s"} {
		f, ok := fields[name]
		if !ok {
			t.Fatalf("no field %s", name)
		}
		if got := f.Type.String(); got != "[Int]" {
			t.Errorf("%s: type %s, want [Int]", name, got)
		}
	}
	// Non-slice fields of these types keep their current mapping.
	for _, name := range []string{"small", "count"} {
		if got := fields[name].Type.String(); got != "String" {
			t.Errorf("%s: type %s, want String", name, got)
		}
	}

	source := integerSlices{
		Int16s: []int16{-1, 2}, Uints: []uint{3}, Uint8s: []uint8{4}, Uint16s: []uint16{5},
		Uint32s: []uint32{6}, Uint64s: []uint64{7},
	}
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{"value": &graphql.Field{
			Type:    graphql.NewObject(graphql.ObjectConfig{Name: "IntegerSlices", Fields: fields}),
			Resolve: func(graphql.ResolveParams) (interface{}, error) { return source, nil },
		}},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `{ value { int16s uints uint8s uint16s uint32s uint64s } }`})
	if len(result.Errors) != 0 {
		t.Fatalf("errors: %v", result.Errors)
	}
	want := map[string]interface{}{"value": map[string]interface{}{
		"int16s": []interface{}{-1, 2}, "uints": []interface{}{3}, "uint8s": []interface{}{4},
		"uint16s": []interface{}{5}, "uint32s": []interface{}{6}, "uint64s": []interface{}{7},
	}}
	if !reflect.DeepEqual(result.Data, want) {
		t.Errorf("data = %#v, want %#v", result.Data, want)
	}
}
