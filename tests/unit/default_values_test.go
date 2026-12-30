package unit_test

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
)

type defaultSortDir string

type defaultFilterStruct struct {
	Name  *string                           `json:"name"`
	Limit graphql.Optional[int]             `json:"limit"`
	Dir   *graphql.Optional[defaultSortDir] `json:"dir"`
	Tags  []string                          `json:"tags"`
	Extra map[string]interface{}            `json:"extra"`
	Next  interface{}                       `json:"next"`
}

type defaultRequiredStruct struct {
	ID *int `json:"id"`
}

type defaultTypes struct {
	dir, level, wide                    *graphql.Enum
	filter, required, oneOf, nilDefault *graphql.InputObject
	panics, custom                      *graphql.Scalar
}

func newDefaultTypes() defaultTypes {
	var types defaultTypes
	types.dir = graphql.NewEnum(graphql.EnumConfig{Name: "Dir", Values: graphql.EnumValueConfigMap{
		"ASC":  {Value: defaultSortDir("asc")},
		"DESC": {Value: defaultSortDir("desc")},
	}})
	types.level = graphql.NewEnum(graphql.EnumConfig{Name: "Level", Values: graphql.EnumValueConfigMap{
		"LOW":  {Value: 1},
		"HIGH": {Value: uint8(2)},
	}})
	wide := graphql.EnumValueConfigMap{}
	for i := range 25 {
		wide[fmt.Sprintf("V%02d", i)] = &graphql.EnumValueConfig{Value: i}
	}
	types.wide = graphql.NewEnum(graphql.EnumConfig{Name: "Wide", Values: wide})
	types.filter = graphql.NewInputObject(graphql.InputObjectConfig{Name: "Filter", Fields: graphql.InputObjectConfigFieldMap{
		"name":  {Type: graphql.String},
		"limit": {Type: graphql.Int},
		"dir":   {Type: types.dir},
		"tags":  {Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
	}})
	types.filter.AddFieldConfig("next", &graphql.InputObjectFieldConfig{Type: types.filter})
	types.required = graphql.NewInputObject(graphql.InputObjectConfig{Name: "Required", Fields: graphql.InputObjectConfigFieldMap{
		"id":   {Type: graphql.NewNonNull(graphql.Int)},
		"size": {Type: graphql.NewNonNull(graphql.Int), DefaultValue: 5},
	}})
	types.oneOf = graphql.NewInputObject(graphql.InputObjectConfig{Name: "By", IsOneOf: true, Fields: graphql.InputObjectConfigFieldMap{
		"id":   {Type: graphql.Int},
		"name": {Type: graphql.String},
		"data": {Type: graphql.JSON},
	}})
	types.nilDefault = graphql.NewInputObject(graphql.InputObjectConfig{Name: "NilDefault", Fields: graphql.InputObjectConfigFieldMap{
		"id": {Type: graphql.NewNonNull(graphql.Int), DefaultValue: (*int)(nil)},
	}})
	types.panics = graphql.NewScalar(graphql.ScalarConfig{
		Name:         "Panics",
		Serialize:    func(interface{}) interface{} { panic("boom") },
		ParseValue:   func(value interface{}) interface{} { return value },
		ParseLiteral: func(ast.Value) interface{} { return nil },
	})
	types.custom = graphql.NewScalar(graphql.ScalarConfig{
		Name: "Even",
		Serialize: func(value interface{}) interface{} {
			if n, ok := value.(int); ok && n%2 == 0 {
				return n
			}
			return nil
		},
	})
	return types
}

func defaultConfig(t graphql.Input, value interface{}) graphql.SchemaConfig {
	return graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": {Type: t, DefaultValue: value}}},
	}})}
}

