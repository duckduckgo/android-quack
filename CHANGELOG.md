# Changelog

All notable changes to this project will be documented in this document.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `quack run` and the terminal UI show each recipe step as it starts and finishes, including failures the recipe catches.
- Run output is colored: green for success, yellow for warnings, red for errors. `NO_COLOR` turns it off.
- `--output json` writes `step` events, and the `outcome` names the step whose failure ended the recipe.
- `quack run --run-timeout` limits how long a run lasts, 5m by default.
- `--timeout 0` and `--run-timeout 0` remove the limit.

### Changed

- `--output json` no longer writes `shell:` and `host:` log events for recipes.
- `--output json` renames the outcome's `remote` field to `request`, with values `not_sent`, `unanswered` and `answered`.
- `quack run` and the terminal UI end with the same outcome line, which says `done` when there is no message and notes when the app may have run the action.

### Fixed

- `quack run` no longer cancels runs that take longer than `--timeout`.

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
