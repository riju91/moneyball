package app.moneyball.sms.parser

import java.text.Normalizer

class CatalogSub(val id: Long, val name: String)
class CatalogCategory(val id: Long, val name: String, val type: String, val subs: List<CatalogSub>)
class CatalogMethod(val id: Long, val type: MethodType, val name: String, val bank: String, val last4: String, val nickname: String)

/** One of the account's rules as the server lists it (names, not ids), for money spent ([Direction.DEBIT]) or received. */
class CatalogRule(val rule: CategoryRule, val direction: Direction)

/**
 * The account's own categories and payment methods, as the server lists them for a key
 * (`GET /api/v1/integrations/reference`). [refine] uses it to put a guess into the account's real
 * words, so the server matches it instead of keeping it as a hint.
 *
 * **A guess only ever names something in this list.** Whatever a rule or the text suggested that is
 * not in the list, or fits more than one thing in it, is dropped: the reviewer picks, instead of
 * being shown words the account does not have. It sends **names**, never ids: a name that has gone
 * away since the list was fetched becomes a harmless hint at review, while a stale id would be
 * refused and leave a draft stuck.
 *
 * The account's category [rules] come in the same reply, in the order they are tried. They are null only
 * when the server does not send rules at all (an older server); an account with no rules has an empty list,
 * and the app then uses no rules rather than its own.
 */
class Catalog(val categories: List<CatalogCategory>, val methods: List<CatalogMethod>, val rules: List<CatalogRule>? = null) {

    /** The server's rules for this direction, in the order they are tried; null when the server sent no rules. */
    fun rulesFor(direction: Direction): List<CategoryRule>? = rules?.filter { it.direction == direction }?.map { it.rule }

    val subcategoryCount: Int get() = categories.sumOf { it.subs.size }

    /** The categories a rule for this direction may use: a payment is an expense or an investment, money received is income. */
    fun categoriesFor(direction: Direction): List<CatalogCategory> {
        val types = if (direction == Direction.DEBIT) setOf("EXPENSE", "INVESTMENT") else setOf("INCOME")
        return categories.filter { it.type in types }
    }

    /** The category of that name among those a rule for this direction may use, or null. */
    fun categoryFor(direction: Direction, name: String): CatalogCategory? =
        categoriesFor(direction).filter { same(it.name, name) }.singleOrNull()

    /**
     * What a rule's category and subcategory mean in this list, in the list's own spelling: the category by name,
     * or else through its subcategory when that exists in exactly one place. Null when the rule points at nothing here.
     * A subcategory the list does not have under that category comes back as null.
     */
    fun resolveRule(direction: Direction, category: String, subcategory: String?): Pair<String, String?>? =
        matchNames(categoriesFor(direction), category, subcategory)?.let { it.category.name to it.sub?.name }

    fun ruleInList(direction: Direction, category: String, subcategory: String?): Boolean =
        resolveRule(direction, category, subcategory) != null

    /**
     * Keeps only what is in the list. A category, subcategory or payment method that was guessed but is not
     * there (or fits several things there) is removed, including the kind and digits of a card.
     */
    fun refine(d: DraftCandidate): DraftCandidate {
        val found = matchCategory(d)
        val method = matchMethod(d)
        return d.copy(
            category = found?.category?.name, subcategory = found?.sub?.name,
            methodName = method?.name, methodType = method?.type, methodLast4 = method?.last4?.ifBlank { null },
        )
    }

    // ---------- categories ----------

    private class Found(val category: CatalogCategory, val sub: CatalogSub?)

    /** (a) the rule's category by name; (b) failing that, its subcategory when it exists in exactly one place. */
    private fun matchNames(cats: List<CatalogCategory>, category: String?, subcategory: String?): Found? {
        category?.let { name ->
            val found = cats.filter { same(it.name, name) }
            if (found.size == 1) {
                val c = found[0]
                return Found(c, subcategory?.let { s -> c.subs.firstOrNull { same(it.name, s) } })
            }
        }
        subcategory?.let { s ->
            val found = cats.flatMap { c -> c.subs.filter { same(it.name, s) }.map { c to it } }
            if (found.size == 1) return Found(found[0].first, found[0].second)
        }
        return null
    }

    private fun matchCategory(d: DraftCandidate): Found? {
        val cats = categoriesFor(d.direction)
        matchNames(cats, d.category, d.subcategory)?.let { return it }
        // c) nothing from the rules: does the payee's name say it? Only when the text named one.
        val who = d.counterparty?.let(::norm)?.takeIf { it.isNotEmpty() } ?: return null
        // when several names fit ("Live events" and "Events" in "Live Events Arena") the longest, most specific one wins,
        // but only if it is strictly the longest; a tie is a real ambiguity and is left for the reviewer
        val subs = mostSpecific(cats.flatMap { c -> c.subs.filter { usable(it.name) && wordIn(who, norm(it.name)) }.map { c to it } }) { it.second.name }
        if (subs != null) return Found(subs.first, subs.second)
        if (cats.none { c -> c.subs.any { usable(it.name) && wordIn(who, norm(it.name)) } }) {
            val byCat = mostSpecific(cats.filter { usable(it.name) && wordIn(who, norm(it.name)) }) { it.name }
            if (byCat != null) return Found(byCat, null)
        }
        return null
    }

