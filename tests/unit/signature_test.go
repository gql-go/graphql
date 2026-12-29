package unit_test

import (
	"strings"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/printer"
)

const signatureSecret = "s3cret"

const signatureDocument = `# a comment with s3cret
"a description with s3cret"
query Q($id: ID! = "s3cret", $n: Int = 3, $on: Boolean = true, $list: [Int!] = [1, 2] @tag(v: "s3cret")) @live(ttl: 5) {
  b: user(id: $id, token: "s3cret", filter: {name: "s3cret", tags: ["s3cret"]}, order: DESC, limit: 10, ratio: 1.5, deleted: false, none: null, text: """s3cret""") {
    ...F
    name
    ... on Admin @include(if: $on) { level(min: 7) }
    ... { plain }
    id
  }
  a: version
}

fragment Unused on User { email(x: "s3cret") }

fragment F on User { friends(first: 2) @skip(if: false) { ...G ...F } }

fragment G on User { id }

query Other { version }

mutation { save }

subscription S { ticks }`

func parseSignatureDocument(t testing.TB, text string) *ast.Document {
	t.Helper()
	doc, err := parser.Parse(parser.ParseParams{Source: text})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestRedactLiterals(t *testing.T) {
	doc := parseSignatureDocument(t, signatureDocument)
	before := printer.Print(doc)
	want := `query Q($id: ID! = "", $n: Int = 0, $on: Boolean = true, $list: [Int!] = [] @tag(v: "")) @live(ttl: 0) {
  b: user(id: $id, token: "", filter: {}, order: DESC, limit: 0, ratio: 0, deleted: false, none: null, text: "") {
    ...F
    name
    ... on Admin @include(if: $on) {
      level(min: 0)
    }
    ... {
      plain
    }
    id
  }
  a: version
}

fragment Unused on User {
  email(x: "")
}

fragment F on User {
  friends(first: 0) @skip(if: false) {
    ...G
    ...F
  }
}

fragment G on User {
  id
}

query Other {
  version
}

mutation {
  save
}

subscription S {
  ticks
}`
	got := graphql.RedactLiterals(doc)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// It is a document, and redacting it again changes nothing.
	if again := graphql.RedactLiterals(parseSignatureDocument(t, got)); again != got {
		t.Errorf("redacted again:\n%s", again)
	}
	// The document given is as it was, values included.
	if _, err := graphql.OperationSignature(doc, "Q"); err != nil {
		t.Fatal(err)
	}
	if after := printer.Print(doc); after != before || !strings.Contains(after.(string), signatureSecret) {
		t.Errorf("the document changed:\n%s", after)
	}
	if graphql.RedactLiterals(nil) != "" {
		t.Error("a nil document has a text")
	}
}

func TestRedactLiterals_OtherDefinitions(t *testing.T) {
	doc := parseSignatureDocument(t, `{ a(x: 1) } type T { f(x: Int = 3): Int }`)
	got := graphql.RedactLiterals(doc)
	if got != "query {\n  a(x: 0)\n}" {
		t.Errorf("got:\n%s", got)
	}
}

// Nodes left nil in a document built by hand are skipped.
func TestRedactLiterals_NilNodes(t *testing.T) {
	doc := parseSignatureDocument(t, `query Q($a: Int) { f(x: 1) @d(y: 2) }`)
	operation := doc.Definitions[0].(*ast.OperationDefinition)
	operation.VariableDefinitions = append(operation.VariableDefinitions, nil)
	field := operation.SelectionSet.Selections[0].(*ast.Field)
	field.Arguments = append([]*ast.Argument{nil}, field.Arguments...)
	field.Directives = append(field.Directives, nil)
	operation.SelectionSet.Selections = append(operation.SelectionSet.Selections, nil, (*ast.Field)(nil))
	if got := graphql.RedactLiterals(doc); got != "query Q($a: Int) {\n  f(x: 0) @d(y: 0)\n}" {
		t.Errorf("got %q", got)
	}
	// Values and types that are nil pointers, and nodes without what the parser
	// always gives them: what is printed for them does not matter, only that
	// it is printed.
	operation.VariableDefinitions = append(operation.VariableDefinitions,
		&ast.VariableDefinition{Variable: &ast.Variable{Name: &ast.Name{Value: "b"}}, Type: (*ast.Named)(nil), DefaultValue: (*ast.EnumValue)(nil)},
		&ast.VariableDefinition{Type: &ast.List{Type: (*ast.NonNull)(nil)}, DefaultValue: (*ast.BooleanValue)(nil)},
		&ast.VariableDefinition{Variable: &ast.Variable{Name: &ast.Name{Value: "c"}}, Type: (*ast.List)(nil), DefaultValue: (*ast.Variable)(nil)})
	doc.Definitions = append(doc.Definitions, &ast.OperationDefinition{}, &ast.FragmentDefinition{})
	const built = "query Q($a: Int, $b:  = null, $: [] = false, $c:  = $) {\n  f(x: 0) @d(y: 0)\n}\n\nquery {}\n\nfragment  {}"
	if got := graphql.RedactLiterals(doc); got != built {
		t.Errorf("got %q", got)
	}
	if got, err := graphql.OperationSignature(doc, "Q"); err != nil || got != "query Q($:[]=false,$a:Int,$b:=null,$c:=$){f(x:0)@d(y:0)}" {
		t.Errorf("got %q, %v", got, err)
	}
	operation.VariableDefinitions = operation.VariableDefinitions[:1]
	doc.Definitions = doc.Definitions[:1]
	doc.Definitions = append(doc.Definitions, (*ast.FragmentDefinition)(nil), (*ast.OperationDefinition)(nil))
	if got := graphql.RedactLiterals(doc); got != "query Q($a: Int) {\n  f(x: 0) @d(y: 0)\n}" {
		t.Errorf("got %q", got)
	}
	if got, err := graphql.OperationSignature(doc, "Q"); err != nil || got != "query Q($a:Int){f(x:0)@d(y:0)}" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestOperationSignature(t *testing.T) {
	doc := parseSignatureDocument(t, signatureDocument)
	for name, want := range map[string]string{
		"Q": `query Q($id:ID!="",$list:[Int!]=[]@tag(v:""),$n:Int=0,$on:Boolean=true)@live(ttl:0){user(deleted:false,filter:{},id:$id,limit:0,none:null,order:DESC,ratio:0,text:"",token:""){id name ...F ...{plain} ...on Admin@include(if:$on){level(min:0)}} version}` +
			`fragment F on User{friends(first:0)@skip(if:false){...F ...G}}fragment G on User{id}`,
		"Other": `query Other{version}`,
		"S":     `subscription S{ticks}`,
	} {
		got, err := graphql.OperationSignature(doc, name)
		if err != nil || got != want {
			t.Errorf("%s:\n got %s, %v\nwant %s", name, got, err, want)
		}
		if strings.Contains(got, signatureSecret) {
			t.Errorf("%s: a value is in the signature", name)
		}
		// It is a document with the same signature.
		if again, err := graphql.OperationSignature(parseSignatureDocument(t, got), name); err != nil || again != got {
			t.Errorf("%s: signature of the signature: %s, %v", name, again, err)
		}
	}
}

func TestOperationSignature_Groups(t *testing.T) {
	const base = `query Q($a: Int, $b: Int) { user(id: 1, order: ASC, deep: true) { id name ...F } version } fragment F on User { email }`
	signature := func(text, name string) string {
		t.Helper()
		got, err := graphql.OperationSignature(parseSignatureDocument(t, text), name)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := signature(base, "Q")
	for what, text := range map[string]string{
		"values":             `query Q($a: Int, $b: Int) { user(id: 99, order: ASC, deep: true) { id name ...F } version } fragment F on User { email }`,
		"kinds of values":    `query Q($a: Int, $b: Int) { user(id: 2.5, order: ASC, deep: true) { id name ...F } version } fragment F on User { email }`,
		"aliases":            `query Q($a: Int, $b: Int) { u: user(id: 1, order: ASC, deep: true) { i: id name ...F } v: version } fragment F on User { email }`,
		"order":              `query Q($b: Int, $a: Int) { version user(deep: true, order: ASC, id: 1) { ...F name id } } fragment F on User { email }`,
		"layout":             "query Q($a:Int,$b:Int){user(id:1,order:ASC,deep:true){id,name,...F},version}\n\n#c\nfragment F on User{email}",
		"unused definitions": base + ` fragment Unused on User { id } query Other { version }`,
	} {
		if got := signature(text, "Q"); got != want {
			t.Errorf("%s:\n got %s\nwant %s", what, got, want)
		}
	}
	// Selections with one name are ordered by what they are.
	const same = `query Q { a: user(order: ASC) { id } b: user(order: DESC) { name } ... on User { x } ... on User { a } ... @include(if: $b) { y } ...F @skip(if: $b) ...F @skip(if: $a) }`
	wantSame := signature(same, "Q")
	if !strings.HasPrefix(wantSame, "query Q{user(order:ASC){id} user(order:DESC){name} ...F@skip(if:$a) ...F@skip(if:$b) ...@include") {
		t.Errorf("got %s", wantSame)
	}
	for what, text := range map[string]string{
		"order of one field": `query Q { b: user(order: DESC) { name } a: user(order: ASC) { id } ... on User { x } ... on User { a } ... @include(if: $b) { y } ...F @skip(if: $b) ...F @skip(if: $a) }`,
		"order of fragments": `query Q { a: user(order: ASC) { id } b: user(order: DESC) { name } ...F @skip(if: $a) ... @include(if: $b) { y } ... on User { a } ...F @skip(if: $b) ... on User { x } }`,
	} {
		if got := signature(text, "Q"); got != wantSame {
			t.Errorf("%s:\n got %s\nwant %s", what, got, wantSame)
		}
	}
	for what, text := range map[string]string{
		"an enum value":    strings.Replace(base, "ASC", "DESC", 1),
		"a boolean":        strings.Replace(base, "deep: true", "deep: false", 1),
		"null for a value": strings.Replace(base, "id: 1", "id: null", 1),
		"a variable":       strings.Replace(base, "id: 1", "id: $a", 1),
		"a field":          strings.Replace(base, "id name", "id", 1),
		"a fragment":       strings.Replace(base, "{ email }", "{ phone }", 1),
		"the name":         strings.Replace(base, "query Q", "query P", 1),
	} {
		name := "Q"
		if what == "the name" {
			name = "P"
		}
		if got := signature(text, name); got == want {
			t.Errorf("%s does not change the signature", what)
		}
	}
	// A name given twice, which is not valid, keeps the order it has.
	if got := signature(`query Q($v: Int, $v: ID) { f(x: B, x: A) }`, "Q"); got != "query Q($v:Int,$v:ID){f(x:B,x:A)}" {
		t.Errorf("repeated names: %s", got)
	}
	if short, long := signature(`{ a }`, ""), signature(`query { a }`, ""); short != long || short != "query{a}" {
		t.Errorf("short form %q, long form %q", short, long)
	}
}

func TestOperationSignature_Errors(t *testing.T) {
	doc := parseSignatureDocument(t, `query A { a } query B { b }`)
	for name, want := range map[string]string{
		"":  "Must provide operation name if query contains multiple operations.",
		"C": `Unknown operation named "C".`,
	} {
		if got, err := graphql.OperationSignature(doc, name); got != "" || err == nil || err.Error() != want {
			t.Errorf("%q: %q, %v, want the error %q", name, got, err, want)
		}
	}
	if _, err := graphql.OperationSignature(parseSignatureDocument(t, `fragment F on T { a }`), ""); err == nil || err.Error() != "Must provide an operation." {
		t.Errorf("no operation: %v", err)
	}
	if _, err := graphql.OperationSignature(nil, ""); err == nil {
		t.Error("no error for a nil document")
	}
	// A spread of a fragment that is not defined is printed, and nothing more.
	got, err := graphql.OperationSignature(parseSignatureDocument(t, `{ ...Missing }`), "")
	if err != nil || got != "query{...Missing}" {
		t.Errorf("%q, %v", got, err)
	}
}

func BenchmarkOperationSignature(b *testing.B) {
	doc := parseSignatureDocument(b, signatureDocument)
	b.Run("RedactLiterals", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			graphql.RedactLiterals(doc)
		}
	})
	b.Run("OperationSignature", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := graphql.OperationSignature(doc, "Q"); err != nil {
				b.Fatal(err)
			}
		}
	})
}
