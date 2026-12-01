package com.duckduckgo.quack

import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

internal sealed interface Frame {
  data class Hello(val packageName: String, val version: String?) : Frame

  data class Log(val message: String, val data: ExactJson?) : Frame

  data class Catalog(val actions: List<QuackAction>) : Frame

  sealed interface Outcome : Frame {
    data class Ok(val message: String, val data: ExactJson?) : Outcome

    data class Error(val code: ErrorCode, val message: String, val data: ExactJson? = null) : Outcome
  }
}

internal enum class ErrorCode(val wireName: String) {
  BadFrame("bad_frame"),
  UnknownAction("unknown_action"),
  InvalidArgs("invalid_args"),
  Rejected("rejected"),
  Failed("failed"),
}

/** A validated JSON value with compact whitespace and the original numeric token spelling. */
internal class ExactJson private constructor(val text: String) {
  companion object {
    fun parse(text: String): ExactJson? =
      try {
        val value = Json.parseToJsonElement(text)
        if (valid(value)) ExactJson(value.toString()) else null
      } catch (_: SerializationException) {
        null
      } catch (_: IllegalArgumentException) {
        null
      }

    private fun valid(value: JsonElement): Boolean =
      when (value) {
        is JsonObject -> value.values.all(::valid)
        is JsonArray -> value.all(::valid)
        is JsonPrimitive ->
          value.isString || value === JsonNull || value.content == "true" || value.content == "false" || number.matches(value.content)
      }

    private val number = Regex("""-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?""")
  }
}
