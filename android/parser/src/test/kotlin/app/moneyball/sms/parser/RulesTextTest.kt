package app.moneyball.sms.parser

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class RulesTextTest {
    @Test fun `a full line is read`() {
        val r = RulesText.parse("swiggy, zomato > Dining > Order-in > Food delivery")
        assertEquals(emptyList(), r.problems)
        val rule = r.rules.single()
        assertEquals(listOf("swiggy", "zomato"), rule.keywords)
        assertEquals("Dining", rule.category)
        assertEquals("Order-in", rule.subcategory)
        assertEquals("Food delivery", rule.merchant)
        assertEquals(false, rule.anywhere)
    }

    @Test fun `subcategory and merchant are optional and a star means anywhere`() {
        val r = RulesText.parse("# comment\n\n* electricity bill > Utilities\nuber > Transport > Cabs")
        assertEquals(emptyList(), r.problems)
        assertEquals(2, r.rules.size)
        assertEquals(true, r.rules[0].anywhere)
        assertNull(r.rules[0].subcategory)
        assertEquals("Cabs", r.rules[1].subcategory)
        assertNull(r.rules[1].merchant)
    }

    @Test fun `bad lines are reported with their number and the rest still load`() {
        val r = RulesText.parse("uber > Transport\nnonsense\n > Transport\na > b > c > d > e\nola > Transport")
        assertEquals(2, r.rules.size)
        assertEquals(listOf("Line 2", "Line 3", "Line 4").map { it }, r.problems.map { it.substringBefore(":") })
    }

    @Test fun `the default rules survive a round trip through text`() {
        for (rules in listOf(DefaultRules.debit, DefaultRules.credit)) {
            val back = RulesText.parse(RulesText.format(rules))
            assertEquals(emptyList(), back.problems)
            assertEquals(rules, back.rules)
        }
    }
}
