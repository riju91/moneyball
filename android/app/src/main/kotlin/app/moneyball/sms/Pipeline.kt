package app.moneyball.sms

import android.content.Context
import app.moneyball.sms.parser.Direction
import app.moneyball.sms.parser.DraftCandidate
import app.moneyball.sms.parser.DraftJson
import app.moneyball.sms.parser.IgnoreReason
import app.moneyball.sms.parser.ParseResult
import app.moneyball.sms.parser.RawSms
import app.moneyball.sms.parser.Senders
import app.moneyball.sms.parser.SmsParser

enum class Handled { NEW_DRAFT, SKIPPED, ALREADY_SEEN }

/** Counts identical texts within one inbox scan, so the second copy of a message gets its own id, as it did when it arrived. */
class ScanState { val counts = HashMap<String, Int>() }

/** One message in, one queue row out. The text of the message is not stored anywhere. */
object Pipeline {
    fun process(context: Context, sms: RawSms, scan: ScanState? = null, prefs: Prefs = Prefs.get(context), db: Db = Db.get(context)): Handled {
        val sender = Senders.normalize(sms.sender)
        // identical texts are numbered: by the scan, in the order they arrived; live, the first number not used yet
        val ordinal: Int
        if (scan != null) {
            val key = "$sender|${sms.body.trim()}"
            ordinal = (scan.counts[key] ?: 0) + 1
            scan.counts[key] = ordinal
            if (db.seen(SmsParser.externalId(sender, sms.body, ordinal))) return Handled.ALREADY_SEEN
        } else {
            var k = 1
            while (db.seen(SmsParser.externalId(sender, sms.body, k))) { k++; if (k > 200) return Handled.ALREADY_SEEN }
            ordinal = k
        }
        val extId = SmsParser.externalId(sender, sms.body, ordinal)
        return when (val r = SmsParser(prefs.parserSettings()).parse(sms, ordinal)) {
            is ParseResult.Candidate -> {
                // put the guess into the account's own words when its lists are on the phone
                val draft = prefs.catalog()?.refine(r.draft) ?: r.draft
                val json = DraftJson.body(draft, prefs.source)
                if (db.insertQueued(extId, sender, sms.receivedAtMillis, summary(draft), json)) Handled.NEW_DRAFT else Handled.ALREADY_SEEN
            }
            is ParseResult.Ignored -> {
                // texts from people and shops are not bank messages: they are not even listed
                if (r.reason == IgnoreReason.SENDER) Handled.SKIPPED
                else if (db.insertIgnored(extId, sender, sms.receivedAtMillis, r.reason.label)) Handled.SKIPPED else Handled.ALREADY_SEEN
            }
        }
    }

    /** "₹450.00 · Swiggy · Dining › Order-in · UPI" */
    fun summary(d: DraftCandidate): String = buildList {
        add((if (d.direction == Direction.CREDIT) "+" else "") + "₹" + d.amount.toPlainString())
        add(d.description)
        d.category?.let { add(if (d.subcategory != null) "$it › ${d.subcategory}" else it) }
        d.methodType?.let { add(it.label + (d.methodLast4?.let { l -> " ••$l" } ?: "")) }
            ?: d.methodName?.let { add(it) }
    }.joinToString(" · ")
}
