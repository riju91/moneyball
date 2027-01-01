package app.moneyball.sms

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.provider.Telephony
import app.moneyball.sms.parser.RawSms

/** Gets each incoming text from the system, parses it and queues a draft when it is an expense. */
class SmsReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Telephony.Sms.Intents.SMS_RECEIVED_ACTION) return
        val parts = Telephony.Sms.Intents.getMessagesFromIntent(intent) ?: return
        var queued = false
        // one long text arrives as several parts from the same sender: join them before reading
        for ((sender, pieces) in parts.groupBy { it.originatingAddress ?: "" }) {
            if (sender.isEmpty()) continue
            val body = pieces.joinToString("") { it.messageBody ?: "" }
            val at = pieces.first().timestampMillis.takeIf { it > 0 } ?: System.currentTimeMillis()
            if (Pipeline.process(context, RawSms(sender, body, at)) == Handled.NEW_DRAFT) queued = true
        }
        if (queued) SendWorker.schedule(context)
    }
}
