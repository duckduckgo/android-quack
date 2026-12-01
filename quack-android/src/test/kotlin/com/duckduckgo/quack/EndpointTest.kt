package com.duckduckgo.quack

import com.duckduckgo.quack.QuackAction.Outcome
import com.duckduckgo.quack.QuackAction.Param
import io.kotest.assertions.json.shouldEqualJson
import io.kotest.assertions.throwables.shouldThrow
import io.kotest.matchers.booleans.shouldBeTrue
import io.kotest.matchers.collections.shouldBeEmpty
import io.kotest.matchers.collections.shouldContainExactly
import io.kotest.matchers.collections.shouldHaveSize
import io.kotest.matchers.shouldBe
import java.util.concurrent.Executors
import kotlin.coroutines.ContinuationInterceptor
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], manifest = Config.NONE)
class EndpointTest {
  @Test
  fun `omit data from a declared error without data`() = runTest {
    val endpoint = endpoint(FakeAction(run = { _, _ -> Outcome.Error("User not found", null) }))

    val response = endpoint.call("test.action").single()
    val frame = JSONObject(response)

    frame.getString("type") shouldBe "result"
    frame.getString("status") shouldBe "error"
    frame.getString("code") shouldBe "rejected"
    frame.has("data") shouldBe false
  }

  @Test
  fun `preserve JSON null data in a declared error`() = runTest {
    val endpoint = endpoint(FakeAction(run = { _, _ -> Outcome.Error("User not found", "null") }))

    val response = endpoint.call("test.action").single()
    val frame = JSONObject(response)

    frame.getString("type") shouldBe "result"
    frame.getString("status") shouldBe "error"
    frame.getString("code") shouldBe "rejected"
    frame.has("data") shouldBe true
    frame.get("data").toString() shouldEqualJson "null"
  }

  @Test
  fun `preserve JSON object data in a declared error`() = runTest {
    val data = """{"userId":123}"""
    val endpoint = endpoint(FakeAction(run = { _, _ -> Outcome.Error("User not found", data) }))

    val response = endpoint.call("test.action").single()
    val frame = JSONObject(response)

    frame.getString("type") shouldBe "result"
    frame.getString("status") shouldBe "error"
    frame.getString("code") shouldBe "rejected"
    frame.has("data") shouldBe true
    frame.get("data").toString() shouldEqualJson data
  }

  @Test
  fun `fail a declared error with JSON data that does not parse`() = runTest {
    val endpoint = endpoint(FakeAction(run = { _, _ -> Outcome.Error("No", "{") }))

    val replies = endpoint.call("test.action")

    replies shouldReply failed("the action returned json that does not parse")
  }

  @Test
  fun `say hello with the app's package and version`() {
    val endpoint = endpoint()

    val hello = endpoint.hello

    hello shouldEqualJson
      """
      {
        "hello": {
          "protocol": 1,
          "app": {
            "package": "com.example.test",
            "version": "1.0"
          }
        }
      }
      """
  }

  @Test
  fun `omit a missing app version from hello`() {
    val endpoint =
      Endpoint(
        actions = emptyList(),
        hello = Frame.Hello(packageName = "com.example.test", version = null),
        codec = Codec(),
        actionDispatcher = Dispatchers.Unconfined,
        logger = RecordingLogger(),
      )

    val hello = endpoint.hello

    hello shouldEqualJson
      """
      {
        "hello": {
          "protocol": 1,
          "app": {
            "package": "com.example.test"
          }
        }
      }
      """
  }

  @Test
  fun `describe actions with their params`() = runTest {
    val action =
      FakeAction(
        id = "app.greet",
        params =
          listOf(
            Param.string("name", description = "Who to greet").required(),
            Param.int("times").withDefault(1),
            Param.boolean("loud"),
            Param.boolean("dry_run").withDefault(false),
          ),
      )
    val endpoint = endpoint(action)

    val replies = endpoint.describe()

    replies shouldReply
      """
      {
        "result": {
          "capabilities": [
            {
              "id": "app.greet",
              "description": "A test action",
              "params": [
                {
                  "name": "name",
                  "type": "string",
                  "required": true,
                  "description": "Who to greet"
                },
                {
                  "name": "times",
                  "type": "int",
                  "required": false,
                  "default": 1,
                  "description": ""
                },
                {
                  "name": "loud",
                  "type": "boolean",
                  "required": false,
                  "description": ""
                },
                {
                  "name": "dry_run",
                  "type": "boolean",
                  "required": false,
                  "default": false,
                  "description": ""
                }
              ],
              "kind": "action"
            }
          ]
        }
      }
      """
  }

