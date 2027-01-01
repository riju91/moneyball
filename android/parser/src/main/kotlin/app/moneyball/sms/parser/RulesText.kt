package app.moneyball.sms.parser

/**
 * The category rules as plain text the person can edit, one rule per line:
 *
 *     keyword, keyword > Category > Subcategory > Clean merchant name
 *
 * Subcategory and merchant name are optional. A line starting with `*` also looks for its
 * keywords in the rest of the message, not only in the name of who was paid.
 * Blank lines and lines starting with `#` are ignored.
 */
object RulesText {
    class Result(val rules: List<CategoryRule>, val problems: List<String>)

    fun parse(text: String): Result {
        val rules = mutableListOf<CategoryRule>()
        val problems = mutableListOf<String>()
        text.lines().forEachIndexed { i, raw ->
            var line = raw.trim()
            if (line.isEmpty() || line.startsWith("#")) return@forEachIndexed
            val anywhere = line.startsWith("*")
            if (anywhere) line = line.removePrefix("*").trim()
            val parts = line.split(">").map { it.trim() }
            val keywords = parts[0].split(",").map { it.trim() }.filter { it.isNotEmpty() }
            when {
                parts.size < 2 || parts[1].isEmpty() -> problems += "Line ${i + 1}: needs keywords > Category"
                keywords.isEmpty() -> problems += "Line ${i + 1}: no keywords before the first >"
                parts.size > 4 -> problems += "Line ${i + 1}: too many > separators"
                else -> rules += CategoryRule(
                    keywords = keywords, category = parts[1],
                    subcategory = parts.getOrNull(2)?.ifEmpty { null },
                    merchant = parts.getOrNull(3)?.ifEmpty { null },
                    anywhere = anywhere,
                )
            }
        }
        return Result(rules, problems)
    }

    fun format(rules: List<CategoryRule>): String = rules.joinToString("\n") { r ->
        val tail = buildList {
            add(r.category)
            if (r.subcategory != null || r.merchant != null) add(r.subcategory.orEmpty())
            if (r.merchant != null) add(r.merchant)
        }
        (if (r.anywhere) "* " else "") + r.keywords.joinToString(", ") + " > " + tail.joinToString(" > ")
    }
}
