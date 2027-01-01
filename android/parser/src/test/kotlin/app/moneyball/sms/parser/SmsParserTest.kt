package app.moneyball.sms.parser

import java.math.BigDecimal
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZonedDateTime
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.fail

/** Every sample below is made up in the style of common bank texts; none is a real message. */
class SmsParserTest {
    private val ist = ZoneId.of("Asia/Kolkata")
    private fun ms(y: Int, m: Int, d: Int, h: Int = 10) = ZonedDateTime.of(y, m, d, h, 0, 0, 0, ist).toInstant().toEpochMilli()
    private fun sms(sender: String, body: String, at: Long = ms(2027, 1, 1)) = RawSms(sender, body, at)
    private fun parser(s: ParserSettings = ParserSettings()) = SmsParser(s, ist)
    private fun draft(r: ParseResult): DraftCandidate = (r as? ParseResult.Candidate)?.draft ?: fail("expected a draft, got $r")
    private fun why(r: ParseResult): IgnoreReason = (r as? ParseResult.Ignored)?.reason ?: fail("expected a skip, got $r")
    private fun amount(s: String) = BigDecimal(s).setScale(2)

    // ---------- payments that should become drafts ----------

    @Test fun `UPI payment with no word UPI is recognised by its 12 digit reference`() {
        val d = draft(parser().parse(sms("VM-HDFCBK-S", "Sent Rs.450.00 From HDFC Bank A/C *1234 To SWIGGY On 01/01/27 Ref 123456789012 Not You? Call 18002586161")))
        assertEquals(amount("450"), d.amount)
        assertEquals(LocalDate.of(2027, 1, 1), d.date)
        assertEquals(Direction.DEBIT, d.direction)
        assertEquals(MethodType.UPI, d.methodType)
        assertNull(d.methodLast4) // that is the account, not a card
        assertEquals("Swiggy", d.description)
        assertEquals("Dining", d.category)
        assertEquals("Order-in", d.subcategory)
        assertEquals("HDFC Bank", d.bank)
    }

    @Test fun `card spend with an unnamed kind of card keeps the digits as a hint`() {
        val d = draft(parser().parse(sms("AX-ICICIB", "Rs 1,299.00 spent on ICICI Bank Card XX4321 on 31-Dec-26 at AMAZON PAY INDIA. Avl Limit: Rs 1,50,000.00. If not you, call 18002662")))
        assertEquals(amount("1299"), d.amount) // not the 1,50,000 limit
        assertEquals(LocalDate.of(2026, 12, 31), d.date)
        assertNull(d.methodType)
        assertEquals("Card ••4321", d.methodName)
        assertEquals("Amazon Pay India", d.description)
        assertNull(d.category) // a shop that sells everything is left for the reviewer
    }

    @Test fun `credit card with digits and an ISO timestamp`() {
        val d = draft(parser().parse(sms("VM-HDFCBK", "Spent Rs.2500 On HDFC Bank Credit Card 1234 At ZOMATO On 2027-01-01:10:22:33 Avl Lmt Rs.100000")))
        assertEquals(amount("2500"), d.amount)
        assertEquals(MethodType.CREDIT_CARD, d.methodType)
        assertEquals("1234", d.methodLast4)
        assertEquals("Zomato", d.description)
        assertEquals("Order-in", d.subcategory)
        assertEquals(LocalDate.of(2027, 1, 1), d.date)
    }

    @Test fun `a card sender alone marks a credit card`() {
        val d = draft(parser().parse(sms("VK-SBICRD", "Rs.799.00 spent on your SBI Card ending 5566 at NETFLIX on 30/12/26. Trxn. not done by you? Report at sbicard.com")))
        assertEquals(MethodType.CREDIT_CARD, d.methodType)
        assertEquals("5566", d.methodLast4)
        assertEquals("Subscriptions", d.category)
        assertEquals("Netflix", d.subcategory)
        assertEquals("SBI Card", d.bank)
        assertEquals(LocalDate.of(2026, 12, 30), d.date)
    }

    @Test fun `debit card at a shop`() {
        val d = draft(parser().parse(sms("VM-SBIINB", "Rs.350.00 debited from A/c XX5678 on 31-12-2026 via Debit Card at DMART AVENUE. Avl Bal Rs.12000.00")))
        assertEquals(amount("350"), d.amount)
        assertEquals(MethodType.DEBIT_CARD, d.methodType)
        assertEquals("5678", d.methodLast4)
        assertEquals("DMart", d.description)
        assertEquals("Groceries", d.subcategory)
    }

