package app.moneyball.sms.parser

import java.math.BigDecimal
import java.time.LocalDate

/** One text message as read from the phone. */
data class RawSms(val sender: String, val body: String, val receivedAtMillis: Long)

enum class Direction { DEBIT, CREDIT }

/** The kinds of payment method the Moneyball API knows. The names are the API's own. */
enum class MethodType(val label: String) {
    UPI("UPI"), CASH("Cash"), NET_BANKING("Net Banking"), CREDIT_CARD("Credit Card"),
    DEBIT_CARD("Debit Card"), WALLET("Wallet");

    val isCard: Boolean get() = this == CREDIT_CARD || this == DEBIT_CARD
}

/** Why a message was not turned into a draft. Shown in the app so a wrong skip can be spotted. */
enum class IgnoreReason(val label: String) {
    SENDER("Not from a bank-style sender"),
    OTP("A one-time password"),
    PROMOTION("A promotion"),
    REMINDER("A reminder or a bill, not a payment"),
    FAILED("A failed or declined payment"),
    NO_AMOUNT("No rupee amount found"),
    FOREIGN_CURRENCY("Not in rupees"),
    NOT_A_TRANSACTION("Does not look like a transaction"),
    CREDIT("Money received (credits are switched off)"),
    ATM("A cash withdrawal (ATM withdrawals are switched off)"),
}

/** Everything worked out about one payment message; [DraftJson] turns it into the API request. */
data class DraftCandidate(
    val date: LocalDate,
    val amount: BigDecimal,
    val direction: Direction,
    val description: String,
    val category: String?,
    val subcategory: String?,
    val methodType: MethodType?,
    /** last four digits of a card, when the message had them */
    val methodLast4: String?,
    /** a full name such as "HDFC Bank Credit Card ••1234", tried before the type and digits */
    val methodName: String?,
    val bank: String?,
    /** stable across retries and rescans, so the server never creates two drafts for one message */
    val externalId: String,
    val sender: String,
    /** who was paid (or paid us), exactly as found in the text; null when the text named nobody */
    val counterparty: String? = null,
)

sealed interface ParseResult {
    data class Candidate(val draft: DraftCandidate) : ParseResult
    data class Ignored(val reason: IgnoreReason) : ParseResult
}