func TestNewSchema_DefaultValuesOfTheirTypes(t *testing.T) {
	types := newDefaultTypes()
	name, one := "x", 1
	var nilName *string
	dir := defaultSortDir("asc")
	optionalDir := graphql.OptionalOf(dir)
	for name, test := range map[string]struct {
		typ   graphql.Input
		value interface{}
		want  string
	}{
		"int":                                  {graphql.Int, 3, "Int = 3"},
		"pointer":                              {graphql.NewNonNull(graphql.Int), &one, "Int! = 1"},
		"nil pointer":                          {graphql.String, nilName, "String"},
		"whole float":                          {graphql.Int, 3.0, "Int = 3"},
		"enum":                                 {types.dir, defaultSortDir("asc"), "Dir = ASC"},
		"list":                                 {graphql.NewList(graphql.Int), []interface{}{1, nil}, "[Int] = [1, null]"},
		"single item":                          {graphql.NewList(graphql.Int), 1, "[Int] = 1"},
		"array":                                {graphql.NewList(graphql.Int), [2]int{1, 2}, "[Int] = [1, 2]"},
		"empty list":                           {graphql.NewList(graphql.NewNonNull(graphql.Int)), []int{}, "[Int!] = []"},
		"map":                                  {types.filter, map[string]interface{}{"name": "x", "limit": nil}, "Filter = {limit: null, name: \"x\"}"},
		"named keys":                           {types.filter, map[defaultSortDir]interface{}{"name": "x"}, "Filter = {name: \"x\"}"},
		"nested":                               {types.filter, map[string]interface{}{"next": map[string]interface{}{"limit": 1}}, "Filter = {next: {limit: 1}}"},
		"struct":                               {types.filter, defaultFilterStruct{Name: &name, Dir: &optionalDir}, "Filter = {dir: ASC, name: \"x\"}"},
		"empty struct":                         {types.filter, defaultFilterStruct{}, "Filter = {}"},
		"optional null":                        {types.filter, defaultFilterStruct{Limit: graphql.OptionalNull[int]()}, "Filter = {limit: null}"},
		"field with default":                   {types.required, map[string]interface{}{"id": 1}, "Required = {id: 1}"},
		"one of":                               {types.oneOf, map[string]interface{}{"id": 1}, "By = {id: 1}"},
		"JSON":                                 {graphql.JSON, map[string]interface{}{"a": 1}, "JSON = {a: 1}"},
		"JSON without a literal":               {graphql.NewNonNull(graphql.JSON), map[string]interface{}{"content-type": "x"}, "JSON!"},
		"custom scalar":                        {types.custom, 2, "Even = 2"},
		"custom scalar that serializes to nil": {types.custom, 3, "Even = 3"},
		"custom scalar that panics":            {types.panics, 3, "Panics = 3"},
		"pointer to an enum value":             {types.dir, &dir, "Dir = ASC"},
		"same value repeated":                  {graphql.NewList(types.filter), repeatedDefault(), "[Filter] = [{limit: 1}, {limit: 1}]"},
	} {
		t.Run(name, func(t *testing.T) {
			schema, err := graphql.NewSchema(defaultConfig(test.typ, test.value))
			if err != nil {
				t.Fatal(err)
			}
			sdl := graphql.PrintSchema(schema)
			if want := "f(a: " + test.want + "): String"; !strings.Contains(sdl, want) {
				t.Fatalf("expected %q in:\n%s", want, sdl)
			}
			if _, err := graphql.BuildSchema(sdl, graphql.BuildSchemaOptions{}); err != nil {
				t.Fatalf("the printed schema does not build: %v", err)
			}
		})
	}
}

func repeatedDefault() interface{} {
	item := map[string]interface{}{"limit": 1}
	return []interface{}{item, item}
}

