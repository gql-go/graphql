package unit_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/location"
)

type codedError struct {
	code string
	msg  string
}

func (e *codedError) Error() string {
	return e.msg
}

func TestResultErrorsJoinedEmpty(t *testing.T) {
	var nilResult *graphql.Result
	if err := nilResult.ErrorsJoined(); err != nil {
		t.Fatalf("expected nil for nil Result, got: %v", err)
	}

	cases := []struct {
		name   string
		result graphql.Result
	}{
		{
			name:   "zero value",
			result: graphql.Result{},
		},
		{
			name:   "empty slice",
			result: graphql.Result{Errors: []gqlerrors.FormattedError{}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.result.ErrorsJoined(); err != nil {
				t.Fatalf("expected nil, got: %v", err)
			}
		})
	}
}

func TestResultErrorsJoinedFormattedErrors(t *testing.T) {
	errFirst := errors.New("first error")
	errSecond := &codedError{code: "E_SECOND", msg: "second error"}
	errOther := errors.New("unrelated")

	r := graphql.Result{
		Errors: gqlerrors.FormatErrors(errFirst, errSecond),
	}

	err := r.ErrorsJoined()
	if err == nil {
		t.Fatal("expected non-nil error")
	}

	const wantMsg = "first error\nsecond error"
	if err.Error() != wantMsg {
		t.Fatalf("unexpected error message: got %q, want %q", err.Error(), wantMsg)
	}

	if !errors.Is(err, errFirst) {
		t.Fatalf("expected errors.Is to match %v", errFirst)
	}
	if !errors.Is(err, errSecond) {
		t.Fatalf("expected errors.Is to match %v", errSecond)
	}
	if errors.Is(err, errOther) {
		t.Fatalf("did not expect errors.Is to match %v", errOther)
	}

	var gotCoded *codedError
	if !errors.As(err, &gotCoded) {
		t.Fatal("expected errors.As to match *codedError")
	}
	if gotCoded.code != "E_SECOND" {
		t.Fatalf("unexpected codedError code: got %q, want %q", gotCoded.code, "E_SECOND")
	}

	var gotFormatted gqlerrors.FormattedError
	if !errors.As(err, &gotFormatted) {
		t.Fatal("expected errors.As to match gqlerrors.FormattedError")
	}
	if gotFormatted.Message != "first error" {
		t.Fatalf("unexpected FormattedError message: got %q, want %q", gotFormatted.Message, "first error")
	}
}

func TestResultErrorsJoinedLiteralMessages(t *testing.T) {
	r := graphql.Result{
		Errors: []gqlerrors.FormattedError{
			{Message: "alpha"},
			{Message: "beta"},
		},
	}

	err := r.ErrorsJoined()
	if err == nil {
		t.Fatal("expected non-nil error")
	}
	if err.Error() != "alpha\nbeta" {
		t.Fatalf("unexpected error message: got %q, want %q", err.Error(), "alpha\nbeta")
	}

	var gotFormatted gqlerrors.FormattedError
	if !errors.As(err, &gotFormatted) {
		t.Fatal("expected errors.As to match gqlerrors.FormattedError")
	}
	if gotFormatted.Message != "alpha" {
		t.Fatalf("unexpected FormattedError message: got %q, want %q", gotFormatted.Message, "alpha")
	}
}

func TestResultErrorsJoinedFromDo(t *testing.T) {
	errFirst := errors.New("resolver failed")
	errSecond := &codedError{code: "E_RESOLVE", msg: "custom resolver failure"}

	schema, err := graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"first": &graphql.Field{
					Type: graphql.String,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return nil, errFirst
					},
				},
				"second": &graphql.Field{
					Type: graphql.String,
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						return nil, errSecond
					},
				},
			},
		}),
	})
	if err != nil {
		t.Fatalf("unexpected schema error: %v", err)
	}

	result := graphql.Do(graphql.Params{
		Schema:        schema,
		RequestString: `{ first second }`,
	})

	joined := result.ErrorsJoined()
	if joined == nil {
		t.Fatal("expected non-nil joined error")
	}

	const wantMsg = "resolver failed\ncustom resolver failure"
	if joined.Error() != wantMsg {
		t.Fatalf("unexpected joined message: got %q, want %q", joined.Error(), wantMsg)
	}

	if !errors.Is(joined, errFirst) {
		t.Fatalf("expected errors.Is to match %v", errFirst)
	}
	if !errors.Is(joined, errSecond) {
		t.Fatalf("expected errors.Is to match %v", errSecond)
	}

	var gotCoded *codedError
	if !errors.As(joined, &gotCoded) || gotCoded.code != "E_RESOLVE" {
		t.Fatalf("expected errors.As to match *codedError with code E_RESOLVE, got: %+v", gotCoded)
	}

	var gotGQLErr *gqlerrors.Error
	if !errors.As(joined, &gotGQLErr) {
		t.Fatal("expected errors.As to match *gqlerrors.Error")
	}

	var gotFormatted gqlerrors.FormattedError
	if !errors.As(joined, &gotFormatted) {
		t.Fatal("expected errors.As to match gqlerrors.FormattedError")
	}
}

