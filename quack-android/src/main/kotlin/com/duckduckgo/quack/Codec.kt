package com.duckduckgo.quack

import com.duckduckgo.quack.QuackAction.Param.Presence
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import org.json.JSONTokener

internal class Codec {
  fun decodeRequest(line: String): Request {
    val frame = parseJson(line) as? JSONObject ?: return Request.Malformed("request is not a JSON object")
    val method = frame.opt("method", "") ?: return Request.Malformed("malformed request")
    val action = frame.opt("id", "") ?: return Request.Malformed("malformed request")
    val args = frame.opt("args", JSONObject()) ?: return Request.Malformed("malformed request")
    return when (method) {
      "list_capabilities" -> decodeDescribe()
      "run_capability" -> decodeCall(action, args)
      else -> Request.Malformed("unknown method '$method'")
    }
  }

  fun encode(frame: Frame): String {
    val body =
      when (frame) {
        is Frame.Hello -> encodeHello(frame)
        is Frame.Log -> encodeLog(frame)
        is Frame.Outcome.Ok -> encodeOkOutcome(frame)
        is Frame.Catalog -> encodeCatalog(frame)
        is Frame.Outcome.Error -> encodeErrorOutcome(frame)
      }.toString()
    val data =
      when (frame) {
        is Frame.Log -> frame.data
        is Frame.Outcome.Ok -> frame.data
        is Frame.Outcome.Error -> frame.data
        else -> null
      }
    // Insert validated data directly so JSONObject cannot round numeric tokens through platform number types.
    return if (data == null) body else body.dropLast(1) + ",\"data\":" + data.text + "}"
  }

  fun parseData(text: String): ExactJson? = ExactJson.parse(text)

  private fun parseJson(text: String): Any? =
    try {
      val parser = JSONTokener(text)
      val value = parser.nextValue()
      if (parser.nextClean() == '\u0000') value else null
    } catch (_: JSONException) {
      null
    }

  private fun decodeDescribe(): Request.Describe = Request.Describe

  private fun decodeCall(action: String, args: JSONObject): Request {
    val values = mutableMapOf<String, RawArg>()
    for (key in args.keys()) {
      values[key] = rawArg(args.get(key)) ?: return Request.Malformed("argument '$key' is not a string or an array of strings")
    }
    return Request.Call(action, values)
  }

  private fun encodeHello(frame: Frame.Hello): JSONObject =
    JSONObject()
      .put(
        "hello",
        JSONObject()
          .put("protocol", PROTOCOL_VERSION)
          .put("app", JSONObject().put("package", frame.packageName).put("version", frame.version)),
      )

  private fun encodeLog(frame: Frame.Log): JSONObject = messageBody(frame.message).put("type", "log")

  private fun encodeOkOutcome(frame: Frame.Outcome.Ok): JSONObject = messageBody(frame.message).put("type", "result").put("status", "ok")

  private fun encodeCatalog(frame: Frame.Catalog): JSONObject =
    JSONObject().put("result", JSONObject().put("capabilities", JSONArray(frame.actions.map(::actionBody))))

  private fun encodeErrorOutcome(frame: Frame.Outcome.Error): JSONObject =
    messageBody(frame.message).put("type", "result").put("status", "error").put("code", frame.code.wireName)

  private fun rawArg(value: Any): RawArg? {
    return when (value) {
      is String -> RawArg.Single(value)
      is JSONArray -> {
        val values = mutableListOf<String>()
        for (i in 0 until value.length()) values += value.get(i) as? String ?: return null
        RawArg.StringList(values)
      }
      else -> null
    }
  }

  private fun messageBody(message: String): JSONObject = JSONObject().put("message", message)

  private fun actionBody(action: QuackAction): JSONObject =
    JSONObject()
      .put("kind", "action")
      .put("id", action.id)
      .put("description", action.description)
      .put(
        "params",
        JSONArray(
          action.params.map { param ->
            JSONObject()
              .put("name", param.name)
              .put("type", param.type.wireName)
              .put("choices", (param.type as? QuackAction.Param.Type.Enum)?.wireChoices?.let(::JSONArray))
              .put("hints", param.hints.takeIf { it.isNotEmpty() }?.let(::JSONArray))
              .put("env", param.env)
              .put("required", param.presence is Presence.Required)
              .put("default", (param.presence as? Presence.Default)?.value?.let(::defaultBody))
              .put("description", param.description)
          },
        ),
      )

  private fun defaultBody(value: Any): Any =
    when (value) {
      is List<*> -> JSONArray(value)
      is Enum<*> -> enumCaseKey(value.name)
      else -> value
    }
}

// A missing field uses its declared default. Explicit JSON null and wrong types are malformed.
private inline fun <reified T : Any> JSONObject.opt(name: String, default: T): T? {
  val value = opt(name)
  return if (value === null) default else value as? T
}

private const val PROTOCOL_VERSION = 1
