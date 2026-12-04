# Quack CLI

Develop the Go CLI, TUI, and recipe runtime here on trunk. Coordinate Kotlin changes when the protocol changes.

## Design rules

- Construct trusted domain values through validation. Keep incomplete input distinct from a prepared invocation. Define behavior for values created without constructors and enforce validity at the owning interface.
- Give each rule one owner. Shared modules own argument resolution, preparation, catalog lookup, and execution policy. Adapters translate input and present outcomes.
- Keep domain code independent of CLI, TUI, ADB, filesystems, process execution, and JavaScript runtimes. Pass environmental facts into it as values.
- Distinguish syntax from meaning. Text inputs and structured inputs must converge on the same domain values and problems.
- Execute prepared invocations only. Interactive input collection happens before execution.
- Preserve full-range action long parameters through native bigints and raw JSON during forwarding in Go. Recipe bigints remain exact. Preserve explicit empty values and absence.
- Keep recipes sequential. State resource and cancellation ownership at the interface that controls it.
- Design deep modules: substantial behavior behind small interfaces. Add interfaces where behavior actually varies; avoid speculative frameworks and pass-through layers.
- Treat validated values as immutable to callers. Copy or encapsulate mutable collections where callers could otherwise invalidate them.

## Tests and documentation

- Update the authoritative contract and affected examples with behavioral changes. Keep current behavior in user-facing documentation.

## Build and test

From `quack-cli/`, run `go build ./...`, `go test ./...`, and `golangci-lint run`. Recipe tests use the embedded Goja runtime. TypeScript bundles are compiled with the esbuild Go API; no Python or Node.js runtime is required.