  @Test
  fun `describe the wire type of each param`() = runTest {
    val action =
      FakeAction(
        params =
          listOf(
            Param.string("text"),
            Param.int("count"),
            Param.long("size"),
            Param.double("ratio"),
            Param.boolean("flag"),
            Param.enum<Theme>("theme"),
            Param.enum<Theme>("mode").withDefault(Theme.Dark),
            Param.stringList("tag"),
            Param.stringList("label").withDefault(listOf("a", "b")),
          ),
      )
    val endpoint = endpoint(action)

    val replies = endpoint.describe()

    replies shouldReply
      """
      {
        "result": {
          "capabilities": [
            {
              "id": "test.action",
              "description": "A test action",
              "params": [
                {
                  "name": "text",
                  "type": "string",
                  "required": false,
                  "description": ""
                },
                {
                  "name": "count",
                  "type": "int",
                  "required": false,
                  "description": ""
                },
                {
                  "name": "size",
                  "type": "long",
                  "required": false,
                  "description": ""
                },
                {
                  "name": "ratio",
                  "type": "double",
                  "required": false,
                  "description": ""
                },
                {
                  "name": "flag",
                  "type": "boolean",
                  "required": false,
                  "description": ""
                },
                {
                  "name": "theme",
                  "type": "enum",
                  "choices": [
                    "light",
                    "dark"
                  ],
                  "required": false,
                  "description": ""
                },
                {
                  "name": "mode",
                  "type": "enum",
                  "choices": [
                    "light",
                    "dark"
                  ],
                  "required": false,
                  "default": "dark",
                  "description": ""
                },
                {
                  "name": "tag",
                  "type": "string_list",
                  "required": false,
                  "description": ""
                },
                {
                  "name": "label",
                  "type": "string_list",
                  "required": false,
                  "default": [
                    "a",
                    "b"
                  ],
                  "description": ""
                }
              ],
              "kind": "action"
            }
          ]
        }
      }
      """
  }

  @Test
  fun `describe the hints of string params in order and without duplicates`() = runTest {
    val action =
      FakeAction(
        params =
          listOf(
            Param.string("feature").hints(listOf("sync", "autofill", "sync")),
            Param.string("name").required().hints(listOf("Alice")),
            Param.string("theme").withDefault("dark").hints(listOf("light", "dark")),
            Param.string("text").hints(emptyList()),
          ),
      )
    val endpoint = endpoint(action)

    val replies = endpoint.describe()

    replies shouldReply
      """
      {
        "result": {
          "capabilities": [
            {
              "id": "test.action",
              "description": "A test action",
              "params": [
                {
                  "name": "feature",
                  "type": "string",
                  "hints": [
                    "sync",
                    "autofill"
                  ],
                  "required": false,
                  "description": ""
                },
                {
                  "name": "name",
                  "type": "string",
                  "hints": [
                    "Alice"
                  ],
                  "required": true,
                  "description": ""
                },
                {
                  "name": "theme",
                  "type": "string",
                  "hints": [
                    "light",
                    "dark"
                  ],
                  "required": false,
                  "default": "dark",
                  "description": ""
                },
                {
                  "name": "text",
                  "type": "string",
                  "required": false,
                  "description": ""
                }
              ],
              "kind": "action"
            }
          ]
        }
      }
      """
  }

  @Test
  fun `call an action with parsed args`() = runTest {
    val name = Param.string("name").required()
    val times = Param.int("times").withDefault(2)
    val loud = Param.boolean("loud")
    val polite = Param.boolean("polite")
    val action =
      FakeAction(
        params = listOf(name, times, loud, polite),
        run = { args, _ ->
          Outcome.Ok("${args[name]} ${args[times]} ${args[loud]} ${args[polite]}")
        },
      )
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action", "name" to "Bob", "polite" to "true")

    replies shouldReply okOutcome("Bob 2 null true")
  }

  @Test
  fun `parse long and double args`() = runTest {
    val size = Param.long("size")
    val ratio = Param.double("ratio")
    val action =
      FakeAction(
        params = listOf(size, ratio),
        run = { args, _ -> Outcome.Ok("${args[size]} ${args[ratio]}") },
      )
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action", "size" to "9000000000", "ratio" to "-0.5")

    replies shouldReply okOutcome("9000000000 -0.5")
  }

