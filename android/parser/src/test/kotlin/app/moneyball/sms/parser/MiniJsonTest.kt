package app.moneyball.sms.parser

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MiniJsonTest {
    @Test fun `values of every kind`() {
        val v = MiniJson.parse(""" {"a": [1, -2.5, 1e3, true, false, null, "x"], "b": {"c": "d"}, "e": []} """) as Map<*, *>
        assertEquals(listOf(1.0, -2.5, 1000.0, true, false, null, "x"), v["a"])
        assertEquals(mapOf("c" to "d"), v["b"])
        assertEquals(emptyList<Any?>(), v["e"])
    }

    @Test fun `string escapes and surrogate pairs`() {
        assertEquals("a\"b\\c/d\n\t\u00e9", MiniJson.parse(""" "a\"b\\c\/d\n\t\u00e9" """))
        assertEquals("😀", MiniJson.parse(""" "\ud83d\ude00" """))
    }

    @Test fun `malformed text is refused`() {
        for (bad in listOf("", "{", "[1,]", "{\"a\"}", "{\"a\":1,}", "\"open", "\"bad\\q\"", "\"\\u12\"", "tru", "01x", "{\"a\":1} {", "\"raw\u0001control\"")) {
            assertNull(MiniJson.parseOrNull(bad), "accepted: $bad")
        }
    }
}
