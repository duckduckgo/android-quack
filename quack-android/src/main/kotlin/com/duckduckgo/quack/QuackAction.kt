package com.duckduckgo.quack

import com.duckduckgo.quack.android.QuackServer
import kotlin.enums.EnumEntries
import kotlin.enums.enumEntries

/**
 * An operation that a Quack client can discover and run in the app.
 *
 * Declare the action's inputs in [params] and read their typed values from [Args] in [run]. Clients use [description] and the parameter
 * descriptions to explain the action to the user.
 */
public interface QuackAction {
  /**
   * Identifies this action within the server. IDs must be nonempty, contain only ASCII letters, digits, '_', '.', and '-', and not start
   * with '-'. The server omits actions with invalid IDs unless configured to throw on misconfiguration.
   */
  public val id: String

  /** Describes what this action does. */
  public val description: String

  /**
   * The parameters accepted by this action, in the order clients should display them. Names must be unique within the action.
   *
   * Keep this list, its parameter instances, and the action's ID stable after building a server. The server validates declarations at build
   * time and retains the action instance.
   */
  public val params: List<Param<*>>

  /**
   * Runs this action with parsed [args] and an [output] for logs.
   *
   * The server invokes this method on the dispatcher configured by [QuackServer.Builder.actionDispatcher]. Calls can overlap, including
   * calls to the same action instance. Actions must synchronize access to shared dependencies. Disconnecting the client requests
   * cancellation of the request's coroutine and its structured children. Cancellation is cooperative and does not undo completed effects.
   *
   * Return [Outcome.Error] to reject a request with a message. The server reports thrown exceptions and nonfatal errors as failures,
   * including an action's own timeout when the request is still active. Request cancellation and [VirtualMachineError] propagate instead of
   * producing an outcome.
   */
  public suspend fun run(args: Args, output: Output): Outcome

  /**
   * A named, typed input to an action.
   *
   * Factory methods create optional parameters whose values are null when omitted. Use [required] or [withDefault] to obtain a parameter
   * with a non-null value. Modifiers return new parameter instances. Include the final instance in [QuackAction.params] and use that same
   * instance to read its value from [Args]. Names and enum choices are validated when a server is built.
   */
  public class Param<T>
  internal constructor(
    /** The parameter name. It must be nonempty, contain no whitespace or '=', and not start with '-'. */
    public val name: String,
    /** Describes the value the caller should supply. */
    public val description: String,
    internal val type: Type,
    internal val presence: Presence,
    internal val hints: List<String> = emptyList(),
    internal val env: String? = null,
    internal val parse: (List<String>) -> T?,
  ) {

    internal sealed class Type(val wireName: kotlin.String) {
      open val expected: kotlin.String
        get() = wireName

      open val isList: kotlin.Boolean
        get() = false

      data object String : Type("string")

      data object Int : Type("int")

      data object Long : Type("long")

      data object Double : Type("double")

      data object Boolean : Type("boolean")

      data object StringList : Type("string_list") {
        override val isList: kotlin.Boolean
          get() = true
      }

      class Enum(val choices: List<kotlin.String>) : Type("enum") {
        val wireChoices = choices.map(::enumCaseKey)

        override val expected: kotlin.String
          get() = "one of ${wireChoices.joinToString()}"
      }
    }

    internal sealed interface Presence {
      data object Optional : Presence

      data object Required : Presence

      data class Default(val value: Any) : Presence
    }

    public companion object {
      /** Returns an optional string parameter. */
      public fun string(name: String, description: String = ""): Param<String?> = scalar(name, Type.String, description) { it }

      /** Returns an optional signed 32-bit integer parameter. */
      public fun int(name: String, description: String = ""): Param<Int?> = scalar(name, Type.Int, description, String::toIntOrNull)

      /** Returns an optional signed 64-bit integer parameter. */
      public fun long(name: String, description: String = ""): Param<Long?> = scalar(name, Type.Long, description, String::toLongOrNull)

      /** Returns an optional floating-point parameter. Values must be finite; `NaN` and infinities are rejected. */
      public fun double(name: String, description: String = ""): Param<Double?> =
        scalar(name, Type.Double, description) { it.toDoubleOrNull()?.takeIf(Double::isFinite) }

      /** Returns an optional boolean parameter that accepts the lowercase strings `true` and `false`. */
      public fun boolean(name: String, description: String = ""): Param<Boolean?> =
        scalar(name, Type.Boolean, description, String::toBooleanStrictOrNull)

      /**
       * Returns an optional enum parameter accepting every constant of [T], in declaration order. Matching applies Unicode simple uppercase
       * followed by simple lowercase to each code point, without locale rules, normalization, or multi-character expansions. The server
       * rejects enum types with no constants or names with the same case key when it is built.
       */
      public inline fun <reified T : Enum<T>> enum(
        name: String,
        description: String = "",
      ): Param<T?> = enumParam(name, enumEntries<T>(), description)

      @PublishedApi
      internal fun <T : Enum<T>> enumParam(
        name: String,
        entries: EnumEntries<T>,
        description: String,
      ): Param<T?> {
        return scalar(name, Type.Enum(entries.map { it.name }), description) { raw ->
          val key = enumCaseKey(raw)
          entries.firstOrNull { enumCaseKey(it.name) == key }
        }
      }

      /**
       * Returns an optional list of strings. CLI callers supply a JSON array, as in `tags='["a","b"]'`. The shell quotes preserve the JSON
       * quotes. An explicit empty list, `tags='[]'`, is distinct from an omitted argument, whose value is null.
       */
      public fun stringList(name: String, description: String = ""): Param<List<String>?> =
        Param(name = name, type = Type.StringList, presence = Presence.Optional, description = description) { it }

      private fun <T> scalar(
        name: String,
        type: Type,
        description: String,
        parse: (String) -> T?,
      ): Param<T?> = Param(name = name, type = type, presence = Presence.Optional, description = description) { parse(it.single()) }
    }
  }

