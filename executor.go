package graphql

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/ast"
)

type ExecuteParams struct {
	Schema        Schema
	Root          interface{}
	AST           *ast.Document
	OperationName string
	Args          map[string]interface{}

	// RequestExtensions is the "extensions" member of the request, as
	// Params.RequestExtensions.
	RequestExtensions map[string]interface{}

	// Context may be provided to pass application-specific per-request
	// information to resolve functions.
	Context context.Context

	// ErrorPresenter presents the errors of this call's result instead of
	// the schema's SchemaConfig.ErrorPresenter.
	ErrorPresenter ErrorPresenter

	// PanicHandler is told about the panics of this call instead of the
	// schema's SchemaConfig.PanicHandler.
	PanicHandler PanicHandler

	// MaxConcurrency replaces ConcurrencyConfig.MaxPerRequest for this
	// execution: a positive value is the limit and a negative one removes
	// it. Zero keeps the schema's.
	MaxConcurrency int

	// WaitForResolvers makes the call return only once every resolver, batch
	// resolver and loader fetch it started has returned, also when Context
	// ends or the failure of another field, which does not end Context,
	// discards their results. No resolver starts once Context has ended, but
	// the functions that resolvers returned are still called; the result is
	// then the error of Context, as without it. A resolver that never returns
	// blocks the call. Goroutines that a resolver starts are not waited for.
	// In a subscription, the resolvers have returned once the channel of its
	// results is closed.
	WaitForResolvers bool

	// ResponseCache, when set, serves the result of a query from the cache
	// when the cache policy of its plan allows it, and stores the result of
	// one it executes. Execute plans, and so computes the policy, on every
	// call; ExecutePlan and Do with a plan cache compute it once.
	ResponseCache *ResponseCache

	// ownGoroutine runs the operation in a goroutine of its own in every
	// case, so that runtime.Goexit in a resolver ends that goroutine alone.
	ownGoroutine bool

	// planned, when set, is the plan ExecuteSubscription starts with.
	planned *plannedOperation

	// planCached is OperationInfo.PlanCached.
	planCached bool

	// fieldExtensions and batchExtensions are those of the executionContext,
	// which handleExtensionsExecutionDidStart sets.
	fieldExtensions []Extension
	batchExtensions []BatchExtension
}

// Execute runs an operation against a schema. Behavior is unchanged
// from prior releases: it now plans + executes via PlanQuery /
// ExecutePlan internally, but builds a fresh plan per call. Callers
// that issue the same query repeatedly should hold onto the *Plan
// returned by PlanQuery and pass it to ExecutePlan to skip the
// per-call planning work.
func Execute(p ExecuteParams) (result *Result) {
	return presentErrors(p.Context, &p.Schema, p.ErrorPresenter, execute(p))
}

// execute is Execute without presenting the errors.
func execute(p ExecuteParams) *Result {
	plan, err := PlanQuery(&p.Schema, p.AST, p.OperationName)
	if err != nil {
		return rejectOperation(p.Context, &p.Schema, failedWith(err, gqlerrors.KindOperation).Errors)
	}
	return executePlan(plan, p)
}

type buildExecutionCtxParams struct {
	Schema        Schema
	Root          interface{}
	AST           *ast.Document
	OperationName string
	Args          map[string]interface{}
	Result        *Result
	Context       context.Context
}