  @Test
  fun `describe and use a finite double default while accepting an explicit value`() = runTest {
    val ratio = Param.double("ratio").withDefault(-0.5)
    val action = FakeAction(params = listOf(ratio), run = { args, _ -> Outcome.Ok("${args[ratio]}") })
    val endpoint = endpoint(action)

    val description = JSONObject(endpoint.describe().single())
    description
      .getJSONObject("result")
      .getJSONArray("capabilities")
      .getJSONObject(0)
      .getJSONArray("params")
      .getJSONObject(0)
      .getDouble("default") shouldBe -0.5
    endpoint.call("test.action") shouldReply okOutcome("-0.5")
    endpoint.call("test.action", "ratio" to "1.25") shouldReply okOutcome("1.25")
  }

  @Test
  fun `parse an enum arg by constant name ignoring case`() = runTest {
    val theme = Param.enum<Theme>("theme")
    val action =
      FakeAction(
        params = listOf(theme),
        run = { args, _ -> Outcome.Ok("${args[theme]?.name}") },
      )
    val endpoint = endpoint(action)
    val rawThemes = listOf("Dark", "dark", "DARK")

    for (raw in rawThemes) {
      val replies = endpoint.call("test.action", "theme" to raw)

      replies shouldReply okOutcome("Dark")
    }
  }

  @Test
  fun `parse a list from a string or a string array`() = runTest {
    val tags = Param.stringList("tag")
    val labels = Param.stringList("label").withDefault(emptyList())
    val action =
      FakeAction(
        params = listOf(tags, labels),
        run = { args, _ -> Outcome.Ok("${args[tags]} ${args[labels]}") },
      )
    val endpoint = endpoint(action)

    val missingTagReplies = endpoint.call("test.action")
    val singleTagReplies = endpoint.call("test.action", "tag" to "a")
    val listTagReplies = endpoint.call("test.action", "tag" to listOf("a", "b"), "label" to listOf("c", "c"))
    val emptyTagReplies = endpoint.call("test.action", "tag" to emptyList<String>())

    missingTagReplies shouldReply okOutcome("null []")
    singleTagReplies shouldReply okOutcome("[a] []")
    listTagReplies shouldReply okOutcome("[a, b] [c, c]")
    emptyTagReplies shouldReply okOutcome("[] []")
  }

  @Test
  fun `prefer a passed argument over the default`() = runTest {
    val times = Param.int("times").withDefault(2)
    val action = FakeAction(params = listOf(times), run = { args, _ -> Outcome.Ok("${args[times]}") })
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action", "times" to "5")

    replies shouldReply okOutcome("5")
  }

  @Test
  fun `fail an action that reads a param it does not declare`() = runTest {
    val declared = Param.string("name").required()
    val undeclared = Param.string("name").required()
    val action = FakeAction(params = listOf(declared), run = { args, _ -> Outcome.Ok(args[undeclared]) })
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action", "name" to "Bob")

    replies shouldReply failed("Param 'name' is not in the params of action 'test.action'")
  }

  @Test
  fun `send logs before the outcome`() = runTest {
    val action =
      FakeAction(
        run = { _, output ->
          output.log("Started")
          output.log("Working")
          Outcome.Ok("Done")
        },
      )
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldReply listOf(log("Started"), log("Working"), okOutcome("Done"))
  }

  @Test
  fun `close retained action output before delivering the terminal frame`() = runTest {
    lateinit var output: QuackAction.Output
    val action =
      FakeAction(
        run = { _, actionOutput ->
          output = actionOutput
          Outcome.Ok("Done")
        },
      )
    val endpoint = endpoint(action)
    val replies = mutableListOf<String>()

    endpoint.serve("""{"method":"run_capability","id":"test.action"}""").collect { reply ->
      replies += reply
      withTimeout(1_000) {
        val failure = shouldThrow<IllegalStateException> { output.log("too late") }
        failure.message shouldBe "Action output is closed"
      }
    }

    replies shouldReply okOutcome("Done")
  }

  @Test
  fun `stream logs that an action sends from another dispatcher`() = runTest {
    val action =
      FakeAction(
        run = { _, output ->
          withContext(Dispatchers.Default) { output.log("Working") }
          Outcome.Ok("Done")
        },
      )
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldReply listOf(log("Working"), okOutcome("Done"))
  }

