package radio.ic.mobile

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PairingCodeTest {
    private val code = "IC-RADIO-QR/1\n192.168.1.34\n7301\nYWJjZGVmZ2hpamtsbW5vcA"

    @Test
    fun readsAddressPortAndKey() {
        assertEquals(PairingCode("192.168.1.34", "7301", "abcdefghijklmnop"), PairingCode.parse(code))
    }

    @Test
    fun rejectsForeignCodesAndInvalidEndpoints() {
        for (invalid in listOf(
            "https://example.com/",
            code.replace("QR/1", "QR/2"),
            code.replace("192.168.1.34", "8.8.8.8"),
            code.replace("192.168.1.34", "192.168.1.256"),
            code.replace("7301", "80"),
            code.substringBeforeLast('\n') + "\nYWJj",
            code + "\nextra"
        )) {
            assertNull(PairingCode.parse(invalid))
        }
    }
}
