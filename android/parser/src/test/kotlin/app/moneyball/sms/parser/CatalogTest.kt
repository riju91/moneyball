package app.moneyball.sms.parser

import java.math.BigDecimal
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZonedDateTime
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.test.fail

/** Every sample is made up. The catalog below is a small stand-in for one account's own lists. */
class CatalogTest {
    private val ist = ZoneId.of("Asia/Kolkata")
    private val at = ZonedDateTime.of(2027, 1, 1, 10, 0, 0, 0, ist).toInstant().toEpochMilli()

    private fun cat(id: Long, name: String, type: String, vararg subs: String) =
        CatalogCategory(id, name, type, subs.mapIndexed { i, s -> CatalogSub(id * 100 + i, s) })

    private fun method(id: Long, type: MethodType, name: String, bank: String = "", last4: String = "", nick: String = "") =
        CatalogMethod(id, type, name, bank, last4, nick)

    private val catalog = Catalog(
        listOf(
            cat(1, "Daily Supplies", "EXPENSE", "Groceries", "Milk"),
            cat(2, "Food & Dining", "EXPENSE", "Order-in", "Restaurants"),
            cat(3, "Subscriptions", "EXPENSE", "Netflix", "Spotify"),
            cat(4, "Transport", "EXPENSE", "Cabs", "Fuel"),
            cat(5, "Health", "EXPENSE", "Pharmacy", "Doctor"),
            cat(6, "Salary", "INCOME", "Salary", "Bonus"),
            cat(7, "Equity", "INVESTMENT", "Mutual Fund", "Stocks"),
            cat(8, "Gifts", "EXPENSE", "Other"),
            cat(9, "Misc", "EXPENSE", "Other"),
        ),
        listOf(
            method(1, MethodType.UPI, "GPay", nick = "GPay"),
            method(2, MethodType.CREDIT_CARD, "HDFC Bank Credit Card ••1234", "HDFC Bank", "1234"),
            method(3, MethodType.DEBIT_CARD, "SBI Debit Card ••5678", "SBI", "5678"),
            method(4, MethodType.CASH, "Cash"),
        ),
    )

    private fun draft(
        category: String? = null, sub: String? = null, who: String? = "Someone", dir: Direction = Direction.DEBIT,
        type: MethodType? = null, last4: String? = null, name: String? = null, bank: String? = null,
    ) = DraftCandidate(
        date = LocalDate.of(2027, 1, 1), amount = BigDecimal("100.00"), direction = dir, description = who ?: "UPI payment",
        category = category, subcategory = sub, methodType = type, methodLast4 = last4, methodName = name, bank = bank,
        externalId = "sms-x", sender = "HDFCBK", counterparty = who,
    )

    // ---------- categories ----------

    @Test fun `a rule's names are replaced by the account's own spelling`() {
        val d = catalog.refine(draft("Daily supplies", "groceries", who = "BigBasket"))
        assertEquals("Daily Supplies", d.category)
        assertEquals("Groceries", d.subcategory)
    }

    @Test fun `ampersands and punctuation do not stop a match`() {
        val d = catalog.refine(draft("Food and Dining", "Order in", who = "Swiggy"))
        assertEquals("Food & Dining", d.category)
        assertEquals("Order-in", d.subcategory)
    }

    @Test fun `a rule category the account lacks is found through its subcategory when that is unique`() {
        val d = catalog.refine(draft("Dining", "Order-in", who = "Swiggy"))
        assertEquals("Food & Dining", d.category)
        assertEquals("Order-in", d.subcategory)
    }

    @Test fun `an ambiguous subcategory is not guessed and nothing outside the list is kept`() {
        val d = catalog.refine(draft("Presents", "Other", who = "Archies")) // "Other" exists under two categories
        assertNull(d.category)
        assertNull(d.subcategory)
    }

    @Test fun `a category that is not in the list is dropped, not passed on as a hint`() {
        val d = catalog.refine(draft("Pets", "Vet", who = "Happy Paws"))
        assertNull(d.category); assertNull(d.subcategory)
    }

