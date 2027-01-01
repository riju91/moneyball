package app.moneyball.sms

import android.content.Context
import app.moneyball.sms.parser.Catalog

/**
 * Keeps the account's category and payment method lists on the phone, so guesses can use the
 * account's own words. It is best effort: without a list (an old server, no connection) the app
 * guesses from its rules alone, exactly as before. Call these off the main thread.
 */
object CatalogSync {
    private const val STALE_MS = 6L * 3600 * 1000
    private const val RETRY_MS = 15L * 60 * 1000

    class Outcome(val ok: Boolean, val message: String)

    fun refresh(context: Context): Outcome {
        val prefs = Prefs.get(context)
        if (!prefs.configured) return Outcome(false, "Enter the server address and key first.")
        prefs.catalogTriedAt = System.currentTimeMillis()
        val r = Sender.getReference(prefs.baseUrl, prefs.apiKey)
        return when (r.status) {
            200 -> {
                val c = Catalog.fromJson(r.body)
                if (c == null) Outcome(false, "The server's reply was not a Moneyball list.")
                else { prefs.saveCatalog(r.body); Outcome(true, summary(c)) }
            }
            401, 403 -> Outcome(false, "The server refused the key.")
            404, 405 -> Outcome(false, "This server has no reference list yet. It needs the latest Moneyball version; until then guesses use the app's built-in rules alone.")
            null -> Outcome(false, "Could not reach the server.")
            else -> Outcome(false, "The server answered ${r.status}.")
        }
    }

    /** Loads the list when there is none or it is old, and not more often than every 15 minutes. */
    fun refreshIfStale(context: Context) {
        val prefs = Prefs.get(context)
        if (!prefs.configured || prefs.pausedReason != null) return
        val now = System.currentTimeMillis()
        if (now - prefs.catalogTriedAt < RETRY_MS) return
        if (prefs.catalog() != null && now - prefs.catalogAt < STALE_MS) return
        refresh(context)
    }

    fun summary(c: Catalog): String {
        val base = "${c.categories.size} categories, ${c.subcategoryCount} subcategories and ${c.methods.size} payment methods"
        val n = c.rules?.size ?: return "$base."
        return "$base, and $n ${if (n == 1) "rule" else "rules"}."
    }
}
