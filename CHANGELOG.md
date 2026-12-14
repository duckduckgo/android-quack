# Changelog

All notable changes to this project will be documented in this document.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- `quack init` no longer adds a catch-all `recipes.ts` entry to `config.toml` when an existing `[[recipes]]` entry already references `recipes.ts` for any app.

## [0.1.0] - 2026-12-08

### Added

First public release. Quack runs debug actions in an Android app from your computer.

- `com.duckduckgo:android-quack` library for debug builds. Implement `QuackAction` and register actions with `QuackServer`.
- Typed action parameters: strings, numbers, booleans, string lists, and enums, with defaults, hints, and host environment bindings.
- `quack` CLI for macOS with a terminal UI and the `list` and `run` commands. It finds devices and apps over adb and honors `ANDROID_SERIAL`.
- TypeScript recipes that combine app actions with host and device operations. `quack init` sets them up in `.quack/`.
- Homebrew formula in the `duckduckgo/android-quack` tap.

[Unreleased]: https://github.com/duckduckgo/android-quack/compare/0.1.0...HEAD
[0.1.0]: https://github.com/duckduckgo/android-quack/releases/tag/0.1.0