    @Test fun `a rule subcategory the account lacks is dropped but its category stays`() {
        val d = catalog.refine(draft("Daily Supplies", "Vegetables", who = "Local shop"))
        assertEquals("Daily Supplies", d.category)
        assertNull(d.subcategory)
    }

    @Test fun `with no rule the payee's name can find a subcategory`() {
        val d = catalog.refine(draft(who = "Netflix"))
        assertEquals("Subscriptions", d.category)
        assertEquals("Netflix", d.subcategory)
    }

    @Test fun `with no rule the payee's name can find just a category`() {
        val d = catalog.refine(draft(who = "City Transport Corp"))
        assertEquals("Transport", d.category)
        assertNull(d.subcategory)
    }

    @Test fun `when one matching name contains another the more specific one wins`() {
        val c = Catalog(listOf(cat(1, "Entertainment", "EXPENSE", "Live events", "Movies"), cat(2, "Giving", "EXPENSE", "Events", "Gifts")), emptyList())
        val d = c.refine(draft(who = "Live Events Arena"))
        assertEquals("Entertainment", d.category); assertEquals("Live events", d.subcategory)
        // a plain "Events" payee can only be the general one
        val e = c.refine(draft(who = "City Events Hall"))
        assertEquals("Giving", e.category); assertEquals("Events", e.subcategory)
    }

    @Test fun `two equally specific names are still a real ambiguity`() {
        val c = Catalog(listOf(cat(1, "Travel", "EXPENSE", "Hotels"), cat(2, "Family", "EXPENSE", "Hotels")), emptyList())
        assertNull(c.refine(draft(who = "Grand Hotels Ltd")).category)
    }

    @Test fun `a payee that fits two subcategories is left alone`() {
        val d = catalog.refine(draft(who = "Netflix Spotify Combo"))
        assertNull(d.category)
    }

    @Test fun `very short category names are not hunted for inside payee names`() {
        val c = Catalog(listOf(cat(1, "Gas", "EXPENSE", "Bill")), emptyList())
        assertNull(c.refine(draft(who = "Gas Station Mart")).category)
    }

    @Test fun `when the text named nobody, no guess is made from the fallback description`() {
        val d = catalog.refine(draft(who = null)) // the description reads "UPI payment"
        assertNull(d.category)
    }

    @Test fun `a payment never lands in an income category and money received never in an expense one`() {
        assertNull(catalog.refine(draft(who = "Bonus Round Ltd")).category?.takeIf { it == "Salary" })
        val credit = catalog.refine(draft("Daily Supplies", "Groceries", who = "ACME", dir = Direction.CREDIT))
        assertNull(credit.category, "an expense category is not allowed for money received, and nothing outside the list is kept")
        val salary = catalog.refine(draft("Salary", "Bonus", who = "ACME", dir = Direction.CREDIT))
        assertEquals("Salary", salary.category); assertEquals("Bonus", salary.subcategory)
    }

    @Test fun `a payment may go to an investment category`() {
        val d = catalog.refine(draft("Equity", "Mutual Fund", who = "Some AMC"))
        assertEquals("Equity", d.category); assertEquals("Mutual Fund", d.subcategory)
    }

    @Test fun `an account with nothing in its lists gets no guesses at all`() {
        val d = Catalog(emptyList(), emptyList()).refine(draft("Dining", "Order-in", who = "Swiggy", type = MethodType.UPI, last4 = "1234", bank = "HDFC Bank"))
        assertNull(d.category); assertNull(d.subcategory); assertNull(d.methodName); assertNull(d.methodType); assertNull(d.methodLast4)
        assertEquals("Swiggy", d.description) // only guesses are removed, never what the text said
    }

