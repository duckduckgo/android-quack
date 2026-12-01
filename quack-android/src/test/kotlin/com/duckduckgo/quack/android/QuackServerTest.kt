package com.duckduckgo.quack.android

import android.content.Context
import android.content.ContextWrapper
import android.content.pm.PackageManager
import android.net.Credentials
import android.net.LocalServerSocket
import android.net.LocalSocket
import android.os.Process
import android.system.Os
import com.duckduckgo.quack.FakeAction
import com.duckduckgo.quack.QuackAction.Outcome
import com.duckduckgo.quack.QuackAction.Param
import com.duckduckgo.quack.QuackLogger
import com.duckduckgo.quack.RecordingLogger
import com.duckduckgo.quack.env
import io.kotest.assertions.throwables.shouldThrow
import io.kotest.matchers.collections.shouldHaveSize
import io.kotest.matchers.shouldBe
import io.kotest.matchers.string.shouldContain
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.FileDescriptor
import java.io.IOException
import java.io.InputStream
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.json.JSONException
import org.json.JSONObject
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.Implementation
import org.robolectric.annotation.Implements

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], manifest = Config.NONE, shadows = [ServerSocketShadow::class, SocketOsShadow::class])
class QuackServerTest {
  @Test(timeout = 20_000)
  fun `log and omit an invalid action while serving valid actions`() {
    val invalidEnv = FakeAction(id = "app.invalid-env", params = listOf(Param.string("token").env("1TOKEN")))
    val valid = FakeAction(id = "app.valid")
    val logger = RecordingLogger()

    val server = server(invalidEnv, valid, logger = logger)

    logger.entries.shouldHaveSize(1)
    logger.entries[0].level shouldBe QuackLogger.Level.Error
    logger.entries[0].message shouldContain "app.invalid-env"
    logger.entries[0].message shouldContain "param 'token' has invalid environment variable name '1TOKEN'"

    server.start()
    try {
      val request = connect("""{"method":"list_capabilities"}""")
      request.awaitClosed()
      val capabilities = request.terminalFrame().getJSONObject("result").getJSONArray("capabilities")

      capabilities.length() shouldBe 1
      capabilities.getJSONObject(0).getString("id") shouldBe valid.id
    } finally {
      server.stop()
    }
  }

  @Test
  fun `strict server construction rejects an invalid action`() {
    val invalidEnv = FakeAction(id = "app.invalid-env", params = listOf(Param.string("token").env("1TOKEN")))
    val builder = QuackServer.Builder(RuntimeEnvironment.getApplication()).action(invalidEnv).throwOnMisconfiguration()

    val error = shouldThrow<IllegalArgumentException> { builder.build() }

    error.message shouldContain "app.invalid-env"
    error.message shouldContain "param 'token' has invalid environment variable name '1TOKEN'"
  }

  @Test(timeout = 20_000)
  fun `a serialization failure leaves sibling and future connections running`(): Unit = runBlocking {
    val started = CompletableDeferred<Unit>()
    val finish = CompletableDeferred<Unit>()
    val entries = LinkedBlockingQueue<Throwable>()
    val waiting =
      FakeAction(
        id = "app.wait",
        run = { _, _ ->
          started.complete(Unit)
          finish.await()
          Outcome.Ok("Finished")
        },
      )
    val broken = actionWithUnserializableDefault()
    val server = server(waiting, broken, logger = QuackLogger { _, _, failure -> if (failure != null) entries += failure })
    server.start()
    try {
      val sibling = connect("""{"method":"run_capability","id":"app.wait"}""")
      withTimeout(5.seconds) { started.await() }

      val failing = connect("""{"method":"list_capabilities"}""")
      failing.awaitClosed()

      finish.complete(Unit)
      sibling.awaitClosed()
      val siblingOutcome = sibling.terminalFrame()

      siblingOutcome.getString("message") shouldBe "Finished"

      val next = connect("""{"method":"run_capability","id":"missing"}""")
      next.awaitClosed()
      val nextOutcome = next.terminalFrame()
      val failure = entries.poll(5, TimeUnit.SECONDS)

      nextOutcome.getString("code") shouldBe "unknown_action"
      (failure is JSONException) shouldBe true
      entries.toList().shouldHaveSize(0)
    } finally {
      finish.complete(Unit)
      server.stop()
    }
  }

  @Test(timeout = 20_000)
  fun `stop still cancels running connections after another connection fails`(): Unit = runBlocking {
    val started = CompletableDeferred<Unit>()
    val canceled = CompletableDeferred<Unit>()
    val waiting =
      FakeAction(
        id = "app.wait",
        run = { _, _ ->
          try {
            started.complete(Unit)
            awaitCancellation()
          } finally {
            canceled.complete(Unit)
          }
        },
      )
    val broken = actionWithUnserializableDefault()
    val entries = LinkedBlockingQueue<Throwable>()
    val server = server(waiting, broken, logger = QuackLogger { _, _, failure -> if (failure != null) entries += failure })
    server.start()
    try {
      connect("""{"method":"run_capability","id":"app.wait"}""")
      withTimeout(5.seconds) { started.await() }

      connect("""{"method":"list_capabilities"}""").awaitClosed()
      val failure = entries.poll(5, TimeUnit.SECONDS)

      (failure is JSONException) shouldBe true
      canceled.isCompleted shouldBe false

      server.stop()
      withTimeout(5.seconds) { canceled.await() }

      entries.toList().shouldHaveSize(0)
    } finally {
      server.stop()
    }
  }

