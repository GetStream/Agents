package io.getstream.agents.android.compose

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertTrue

class MarkdownLatexTest {

    @Test
    fun parsesBlockAndInlineLatexWhilePreservingMarkdown() {
        val input = """
            ### Quadratic Formula

            For ${'$'}ax^2 + bx + c = 0${'$'} with \(a \neq 0\):

            ${'$'}${'$'}
            x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}
            ${'$'}${'$'}

            Where ${'$'}\Delta = b^2 - 4ac${'$'}.
        """.trimIndent()

        val segments = parseMarkdownWithLatex(input)
        assertEquals(3, segments.size)

        val first = assertIs<MarkdownSegment.Markdown>(segments[0])
        assertTrue(first.text.contains("### Quadratic Formula"))
        assertTrue(first.text.contains("ax²"))
        assertTrue(first.text.contains("a ≠ 0"))

        val math = assertIs<MarkdownSegment.LatexBlock>(segments[1])
        assertEquals("""x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}""", math.expression)

        val last = assertIs<MarkdownSegment.Markdown>(segments[2])
        assertTrue(last.text.contains("Δ = b²"))
    }

    @Test
    fun preservesCodeBlocksAndCurrencyAmounts() {
        val input = """
            The price is ${'$'}42 and ${'$'}19.99.

            ```kotlin
            val price = "${'$'}amount"
            val block = "${'$'}${'$'}x^2${'$'}${'$'}"
            ```

            And inline code `${'$'}E = mc^2${'$'}` stays literal.
        """.trimIndent()

        val segments = parseMarkdownWithLatex(input)
        assertEquals(1, segments.size)
        val md = assertIs<MarkdownSegment.Markdown>(segments[0])
        assertTrue(md.text.contains("${'$'}42"))
        assertTrue(md.text.contains("${'$'}19.99"))
        assertTrue(md.text.contains("val block = \"${'$'}${'$'}x^2${'$'}${'$'}\""))
        assertTrue(md.text.contains("`${'$'}E = mc^2${'$'}`"))
    }

    @Test
    fun parsesBracketDisplayMathAndAstStructures() {
        val segments = parseMarkdownWithLatex("""Solve \[\sum_{i=1}^{n} \frac{1}{i^2} = \frac{\pi^2}{6}\] now.""")
        assertEquals(3, segments.size)
        val block = assertIs<MarkdownSegment.LatexBlock>(segments[1])
        val ast = parseLatexAst(block.expression)

        val bigOp = assertIs<MathNode.BigOp>(ast[0])
        assertEquals("∑", bigOp.symbol)
        assertTrue(ast.any { it is MathNode.Fraction })

        val quad = parseLatexAst("""\frac{-b \pm \sqrt{b^2 - 4ac}}{2a}""")
        val frac = assertIs<MathNode.Fraction>(quad[0])
        val leadingMinus = assertIs<MathNode.TextRun>(frac.numerator[0])
        assertEquals("−", leadingMinus.text)
    }
}