    @Test fun `rule helpers follow the list and the direction`() {
        assertEquals(
            setOf("Daily Supplies", "Food & Dining", "Subscriptions", "Transport", "Health", "Gifts", "Misc", "Equity"),
            catalog.categoriesFor(Direction.DEBIT).map { it.name }.toSet(), // expenses and investments, not income
        )
        assertEquals(listOf("Salary"), catalog.categoriesFor(Direction.CREDIT).map { it.name })
        assertEquals("Food & Dining", catalog.categoryFor(Direction.DEBIT, "food and dining")?.name)
        assertNull(catalog.categoryFor(Direction.CREDIT, "Food & Dining"))
        assertEquals("Daily Supplies" to "Groceries", catalog.resolveRule(Direction.DEBIT, "daily supplies", "groceries"))
        assertEquals("Food & Dining" to "Order-in", catalog.resolveRule(Direction.DEBIT, "Dining", "Order-in")) // the list's own spelling
        assertEquals("Daily Supplies" to null, catalog.resolveRule(Direction.DEBIT, "Daily Supplies", "Vegetables")) // an unknown subcategory is dropped
        assertNull(catalog.resolveRule(Direction.DEBIT, "Pets", "Vet"))
        assertTrue(catalog.ruleInList(Direction.DEBIT, "Daily supplies", "Groceries"))
        assertTrue(catalog.ruleInList(Direction.DEBIT, "Dining", "Order-in")) // found through its subcategory
        assertTrue(!catalog.ruleInList(Direction.DEBIT, "Pets", "Vet"))
        assertTrue(!catalog.ruleInList(Direction.DEBIT, "Presents", "Other")) // ambiguous
        assertTrue(!catalog.ruleInList(Direction.CREDIT, "Transport", null))
    }

    // ---------- payment methods ----------

    @Test fun `a card is found by its kind and digits`() {
        val d = catalog.refine(draft(type = MethodType.CREDIT_CARD, last4 = "1234"))
        assertEquals("HDFC Bank Credit Card ••1234", d.methodName)
        assertEquals(MethodType.CREDIT_CARD, d.methodType)
        val e = catalog.refine(draft(type = MethodType.DEBIT_CARD, last4 = "5678"))
        assertEquals("SBI Debit Card ••5678", e.methodName)
    }

    @Test fun `other digits are not forced onto the only card, and nothing outside the list is kept`() {
        val d = catalog.refine(draft(type = MethodType.CREDIT_CARD, last4 = "9999"))
        assertNull(d.methodName); assertNull(d.methodType); assertNull(d.methodLast4)
    }

    @Test fun `a card whose kind the text did not say is found by its digits when they are unique`() {
        val d = catalog.refine(draft(last4 = "5678", name = "Card ••5678"))
        assertEquals("SBI Debit Card ••5678", d.methodName)
        assertEquals(MethodType.DEBIT_CARD, d.methodType)
        assertEquals("5678", d.methodLast4)
    }

    @Test fun `unknown digits on an unnamed card are dropped`() {
        val d = catalog.refine(draft(last4 = "0000", name = "Card ••0000"))
        assertNull(d.methodName); assertNull(d.methodType); assertNull(d.methodLast4)
    }

    @Test fun `the only UPI method is chosen and cash too`() {
        assertEquals("GPay", catalog.refine(draft(type = MethodType.UPI)).methodName)
        assertEquals("Cash", catalog.refine(draft(type = MethodType.CASH)).methodName)
    }

    @Test fun `several methods of a kind are told apart by the bank, or left alone`() {
        val two = Catalog(
            emptyList(),
            listOf(
                method(1, MethodType.UPI, "HDFC UPI", "HDFC Bank"),
                method(2, MethodType.UPI, "ICICI UPI", "ICICI Bank"),
                method(3, MethodType.UPI, "Wallet UPI", ""),
            ),
        )
        assertEquals("ICICI UPI", two.refine(draft(type = MethodType.UPI, bank = "ICICI Bank")).methodName)
        assertNull(two.refine(draft(type = MethodType.UPI, bank = "Axis Bank")).methodName)
        assertNull(two.refine(draft(type = MethodType.UPI)).methodName)
    }

    @Test fun `two cards with the same digits at different banks are told apart by the bank`() {
        val c = Catalog(
            emptyList(),
            listOf(
                method(1, MethodType.CREDIT_CARD, "HDFC Bank Credit Card ••4321", "HDFC Bank", "4321"),
                method(2, MethodType.CREDIT_CARD, "ICICI Bank Credit Card ••4321", "ICICI Bank", "4321"),
            ),
        )
        assertEquals("ICICI Bank Credit Card ••4321", c.refine(draft(type = MethodType.CREDIT_CARD, last4 = "4321", bank = "ICICI Bank")).methodName)
        assertNull(c.refine(draft(type = MethodType.CREDIT_CARD, last4 = "4321")).methodName)
    }

