package visitor_test

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/kinds"
	"github.com/gql-go/graphql/language/visitor"
)

// tracingVisitors returns four visitors that between them use every way of
// declaring a visit function, skip a field, stop at another and edit a third,
// and record each call in trace.
func tracingVisitors(trace *[]string, fixed bool) []*visitor.VisitorOptions {
	record := func(visitorName, direction string, p visitor.VisitFuncParams) {
		kind := "(not a node)"
		if node, ok := p.Node.(ast.Node); ok {
			kind = node.GetKind()
			if name, ok := node.(*ast.Name); ok {
				kind += " " + name.Value
			}
		}
		*trace = append(*trace, fmt.Sprintf("%s %s %s", visitorName, direction, kind))
	}
	fieldNamed := func(p visitor.VisitFuncParams, name string) bool {
		field, ok := p.Node.(*ast.Field)
		return ok && field.Name != nil && field.Name.Value == name
	}

	byKind := &visitor.VisitorOptions{
		FixedVisitFuncs: fixed,
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {
				Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
					record("byKind", "enter", p)
					if fieldNamed(p, "skipped") {
						return visitor.ActionSkip, nil
					}
					return visitor.ActionNoChange, nil
				},
				Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
					record("byKind", "leave", p)
					return visitor.ActionNoChange, nil
				},
			},
			kinds.Name: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				record("byKind", "enter", p)
				return visitor.ActionNoChange, nil
			}},
		},
	}
	generic := &visitor.VisitorOptions{
		FixedVisitFuncs: fixed,
		Enter: func(p visitor.VisitFuncParams) (string, interface{}) {
			record("generic", "enter", p)
			if fieldNamed(p, "last") {
				return visitor.ActionBreak, nil
			}
			return visitor.ActionNoChange, nil
		},
		Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
			record("generic", "leave", p)
			return visitor.ActionNoChange, nil
		},
	}
	byDirection := &visitor.VisitorOptions{
		FixedVisitFuncs: fixed,
		EnterKindMap: map[string]visitor.VisitFunc{
			kinds.Argument: func(p visitor.VisitFuncParams) (string, interface{}) {
				record("byDirection", "enter", p)
				return visitor.ActionNoChange, nil
			},
		},
		LeaveKindMap: map[string]visitor.VisitFunc{
			kinds.Field: func(p visitor.VisitFuncParams) (string, interface{}) {
				record("byDirection", "leave", p)
				if fieldNamed(p, "edited") {
					replacement := *p.Node.(*ast.Field)
					replacement.Alias = &ast.Name{Kind: kinds.Name, Value: "renamed"}
					return visitor.ActionUpdate, &replacement
				}
				return visitor.ActionNoChange, nil
			},
		},
	}
	// It is called after the others, so it does not see the node another one
	// edited.
	lastCalled := &visitor.VisitorOptions{
		FixedVisitFuncs: fixed,
		Leave: func(p visitor.VisitFuncParams) (string, interface{}) {
			record("lastCalled", "leave", p)
			return visitor.ActionNoChange, nil
		},
	}
	return []*visitor.VisitorOptions{byKind, nil, generic, byDirection, lastCalled}
}

func TestVisitor_VisitInParallel_FixedVisitFuncsCallsTheSameFunctions(t *testing.T) {
	kitchenSink, err := os.ReadFile("../../testdata/kitchen-sink.graphql")
	if err != nil {
		t.Fatal(err)
	}
	documents := []string{
		string(kitchenSink),
		`{ a(x: 1) { skipped(y: 2) { b } edited(z: 3) { c } } d { last { e } f } g }`,
	}
	for _, document := range documents {
		var want, got, mixed []string
		visitor.Visit(parse(t, document), visitor.VisitInParallel(tracingVisitors(&want, false)...), nil)
		if len(want) == 0 {
			t.Fatal("no call recorded")
		}

		visitor.Visit(parse(t, document), visitor.VisitInParallel(tracingVisitors(&got, true)...), nil)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("with FixedVisitFuncs the calls are\n%v\nwant\n%v", got, want)
		}

		// Visitors that set it and visitors that do not are called in the
		// order they were given.
		visitors := tracingVisitors(&mixed, true)
		visitors[2].FixedVisitFuncs = false
		visitors[4].FixedVisitFuncs = false
		visitor.Visit(parse(t, document), visitor.VisitInParallel(visitors...), nil)
		if !reflect.DeepEqual(mixed, want) {
			t.Errorf("with FixedVisitFuncs in some visitors the calls are\n%v\nwant\n%v", mixed, want)
		}
	}
}

// A visitor that does not set FixedVisitFuncs may change its functions during
// the visit, also next to visitors that set it.
func TestVisitor_VisitInParallel_FixedVisitFuncsLeavesOtherVisitorsFree(t *testing.T) {
	astDoc := parse(t, `{ a b c }`)

	var fields []string
	fixed := &visitor.VisitorOptions{
		FixedVisitFuncs: true,
		KindFuncMap: map[string]visitor.NamedVisitFuncs{
			kinds.Field: {Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
				return visitor.ActionNoChange, nil
			}},
		},
	}
	changing := &visitor.VisitorOptions{KindFuncMap: map[string]visitor.NamedVisitFuncs{}}
	changing.KindFuncMap[kinds.OperationDefinition] = visitor.NamedVisitFuncs{
		Kind: func(visitor.VisitFuncParams) (string, interface{}) {
			changing.KindFuncMap[kinds.Field] = visitor.NamedVisitFuncs{
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					fields = append(fields, p.Node.(*ast.Field).Name.Value)
					return visitor.ActionNoChange, nil
				},
			}
			return visitor.ActionNoChange, nil
		},
	}
	visitor.Visit(astDoc, visitor.VisitInParallel(fixed, changing), nil)

	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(fields, want) {
		t.Errorf("the function added during the visit saw fields %v, want %v", fields, want)
	}
}

// The functions of a visitor that sets FixedVisitFuncs are those it had when
// each kind was first visited.
func TestVisitor_VisitInParallel_FixedVisitFuncsLooksFunctionsUpOnce(t *testing.T) {
	astDoc := parse(t, `{ a b c }`)

	var first, added []string
	fixed := &visitor.VisitorOptions{FixedVisitFuncs: true, KindFuncMap: map[string]visitor.NamedVisitFuncs{}}
	fixed.KindFuncMap[kinds.Field] = visitor.NamedVisitFuncs{
		Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
			first = append(first, p.Node.(*ast.Field).Name.Value)
			fixed.KindFuncMap[kinds.Field] = visitor.NamedVisitFuncs{
				Kind: func(p visitor.VisitFuncParams) (string, interface{}) {
					added = append(added, p.Node.(*ast.Field).Name.Value)
					return visitor.ActionNoChange, nil
				},
			}
			return visitor.ActionNoChange, nil
		},
	}
	visitor.Visit(astDoc, visitor.VisitInParallel(fixed), nil)

	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(first, want) || added != nil {
		t.Errorf("the first function saw %v and its replacement %v, want %v and none", first, added, want)
	}
}
