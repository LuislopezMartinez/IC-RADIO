package radio.ic.mobile

import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyStore
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

internal class SavedRadio(private val preferences: SharedPreferences) {
    val host get() = preferences.getString("host", "").orEmpty()
    val port get() = preferences.getString("port", "7301") ?: "7301"

    fun password(): String = runCatching {
        val encrypted = preferences.getString("encrypted_key", null) ?: return ""
        val iv = preferences.getString("key_iv", null) ?: return ""
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        val decoder = Base64.getDecoder()
        cipher.init(Cipher.DECRYPT_MODE, secretKey(), GCMParameterSpec(128, decoder.decode(iv)))
        cipher.updateAAD(endpoint(host, port))
        cipher.doFinal(decoder.decode(encrypted)).toString(Charsets.UTF_8)
    }.getOrDefault("")

    fun remember(radio: PairingCode): Boolean = runCatching {
        if (host == radio.host && port == radio.port && password() == radio.key) return true
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, secretKey())
        cipher.updateAAD(endpoint(radio.host, radio.port))
        val encoder = Base64.getEncoder()
        val encrypted = cipher.doFinal(radio.key.toByteArray(Charsets.UTF_8))
        preferences.edit()
            .putString("host", radio.host)
            .putString("port", radio.port)
            .putString("encrypted_key", encoder.encodeToString(encrypted))
            .putString("key_iv", encoder.encodeToString(cipher.iv))
            .apply()
    }.isSuccess

    private fun endpoint(host: String, port: String) = "$host:$port".toByteArray(Charsets.UTF_8)

    private fun secretKey(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val alias = "ic-radio-connection"
        (store.getKey(alias, null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build())
            generateKey()
        }
    }
}