    @Test fun `UPI payment to a handle uses the name before the at sign`() {
        val d = draft(parser().parse(sms("AD-KOTAKB", "Sent Rs.120.00 from Kotak Bank AC X1234 to uber@okaxis on 01-01-27.UPI Ref 601234567890.")))
        assertEquals(MethodType.UPI, d.methodType)
        assertEquals("Uber", d.description)
        assertEquals("Cabs", d.subcategory)
        assertEquals("Kotak Bank", d.bank)
    }

    @Test fun `amount without a currency sign and a compact date`() {
        val d = draft(parser().parse(sms("VM-AXISBK", "A/c XX1234 debited by 500.0 on 01Jan27 trf to SWIGGY Refno 123")))
        assertEquals(amount("500"), d.amount)
        assertEquals(LocalDate.of(2027, 1, 1), d.date)
        assertEquals("Swiggy", d.description)
    }

    @Test fun `bill payment is categorised from the biller`() {
        val d = draft(parser().parse(sms("VM-AXISBK", "INR 2,350.00 debited from A/c no. XX9876 on 31-12-26 towards ELECTRICITY BILL BESCOM")))
        assertEquals(amount("2350"), d.amount)
        assertEquals("Utilities", d.category)
        assertEquals("Electricity", d.subcategory)
    }

    @Test fun `indian digit grouping`() {
        val d = draft(parser().parse(sms("VM-HDFCBK", "Rs. 1,50,000.50 debited from A/c XX1234 on 01-01-27 to RENT HOUSE Ref 123")))
        assertEquals(amount("150000.50"), d.amount)
    }

    @Test fun `a payment with no date in the text uses the day it arrived`() {
        val d = draft(parser().parse(sms("VM-HDFCBK", "Rs.99 debited from A/c XX1234 to Bakery", ms(2026, 12, 20))))
        assertEquals(LocalDate.of(2026, 12, 20), d.date)
    }

    @Test fun `a date far from the arrival day is not trusted`() {
        val d = draft(parser().parse(sms("VM-HDFCBK", "Rs 100 spent on Credit Card XX1234 at CAFE on 01-01-2020")))
        assertEquals(LocalDate.of(2027, 1, 1), d.date)
    }

    @Test fun `arrival day is taken in the phone's time zone`() {
        // 23:30 on 31 Dec in India is already 1 Jan in UTC; the local day must win
        val lateNight = ZonedDateTime.of(2026, 12, 31, 23, 30, 0, 0, ist).toInstant().toEpochMilli()
        val d = draft(parser().parse(sms("VM-HDFCBK", "Rs.99 debited from A/c XX1234 to Bakery", lateNight)))
        assertEquals(LocalDate.of(2026, 12, 31), d.date)
    }

    @Test fun `the message still works when lines are broken by newlines`() {
        val d = draft(parser().parse(sms("VM-HDFCBK", "Sent Rs.10.00\nFrom HDFC Bank A/C *1234\nTo CHAAYOS\nOn 01/01/27\nRef 123456789012")))
        assertEquals("Dining", d.category)
        assertEquals("Restaurants", d.subcategory)
    }

    // ---------- messages that must be skipped ----------

    @Test fun `a one time password is skipped even when it names an amount`() {
        assertEquals(IgnoreReason.OTP, why(parser().parse(sms("VM-HDFCBK", "123456 is your OTP for transaction of Rs.5000.00 at AMAZON. Do not share with anyone. -HDFC Bank"))))
    }

    @Test fun `a payment that only warns about sharing the OTP is still a payment`() {
        val d = draft(parser().parse(sms("VM-HDFCBK", "Rs 500.00 debited from A/c XX1234 on 01-01-27 to CAFE. Never share your OTP with anyone.")))
        assertEquals(amount("500"), d.amount)
    }

    @Test fun `loan offers are promotions`() {
        assertEquals(IgnoreReason.PROMOTION, why(parser().parse(sms("VM-HDFCBK", "Get pre-approved personal loan up to Rs.5,00,000. Apply now at http://bit.ly/x"))))
    }

    @Test fun `failed payments are skipped`() {
        assertEquals(IgnoreReason.FAILED, why(parser().parse(sms("VM-HDFCBK", "Transaction of Rs.500.00 on HDFC Bank Card XX1234 at AMAZON declined due to insufficient funds"))))
    }

    @Test fun `bill reminders and statements are skipped`() {
        assertEquals(IgnoreReason.REMINDER, why(parser().parse(sms("VM-HDFCBK", "Your HDFC Bank Credit Card statement is generated. Total Amt Due Rs.12,345. Minimum Amt Due Rs.620. Due Date 15-01-2027"))))
        assertEquals(IgnoreReason.REMINDER, why(parser().parse(sms("VM-HDFCBK", "Rs.999 will be debited from your account on 05-01-27 for your mandate"))))
    }