func TestNewSchema_ReportsInvalidDefaultValues(t *testing.T) {
	types := newDefaultTypes()
	cyclicMap := map[string]interface{}{}
	cyclicMap["next"] = cyclicMap
	cyclicStruct := &defaultFilterStruct{}
	cyclicStruct.Next = cyclicStruct
	cyclicList := make([]interface{}, 1)
	cyclicList[0] = cyclicList
	var cyclicPointer interface{}
	cyclicPointer = &cyclicPointer
	const dirs = "is not a value of the enum Dir, which has ASC, DESC."
	for name, test := range map[string]struct {
		typ   graphql.Input
		value interface{}
		want  []string
	}{
		"string for an int":            {graphql.Int, "abc", []string{`: "abc" is not a value of Int.`}},
		"int out of range":             {graphql.Int, int64(1) << 40, []string{`: int64(1099511627776) is not a value of Int.`}},
		"unsigned":                     {graphql.Int, uint64(1) << 40, []string{`: uint64(1099511627776) is not a value of Int.`}},
		"not a number":                 {graphql.Float, math.NaN(), []string{`: NaN is not a value of Float.`}},
		"map for a scalar":             {graphql.Int, map[string]interface{}{"a": 1}, []string{`: a map[string]interface {} is not a value of Int.`}},
		"long string":                  {graphql.Int, strings.Repeat("é", 200), []string{`: "` + strings.Repeat("é", 50) + `..." is not a value of Int.`}},
		"enum name":                    {types.dir, "ASC", []string{`: "ASC" ` + dirs + ` Did you mean unit_test.defaultSortDir("asc"), the value of ASC?`}},
		"enum untyped value":           {types.dir, "desc", []string{`: "desc" ` + dirs + ` Did you mean unit_test.defaultSortDir("desc"), the value of DESC?`}},
		"enum zero value":              {types.dir, defaultSortDir(""), []string{`: unit_test.defaultSortDir("") ` + dirs}},
		"enum boolean":                 {types.dir, true, []string{`: true ` + dirs}},
		"enum int type":                {types.level, int64(1), []string{`: int64(1) is not a value of the enum Level, which has HIGH, LOW. Did you mean 1, the value of LOW?`}},
		"enum int for uint":            {types.level, 2, []string{`: 2 is not a value of the enum Level, which has HIGH, LOW. Did you mean uint8(2), the value of HIGH?`}},
		"enum uint for int":            {types.level, uint(1), []string{`: uint(1) is not a value of the enum Level, which has HIGH, LOW. Did you mean 1, the value of LOW?`}},
		"enum other uint":              {types.level, uint16(2), []string{`: uint16(2) is not a value of the enum Level, which has HIGH, LOW. Did you mean uint8(2), the value of HIGH?`}},
		"enum whole float":             {types.level, 1.0, []string{`: float64(1) is not a value of the enum Level, which has HIGH, LOW.`}},
		"enum float":                   {types.level, 1.5, []string{`: 1.5 is not a value of the enum Level, which has HIGH, LOW.`}},
		"enum of many values":          {types.wide, "x", []string{`V18, V19 and 5 more.`}},
		"no JSON":                      {graphql.JSON, map[string]interface{}{"f": func() {}}, []string{`: a map[string]interface {} is not a value of JSON.`}},
		"JSON of a list for an object": {graphql.JSONObject, []interface{}{1}, []string{`: a []interface {} is not a value of JSONObject.`}},
		"JSON null":                    {graphql.NewNonNull(graphql.JSON), map[string]interface{}(nil), []string{`: null is not a value of the non-null type JSON!.`}},
		"empty list for a scalar":      {graphql.Int, []int{}, []string{`: a []int is not a value of Int.`}},
		"null item":                    {graphql.NewList(graphql.NewNonNull(graphql.Int)), []interface{}{1, nil}, []string{` at [1]: null is not a value of the non-null type Int!.`}},
		"list items":                   {graphql.NewList(graphql.Int), []interface{}{"x", 1, "y"}, []string{` at [0]: "x" is not`, ` at [2]: "y" is not`}},
		"single item":                  {graphql.NewList(graphql.Int), "x", []string{`: "x" is not a value of Int.`}},
		"string for object":            {types.filter, "x", []string{`: "x" is not an object, which the input object Filter needs.`}},
		"unknown fields": {types.filter, map[string]interface{}{"b": 1, "a": 1}, []string{
			`: Filter has no field "a".`, `: Filter has no field "b".`,
		}},
		"map fields": {types.filter, map[string]interface{}{"dir": "asc", "next": map[string]interface{}{"tags": []interface{}{"a", nil}}}, []string{
			` at .dir: "asc" `, ` at .next.tags[1]: null is not`,
		}},
		"struct field":                     {types.filter, defaultFilterStruct{Dir: new(graphql.Optional[defaultSortDir]), Next: 1}, []string{` at .next: 1 is not an object`}},
		"missing field":                    {types.required, map[string]interface{}{}, []string{`: the required field Required.id is not set.`}},
		"missing struct field":             {types.required, defaultRequiredStruct{}, []string{`: the required field Required.id is not set.`}},
		"null for non-null":                {types.required, map[string]interface{}{"id": 1, "size": nil}, []string{` at .size: null is not a value of the non-null type Int!.`}},
		"one of without fields":            {types.oneOf, map[string]interface{}{}, []string{`: 0 fields are set, and the OneOf input object By needs exactly one.`}},
		"one of two fields":                {types.oneOf, map[string]interface{}{"id": 1, "name": "x"}, []string{`: 2 fields are set`}},
		"one of null":                      {types.oneOf, map[string]interface{}{"id": nil}, []string{` at .id: null is not a value of a field of the OneOf input object By.`}},
		"one of a JSON null":               {types.oneOf, map[string]interface{}{"data": map[string]interface{}(nil)}, []string{` at .data: null is not a value of a field of the OneOf input object By.`}},
		"missing field with a nil default": {types.nilDefault, map[string]interface{}{}, []string{`: the required field NilDefault.id is not set.`}},
		"cyclic map":                       {types.filter, cyclicMap, []string{` at .next: the value contains itself.`}},
		"cyclic struct":                    {types.filter, cyclicStruct, []string{` at .next: the value contains itself.`}},
		"cyclic list":                      {graphql.NewList(graphql.NewList(graphql.Int)), cyclicList, []string{` at [0]: the value contains itself.`}},
		"cyclic map for a scalar":          {graphql.Int, cyclicMap, []string{`: the value contains itself.`}},
		"cycle in a struct":                {graphql.String, struct{ In [1]interface{} }{[1]interface{}{cyclicList}}, []string{`: the value contains itself.`}},
		"cyclic pointer":                   {graphql.Int, cyclicPointer, []string{` is not a value of Int.`}},
	} {
		t.Run(name, func(t *testing.T) {
			config := defaultConfig(test.typ, test.value)
			_, err := graphql.NewSchema(config)
			if err == nil {
				t.Fatal("expected an error")
			}
			lines := strings.Split(err.Error(), "\n")
			if len(lines) != len(test.want)+1 {
				t.Fatalf("expected %d errors, got:\n%v", len(test.want), err)
			}
			for i, want := range test.want {
				if !strings.HasPrefix(lines[i], "Query.f(a:) has invalid default value") || !strings.Contains(lines[i], want) {
					t.Errorf("expected %q, got %q", want, lines[i])
				}
			}
			if !strings.Contains(lines[len(test.want)], "SchemaConfig.AllowInvalidDefaultValues") {
				t.Errorf("the error does not name the option: %v", err)
			}
			config.AllowInvalidDefaultValues = true
			if _, err := graphql.NewSchema(config); err != nil {
				t.Errorf("AllowInvalidDefaultValues: %v", err)
			}
		})
	}
}

