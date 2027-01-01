package app.moneyball.sms

import android.content.Context
import android.provider.Telephony
import app.moneyball.sms.parser.RawSms

class ScanResult(val read: Int, val drafts: Int, val skipped: Int, val alreadySeen: Int)

/** Reads the messages already on the phone, for the days before the app was set up. */
object InboxScanner {
    fun scan(context: Context, days: Int): ScanResult {
        CatalogSync.refreshIfStale(context) // so the drafts made now already use the account's own names
        val since = System.currentTimeMillis() - days * 24L * 3600 * 1000
        var read = 0; var drafts = 0; var skipped = 0; var seen = 0
        val scan = ScanState()
        context.contentResolver.query(
            Telephony.Sms.Inbox.CONTENT_URI,
            arrayOf(Telephony.Sms.ADDRESS, Telephony.Sms.BODY, Telephony.Sms.DATE),
            "${Telephony.Sms.DATE} >= ?", arrayOf(since.toString()), "${Telephony.Sms.DATE} ASC",
        )?.use { c ->
            while (c.moveToNext()) {
                val sender = c.getString(0) ?: continue
                val body = c.getString(1) ?: continue
                read++
                when (Pipeline.process(context, RawSms(sender, body, c.getLong(2)), scan)) {
                    Handled.NEW_DRAFT -> drafts++
                    Handled.SKIPPED -> skipped++
                    Handled.ALREADY_SEEN -> seen++
                }
            }
        }
        if (drafts > 0) SendWorker.schedule(context)
        return ScanResult(read, drafts, skipped, seen)
    }
}
