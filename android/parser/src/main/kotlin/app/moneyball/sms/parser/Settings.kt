package app.moneyball.sms.parser

/**
 * A keyword rule for guessing a category. [keywords] are matched as whole words, ignoring case.
 * [merchant], when set, is the clean name used as the description ("Swiggy" rather than "SWIGGY*ORDER 4412").
 * With [anywhere] set the keywords may also match in the rest of the message, not only in the
 * merchant name, for phrases such as "electricity bill" that a bank writes outside the merchant.
 */
data class CategoryRule(
    val keywords: List<String>,
    val category: String,
    val subcategory: String? = null,
    val merchant: String? = null,
    val anywhere: Boolean = false,
)

data class ParserSettings(
    /** Money received is skipped unless this is on. */
    val includeCredits: Boolean = false,
    /** Cash withdrawals are skipped (spending the cash is the real expense) unless this is on. */
    val includeAtm: Boolean = false,
    /** Senders to read even though they do not look like a bank header. Compared after [Senders.normalize]. */
    val allowedSenders: Set<String> = emptySet(),
    val blockedSenders: Set<String> = emptySet(),
    val debitRules: List<CategoryRule> = DefaultRules.debit,
    val creditRules: List<CategoryRule> = DefaultRules.credit,
)
