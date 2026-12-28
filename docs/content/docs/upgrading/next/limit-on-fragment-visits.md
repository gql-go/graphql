### Documents whose operations visit fragments too many times are rejected

**Who is affected:** clients that send documents with many operations that
reach the same fragments, with variables in them, such as hundreds of
operations that each reach a thousand fragments; and rules of the application
that call `RecursiveVariableUsages` on such documents, or
`RecursivelyReferencedFragments` on documents of many operations that reach the
same fragments, with or without variables.

**What changed:** validation counts the fragments that each operation reaches
and that lead to a variable, with the fragments they spread, the variables they
use and one more for each 100 characters of the names of these variables. It
also counts the fragments that `RecursivelyReferencedFragments` lists for a rule
of the application, with their spreads and the names in them. It rejects the document past 1,000,000 in all, with
`Validating the operations of the document visits its fragments more than
1000000 times; it is too costly to validate.` Before, it had no limit, and a
document of a few hundred kilobytes could take seconds to validate. A document
of one operation is not limited.

**How to adjust:** send the operation that runs with the fragments it uses,
instead of every operation of the application. For documents from trusted
sources, set `ValidationOptions.MaxFragmentVisits` to a higher limit, or to a
negative value to remove it.
