package app.moneyball.sms.parser

import java.math.BigDecimal
import java.math.RoundingMode

/** Finds the amount of the transaction, skipping balances and limits quoted in the same text. */
internal object Amounts {
    private const val NUM = """(\d{1,3}(?:,\d{2,3})+(?:\.\d{1,2})?|\d+(?:\.\d{1,2})?)"""
    private val prefixed = Regex("""(?<![A-Za-z0-9])(?:rs\.?|inr|₹|rupees)\s*[:\-]?\s*$NUM""", RegexOption.IGNORE_CASE)
    // some banks write "debited by 500.0" with no currency sign
    private val afterVerb = Regex(
        """\b(?:debited|credited|spent|paid|sent|received|withdrawn|purchase of|payment of|txn of|transaction of)\s+(?:by|for|of|with)?\s*(?:rs\.?|inr|₹)?\s*$NUM""",
        RegexOption.IGNORE_CASE,
    )
    private val foreign = Regex("""(?<![A-Za-z])(?:usd|eur|gbp|aed|sgd|cad|aud|jpy|chf|thb|myr|\$|£|€)\s*\d""", RegexOption.IGNORE_CASE)
    /** a balance, limit or due amount is not the transaction */
    private val notTheAmount = Regex("""bal|avl|avail|limit|lmt|outstanding|\bdue\b|o/s|min(?:imum)?\s+amt""", RegexOption.IGNORE_CASE)

    private class Hit(val start: Int, val value: String)

    fun find(text: String): BigDecimal? {
        val hits = buildList {
            prefixed.findAll(text).forEach { add(Hit(it.range.first, it.groupValues[1])) }
            afterVerb.findAll(text).forEach { add(Hit(it.groups[1]!!.range.first, it.groupValues[1])) }
        }.sortedBy { it.start }
        for (h in hits) {
            val before = text.substring(maxOf(0, h.start - 24), h.start)
            if (notTheAmount.containsMatchIn(before)) continue
            val v = parse(h.value) ?: continue
            if (v.signum() > 0) return v
        }
        return null
    }

    fun hasForeignAmount(text: String): Boolean = foreign.containsMatchIn(text)

    private fun parse(s: String): BigDecimal? =
        runCatching { BigDecimal(s.replace(",", "")).setScale(2, RoundingMode.HALF_UP) }.getOrNull()
}
