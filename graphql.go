package graphql

import (
	"context"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
	"github.com/gql-go/graphql/language/source"
)

type Params struct {
	// The GraphQL type system to use when validating and executing a query.
	Schema Schema

	// A GraphQL language formatted string representing the requested operation.
	RequestString string

	// The value provided as the first argument to resolver functions on the top
	// level type (e.g. the query object type).
	RootObject map[string]interface{}

	// Root is the value provided to top-level resolvers, in Do and in
	// Subscribe. When non-nil, it takes precedence over RootObject; otherwise
	// RootObject is used.
	Root interface{}

	// A mapping of variable name to runtime value to use for all variables
	// defined in the requestString.
	VariableValues map[string]interface{}

	// RequestExtensions is the "extensions" member of the request. The
	// library does not interpret it, and resolvers read it from
	// ResolveInfo.RequestExtensions. The whole request shares the map: do not
	// change it. It enters the key of neither PlanCache nor ResponseCache.
	RequestExtensions map[string]interface{}

	// The name of the operation to use if requestString contains multiple
	// possible operations. Can be omitted if requestString contains only
	// one operation.
	OperationName string

	// Context may be provided to pass application-specific per-request
	// information to resolve functions.
	Context context.Context

	// ErrorPresenter presents the errors of this call's result instead of
	// the schema's SchemaConfig.ErrorPresenter.
	ErrorPresenter ErrorPresenter

	// PanicHandler is told about the panics of this call instead of the
	// schema's SchemaConfig.PanicHandler.
	PanicHandler PanicHandler

	// PlanCache, when set, keeps the validated document and plan of the
	// request, so that a later call with the same request and schema skips
	// validation and planning, and parsing too unless the cache normalizes,
	// which parses each request to compute its key. The extensions' parse
	// and validation hooks still run, with the result the cache keeps. A
	// cache may be shared by calls, schemas and ExecutePlan, and is safe for
	// concurrent use. Subscribe uses it as well.
	PlanCache *PlanCache

	// ValidationRules are added to graphql.SpecifiedRules, and all of them
	// validate the document in one walk, so that a document any of them
	// rejects is not executed; without them, only the specified rules apply.
	// No element may be nil. With PlanCache, an entry is reused only by calls
	// that pass the same slice, and the request is not normalized, so that
	// the rules see its literals: define the rules once, and change neither
	// the slice nor its backing array after using it, appending to a shared
	// prefix included, or calls may reuse what other rules validated. A hit
	// does not run the rules again, so with PlanCache a rule must decide from
	// the document and the schema alone, not from state that changes between
	// requests, such as the caller's role. That is for Do: Subscribe runs the
	// rules for each subscription.
	ValidationRules []ValidationRuleFn

	// ParseOptions are passed to the parser for RequestString, for example
	// to limit its tokens and nesting depth. The zero value has no token
	// limit and the default depth limit, parser.DefaultMaxDepth.
	ParseOptions parser.ParseOptions

	// ValidationOptions limit the work of validating RequestString. The zero
	// value has the default limits, and NoValidationLimits removes them.
	ValidationOptions ValidationOptions

	// MaxConcurrency replaces ConcurrencyConfig.MaxPerRequest for this
	// request: a positive value is the limit and a negative one removes it.
	// Zero keeps the schema's.
	MaxConcurrency int

	// WaitForResolvers makes Do return only once every resolver, batch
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
	// one it executes. It works through plans: without PlanCache, Do uses a
	// normalizing plan cache that the ResponseCache owns, and a request
	// larger than the plan cache accepts is not cached.
	ResponseCache *ResponseCache
}

func Do(p Params) *Result {
	// Match resolvers: when no context is given, extension hooks receive
	// Background so context.WithValue in Init and later hooks is safe.
	if p.Context == nil {
		p.Context = context.Background()
	}
	return presentErrors(p.Context, &p.Schema, p.ErrorPresenter, do(p))
}

// do is Do without presenting the errors.
func do(p Params) *Result {
	// Init hooks may change p, but the request is the one Do was given.
	request := p.RequestString
	if len(p.Schema.extensions) == 0 {
		return doRequest(&p, nil, request)
	}

	// run init on the extensions, which may keep the parameters: only then
	// are they copied to the heap
	params := new(Params)
	*params = p
	extErrs := handleExtensionsInits(params)
	if len(extErrs) != 0 {
		return &Result{
			Errors: extErrs,
		}
	}
	return doRequest(params, &params.Schema, request)
}

// doRequest is do after the Init hooks of the extensions. It must not let p
// escape, so that a request without extensions keeps it on the stack. shared
// is &p.Schema when extensions may have kept p, and nil otherwise.
func doRequest(p *Params, shared *Schema, request string) *Result {
	if p.ResponseCache != nil && p.PlanCache == nil {
		p.PlanCache = p.ResponseCache.plans
	}
	if p.PlanCache != nil && p.PlanCache.shouldCache(len(request)) {
		p.RequestString = request
		return doCached(p, shared, p.PlanCache)
	}
	source := source.NewSource(&source.Source{
		Body: []byte(request),
		Name: "GraphQL request",
	})

	extErrs, parseFinishFn := handleExtensionsParseDidStart(p)
	if len(extErrs) != 0 {
		return &Result{
			Errors: extErrs,
		}
	}

	// parse the source
	AST, err := parser.Parse(parser.ParseParams{Source: source, Options: p.ParseOptions})
	if err != nil {
		// run parseFinishFuncs for extensions
		extErrs = parseFinishFn(err)

		// merge the errors from extensions and the original error from parser
		extErrs = append(extErrs, formatKind(err, gqlerrors.KindSyntax))
		return &Result{
			Errors: extErrs,
		}
	}

	// run parseFinish functions for extensions
	extErrs = parseFinishFn(err)
	if len(extErrs) != 0 {
		return &Result{
			Errors: extErrs,
		}
	}

	// notify extensions about the start of the validation
	extErrs, validationFinishFn := handleExtensionsValidationDidStart(p)
	if len(extErrs) != 0 {
		return &Result{
			Errors: extErrs,
		}
	}

	// validate document
	schema := shared
	if schema == nil {
		schema = copySchema(&p.Schema)
	}
	validationResult := validateDocument(schema, AST, withSpecifiedRules(p.ValidationRules), p.ValidationOptions)
	if shared == nil {
		// A rule may have changed the schema it was given.
		p.Schema = *schema
	}

	if !validationResult.IsValid {
		// run validation finish functions for extensions
		extErrs = validationFinishFn(validationResult.Errors)

		// merge the errors from extensions and the original error from parser
		extErrs = append(extErrs, validationResult.Errors...)
		return &Result{
			Errors: extErrs,
		}
	}

	// run the validationFinishFuncs for extensions
	extErrs = validationFinishFn(validationResult.Errors)
	if len(extErrs) != 0 {
		return &Result{
			Errors: extErrs,
		}
	}

	return execute(ExecuteParams{
		Schema:        p.Schema,
		Root:          p.rootValue(),
		AST:           AST,
		OperationName: p.OperationName,
		Args:          p.VariableValues,
		Context:       p.Context,

		PanicHandler:     p.PanicHandler,
		MaxConcurrency:   p.MaxConcurrency,
		WaitForResolvers: p.WaitForResolvers,

		RequestExtensions: p.RequestExtensions,
	})
}

// rootValue is the root value of the request: Root when set, RootObject
// otherwise.
func (p Params) rootValue() interface{} {
	if p.Root != nil {
		return p.Root
	}
	return p.RootObject
}