  @Test
  fun `reject a request that is not a JSON object`() = runTest {
    val endpoint = endpoint(FakeAction())
    val lines = listOf("not json", "[]", "\"call\"")

    for (line in lines) {
      val replies = endpoint.send(line)

      replies shouldReply badFrame("request is not a JSON object")
    }
  }

  @Test
  fun `reject an argument that is not a string or an array of strings`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.stringList("tag"))))
    val invalidValues =
      listOf(
        "1",
        "null",
        "{}",
        """["a", 1]""",
        """[["a"]]""",
      )

    for (value in invalidValues) {
      val request =
        """
        {
          "method": "run_capability",
          "id": "test.action",
          "args": {
            "tag": $value
          }
        }
        """

      val replies = endpoint.send(request)

      replies shouldReply badFrame("argument 'tag' is not a string or an array of strings")
    }
  }

  @Test
  fun `reject an unknown method`() = runTest {
    val request =
      """
      {
        "method": "nope"
      }
      """
    val endpoint = endpoint(FakeAction())

    val replies = endpoint.send(request)

    replies shouldReply badFrame("unknown method 'nope'")
  }

  @Test
  fun `reject an unknown action`() = runTest {
    val endpoint = endpoint(FakeAction())

    val replies = endpoint.call("nope")

    replies shouldReply unknownAction("no action 'nope'")
  }

  @Test
  fun `reject a missing required argument`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.string("name").required())))

    val replies = endpoint.call("test.action")

    replies shouldReply invalidArgs("missing argument 'name'")
  }

  @Test
  fun `reject an unknown argument`() = runTest {
    val endpoint = endpoint(FakeAction())

    val replies = endpoint.call("test.action", "foo" to "1")

    replies shouldReply invalidArgs("unknown argument 'foo'")
  }

  @Test
  fun `reject array values for a scalar argument`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.int("times"))))
    val invalidValues = listOf(listOf("1", "2"), listOf("1"))

    for (value in invalidValues) {
      val replies = endpoint.call("test.action", "times" to value)

      replies shouldReply invalidArgs("'times' given more than once")
    }
  }

  @Test
  fun `reject invalid int arguments`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.int("times"))))
    val invalidValues = listOf("abc", "9000000000")

    for (value in invalidValues) {
      val replies = endpoint.call("test.action", "times" to value)

      replies shouldReply invalidArgs("'times' expects int")
    }
  }

  @Test
  fun `reject a fractional long argument`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.long("size"))))

    val replies = endpoint.call("test.action", "size" to "1.5")

    replies shouldReply invalidArgs("'size' expects long")
  }

  @Test
  fun `reject a nonnumeric double argument`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.double("ratio"))))

    val replies = endpoint.call("test.action", "ratio" to "abc")

    replies shouldReply invalidArgs("'ratio' expects double")
  }

  @Test
  fun `reject nonfinite double arguments`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.double("ratio"))))
    val invalidValues = listOf("NaN", "Infinity", "-Infinity")

    for (value in invalidValues) {
      val replies = endpoint.call("test.action", "ratio" to value)

      replies shouldReply invalidArgs("'ratio' expects double")
    }
  }

  @Test
  fun `reject an invalid boolean argument`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.boolean("loud"))))

    val replies = endpoint.call("test.action", "loud" to "yes")

    replies shouldReply invalidArgs("'loud' expects boolean")
  }

  @Test
  fun `reject an unknown enum argument`() = runTest {
    val endpoint = endpoint(FakeAction(params = listOf(Param.enum<Theme>("theme"))))

    val replies = endpoint.call("test.action", "theme" to "drak")

    replies shouldReply invalidArgs("'theme' expects one of light, dark")
  }

  @Test
  fun `advertise and accept every enum constant including the default`() = runTest {
    val theme = Param.enum<Theme>("theme").withDefault(Theme.Dark)
    val action = FakeAction(params = listOf(theme), run = { args, _ -> Outcome.Ok(args[theme].name) })
    val checked = checkActions(listOf(action))
    checked.served shouldContainExactly listOf(action)
    checked.problems.shouldBeEmpty()
    val endpoint = endpoint(checked.served.single())

    val catalog = JSONObject(endpoint.describe().single())
    val declaration = catalog.getJSONObject("result").getJSONArray("capabilities").getJSONObject(0).getJSONArray("params").getJSONObject(0)

    declaration.getJSONArray("choices").toString() shouldEqualJson """["light","dark"]"""
    declaration.getString("default") shouldBe "dark"
    endpoint.call("test.action") shouldReply okOutcome("Dark")
    endpoint.call("test.action", "theme" to "light") shouldReply okOutcome("Light")
    endpoint.call("test.action", "theme" to "dark") shouldReply okOutcome("Dark")
  }

  @Test
  fun `run on the action dispatcher`() = runTest {
    val dispatcher = Executors.newSingleThreadExecutor().asCoroutineDispatcher()
    val interceptors = mutableListOf<ContinuationInterceptor?>()
    val action =
      FakeAction(
        run = { _, _ ->
          interceptors += currentCoroutineContext()[ContinuationInterceptor]
          Outcome.Ok("Done")
        },
      )
    val endpoint = endpoint(action, actionDispatcher = dispatcher)

    dispatcher.use {
      val replies = endpoint.call("test.action")

      replies shouldReply okOutcome("Done")
    }

    interceptors shouldContainExactly listOf(dispatcher)
  }

  @Test
  fun `report an action error as rejected`() = runTest {
    val action = FakeAction(run = { _, _ -> Outcome.Error("no way") })
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldReply rejected("no way")
  }

  @Test
  fun `reply with the data an action returns as json`() = runTest {
    val action =
      FakeAction(
        run = { _, _ ->
          Outcome.Ok(
            "Signed in",
            data = """{"username": "alice", "tags": ["a"]}""",
          )
        },
      )
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldReply
      """
      {
        "type": "result",
        "status": "ok",
        "message": "Signed in",
        "data": {
          "username": "alice",
          "tags": [
            "a"
          ]
        }
      }
      """
  }

  @Test
  fun `send the data of a log as json`() = runTest {
    val action =
      FakeAction(
        run = { _, output ->
          output.log(
            "Pairing code ready",
            data = """{"code": "abc123"}""",
          )
          Outcome.Ok("Paired")
        },
      )
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldReply
      listOf(
        """
        {
          "type": "log",
          "message": "Pairing code ready",
          "data": {
            "code": "abc123"
          }
        }
        """,
        okOutcome("Paired"),
      )
  }

  @Test
  fun `forward exact nested numeric data from action logs and outcomes`() = runTest {
    val data = """{"values":[18446744073709551616001,0.123456789012345678901,1E+9999,-0]}"""
    val action =
      FakeAction(
        run = { _, output ->
          output.log("working", data)
          Outcome.Error("rejected", data)
        },
      )
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldHaveSize 2
    replies[0].substringAfter("\"data\":").dropLast(1) shouldBe data
    replies[1].substringAfter("\"data\":").dropLast(1) shouldBe data
    JSONObject(replies[0]).getString("type") shouldBe "log"
    JSONObject(replies[1]).getString("code") shouldBe "rejected"
  }

  @Test
  fun `fail an action that sends json that does not parse`() = runTest {
    val action =
      FakeAction(
        run = { _, output ->
          output.log("Pairing code ready", data = "{code: abc123")
          Outcome.Ok("Paired")
        },
      )
    val logger = RecordingLogger()
    val endpoint = endpoint(action, logger = logger)

    val replies = endpoint.call("test.action")

    replies shouldReply failed("the action sent json that does not parse")

    logger.entries shouldContainExactly
      listOf(
        RecordingLogger.Entry(QuackLogger.Level.Error, "Action 'test.action' sent json that does not parse: {code: abc123", null),
      )
  }

  @Test
  fun `fail an action that returns json that does not parse`() = runTest {
    val action = FakeAction(run = { _, _ -> Outcome.Ok("Signed in", data = "{username: alice") })
    val logger = RecordingLogger()
    val endpoint = endpoint(action, logger = logger)

    val replies = endpoint.call("test.action")

    replies shouldReply failed("the action returned json that does not parse")

    logger.entries shouldContainExactly
      listOf(
        RecordingLogger.Entry(QuackLogger.Level.Error, "Action 'test.action' returned json that does not parse: {username: alice", null),
      )
  }

  @Test
  fun `report a thrown exception as failed`() = runTest {
    val throwing = FakeAction(id = "app.throw", run = { _, _ -> error("boom") })
    val silent = FakeAction(id = "app.silent", run = { _, _ -> throw IllegalStateException() })
    val endpoint = endpoint(throwing, silent)

    val throwingReplies = endpoint.call("app.throw")
    val silentReplies = endpoint.call("app.silent")

    throwingReplies shouldReply failed("boom")
    silentReplies shouldReply failed("java.lang.IllegalStateException")
  }

  @Test
  fun `report a thrown error as failed`() = runTest {
    val action = FakeAction(run = { _, _ -> TODO("later") })
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldReply failed("An operation is not implemented: later")
  }

  @Test
  fun `report an action timing out on its own as failed`() = runTest {
    val action = FakeAction(run = { _, _ -> withTimeout(1_000) { awaitCancellation() } })
    val endpoint = endpoint(action)

    val replies = endpoint.call("test.action")

    replies shouldReply failed("Timed out waiting for 1000 ms")
  }

  @Test
  fun `let a virtual machine error through`() = runTest {
    val action = FakeAction(run = { _, _ -> throw OutOfMemoryError("full") })
    val endpoint = endpoint(action)

    shouldThrow<OutOfMemoryError> { endpoint.call("test.action") }
  }

  @Test
  fun `log a thrown exception`() = runTest {
    val exception = IllegalStateException("boom")
    val action = FakeAction(run = { _, _ -> throw exception })
    val logger = RecordingLogger()
    val endpoint = endpoint(action, logger = logger)

    val replies = endpoint.call("test.action")

    replies shouldReply failed("boom")

    logger.entries shouldContainExactly listOf(RecordingLogger.Entry(QuackLogger.Level.Error, "Action 'test.action' failed", exception))
  }

  @Test
  fun `cancel a running action when serving is canceled`() = runTest {
    val waiting = CompletableDeferred<Unit>()
    var canceled = false
    val action =
      FakeAction(
        run = { _, _ ->
          try {
            waiting.complete(Unit)
            awaitCancellation()
          } finally {
            canceled = true
          }
        },
      )
    val request =
      """
      {
        "method": "run_capability",
        "id": "test.action"
      }
      """
    val replies = mutableListOf<String>()
    val logger = RecordingLogger()
    val endpoint = endpoint(action, logger = logger)

    val serving = launch { endpoint.serve(request).toList(replies) }
    waiting.await()
    serving.cancelAndJoin()

    logger.entries.shouldBeEmpty()
    canceled.shouldBeTrue()
    replies.shouldBeEmpty()
  }
}

