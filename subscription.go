package graphql

import (
	"context"
	"fmt"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/source"
)

// SubscribeParams parameters for subscribing
type SubscribeParams struct {
	Schema        Schema
	RequestString string
	RootValue     interface{}
	// ContextValue    context.Context
	VariableValues  map[string]interface{}
	OperationName   string
	FieldResolver   FieldResolveFn
	FieldSubscriber FieldResolveFn
}

// Subscribe performs a subscribe operation on the given query and schema
// To finish a subscription you can simply close the channel from inside the `Subscribe` function
// currently does not support extensions hooks
func Subscribe(p Params) chan *Result {

	source := source.NewSource(&source.Source{
		Body: []byte(p.RequestString),
		Name: "GraphQL request",
	})

	// TODO run extensions hooks

	// parse the source
	AST, err := parser.Parse(parser.ParseParams{Source: source, Options: p.ParseOptions})
	if err != nil {

		// merge the errors from extensions and the original error from parser
		return sendOneResultAndClose(presentErrors(p.Context, &p.Schema, p.ErrorPresenter, failedWith(err, gqlerrors.KindSyntax)))
	}

	// validate document
	validationResult := validateDocument(&p.Schema, AST, withSpecifiedRules(p.ValidationRules), p.ValidationOptions)

	if !validationResult.IsValid {
		// run validation finish functions for extensions
		return sendOneResultAndClose(presentErrors(p.Context, &p.Schema, p.ErrorPresenter, &Result{
			Errors: validationResult.Errors,
		}))

	}
	return ExecuteSubscription(ExecuteParams{
		Schema:         p.Schema,
		ErrorPresenter: p.ErrorPresenter,
		PanicHandler:   p.PanicHandler,
		Root:           p.rootValue(),
		AST:            AST,
		OperationName:  p.OperationName,
		Args:           p.VariableValues,
		Context:        p.Context,
		MaxConcurrency: p.MaxConcurrency,

		WaitForResolvers: p.WaitForResolvers,

		RequestExtensions: p.RequestExtensions,
	})
}

func sendOneResultAndClose(res *Result) chan *Result {
	resultChannel := make(chan *Result, 1)
	resultChannel <- res
	close(resultChannel)
	return resultChannel
}

