package integration_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/gql-go/graphql"
	"github.com/gql-go/graphql/gqlerrors"
)

// startFailureExtension logs the calls of its finish functions, and in starts,
// when set, those of its hooks. The start of the stage failsOn panics, and so
// does the finish function of failsToFinish.
type startFailureExtension struct {
	name          string
	failsOn       string
	failsToFinish string
	log           *[]string
	starts        *[]string
}

func (e *startFailureExtension) start(stage string) {
	if e.starts != nil && !slices.Contains(*e.starts, stage) {
		*e.starts = append(*e.starts, stage)
	}
	if stage == e.failsOn {
		panic("no start")
	}
}

func (e *startFailureExtension) finish(stage string, errs ...error) {
	*e.log = append(*e.log, fmt.Sprintf("%s %s %v", e.name, stage, errs))
	if stage == e.failsToFinish {
		panic("no finish")
	}
}

func formattedAsErrors(formatted []gqlerrors.FormattedError) []error {
	var errs []error
	for _, err := range formatted {
		errs = append(errs, err)
	}
	return errs
}

func (e *startFailureExtension) Init(ctx context.Context, _ *graphql.Params) context.Context {
	return ctx
}

func (e *startFailureExtension) Name() string { return e.name }

func (e *startFailureExtension) ParseDidStart(ctx context.Context) (context.Context, graphql.ParseFinishFunc) {
	e.start("Parse")
	return ctx, func(err error) { e.finish("Parse", err) }
}

func (e *startFailureExtension) ValidationDidStart(ctx context.Context) (context.Context, graphql.ValidationFinishFunc) {
	e.start("Validation")
	return ctx, func(errs []gqlerrors.FormattedError) { e.finish("Validation", formattedAsErrors(errs)...) }
}

func (e *startFailureExtension) OperationDidStart(ctx context.Context, _ graphql.OperationInfo) (context.Context, graphql.OperationHooks) {
	e.start("Operation")
	return ctx, graphql.OperationHooks{}
}

func (e *startFailureExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	e.start("Execution")
	return ctx, func(result *graphql.Result) {
		result.Extensions = map[string]interface{}{"finished": true}
		e.finish("Execution", formattedAsErrors(result.Errors)...)
	}
}

func (e *startFailureExtension) ResolveFieldDidStart(ctx context.Context, _ *graphql.ResolveInfo) (context.Context, graphql.ResolveFieldFinishFunc) {
	return ctx, func(interface{}, error) {}
}

func (e *startFailureExtension) HasResult() bool { return false }

func (e *startFailureExtension) GetResult(context.Context) interface{} { return nil }

// When an extension panics at the start of a stage, those before and after it
// that started the stage are finished with its error, and none of the stages
// after it starts.
func TestExtensionsAreFinishedWhenOneFailsToStart(t *testing.T) {
	for _, failsOn := range []string{"Parse", "Validation", "Operation", "Execution"} {
		for _, planCache := range []bool{false, true} {
			for _, finishPanics := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/cache=%v/finish panics=%v", failsOn, planCache, finishPanics), func(t *testing.T) {
					stage := failsOn
					if stage == "Operation" {
						stage = "Execution"
					}
					failsToFinish := ""
					if finishPanics {
						failsToFinish = stage
					}
					var log, starts []string
					ran := false
					schema := mustSchema(t, graphql.SchemaConfig{
						Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {
							Type:    graphql.Int,
							Resolve: func(graphql.ResolveParams) (interface{}, error) { ran = true; return 1, nil },
						}}}),
						Extensions: []graphql.Extension{
							&startFailureExtension{name: "first", log: &log, starts: &starts},
							&startFailureExtension{name: "broken", failsOn: failsOn, log: &log, starts: &starts},
							&startFailureExtension{name: "last", failsToFinish: failsToFinish, log: &log, starts: &starts},
						},
					})
					params := graphql.Params{Schema: schema, RequestString: "{ a }"}
					if planCache {
						params.PlanCache = graphql.NewPlanCache(graphql.PlanCacheOptions{})
					}
					result := graphql.Do(params)

					failure := fmt.Sprintf("broken.%sDidStart: no start", failsOn)
					var want []string
					for _, s := range []string{"Parse", "Validation", "Execution"} {
						if s == stage {
							want = append(want, fmt.Sprintf("first %s [%s]", s, failure), fmt.Sprintf("last %s [%s]", s, failure))
							break
						}
						errs := "[]"
						if s == "Parse" {
							errs = "[<nil>]"
						}
						want = append(want, "first "+s+" "+errs, "broken "+s+" "+errs, "last "+s+" "+errs)
					}
					if !slices.Equal(log, want) {
						t.Errorf("finish functions called: %q, want %q", log, want)
					}
					hooks := []string{"Parse", "Validation", "Operation", "Execution"}
					if wantStarts := hooks[:slices.Index(hooks, stage)+1]; !slices.Equal(starts, wantStarts) {
						t.Errorf("stages started: %q, want %q", starts, wantStarts)
					}
					wantErrors := []string{failure}
					if finishPanics {
						wantErrors = append(wantErrors, fmt.Sprintf("last.%sFinishFunc: no finish", stage))
					}
					var messages []string
					for _, err := range result.Errors {
						messages = append(messages, err.Message)
					}
					if !slices.Equal(messages, wantErrors) || result.Data != nil || ran {
						t.Errorf("errors = %q, data = %v, a resolver ran: %v; want only %q", messages, result.Data, ran, wantErrors)
					}
					if finished := result.Extensions["finished"] == true; finished != (stage == "Execution") {
						t.Errorf("the change of ExecutionFinishFunc is in the result: %v", finished)
					}
				})
			}
		}
	}
}

// replacingExtension replaces the errors of the result when it finishes.
type replacingExtension struct{ startFailureExtension }

func (e *replacingExtension) ExecutionDidStart(ctx context.Context) (context.Context, graphql.ExecutionFinishFunc) {
	return ctx, func(result *graphql.Result) {
		result.Errors = []gqlerrors.FormattedError{gqlerrors.NewFormattedError("replaced")}
	}
}

// The errors that an ExecutionFinishFunc leaves in the result are the ones of
// the response, before those of the finish functions that panic.
func TestExtensionReplacesTheErrorsOfAFailedStart(t *testing.T) {
	var log []string
	schema := mustSchema(t, graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{"a": {Type: graphql.Int}}}),
		Extensions: []graphql.Extension{
			&replacingExtension{startFailureExtension{name: "replacing", log: &log}},
			&startFailureExtension{name: "last", failsToFinish: "Execution", log: &log},
			&startFailureExtension{name: "broken", failsOn: "Execution", log: &log},
		},
	})
	result := graphql.Do(graphql.Params{Schema: schema, RequestString: "{ a }"})
	if len(result.Errors) != 2 || result.Errors[0].Message != "replaced" || result.Errors[1].Message != "last.ExecutionFinishFunc: no finish" {
		t.Errorf("errors = %v, want the replaced one and that of the finish function", result.Errors)
	}
}