func TestNewSchema_ReportsEveryInvalidDefaultValueInOrder(t *testing.T) {
	bad := func() graphql.FieldConfigArgument {
		return graphql.FieldConfigArgument{"b": {Type: graphql.Int, DefaultValue: "x"}, "a": {Type: graphql.Int, DefaultValue: "x"}}
	}
	node := graphql.NewInterface(graphql.InterfaceConfig{Name: "Node", Fields: graphql.Fields{"id": {Type: graphql.ID, Args: bad()}}})
	input := graphql.NewInputObject(graphql.InputObjectConfig{Name: "In", Fields: graphql.InputObjectConfigFieldMap{
		"z": {Type: graphql.Int, DefaultValue: "x"},
		"y": {Type: graphql.Int, DefaultValue: "x"},
	}})
	_, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"node": {Type: node, Args: graphql.FieldConfigArgument{"in": {Type: input}}},
			"f":    {Type: graphql.String, Args: bad()},
		}}),
		Directives: append([]*graphql.Directive{graphql.NewDirective(graphql.DirectiveConfig{
			Name: "tag", Locations: []string{graphql.DirectiveLocationField}, Args: bad(),
		})}, graphql.SpecifiedDirectives...),
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	var got []string
	for _, line := range strings.Split(err.Error(), "\n") {
		if coordinate, _, ok := strings.Cut(line, " has invalid"); ok {
			got = append(got, coordinate)
		}
	}
	want := "In.y In.z Node.id(a:) Node.id(b:) Query.f(a:) Query.f(b:) @tag(a:) @tag(b:)"
	if strings.Join(got, " ") != want {
		t.Fatalf("expected %s, got %s", want, strings.Join(got, " "))
	}
}

