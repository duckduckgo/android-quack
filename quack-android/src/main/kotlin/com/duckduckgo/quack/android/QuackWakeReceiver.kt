package com.duckduckgo.quack.android

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/**
 * Lets the CLI start the app's process by sending a broadcast. The app starts its server in Application.onCreate, so onReceive needs no
 * additional work. The CLI also discovers Quack-enabled apps by querying receivers registered for this broadcast.
 */
internal class QuackWakeReceiver : BroadcastReceiver() {
  override fun onReceive(context: Context, intent: Intent) = Unit
}
