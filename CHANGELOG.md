# Changelog

All notable changes to this project will be documented in this document.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.3] - 2026-12-15

### Changed

- Help is shorter and lists only the options each command uses.
- Errors, failed runs and failed recipe steps show their code, as in `error[no_devices]: no devices found`.

### Removed

- `quack actions`. Use `quack list --kind action`.

### Fixed

- `quack run` names a missing action or recipe correctly without `--kind`.
- Option errors honor `--output json`.

## [0.1.2] - 2026-12-14

### Added

- `quack run` and the terminal UI show each recipe step as it runs, in color.
- `--output json` writes `step` events.
- `--run-timeout` limits how long `quack run` lasts. `0` turns off either timeout.

### Changed

- `--output json` renames the outcome's `remote` field to `request` and no longer writes `shell:` and `host:` logs.
- The outcome line is shorter and the same in `quack run` and the terminal UI.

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

[Unreleased]: https://github.com/duckduckgo/android-quack/compare/0.1.3...HEAD
[0.1.3]: https://github.com/duckduckgo/android-quack/releases/tag/0.1.3
[0.1.2]: https://github.com/duckduckgo/android-quack/releases/tag/0.1.2
[0.1.1]: https://github.com/duckduckgo/android-quack/releases/tag/0.1.1
[0.1.0]: https://github.com/duckduckgo/android-quack/releases/tag/0.1.0