  @Test(timeout = 20_000)
  fun `disconnect cancels its action while a sibling connection completes`(): Unit = runBlocking {
    val started = CompletableDeferred<Unit>()
    val canceled = CompletableDeferred<Unit>()
    val siblingStarted = CompletableDeferred<Unit>()
    val finishSibling = CompletableDeferred<Unit>()
    val interrupted =
      FakeAction(
        id = "app.interrupted",
        run = { _, _ ->
          try {
            started.complete(Unit)
            awaitCancellation()
          } finally {
            canceled.complete(Unit)
          }
        },
      )
    val sibling =
      FakeAction(
        id = "app.sibling",
        run = { _, _ ->
          siblingStarted.complete(Unit)
          finishSibling.await()
          Outcome.Ok("Finished")
        },
      )
    val logger = RecordingLogger()
    val server = server(interrupted, sibling, logger = logger)
    server.start()
    try {
      val disconnected = connect("""{"method":"run_capability","id":"app.interrupted"}""")
      withTimeout(5.seconds) { started.await() }
      val continuing = connect("""{"method":"run_capability","id":"app.sibling"}""")
      withTimeout(5.seconds) { siblingStarted.await() }

      disconnected.disconnect()
      withTimeout(5.seconds) { canceled.await() }
      disconnected.awaitClosed()
      finishSibling.complete(Unit)
      continuing.awaitClosed()

      disconnected.frames().map { it.has("hello") } shouldBe listOf(true)
      continuing.terminalFrame().getString("message") shouldBe "Finished"
      logger.entries shouldBe emptyList()
    } finally {
      finishSibling.complete(Unit)
      server.stop()
    }
  }

  // Bypass public default validation to exercise the server's serialization failure isolation.
  private fun actionWithUnserializableDefault() =
    FakeAction(
      id = "app.broken",
      params =
        listOf(
          Param(
            name = "value",
            description = "",
            type = Param.Type.Double,
            presence = Param.Presence.Default(Double.NaN),
            parse = { null },
          ),
        ),
    )

  private fun server(vararg actions: FakeAction, logger: QuackLogger): QuackServer {
    ServerSocketShadow.pending.clear()
    val context =
      object : ContextWrapper(RuntimeEnvironment.getApplication()) {
        override fun getApplicationContext(): Context = this

        override fun checkPermission(permission: String, pid: Int, uid: Int): Int = PackageManager.PERMISSION_GRANTED
      }
    context.applicationInfo.processName = android.app.Application.getProcessName()
    return QuackServer.Builder(context).actions(actions.toList()).logger(logger).keepAlive(KeepAlive()).build()
  }

  private fun connect(request: String): RequestSocket = RequestSocket(request).also { ServerSocketShadow.pending.put(it) }
}

// Robolectric does not implement Android Unix sockets. Keep the server's accept loop and connection
// coroutines real, replacing only the socket operations and the DUMP permission check.
@Implements(LocalServerSocket::class)
class ServerSocketShadow {
  @Implementation fun __constructor__(name: String) {}

  @Implementation
  fun accept(): LocalSocket =
    when (val connection = pending.take()) {
      is LocalSocket -> connection
      else -> throw IOException("Socket closed")
    }

  @Implementation fun getFileDescriptor(): FileDescriptor = FileDescriptor()

  @Implementation
  fun close() {
    pending.put(Unit)
  }

  companion object {
    val pending = LinkedBlockingQueue<Any>()
  }
}

@Implements(Os::class)
class SocketOsShadow {
  companion object {
    @JvmStatic @Implementation fun shutdown(fd: FileDescriptor, how: Int) {}
  }
}

private class RequestSocket(request: String) : LocalSocket() {
  private val disconnected = CountDownLatch(1)
  private val closed = CountDownLatch(1)
  private val requestBytes = ByteArrayInputStream("$request\n".toByteArray())
  private val response = ByteArrayOutputStream()
  private val input =
    object : InputStream() {
      override fun read(): Int = error("Only buffered reads are expected")

      override fun read(bytes: ByteArray, offset: Int, length: Int): Int {
        if (requestBytes.available() > 0) return requestBytes.read(bytes, offset, length)
        disconnected.await()
        return -1
      }
    }

  override fun getPeerCredentials(): Credentials = Credentials(Process.myPid(), Process.myUid(), 0)

  override fun getInputStream(): InputStream = input

  override fun getOutputStream(): ByteArrayOutputStream = response

  override fun setSoTimeout(timeout: Int) {}

  override fun shutdownInput() {
    disconnected.countDown()
  }

  override fun close() {
    disconnected.countDown()
    closed.countDown()
  }

  fun awaitClosed() {
    check(closed.await(5, TimeUnit.SECONDS)) { "Connection did not close" }
  }

  fun disconnect() {
    disconnected.countDown()
  }

  fun frames(): List<JSONObject> = response.toString(Charsets.UTF_8.name()).trim().lineSequence().map(::JSONObject).toList()

  fun terminalFrame(): JSONObject = frames().last()
}