type executionContext struct {
	Schema         Schema
	Fragments      map[string]ast.Definition
	Root           interface{}
	Operation      ast.Definition
	VariableValues map[string]interface{}
	Errors         []gqlerrors.FormattedError
	Context        context.Context

	// thunks is set once the result may hold functions to call: a resolver
	// returned one, or a leaf serialized to a function, map or list. pending
	// holds them by the depth of their place in the result, each depth in the
	// order they were noted, and noted numbers them. bringing is the position
	// of the function being called, under which the functions its value
	// brings are placed.
	thunks   bool
	pending  [][]pendingFunc
	noted    int
	bringing []int

	// What a function that fails needs to put null in the nearest nullable
	// value above it: data is the result of the root fields, nonNull holds
	// the paths of the non-null values that functions were noted in, which
	// move to nonNullSet when a function fails, and nulled those of the
	// values the failure of a function replaced by null.
	data       map[string]interface{}
	nonNull    []*ResponsePath
	nonNullSet map[*ResponsePath]struct{}
	nulled     map[*ResponsePath]struct{}

	concurrency concurrency
	batching    batching

	// fieldExtensions and batchExtensions are the extensions whose field and
	// batch hooks run in this execution.
	fieldExtensions []Extension
	batchExtensions []BatchExtension
	hookOwner       *hookOwner

	// waits is ExecuteParams.WaitForResolvers.
	waits bool

	panicHandler PanicHandler

	// coercedArgs holds the arguments that this request coerced and its
	// calls share; see sharedArguments.
	coercedArgs map[fieldArguments]*requestArguments

	// variableDifferences holds what differs between the legacy and spec
	// values of each variable that is a list or an input object, collected on
	// first use; see differenceCollector.
	variableDifferences map[valuePair]*coerced[[]coercionDifference]

	// plan is set on the ExecutePlan path; it lets abstract fields plan
	// their concrete-type sub-selections lazily at execute time.
	plan *Plan

	// callerContext is the context ExecutePlan waits on. Once it is done no
	// resolver is called, since ExecutePlan has returned or is returning.
	callerContext context.Context

	// rawVariables are the variables as sent, which tell a variable that was
	// not sent from one sent as null; specVarsValue is coerced from them on
	// first use by specVariables.
	rawVariables  map[string]interface{}
	specVarsOnce  sync.Once
	specVarsValue map[string]interface{}

	// variableDefaultsValue holds the default values that the operation gives
	// to its variables, collected on first use by variableDefaults.
	variableDefaultsOnce  sync.Once
	variableDefaultsValue map[string]ast.Value

	decodedArgs decodedArguments
	lookAheads  lookAheads

	childContexts childContexts

	requestExtensions  map[string]interface{}
	responseExtensions responseExtensions

	// writtenValues indexes long lists of arguments and of object fields of
	// the document by name; see writtenValue.
	writtenValues sync.Map

	// examinedSelections is what planning below fields of abstract types
	// counted for this request, and abstractPlans the plans it counted.
	// Plan.abstractMu guards both.
	examinedSelections int
	abstractPlans      map[abstractPlanKey]bool
}

// variableDefaults returns the default values that the operation gives to its
// variables, by name.
func (eCtx *executionContext) variableDefaults() map[string]ast.Value {
	eCtx.variableDefaultsOnce.Do(func() {
		if eCtx.Operation == nil {
			return
		}
		defs := eCtx.Operation.GetVariableDefinitions()
		defaults := make(map[string]ast.Value, len(defs))
		for _, def := range defs {
			if def == nil || def.Variable == nil || def.Variable.Name == nil {
				continue
			}
			// The first definition counts when a document that was not
			// validated repeats one.
			if _, repeated := defaults[def.Variable.Name.Value]; !repeated {
				defaults[def.Variable.Name.Value] = def.DefaultValue
			}
		}
		eCtx.variableDefaultsValue = defaults
	})
	return eCtx.variableDefaultsValue
}

// specVariables returns the variables coerced as in the specification: absent
// when not sent, null when sent as null.
func (eCtx *executionContext) specVariables() map[string]interface{} {
	eCtx.specVarsOnce.Do(func() {
		var defs []*ast.VariableDefinition
		if eCtx.Operation != nil {
			defs = eCtx.Operation.GetVariableDefinitions()
		}
		eCtx.specVarsValue = specVariableValues(eCtx.Schema, defs, eCtx.rawVariables)
	})
	return eCtx.specVarsValue
}

