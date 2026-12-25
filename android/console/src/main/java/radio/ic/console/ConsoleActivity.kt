package radio.ic.console

import android.Manifest
import android.app.NativeActivity
import android.app.AlertDialog
import android.content.pm.PackageManager
import android.media.AudioManager
import android.os.Bundle
import android.text.InputFilter
import android.text.InputType
import android.view.View
import android.view.WindowManager
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Toast
import java.util.concurrent.atomic.AtomicLong

class ConsoleActivity : NativeActivity() {
    companion object {
        private val attempts = AtomicLong()

        init {
            System.loadLibrary("icradio_console")
        }
    }

    private val rx = RxPlayback()
    private val tx = TxMicrophone()
    private val saved by lazy { SavedConnection(getSharedPreferences("confirmed_connection", MODE_PRIVATE)) }
    private var pending: Pair<Long, RadioCredentials>? = null
    private var settingsDialog: AlertDialog? = null
    private external fun connectToRadio(host: String, port: Int, address: Int, user: String, password: String, attempt: Long)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        volumeControlStream = AudioManager.STREAM_MUSIC
    }

    override fun onResume() {
        super.onResume()
        rx.setForeground(true)
        tx.setEnabled(true)
    }

    override fun onPause() {
        tx.setEnabled(false)
        rx.setForeground(false)
        super.onPause()
    }

    override fun onDestroy() {
        rx.close()
        super.onDestroy()
    }

    @Suppress("unused") // Invoked by the native RX stream.
    fun playRxAudio(samples: FloatArray): Boolean = rx.write(samples)

    @Suppress("unused") // Invoked by the native RX stream.
    fun stopRxAudio() = rx.stop()

    @Suppress("unused") // Invoked only for an explicit PTT action in the console.
    fun startTxMicrophone(): Boolean {
        if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
            runOnUiThread {
                if (!isFinishing && !isDestroyed) {
                    requestPermissions(arrayOf(Manifest.permission.RECORD_AUDIO), 100)
                }
            }
            return false
        }
        return tx.start()
    }

    @Suppress("unused")
    fun readTxMicrophone(samples: ShortArray): Int = tx.read(samples)

    @Suppress("unused")
    fun stopTxMicrophone() = tx.stop()

    @Suppress("unused")
    fun loadPttMode(): Int = getPreferences(MODE_PRIVATE).getInt("ptt_mode", 0)

    @Suppress("unused")
    fun savePttMode(mode: Int) = getPreferences(MODE_PRIVATE).edit().putInt("ptt_mode", mode).apply()

    @Suppress("unused")
    fun loadTxGain(): Int = getPreferences(MODE_PRIVATE).getInt("tx_gain_db", 0)

    @Suppress("unused")
    fun saveTxGain(gain: Int) = getPreferences(MODE_PRIVATE).edit().putInt("tx_gain_db", gain).apply()

    @Suppress("unused") // Invoked by the header button.
    fun connectLastRadio() = runOnUiThread {
        if (isFinishing || isDestroyed) return@runOnUiThread
        val credentials = saved.load()
        if (credentials == null) showConnectionSettings() else submit(credentials)
    }

    @Suppress("unused") // Called when the native link finishes successfully or fails.
    fun connectionFinished(attempt: Long, connected: Boolean) = runOnUiThread {
        val request = pending ?: return@runOnUiThread
        if (request.first != attempt) return@runOnUiThread
        pending = null
        if (connected && !saved.remember(request.second)) {
            Toast.makeText(this, "La contraseña no se pudo guardar", Toast.LENGTH_SHORT).show()
        }
    }

    private fun submit(credentials: RadioCredentials) {
        val id = attempts.incrementAndGet()
        pending = id to credentials
        val endpoint = credentials.endpoint
        connectToRadio(endpoint.host, endpoint.port, endpoint.address, endpoint.user, credentials.password, id)
    }

    @Suppress("unused") // Invoked on request by the native console.
    fun showConnectionSettings() = runOnUiThread {
        if (isFinishing || isDestroyed || settingsDialog?.isShowing == true) return@runOnUiThread
        val settings = getSharedPreferences("radio_connection", MODE_PRIVATE)
        val draft = RadioEndpoint.read(settings)
        val fields = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            val inset = (24 * resources.displayMetrics.density).toInt()
            setPadding(inset, 0, inset, inset)
        }
        fun field(label: String, value: String, type: Int, limit: Int) = EditText(this).apply {
            hint = label
            inputType = type
            isSingleLine = true
            filters = arrayOf(InputFilter.LengthFilter(limit))
            setText(value)
            fields.addView(this)
        }
        val text = InputType.TYPE_CLASS_TEXT
        val host = field("IP o nombre de la emisora / servidor", draft.host,
            text or InputType.TYPE_TEXT_VARIATION_URI, 253)
        val port = field("Puerto UDP", draft.port.toString(), InputType.TYPE_CLASS_NUMBER, 5)
        val address = field("Dirección CI-V (hex)", draft.address.toString(16).uppercase(), text, 2)
        val user = field("Usuario de red", draft.user, text, 16)
        val password = field("Contraseña de red", "", text or InputType.TYPE_TEXT_VARIATION_PASSWORD, 16)
        password.importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
        val dialog = AlertDialog.Builder(this)
            .setTitle("Conexión Icom LAN")
            .setView(ScrollView(this).apply { addView(fields) })
            .setNegativeButton("Cancelar", null)
            .setPositiveButton("Conectar", null)
            .create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                val endpoint = host.text.toString().trim()
                val udp = port.text.toString().toIntOrNull()
                val civ = address.text.toString().toIntOrNull(16)
                val username = user.text.toString()
                val secret = password.text.toString()
                when {
                    endpoint.isEmpty() || endpoint.any(Char::isWhitespace) -> host.error = "Introduce una IP o nombre de red"
                    udp == null || udp !in 1..65535 -> port.error = "Puerto entre 1 y 65535"
                    civ == null || civ !in 1..223 -> address.error = "Dirección entre 01 y DF"
                    !validCredential(username) -> user.error = "Introduce entre 1 y 16 caracteres ASCII"
                    else -> {
                        val target = RadioEndpoint(endpoint, udp, civ, username)
                        val key = if (secret.isEmpty()) saved.load()?.takeIf { it.endpoint == target }?.password
                            else secret
                        if (key == null || !validCredential(key)) {
                            password.error = "Introduce entre 1 y 16 caracteres ASCII"
                            return@setOnClickListener
                        }
                        target.write(settings.edit()).apply()
                        submit(RadioCredentials(target, key))
                        dialog.dismiss()
                    }
                }
            }
        }
        dialog.setOnDismissListener { settingsDialog = null }
        settingsDialog = dialog
        dialog.show()
    }

    private fun validCredential(value: String) = value.length in 1..16 && value.all { it in ' '..'~' }
}