  /** Typed argument values for one action. Use the parameter instances declared in [QuackAction.params] to read or replace values. */
  public class Args internal constructor(private val action: QuackAction, private val values: Map<String, Any>) {
    /**
     * Returns the supplied value for [param], its default if omitted, or null if it is optional and has no value.
     *
     * @throws IllegalArgumentException if [param] is not the same instance as one of the action's declared parameters, or is required and
     *   has no value.
     */
    public operator fun <T> get(param: Param<T>): T {
      requireDeclared(param)
      val value =
        values[param.name]
          ?: when (val presence = param.presence) {
            Param.Presence.Optional -> null
            Param.Presence.Required -> throw IllegalArgumentException("Required param '${param.name}' has no value")
            is Param.Presence.Default -> presence.value
          }
      @Suppress("UNCHECKED_CAST")
      return value as T
    }

    /**
     * Returns a copy with [value] for [param]. Passing null removes the supplied value, so [get] applies the parameter's default or absence
     * policy. Values are retained without copying or parsing. Keep mutable list values unchanged while these arguments are in use. Direct
     * calls do not apply the server's value validation, including its finite-double check.
     *
     * @throws IllegalArgumentException if [param] is not the same instance as one of the action's declared parameters.
     */
    public fun <T> with(param: Param<T>, value: T): Args {
      requireDeclared(param)
      return Args(action, values = if (value == null) values - param.name else values + (param.name to value))
    }

    private fun requireDeclared(param: Param<*>) {
      require(action.params.any { it === param }) { "Param '${param.name}' is not in the params of action '${action.id}'" }
    }
  }

  /** Sends logs while an action runs. Clients choose how to display them. */
  public interface Output {
    /**
     * Sends [message] with optional serialized JSON [data]. A null value omits data; the string `"null"` sends JSON null. When served by
     * QuackServer, data must be one strict JSON value. Numeric tokens retain their spelling. Invalid JSON fails the call.
     *
     * Output belongs to this action call. Finish child work before returning. The server serializes concurrent log calls and closes output
     * before sending the outcome. Calling this after output closes throws [IllegalStateException].
     */
    public suspend fun log(message: String, data: String? = null)
  }

