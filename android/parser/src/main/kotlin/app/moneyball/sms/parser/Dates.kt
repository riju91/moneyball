package app.moneyball.sms.parser

import java.time.DateTimeException
import java.time.LocalDate

/** Reads the transaction date from the text. Indian order (day, month, year) only. */
internal object Dates {
    private val months = listOf("jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec")
    private const val MON = "(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*"

    private val iso = Regex("""(?<!\d)(\d{4})-(\d{2})-(\d{2})(?!\d)""")
    private val numeric = Regex("""(?<![\d.])(\d{1,2})[-/.](\d{1,2})[-/.](\d{4}|\d{2})(?![\d])""")
    private val dayMonthName = Regex("""(?<!\d)(\d{1,2})(?:st|nd|rd|th)?[\s\-,]*$MON\.?[\s\-,]*(\d{4}|\d{2})(?!\d)""", RegexOption.IGNORE_CASE)
    private val monthNameDay = Regex("""$MON\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+(\d{4})(?!\d)""", RegexOption.IGNORE_CASE)

    private class Hit(val pos: Int, val date: LocalDate)

    /**
     * The first plausible date in the text. A date far from the day the message arrived is more
     * likely a due date or a statement period, so it is ignored and the caller uses the arrival day.
     */
    fun find(text: String, received: LocalDate): LocalDate? {
        val hits = mutableListOf<Hit>()
        iso.findAll(text).forEach { m -> date(m.groupValues[1].toInt(), m.groupValues[2].toInt(), m.groupValues[3].toInt())?.let { hits += Hit(m.range.first, it) } }
        numeric.findAll(text).forEach { m ->
            date(year(m.groupValues[3]), m.groupValues[2].toInt(), m.groupValues[1].toInt())?.let { hits += Hit(m.range.first, it) }
        }
        dayMonthName.findAll(text).forEach { m ->
            date(year(m.groupValues[3]), month(m.groupValues[2]), m.groupValues[1].toInt())?.let { hits += Hit(m.range.first, it) }
        }
        monthNameDay.findAll(text).forEach { m ->
            date(m.groupValues[3].toInt(), month(m.groupValues[1]), m.groupValues[2].toInt())?.let { hits += Hit(m.range.first, it) }
        }
        return hits.sortedBy { it.pos }.map { it.date }
            .firstOrNull { !it.isBefore(received.minusDays(45)) && !it.isAfter(received.plusDays(2)) }
    }

    private fun year(s: String): Int = if (s.length == 2) 2000 + s.toInt() else s.toInt()
    private fun month(name: String): Int = months.indexOf(name.lowercase().take(3)) + 1
    private fun date(y: Int, m: Int, d: Int): LocalDate? = try { LocalDate.of(y, m, d) } catch (_: DateTimeException) { null }
}
