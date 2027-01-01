package app.moneyball.sms.parser

/** How long to wait before sending a queued draft again. */
object Backoff {
    private const val BASE_SECONDS = 30L
    private const val MAX_SECONDS = 6 * 60 * 60L

    /** Doubles from 30 seconds up to 6 hours; a longer wait asked for by the server wins. */
    fun delaySeconds(attempts: Int, serverAskedSeconds: Long? = null): Long {
        val n = (attempts - 1).coerceIn(0, 20)
        val own = (BASE_SECONDS shl n).coerceAtMost(MAX_SECONDS)
        return maxOf(own, serverAskedSeconds ?: 0L)
    }
}
