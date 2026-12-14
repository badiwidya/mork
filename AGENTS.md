# AGENTS.md

## Development

- Keep `cmd/` limited to CLI entry points and wiring. Put application
  logic in `internal/`.
- Fix lint findings at their source. Get explicit approval before adding
  a `//nolint` directive and specify the exact linter and reason.
- Prefer clear names and simple control flow over explanatory comments.
  Avoid comments that restate the code and commented-out code.
- Use comments to explain non-obvious constraints, invariants, and
  terminal or protocol quirks.
- In `internal/`, skip boilerplate doc comments, even for exported names.
  Document contracts that callers cannot infer from the signature.

## Testing

- Test observable behavior through public interfaces. Prefer the reading
  session as the primary boundary for reader behavior.
- Use `t.Parallel()` for independent tests.
- During refactors, preserve existing test scenarios and expected
  outcomes. Adapt test setup and calls only when necessary to accommodate
  structural changes.
- Never delete, skip, or weaken tests to make a change pass. Investigate
  failures and fix the underlying cause.

## Verification

- Run targeted tests while iterating.
- Run `make fmt` after modifying Go files.
- Run `make check` from the repository root before completing code changes.
- Inspect the affected output in a terminal when changing visual presentation.
- Report any verification you could not perform and why.
