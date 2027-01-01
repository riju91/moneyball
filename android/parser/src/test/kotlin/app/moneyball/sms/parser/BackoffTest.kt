package app.moneyball.sms.parser

import kotlin.test.Test
import kotlin.test.assertEquals

class BackoffTest {
    @Test fun `waits double and then stop growing`() {
        assertEquals(30, Backoff.delaySeconds(1))
        assertEquals(60, Backoff.delaySeconds(2))
        assertEquals(120, Backoff.delaySeconds(3))
        assertEquals(6 * 3600, Backoff.delaySeconds(30))
        assertEquals(6 * 3600, Backoff.delaySeconds(1000))
    }

    @Test fun `the server's longer wait wins but a shorter one does not`() {
        assertEquals(600, Backoff.delaySeconds(1, 600))
        assertEquals(60, Backoff.delaySeconds(2, 5))
    }

    @Test fun `nonsense attempt counts do not break it`() {
        assertEquals(30, Backoff.delaySeconds(0))
        assertEquals(30, Backoff.delaySeconds(-5))
    }
}