    private fun <T> mostSpecific(matches: List<T>, name: (T) -> String): T? {
        if (matches.size <= 1) return matches.singleOrNull()
        val longest = matches.maxOf { norm(name(it)).length }
        return matches.filter { norm(name(it)).length == longest }.singleOrNull()
    }

    // ---------- payment methods ----------

    private fun matchMethod(d: DraftCandidate): CatalogMethod? {
        val digits = d.methodLast4
        var c: List<CatalogMethod> = when {
            d.methodType != null -> methods.filter { it.type == d.methodType }
            digits != null -> methods.filter { it.type.isCard } // "card XX1234": kind not stated, digits are
            else -> return null
        }
        if (digits != null && (d.methodType == null || d.methodType.isCard)) {
            // the digits must agree; a card whose digits were never recorded cannot contradict them,
            // so it stands in only when no card has these digits (the bank check below then decides)
            val exact = c.filter { it.last4 == digits }
            c = if (exact.isNotEmpty()) exact else c.filter { it.last4.isBlank() }
        }
        val bank = d.bank
        if (bank != null && c.isNotEmpty()) {
            val named = c.filter { it.bank.isNotBlank() && bankMatches(it.bank, bank) }
            c = when {
                named.isNotEmpty() -> named
                c.size == 1 && c[0].bank.isBlank() -> c // the lone method with no bank on record
                else -> emptyList() // every candidate names another bank, or several are unknown
            }
        }
        return c.singleOrNull()
    }

    private fun bankMatches(methodBank: String, textBank: String): Boolean {
        val a = bankKey(methodBank); val b = bankKey(textBank)
        return a.isNotEmpty() && b.isNotEmpty() && (a == b || a.contains(b) || b.contains(a))
    }

    private fun bankKey(s: String) = norm(s).split(' ').filter { it !in setOf("bank", "ltd", "limited", "of", "card", "payments") }.joinToString("")

    // ---------- text helpers ----------

    /** Lower case, "&" as "and", punctuation as spaces, and Latin accents dropped ("Café" = "Cafe"). Other scripts are left alone. */
    private fun norm(s: String): String =
        Normalizer.normalize(s.lowercase(), Normalizer.Form.NFD).replace(accents, "").replace("&", " and ")
            .map { if (it.isLetterOrDigit()) it else ' ' }.joinToString("").trim().replace(Regex(" +"), " ")

    private val accents = Regex("[\\u0300-\\u036f]")

    private fun same(a: String, b: String) = norm(a) == norm(b) && norm(a).isNotEmpty()

    /** Very short names ("Tax", "Gas") are fine as exact matches but too easy to hit inside a payee name. */
    private fun usable(name: String) = norm(name).length >= 4

    private fun wordIn(haystack: String, word: String) = " $haystack ".contains(" $word ")

    companion object {
        /** Reads the server's reference list; null when it is not what was expected. */
        fun fromJson(text: String): Catalog? {
            val root = MiniJson.parseOrNull(text) as? Map<*, *> ?: return null
            val cats = root["categories"] as? List<*> ?: return null
            val ms = root["paymentMethods"] as? List<*> ?: return null
            fun long(v: Any?): Long? = (v as? Double)?.takeIf { it == Math.floor(it) }?.toLong()
            val categories = cats.mapNotNull { c ->
                val m = c as? Map<*, *> ?: return@mapNotNull null
                val name = (m["name"] as? String)?.takeIf { it.isNotBlank() } ?: return@mapNotNull null
                CatalogCategory(
                    long(m["id"]) ?: return@mapNotNull null, name, (m["type"] as? String)?.uppercase() ?: "EXPENSE",
                    (m["subcategories"] as? List<*>).orEmpty().mapNotNull { s ->
                        val sm = s as? Map<*, *> ?: return@mapNotNull null
                        CatalogSub(long(sm["id"]) ?: return@mapNotNull null, (sm["name"] as? String)?.takeIf { it.isNotBlank() } ?: return@mapNotNull null)
                    },
                )
            }
            val methods = ms.mapNotNull { x ->
                val m = x as? Map<*, *> ?: return@mapNotNull null
                val type = MethodType.entries.firstOrNull { it.name == (m["type"] as? String)?.uppercase() } ?: return@mapNotNull null // OTHER cannot be guessed
                CatalogMethod(
                    long(m["id"]) ?: return@mapNotNull null, type, (m["name"] as? String)?.takeIf { it.isNotBlank() } ?: return@mapNotNull null,
                    m["bankName"] as? String ?: "", m["last4"] as? String ?: "", m["nickname"] as? String ?: "",
                )
            }
            // absent = an older server; present (even empty) = the account's own rules
            val rules = (root["categoryRules"] as? List<*>)?.mapNotNull { x ->
                val m = x as? Map<*, *> ?: return@mapNotNull null
                val words = (m["keywords"] as? List<*>).orEmpty().mapNotNull { (it as? String)?.trim()?.takeIf { w -> w.isNotEmpty() } }
                val category = (m["category"] as? String)?.trim()?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
                if (words.isEmpty()) return@mapNotNull null
                CatalogRule(
                    CategoryRule(
                        words, category, (m["subcategory"] as? String)?.trim()?.ifEmpty { null },
                        (m["merchant"] as? String)?.trim()?.ifEmpty { null }, m["anywhere"] == true,
                    ),
                    if ((m["direction"] as? String)?.uppercase() == "RECEIVED") Direction.CREDIT else Direction.DEBIT,
                )
            }
            return Catalog(categories, methods, rules)
        }
    }
}