func TestAppendType_ChecksDefaultValues(t *testing.T) {
	appended := graphql.NewObject(graphql.ObjectConfig{Name: "Late", Fields: graphql.Fields{
		"f": {Type: graphql.String, Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int, DefaultValue: "x"}}},
	}})
	config := defaultConfig(graphql.Int, 1)
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.AppendType(appended); err == nil || !strings.HasPrefix(err.Error(), "Late.f(a:) has invalid default value: ") {
		t.Fatalf("expected the invalid default value, got %v", err)
	}
	if schema.Type("Late") != nil {
		t.Fatal("the rejected type is in the schema")
	}

	config.AllowInvalidDefaultValues = true
	schema, err = graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.AppendType(appended); err != nil {
		t.Fatal(err)
	}
}

func TestAllowInvalidDefaultValues_ResolverReceivesTheDefault(t *testing.T) {
	var got interface{}
	config := graphql.SchemaConfig{
		AllowInvalidDefaultValues: true,
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
			"f": {
				Type: graphql.String,
				Args: graphql.FieldConfigArgument{"a": {Type: graphql.Int, DefaultValue: "abc"}},
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					got = p.Args["a"]
					return nil, nil
				},
			},
		}}),
	}
	schema, err := graphql.NewSchema(config)
	if err != nil {
		t.Fatal(err)
	}
	if result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ f }"}); result.HasErrors() {
		t.Fatal(result.Errors)
	}
	if got != "abc" {
		t.Fatalf("expected the default as it is, got %v", got)
	}
}

// Each map is shared by two fields of the one before, so that walking them
// again from each place would not end.
func TestNewSchema_SharedDefaultValuesAreCheckedOnce(t *testing.T) {
	node := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Node", Fields: graphql.InputObjectConfigFieldMap{
		"n": {Type: graphql.Int},
	}})
	node.AddFieldConfig("left", &graphql.InputObjectFieldConfig{Type: node})
	node.AddFieldConfig("right", &graphql.InputObjectFieldConfig{Type: graphql.NewList(node)})
	shared := func(n interface{}) interface{} {
		value := map[string]interface{}{"n": n}
		for range 100 {
			value = map[string]interface{}{"left": value, "right": []interface{}{value}}
		}
		return value
	}
	if _, err := graphql.NewSchema(defaultConfig(node, shared(1))); err != nil {
		t.Fatal(err)
	}
	_, err := graphql.NewSchema(defaultConfig(node, shared("bad")))
	if err == nil || strings.Count(err.Error(), "has invalid default value") != 1 {
		t.Fatalf("expected the shared value to be reported once, got %v", err)
	}
}

