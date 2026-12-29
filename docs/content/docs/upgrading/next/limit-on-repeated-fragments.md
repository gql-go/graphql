### Operations whose repeated fragments select too much are rejected

**Who is affected:** clients that send operations that spread large fragments in
hundreds of places, each time next to other fields, or that nest fragments which
do. Operations written by hand or by client tools stay far below the limit.

**What changed:** the same selections are planned once, however many places have
them, such as aliases that select only `...BookFields`. Where a fragment is spread
next to other selections, it is planned again with them, and planning stops
once this adds 100,000 fields and fragments to those that the document has, with
`Repeated fragments add more than 100000 fields and fragments to the operation;
it is too costly to plan.` and no `data`. Many directives and long names count as
more. What is below fields of interface and union types is planned during
execution and counted for the whole request; there, it is an error of the field.
Before, fragments were planned again in each place, and an operation of about a
kilobyte could take seconds and gigabytes of memory to plan.

**How to adjust:** split the operation, or spread its fragments in fewer places.
