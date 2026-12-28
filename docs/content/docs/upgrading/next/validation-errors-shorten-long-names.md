### Validation errors shorten long names

**Who is affected:** clients and tests that compare the messages of validation
errors for names or types of more than 100 characters, or for documents whose
cycles of fragments have paths of more than 10,000 fragment spreads in all.

**What changed:** some errors repeat text of the document for each variable,
field or cycle they are about. Past 100 characters, that text is cut and ends
with `...`:

- the name of the operation in the errors for a variable that is not defined or
  not used, and in those for the root fields of a subscription;
- the name of a variable that is not defined;
- the declared type of a variable in the wrong position, such as a list nested
  in many others;
- the names of the fields that cannot be merged;
- the names in the path of a cycle of fragments.

The errors for cycles list up to 10,000 fragment spreads in a document. An
error whose path does not fit has the message and the location of the spread
that closes the cycle only, as in `Cannot spread fragment "Names" within
itself.` Before, a document of a hundred kilobytes could take gigabytes of
memory to validate.

**How to adjust:** a test that compares one of these messages expects the
shortened text, and one with cycles that long expects fewer names and
locations. Other documents have the same errors as before.
