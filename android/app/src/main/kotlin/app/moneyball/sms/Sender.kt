package app.moneyball.sms

import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

class HttpResult(val status: Int?, val retryAfter: String?, val body: String)

/** The two network calls the app makes: POST a draft, and GET the reference list. Redirects are never followed, so the key can't be handed elsewhere. */
object Sender {
    fun postDraft(baseUrl: String, apiKey: String, json: String): HttpResult =
        exchange(baseUrl, apiKey, "/api/v1/integrations/drafts", "POST", json, maxBody = 2_000)

    /** The account's own categories and payment methods, for guessing in its words. Read only. */
    fun getReference(baseUrl: String, apiKey: String): HttpResult =
        exchange(baseUrl, apiKey, "/api/v1/integrations/reference", "GET", null, maxBody = 1_000_000)

    private fun exchange(baseUrl: String, apiKey: String, path: String, method: String, json: String?, maxBody: Int): HttpResult {
        var conn: HttpURLConnection? = null
        return try {
            conn = (URL(baseUrl + path).openConnection() as HttpURLConnection).apply {
                requestMethod = method
                connectTimeout = 15_000
                readTimeout = 30_000 // a sleeping free-plan server can take a while to wake
                instanceFollowRedirects = false
                doOutput = json != null
                setRequestProperty("Authorization", "Bearer $apiKey")
                if (json != null) setRequestProperty("Content-Type", "application/json; charset=utf-8")
                setRequestProperty("Accept", "application/json")
            }
            if (json != null) conn.outputStream.use { it.write(json.toByteArray(Charsets.UTF_8)) }
            val status = conn.responseCode
            val stream = if (status >= 400) conn.errorStream else conn.inputStream
            // a reply cut at the limit is not valid JSON, so it is refused rather than half used
            val body = stream?.use { s -> s.readBytes().toString(Charsets.UTF_8).take(maxBody) } ?: ""
            HttpResult(status, conn.getHeaderField("Retry-After"), body)
        } catch (_: IOException) {
            HttpResult(null, null, "")
        } finally {
            conn?.disconnect()
        }
    }

    /** Sends a draft that the server is certain to refuse: 400 proves the key works, 401 proves it does not. */
    fun testConnection(baseUrl: String, apiKey: String): String {
        val r = postDraft(baseUrl, apiKey, """{"date":"not-a-date","amount":0,"source":"connection-test"}""")
        return when (r.status) {
            400, 422 -> "Connected. The server accepted the key."
            401, 403 -> "The server refused the key. Check that it is the whole key, and that it has not been revoked."
            404, 405 -> "Reached a server, but not a Moneyball API. Check the address."
            null -> "Could not reach the server. Check the address and your connection. A sleeping free server can need a minute."
            in 200..299 -> "Connected."
            else -> "The server answered ${r.status}. Try again in a moment."
        }
    }
}
