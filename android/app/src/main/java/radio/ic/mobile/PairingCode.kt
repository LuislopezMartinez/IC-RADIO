package radio.ic.mobile

import java.util.Base64

internal data class PairingCode(val host: String, val port: String, val key: String) {
    companion object {
        private val base64Url = Regex("[a-zA-Z0-9_-]+")

        fun parse(text: String): PairingCode? {
            if (text.length > 256) return null
            val fields = text.split('\n')
            if (fields.size != 4 || fields[0] != "IC-RADIO-QR/1" || fields[2] != "7301") return null
            val octets = fields[1].split('.').map { it.toIntOrNull() ?: return null }
            if (octets.size != 4 || octets.any { it !in 0..255 } ||
                fields[1] != octets.joinToString(".")) return null
            val local = octets[0] == 10 || octets[0] == 172 && octets[1] in 16..31 ||
                octets[0] == 192 && octets[1] == 168
            if (!local) return null
            val encoded = fields[3]
            if (!base64Url.matches(encoded)) return null
            val key = try {
                Base64.getUrlDecoder().decode(encoded)
            } catch (_: IllegalArgumentException) {
                return null
            }
            if (key.size !in 16..128) return null
            val password = key.toString(Charsets.UTF_8)
            if (!key.contentEquals(password.toByteArray(Charsets.UTF_8))) return null
            return PairingCode(fields[1], fields[2], password)
        }
    }
}
