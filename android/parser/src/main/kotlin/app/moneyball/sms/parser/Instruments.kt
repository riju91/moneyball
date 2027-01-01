package app.moneyball.sms.parser

/** Works out how the money moved: which instrument, which card, which direction. */
internal object Instruments {
    // a 12-digit reference number is a UPI reference, even when the text never says "UPI"
    private val upi = Regex("""\bupi\b|\bvpa\b|@[a-z][a-z0-9]{1,}|gpay|google pay|phonepe|paytm|\bbhim\b|\b(?:ref|rrn|utr)(?:\s*(?:no\.?|number))?\s*[:\-]?\s*\d{12}\b""", RegexOption.IGNORE_CASE)
    private val creditCard = Regex("""credit\s*card|\bcr\s*card\b|\bcc\b""", RegexOption.IGNORE_CASE)
    private val debitCard = Regex("""debit\s*card|\bdr\s*card\b|\bdc\b|atm\s*card""", RegexOption.IGNORE_CASE)
    private val anyCard = Regex("""\bcard\b""", RegexOption.IGNORE_CASE)
    private val netBanking = Regex("""net\s*banking|netbanking|\bneft\b|\bimps\b|\brtgs\b|\bnach\b|\becs\b""", RegexOption.IGNORE_CASE)
    private val wallet = Regex("""\bwallet\b""", RegexOption.IGNORE_CASE)
    private val last4 = Regex("""(?<![A-Za-z])(?:[x*]+|ending(?:\s+(?:with|in))?\s*[x*]*|card\s*(?:no\.?)?\s*[x*]*)\s*(\d{4})(?!\d)""", RegexOption.IGNORE_CASE)

    private val debitWords = Regex("""\b(debited|spent|paid|withdrawn|purchase|purchased|sent|deducted|charged|transferred|payment of|used at|txn of)\b""", RegexOption.IGNORE_CASE)
    private val creditWords = Regex("""\b(credited|received|deposited|refund|refunded|reversed)\b""", RegexOption.IGNORE_CASE)

    /** The verb that comes first decides: "debited ... and credited to VPA" is a payment, "credited ... from John" is money in. */
    fun direction(text: String): Direction? {
        val d = debitWords.find(text)?.range?.first
        val c = creditWords.find(text)?.range?.first
        return when {
            d == null && c == null -> null
            c == null -> Direction.DEBIT
            d == null -> Direction.CREDIT
            d < c -> Direction.DEBIT
            else -> Direction.CREDIT
        }
    }

    class Instrument(val type: MethodType?, val last4: String?, val bank: String?, val unknownCard: Boolean)

    fun find(text: String, sender: String, bank: String?): Instrument {
        val n = Senders.normalize(sender)
        val cardSender = n.startsWith("SBICRD") || n.startsWith("AMEX")
        val type: MethodType? = when {
            creditCard.containsMatchIn(text) || cardSender -> MethodType.CREDIT_CARD
            debitCard.containsMatchIn(text) -> MethodType.DEBIT_CARD
            // a card with no kind named: the reviewer decides, and the digits go along as a hint
            anyCard.containsMatchIn(text) -> null
            upi.containsMatchIn(text) -> MethodType.UPI
            netBanking.containsMatchIn(text) -> MethodType.NET_BANKING
            wallet.containsMatchIn(text) -> MethodType.WALLET
            else -> null
        }
        val unknownCard = type == null && anyCard.containsMatchIn(text)
        val digits = last4.find(text)?.groupValues?.get(1)
        val cardLike = type?.isCard == true || unknownCard
        return Instrument(type, if (cardLike) digits else null, bank, unknownCard)
    }
}
