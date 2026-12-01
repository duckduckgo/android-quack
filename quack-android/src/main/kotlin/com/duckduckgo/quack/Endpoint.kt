package com.duckduckgo.quack

import com.duckduckgo.quack.QuackAction.Param.Presence
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.buffer
import kotlinx.coroutines.flow.channelFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

internal class Endpoint(
  actions: List<QuackAction>,
  hello: Frame.Hello,
  private val codec: Codec,
  private val actionDispatcher: CoroutineDispatcher,
  private val logger: QuackLogger,
) {
  private val actions = actions.associateBy(QuackAction::id)

  val hello = codec.encode(hello)

  // Actions can send logs from their configured dispatcher, so use channelFlow to cross coroutine contexts.
  // The rendezvous buffer hands each line to the collector before the action continues sending.
  fun serve(request: String): Flow<String> = channelFlow {
    val reply =
      when (val decoded = codec.decodeRequest(request)) {
        Request.Describe -> catalog()
        is Request.Call -> call(decoded) { frame -> send(codec.encode(frame)) }
        is Request.Malformed -> Frame.Outcome.Error(ErrorCode.BadFrame, decoded.reason)
      }
    send(codec.encode(reply))
  }
    .buffer(Channel.RENDEZVOUS)

  private fun catalog(): Frame = Frame.Catalog(actions.values.toList())

  private suspend fun call(request: Request.Call, send: suspend (Frame) -> Unit): Frame {
    val action = actions[request.action] ?: return Frame.Outcome.Error(ErrorCode.UnknownAction, "no action '${request.action}'")
    val args =
      when (val parsed = parseArgs(action, request.args)) {
        is ParsedArgs.Valid -> parsed.args
        is ParsedArgs.Invalid -> return Frame.Outcome.Error(ErrorCode.InvalidArgs, parsed.message)
      }
    return try {
      run(action, args, send)
    } catch (e: InvalidJson) {
      Frame.Outcome.Error(ErrorCode.Failed, e.message)
    } catch (e: CancellationException) {
      // Only a canceled request ends the coroutine. An action's own timeout is its failure.
      currentCoroutineContext().ensureActive()
      failed(action, e)
    } catch (e: VirtualMachineError) {
      throw e
    } catch (e: Throwable) {
      // Report nonfatal errors such as NotImplementedError as action failures. VirtualMachineError still propagates.
      failed(action, e)
    }
  }

  private fun failed(action: QuackAction, e: Throwable): Frame {
    logger.log(QuackLogger.Level.Error, "Action '${action.id}' failed", e)
    return Frame.Outcome.Error(ErrorCode.Failed, e.message ?: e.javaClass.name)
  }

  private fun parseArgs(action: QuackAction, rawArgs: Map<String, RawArg>): ParsedArgs {
    val unknown = rawArgs.keys.firstOrNull { key -> action.params.none { it.name == key } }
    if (unknown != null) return ParsedArgs.Invalid("unknown argument '$unknown'")
    val values = mutableMapOf<String, Any>()
    for (param in action.params) {
      val raw = rawArgs[param.name]
      if (raw == null) {
        if (param.presence is Presence.Required) return ParsedArgs.Invalid("missing argument '${param.name}'")
        continue
      }
      if (raw is RawArg.StringList && !param.type.isList) {
        return ParsedArgs.Invalid("'${param.name}' given more than once")
      }
      values[param.name] = param.parse(raw.values) ?: return ParsedArgs.Invalid("'${param.name}' expects ${param.type.expected}")
    }
    return ParsedArgs.Valid(QuackAction.Args(action, values))
  }

  private suspend fun run(action: QuackAction, args: QuackAction.Args, send: suspend (Frame) -> Unit): Frame {
    val outputLock = Mutex()
    var outputClosed = false
    val output =
      object : QuackAction.Output {
        override suspend fun log(message: String, data: String?) {
          outputLock.withLock {
            check(!outputClosed) { "Action output is closed" }
            val parsed = data?.let { parseData(action, it, verb = "sent") ?: throw InvalidJson("the action sent json that does not parse") }
            send(Frame.Log(message, parsed))
          }
        }
      }
    val outcome =
      try {
        withContext(actionDispatcher) { action.run(args, output) }
      } finally {
        withContext(NonCancellable) { outputLock.withLock { outputClosed = true } }
      }
    return when (outcome) {
      is QuackAction.Outcome.Ok -> okOutcome(action, outcome)
      is QuackAction.Outcome.Error ->
        Frame.Outcome.Error(
          ErrorCode.Rejected,
          outcome.message,
          outcome.data?.let {
            parseData(action, it, verb = "returned") ?: throw InvalidJson("the action returned json that does not parse")
          },
        )
    }
  }

  private fun okOutcome(action: QuackAction, ok: QuackAction.Outcome.Ok): Frame {
    val text = ok.data ?: return Frame.Outcome.Ok(ok.message, data = null)
    val data =
      parseData(action, text, verb = "returned")
        ?: return Frame.Outcome.Error(ErrorCode.Failed, "the action returned json that does not parse")
    return Frame.Outcome.Ok(ok.message, data)
  }

  private fun parseData(action: QuackAction, text: String, verb: String): ExactJson? {
    val data = codec.parseData(text)
    if (data == null) logger.log(QuackLogger.Level.Error, "Action '${action.id}' $verb json that does not parse: $text", throwable = null)
    return data
  }
}

// Aborts Output.log after parseData has logged invalid JSON. call() catches this separately to avoid logging the failure twice.
private class InvalidJson(override val message: String) : Exception(message)

private sealed interface ParsedArgs {
  class Valid(val args: QuackAction.Args) : ParsedArgs

  class Invalid(val message: String) : ParsedArgs
}
