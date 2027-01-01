package app.moneyball.sms.parser

import java.net.URI

/** Checks the server address the person types. Only HTTPS is accepted, except local test servers in debug builds. */
object ServerUrl {
    class Checked(val url: String?, val problem: String?)

    private val localHosts = setOf("10.0.2.2", "localhost", "127.0.0.1")

    fun normalize(raw: String, allowLocalHttp: Boolean = false): Checked {
        var s = raw.trim()
        if (s.isEmpty()) return Checked(null, "Enter the address of your Moneyball server.")
        if (!s.contains("://")) s = "https://$s"
        val uri = try { URI(s) } catch (_: Exception) { return Checked(null, "That does not look like a web address.") }
        val host = uri.host ?: return Checked(null, "That does not look like a web address.")
        val scheme = uri.scheme?.lowercase()
        if (uri.userInfo != null) return Checked(null, "Do not put a user name or password in the address.")
        if (uri.rawQuery != null || uri.rawFragment != null) return Checked(null, "Use just the address, with nothing after a ? or #.")
        val okHttp = scheme == "http" && allowLocalHttp && host in localHosts
        if (scheme != "https" && !okHttp) return Checked(null, "The address must start with https://")
        val port = if (uri.port >= 0) ":${uri.port}" else ""
        val path = (uri.rawPath ?: "").trimEnd('/')
        return Checked("$scheme://${host.lowercase()}$port$path", null)
    }
}