func TestResultErrorsJoinedNestedErrors(t *testing.T) {
	leaf := &codedError{code: "E_LEAF", msg: "leaf"}
	cases := []struct {
		name string
		err  error
	}{
		{"pointer", &gqlerrors.Error{Message: "outer", OriginalError: &gqlerrors.Error{Message: "inner", OriginalError: leaf}}},
		{"value", &gqlerrors.Error{Message: "outer", OriginalError: gqlerrors.Error{Message: "inner", OriginalError: leaf}}},
		{"formatted", &gqlerrors.Error{Message: "outer", OriginalError: gqlerrors.FormatError(&gqlerrors.Error{Message: "inner", OriginalError: leaf})}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := graphql.Result{Errors: gqlerrors.FormatErrors(tc.err)}
			err := r.ErrorsJoined()
			if !errors.Is(err, leaf) {
				t.Fatalf("expected errors.Is to reach the nested error, got: %v", err)
			}
			var gotCoded *codedError
			if !errors.As(err, &gotCoded) || gotCoded.code != "E_LEAF" {
				t.Fatalf("expected errors.As to reach the nested *codedError, got: %+v", gotCoded)
			}
			var gotGQLErr *gqlerrors.Error
			if !errors.As(err, &gotGQLErr) || gotGQLErr.Message != "outer" {
				t.Fatalf("expected errors.As to match the outer *gqlerrors.Error, got: %+v", gotGQLErr)
			}
		})
	}
}

func TestResultErrorsJoinedNilOriginalError(t *testing.T) {
	var nilErr *gqlerrors.Error
	r := graphql.Result{Errors: gqlerrors.FormatErrors(&gqlerrors.Error{Message: "outer", OriginalError: nilErr})}
	err := r.ErrorsJoined()
	if err == nil || err.Error() != "outer" {
		t.Fatalf("unexpected joined error: %v", err)
	}
	if errors.Is(err, errors.New("outer")) {
		t.Fatal("did not expect errors.Is to match an unrelated error")
	}
}

func TestResultJSON(t *testing.T) {
	located := gqlerrors.FormattedError{
		Message:    "located",
		Locations:  []location.SourceLocation{{Line: 1, Column: 3}},
		Path:       []interface{}{"a", 0},
		Extensions: map[string]interface{}{"code": "X"},
	}
	tests := []struct {
		name   string
		result *graphql.Result
		want   string
	}{
		{
			name:   "nil result",
			result: nil,
			want:   `null`,
		},
		{
			name:   "no errors",
			result: &graphql.Result{Data: map[string]interface{}{"a": 1}},
			want:   `{"data":{"a":1}}`,
		},
		{
			name: "located error and extensions",
			result: &graphql.Result{
				Data:       nil,
				Errors:     []gqlerrors.FormattedError{located},
				Extensions: map[string]interface{}{"cost": 2},
			},
			want: `{"data":null,"errors":[{"message":"located","locations":[{"line":1,"column":3}],"path":["a",0],"extensions":{"code":"X"}}],"extensions":{"cost":2}}`,
		},
		{
			name: "empty and nil locations",
			result: &graphql.Result{Errors: []gqlerrors.FormattedError{
				gqlerrors.FormatError(errors.New("empty")),
				{Message: "nil", Path: []interface{}{"b"}},
			}},
			want: `{"data":null,"errors":[{"message":"empty"},{"message":"nil","path":["b"]}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(graphql.ResultJSON(tt.result))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestResultJSONMatchesResultWithLocations(t *testing.T) {
	result := &graphql.Result{
		Data: map[string]interface{}{"a": []interface{}{"<b>", 1.5, nil}},
		Errors: []gqlerrors.FormattedError{{
			Message:   "x",
			Locations: []location.SourceLocation{{Line: 2, Column: 1}},
		}},
	}
	want, err := json.MarshalIndent(result, "", "\t")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(graphql.ResultJSON(result), "", "\t")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestResultJSONLeavesResultUnchanged(t *testing.T) {
	build := func() *graphql.Result {
		return &graphql.Result{
			Data: map[string]interface{}{"a": []interface{}{1}},
			Errors: []gqlerrors.FormattedError{
				gqlerrors.FormatError(errors.New("empty")),
				{Message: "nil"},
				{
					Message:    "located",
					Locations:  []location.SourceLocation{{Line: 1, Column: 2}},
					Path:       []interface{}{"a", 0},
					Extensions: map[string]interface{}{"code": "X"},
				},
			},
			Extensions: map[string]interface{}{"cost": 1},
		}
	}
	result := build()
	if _, err := json.Marshal(graphql.ResultJSON(result)); err != nil {
		t.Fatal(err)
	}
	if want := build(); !reflect.DeepEqual(result, want) {
		t.Errorf("result after ResultJSON = %#v, want %#v", result, want)
	}
}

func TestResultJSONFromDo(t *testing.T) {
	schema, err := graphql.NewSchema(graphql.SchemaConfig{Query: graphql.NewObject(graphql.ObjectConfig{
		Name:   "Query",
		Fields: graphql.Fields{"a": {Type: graphql.String}},
	})})
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: `query Q { a }`, OperationName: "Missing"})
	got, err := json.Marshal(graphql.ResultJSON(result))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"data":null,"errors":[{"message":"Unknown operation named \"Missing\"."}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestResultJSONCoversEveryField fails when Result or FormattedError gains
// a field, so that ResultJSON is updated to encode it.
func TestResultJSONCoversEveryField(t *testing.T) {
	fields := func(v interface{}) []string {
		var out []string
		typ := reflect.TypeOf(v)
		for i := range typ.NumField() {
			if f := typ.Field(i); f.IsExported() {
				out = append(out, f.Name+" "+f.Tag.Get("json"))
			}
		}
		return out
	}
	if got, want := fields(graphql.Result{}), []string{"Data data", "Errors errors,omitempty", "Extensions extensions,omitempty"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Result fields = %q, want %q", got, want)
	}
	if got, want := fields(gqlerrors.FormattedError{}), []string{"Message message", "Locations locations", "Path path,omitempty", "Extensions extensions,omitempty"}; !reflect.DeepEqual(got, want) {
		t.Errorf("FormattedError fields = %q, want %q", got, want)
	}
}
