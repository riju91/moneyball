package app.moneyball.sms.parser

/**
 * A small JSON reader, enough for the server's reference list, so this module needs no library and
 * its tests run on any JVM. Objects become Map, arrays List, numbers Double, plus String, Boolean, null.
 * Anything malformed, or nested deeper than [MAX_DEPTH], is an [IllegalArgumentException].
 */
internal object MiniJson {
    private const val MAX_DEPTH = 20

    fun parse(text: String): Any? {
        val r = Reader(text)
        r.skipSpace()
        val v = r.value(0)
        r.skipSpace()
        require(r.atEnd()) { "unexpected text after the JSON value" }
        return v
    }

    fun parseOrNull(text: String): Any? = try { parse(text) } catch (_: IllegalArgumentException) { null }

    private class Reader(private val s: String) {
        private var i = 0

        fun atEnd() = i >= s.length
        fun skipSpace() { while (i < s.length && s[i].isWhitespace()) i++ }
        private fun peek(): Char = if (i < s.length) s[i] else throw IllegalArgumentException("unexpected end")
        private fun expect(c: Char) { require(peek() == c) { "expected '$c' at $i" }; i++ }

        fun value(depth: Int): Any? {
            require(depth <= MAX_DEPTH) { "too deep" }
            skipSpace()
            return when (val c = peek()) {
                '{' -> obj(depth)
                '[' -> arr(depth)
                '"' -> str()
                't' -> literal("true", true)
                'f' -> literal("false", false)
                'n' -> literal("null", null)
                else -> if (c == '-' || c.isDigit()) num() else throw IllegalArgumentException("unexpected '$c' at $i")
            }
        }

        private fun literal(word: String, v: Any?): Any? {
            require(s.startsWith(word, i)) { "bad literal at $i" }
            i += word.length
            return v
        }

        private fun num(): Double {
            val start = i
            if (peek() == '-') i++
            while (i < s.length && (s[i].isDigit() || s[i] in ".eE+-")) i++
            return s.substring(start, i).toDoubleOrNull() ?: throw IllegalArgumentException("bad number at $start")
        }

        private fun str(): String {
            expect('"')
            val sb = StringBuilder()
            while (true) {
                val c = peek(); i++
                when {
                    c == '"' -> return sb.toString()
                    c == '\\' -> {
                        when (val e = peek().also { i++ }) {
                            '"', '\\', '/' -> sb.append(e)
                            'b' -> sb.append('\b'); 'f' -> sb.append('\u000c'); 'n' -> sb.append('\n')
                            'r' -> sb.append('\r'); 't' -> sb.append('\t')
                            'u' -> {
                                require(i + 4 <= s.length) { "short \\u escape" }
                                sb.append(s.substring(i, i + 4).toIntOrNull(16)?.toChar() ?: throw IllegalArgumentException("bad \\u escape"))
                                i += 4 // a surrogate pair arrives as two escapes and joins up in the builder
                            }
                            else -> throw IllegalArgumentException("bad escape \\$e")
                        }
                    }
                    c < ' ' -> throw IllegalArgumentException("raw control character in a string")
                    else -> sb.append(c)
                }
            }
        }

        private fun arr(depth: Int): List<Any?> {
            expect('[')
            val out = ArrayList<Any?>()
            skipSpace()
            if (peek() == ']') { i++; return out }
            while (true) {
                out.add(value(depth + 1))
                skipSpace()
                when (val c = peek().also { i++ }) {
                    ',' -> continue
                    ']' -> return out
                    else -> throw IllegalArgumentException("expected ',' or ']' but got '$c'")
                }
            }
        }

        private fun obj(depth: Int): Map<String, Any?> {
            expect('{')
            val out = LinkedHashMap<String, Any?>()
            skipSpace()
            if (peek() == '}') { i++; return out }
            while (true) {
                skipSpace()
                val k = str()
                skipSpace(); expect(':')
                out[k] = value(depth + 1)
                skipSpace()
                when (val c = peek().also { i++ }) {
                    ',' -> continue
                    '}' -> return out
                    else -> throw IllegalArgumentException("expected ',' or '}' but got '$c'")
                }
            }
        }
    }
}