  /**
   * Completes an action with a successful outcome or an expected rejection.
   *
   * Both outcomes accept optional serialized JSON data. A null value omits data; the string `"null"` sends JSON null. When served by
   * QuackServer, data must be one strict JSON value. Numeric tokens retain their spelling. Invalid JSON fails the call. Clients choose how
   * to display the message and data.
   */
  public sealed interface Outcome {
    /** Completes the action successfully with [message] and optional JSON [data]. */
    public data class Ok(val message: String, val data: String? = null) : Outcome

    /** Rejects the request with [message] and optional JSON [data]. */
    public data class Error(val message: String, val data: String? = null) : Outcome
  }
}

/** Returns a parameter that requires a value. The server rejects calls that omit it. */
public fun <T : Any> QuackAction.Param<T?>.required(): QuackAction.Param<T> =
  QuackAction.Param(
    name = name,
    type = type,
    presence = QuackAction.Param.Presence.Required,
    description = description,
    parse = parse,
    hints = hints,
    env = env,
  )

/**
 * Returns a parameter whose value is [value] when the caller omits the argument. Explicit empty strings and lists override the default.
 *
 * The parameter retains [value] without copying it. Keep mutable list defaults unchanged while the parameter is in use.
 *
 * @throws IllegalArgumentException if [value] is a nonfinite double.
 */
public fun <T : Any> QuackAction.Param<T?>.withDefault(value: T): QuackAction.Param<T> {
  require(value !is Double || value.isFinite()) { "Default for param '$name' must be finite" }
  return QuackAction.Param(
    name = name,
    type = type,
    presence = QuackAction.Param.Presence.Default(value),
    description = description,
    parse = parse,
    hints = hints,
    env = env,
  )
}

/** Returns a parameter with suggestions for CLI input. Suggestions retain [values] order without duplicates and do not restrict input. */
public fun QuackAction.Param<String?>.hints(values: List<String>): QuackAction.Param<String?> = withHints(values)

/** Returns a parameter with suggestions for CLI input. Suggestions retain [values] order without duplicates and do not restrict input. */
@JvmName("hintsOfNonNull") public fun QuackAction.Param<String>.hints(values: List<String>): QuackAction.Param<String> = withHints(values)

private fun <T> QuackAction.Param<T>.withHints(values: List<String>): QuackAction.Param<T> =
  QuackAction.Param(
    name = name,
    type = type,
    presence = presence,
    description = description,
    parse = parse,
    hints = values.distinct(),
    env = env,
  )

/**
 * Returns arguments with no supplied values for direct action calls. Defaults and optional nulls are resolved when values are read. Reading
 * an omitted required value throws [IllegalArgumentException]. No environment lookup or server declaration validation occurs.
 */
public fun QuackAction.args(): QuackAction.Args = QuackAction.Args(this, emptyMap())

/**
 * Returns a parameter that asks Quack hosts to use the environment variable [name] when the argument is omitted.
 *
 * Empty environment values are ignored. The host resolves the value before sending the request; the Android server does not read the host
 * environment. An omitted argument still uses its declared default or presence policy if the host supplies no value.
 *
 * Names must match `[A-Za-z_][A-Za-z0-9_]*`, such as `API_TOKEN`. When a server is built, it logs and omits actions with invalid bindings,
 * or throws if [QuackServer.Builder.throwOnMisconfiguration] is enabled.
 */
public fun <T> QuackAction.Param<T>.env(name: String): QuackAction.Param<T> =
  QuackAction.Param(
    name = this.name,
    description = description,
    type = type,
    presence = presence,
    hints = hints,
    env = name,
    parse = parse,
  )

// Match and advertise the same code-point spelling without String.lowercase() expansions such as İ to i plus combining dot.
internal fun enumCaseKey(value: String): String = buildString {
  value.codePoints().forEach { appendCodePoint(Character.toLowerCase(Character.toUpperCase(it))) }
}
