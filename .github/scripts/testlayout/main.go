// Command testlayout parses Go test files for .github/scripts/testlayout.sh,
// so that the layout check reads declarations as the go tool does.
//
// Usage:
//
//	testlayout names <file>...  prints "<file>\tpackage <name>" with the
//	                            package clause of each file, then
//	                            "<file>\t<name>" for each test, benchmark,
//	                            example and fuzz function
//	testlayout wholefile <file> exits 0 when pkg.go.dev shows the file as a
//	                            whole-file example, and 1 otherwise
package main

import (
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

func main() {
	if len(os.Args) < 3 {
		fail("usage: testlayout names <file>... | testlayout wholefile <file>")
	}
	switch os.Args[1] {
	case "names":
		for _, name := range os.Args[2:] {
			f := parse(name, 0)
			fmt.Printf("%s\tpackage %s\n", name, f.Name.Name)
			for _, decl := range f.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && isTest(fn.Name.Name) {
					fmt.Printf("%s\t%s\n", name, fn.Name.Name)
				}
			}
		}
	case "wholefile":
		f := parse(os.Args[2], parser.ParseComments)
		examples := doc.Examples(f)
		if len(examples) == 1 {
			if _, ok := examples[0].Code.(*ast.File); ok {
				return
			}
		}
		os.Exit(1)
	default:
		fail("unknown command " + os.Args[1])
	}
}

func parse(name string, mode parser.Mode) *ast.File {
	f, err := parser.ParseFile(token.NewFileSet(), name, nil, mode)
	if err != nil {
		fail(err.Error())
	}
	return f
}

// isTest reports whether name is a test, benchmark, example or fuzz function
// name as go test reads it: the prefix alone, or followed by a rune that is
// not a lowercase letter.
func isTest(name string) bool {
	for _, prefix := range []string{"Test", "Benchmark", "Example", "Fuzz"} {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		if rest == "" {
			return true
		}
		r, _ := utf8.DecodeRuneInString(rest)
		return !unicode.IsLower(r)
	}
	return false
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "testlayout:", msg)
	os.Exit(2)
}