// ExecuteSubscription is similar to graphql.Execute but returns a channel instead of a Result
// currently does not support extensions
func ExecuteSubscription(p ExecuteParams) chan *Result {

	if p.Context == nil {
		p.Context = context.Background()
	}

	// The events share a plan, made for the first one and again for the first
	// one after AppendType or AddFieldConfig changes the types of the schema.
	type schemaState struct {
		types  planCacheSchemaKey
		fields uint64
	}
	var (
		plan       *Plan
		planErr    error
		plannedFor schemaState
	)
	// Every result goes through send, which presents its errors.
	var mapSourceToResponse = func(payload interface{}) *Result {
		// Read before planning, so that a change during it is not missed.
		current := schemaState{types: typesGeneration(&p.Schema), fields: fieldChanges.Load()}
		if plan == nil && planErr == nil || current != plannedFor {
			plan, planErr = PlanQuery(&p.Schema, p.AST, p.OperationName)
			plannedFor = current
		}
		if planErr != nil {
			// A copy, since callers may change the errors they receive.
			return &Result{Errors: copyErrors(failedWith(planErr, gqlerrors.KindOperation).Errors)}
		}
		return executePlan(plan, ExecuteParams{
			Schema:        p.Schema,
			Root:          payload,
			AST:           p.AST,
			OperationName: p.OperationName,
			Args:          p.Args,
			Context:       p.Context,

			PanicHandler:     p.PanicHandler,
			MaxConcurrency:   p.MaxConcurrency,
			WaitForResolvers: p.WaitForResolvers,

			RequestExtensions: p.RequestExtensions,
			// An event must not end the goroutine that serves the next.
			ownGoroutine: true,
		})
	}
	var resultChannel = make(chan *Result)
	// send delivers a result unless the context is done: a caller that cancels
	// and stops reading must not leave this goroutine blocked forever.
	send := func(result *Result) bool {
		result = presentErrors(p.Context, &p.Schema, p.ErrorPresenter, result)
		select {
		case resultChannel <- result:
			return true
		case <-p.Context.Done():
			return false
		}
	}
	go func() {
		handler := p.PanicHandler
		if handler == nil {
			handler = p.Schema.panicHandler()
		}
		// fieldPath is nil until the field is known.
		var fieldPath *ResponsePath
		defer close(resultChannel)
		defer func() {
			if r := recover(); r != nil {
				err, kind := failureOf(reportPanic(p.Context, handler, r, fieldPath))
				e, ok := err.(error)
				if !ok {
					e = fmt.Errorf("%v", err)
				}
				send(failedWith(e, kind))
			}
		}()

		exeContext, err := buildExecutionContext(buildExecutionCtxParams{
			Schema:        p.Schema,
			Root:          p.Root,
			AST:           p.AST,
			OperationName: p.OperationName,
			Args:          p.Args,
			Context:       p.Context,
		})

		if err != nil {
			kind := gqlerrors.KindOperation
			if formatted, ok := err.(gqlerrors.FormattedError); ok {
				kind = formatted.Kind()
			}
			send(failedWith(err, kind))

			return
		}

		exeContext.panicHandler = handler

		operationType, err := getOperationRootType(p.Schema, exeContext.Operation)
		if err != nil {
			send(failedWith(err, gqlerrors.KindOperation))

			return
		}

		fields := collectFields(collectFieldsParams{
			ExeContext:   exeContext,
			RuntimeType:  operationType,
			SelectionSet: exeContext.Operation.GetSelectionSet(),
		})

		if len(fields) != 1 {
			err := gqlerrors.NewError(
				"Subscription must select exactly one top level field.",
				[]ast.Node{exeContext.Operation.GetSelectionSet()},
				"", nil, nil, nil,
			)
			send(failedWith(err, gqlerrors.KindOperation))
			return
		}

		var responseName string
		var fieldNodes []*ast.Field
		for responseName, fieldNodes = range fields {
			break
		}
		fieldNode := fieldNodes[0]
		fieldName := fieldNode.Name.Value
		fieldDef := getFieldDef(p.Schema, operationType, fieldName)

		if fieldDef == nil {
			send(failedWith(fmt.Errorf("the subscription field %q is not defined", fieldName), gqlerrors.KindOperation))

			return
		}

		resolveFn := fieldDef.Subscribe

		if resolveFn == nil {
			send(failedWith(fmt.Errorf("the subscription function %q is not defined", fieldName), gqlerrors.KindOperation))
			return
		}
		fieldPath = &ResponsePath{
			Key: responseName,
		}

		rootArgs := &argPlan{hasVariables: true, small: true, fieldDefArgs: fieldDef.Args, argASTs: fieldNode.Arguments}
		args := getArgumentValues(fieldDef.Args, fieldNode.Arguments, exeContext.VariableValues)
		args, err = resolveArguments(exeContext, args, rootArgs, fieldPath, operationType.Name(), fieldName)
		if err != nil {
			send(failedWith(NewLocatedErrorWithPath(err, FieldASTsToNodeASTs(fieldNodes), fieldPath.AsArray()), gqlerrors.KindExecution))
			return
		}
		info := ResolveInfo{
			FieldName:      fieldName,
			FieldASTs:      fieldNodes,
			Path:           fieldPath,
			ReturnType:     fieldDef.Type,
			ParentType:     operationType,
			Schema:         p.Schema,
			Fragments:      exeContext.Fragments,
			RootValue:      exeContext.Root,
			Operation:      exeContext.Operation,
			VariableValues: exeContext.VariableValues,

			RequestExtensions: p.RequestExtensions,
		}

		fieldResult, err := resolveFn(ResolveParams{
			Source:  p.Root,
			Args:    args,
			Info:    info,
			Context: p.Context,
			exec:    exeContext,
		})
		// As in graphql-js, errors of the field's arguments and of its
		// Subscribe function carry the field's locations and path, like a
		// field error.
		if err != nil {
			send(failedWith(NewLocatedErrorWithPath(err, FieldASTsToNodeASTs(fieldNodes), fieldPath.AsArray()), gqlerrors.KindResolver))

			return
		}

		if fieldResult == nil {
			send(failedWith(NewLocatedErrorWithPath(fmt.Errorf("no field result"), FieldASTsToNodeASTs(fieldNodes), fieldPath.AsArray()), gqlerrors.KindExecution))

			return
		}

		switch fieldResult.(type) {
		case chan interface{}:
			sub := fieldResult.(chan interface{})
			for {
				select {
				case <-p.Context.Done():
					return

				case res, more := <-sub:
					if !more {
						return
					}
					if !send(mapSourceToResponse(res)) {
						return
					}
				}
			}
		default:
			send(mapSourceToResponse(fieldResult))
			return
		}
	}()

	// return a result channel
	return resultChannel
}
