package com.duckduckgo.quack

import com.duckduckgo.quack.QuackAction.Outcome
import com.duckduckgo.quack.QuackAction.Param
import io.kotest.assertions.json.shouldEqualJson
import io.kotest.matchers.shouldBe
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.test.runTest
import org.json.JSONObject
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], manifest = Config.NONE)
class ProtocolTest {
  private val codec = Codec()

  @Test
  fun `encode hello`() {
    val frame = Frame.Hello(packageName = "com.duckduckgo.quack.sample", version = "1.0")
    val expected = golden("frames/hello.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `encode hello without a version`() {
    val frame = Frame.Hello(packageName = "com.duckduckgo.quack.sample", version = null)
    val expected = golden("frames/hello-without-version.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `encode a log`() {
    val frame = Frame.Log("Started", data = null)
    val expected = golden("frames/notification.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `encode a log with data`() {
    val data =
      codec.parseData(
        """{"code": "abc123"}""",
      )
    val frame = Frame.Log("Pairing code ready", data)
    val expected = golden("frames/notification-with-data.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `encode an ok outcome`() {
    val frame = Frame.Outcome.Ok("Hello, Bob!", data = null)
    val expected = golden("frames/message-result.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `encode an ok outcome with data`() {
    val data =
      codec.parseData(
        """{"username": "alice", "tags": ["a", "b"], "verified": true, "age": 7}""",
      )
    val frame = Frame.Outcome.Ok("Signed in as alice", data)
    val expected = golden("frames/message-result-with-data.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `encode an error outcome`() {
    val frame = Frame.Outcome.Error(ErrorCode.InvalidArgs, "missing argument 'name'")
    val expected = golden("frames/error.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `encode a catalog with every parameter type presence and hints`() {
    val greet =
      FakeAction(
        id = "app.greet",
        description = "Say hello",
        params =
          listOf(
            Param.string("name", description = "Who to greet").hints(listOf("Alice", "Bob")).env("QUACK_NAME").required(),
            Param.int("times").withDefault(1).env("QUACK_TIMES"),
          ),
      )
    val params =
      FakeAction(
        id = "app.params",
        description = "",
        params =
          listOf(
            Param.string("text"),
            Param.long("size").withDefault(Long.MAX_VALUE),
            Param.double("ratio").withDefault(0.5),
            Param.boolean("flag").withDefault(false),
            Param.enum<Theme>("theme").withDefault(Theme.Dark),
            Param.stringList("tag").withDefault(listOf("a", "b")),
            Param.int("zero").withDefault(0),
            Param.string("empty").withDefault(""),
            Param.stringList("empty_tags").withDefault(emptyList()),
          ),
      )
    val delete = FakeAction(id = "account.delete", description = "Delete the account")
    val frame = Frame.Catalog(listOf(greet, params, delete))
    val expected = golden("frames/actions-result.json")

    val encoded = codec.encode(frame)

    encoded shouldEqualJson expected
  }

  @Test
  fun `advertised Unicode enum choice and default round trip to the original constant`() = runTest {
    val param = Param.enum<UnicodeChoice>("value").withDefault(UnicodeChoice.İ)
    val action = FakeAction(params = listOf(param), run = { args, _ -> Outcome.Ok(args[param].name) })
    val endpoint =
      Endpoint(listOf(action), Frame.Hello("com.duckduckgo.quack.sample", "1.0"), codec, Dispatchers.Unconfined, RecordingLogger())

    val catalog = endpoint.serve("""{"method":"list_capabilities"}""").toList().single()
    val declaration =
      JSONObject(catalog).getJSONObject("result").getJSONArray("capabilities").getJSONObject(0).getJSONArray("params").getJSONObject(0)
    val advertisedChoice = declaration.getJSONArray("choices").getString(0)
    val advertisedDefault = declaration.getString("default")

    declaration.getJSONArray("choices").toString() shouldEqualJson """["i"]"""
    advertisedDefault shouldBe "i"

    val request = JSONObject().put("method", "run_capability").put("id", action.id)
    request.put("args", JSONObject().put("value", advertisedChoice))
    val suppliedChoice = endpoint.serve(request.toString()).toList().single()
    request.put("args", JSONObject().put("value", advertisedDefault))
    val suppliedDefault = endpoint.serve(request.toString()).toList().single()
    request.remove("args")
    val omitted = endpoint.serve(request.toString()).toList().single()

    val expected = """{"type":"result","status":"ok","message":"İ"}"""
    suppliedChoice shouldEqualJson expected
    suppliedDefault shouldEqualJson expected
    omitted shouldEqualJson expected
  }

  @Test
  fun `decode a describe request`() {
    val request = golden("requests/describe.json")

    val decoded = codec.decodeRequest(request)

    decoded shouldBe Request.Describe
  }

  @Test
  fun `decode a call request`() {
    val request = golden("requests/call.json")
    val expected =
      Request.Call(
        action = "app.params",
        args = mapOf("text" to RawArg.Single("hi"), "tag" to RawArg.StringList(listOf("a", "b"))),
      )

    val decoded = codec.decodeRequest(request)

    decoded shouldBe expected
  }

  @Test
  fun `encode structured errors and explicit null data`() {
    val frames =
      listOf(
        Frame.Outcome.Error(ErrorCode.Rejected, "User not found", codec.parseData("""{"userId":123}""")) to
          golden("frames/error-with-data.json"),
        Frame.Outcome.Error(ErrorCode.Rejected, "User not found", codec.parseData("null")) to golden("frames/error-with-null-data.json"),
        Frame.Outcome.Ok("Done", codec.parseData("null")) to golden("frames/message-result-with-null-data.json"),
        Frame.Log("Started", codec.parseData("null")) to golden("frames/notification-with-null-data.json"),
      )

    for ((frame, expected) in frames) {
      val encoded = codec.encode(frame)

      encoded shouldEqualJson expected
    }
  }

  private enum class UnicodeChoice {
    İ,
  }

  private enum class Theme {
    Light,
    Dark,
  }
}

private fun golden(path: String): String = File(System.getProperty("quack.protocol"), path).readText()