func buildExecutionContext(p buildExecutionCtxParams) (*executionContext, error) {
	eCtx := &executionContext{}
	var operation *ast.OperationDefinition
	fragments := map[string]ast.Definition{}

	for _, definition := range p.AST.Definitions {
		switch definition := definition.(type) {
		case *ast.OperationDefinition:
			if (p.OperationName == "") && operation != nil {
				return nil, errors.New("Must provide operation name if query contains multiple operations.")
			}
			if p.OperationName == "" || definition.GetName() != nil && definition.GetName().Value == p.OperationName {
				operation = definition
			}
		case *ast.FragmentDefinition:
			key := ""
			if definition.GetName() != nil && definition.GetName().Value != "" {
				key = definition.GetName().Value
			}
			fragments[key] = definition
		default:
			return nil, fmt.Errorf("GraphQL cannot execute a request containing a %v", definition.GetKind())
		}
	}

	if operation == nil {
		if p.OperationName != "" {
			return nil, fmt.Errorf(`Unknown operation named "%v".`, p.OperationName)
		}
		return nil, fmt.Errorf(`Must provide an operation.`)
	}

	variableValues, err := coerceVariables(p.Context, p.Schema, operation, fragments, p.Args)
	if err != nil {
		return nil, formatKind(err, gqlerrors.KindVariables)
	}

	eCtx.Schema = p.Schema
	eCtx.Fragments = fragments
	eCtx.Root = p.Root
	eCtx.Operation = operation
	eCtx.VariableValues = variableValues
	eCtx.rawVariables = p.Args
	eCtx.Context = p.Context
	return eCtx, nil
}

// Extracts the root type of the operation from the schema.
func getOperationRootType(schema Schema, operation ast.Definition) (*Object, error) {
	if operation == nil {
		return nil, errors.New("Can only execute queries, mutations and subscription")
	}

	switch operation.GetOperation() {
	case ast.OperationTypeQuery:
		return schema.QueryType(), nil
	case ast.OperationTypeMutation:
		mutationType := schema.MutationType()
		if mutationType == nil || mutationType.PrivateName == "" {
			return nil, gqlerrors.NewError(
				"Schema is not configured for mutations",
				[]ast.Node{operation},
				"",
				nil,
				[]int{},
				nil,
			)
		}
		return mutationType, nil
	case ast.OperationTypeSubscription:
		subscriptionType := schema.SubscriptionType()
		if subscriptionType == nil || subscriptionType.PrivateName == "" {
			return nil, gqlerrors.NewError(
				"Schema is not configured for subscriptions",
				[]ast.Node{operation},
				"",
				nil,
				[]int{},
				nil,
			)
		}
		return subscriptionType, nil
	default:
		return nil, gqlerrors.NewError(
			"Can only execute queries, mutations and subscription",
			[]ast.Node{operation},
			"",
			nil,
			[]int{},
			nil,
		)
	}
}

// dethunkMapDepthFirst performs a serial descent of the map, calling any thunks
// in the map values and replacing each thunk with that thunk's return value. This is needed
// to conform to the graphql-js reference implementation, which requires serial (depth-first)
// implementations for mutation selects.
func dethunkMapDepthFirst(m map[string]interface{}) {
	for k, v := range m {
		if f, ok := v.(func() interface{}); ok {
			m[k] = f()
		}
		switch val := m[k].(type) {
		case map[string]interface{}:
			dethunkMapDepthFirst(val)
		case []interface{}:
			dethunkListDepthFirst(val)
		}
	}
}

func dethunkListDepthFirst(list []interface{}) {
	for i, v := range list {
		if f, ok := v.(func() interface{}); ok {
			list[i] = f()
		}
		switch val := list[i].(type) {
		case map[string]interface{}:
			dethunkMapDepthFirst(val)
		case []interface{}:
			dethunkListDepthFirst(val)
		}
	}
}

type collectFieldsParams struct {
	ExeContext           *executionContext
	RuntimeType          *Object // previously known as OperationType
	SelectionSet         *ast.SelectionSet
	Fields               map[string][]*ast.Field
	VisitedFragmentNames map[string]bool
	// nesting counts the selection sets that led to SelectionSet, the
	// first being 1, so that a chain of fragments cannot exhaust the stack.
	nesting int
}

