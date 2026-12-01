package com.duckduckgo.quack.android

import android.app.Application
import android.content.Context
import android.net.LocalServerSocket
import android.net.LocalSocket
import android.os.Process
import android.system.Os
import android.system.OsConstants
import com.duckduckgo.quack.ActionProblem
import com.duckduckgo.quack.Codec
import com.duckduckgo.quack.Endpoint
import com.duckduckgo.quack.Frame
import com.duckduckgo.quack.QuackAction
import com.duckduckgo.quack.QuackLogger
import com.duckduckgo.quack.QuackLogger.Level
import com.duckduckgo.quack.checkActions
import java.io.IOException
import java.util.concurrent.CountDownLatch
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.DelicateCoroutinesApi
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch

/**
 * Serves the app's actions over a local socket to clients with Android's `DUMP` permission.
 *
 * Create a server with [Builder] and call [start] from `Application.onCreate`. The CLI can then start the app in the background and
 * discover its actions. Only the app's main process serves requests. Each connection handles one request, and action calls can overlap.
 *
 * [start] and [stop] are safe to call from any thread, concurrently, and repeatedly. Actions and their dependencies must support the
 * concurrency allowed by their configured dispatcher. A failed connection does not cancel other connections.
 *
 * The CLI starts a foreground service for long-running calls to keep a background app running. Override the resources
 * `com_duckduckgo_quack_notification_channel_id` and `com_duckduckgo_quack_notification_id` to customize the notification's channel and ID.
 */
public class QuackServer internal constructor(builder: Builder) {
  private val context = builder.context.applicationContext
  private val logger = builder.logger
  private val socketName = socketName()
  private val endpoint =
    Endpoint(
      actions = servedActions(builder.actions.toList(), builder.throwOnMisconfiguration),
      hello = Frame.Hello(packageName = context.packageName, version = appVersion()),
      codec = Codec(),
      actionDispatcher = builder.actionDispatcher,
      logger = logger,
    )
  private val keepAlive = builder.keepAlive
  private val scope = CoroutineScope(SupervisorJob() + builder.ioDispatcher)
  private val lock = Any()

  // Guarded by lock.
  private var acceptLoop: AcceptLoop? = null

  /**
   * Starts accepting client connections in the app's main process. Calling this on a running server or in another process has no effect on
   * serving requests.
   *
   * Call this from `Application.onCreate` so clients can reach the server when the CLI starts the app. If the socket cannot be bound, the
   * server logs the failure and remains stopped. A stopped server can be started again.
   */
  public fun start() {
    if (!isMainProcess()) {
      logger.log(Level.Info, "Not serving in ${Application.getProcessName()}, only in the app's main process", throwable = null)
      return
    }
    synchronized(lock) {
      if (acceptLoop != null) return
      val socket = bindSocket() ?: return
      acceptLoop = startAcceptLoop(socket)
    }
  }

  /**
   * Stops accepting connections and requests cancellation of active calls. Calling this on a stopped server has no effect.
   *
   * This returns after the listening socket is closed and the accept loop exits. It does not wait for canceled actions to finish their
   * cleanup.
   */
  public fun stop() {
    synchronized(lock) {
      val current = acceptLoop ?: return
      current.close()
      acceptLoop = null
      current.ended.await()
    }
  }

  private fun servedActions(actions: List<QuackAction>, throwOnMisconfiguration: Boolean): List<QuackAction> {
    val checked = checkActions(actions)
    reportProblems(checked.problems, throwOnMisconfiguration)
    return checked.served
  }

  private fun reportProblems(problems: List<ActionProblem>, throwOnMisconfiguration: Boolean) {
    val lines = problems.map { "The CLI cannot run ${it.action.javaClass.name} as '${it.action.id}': ${it.message}" }
    require(!throwOnMisconfiguration || lines.isEmpty()) { lines.joinToString("\n") }
    lines.forEach { logger.log(Level.Error, it, throwable = null) }
  }

  private fun bindSocket(): LocalServerSocket? =
    try {
      LocalServerSocket(socketName)
    } catch (e: IOException) {
      logger.log(Level.Error, "Not serving: binding socket $socketName failed", e)
      null
    }

  private fun startAcceptLoop(socket: LocalServerSocket): AcceptLoop {
    val ended = CountDownLatch(1)
    val job = scope.launch {
      val failure =
        try {
          acceptConnections(socket)
        } catch (e: IOException) {
          e
        } finally {
          ended.countDown()
        }
      // stop() closes the socket, which also ends accept with an IOException.
      ensureActive()
      logger.log(Level.Error, "Stopped serving: accepting a connection failed", failure)
      // Release ended before taking the lock: stop() waits for the accept loop while holding that lock.
      stopAfterFailure(socket)
    }
    // A job canceled before it runs skips the finally above.
    job.invokeOnCompletion { ended.countDown() }
    return AcceptLoop(socket, job, ended)
  }