private enum class Theme {
  Light,
  Dark;

  override fun toString() = name.lowercase()
}

private fun endpoint(
  vararg actions: QuackAction,
  actionDispatcher: CoroutineDispatcher = Dispatchers.Unconfined,
  logger: QuackLogger = RecordingLogger(),
) =
  Endpoint(
    actions = actions.toList(),
    hello = Frame.Hello(packageName = "com.example.test", version = "1.0"),
    codec = Codec(),
    actionDispatcher = actionDispatcher,
    logger = logger,
  )

private suspend fun Endpoint.send(line: String) = serve(line).toList()

private suspend fun Endpoint.describe() =
  send(
    """
    {
      "method": "list_capabilities"
    }
    """,
  )

private suspend fun Endpoint.call(action: String, vararg args: Pair<String, Any>) =
  send(
    JSONObject()
      .apply {
        put("method", "run_capability")
        put("id", action)
        if (args.isNotEmpty()) {
          put(
            "args",
            JSONObject().apply {
              for ((key, value) in args) {
                val element =
                  when (value) {
                    is List<*> -> JSONArray(value)
                    else -> value as String
                  }
                put(key, element)
              }
            },
          )
        }
      }
      .toString(),
  )

private infix fun List<String>.shouldReply(reply: String) = shouldReply(listOf(reply))

private infix fun List<String>.shouldReply(replies: List<String>) {
  shouldHaveSize(replies.size)
  zip(replies) { actual, expected -> actual shouldEqualJson expected }
}

private fun okOutcome(message: String) = reply("ok") { put("message", message) }

private fun log(message: String) = reply("log") { put("message", message) }

private fun badFrame(message: String) = errorReply("bad_frame", message)

private fun unknownAction(message: String) = errorReply("unknown_action", message)

private fun invalidArgs(message: String) = errorReply("invalid_args", message)

private fun rejected(message: String) = errorReply("rejected", message)

private fun failed(message: String) = errorReply("failed", message)

private fun errorReply(code: String, message: String) =
  reply("error") {
    put("code", code)
    put("message", message)
  }

private fun reply(key: String, body: JSONObject.() -> Unit): String =
  JSONObject()
    .apply(body)
    .apply {
      put("type", if (key == "log") "log" else "result")
      if (key != "log") put("status", if (key == "error") "error" else "ok")
    }
    .toString()
