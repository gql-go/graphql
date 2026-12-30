package graphql

import (
	"context"
	"fmt"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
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
//
// With Params.PlanCache, subscriptions of the same request share its document
// and its plan, which are validated and made for the first of them. The rules
// in Params.ValidationRules validate the document of each one.
func Subscribe(p Params) chan *Result {
	// TODO run extensions hooks

	document, planned, args, failed := p.subscriptionPlan()
	if failed != nil {
		return sendOneResultAndClose(presentErrors(p.Context, &p.Schema, p.ErrorPresenter, failed))
	}
	return ExecuteSubscription(ExecuteParams{
		Schema:         p.Schema,
		ErrorPresenter: p.ErrorPresenter,
		PanicHandler:   p.PanicHandler,
		Root:           p.rootValue(),
		AST:            document,
		OperationName:  p.OperationName,
		Args:           args,
		Context:        p.Context,
		MaxConcurrency: p.MaxConcurrency,

		WaitForResolvers: p.WaitForResolvers,

		RequestExtensions: p.RequestExtensions,

		planned: planned,
	})
}

// subscriptionPlan returns the validated document of the request and its
// variables, with the plan when the cache has one, or the result of a request
// that is not valid.
func (p *Params) subscriptionPlan() (document *ast.Document, planned *plannedOperation, args map[string]interface{}, failed *Result) {
	if c := p.PlanCache; c != nil && c.shouldCache(len(p.RequestString)) {
		r := c.find(p, true)
		if r.parseErr != nil {
			return nil, nil, nil, failedWith(r.parseErr, gqlerrors.KindSyntax)
		}
		c.complete(&r, p, nil)
		pr := &r.pr
		if !pr.validationFailed() {
			switch document = r.doc; {
			case pr.Plan != nil:
				document = pr.Plan.document
				planned = &plannedOperation{plan: pr.Plan, schema: schemaState{types: r.gen, fields: pr.fields}, cached: r.hit}
			case document == nil:
				// The events report the error of an operation that cannot be
				// planned. The entry was parsed with the same options, so this
				// does not fail.
				document, _ = parseRequest(p.RequestString, p.ParseOptions)
			}
			// The rules of the caller's may decide from more than the document,
			// such as the role of the user, so the cache does not answer for them.
			if len(p.ValidationRules) != 0 {
				if vr := validateDocument(&p.Schema, document, p.ValidationRules, p.ValidationOptions); !vr.IsValid {
					return nil, nil, nil, &Result{Errors: vr.Errors}
				}
			}
			return document, planned, r.arguments(p), nil
		}
		if len(p.ValidationRules) == 0 {
			return nil, nil, nil, &Result{Errors: copyErrors(pr.Errors)}
		}
		// Validated below, for the errors of the rules of the caller's as well.
	}
	document, err := parseRequest(p.RequestString, p.ParseOptions)
	if err != nil {
		return nil, nil, nil, failedWith(err, gqlerrors.KindSyntax)
	}
	if vr := validateDocument(&p.Schema, document, withSpecifiedRules(p.ValidationRules), p.ValidationOptions); !vr.IsValid {
		return nil, nil, nil, &Result{Errors: vr.Errors}
	}
	return document, nil, p.VariableValues, nil
}

// schemaState tells whether the types of a schema changed since it was read.
type schemaState struct {
	types  planCacheSchemaKey
	fields uint64
}

// plannedOperation is a plan, and the state of the schema it was made for.
type plannedOperation struct {
	plan   *Plan
	schema schemaState
	// cached tells that the plan was in the cache already.
	cached bool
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
	var (
		plan       *Plan
		planErr    error
		plannedFor schemaState
	)
	if p.planned != nil {
		plan, plannedFor = p.planned.plan, p.planned.schema
	}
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
			planCached:       p.planned != nil && p.planned.cached && plan == p.planned.plan,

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
		// fieldPath and nodes are nil until the field is known.
		var fieldPath *ResponsePath
		var nodes []ast.Node
		defer close(resultChannel)
		defer func() {
			if r := recover(); r != nil {
				report := panicReport{handler: handler, ctx: p.Context, path: fieldPath, nodes: nodes}
				value, kind := failureOf(report.of(r))
				send(&Result{Errors: []gqlerrors.FormattedError{formatFailure(value, kind, report)}})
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
		nodes = FieldASTsToNodeASTs(fieldNodes)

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
			report := panicReport{handler: handler, ctx: p.Context, path: fieldPath}
			located, kind := locateFailure(err, gqlerrors.KindResolver, FieldASTsToNodeASTs(fieldNodes), fieldPath.AsArray(), report)
			send(&Result{Errors: []gqlerrors.FormattedError{formatFailure(located, kind, report)}})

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
