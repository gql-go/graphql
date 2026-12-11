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
3. **Usage patterns that must keep working.** Production code depends on
   these; a change near one needs a test that pins it: the exported fields
   `Object.PrivateName` and `Object.PrivateDescription`;
   `Object.AddFieldConfig` called from `init()` on an object whose `Fields` is
   a `graphql.Fields` map; `Schema.AppendType` after `NewSchema`; the default
   root `Source`, `map[string]interface{}{}`; `DefaultResolveFn` resolving
   struct fields by their `json` tag; `ResolveParams` and `ResolveInfo` as
   plain structs callers build and modify; panics in resolvers and in scalar
   `Serialize`/`ParseLiteral` recovered as field errors; the packages
   `language/{parser,source,ast,kinds,visitor,printer}`; `ValidateDocument`,
   `SpecifiedRules` and `ValidationContext`; `Execute` with a parsed
   `ExecuteParams.AST`; `gqlerrors.FormattedError` with mutable `Message` and
   `Locations`, `FormatErrors` and `NewError`.
4. **Fix or opt-in.** A fix of a panic, race, hang, nondeterministic result,
   output that is not valid GraphQL for its type, or behaviour that contradicts
   the GraphQL specification and graphql-js with no valid use changes the
   default. A change to behaviour that is valid and that code may depend on
   must be opt-in, with the default unchanged, unless a decision recorded in
   issue #233 changes it. A security fix may change the default.
5. **Upgrading guide.** Any behaviour change that working code can observe, a
   fix included, needs an entry in `docs/content/docs/upgrading/next.md` in the
   same pull request: flag it when missing. An opt-in feature, which changes
   nothing until it is enabled, is documented in the guide of its topic
   instead, marked with the version that introduces it. A fix that no working
   code can observe, such as one for a panic or a slow path, needs neither.
6. **Inherited tests.** Tests inherited from upstream are not modified to make
   a change pass; new behaviour gets new tests. New cases may be added to an
   inherited table when every existing case stays as it is. The exception is
   a test asserting behaviour the specification has since changed, when
   graphql-js made the same change and the pull request names the test, the
   specification change and the graphql-js reference. Every feature and fix
   has a test, error paths included.
7. **Specification.** Compare behaviour with the GraphQL specification and
   graphql-js.
8. **Comments.** Doc comments on new exported symbols start with the name and
   state the contract. Flag comments that narrate the code, record history, or
   run longer than a few lines.
9. **Scope and simplicity.** Every changed line traces to the stated task:
   flag reformatted, renamed or reordered neighbouring code, rewritten
   existing comments, speculative abstraction and error handling for
   impossible states.
10. **go.mod.** Flag a change to the `go` directive or a new `toolchain`
    line.

Every finding gives the file and line, the defect and a concrete failure
scenario. Style preferences with no rule behind them are not findings.