    @Test fun `foreign currency amounts are skipped rather than guessed`() {
        assertEquals(IgnoreReason.FOREIGN_CURRENCY, why(parser().parse(sms("VM-HDFCBK", "Spent USD 25.00 on HDFC Bank Credit Card 1234 at OPENAI on 01-01-2027. Avl Limit Rs.1,00,000"))))
    }

    @Test fun `a text with no amount is skipped`() {
        assertEquals(IgnoreReason.NO_AMOUNT, why(parser().parse(sms("VM-HDFCBK", "Your debit card has been blocked as requested"))))
    }

    @Test fun `balance enquiries are not transactions`() {
        val r = parser().parse(sms("VM-HDFCBK", "Your A/c XX1234 balance is Rs.45,000.00 as on 01-01-27"))
        // the only figure is a balance, which is never taken as the amount
        assertEquals(IgnoreReason.NO_AMOUNT, why(r))
    }

    @Test fun `texts from phone numbers are not read unless the sender is added`() {
        val body = "Rs.500 debited from A/c XX1234 to CAFE"
        assertEquals(IgnoreReason.SENDER, why(parser().parse(sms("+919876543210", body))))
        val allowed = ParserSettings(allowedSenders = setOf(Senders.normalize("+919876543210")))
        draft(parser(allowed).parse(sms("+919876543210", body)))
    }

    @Test fun `a blocked sender is skipped even though it looks like a bank`() {
        val s = ParserSettings(blockedSenders = setOf("HDFCBK"))
        assertEquals(IgnoreReason.SENDER, why(parser(s).parse(sms("VM-HDFCBK-S", "Rs.500 debited from A/c XX1234 to CAFE"))))
    }

    // ---------- the two switches ----------

    @Test fun `money received is skipped unless credits are switched on`() {
        val body = "Rs.85000.00 credited to A/c XX1234 on 01-01-27 by SALARY FROM ACME CORP. Avl Bal Rs.90000"
        assertEquals(IgnoreReason.CREDIT, why(parser().parse(sms("VM-HDFCBK", body))))
        val d = draft(parser(ParserSettings(includeCredits = true)).parse(sms("VM-HDFCBK", body)))
        assertEquals(Direction.CREDIT, d.direction)
        assertEquals(amount("85000"), d.amount)
        assertEquals("Salary", d.category)
        assertEquals("Salary", d.subcategory)
        assertEquals("Acme Corp", d.description)
    }

    @Test fun `interest and cashback credits are guessed`() {
        val on = parser(ParserSettings(includeCredits = true))
        val i = draft(on.parse(sms("VM-HDFCBK", "Rs.312.00 credited to A/c XX1234 on 01-01-27 towards interest for the quarter")))
        assertEquals("Interest", i.subcategory)
        val c = draft(on.parse(sms("VM-HDFCBK", "Cashback of Rs.50.00 credited to your card XX1234 on 01-01-27")))
        assertEquals("Cashback", c.subcategory)
    }

    @Test fun `cash withdrawals are skipped unless switched on`() {
        val body = "Rs.10000.00 withdrawn from ATM on 31-12-26 using SBI Debit Card XX1111. Avl Bal Rs 5000"
        assertEquals(IgnoreReason.ATM, why(parser().parse(sms("VM-SBIINB", body))))
        val d = draft(parser(ParserSettings(includeAtm = true)).parse(sms("VM-SBIINB", body)))
        assertEquals("ATM cash withdrawal", d.description)
        assertEquals(MethodType.DEBIT_CARD, d.methodType)
    }

    // ---------- rules the person can edit ----------

    @Test fun `custom rules replace the defaults`() {
        val s = ParserSettings(debitRules = listOf(CategoryRule(listOf("cafe"), "Coffee", "Beans")))
        val d = draft(parser(s).parse(sms("VM-HDFCBK", "Rs.200 debited from A/c XX1234 on 01-01-27 to BLUE CAFE")))
        assertEquals("Coffee", d.category)
        assertEquals("Beans", d.subcategory)
    }

    @Test fun `keywords match whole words only`() {
        // "ola" must not match inside "gola" or "Motorola"
        val d = draft(parser().parse(sms("VM-HDFCBK", "Rs.200 debited from A/c XX1234 on 01-01-27 to MOTOROLA STORE")))
        assertNotEquals("Cabs", d.subcategory)
        val o = draft(parser().parse(sms("VM-HDFCBK", "Rs.200 debited from A/c XX1234 on 01-01-27 to OLA CABS")))
        assertEquals("Cabs", o.subcategory)
    }

