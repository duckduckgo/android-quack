# Quack CLI

Develop the Go CLI, TUI, and recipe runtime here on trunk. Coordinate Kotlin changes when the protocol changes.

## Before changing the CLI

1. Read [the design](../docs/redesign/design.md) and [glossary](../GLOSSARY.md).
2. Find the current milestone in [the roadmap](../docs/redesign/milestones.md). Implement its scope and necessary foundations; record later decisions at their designated milestone.
3. Check [the feature inventory](../docs/redesign/features.md) for existing behavior affected by the change. Preserve capabilities or record the agreed replacement.

For package moves, new dependencies, or interface changes, follow the design's
[Go package ownership](../docs/redesign/design.md#go-package-ownership) guidance.
It defines dependency direction, interface placement, and file organization.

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

- Before implementing behavior or changing tests, fixtures, or helpers, read [the testing rules](../docs/redesign/testing.md).
- For Go, Kotlin, Python, or TypeScript source, Kotlin build scripts, or changes to prose, help, or comments, read [the writing rules](../docs/redesign/writing.md).
- Update the authoritative contract and affected examples with behavioral changes. Keep future design in the roadmap, current behavior in user-facing documentation, and vocabulary in the glossary.
- Finish a milestone when its acceptance criteria pass. Update its status and relevant feature rows; list unresolved questions.

## Build and test

From `quack-cli/`, run `go build ./...` and `go test ./...`. Recipe tests use the embedded Goja runtime. TypeScript bundles are compiled with the esbuild Go API; no Python or Node.js runtime is required.