// Given a selectionSet, adds all of the fields in that selection to
// the passed in map of fields, and returns it at the end.
// CollectFields requires the "runtime type" of an object. For a field which
// returns and Interface or Union type, the "runtime type" will be the actual
// Object type returned by that field.
func collectFields(p collectFieldsParams) (fields map[string][]*ast.Field) {
	// overlying SelectionSet & Fields to fields
	if p.SelectionSet == nil {
		return p.Fields
	}
	fields = p.Fields
	if fields == nil {
		fields = map[string][]*ast.Field{}
	}
	if p.VisitedFragmentNames == nil {
		p.VisitedFragmentNames = map[string]bool{}
	}
	if p.nesting == 0 {
		p.nesting = 1
	}
	for _, iSelection := range p.SelectionSet.Selections {
		switch selection := iSelection.(type) {
		case *ast.Field:
			if !shouldIncludeNode(p.ExeContext, selection.Directives) {
				continue
			}
			name := getFieldEntryKey(selection)
			if _, ok := fields[name]; !ok {
				fields[name] = []*ast.Field{}
			}
			fields[name] = append(fields[name], selection)
		case *ast.InlineFragment:

			if !shouldIncludeNode(p.ExeContext, selection.Directives) ||
				!doesFragmentConditionMatch(p.ExeContext, selection, p.RuntimeType) {
				continue
			}
			checkPlanDepth(p.nesting+1, selection)
			innerParams := collectFieldsParams{
				ExeContext:           p.ExeContext,
				RuntimeType:          p.RuntimeType,
				SelectionSet:         selection.SelectionSet,
				Fields:               fields,
				VisitedFragmentNames: p.VisitedFragmentNames,
				nesting:              p.nesting + 1,
			}
			collectFields(innerParams)
		case *ast.FragmentSpread:
			fragName := ""
			if selection.Name != nil {
				fragName = selection.Name.Value
			}
			if visited, ok := p.VisitedFragmentNames[fragName]; (ok && visited) ||
				!shouldIncludeNode(p.ExeContext, selection.Directives) {
				continue
			}
			p.VisitedFragmentNames[fragName] = true
			fragment, hasFragment := p.ExeContext.Fragments[fragName]
			if !hasFragment {
				continue
			}

			if fragment, ok := fragment.(*ast.FragmentDefinition); ok {
				if !doesFragmentConditionMatch(p.ExeContext, fragment, p.RuntimeType) {
					continue
				}
				checkPlanDepth(p.nesting+1, selection)
				innerParams := collectFieldsParams{
					ExeContext:           p.ExeContext,
					RuntimeType:          p.RuntimeType,
					SelectionSet:         fragment.GetSelectionSet(),
					Fields:               fields,
					VisitedFragmentNames: p.VisitedFragmentNames,
					nesting:              p.nesting + 1,
				}
				collectFields(innerParams)
			}
		}
	}
	return fields
}

// Determines if a field should be included based on the @include and @skip
// directives, where @skip has higher precedence than @include.
func shouldIncludeNode(eCtx *executionContext, directives []*ast.Directive) bool {
	var (
		skipAST, includeAST *ast.Directive
		argValues           map[string]interface{}
	)
	for _, directive := range directives {
		if directive == nil || directive.Name == nil {
			continue
		}
		switch directive.Name.Value {
		case SkipDirective.Name:
			skipAST = directive
		case IncludeDirective.Name:
			includeAST = directive
		}
	}
	// precedence: skipAST > includeAST
	if skipAST != nil {
		argValues = getArgumentValues(SkipDirective.Args, skipAST.Arguments, eCtx.VariableValues)
		if skipIf, ok := argValues["if"].(bool); ok && skipIf {
			return false // excluded selectionSet's fields
		}
	}
	if includeAST != nil {
		argValues = getArgumentValues(IncludeDirective.Args, includeAST.Arguments, eCtx.VariableValues)
		if includeIf, ok := argValues["if"].(bool); ok && !includeIf {
			return false // excluded selectionSet's fields
		}
	}
	return true
}

