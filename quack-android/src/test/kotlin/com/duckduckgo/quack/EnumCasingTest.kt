package com.duckduckgo.quack

import com.duckduckgo.quack.QuackAction.Param
import io.kotest.matchers.collections.shouldContainExactly
import io.kotest.matchers.shouldBe
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Test

class EnumCasingTest {
  @Test
  fun `match shared enum casing cases`() {
    val cases = Json.parseToJsonElement(File(System.getProperty("quack.protocol"), "enum-casing.json").readText()).jsonArray
    for (element in cases) {
      val case = element.jsonObject
      val choice = case.getValue("choice").jsonPrimitive.content
      val input = case.getValue("input").jsonPrimitive.content
      val wireChoice = case.getValue("wire_choice").jsonPrimitive.content
      val matches = case.getValue("matches").jsonPrimitive.boolean

      val normalizedChoice = enumCaseKey(choice)
      val normalizedInput = enumCaseKey(input)

      normalizedChoice shouldBe wireChoice
      (normalizedInput == normalizedChoice) shouldBe matches
    }
  }

  @Test
  fun `normalize enum choices in declaration order and parse them to original constants`() {
    val param = Param.enum<UnicodeChoice>("value")
    val expectedChoices = listOf("i", "é", "σ", "k", "s", "ß", "𐐨")

    val choices = (param.type as Param.Type.Enum).wireChoices
    val parsed = expectedChoices.map { param.parse(listOf(it)) }

    choices shouldContainExactly expectedChoices
    parsed shouldContainExactly UnicodeChoice.entries
  }

  @Test
  fun `preserve original enum constants as defaults`() {
    for (choice in UnicodeChoice.entries) {
      val param = Param.enum<UnicodeChoice>("value").withDefault(choice)
      val action = FakeAction(params = listOf(param))

      val default = action.args()[param]

      default shouldBe choice
    }
  }

  private enum class UnicodeChoice {
    I,
    É,
    Σ,
    K,
    S,
    ẞ,
    `𐐀`,
  }
}
