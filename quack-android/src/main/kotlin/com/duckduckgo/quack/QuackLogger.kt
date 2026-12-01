package com.duckduckgo.quack

/** Receives server diagnostics, including configuration problems and action failures. Action output is sent separately to clients. */
public fun interface QuackLogger {
  /** Logs [message] and an optional [throwable]. Calls can arrive from different threads, so implementations must be thread-safe. */
  public fun log(level: Level, message: String, throwable: Throwable?)

  /** The severity of a server diagnostic. */
  public enum class Level {
    Info,
    Warn,
    Error,
  }
}