  private fun CoroutineScope.acceptConnections(socket: LocalServerSocket): Nothing {
    while (true) launchConnection(socket.accept())
  }

  // ATOMIC runs the body even when stop() cancels first, so LocalConnection closes the socket.
  @OptIn(DelicateCoroutinesApi::class)
  private fun CoroutineScope.launchConnection(connection: LocalSocket) {
    launch(start = CoroutineStart.ATOMIC) {
      try {
        LocalConnection(connection, context, endpoint, keepAlive, logger).serve()
      } catch (e: CancellationException) {
        throw e
      } catch (_: IOException) {} catch (e: Exception) {
        logger.log(Level.Error, "Connection failed", e)
      }
    }
  }

  private fun stopAfterFailure(socket: LocalServerSocket) {
    synchronized(lock) {
      val current = acceptLoop
      if (current?.socket !== socket) return
      current.close()
      acceptLoop = null
    }
  }

  // The CLI connects to <package>.quack.<user id>. Abstract socket names are shared across the device, so the user id keeps apps in
  // different users, such as a work profile, apart. The public API hides UserHandle.getIdentifier(). Android gives each user a block of
  // 100,000 ids, so the app's uid divided by 100,000 is its user id.
  private fun socketName(): String {
    val userId = Process.myUid() / 100_000
    return "${context.packageName}.quack.$userId"
  }

  private fun appVersion(): String? = context.packageManager.getPackageInfo(context.packageName, 0).versionName

  private fun isMainProcess(): Boolean = Application.getProcessName() == context.applicationInfo.processName

  /**
   * Configures the actions, execution dispatcher, and logging for a server. Builder instances are not thread-safe.
   *
   * [build] copies the list of actions. Subsequent changes to this builder do not change an existing server. Action instances and their
   * dependencies remain shared. Keep their declarations stable while the server is in use.
   */
  public class Builder(internal val context: Context) {
    internal val actions = mutableListOf<QuackAction>()
    internal var actionDispatcher: CoroutineDispatcher = Dispatchers.IO
      private set

    internal var logger: QuackLogger = AndroidLogger()
      private set

    internal var throwOnMisconfiguration = false
      private set

    internal var keepAlive: KeepAlive = KeepAlive.Shared
      private set

    internal var ioDispatcher: CoroutineDispatcher = Dispatchers.IO
      private set

    /** Adds [action] to the server. Declarations are validated when [build] is called. */
    public fun action(action: QuackAction): Builder = apply { actions += action }

    /** Adds [actions] in iteration order. Declarations are validated when [build] is called. */
    public fun actions(actions: Iterable<QuackAction>): Builder = apply { this.actions += actions }

    /**
     * Runs actions on [dispatcher] instead of [Dispatchers.IO]. Socket work continues on [Dispatchers.IO]. This does not serialize action
     * calls; calls can overlap when an action suspends, even on a single-thread dispatcher. The caller owns [dispatcher] and must keep it
     * available while requests or their cancellation cleanup can still run. The server never closes it.
     */
    public fun actionDispatcher(dispatcher: CoroutineDispatcher): Builder = apply { actionDispatcher = dispatcher }

    /** Uses [logger] for server diagnostics instead of `android.util.Log` with the tag `Quack`. Action output is sent to the client. */
    public fun logger(logger: QuackLogger): Builder = apply { this.logger = logger }

    /** Makes [build] throw on invalid action declarations instead of logging and omitting them. */
    public fun throwOnMisconfiguration(): Builder = apply { throwOnMisconfiguration = true }

    /**
     * Builds a stopped server with the configured actions, dispatcher, and logger.
     *
     * By default, invalid action declarations are logged and omitted. These include invalid or duplicate IDs, invalid or duplicate
     * parameter names, invalid environment variable names, and enum parameters with no choices or choices that differ only in case. For
     * duplicate IDs, the first valid action is retained.
     *
     * @throws IllegalArgumentException if [throwOnMisconfiguration] was called and any action declaration is invalid.
     */
    public fun build(): QuackServer = QuackServer(this)

    internal fun keepAlive(keepAlive: KeepAlive): Builder = apply { this.keepAlive = keepAlive }

    internal fun ioDispatcher(dispatcher: CoroutineDispatcher): Builder = apply { ioDispatcher = dispatcher }
  }
}

private class AcceptLoop(val socket: LocalServerSocket, val job: Job, val ended: CountDownLatch) {
  fun close() {
    job.cancel()
    // close() alone does not wake a thread blocked in accept. shutdown() does.
    Os.shutdown(socket.fileDescriptor, OsConstants.SHUT_RDWR)
    socket.close()
  }
}
