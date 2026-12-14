# Changelog

All notable changes to this project will be documented in this document.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `quack run` shows each recipe step (action, wait, app open, device shell, and host command) as it starts and finishes, with its duration. This includes failures that the recipe catches. Action logs are indented under their step. When a step's failure ends the recipe, its line is repeated at the end of stderr. On a terminal, unless `NO_COLOR` is set, finished steps are green, failed and canceled steps are yellow, and the repeated line is red. The outcome line on stdout is green when the run succeeds, yellow when it is canceled, and red when it fails.
- The interactive TUI shows each recipe step as one line that updates in place, with a spinner while the step runs. Finished steps are green, caught failures and canceled steps are yellow, and the failure that ends the recipe is red. The run line is green when the run succeeds, yellow when it is canceled, and red when it fails. The run line shows a shorter duration, such as `done · 16.7s`.
- `--output json` writes a `step` event when each recipe step starts and finishes. The `outcome` event has a `step` field when a step's failure ends the recipe.

### Changed

- With `--output json`, recipes no longer write `shell: ...` and `host: ... [cwd: ...]` log events. The `step` events replace them.

### Fixed

- `quack run` canceled actions and recipes that took longer than `--timeout`, which the interactive TUI completes. The timeout now limits only finding the target and preparing the run. A run lasts until it finishes or you press Ctrl-C.

## [0.1.1] - 2026-12-14

### Changed

- `quack init` leaves an existing `config.toml` unchanged when it has `[[recipes]]` entries, and creates `recipes.ts` only when one of them lists it.

## [0.1.0] - 2026-12-08

### Added

First public release. Quack runs debug actions in an Android app from your computer.

- `com.duckduckgo:android-quack` library for debug builds. Implement `QuackAction` and register actions with `QuackServer`.
- Typed action parameters: strings, numbers, booleans, string lists, and enums, with defaults, hints, and host environment bindings.
- `quack` CLI for macOS with a terminal UI and the `list` and `run` commands. It finds devices and apps over adb and honors `ANDROID_SERIAL`.
- TypeScript recipes that combine app actions with host and device operations. `quack init` sets them up in `.quack/`.
- Homebrew formula in the `duckduckgo/android-quack` tap.

[Unreleased]: https://github.com/duckduckgo/android-quack/compare/0.1.1...HEAD
[0.1.1]: https://github.com/duckduckgo/android-quack/releases/tag/0.1.1
[0.1.0]: https://github.com/duckduckgo/android-quack/releases/tag/0.1.0
