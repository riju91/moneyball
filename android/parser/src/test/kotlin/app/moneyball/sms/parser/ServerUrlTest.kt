package app.moneyball.sms.parser

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertNotNull

class ServerUrlTest {
    private fun ok(raw: String, local: Boolean = false) = ServerUrl.normalize(raw, local).url
    private fun bad(raw: String, local: Boolean = false) = assertNotNull(ServerUrl.normalize(raw, local).problem, raw).also { assertNull(ServerUrl.normalize(raw, local).url) }

    @Test fun `https addresses are tidied`() {
        assertEquals("https://app.onrender.com", ok("https://app.onrender.com/"))
        assertEquals("https://app.onrender.com", ok("  APP.onrender.com  "))
        assertEquals("https://example.com:8443/moneyball", ok("https://example.com:8443/moneyball/"))
    }

    @Test fun `plain http is refused`() {
        bad("http://app.onrender.com")
        bad("http://192.168.1.5:8080")
    }

    @Test fun `plain http is allowed only for local test servers when asked`() {
        bad("http://10.0.2.2:18080")
        assertEquals("http://10.0.2.2:18080", ok("http://10.0.2.2:18080", local = true))
        assertEquals("http://localhost:8080", ok("http://localhost:8080/", local = true))
        bad("http://app.onrender.com", local = true)
        bad("http://10.0.2.2.evil.com", local = true)
    }

    @Test fun `things that are not addresses`() {
        bad("")
        bad("   ")
        bad("https://")
        bad("https://user:pass@app.onrender.com")
        bad("https://app.onrender.com/?x=1")
        bad("ftp://app.onrender.com")
        bad("not a url")
    }
}
