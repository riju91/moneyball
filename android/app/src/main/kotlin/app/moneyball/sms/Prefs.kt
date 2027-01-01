package app.moneyball.sms

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import app.moneyball.sms.parser.Catalog
import app.moneyball.sms.parser.DefaultRules
import app.moneyball.sms.parser.ParserSettings
import app.moneyball.sms.parser.RulesText
import app.moneyball.sms.parser.Senders

/** Settings. Only the API key is secret: it lives in Keystore-backed encrypted storage. */
class Prefs private constructor(context: Context) {
    private val plain: SharedPreferences = context.getSharedPreferences("settings", Context.MODE_PRIVATE)
    private val secret: SharedPreferences? = openSecret(context)

    var baseUrl: String
        get() = plain.getString("baseUrl", "") ?: ""
        set(v) = plain.edit().putString("baseUrl", v).apply()

    var apiKey: String
        get() = secret?.getString("apiKey", "") ?: ""
        set(v) { secret?.edit()?.putString("apiKey", v)?.apply() }

    /** The label stored on each draft so the review page can show where it came from. */
    var source: String
        get() = plain.getString("source", "android-sms")?.ifBlank { "android-sms" } ?: "android-sms"
        set(v) = plain.edit().putString("source", v.trim().ifBlank { "android-sms" }).apply()

    var includeCredits: Boolean
        get() = plain.getBoolean("includeCredits", false)
        set(v) = plain.edit().putBoolean("includeCredits", v).apply()

    var includeAtm: Boolean
        get() = plain.getBoolean("includeAtm", false)
        set(v) = plain.edit().putBoolean("includeAtm", v).apply()

    var allowedSenders: Set<String>
        get() = plain.getStringSet("allowedSenders", emptySet()) ?: emptySet()
        set(v) = plain.edit().putStringSet("allowedSenders", v).apply()

    var blockedSenders: Set<String>
        get() = plain.getStringSet("blockedSenders", emptySet()) ?: emptySet()
        set(v) = plain.edit().putStringSet("blockedSenders", v).apply()

    var debitRulesText: String
        get() = plain.getString("debitRules", null) ?: RulesText.format(DefaultRules.debit)
        set(v) = plain.edit().putString("debitRules", v).apply()

    var creditRulesText: String
        get() = plain.getString("creditRules", null) ?: RulesText.format(DefaultRules.credit)
        set(v) = plain.edit().putString("creditRules", v).apply()

    fun resetRules() = plain.edit().remove("debitRules").remove("creditRules").apply()

    /** Set when the server says the key is wrong or the address is wrong; nothing is sent until it is fixed. */
    var pausedReason: String?
        get() = plain.getString("pausedReason", null)
        set(v) = plain.edit().apply { if (v == null) remove("pausedReason") else putString("pausedReason", v) }.apply()

    var lastSyncMillis: Long
        get() = plain.getLong("lastSync", 0L)
        set(v) = plain.edit().putLong("lastSync", v).apply()

    val configured: Boolean get() = baseUrl.isNotBlank() && apiKey.isNotBlank()

    // ---- the account's own categories and payment methods, used only to guess better ----

    /** When the list was last loaded, and when a load was last tried (so a failing server is not asked on every screen). */
    var catalogAt: Long
        get() = plain.getLong("catalogAt", 0L)
        private set(v) = plain.edit().putLong("catalogAt", v).apply()

    var catalogTriedAt: Long
        get() = plain.getLong("catalogTriedAt", 0L)
        set(v) = plain.edit().putLong("catalogTriedAt", v).apply()

    private var cachedFor: String? = null
    private var cachedCatalog: Catalog? = null

    /** Kept in the encrypted store with the key: payment method names carry bank names and card digits. */
    @Synchronized
    fun catalog(): Catalog? {
        val json = secret?.getString("catalog", null) ?: return null
        if (json != cachedFor) { cachedCatalog = Catalog.fromJson(json); cachedFor = json }
        return cachedCatalog
    }

    @Synchronized
    fun saveCatalog(json: String) {
        secret?.edit()?.putString("catalog", json)?.apply()
        catalogAt = System.currentTimeMillis()
        cachedFor = null
    }

    /** The list belongs to one account: forget it when the server or the key changes. */
    @Synchronized
    fun clearCatalog() {
        secret?.edit()?.remove("catalog")?.apply()
        plain.edit().remove("catalogAt").remove("catalogTriedAt").apply()
        cachedFor = null; cachedCatalog = null
    }

    fun parserSettings(): ParserSettings {
        // an empty list is a choice (no rules, so no guesses); the starting rules apply only while none were ever saved
        val debit = RulesText.parse(debitRulesText).rules
        val credit = RulesText.parse(creditRulesText).rules
        return ParserSettings(
            includeCredits = includeCredits, includeAtm = includeAtm,
            allowedSenders = allowedSenders, blockedSenders = blockedSenders,
            debitRules = debit, creditRules = credit,
        )
    }

    fun addBlockedSender(raw: String) {
        blockedSenders = blockedSenders + Senders.normalize(raw)
    }

    companion object {
        @Volatile private var instance: Prefs? = null
        fun get(context: Context): Prefs =
            instance ?: synchronized(this) { instance ?: Prefs(context.applicationContext).also { instance = it } }

        private fun openSecret(context: Context): SharedPreferences? {
            fun create() = EncryptedSharedPreferences.create(
                context, "secret",
                MasterKey.Builder(context).setKeyScheme(MasterKey.KeyScheme.AES256_GCM).build(),
                EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
                EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
            )
            return try {
                create()
            } catch (_: Exception) {
                // the Keystore key can be lost (for example after a lock-screen reset): start the key over
                context.deleteSharedPreferences("secret")
                try { create() } catch (_: Exception) { null }
            }
        }
    }
}
