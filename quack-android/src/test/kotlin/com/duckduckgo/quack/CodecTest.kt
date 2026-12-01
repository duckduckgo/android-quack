package com.duckduckgo.quack

import io.kotest.assertions.json.shouldEqualJson
import io.kotest.matchers.shouldBe
import io.kotest.matchers.types.shouldBeInstanceOf
import org.json.JSONObject
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28, 35], manifest = Config.NONE)
class CodecTest {
  private val codec = Codec()

  @Test
  fun `reject incomplete JSON and trailing values`() {
    val inputs = listOf("", " ", "{", "[", "\"unterminated", "{\"a\":}", "[1", "{} {}", "[] false", "1 2")

    for (text in inputs) {
      val decoded = codec.parseData(text)

      decoded shouldBe null
    }
  }

  @Test
  fun `request decoding retains platform JSON syntax`() {
    val request = "/* comment */ {method: 'run_capability', id: 'a', args: {tags: ['one'; 'two']}}"
    val expected = Request.Call("a", mapOf("tags" to RawArg.StringList(listOf("one", "two"))))

    val decoded = codec.decodeRequest(request)

    decoded shouldBe expected
  }

  @Test
  fun `reject non JSON action data`() {
    val inputs = listOf("NaN", "Infinity", "undefined", "01", "+1", ".5", "1.", "{unquoted:1}", "[1;2]", "[1,]", "/* comment */ 1", "[NaN]")

    for (text in inputs) {
      val parsed = codec.parseData(text)

      parsed shouldBe null
    }
  }

  @Test
  fun `encode objects arrays and primitives in one frame`() {
    val inputs =
      listOf(
        "null",
        "true",
        "false",
        "[]",
        "\"hello \\n world\"",
        "[null,true,\"\",\" spaced \"]",
        "{\n\"id\":9007199254740993,\"ratio\":0.5\n}",
      )

    for (text in inputs) {
      val data = checkNotNull(codec.parseData(text))
      val outcomeFrame = Frame.Outcome.Ok("done", data)
      val logFrame = Frame.Log("done", data)
      val expectedOutcome = "{\"type\":\"result\",\"status\":\"ok\",\"message\":\"done\",\"data\":$text}"
      val expectedLog = "{\"type\":\"log\",\"message\":\"done\",\"data\":$text}"

      val encodedOutcome = codec.encode(outcomeFrame)
      val encodedLog = codec.encode(logFrame)

      encodedOutcome shouldEqualJson expectedOutcome
      encodedOutcome.contains('\n') shouldBe false
      encodedLog shouldEqualJson expectedLog
    }
  }

  @Test
  fun `preserve exact numeric spelling in logs and both outcomes`() {
    val inputs =
      listOf(
        "184467440737095516160000000000000000001",
        "0.1234567890123456789012345678901234567890",
        "1.234567890123456789E+9999",
        "-0",
        "-0.000e-9999",
        """{"nested":[184467440737095516160000000000000000001,{"decimal":0.12345678901234567890,"exponent":1E+9999,"zero":-0}]}""",
      )

    for (text in inputs) {
      val data = checkNotNull(codec.parseData(text))
      val log = Frame.Log("done", data)
      val ok = Frame.Outcome.Ok("done", data)
      val error = Frame.Outcome.Error(ErrorCode.Rejected, "done", data)

      val encodedLog = codec.encode(log)
      val encodedOk = codec.encode(ok)
      val encodedError = codec.encode(error)

      encodedLog.substringAfter("\"data\":").dropLast(1) shouldBe text
      encodedOk.substringAfter("\"data\":").dropLast(1) shouldBe text
      encodedError.substringAfter("\"data\":").dropLast(1) shouldBe text
    }
  }

  @Test
  fun `absent data and explicit JSON null remain distinct`() {
    val absentFrame = Frame.Outcome.Ok("done", null)
    val explicitFrame = Frame.Outcome.Ok("done", codec.parseData("null"))

    val encodedAbsent = codec.encode(absentFrame)
    val encodedExplicit = codec.encode(explicitFrame)
    val absent = JSONObject(encodedAbsent)
    val explicit = JSONObject(encodedExplicit)

    absent.has("data") shouldBe false
    explicit.has("data") shouldBe true
    explicit.get("data") shouldBe JSONObject.NULL
  }

  @Test
  fun `use defaults only when request fields are missing`() {
    val requests =
      listOf(
        """{"method":"list_capabilities"}""" to Request.Describe,
        """{"method":"run_capability"}""" to Request.Call("", emptyMap()),
      )

    for ((request, expected) in requests) {
      val decoded = codec.decodeRequest(request)

      decoded shouldBe expected
    }
  }

  @Test
  fun `request fields never coerce primitives to strings`() {
    val requests =
      listOf(
        """{"method":1}""",
        """{"method":null}""",
        """{"method":"list_capabilities","id":2}""",
        """{"method":"run_capability","args":null}""",
        """{"method":"run_capability","args":[]}""",
        """{"method":"run_capability","args":{"x":3}}""",
        """{"method":"run_capability","args":{"x":true}}""",
        """{"method":"run_capability","args":{"x":null}}""",
        """{"method":"run_capability","args":{"x":["a",null]}}""",
      )

    for (request in requests) {
      val decoded = codec.decodeRequest(request)

      decoded.shouldBeInstanceOf<Request.Malformed>()
    }
  }

  @Test
  fun `ignore extra fields but retain string and list argument values`() {
    val request =
      """
      {
        "method": "run_capability",
        "id": "a",
        "extra": {"nested": [1]},
        "args": {
          "empty": "",
          "tags": ["", " spaced ", "a,b"]
        }
      }
      """
    val expected =
      Request.Call(
        action = "a",
        args = mapOf("empty" to RawArg.Single(""), "tags" to RawArg.StringList(listOf("", " spaced ", "a,b"))),
      )

    val decoded = codec.decodeRequest(request)

    decoded shouldBe expected
  }

  @Test
  fun `retain an empty list argument`() {
    val request =
      """
      {
        "method": "run_capability",
        "id": "a",
        "args": {"tags": []}
      }
      """
    val expected = Request.Call(action = "a", args = mapOf("tags" to RawArg.StringList(emptyList())))

    val decoded = codec.decodeRequest(request)

    decoded shouldBe expected
  }
}
