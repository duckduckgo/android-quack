package com.duckduckgo.quack

import com.duckduckgo.quack.QuackAction.Param
import io.kotest.assertions.throwables.shouldThrow
import io.kotest.matchers.nulls.shouldBeNull
import io.kotest.matchers.shouldBe
import org.junit.Test

class DirectExecutionTest {
  @Test
  fun `read a given value`() {
    val name = Param.string("name").required()
    val args = FakeAction(params = listOf(name)).args().with(name, "Bob")

    val value = args[name]

    value shouldBe "Bob"
  }

  @Test
  fun `fall back to the default of a param without a value`() {
    val times = Param.int("times").withDefault(2)
    val args = FakeAction(params = listOf(times)).args()

    val value = args[times]

    value shouldBe 2
  }

  @Test
  fun `reject nonfinite double defaults`() {
    for (value in listOf(Double.NaN, Double.POSITIVE_INFINITY, Double.NEGATIVE_INFINITY)) {
      shouldThrow<IllegalArgumentException> { Param.double("ratio").withDefault(value) }
    }
  }

  @Test
  fun `read finite double defaults`() {
    for (value in listOf(0.0, -0.5, Double.MIN_VALUE, Double.MAX_VALUE, -Double.MAX_VALUE)) {
      val ratio = Param.double("ratio").withDefault(value)
      val args = FakeAction(params = listOf(ratio)).args()

      args[ratio] shouldBe value
    }
  }

  @Test
  fun `read null for an optional param without a value`() {
    val loud = Param.boolean("loud")
    val args = FakeAction(params = listOf(loud)).args()

    val value = args[loud]

    value.shouldBeNull()
  }

  @Test
  fun `fail to read a required param without a value`() {
    val name = Param.string("name").required()
    val args = FakeAction(params = listOf(name)).args()

    shouldThrow<IllegalArgumentException> { args[name] }
  }

  @Test
  fun `fail to give a value for a param the action does not declare`() {
    val args = FakeAction().args()
    val undeclared = Param.string("other")

    shouldThrow<IllegalArgumentException> { args.with(undeclared, "value") }
  }

  @Test
  fun `keep the last value given for a param`() {
    val times = Param.int("times").withDefault(2)
    val args = FakeAction(params = listOf(times)).args().with(times, 3)

    val value = args.with(times, 5)[times]

    value shouldBe 5
  }

  @Test
  fun `leave the original args unchanged`() {
    val loud = Param.boolean("loud")
    val original = FakeAction(params = listOf(loud)).args()

    original.with(loud, true)

    original[loud].shouldBeNull()
  }

  @Test
  fun `environment binding leaves an omitted optional argument null in direct calls`() {
    val param: Param<String?> = Param.string("name").env("PATH")
    val args = FakeAction(params = listOf(param)).args()

    val value = args[param]

    value.shouldBeNull()
  }

  @Test
  fun `environment binding preserves the default in direct calls`() {
    val param = Param.string("name").env("PATH").withDefault("Duck")
    val args = FakeAction(params = listOf(param)).args()

    val value = args[param]

    value shouldBe "Duck"
  }

  @Test
  fun `environment binding preserves explicit values in direct calls`() {
    val param = Param.string("name").required().env("PATH")
    val args = FakeAction(params = listOf(param)).args()

    val value = args.with(param, "Duck")[param]

    value shouldBe "Duck"
  }

  @Test
  fun `environment binding does not satisfy a required argument in direct calls`() {
    val param = Param.string("name").required().env("PATH")
    val args = FakeAction(params = listOf(param)).args()

    shouldThrow<IllegalArgumentException> { args[param] }
  }

  @Test
  fun `keep environment binding when applying parameter modifiers`() {
    val param = Param.string("name").env("QUACK_NAME")

    val required = param.required()
    val fallback = param.withDefault("Duck")
    val suggested = param.hints(listOf("Duck"))

    required.env shouldBe "QUACK_NAME"
    fallback.env shouldBe "QUACK_NAME"
    suggested.env shouldBe "QUACK_NAME"
  }

  @Test
  fun `defer malformed environment name validation until server construction`() {
    val names = listOf("", "1TOKEN", "A-B", "A B", "é")

    for (name in names) {
      val param = Param.string("p").env(name)

      param.env shouldBe name
    }
  }
}
