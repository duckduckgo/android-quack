package com.duckduckgo.quack

import com.duckduckgo.quack.QuackAction.Args
import com.duckduckgo.quack.QuackAction.Outcome
import com.duckduckgo.quack.QuackAction.Output
import com.duckduckgo.quack.QuackAction.Param

internal class FakeAction(
  override val id: String = "test.action",
  override val description: String = "A test action",
  override val params: List<Param<*>> = emptyList(),
  private val run: suspend (Args, Output) -> Outcome = { _, _ -> Outcome.Ok("Done") },
) : QuackAction {
  override suspend fun run(args: Args, output: Output) = run.invoke(args, output)
}
