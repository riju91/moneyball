package app.moneyball.sms.parser

/** What to do with a queued draft after the server (or the network) answered. */
sealed interface SendOutcome {
    /** Accepted, or already there from an earlier attempt. Remove from the queue. */
    data object Sent : SendOutcome
    /** The server will never accept this one. Mark it failed and stop retrying it. */
    data class Rejected(val message: String) : SendOutcome
    /** The key is wrong or revoked. Stop sending everything and tell the person. */
    data object AuthFailed : SendOutcome
    /** The address is wrong (404/405). Stop sending everything and tell the person. */
    data object Misconfigured : SendOutcome
    /** Try again later; [afterSeconds] is the server's Retry-After when it gave one. */
    data class RetryLater(val afterSeconds: Long?) : SendOutcome

    companion object {
        /** [status] is null when no answer came at all (no network, timeout, TLS failure). */
        fun from(status: Int?, retryAfterHeader: String? = null, body: String = ""): SendOutcome = when {
            status == null -> RetryLater(null)
            status in 200..299 -> Sent
            status == 401 || status == 403 -> AuthFailed
            // a redirect is never followed, so the key cannot be handed to another address
            status in 300..399 || status == 404 || status == 405 -> Misconfigured
            status == 429 -> RetryLater(retryAfterHeader?.trim()?.toLongOrNull()?.coerceIn(1, 3600))
            status == 408 || status == 425 || status >= 500 -> RetryLater(retryAfterHeader?.trim()?.toLongOrNull()?.coerceIn(1, 3600))
            status in 400..499 -> Rejected(body.take(200))
            else -> RetryLater(null)
        }
    }
}
