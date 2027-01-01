package app.moneyball.sms.parser

import java.security.MessageDigest
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/**
 * Turns one text message into a draft expense, or says why it is not one.
 * It is deliberately cautious: a skipped message costs a minute of typing, while a wrong draft
 * costs a review. Everything here is a guess that the person confirms on the Drafts page.
 */
class SmsParser(private val settings: ParserSettings = ParserSettings(), private val zone: ZoneId = ZoneId.systemDefault()) {

    /**
     * [ordinal] tells apart two identical texts from the same sender: the first is 1, the next 2, and so on.
     * Callers keep the count; without repeats it is always 1.
     */
    fun parse(sms: RawSms, ordinal: Int = 1): ParseResult {
        val sender = Senders.normalize(sms.sender)
        if (sender in settings.blockedSenders) return ignored(IgnoreReason.SENDER)
        if (sender !in settings.allowedSenders && !Senders.looksLikeHeader(sms.sender)) return ignored(IgnoreReason.SENDER)

        val text = sms.body.replace(Regex("""\s+"""), " ").trim()
        if (text.isEmpty()) return ignored(IgnoreReason.NOT_A_TRANSACTION)

        val done = completed.containsMatchIn(text)
        if (otp.containsMatchIn(text) && !done) return ignored(IgnoreReason.OTP)
        if (future.containsMatchIn(text)) return ignored(IgnoreReason.REMINDER)
        if (failed.containsMatchIn(text)) return ignored(IgnoreReason.FAILED)
        if (promo.containsMatchIn(text) && !done) return ignored(IgnoreReason.PROMOTION)

        val amount = Amounts.find(text)
            ?: return ignored(if (Amounts.hasForeignAmount(text)) IgnoreReason.FOREIGN_CURRENCY else IgnoreReason.NO_AMOUNT)
        val direction = Instruments.direction(text) ?: return ignored(IgnoreReason.NOT_A_TRANSACTION)
        if (direction == Direction.CREDIT && !settings.includeCredits) return ignored(IgnoreReason.CREDIT)
        if (direction == Direction.DEBIT && atm.containsMatchIn(text) && !settings.includeAtm) return ignored(IgnoreReason.ATM)

        val received: LocalDate = Instant.ofEpochMilli(sms.receivedAtMillis).atZone(zone).toLocalDate()
        val date = Dates.find(text, received) ?: received
        val bank = Senders.bankFor(sms.sender, text)
        val instrument = Instruments.find(text, sms.sender, bank)
        val counterparty = Merchants.find(text, direction)

        val rules = if (direction == Direction.DEBIT) settings.debitRules else settings.creditRules
        val rule = guess(rules, counterparty, text, direction)

        val description = rule?.merchant ?: counterparty ?: fallbackDescription(direction, instrument.type, atm.containsMatchIn(text))
        val name = when {
            instrument.unknownCard -> instrument.last4?.let { "Card ••$it" }
            else -> null
        }
        return ParseResult.Candidate(
            DraftCandidate(
                date = date, amount = amount, direction = direction,
                description = description.take(200),
                category = rule?.category, subcategory = rule?.subcategory,
                methodType = instrument.type, methodLast4 = instrument.last4.takeIf { instrument.type?.isCard == true },
                methodName = name, bank = bank,
                externalId = externalId(sender, sms.body, ordinal), sender = sender,
                counterparty = counterparty,
            ),
        )
    }

    private fun guess(rules: List<CategoryRule>, counterparty: String?, text: String, direction: Direction): CategoryRule? {
        val name = counterparty?.lowercase()
        // payments are matched on who was paid; credits, and rules marked "anywhere", on the whole message
        val lower = text.lowercase()
        for (r in rules) {
            val inName = name != null && r.keywords.any { containsWord(name, it) }
            val inText = (r.anywhere || direction == Direction.CREDIT) && r.keywords.any { containsWord(lower, it) }
            if (inName || inText) return r
        }
        return null
    }

    private fun fallbackDescription(direction: Direction, type: MethodType?, atm: Boolean): String = when {
        atm -> "ATM cash withdrawal"
        direction == Direction.CREDIT -> "Money received"
        type != null -> "${type.label} payment"
        else -> "Bank payment"
    }

    private fun ignored(reason: IgnoreReason): ParseResult = ParseResult.Ignored(reason)

    private fun containsWord(haystack: String, keyword: String): Boolean {
        val k = keyword.lowercase().trim()
        if (k.isEmpty()) return false
        var from = 0
        while (true) {
            val i = haystack.indexOf(k, from)
            if (i < 0) return false
            val before = if (i == 0) ' ' else haystack[i - 1]
            val after = if (i + k.length >= haystack.length) ' ' else haystack[i + k.length]
            if (!before.isLetterOrDigit() && !after.isLetterOrDigit()) return true
            from = i + 1
        }
    }

    companion object {
        private val I = RegexOption.IGNORE_CASE
        private val completed = Regex("""\b(debited|credited|spent|withdrawn|paid|transferred|deposited|received|purchase|purchased|sent|deducted|charged|refund(?:ed)?)\b""", I)
        private val otp = Regex("""\botp\b|one[\s-]?time (?:password|pin)|verification code|\bpasscode\b|\bcvv\b""", I)
        private val future = Regex("""will be (?:debited|charged|deducted|auto[- ]?debited)|to be debited|is due\b|payment due|due (?:on|by|date)|min(?:imum)? (?:amt|amount) due|\bscheduled\b|\bupcoming\b|\breminder\b|\bstatement\b|\bmandate\b""", I)
        private val failed = Regex("""\bfail(?:ed|ure)?\b|declined|unsuccessful|not (?:processed|successful|completed)|insufficient|could not be|was rejected|\brejected\b|\bunable to\b""", I)
        private val promo = Regex("""\boffer\b|discount|apply now|pre-?approved|loan up to|congratulations|limited time|\bwin\b|click here|bit\.ly|t\.me/|\bavail\b|\bemi\b.*\bat\b|% off|\bsale\b|download the app""", I)
        private val atm = Regex("""\batm\b|cash withdrawal|cash wdl|\bnwd\b|\bcwdr\b""", I)

        /**
         * Built from the sender and the text only. The time is left out on purpose: the system tells the
         * live receiver and the inbox reader slightly different arrival times for the same message, and an
         * id that included it would make every rescan look like new messages.
         */
        fun externalId(senderNormalized: String, body: String, ordinal: Int = 1): String {
            val md = MessageDigest.getInstance("SHA-256")
            val bytes = md.digest("$senderNormalized|${body.trim()}|$ordinal".toByteArray(Charsets.UTF_8))
            return "sms-" + bytes.take(16).joinToString("") { "%02x".format(it) }
        }
    }
}