    @Test fun `a card with no digits on record stands in only when the bank agrees`() {
        val c = Catalog(
            emptyList(),
            listOf(
                method(1, MethodType.CREDIT_CARD, "Diners", "HDFC Bank", nick = "Diners"),
                method(2, MethodType.CREDIT_CARD, "HSBC Cashback", "HSBC", nick = "HSBC Cashback"),
                method(3, MethodType.CREDIT_CARD, "HSBC Premier ••9980", "HSBC Bank", "9980"),
            ),
        )
        // digits that nobody has: the one HDFC card, with no digits on record, is the best reading
        assertEquals("Diners", c.refine(draft(type = MethodType.CREDIT_CARD, last4 = "4444", bank = "HDFC Bank")).methodName)
        // exact digits beat a card with no digits
        assertEquals("HSBC Premier ••9980", c.refine(draft(type = MethodType.CREDIT_CARD, last4 = "9980", bank = "HSBC")).methodName)
        // a bank with no such card, or unknown digits and an unknown bank, or two unknown cards at one bank: no guess
        assertNull(c.refine(draft(type = MethodType.CREDIT_CARD, last4 = "4444", bank = "ICICI Bank")).methodName)
        assertNull(c.refine(draft(type = MethodType.CREDIT_CARD, last4 = "4444")).methodName)
        val two = Catalog(emptyList(), listOf(method(1, MethodType.CREDIT_CARD, "A", "HSBC"), method(2, MethodType.CREDIT_CARD, "B", "HSBC")))
        assertNull(two.refine(draft(type = MethodType.CREDIT_CARD, last4 = "4444", bank = "HSBC")).methodName)
    }

    @Test fun `a method of another bank is not chosen just because it is the only one`() {
        val c = Catalog(emptyList(), listOf(method(1, MethodType.UPI, "Riju UPI", "ICICI Bank")))
        assertNull(c.refine(draft(type = MethodType.UPI, bank = "HDFC Bank")).methodName)
        assertEquals("Riju UPI", c.refine(draft(type = MethodType.UPI, bank = "ICICI Bank")).methodName)
        assertEquals("Riju UPI", c.refine(draft(type = MethodType.UPI)).methodName) // no bank in the text: the only one
    }

    @Test fun `a message that names no instrument gets no method`() {
        assertNull(catalog.refine(draft()).methodName)
    }

    // ---------- through the parser ----------

    @Test fun `end to end a bank text comes out in the account's words`() {
        val parsed = SmsParser(ParserSettings(), ist).parse(
            RawSms("AX-HDFCBK", "Rs 899.00 spent on HDFC Bank Credit Card XX1234 on 01-Jan-27 at NETFLIX. Avl Limit: Rs 1,00,000.00", at),
        )
        val d = catalog.refine((parsed as ParseResult.Candidate).draft)
        val body = DraftJson.body(d, "android-sms")
        assertTrue("\"category\":\"Subscriptions\"" in body, body)
        assertTrue("\"subcategory\":\"Netflix\"" in body, body)
        assertTrue("\"paymentMethod\":\"HDFC Bank Credit Card ••1234\"" in body, body)
        assertTrue("\"paymentMethodType\":\"CREDIT_CARD\"" in body && "\"paymentMethodLast4\":\"1234\"" in body, body)
    }

    @Test fun `the default rules reach the account's categories when names differ`() {
        val parsed = SmsParser(ParserSettings(), ist).parse(
            RawSms("VM-HDFCBK", "Sent Rs.450.00 From HDFC Bank A/C *1234 To SWIGGY On 01/01/27 Ref 123456789012", at),
        )
        val d = catalog.refine((parsed as ParseResult.Candidate).draft)
        assertEquals("Food & Dining", d.category) // the default rule says Dining > Order-in
        assertEquals("Order-in", d.subcategory)
        assertEquals("GPay", d.methodName)
    }