func TestBuildSchema_RejectsNullDefaultsOfNonNullTypes(t *testing.T) {
	for _, sdl := range []string{
		"input I { a: Int! = null } type Query { f(i: I): Int }",
		"type Query { f(i: Int! = null): Int }",
		"directive @d(i: Int! = null) on FIELD type Query { f: Int }",
	} {
		if _, err := graphql.BuildSchema(sdl, graphql.BuildSchemaOptions{}); err == nil || !strings.Contains(err.Error(), "expected Int!, found null") {
			t.Errorf("%s: got %v", sdl, err)
		}
	}
}

// Converting such a value would format each map again from each place.
func TestNewSchema_SharedDefaultValuesOfScalars(t *testing.T) {
	var value interface{} = 1
	for range 100 {
		value = map[string]interface{}{"a": value, "b": value}
	}
	inStruct := struct{ In interface{} }{value}
	for _, c := range []struct {
		scalar graphql.Input
		valid  bool
	}{
		{graphql.Int, false}, {graphql.Float, false}, {graphql.Int64, false}, {graphql.Uint64, false},
		{graphql.Boolean, true}, {graphql.ID, true}, {graphql.String, true},
	} {
		if _, err := graphql.NewSchema(defaultConfig(c.scalar, value)); (err == nil) != c.valid {
			t.Errorf("%v: got %v", c.scalar, err)
		}
		if _, err := graphql.NewSchema(defaultConfig(c.scalar, inStruct)); (err == nil) != c.valid {
			t.Errorf("%v in a struct: got %v", c.scalar, err)
		}
	}
	pointer := &defaultValuer{5}
	for _, valuer := range []interface{}{defaultValuer{5}, pointer, &pointer, sql.NullInt64{Int64: 5, Valid: true}} {
		if _, err := graphql.NewSchema(defaultConfig(graphql.Int64, valuer)); err != nil {
			t.Errorf("%T: %v", valuer, err)
		}
	}
	var list interface{} = 1
	var listType graphql.Type = graphql.Int
	for range 100 {
		list, listType = []interface{}{list, list}, graphql.NewList(listType)
	}
	node := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Lists", Fields: graphql.InputObjectConfigFieldMap{
		"list": {Type: listType, DefaultValue: list},
	}})
	if _, err := graphql.NewSchema(defaultConfig(node, nil)); err != nil {
		t.Error(err)
	}
}

type defaultValuer []int64

func (v defaultValuer) Value() (driver.Value, error) { return v[0], nil }

