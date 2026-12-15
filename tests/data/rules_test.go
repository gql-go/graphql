package data_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/testutil"
)

// ruleFile is one file of testdata/rules: the cases of one validation rule.
type ruleFile struct {
	Rule  string     `json:"rule"`
	Cases []ruleCase `json:"cases"`
}

// ruleCase is one validation of Query against a schema with a single rule.
// An empty or absent Schema means testutil.TestSchema, and an empty Errors
// list means the query must pass. Comment explains the case and is not used.
type ruleCase struct {
	Name    string          `json:"name"`
	Comment string          `json:"comment"`
	Schema  json.RawMessage `json:"schema"`
	Query   []string        `json:"query"`
	Errors  []ruleError     `json:"errors"`
}

type ruleError struct {
	Message   string `json:"message"`
	Locations []struct {
		Line   int `json:"line"`
		Column int `json:"column"`
	} `json:"locations"`
}

var rules = map[string]graphql.ValidationRuleFn{
	"ArgumentsOfCorrectTypeRule":       graphql.ArgumentsOfCorrectTypeRule,
	"DefaultValuesOfCorrectTypeRule":   graphql.DefaultValuesOfCorrectTypeRule,
	"FieldsOnCorrectTypeRule":          graphql.FieldsOnCorrectTypeRule,
	"FragmentsOnCompositeTypesRule":    graphql.FragmentsOnCompositeTypesRule,
	"KnownArgumentNamesRule":           graphql.KnownArgumentNamesRule,
	"KnownDirectivesRule":              graphql.KnownDirectivesRule,
	"KnownFragmentNamesRule":           graphql.KnownFragmentNamesRule,
	"KnownTypeNamesRule":               graphql.KnownTypeNamesRule,
	"LoneAnonymousOperationRule":       graphql.LoneAnonymousOperationRule,
	"NoFragmentCyclesRule":             graphql.NoFragmentCyclesRule,
	"NoUndefinedVariablesRule":         graphql.NoUndefinedVariablesRule,
	"NoUnusedFragmentsRule":            graphql.NoUnusedFragmentsRule,
	"NoUnusedVariablesRule":            graphql.NoUnusedVariablesRule,
	"OverlappingFieldsCanBeMergedRule": graphql.OverlappingFieldsCanBeMergedRule,
	"PossibleFragmentSpreadsRule":      graphql.PossibleFragmentSpreadsRule,
	"ProvidedNonNullArgumentsRule":     graphql.ProvidedNonNullArgumentsRule,
	"ScalarLeafsRule":                  graphql.ScalarLeafsRule,
	"UniqueArgumentNamesRule":          graphql.UniqueArgumentNamesRule,
	"UniqueFragmentNamesRule":          graphql.UniqueFragmentNamesRule,
	"UniqueInputFieldNamesRule":        graphql.UniqueInputFieldNamesRule,
	"UniqueOperationNamesRule":         graphql.UniqueOperationNamesRule,
	"UniqueVariableNamesRule":          graphql.UniqueVariableNamesRule,
	"VariablesAreInputTypesRule":       graphql.VariablesAreInputTypesRule,
	"VariablesInAllowedPositionRule":   graphql.VariablesInAllowedPositionRule,
}

// schemas maps the non-empty schema names of the cases to their schemas.
var schemas = map[string]*graphql.Schema{
	"box": &schema,
}

func TestRules(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("testdata", "rules", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no files in testdata/rules")
	}
	seen := map[string]string{}
	covered := map[string]bool{}
	for _, path := range paths {
		file := readRuleFile(t, path)
		rule, ok := rules[file.Rule]
		if !ok {
			t.Fatalf("%s: unknown rule %q", path, file.Rule)
		}
		if len(file.Cases) == 0 {
			t.Fatalf("%s: no cases", path)
		}
		covered[file.Rule] = true
		for _, c := range file.Cases {
			if c.Name == "" {
				t.Fatalf("%s: case without a name", path)
			}
			if prev, dup := seen[c.Name]; dup {
				t.Fatalf("%s: case %q already defined in %s", path, c.Name, prev)
			}
			seen[c.Name] = path
			var schemaName string
			if string(c.Schema) == "null" {
				t.Fatalf("%s: case %q: null schema", path, c.Name)
			}
			if c.Schema != nil {
				if err := json.Unmarshal(c.Schema, &schemaName); err != nil {
					t.Fatalf("%s: case %q: schema: %v", path, c.Name, err)
				}
			}
			named, ok := schemas[schemaName]
			if schemaName != "" && !ok {
				t.Fatalf("%s: case %q: unknown schema %q", path, c.Name, schemaName)
			}
			if c.Query == nil || c.Errors == nil {
				t.Fatalf("%s: case %q needs a query and an errors list", path, c.Name)
			}
			t.Run(c.Name, func(t *testing.T) {
				query := strings.Join(c.Query, "\n")
				if named != nil {
					if len(c.Errors) == 0 {
						testutil.ExpectPassesRuleWithSchema(t, named, rule, query)
						return
					}
					testutil.ExpectFailsRuleWithSchema(t, named, rule, query, expectedErrors(c.Errors))
					return
				}
				if len(c.Errors) == 0 {
					testutil.ExpectPassesRule(t, rule, query)
					return
				}
				testutil.ExpectFailsRule(t, rule, query, expectedErrors(c.Errors))
			})
		}
	}
	for name := range rules {
		if !covered[name] {
			t.Errorf("rule %s has no file in testdata/rules", name)
		}
	}
}

func readRuleFile(t *testing.T, path string) ruleFile {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var file ruleFile
	if err := dec.Decode(&file); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		t.Fatalf("%s: data after the top-level object", path)
	}
	return file
}

func expectedErrors(errs []ruleError) []gqlerrors.FormattedError {
	expected := make([]gqlerrors.FormattedError, 0, len(errs))
	for _, e := range errs {
		locs := make([]int, 0, 2*len(e.Locations))
		for _, l := range e.Locations {
			locs = append(locs, l.Line, l.Column)
		}
		expected = append(expected, testutil.RuleError(e.Message, locs...))
	}
	return expected
}
