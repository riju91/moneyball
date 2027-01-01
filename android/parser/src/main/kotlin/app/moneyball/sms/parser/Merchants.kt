package app.moneyball.sms.parser

/** Pulls out who was paid (or who paid), and tidies the name for use as a description. */
internal object Merchants {
    // where a name ends: a word that starts the next fact, a bracket, or the end of a sentence
    private const val END = """(?=\s+(?:on|at|ref(?:no)?|upi|utr|txn|via|using|from|vide|dated|is|has|for|avl|avail|bal|not you|if not|call|to)\b|\s*[(;,]|\.(?:\s|$)|\s*-\s|$)"""
    private val at = Regex("""\bat\s+(.{2,60}?)$END""", RegexOption.IGNORE_CASE)
    private val to = Regex("""\b(?:to|towards)\s+(?:vpa\s+)?(.{2,60}?)$END""", RegexOption.IGNORE_CASE)
    private val from = Regex("""\bfrom\s+(?:vpa\s+)?(.{2,60}?)$END""", RegexOption.IGNORE_CASE)
    private val notAName = Regex("""^(?:your|a/c|ac|acct|account|card|xx|x\d|\*|bank|the same)\b|^\d+$""", RegexOption.IGNORE_CASE)

    fun find(text: String, direction: Direction): String? {
        val order = if (direction == Direction.DEBIT) listOf(at, to) else listOf(from)
        for (re in order) {
            for (m in re.findAll(text)) {
                val c = clean(m.groupValues[1])
                if (c.length >= 2 && !notAName.containsMatchIn(c)) return c
            }
        }
        return null
    }

    /** "swiggy@icici" -> "swiggy"; "SWIGGY*ORDER 4412" -> "SWIGGY ORDER"; shouting names are title-cased. */
    fun clean(raw: String): String {
        var s = raw.trim().trim('.', ',', ':', ';', '-', ' ')
        val at = s.indexOf('@')
        if (at > 0 && !s.contains(' ')) s = s.substring(0, at)
        s = s.replace('*', ' ').replace('_', ' ').replace(Regex("""\s+"""), " ")
        s = s.replace(Regex("""\s+\d{5,}$"""), "") // trailing reference numbers
        s = s.trim()
        if (s.length > 2 && s == s.uppercase() && s.any { it.isLetter() }) {
            s = s.lowercase().split(' ').joinToString(" ") { w -> w.replaceFirstChar { it.uppercase() } }
        }
        return s.take(80)
    }
}