// Determines if a fragment is applicable to the given type.
func doesFragmentConditionMatch(eCtx *executionContext, fragment ast.Node, ttype *Object) bool {

	switch fragment := fragment.(type) {
	case *ast.FragmentDefinition:
		typeConditionAST := fragment.TypeCondition
		if typeConditionAST == nil {
			return true
		}
		conditionalType, err := typeFromAST(eCtx.Schema, typeConditionAST)
		if err != nil || conditionalType == nil {
			return false
		}
		if conditionalType == ttype {
			return true
		}
		if conditionalType.Name() == ttype.Name() {
			return true
		}
		if conditionalType, ok := conditionalType.(*Interface); ok {
			return eCtx.Schema.IsPossibleType(conditionalType, ttype)
		}
		if conditionalType, ok := conditionalType.(*Union); ok {
			return eCtx.Schema.IsPossibleType(conditionalType, ttype)
		}
	case *ast.InlineFragment:
		typeConditionAST := fragment.TypeCondition
		if typeConditionAST == nil {
			return true
		}
		conditionalType, err := typeFromAST(eCtx.Schema, typeConditionAST)
		if err != nil || conditionalType == nil {
			return false
		}
		if conditionalType == ttype {
			return true
		}
		if conditionalType.Name() == ttype.Name() {
			return true
		}
		if conditionalType, ok := conditionalType.(*Interface); ok {
			return eCtx.Schema.IsPossibleType(conditionalType, ttype)
		}
		if conditionalType, ok := conditionalType.(*Union); ok {
			return eCtx.Schema.IsPossibleType(conditionalType, ttype)
		}
	}

	return false
}

// Implements the logic to compute the key of a given field’s entry
func getFieldEntryKey(node *ast.Field) string {

	if node.Alias != nil && node.Alias.Value != "" {
		return node.Alias.Value
	}
	if node.Name != nil && node.Name.Value != "" {
		return node.Name.Value
	}
	return ""
}

func handleFieldError(r interface{}, fieldNodes []ast.Node, path *ResponsePath, returnType Output, eCtx *executionContext) {
	handleFieldErrorWithContext(eCtx.Context, r, fieldNodes, path, returnType, eCtx)
}

// handleFieldErrorWithContext is handleFieldError for a field whose context, ctx,
// is no longer that of eCtx.
func handleFieldErrorWithContext(ctx context.Context, r interface{}, fieldNodes []ast.Node, path *ResponsePath, returnType Output, eCtx *executionContext) {
	eCtx.takeChildContext(path)
	report := panicReport{handler: eCtx.panicHandler, ctx: ctx, path: path, nodes: fieldNodes}.at(r)
	value, kind := failureOf(report.of(r))
	err, kind := locateFailure(value, kind, fieldNodes, path.AsArray(), report)
	// send panic upstream
	if _, ok := returnType.(*NonNull); ok {
		failed := report // A copy, so that report stays on the stack.
		panic(raised{value: err, kind: kind, at: &failed})
	}
	eCtx.Errors = append(eCtx.Errors, formatFailure(err, kind, report))
}

// completeLeafValue complete a leaf value (Scalar / Enum) by serializing to a valid value, returning nil if serialization is not possible.
func completeLeafValue(returnType Leaf, result interface{}) interface{} {
	var serializedResult interface{}
	if isLibraryScalar(returnType) {
		serializedResult = callLibraryScalar(returnType.Serialize, result, kindOpaque)
	} else {
		serializedResult = returnType.Serialize(result)
	}
	if isNullish(serializedResult) {
		return nil
	}
	return serializedResult
}

// defaultResolveTypeFn If a resolveType function is not given, then a default resolve behavior is
// used which tests each possible type for the abstract type by calling
// isTypeOf for the object being coerced, returning the first type that matches.
func defaultResolveTypeFn(p ResolveTypeParams, abstractType Abstract) *Object {
	possibleTypes := p.Info.Schema.PossibleTypes(abstractType)
	for _, possibleType := range possibleTypes {
		if possibleType.IsTypeOf == nil {
			continue
		}
		isTypeOfParams := IsTypeOfParams{
			Value:   p.Value,
			Info:    p.Info,
			Context: p.Context,
		}
		if res := possibleType.IsTypeOf(isTypeOfParams); res {
			return possibleType
		}
	}
	return nil
}

