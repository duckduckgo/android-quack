package com.duckduckgo.quack.android

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update

/**
 * Tracks active requests so the foreground service can stop when no requests remain. The CLI starts QuackService for long-running calls to
 * keep Android from freezing the app in the background.
 */
internal class KeepAlive {
  private val calls = MutableStateFlow(0)

  suspend fun <T> hold(block: suspend () -> T): T {
    calls.update { it + 1 }
    try {
      return block()
    } finally {
      calls.update { it - 1 }
    }
  }

  // Observing zero does not prevent another request from acquiring a lease afterward.
  suspend fun awaitIdle() {
    calls.first { it == 0 }
  }

  companion object {
    // Android creates QuackService, so it cannot get the server's instance through a constructor.
    val Shared = KeepAlive()
  }
}
