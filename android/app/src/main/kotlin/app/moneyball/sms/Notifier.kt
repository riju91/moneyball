package app.moneyball.sms

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat

object Notifier {
    private const val CHANNEL = "drafts"
    private const val ID_DRAFTS = 1
    private const val ID_PAUSED = 2

    fun createChannel(context: Context) {
        val m = context.getSystemService(NotificationManager::class.java)
        m.createNotificationChannel(NotificationChannel(CHANNEL, "Drafts to review", NotificationManager.IMPORTANCE_DEFAULT))
    }

    /** One notification per batch, so a backlog does not bury the phone. */
    fun draftsSent(context: Context, baseUrl: String, count: Int, lastSummary: String) {
        if (count <= 0) return
        val title = if (count == 1) "New draft expense" else "$count new draft expenses"
        val text = if (count == 1) "$lastSummary — tap to review" else "Tap to review them in Moneyball"
        notify(context, ID_DRAFTS, title, text, openIntent(context, "$baseUrl/drafts"))
    }

    fun paused(context: Context, reason: String) =
        notify(context, ID_PAUSED, "Moneyball SMS has stopped sending", reason, openIntent(context, null))

    private fun openIntent(context: Context, url: String?): PendingIntent {
        val intent = if (url != null) Intent(Intent.ACTION_VIEW, Uri.parse(url)) else Intent(context, MainActivity::class.java)
        return PendingIntent.getActivity(context, if (url != null) 1 else 2, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun notify(context: Context, id: Int, title: String, text: String, tap: PendingIntent) {
        val n = NotificationManagerCompat.from(context)
        if (!n.areNotificationsEnabled()) return
        val built = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_notify_chat)
            .setContentTitle(title).setContentText(text)
            .setStyle(NotificationCompat.BigTextStyle().bigText(text))
            .setContentIntent(tap).setAutoCancel(true).build()
        try { n.notify(id, built) } catch (_: SecurityException) { /* permission revoked meanwhile */ }
    }
}