func TestNewSchema_ReportsDefaultValuesThatLeadToThemselves(t *testing.T) {
	type object = map[string]interface{}
	stops := object{"b": nil}
	type link struct {
		N *int `json:"n"`
	}
	type nullable struct {
		A *int `json:"a"`
	}
	type optional struct {
		A *graphql.Optional[int] `json:"a"`
	}
	for name, test := range map[string]struct {
		a, b interface{}
		want []string
	}{
		"both given":      {object{"a": nil}, object{"b": nil}, nil},
		"one stops":       {object{}, object{"b": nil}, nil},
		"no default":      {object{}, nil, nil},
		"nested stops":    {object{"a": object{"b": object{"a": nil}}}, object{}, nil},
		"shared value":    {object{"a": nil, "list": []interface{}{stops, stops}}, nil, nil},
		"struct with nil": {nullable{}, object{}, nil},
		"nil Optional":    {optional{}, object{}, []string{"A.b has invalid default value: it leads back to itself through B.a."}},
		"both omit":       {object{}, object{}, []string{"A.b has invalid default value: it leads back to itself through B.a."}},
		"struct omits":    {link{}, object{}, []string{"A.b has invalid default value: it leads back to itself through B.a."}},
		"list omits":      {object{"a": nil, "list": []interface{}{object{"b": nil}, object{}}}, nil, []string{"A.b has invalid default value: it leads back to itself."}},
		"single item":     {object{"a": nil, "list": object{}}, nil, []string{"A.b has invalid default value: it leads back to itself."}},
		"inner of value":  {object{"a": object{}}, nil, []string{"A.b has invalid default value: it leads back to itself."}},
	} {
		t.Run(name, func(t *testing.T) {
			a := graphql.NewInputObject(graphql.InputObjectConfig{Name: "A", Fields: graphql.InputObjectConfigFieldMap{"n": {Type: graphql.Int}}})
			b := graphql.NewInputObject(graphql.InputObjectConfig{Name: "B", Fields: graphql.InputObjectConfigFieldMap{"n": {Type: graphql.Int}}})
			a.AddFieldConfig("b", &graphql.InputObjectFieldConfig{Type: b, DefaultValue: test.a})
			b.AddFieldConfig("a", &graphql.InputObjectFieldConfig{Type: a, DefaultValue: test.b})
			b.AddFieldConfig("list", &graphql.InputObjectFieldConfig{Type: graphql.NewList(graphql.NewNonNull(a))})
			_, err := graphql.NewSchema(defaultConfig(a, nil))
			var got []string
			if err != nil {
				got = strings.Split(err.Error(), "\n")
				got = got[:len(got)-1]
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

// A value under a field that is being followed is followed again for another.
func TestNewSchema_DefaultCyclesThroughASharedValue(t *testing.T) {
	shared := map[string]interface{}{}
	node := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Node", Fields: graphql.InputObjectConfigFieldMap{"n": {Type: graphql.Int}}})
	node.AddFieldConfig("x", &graphql.InputObjectFieldConfig{Type: node, DefaultValue: shared})
	node.AddFieldConfig("y", &graphql.InputObjectFieldConfig{Type: node, DefaultValue: shared})
	_, err := graphql.NewSchema(defaultConfig(node, nil))
	if err == nil || !strings.Contains(err.Error(), "Node.x has invalid default value: it leads back to itself.") ||
		!strings.Contains(err.Error(), "Node.y has invalid default value: it leads back to itself.") {
		t.Fatalf("got %v", err)
	}
}

func TestNewSchema_ReportsCyclesNextToInvalidDefaultValues(t *testing.T) {
	node := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Node", Fields: graphql.InputObjectConfigFieldMap{"n": {Type: graphql.Int}}})
	node.AddFieldConfig("next", &graphql.InputObjectFieldConfig{Type: node, DefaultValue: map[string]interface{}{}})
	_, err := graphql.NewSchema(defaultConfig(node, "x"))
	if err == nil || !strings.Contains(err.Error(), "Query.f(a:) has invalid default value: \"x\" is not an object") ||
		!strings.Contains(err.Error(), "Node.next has invalid default value: it leads back to itself.") {
		t.Fatalf("got %v", err)
	}
}

// The two fields share a value whose maps share the ones below, so that
// following them again under each field would not end.
func TestNewSchema_DefaultCyclesInSharedValuesAreReportedOnce(t *testing.T) {
	value := map[string]interface{}{"a": nil}
	for range 100 {
		value = map[string]interface{}{"a": value, "b": value}
	}
	node := graphql.NewInputObject(graphql.InputObjectConfig{Name: "Node", Fields: graphql.InputObjectConfigFieldMap{"n": {Type: graphql.Int}}})
	node.AddFieldConfig("a", &graphql.InputObjectFieldConfig{Type: node, DefaultValue: value})
	node.AddFieldConfig("b", &graphql.InputObjectFieldConfig{Type: node, DefaultValue: value})
	_, err := graphql.NewSchema(defaultConfig(node, nil))
	if err == nil || strings.Count(err.Error(), "Node.b has invalid default value: it leads back to itself.") != 1 {
		t.Fatalf("got %v", err)
	}
}
