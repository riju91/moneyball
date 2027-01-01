package app.moneyball.sms

import android.content.Context
import androidx.work.Constraints
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import app.moneyball.sms.parser.Backoff
import app.moneyball.sms.parser.SendOutcome
import java.util.concurrent.TimeUnit

/** Sends whatever is queued and due, then arranges to wake up again for anything that must wait. */
class SendWorker(context: Context, params: WorkerParameters) : Worker(context, params) {

    override fun doWork(): Result {
        val prefs = Prefs.get(applicationContext)
        val db = Db.get(applicationContext)
        if (!prefs.configured || prefs.pausedReason != null) return Result.success()
        CatalogSync.refreshIfStale(applicationContext) // best effort; never blocks sending on failure

        var sent = 0
        var lastSummary = ""
        loop@ while (true) {
            val batch = db.due(System.currentTimeMillis(), 20)
            if (batch.isEmpty()) break
            for (row in batch) {
                val body = row.body ?: run { db.markFailed(row.id, "Nothing to send"); continue }
                val res = Sender.postDraft(prefs.baseUrl, prefs.apiKey, body)
                when (val o = SendOutcome.from(res.status, res.retryAfter, res.body)) {
                    SendOutcome.Sent -> { db.markSent(row.id); sent++; lastSummary = row.summary; prefs.lastSyncMillis = System.currentTimeMillis() }
                    is SendOutcome.Rejected -> db.markFailed(row.id, o.message.ifBlank { "The server refused this draft" })
                    SendOutcome.AuthFailed -> { pause(prefs, "The server refused the API key. It may have been revoked: create a new key and enter it in Setup."); break@loop }
                    SendOutcome.Misconfigured -> { pause(prefs, "The server address does not lead to a Moneyball API. Check it in Setup."); break@loop }
                    is SendOutcome.RetryLater -> {
                        val attempts = row.attempts + 1
                        val wait = Backoff.delaySeconds(attempts, o.afterSeconds)
                        db.retryLater(row.id, attempts, System.currentTimeMillis() + wait * 1000, "Will retry (${res.status ?: "no connection"})")
                        break@loop // the server or the network is struggling: stop for now
                    }
                }
            }
        }
        Notifier.draftsSent(applicationContext, prefs.baseUrl, sent, lastSummary)

        // anything still waiting gets its own wake-up at the time it is due
        if (prefs.pausedReason == null) db.nextQueuedAt()?.let { schedule(applicationContext, maxOf(it - System.currentTimeMillis(), 0L), "send-later") }
        return Result.success()
    }

    private fun pause(prefs: Prefs, reason: String) {
        prefs.pausedReason = reason
        Notifier.paused(applicationContext, reason)
    }

    companion object {
        /** Replacing a run that is midway is safe: the server drops a repeated draft by its external id. */
        fun schedule(context: Context, delayMs: Long = 0, name: String = "send-now") {
            val request = OneTimeWorkRequestBuilder<SendWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setInitialDelay(delayMs, TimeUnit.MILLISECONDS)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(name, ExistingWorkPolicy.REPLACE, request)
        }
    }
}