// FieldResolver is used in DefaultResolveFn when the the source value implements this interface.
type FieldResolver interface {
	// Resolve resolves the value for the given ResolveParams. It has the same semantics as FieldResolveFn.
	Resolve(p ResolveParams) (interface{}, error)
}

// DefaultResolveFn If a resolve function is not given, then a default resolve behavior is used
// which takes the property of the source object of the same name as the field
// and returns it as the result, or if it's a function, returns the result
// of calling that function.
func DefaultResolveFn(p ResolveParams) (interface{}, error) {
	sourceVal := reflect.ValueOf(p.Source)
	// Check if value implements 'Resolver' interface
	if resolver, ok := sourceVal.Interface().(FieldResolver); ok {
		return resolver.Resolve(p)
	}

	// try to resolve p.Source as a struct
	if sourceVal.IsValid() && sourceVal.Type().Kind() == reflect.Ptr {
		sourceVal = sourceVal.Elem()
	}
	if !sourceVal.IsValid() {
		return nil, nil
	}

	if sourceVal.Type().Kind() == reflect.Struct {
		if p.Info.Schema.strictTags() {
			if err := structTagError(sourceVal.Type(), false); err != nil {
				return nil, err
			}
		}
		if i := directFieldIndex(sourceVal.Type(), p.Info.FieldName, p.Info.ParentType); i >= 0 {
			return sourceVal.Field(i).Interface(), nil
		}
		if p.Info.Schema.embeddedFields() {
			if value, ok := promotedField(sourceVal, p.Info.FieldName); ok {
				return value, nil
			}
		}
		return nil, nil
	}

	// try p.Source as a map[string]interface
	if sourceMap, ok := p.Source.(map[string]interface{}); ok {
		property := sourceMap[p.Info.FieldName]
		val := reflect.ValueOf(property)
		if val.IsValid() && val.Type().Kind() == reflect.Func {
			// try type casting the func to the most basic func signature
			// for more complex signatures, user have to define ResolveFn
			if propertyFn, ok := property.(func() interface{}); ok {
				return propertyFn(), nil
			}
		}
		return property, nil
	}

	// Try accessing as map via reflection
	if r := reflect.ValueOf(p.Source); r.Kind() == reflect.Map && r.Type().Key().Kind() == reflect.String {
		// Converted to the key type, so that a named string key such as
		// map[Key]string is found too.
		val := r.MapIndex(reflect.ValueOf(p.Info.FieldName).Convert(r.Type().Key()))
		if val.IsValid() {
			property := val.Interface()
			// try type casting the func to the most basic func signature
			// for more complex signatures, user have to define ResolveFn
			if propertyFn, ok := property.(func() interface{}); ok {
				return propertyFn(), nil
			}
			return property, nil
		}
	}

	// last resort, return nil
	return nil, nil
}

// This method looks up the field on the given type definition.
// It has special casing for the two introspection fields, __schema
// and __typename. __typename is special because it can always be
// queried as a field, even in situations where no other fields
// are allowed, like on a Union. __schema could get automatically
// added to the query type, but that would require mutating type
// definitions, which would cause issues.
func getFieldDef(schema Schema, parentType *Object, fieldName string) *FieldDefinition {

	if parentType == nil {
		return nil
	}

	if fieldName == SchemaMetaFieldDef.Name &&
		schema.QueryType() == parentType {
		return SchemaMetaFieldDef
	}
	if fieldName == TypeMetaFieldDef.Name &&
		schema.QueryType() == parentType {
		return TypeMetaFieldDef
	}
	if fieldName == TypeNameMetaFieldDef.Name {
		return TypeNameMetaFieldDef
	}
	return parentType.Fields()[fieldName]
}