    // ---------- reading the server's list ----------

    private val sample = """
        {"categories":[
          {"id":1,"name":"Daily Supplies","type":"EXPENSE","subcategories":[{"id":10,"name":"Groceries"},{"id":11,"name":"Milk"}]},
          {"id":2,"name":"Salary","type":"INCOME","subcategories":[]},
          {"id":3,"name":"Caf\u00e9 & Bar","type":"expense","subcategories":[{"id":30,"name":"Tea"}]}
        ],
        "paymentMethods":[
          {"id":5,"type":"CREDIT_CARD","name":"HDFC Bank Credit Card \u2022\u20221234","bankName":"HDFC Bank","last4":"1234","nickname":""},
          {"id":6,"type":"UPI","name":"GPay","bankName":"","last4":"","nickname":"GPay"},
          {"id":7,"type":"OTHER","name":"Coupon","bankName":"","last4":"","nickname":""}
        ]}"""

    @Test fun `the server's list is read`() {
        val c = assertNotNull(Catalog.fromJson(sample))
        assertEquals(3, c.categories.size)
        assertEquals(3, c.subcategoryCount)
        assertEquals("INCOME", c.categories[1].type)
        assertEquals("EXPENSE", c.categories[2].type) // upper-cased
        assertEquals("Café & Bar", c.categories[2].name) // \u escapes and the ampersand
        assertEquals(2, c.methods.size) // OTHER cannot be guessed, so it is left out
        assertEquals("HDFC Bank Credit Card ••1234", c.methods[0].name)
        assertEquals("1234", c.methods[0].last4)
        assertTrue(c.categoryFor(Direction.DEBIT, "daily supplies") != null && c.categoryFor(Direction.DEBIT, "Cafe and Bar") != null && c.categoryFor(Direction.DEBIT, "Pets") == null)
    }

    @Test fun `raw unicode in the list is read too`() {
        val c = assertNotNull(Catalog.fromJson("""{"categories":[],"paymentMethods":[{"id":1,"type":"CASH","name":"नकद","bankName":"","last4":"","nickname":""}]}"""))
        assertEquals("नकद", c.methods[0].name)
    }

    @Test fun `a list that is not the expected shape is refused, never half used`() {
        for (bad in listOf("", "not json", "[]", "{}", """{"categories":[]}""", """{"categories":{}, "paymentMethods":[]}""", "{\"categories\":[", """{"categories":[],"paymentMethods":[]} trailing""")) {
            assertNull(Catalog.fromJson(bad), "accepted: $bad")
        }
        // an empty but well-formed list is fine: an account can have nothing yet
        assertEquals(0, assertNotNull(Catalog.fromJson("""{"categories":[],"paymentMethods":[]}""")).categories.size)
    }

    @Test fun `broken entries are skipped but good ones stay`() {
        val c = assertNotNull(Catalog.fromJson("""{"categories":[{"id":"x","name":"Bad"},{"id":1,"name":"","type":"EXPENSE"},{"id":2,"name":"Good","type":"EXPENSE","subcategories":[{"id":1},{"id":2,"name":"Ok"}]}],"paymentMethods":[5,{"id":3,"type":"UPI"}]}"""))
        assertEquals(listOf("Good"), c.categories.map { it.name })
        assertEquals(listOf("Ok"), c.categories[0].subs.map { it.name })
        assertEquals(0, c.methods.size)
    }

    @Test fun `absurdly nested input is refused`() {
        val deep = "[".repeat(200) + "]".repeat(200)
        assertNull(MiniJson.parseOrNull(deep))
        fail_if_thrown { Catalog.fromJson("""{"categories":$deep,"paymentMethods":[]}""") }
    }

    private fun fail_if_thrown(block: () -> Unit) = try { block() } catch (e: Throwable) { fail("threw $e") }

    // ---- the account's rules, as the server lists them ----

