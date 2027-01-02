---
title: OpenTelemetry
description: "Trace and measure a GraphQL server in Go with OpenTelemetry: spans for operations, batches and fields, metrics by error type, and what is recorded of each request."
url: /docs/execution/opentelemetry/
weight: 2
next: /docs/language-tools
---

[`github.com/gql-go/otelgql`](https://pkg.go.dev/github.com/gql-go/otelgql)
records [OpenTelemetry](https://opentelemetry.io/) traces and metrics of a
schema. It is a module of its own, so that the library does not depend on
OpenTelemetry, and it is an [extension]({{< relref "../execution/extensions" >}}): nothing in
the resolvers changes. It needs `v0.21.0` of the library.

```sh
go get github.com/gql-go/otelgql
```

This page shows what it records, with a server that answers two requests; the
[complete program](#complete-program) is at the end.

## Adding it to a schema

Create the extension and give it to the schema:

```go
schema, err := graphql.NewSchema(graphql.SchemaConfig{
	Query:      queryType,
	Extensions: []graphql.Extension{otelgql.New()},
})
```

`otelgql.New` uses the global tracer and meter providers, those that
`otel.SetTracerProvider` and `otel.SetMeterProvider` set. To use others, pass
`otelgql.WithTracerProvider` and `otelgql.WithMeterProvider`. One extension
serves every request, and several schemas may share it.

The spans of a request join the trace of its context, so give each request the
context of its HTTP request, where the instrumentation of the HTTP server put
its span. [`gql-go/handler`]({{< relref "serving-over-http" >}}) does
it; with `graphql.Do`, set `Params.Context`:

```go
result := graphql.Do(graphql.Params{
	Schema:        schema,
	RequestString: query,
	Context:       r.Context(),
})
```

## A trace

The program serves a list of books whose authors come from a
[loader]({{< relref "../resolvers/loaders" >}}), behind an HTTP server
instrumented with `otelhttp`. For
`query Catalogue { books(first: 3) { title author } }` it records:

```text
POST [server]
  query [internal] graphql.operation.type="query" graphql.operation.name="Catalogue" graphql.processing.type="request" graphql.document="query Catalogue {\n  books(first: 0) {\n    title\n    author\n  }\n}"
    GraphQL DataLoader Batch authors [internal] graphql.processing.type="dataloader_batch" graphql.dataloader.batch.size="2" graphql.dataloader.name="authors"
```

The first span is that of the HTTP server. Below it is the span of the
operation, named after its type, and below that the one fetch of the loader for
the three books, with the number of keys it received. The fetch function gets a
context with that span, so the span of a database client that it calls is its
child, and the trace shows where the time went.

| Span | Name | When |
|------|------|------|
| Operation | `query`, `mutation` or `subscription`; `GraphQL Operation` when the document is not valid or has no operation to run | Each request |
| Batch | `GraphQL Batch Book.reviews` | Each call of a [batch resolver]({{< relref "../resolvers/batch-resolvers" >}}) |
| Loader | `GraphQL DataLoader Batch authors` | Each fetch of a loader, named with its `LoaderConfig.Name` |
| Subscription event | `GraphQL Subscription Event` | Each event of a [subscription]({{< relref "../execution/subscriptions" >}}) |
| Field | `Book.author` | Only with [`WithFieldSpans`](#fields) |
| Parsing, validation | `GraphQL Document Parsing`, `GraphQL Document Validation` | Only with [`WithPhases`](#stages) |

Every span says what it is in `graphql.processing.type`. The names follow the
[semantic conventions for GraphQL](https://opentelemetry.io/docs/specs/semconv/graphql/graphql-spans/)
of OpenTelemetry, which are in development, and their draft where the released
text has no name; those that neither has, such as the ones of batch resolvers,
may change in a minor release.

Give each loader a name. Without one, its span is `GraphQL DataLoader Batch`
and its metrics cannot tell it from another.

## Errors

The second request, `{ books { isbn } }`, asks for a field that the type does
not have:

```text
POST [server]
  GraphQL Operation [internal] graphql.processing.type="request" graphql.document="query {\n  books {\n    isbn\n  }\n}" error.type="validation" graphql.error.count="1" event graphql.error{error.type=validation,graphql.error.rule=FieldsOnCorrectTypeRule}
```

A span with errors has the status `Error` and an `error.type`, which is the
[kind]({{< relref "../execution/errors" >}}) of the error:

| `error.type` | The request |
|--------------|-------------|
| `syntax` | does not parse |
| `validation` | breaks a validation rule |
| `operation` | has no operation to run, such as for an unknown `operationName` |
| `variables` | has a variable that does not fit its type |
| `resolver` | had an error returned by a resolver, a batch resolver or a loader |
| `panic` | had a panic in the application's code |
| `execution` | had an error raised by the library, such as a null in a non-null field |
| `context` | had its context ended |
| `_OTHER` | had an error of no known kind, such as one of another extension |

A response with errors of several kinds has the first of them in this order:
`panic`, `context`, then the others as listed. A data response with one failed
field is an error too, with the data it has.

The span of an operation also has the number of errors in
`graphql.error.count`, and an event for each of the first ten, with its
`error.type`, the name of its field or of the validation rule that reported it.
The messages are not recorded unless you ask for them, with
[`WithErrorMessages`](#what-a-client-sent).

## Metrics

The same requests leave these data points, shown with their attributes:

```text
graphql.batch.duration{graphql.batch.kind=loader,graphql.batch.name=authors} count=1
graphql.batch.size{graphql.batch.kind=loader,graphql.batch.name=authors} count=1 sum=2
graphql.server.request.active{graphql.operation.type=query} value=0
graphql.server.request.duration{error.type=validation} count=1
graphql.server.request.duration{graphql.operation.type=query} count=1
graphql.server.response.error_count{} count=1 sum=1
```

| Metric | Instrument | Attributes |
|--------|------------|------------|
| `graphql.server.request.duration` | histogram, seconds | `graphql.operation.type`, `error.type` |
| `graphql.server.request.active` | up-down counter | `graphql.operation.type` |
| `graphql.server.response.error_count` | histogram of the responses with errors | `graphql.operation.type` |
| `graphql.server.subscription.event.duration` | histogram, seconds | `graphql.operation.type`, `error.type` |
| `graphql.batch.duration` | histogram, seconds | `graphql.batch.kind`, `graphql.batch.name`, `error.type` |
| `graphql.batch.size` | histogram of calls or keys | `graphql.batch.kind`, `graphql.batch.name` |
| `graphql.server.processing.duration` | histogram, seconds, with [`WithPhases`](#stages) | `graphql.processing.type`, `graphql.plan.cached`, `error.type` |

The count of a histogram is the number of requests or batches, so one metric
answers several questions:

- **How many requests fail, and why**: the count of
  `graphql.server.request.duration` by `error.type`, against the total. A
  request without errors has no `error.type`.
- **How slow the server is**: a percentile of the same metric, by operation type.
- **Whether batching works**: `graphql.batch.size` by `graphql.batch.name`. A
  loader whose batches have one key is called once for each item.
- **Which batch is slow**: `graphql.batch.duration` by `graphql.batch.name`.

The metrics include the requests that are not sampled, and none of their
attributes comes from a client unless you [ask for it](#the-operation-name).

## Options

Everything below is off unless the option is given.

### The operation name

A client chooses the name of its operation, so by default the name is only an
attribute of the span, `graphql.operation.name`. Two options use it more
widely, for servers that know their operations, such as those that accept only
persisted queries:

```go
otelgql.New(
	otelgql.WithOperationNameInSpanName(), // spans named "query Catalogue"
	otelgql.WithOperationNameInMetrics(),  // graphql.operation.name in the metrics
)
```

With clients that send any name, each one is a new span name and a new series
of every metric that has it: the durations of requests and of subscription
events, and the error count.

### Fields

`WithFieldSpans` adds a span for each field that a filter selects. A nil filter
selects the fields to which you gave a `Resolve` function, and leaves out those
that only read a value: the default resolver, the fields that
[`ObjectOf`]({{< relref "../go-type-mapping/objects-from-structs" >}}) derives
and those of introspection.

```go
otelgql.New(otelgql.WithFieldSpans(nil), otelgql.WithPhases())
```

```text
POST [server]
  query [internal] graphql.operation.type="query" graphql.operation.name="Catalogue" graphql.processing.type="request"
    GraphQL Document Parsing [internal] graphql.processing.type="parse"
    GraphQL Document Validation [internal] graphql.processing.type="validate"
    Query.books [internal] graphql.processing.type="resolve" graphql.field.name="books" graphql.field.parent_type="Query" graphql.field.schema_coordinate="Query.books"
      Book.author [internal] graphql.processing.type="resolve" graphql.field.name="author" graphql.field.parent_type="Book" graphql.field.schema_coordinate="Book.author"
        GraphQL DataLoader Batch authors [internal] graphql.processing.type="dataloader_batch" graphql.dataloader.batch.size="2" graphql.dataloader.name="authors"
      Book.author [internal] graphql.processing.type="resolve" graphql.field.name="author" graphql.field.parent_type="Book" graphql.field.schema_coordinate="Book.author"
      Book.author [internal] graphql.processing.type="resolve" graphql.field.name="author" graphql.field.parent_type="Book" graphql.field.schema_coordinate="Book.author"
```

`Book.title` has no span, since it has no resolver. `Book.author` has one for
each book: a field below a list has a span for each item, so a list of a
thousand items makes a thousand spans for each field selected below it. The
fetch of the loader is below the first of them, the one whose `Load` started
the batch. Keep the number of spans in hand with a filter of your own, or with
a limit on the depth:

```go
otelgql.New(
	// Only the fields marked in the schema.
	otelgql.WithFieldSpans(func(info *graphql.ResolveInfo) bool {
		traced, _ := info.FieldMetadata().Get(tracedKey)
		return traced == true
	}),
	// And only in the first two levels of the result.
	otelgql.WithFieldDepth(2),
)
```

The filter runs for every field of a sampled request, concurrently for
[concurrent resolvers]({{< relref "../resolvers/concurrent-resolvers" >}}), and
must not change the `ResolveInfo`. The items of a list are at the level of the
list.

### Stages

`WithPhases` records the parsing and the validation of each document as spans
below that of the operation, as in the trace above, and the duration of each
stage in `graphql.server.processing.duration`, by `graphql.processing.type`:
`parse`, `validate` and `execute`. With a plan from a
[plan cache]({{< relref "../execution/query-plans" >}}), the first two take almost no time
and are marked with `graphql.plan.cached`, so that they can be told from the
requests that were validated.

The execution is timed between the hooks of this extension, so it includes the
start hooks of the extensions registered after it and the finish functions of
those registered before it.

### What a client sent

Of what a client chooses, the spans have by default only the name of its
operation, in `graphql.operation.name`. The rest is recorded when an option
asks for it:

| Option | Records | Which may hold |
|--------|---------|----------------|
| `WithDocument(nil)` | `graphql.document`: the text of the request with its numbers, strings, lists and input objects replaced | names, aliases, enum values and booleans |
| `WithDocument(fn)` | `graphql.document`: what `fn` returns for the text as sent | anything in the text |
| `WithDocumentHash()` | `graphql.document.hash`: the SHA-256 of the text as sent | nothing readable |
| `WithOperationSignature()` | `graphql.operation.signature`: a text that is the same for the requests of one operation | names, enum values and booleans |
| `WithErrorMessages()` | the messages of errors, in events and in span status | values of variables and of resolvers |
| `WithFieldPaths()` | `graphql.field.path`, such as `books[0].author`, in field spans and error events | aliases |

`WithDocument(nil)` prints the document as
[`graphql.RedactLiterals`]({{< relref "/docs/language-tools#redacted-text-and-signatures" >}})
does: each number is `0`, each string `""`, each list `[]` and each input
object `{}`, as in the trace above, where `first: 3` is `first: 0`. Enum values
and booleans stay. The signature is that of `graphql.OperationSignature`:
requests that differ only in those values, in aliases, in order or in layout
have the same one, which makes it the attribute to group traces by. The hash is
the one that persisted queries use.

No option records the values of variables. The message of an error may quote
one, though: that of an invalid variable does, which is why messages are an
option.

The redacted text and the signature come from parsing the text again, for
recorded spans only, which is most of what these options cost.

### Attributes of your own

`WithOperationAttributes` adds attributes to the span of each operation, such
as the tenant or the client that the application keeps in the context:

```go
otelgql.New(otelgql.WithOperationAttributes(
	func(ctx context.Context, operation graphql.OperationInfo) []attribute.KeyValue {
		return []attribute.KeyValue{attribute.String("app.tenant", tenantOf(ctx))}
	},
))
```

It is called only for the requests whose span is recorded. The attributes go to
the span and not to the metrics, where each value would be a new series, and
the keys that the instrumentation sets keep their values.

### The kind of the span

The span of an operation is `INTERNAL`, so that the span of the HTTP server
around it stays the only `SERVER` one of the request; some backends count two
nested `SERVER` spans as two requests. When nothing else records the request,
such as in a server without HTTP instrumentation, make it the server span:

```go
otelgql.New(otelgql.WithSpanKind(trace.SpanKindServer))
```

## Sampling and cost

A request whose span is not recorded costs little: the extension asks the
library to skip its field hooks for that request, and builds no attributes for
spans.
The metrics are recorded all the same.

Measured for a request with a cached plan and one batch, the extension adds
about 40 allocations to the 68 of the request, 20 of which are the hooks in the
library itself. Field spans and the document options add to that only for the
requests whose span is recorded. `WithPhases` adds its spans for those, and
the duration of each stage for every request.

A sampler sees the name and the attributes of the span of an operation, so it
can decide by operation type. Of the spans of batches it sees only the name:
their attributes are set once the span is known to be recorded.

## Sending to a collector

The program on this page keeps what it records in memory, to print it. A server
exports it instead, here with OTLP over HTTP to a collector on the same host.
Traces and metrics each have a provider and an exporter:

```go
exporter, err := otlptracehttp.New(ctx,
	otlptracehttp.WithEndpoint("localhost:4318"),
	otlptracehttp.WithInsecure(),
)
if err != nil {
	log.Fatal(err)
}
// The same resource for both, so that they have one service name.
service := resource.NewSchemaless(semconv.ServiceName("books"))
provider := sdktrace.NewTracerProvider(
	sdktrace.WithBatcher(exporter),
	sdktrace.WithResource(service),
)
defer provider.Shutdown(ctx)
otel.SetTracerProvider(provider)

metrics, err := otlpmetrichttp.New(ctx,
	otlpmetrichttp.WithEndpoint("localhost:4318"),
	otlpmetrichttp.WithInsecure(),
)
if err != nil {
	log.Fatal(err)
}
meterProvider := sdkmetric.NewMeterProvider(
	sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metrics)),
	sdkmetric.WithResource(service),
)
defer meterProvider.Shutdown(ctx)
otel.SetMeterProvider(meterProvider)

// With no providers given, the extension uses the global ones set above.
schema, err := newSchema(otelgql.New())
```

## Subscriptions and Execute

- Each event of a subscription has a span, `GraphQL Subscription Event`, in a
  trace of its own, with a link to the span of the context that `Subscribe`
  received: a subscription may last for days, and one trace for all of it
  would never end. The start of a subscription is not recorded.
- `graphql.Execute` and `ExecutePlan` run a parsed document, so their requests
  have no parsing or validation stage, and their duration starts with the
  execution.

## Complete program

{{% details title="main.go" closed="true" %}}

```go
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"

	"github.com/gql-go/graphql"
	"github.com/gql-go/handler"
	"github.com/gql-go/otelgql"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// Book is a book in the catalogue.
type Book struct {
	Title    string `json:"title"`
	AuthorID int    `json:"-"`
}

var books = []Book{
	{Title: "A Wizard of Earthsea", AuthorID: 1},
	{Title: "The Left Hand of Darkness", AuthorID: 1},
	{Title: "Kindred", AuthorID: 2},
}

var authorNames = map[int]string{1: "Ursula K. Le Guin", 2: "Octavia E. Butler"}

// authors loads the names of the authors of one request together. Its name is
// what the instrumentation calls its spans and metrics.
var authors = graphql.NewLoaderWithConfig(func(ctx context.Context, ids []int) []graphql.LoaderResult[string] {
	// A database client instrumented with OpenTelemetry would start its span
	// from ctx, as a child of the span of this fetch.
	out := make([]graphql.LoaderResult[string], len(ids))
	for i, id := range ids {
		out[i].Value = authorNames[id]
	}
	return out
}, graphql.LoaderConfig{Name: "authors"})

func newSchema(extension graphql.Extension) (graphql.Schema, error) {
	bookType := graphql.NewObject(graphql.ObjectConfig{
		Name: "Book",
		Fields: graphql.Fields{
			"title": &graphql.Field{Type: graphql.String},
			"author": &graphql.Field{
				Type: graphql.String,
				Resolve: func(p graphql.ResolveParams) (interface{}, error) {
					return authors.Load(p, p.Source.(Book).AuthorID)
				},
			},
		},
	})
	return graphql.NewSchema(graphql.SchemaConfig{
		Query: graphql.NewObject(graphql.ObjectConfig{
			Name: "Query",
			Fields: graphql.Fields{
				"books": &graphql.Field{
					Type: graphql.NewList(bookType),
					Args: graphql.FieldConfigArgument{"first": &graphql.ArgumentConfig{Type: graphql.Int}},
					Resolve: func(p graphql.ResolveParams) (interface{}, error) {
						if first, ok := p.Args["first"].(int); ok && first >= 0 && first < len(books) {
							return books[:first], nil
						}
						return books, nil
					},
				},
			},
		}),
		Extensions: []graphql.Extension{extension},
	})
}

func main() {
	// The spans and metrics are kept in memory, to print them below. A server
	// exports them instead: see "Sending to a collector".
	spans := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	reader := sdkmetric.NewManualReader()
	meterProvider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

	schema, err := newSchema(otelgql.New(
		otelgql.WithTracerProvider(tracerProvider),
		otelgql.WithMeterProvider(meterProvider),
		otelgql.WithDocument(nil),
	))
	if err != nil {
		log.Fatal(err)
	}

	// The handler runs each request with the context of its HTTP request, where
	// otelhttp put the span of the server, so the GraphQL spans are its children.
	server := httptest.NewServer(otelhttp.NewHandler(
		handler.New(&handler.Config{Schema: &schema}),
		"POST /graphql",
		otelhttp.WithTracerProvider(tracerProvider),
		otelhttp.WithMeterProvider(meterProvider),
	))
	defer server.Close()

	for _, query := range []string{
		`{"query": "query Catalogue { books(first: 3) { title author } }"}`,
		`{"query": "{ books { isbn } }"}`,
	} {
		response, err := http.Post(server.URL, "application/json", strings.NewReader(query))
		if err != nil {
			log.Fatal(err)
		}
		response.Body.Close()
	}

	printSpans(spans.Ended())
	printMetrics(reader)
}

// printSpans prints each trace as a tree, with the attributes of the GraphQL
// spans.
func printSpans(ended []sdktrace.ReadOnlySpan) {
	children := map[trace.SpanID][]sdktrace.ReadOnlySpan{}
	for _, span := range ended {
		children[span.Parent().SpanID()] = append(children[span.Parent().SpanID()], span)
	}
	var print func(span sdktrace.ReadOnlySpan, depth int)
	print = func(span sdktrace.ReadOnlySpan, depth int) {
		fmt.Printf("%s%s [%s]", strings.Repeat("  ", depth), span.Name(), span.SpanKind())
		if span.InstrumentationScope().Name == otelgql.ScopeName {
			for _, kv := range span.Attributes() {
				fmt.Printf(" %s=%q", kv.Key, kv.Value.String())
			}
			for _, event := range span.Events() {
				set := attribute.NewSet(event.Attributes...)
				fmt.Printf(" event %s{%s}", event.Name, set.Encoded(attribute.DefaultEncoder()))
			}
		}
		fmt.Println()
		for _, child := range children[span.SpanContext().SpanID()] {
			print(child, depth+1)
		}
	}
	for _, root := range children[trace.SpanID{}] {
		print(root, 0)
	}
}

// printMetrics prints the data points of the GraphQL metrics.
func printMetrics(reader *sdkmetric.ManualReader) {
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		log.Fatal(err)
	}
	var lines []string
	for _, scope := range data.ScopeMetrics {
		if scope.Scope.Name != otelgql.ScopeName {
			continue
		}
		for _, m := range scope.Metrics {
			switch points := m.Data.(type) {
			case metricdata.Histogram[float64]:
				for _, p := range points.DataPoints {
					lines = append(lines, fmt.Sprintf("%s{%s} count=%d", m.Name, p.Attributes.Encoded(attribute.DefaultEncoder()), p.Count))
				}
			case metricdata.Histogram[int64]:
				for _, p := range points.DataPoints {
					lines = append(lines, fmt.Sprintf("%s{%s} count=%d sum=%d", m.Name, p.Attributes.Encoded(attribute.DefaultEncoder()), p.Count, p.Sum))
				}
			case metricdata.Sum[int64]:
				for _, p := range points.DataPoints {
					lines = append(lines, fmt.Sprintf("%s{%s} value=%d", m.Name, p.Attributes.Encoded(attribute.DefaultEncoder()), p.Value))
				}
			}
		}
	}
	sort.Strings(lines)
	fmt.Println(strings.Join(lines, "\n"))
}
```

{{% /details %}}

Running it prints the two traces and the metrics shown above:

```text
POST [server]
  query [internal] graphql.operation.type="query" graphql.operation.name="Catalogue" graphql.processing.type="request" graphql.document="query Catalogue {\n  books(first: 0) {\n    title\n    author\n  }\n}"
    GraphQL DataLoader Batch authors [internal] graphql.processing.type="dataloader_batch" graphql.dataloader.batch.size="2" graphql.dataloader.name="authors"
POST [server]
  GraphQL Operation [internal] graphql.processing.type="request" graphql.document="query {\n  books {\n    isbn\n  }\n}" error.type="validation" graphql.error.count="1" event graphql.error{error.type=validation,graphql.error.rule=FieldsOnCorrectTypeRule}
graphql.batch.duration{graphql.batch.kind=loader,graphql.batch.name=authors} count=1
graphql.batch.size{graphql.batch.kind=loader,graphql.batch.name=authors} count=1 sum=2
graphql.server.request.active{graphql.operation.type=query} value=0
graphql.server.request.duration{error.type=validation} count=1
graphql.server.request.duration{graphql.operation.type=query} count=1
graphql.server.response.error_count{} count=1 sum=1
```
