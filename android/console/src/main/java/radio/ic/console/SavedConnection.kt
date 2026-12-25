package radio.ic.console

import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyStore
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

internal data class RadioEndpoint(val host: String, val port: Int, val address: Int, val user: String) {
    fun write(edit: SharedPreferences.Editor): SharedPreferences.Editor = edit
        .putString("host", host).putInt("port", port).putInt("address", address).putString("user", user)

    fun identity() = "$host\u0000$port\u0000$address\u0000$user".toByteArray(Charsets.UTF_8)

    companion object {
        fun read(prefs: SharedPreferences) = RadioEndpoint(prefs.getString("host", "").orEmpty(),
            prefs.getInt("port", 50001), prefs.getInt("address", 182), prefs.getString("user", "").orEmpty())
    }
}

internal class RadioCredentials(val endpoint: RadioEndpoint, val password: String)

internal class SavedConnection(private val prefs: SharedPreferences) {
    fun load(): RadioCredentials? = runCatching {
        val encrypted = prefs.getString("password", null) ?: return null
        val iv = prefs.getString("iv", null) ?: return null
        val endpoint = RadioEndpoint.read(prefs)
        val key = store().getKey(ALIAS, null) as? SecretKey ?: return null
        val decoder = Base64.getDecoder()
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, decoder.decode(iv)))
        cipher.updateAAD(endpoint.identity())
        RadioCredentials(endpoint, cipher.doFinal(decoder.decode(encrypted)).toString(Charsets.UTF_8))
    }.getOrNull()

    fun remember(credentials: RadioCredentials): Boolean = runCatching {
        val saved = load()
        if (saved?.endpoint == credentials.endpoint && saved.password == credentials.password) return true
        val key = store().getKey(ALIAS, null) as? SecretKey
            ?: KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
                init(KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .build())
                generateKey()
            }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key)
        cipher.updateAAD(credentials.endpoint.identity())
        val encoder = Base64.getEncoder()
        val encrypted = cipher.doFinal(credentials.password.toByteArray(Charsets.UTF_8))
        credentials.endpoint.write(prefs.edit())
            .putString("password", encoder.encodeToString(encrypted))
            .putString("iv", encoder.encodeToString(cipher.iv))
            .apply()
    }.isSuccess

    private fun store() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    private companion object {
        const val ALIAS = "ic-radio-console-connection"
    }
}
