package app.moneyball.sms.parser

/**
 * Bank and service texts come from alphanumeric headers such as "VM-HDFCBK" or "HDFCBK-S":
 * a two-letter route prefix, the header itself, and sometimes a one-letter category suffix.
 * Texts from phone numbers are never read unless the person adds that sender.
 */
object Senders {
    private val prefix = Regex("^[A-Za-z]{2}-")
    private val suffix = Regex("-[A-Za-z]$")
    private val header = Regex("^[A-Z][A-Z0-9&._ ]{1,14}$")

    /** "VM-HDFCBK-S" -> "HDFCBK". Case and spacing do not matter when comparing senders. */
    fun normalize(raw: String): String = raw.trim().replace(prefix, "").replace(suffix, "").trim().uppercase()

    fun looksLikeHeader(raw: String): Boolean = header.matches(normalize(raw))

    private val byHeader = listOf(
        "HDFC" to "HDFC Bank", "ICICI" to "ICICI Bank", "SBICRD" to "SBI Card", "SBI" to "SBI",
        "AXIS" to "Axis Bank", "KOTAK" to "Kotak Bank", "PNB" to "PNB", "CANBNK" to "Canara Bank",
        "UNIONB" to "Union Bank", "BOIIND" to "Bank of India", "BOB" to "Bank of Baroda",
        "IDFC" to "IDFC First Bank", "YESBNK" to "Yes Bank", "INDUS" to "IndusInd Bank", "FEDBNK" to "Federal Bank",
        "RBLBNK" to "RBL Bank", "SCBANK" to "Standard Chartered", "HSBC" to "HSBC", "CITI" to "Citibank",
        "AMEX" to "American Express", "PAYTMB" to "Paytm Payments Bank", "AIRBNK" to "Airtel Payments Bank",
        "IDBI" to "IDBI Bank", "BANDHN" to "Bandhan Bank", "AUBANK" to "AU Small Finance Bank", "INDBNK" to "Indian Bank",
    )

    /** Names to look for inside the text when the header is not one we know. */
    private val byText = listOf(
        Regex("hdfc bank", RegexOption.IGNORE_CASE) to "HDFC Bank", Regex("icici bank", RegexOption.IGNORE_CASE) to "ICICI Bank",
        Regex("axis bank", RegexOption.IGNORE_CASE) to "Axis Bank", Regex("kotak", RegexOption.IGNORE_CASE) to "Kotak Bank",
        Regex("sbi card", RegexOption.IGNORE_CASE) to "SBI Card", Regex("\\bsbi\\b|state bank", RegexOption.IGNORE_CASE) to "SBI",
        Regex("\\bpnb\\b|punjab national", RegexOption.IGNORE_CASE) to "PNB", Regex("bank of baroda|\\bbob\\b", RegexOption.IGNORE_CASE) to "Bank of Baroda",
        Regex("canara", RegexOption.IGNORE_CASE) to "Canara Bank", Regex("union bank", RegexOption.IGNORE_CASE) to "Union Bank",
        Regex("idfc", RegexOption.IGNORE_CASE) to "IDFC First Bank", Regex("yes bank", RegexOption.IGNORE_CASE) to "Yes Bank",
        Regex("indusind", RegexOption.IGNORE_CASE) to "IndusInd Bank", Regex("federal bank", RegexOption.IGNORE_CASE) to "Federal Bank",
        Regex("\\brbl\\b", RegexOption.IGNORE_CASE) to "RBL Bank", Regex("standard chartered", RegexOption.IGNORE_CASE) to "Standard Chartered",
        Regex("\\bhsbc\\b", RegexOption.IGNORE_CASE) to "HSBC", Regex("american express|\\bamex\\b", RegexOption.IGNORE_CASE) to "American Express",
        Regex("paytm payments bank", RegexOption.IGNORE_CASE) to "Paytm Payments Bank", Regex("\\bidbi\\b", RegexOption.IGNORE_CASE) to "IDBI Bank",
    )

    fun bankFor(rawSender: String, text: String): String? {
        val n = normalize(rawSender)
        byHeader.firstOrNull { n.startsWith(it.first) }?.let { return it.second }
        return byText.firstOrNull { it.first.containsMatchIn(text) }?.second
    }
}