    private val withRules = """{"categories":[{"id":1,"name":"Food & Dining","type":"EXPENSE","subcategories":[{"id":10,"name":"Order-in"}]},
        {"id":2,"name":"Salary","type":"INCOME","subcategories":[]}],"paymentMethods":[],
        "categoryRules":[
          {"keywords":["swiggy"," zomato ",""],"category":"Food & Dining","subcategory":"Order-in","merchant":"Food delivery","anywhere":false,"direction":"SPENT"},
          {"keywords":["acme payroll"],"category":"Salary","subcategory":"","merchant":"","anywhere":true,"direction":"RECEIVED"},
          {"keywords":[],"category":"Food & Dining","direction":"SPENT"},
          {"keywords":["x"],"category":"","direction":"SPENT"},
          7]}"""

    @Test fun `rules come from the server's list in order, split by direction`() {
        val c = assertNotNull(Catalog.fromJson(withRules))
        val debit = assertNotNull(c.rulesFor(Direction.DEBIT))
        val credit = assertNotNull(c.rulesFor(Direction.CREDIT))
        assertEquals(1, debit.size) // the two rules with no words or no category, and the stray 7, are skipped
        assertEquals(listOf("swiggy", "zomato"), debit[0].keywords)
        assertEquals("Food & Dining", debit[0].category); assertEquals("Order-in", debit[0].subcategory)
        assertEquals("Food delivery", debit[0].merchant); assertEquals(false, debit[0].anywhere)
        assertEquals(listOf("acme payroll"), credit[0].keywords)
        assertNull(credit[0].subcategory); assertNull(credit[0].merchant); assertTrue(credit[0].anywhere)
    }

    @Test fun `no rules key means an older server, an empty list means no rules`() {
        assertNull(assertNotNull(Catalog.fromJson("""{"categories":[],"paymentMethods":[]}""")).rulesFor(Direction.DEBIT))
        val none = assertNotNull(Catalog.fromJson("""{"categories":[],"paymentMethods":[],"categoryRules":[]}"""))
        assertEquals(emptyList(), none.rulesFor(Direction.DEBIT))
        assertNull(assertNotNull(Catalog.fromJson("""{"categories":[],"paymentMethods":[],"categoryRules":"oops"}""")).rulesFor(Direction.DEBIT))
    }

    @Test fun `the server's rules drive the parser and the guess stays inside the list`() {
        val c = assertNotNull(Catalog.fromJson(withRules))
        val parser = SmsParser(ParserSettings(includeCredits = true, debitRules = c.rulesFor(Direction.DEBIT)!!, creditRules = c.rulesFor(Direction.CREDIT)!!))
        val r = parser.parse(RawSms("VM-HDFCBK", "Sent Rs.450.00 From HDFC Bank A/C *1234 To SWIGGY On 01/01/27 Ref 100000000001", at), 1)
        val d = assertIs<ParseResult.Candidate>(r).draft
        val refined = c.refine(d)
        assertEquals("Food & Dining", refined.category); assertEquals("Order-in", refined.subcategory)
        assertEquals("Food delivery", refined.description)
        // a payee no server rule names is not guessed at all: the app's own starting rules are not consulted
        val other = assertIs<ParseResult.Candidate>(parser.parse(RawSms("VM-HDFCBK", "Sent Rs.99.00 From HDFC Bank A/C *1234 To BIGBASKET On 01/01/27 Ref 100000000002", at), 1)).draft
        assertNull(c.refine(other).category)
    }

    @Test fun `an account with no rules guesses nothing from rules`() {
        val c = assertNotNull(Catalog.fromJson("""{"categories":[{"id":1,"name":"Daily Supplies","type":"EXPENSE","subcategories":[{"id":2,"name":"Groceries"}]}],"paymentMethods":[],"categoryRules":[]}"""))
        val parser = SmsParser(ParserSettings(debitRules = c.rulesFor(Direction.DEBIT)!!))
        val d = assertIs<ParseResult.Candidate>(parser.parse(RawSms("VM-HDFCBK", "Sent Rs.99.00 From HDFC Bank A/C *1234 To BIGBASKET On 01/01/27 Ref 100000000003", at), 1)).draft
        assertNull(d.category) // the built-in starting rules would have said Daily supplies
        assertNull(c.refine(d).category)
    }
}
