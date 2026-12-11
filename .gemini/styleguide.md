# Review guide for gql-go/graphql

The rules of this repository are in `AGENTS.md`; its "Review checklist"
section lists what a review checks. In short, most severe first:

1. **Correctness.** Real defects with a concrete failing input: nil
   dereferences, ignored errors, data races on shared state (plan cache, type
   maps, enum lookups), panics that escape instead of becoming field errors,
   output that is not valid GraphQL for its type, results that change between
   runs.
2. **Compatibility with graphql-go/graphql v0.8.1.** Code written against it
   must keep compiling and, where its behaviour was correct, behaving the same
   way. Flag a removed or changed exported symbol, and a field that makes a
   comparable struct non-comparable.
3. **Fix or opt-in.** A fix of a panic, race, hang, nondeterministic result,
   output that is not valid GraphQL for its type, or behaviour that contradicts
   the GraphQL specification and graphql-js with no valid use changes the
   default. A change to behaviour that is valid and that code may depend on
   must be opt-in, with the default unchanged.
4. **Upgrading guide.** Any behaviour change that working code can observe, a
   fix included, needs an entry in `docs/content/docs/upgrading/next.md` in the
   same pull request: flag it when missing.
5. **Inherited tests.** Tests inherited from upstream are not modified to make
   a change pass; new behaviour gets new tests. Every feature and fix has a
   test, error paths included.
6. **Specification.** Compare behaviour with the GraphQL specification and
   graphql-js.
7. **Comments.** Doc comments on new exported symbols start with the name and
   state the contract. Flag comments that narrate the code, record history, or
   run longer than a few lines.
8. **go.mod.** Flag a change to the `go` directive or a new `toolchain` line.

Every finding gives the file and line, the defect and a concrete failure
scenario. Style preferences with no rule behind them are not findings.