    // ---------- ids and the request body ----------

    @Test fun `the same message always has the same id and different messages differ`() {
        val a = SmsParser.externalId("HDFCBK", "x")
        assertEquals(a, SmsParser.externalId("HDFCBK", "x"))
        assertEquals(a, SmsParser.externalId("HDFCBK", "  x\n")) // stray whitespace at the ends is not a difference
        assertNotEquals(a, SmsParser.externalId("HDFCBK", "y"))
        assertNotEquals(a, SmsParser.externalId("ICICIB", "x"))
    }

    @Test fun `the arrival time does not change the id`() {
        // the live receiver and the inbox reader report different times for one message
        val body = "Rs.99 debited from A/c XX1234 to Bakery"
        val live = draft(parser().parse(sms("VM-HDFCBK", body, ms(2027, 1, 1, 10))))
        val scanned = draft(parser().parse(sms("VM-HDFCBK", body, ms(2027, 1, 1, 10) + 7_345)))
        assertEquals(live.externalId, scanned.externalId)
    }

    @Test fun `two identical texts are told apart by their position`() {
        val m = sms("VM-HDFCBK", "Rs.50.00 debited from A/c XX1234 to CAFE")
        val first = draft(parser().parse(m, ordinal = 1)).externalId
        val second = draft(parser().parse(m, ordinal = 2)).externalId
        assertNotEquals(first, second)
        assertEquals(first, draft(parser().parse(m)).externalId) // 1 is the default
    }

    @Test fun `the id does not depend on when the message is parsed`() {
        val m = sms("VM-HDFCBK", "Rs.99 debited from A/c XX1234 to Bakery")
        assertEquals(draft(parser().parse(m)).externalId, draft(parser().parse(m)).externalId)
    }

    @Test fun `request body carries only extracted fields`() {
        val m = sms("VM-HDFCBK", "Spent Rs.2500 On HDFC Bank Credit Card 1234 At ZOMATO On 2027-01-01:10:22:33 Avl Lmt Rs.100000 OTP 998877")
        val json = DraftJson.body(draft(parser().parse(m)), "android-sms")
        assertEquals(true, json.startsWith("{\"date\":\"2027-01-01\",\"amount\":2500.00,"))
        assertEquals(true, json.contains("\"paymentMethodType\":\"CREDIT_CARD\""))
        assertEquals(true, json.contains("\"paymentMethodLast4\":\"1234\""))
        assertEquals(true, json.contains("\"source\":\"android-sms\""))
        assertEquals(false, json.contains("998877")) // nothing from the message body beyond what was extracted
        assertEquals(false, json.contains("Avl"))
    }

    @Test fun `json strings are escaped`() {
        assertEquals("\"a\\\"b\\\\c\\n\\u0001\"", DraftJson.quote("a\"b\\c\n\u0001"))
        assertEquals("\"₹ café\"", DraftJson.quote("₹ café"))
    }

    // ---------- what to do after sending ----------

    @Test fun `server answers map to queue actions`() {
        assertEquals(SendOutcome.Sent, SendOutcome.from(201))
        assertEquals(SendOutcome.Sent, SendOutcome.from(200))
        assertEquals(SendOutcome.AuthFailed, SendOutcome.from(401))
        assertEquals(SendOutcome.AuthFailed, SendOutcome.from(403))
        assertEquals(SendOutcome.Misconfigured, SendOutcome.from(404))
        assertEquals(SendOutcome.Misconfigured, SendOutcome.from(302))
        assertEquals(SendOutcome.Rejected("bad"), SendOutcome.from(400, body = "bad"))
        assertEquals(SendOutcome.RetryLater(30), SendOutcome.from(429, "30"))
        assertEquals(SendOutcome.RetryLater(3600), SendOutcome.from(429, "99999"))
        assertEquals(SendOutcome.RetryLater(null), SendOutcome.from(429, "soon"))
        assertEquals(SendOutcome.RetryLater(null), SendOutcome.from(503))
        assertEquals(SendOutcome.RetryLater(null), SendOutcome.from(null))
    }

    // ---------- sender handling ----------

    @Test fun `sender headers are normalised`() {
        assertEquals("HDFCBK", Senders.normalize("VM-HDFCBK-S"))
        assertEquals("HDFCBK", Senders.normalize("vm-hdfcbk"))
        assertEquals("ICICIB", Senders.normalize(" AX-ICICIB "))
        assertEquals(true, Senders.looksLikeHeader("VM-HDFCBK-S"))
        assertEquals(false, Senders.looksLikeHeader("+919876543210"))
        assertEquals(false, Senders.looksLikeHeader("9876543210"))
    }
}
