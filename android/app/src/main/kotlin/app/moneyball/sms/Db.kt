package app.moneyball.sms

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper

enum class Status { QUEUED, SENT, FAILED, IGNORED }

/** One line of history. It holds only what was extracted, never the text of the message. */
data class Row(
    val id: Long, val sender: String, val receivedAt: Long, val status: Status,
    val summary: String, val reason: String?, val message: String?, val attempts: Int, val body: String?,
)

/**
 * The local queue and history. The only thing kept besides settings. [body] is the request that
 * will be (or was) sent, and is cleared once the server has accepted it.
 */
class Db private constructor(context: Context) : SQLiteOpenHelper(context, "moneyball_sms.db", null, 2) {

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            """CREATE TABLE log (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                ext_id TEXT NOT NULL UNIQUE,
                received_at INTEGER NOT NULL,
                created_at INTEGER NOT NULL,
                sender TEXT NOT NULL,
                status TEXT NOT NULL,
                summary TEXT NOT NULL DEFAULT '',
                reason TEXT,
                message TEXT,
                attempts INTEGER NOT NULL DEFAULT 0,
                next_attempt_at INTEGER NOT NULL DEFAULT 0,
                body TEXT
            )""",
        )
        db.execSQL("CREATE INDEX log_status ON log(status, next_attempt_at)")
        db.execSQL("CREATE TABLE seen (ext_id TEXT PRIMARY KEY)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
        if (oldVersion < 2) {
            db.execSQL("CREATE TABLE seen (ext_id TEXT PRIMARY KEY)")
            db.execSQL("INSERT OR IGNORE INTO seen SELECT ext_id FROM log")
        }
    }

    /**
     * Every message id ever handled, kept even after the history is trimmed, so a rescan of the inbox
     * never brings back a message that was already sent or skipped. Ids are hashes: no text is kept.
     */
    fun seen(extId: String): Boolean =
        readableDatabase.rawQuery("SELECT 1 FROM seen WHERE ext_id = ?", arrayOf(extId)).use { it.moveToFirst() }

    /** False when this message was already seen (a rescan, or the same text twice). */
    fun insertQueued(extId: String, sender: String, receivedAt: Long, summary: String, body: String): Boolean =
        insert(extId, sender, receivedAt, Status.QUEUED, summary, null, body)

    fun insertIgnored(extId: String, sender: String, receivedAt: Long, reason: String): Boolean =
        insert(extId, sender, receivedAt, Status.IGNORED, "", reason, null)

    private fun insert(extId: String, sender: String, receivedAt: Long, status: Status, summary: String, reason: String?, body: String?): Boolean {
        val v = ContentValues().apply {
            put("ext_id", extId); put("received_at", receivedAt); put("created_at", System.currentTimeMillis())
            put("sender", sender); put("status", status.name); put("summary", summary)
            put("reason", reason); put("body", body)
        }
        val db = writableDatabase
        var inserted = false
        db.beginTransaction()
        try {
            inserted = db.insertWithOnConflict("log", null, v, SQLiteDatabase.CONFLICT_IGNORE) != -1L
            db.insertWithOnConflict("seen", null, ContentValues().apply { put("ext_id", extId) }, SQLiteDatabase.CONFLICT_IGNORE)
            db.setTransactionSuccessful()
        } finally {
            db.endTransaction()
        }
        if (inserted) prune()
        return inserted
    }

    fun due(now: Long, limit: Int): List<Row> =
        query("status = ? AND next_attempt_at <= ?", arrayOf(Status.QUEUED.name, now.toString()), "received_at ASC", limit)

    fun nextQueuedAt(): Long? = readableDatabase.rawQuery(
        "SELECT MIN(next_attempt_at) FROM log WHERE status = ?", arrayOf(Status.QUEUED.name),
    ).use { if (it.moveToFirst() && !it.isNull(0)) it.getLong(0) else null }

    fun recent(limit: Int): List<Row> = query(null, null, "received_at DESC", limit)

    fun counts(): Map<Status, Int> {
        val out = Status.entries.associateWith { 0 }.toMutableMap()
        readableDatabase.rawQuery("SELECT status, COUNT(*) FROM log GROUP BY status", null).use {
            while (it.moveToNext()) Status.entries.firstOrNull { s -> s.name == it.getString(0) }?.let { s -> out[s] = it.getInt(1) }
        }
        return out
    }

    fun markSent(id: Long) = update(id, Status.SENT, null, clearBody = true)
    fun markFailed(id: Long, message: String) = update(id, Status.FAILED, message, clearBody = false)

    fun retryLater(id: Long, attempts: Int, nextAt: Long, message: String) {
        val v = ContentValues().apply { put("attempts", attempts); put("next_attempt_at", nextAt); put("message", message) }
        writableDatabase.update("log", v, "id = ?", arrayOf(id.toString()))
    }

    /** Put failed drafts back in the queue, for when the cause (say, a wrong category name) has been fixed. */
    fun requeueFailed(): Int {
        val v = ContentValues().apply { put("status", Status.QUEUED.name); put("attempts", 0); put("next_attempt_at", 0); putNull("message") }
        return writableDatabase.update("log", v, "status = ?", arrayOf(Status.FAILED.name))
    }

    fun makeDueNow() {
        val v = ContentValues().apply { put("next_attempt_at", 0) }
        writableDatabase.update("log", v, "status = ?", arrayOf(Status.QUEUED.name))
    }

    fun delete(id: Long) { writableDatabase.delete("log", "id = ?", arrayOf(id.toString())) }

    fun clearAll() { writableDatabase.delete("log", null, null) }

    private fun update(id: Long, status: Status, message: String?, clearBody: Boolean) {
        val v = ContentValues().apply {
            put("status", status.name); put("message", message)
            if (clearBody) putNull("body")
        }
        writableDatabase.update("log", v, "id = ?", arrayOf(id.toString()))
    }

    /** History is for glancing at, so it is kept short. Waiting and failed items are never pruned. */
    private fun prune() {
        writableDatabase.execSQL(
            "DELETE FROM log WHERE status IN ('SENT','IGNORED') AND id NOT IN " +
                "(SELECT id FROM log WHERE status IN ('SENT','IGNORED') ORDER BY received_at DESC LIMIT 400)",
        )
    }

    private fun query(where: String?, args: Array<String>?, order: String, limit: Int): List<Row> {
        val out = mutableListOf<Row>()
        readableDatabase.query(
            "log", arrayOf("id", "sender", "received_at", "status", "summary", "reason", "message", "attempts", "body"),
            where, args, null, null, order, limit.toString(),
        ).use {
            while (it.moveToNext()) out += Row(
                it.getLong(0), it.getString(1), it.getLong(2), Status.valueOf(it.getString(3)), it.getString(4),
                it.getString(5), it.getString(6), it.getInt(7), it.getString(8),
            )
        }
        return out
    }

    companion object {
        @Volatile private var instance: Db? = null
        fun get(context: Context): Db =
            instance ?: synchronized(this) { instance ?: Db(context.applicationContext).also { instance = it } }
    }
}
