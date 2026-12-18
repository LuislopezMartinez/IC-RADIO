package radio.ic.mobile

import android.Manifest
import android.annotation.SuppressLint
import android.content.pm.PackageManager
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.media.AudioManager
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.WindowManager
import android.widget.Button
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions

class MainActivity : ComponentActivity() {
    private lateinit var host: EditText
    private lateinit var port: EditText
    private lateinit var key: EditText
    private lateinit var connect: Button
    private lateinit var scan: Button
    private lateinit var ptt: Button
    private lateinit var status: TextView
    private lateinit var detail: TextView
    private lateinit var connectionPanel: LinearLayout
    private lateinit var connectionToggle: Button
    private lateinit var linkIndicator: Indicator
    private lateinit var micIndicator: Indicator
    private var route: RadioRoute? = null
    private lateinit var savedRadio: SavedRadio
    private var link: RadioLink? = null
    private var connection: PairingCode? = null
    private var authenticated = false
    private var reconnecting = false
    private var retry = 0
    private var resumed = false
    private var saveFailed = false
    private var micFailed = false
    private val reconnectHandler = Handler(Looper.getMainLooper())
    private var held = false
    private var completingTouch = false
    private var state: RadioState? = null
    private var permissionPending = false
    private val requestMic = registerForActivityResult(ActivityResultContracts.RequestPermission()) {
        permissionPending = false
        if (!isFinishing && !isDestroyed && connection == null) openLink()
    }
    private val scanQR = registerForActivityResult(ScanContract()) { result ->
        val contents = result.contents ?: return@registerForActivityResult
        val pairing = PairingCode.parse(contents)
        if (pairing == null) {
            detail.text = "Este QR no contiene una conexión local de IC-RADIO."
        } else {
            host.setText(pairing.host)
            port.setText(pairing.port)
            key.setText(pairing.key)
            requestConnection()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.statusBarColor = screenColor
        window.navigationBarColor = screenColor
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        volumeControlStream = AudioManager.STREAM_MUSIC
        savedRadio = SavedRadio(getPreferences(MODE_PRIVATE))
        val column = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(24), dp(24), dp(24), dp(24))
            isFocusableInTouchMode = true
        }
        val scroll = ScrollView(this).apply {
            isFillViewport = true
            setBackgroundColor(screenColor)
            addView(column)
        }
        column.addView(text("IC-RADIO", 30, ink, true))
        connectionToggle = button("Configurar conexión", surface).apply {
            setOnClickListener { setConnectionPanel(connectionPanel.visibility != View.VISIBLE) }
        }
        column.addView(connectionToggle, LinearLayout.LayoutParams(-1, dp(48)).apply { topMargin = dp(8) })
        connectionPanel = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            visibility = View.GONE
        }
        column.addView(connectionPanel)

        val fields = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            setPadding(0, dp(18), 0, 0)
        }
        host = field("IP del PC", InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI)
        host.setText(savedRadio.host)
        port = field("Puerto", InputType.TYPE_CLASS_NUMBER)
        port.setText(savedRadio.port)
        fields.addView(host, LinearLayout.LayoutParams(0, dp(52), 1f))
        fields.addView(port, LinearLayout.LayoutParams(dp(96), dp(52)).apply { marginStart = dp(8) })
        connectionPanel.addView(fields)
        key = field("Clave de IC-RADIO", InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD)
        key.setText(savedRadio.password())
        key.importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
        connectionPanel.addView(key, LinearLayout.LayoutParams(-1, dp(52)).apply { topMargin = dp(8) })
        connect = button("Conectar", surface).apply {
            setOnClickListener {
                if (connection != null) disconnect() else requestConnection()
            }
        }
        scan = button("Escanear QR", surface).apply {
            visibility = if (packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY)) {
                View.VISIBLE
            } else {
                View.GONE
            }
            setOnClickListener {
                scanQR.launch(ScanOptions()
                    .setCaptureActivity(PortraitScannerActivity::class.java)
                    .setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                    .setPrompt("Escanea el QR que muestra IC-RADIO")
                    .setBeepEnabled(false)
                    .setOrientationLocked(true))
            }
        }
        connectionPanel.addView(LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            addView(connect, LinearLayout.LayoutParams(0, -1, 1f))
            addView(scan, LinearLayout.LayoutParams(0, -1, 1f).apply { marginStart = dp(8) })
        }, LinearLayout.LayoutParams(-1, dp(48)).apply { topMargin = dp(12) })

        linkIndicator = Indicator("Enlace", R.drawable.ic_link)
        micIndicator = Indicator("Micrófono TX", R.drawable.ic_tx_source)
        column.addView(LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            isBaselineAligned = false
            addView(linkIndicator.card, LinearLayout.LayoutParams(0, -1, 1f))
            addView(micIndicator.card, LinearLayout.LayoutParams(0, -1, 1f).apply { marginStart = dp(8) })
        }, LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(16) })

        status = text("DESCONECTADO", 21, muted, true).apply { gravity = Gravity.CENTER }
        column.addView(status, LinearLayout.LayoutParams(-1, dp(38)).apply { topMargin = dp(22) })
        detail = text("Conecta el móvil y el PC a la misma red.", 14, muted).apply {
            gravity = Gravity.CENTER
        }
        column.addView(detail, LinearLayout.LayoutParams(-1, -2))

        ptt = button("PTT", idlePTT).apply {
            textSize = 46f
            typeface = Typeface.create("sans-serif-condensed", Typeface.BOLD)
            minimumHeight = dp(150)
            setOnClickListener {
                if (completingTouch) return@setOnClickListener
                val active = link
                if (sendPress()) postDelayed({
                    if (link === active && !held) active?.ptt(RadioLink.RELEASE)
                }, 350)
            }
            installPTTGesture(this)
        }
        column.addView(ptt, LinearLayout.LayoutParams(-1, dp(150), 1f).apply { topMargin = dp(16) })
        setContentView(scroll)
        column.requestFocus()
        render()
    }

    // The standard button click handles keyboard and accessibility activation.
    // Touch needs the separate down and up events for held PTT.
    @SuppressLint("ClickableViewAccessibility")
    private fun installPTTGesture(button: Button) {
        button.setOnTouchListener { view, event ->
            when (event.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    if (!held && sendPress()) {
                        held = true
                        view.isPressed = true
                        view.parent.requestDisallowInterceptTouchEvent(true)
                    }
                }
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                    if (held) {
                        held = false
                        view.isPressed = false
                        link?.ptt(if (event.actionMasked == MotionEvent.ACTION_UP) {
                            RadioLink.RELEASE
                        } else {
                            RadioLink.CANCEL
                        })
                        if (event.actionMasked == MotionEvent.ACTION_UP) {
                            completingTouch = true
                            view.performClick()
                            completingTouch = false
                        }
                        render()
                    }
                }
            }
            true
        }
    }

    private fun sendPress(): Boolean {
        val current = state ?: return false
        if (!current.pttEnabled) return false
        if (current.pttNeedsMic && !micAllowed()) {
            detail.text = "Activa el permiso de micrófono para transmitir."
            return false
        }
        val active = link ?: return false
        micFailed = false
        active.ptt(RadioLink.PRESS)
        return true
    }

    private fun requestConnection() {
        if (host.text.isBlank()) {
            host.error = "Escribe la IP del PC"
            return
        }
        if ((port.text.toString().toIntOrNull() ?: 0) !in 1..65535) {
            port.error = "Puerto entre 1 y 65535"
            return
        }
        if (key.text.toString().toByteArray(Charsets.UTF_8).size !in 16..128) {
            key.error = "Usa la clave configurada en el PC"
            return
        }
        if (micAllowed()) {
            openLink()
        } else if (!permissionPending) {
            permissionPending = true
            render()
            requestMic.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    private fun micAllowed() = checkSelfPermission(Manifest.permission.RECORD_AUDIO) ==
        PackageManager.PERMISSION_GRANTED

    private fun openLink() {
        val address = host.text.toString().trim()
        val number = port.text.toString().toIntOrNull() ?: return
        val password = key.text.toString()
        if (address.isEmpty() || number !in 1..65535 || password.toByteArray(Charsets.UTF_8).size !in 16..128) return
        val target = PairingCode(address, number.toString(), password)
        connection = target
        authenticated = false
        saveFailed = false
        micFailed = false
        retry = 0
        getSystemService(android.view.inputmethod.InputMethodManager::class.java)
            .hideSoftInputFromWindow(key.windowToken, 0)
        key.clearFocus()
        startLink(target)
    }

    private fun startLink(target: PairingCode) {
        lateinit var active: RadioLink
        active = RadioLink(applicationContext, target.host, target.port.toInt(), target.key, {
            runOnUiThread {
                if (link === active) {
                    if (!authenticated) saveFailed = !savedRadio.remember(target)
                    if (!authenticated) setConnectionPanel(false)
                    authenticated = true
                    reconnecting = false
                    retry = 0
                }
            }
        }, { next, nextRoute ->
            runOnUiThread {
                if (link === active) {
                    state = next
                    route = nextRoute
                    render()
                }
            }
        }, { message ->
            runOnUiThread {
                if (link === active) {
                    if (authenticated) reconnect(target) else disconnect(message)
                }
            }
        }, {
            runOnUiThread {
                if (link === active) {
                    micFailed = true
                    render()
                }
            }
        })
        link = active
        active.setInteractive(resumed && hasWindowFocus())
        render()
        active.start()
    }

    private fun reconnect(target: PairingCode) {
        link = null
        state = null
        route = null
        held = false
        ptt.isPressed = false
        reconnecting = true
        render()
        val delayMillis = 1000L shl retry.coerceAtMost(3)
        retry++
        reconnectHandler.postDelayed({
            if (connection === target && link == null) startLink(target)
        }, delayMillis)
    }

    private fun disconnect(message: String? = null) {
        reconnectHandler.removeCallbacksAndMessages(null)
        connection = null
        reconnecting = false
        authenticated = false
        saveFailed = false
        micFailed = false
        link?.close()
        link = null
        state = null
        route = null
        held = false
        ptt.isPressed = false
        render()
        if (message != null) detail.text = message
    }

    override fun onResume() {
        super.onResume()
        resumed = true
        link?.setInteractive(hasWindowFocus())
    }

    override fun onPause() {
        resumed = false
        updateLinkFocus(false)
        super.onPause()
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        updateLinkFocus(hasFocus && resumed)
    }

    private fun updateLinkFocus(interactive: Boolean) {
        link?.setInteractive(interactive)
        if (!interactive && held) {
            held = false
            ptt.isPressed = false
            render()
        }
    }

    override fun onDestroy() {
        reconnectHandler.removeCallbacksAndMessages(null)
        val active = link
        link = null
        connection = null
        active?.close()
        super.onDestroy()
    }

    private fun render() {
        val connected = connection != null
        host.isEnabled = !connected
        port.isEnabled = !connected
        key.isEnabled = !connected
        scan.isEnabled = !connected && !permissionPending
        connect.text = if (connected) "Desconectar" else "Conectar"
        val currentRoute = route
        val (linkText, linkTint) = when {
            reconnecting -> "Reconectando" to amber
            state == null -> if (connected) "Conectando al PC" to amber else "PC desconectado" to muted
            currentRoute?.radioConnected == true -> "PC y emisora conectados" to green
            currentRoute?.radioConnected == false -> "PC conectado\nEmisora desconectada" to amber
            else -> "PC conectado\nEstado de emisora desconocido" to amber
        }
        linkIndicator.update(linkText, linkTint)
        val (micText, micTint) = when (currentRoute?.androidMic) {
            true -> "Android seleccionado" to green
            false -> "Micrófono del PC seleccionado" to amber
            null -> "Selección desconocida" to muted
        }
        micIndicator.update(micText, micTint)
        status.text = when (state) {
            RadioState.RX, RadioState.RX_ONLY, RadioState.RX_PC -> "RX"
            RadioState.STARTING, RadioState.STARTING_PC -> "SOLICITANDO TX"
            RadioState.TX, RadioState.TX_PC -> "TX"
            RadioState.UNAVAILABLE -> "PTT NO DISPONIBLE"
            null -> when {
                reconnecting -> "RECONECTANDO"
                connected -> "CONECTANDO"
                else -> "DESCONECTADO"
            }
        }
        status.setTextColor(when (state) {
            RadioState.TX, RadioState.TX_PC -> red
            RadioState.RX, RadioState.RX_ONLY, RadioState.RX_PC -> green
            else -> muted
        })
        detail.text = when (state) {
            RadioState.RX -> if (micAllowed()) "" else "Permiso de micrófono desactivado"
            RadioState.RX_PC -> "PTT con el micrófono del PC"
            RadioState.RX_ONLY -> "Solo RX. Revisa la salida TX en el PC."
            RadioState.STARTING, RadioState.STARTING_PC -> "Esperando confirmación de la emisora"
            RadioState.TX -> "Micrófono activo"
            RadioState.TX_PC -> "Micrófono del PC activo"
            RadioState.UNAVAILABLE -> when {
                currentRoute?.radioConnected == false -> "Conecta la emisora desde IC-RADIO."
                currentRoute?.androidMic == false -> androidMicHint
                else -> "Comprueba la conexión y el audio en IC-RADIO."
            }
            null -> when {
                reconnecting -> "Se perdió el enlace. Reintentando por Wi-Fi."
                connected -> ""
                else -> "Conecta el móvil y el PC a la misma red."
            }
        }
        if (state == RadioState.RX_ONLY && currentRoute?.androidMic == false) {
            detail.text = androidMicHint
        }
        if (saveFailed && state != null && state?.needsMic != true) {
            detail.text = "Conectado. Android no pudo guardar la clave."
        }
        if (micFailed && connected) {
            detail.text = "El micrófono falló. Vuelve a pulsar PTT para reintentarlo."
        }
        ptt.isEnabled = held || state?.let { it.pttEnabled && (!it.pttNeedsMic || micAllowed()) } == true
        ptt.alpha = if (ptt.isEnabled) 1f else 0.55f
        ptt.background = panel(if (state?.transmitting == true) activePTT else idlePTT)
    }

    private fun setConnectionPanel(show: Boolean) {
        connectionPanel.visibility = if (show) View.VISIBLE else View.GONE
        connectionToggle.text = if (show) "Ocultar datos de conexión" else "Configurar conexión"
    }

    private inner class Indicator(title: String, icon: Int) {
        private val image = ImageView(this@MainActivity).apply {
            setImageResource(icon)
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }
        private val value = text("", 14, muted, true).apply { gravity = Gravity.CENTER }
        val card = LinearLayout(this@MainActivity).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.TOP or Gravity.CENTER_HORIZONTAL
            minimumHeight = dp(132)
            setPadding(dp(8), dp(12), dp(8), dp(12))
            background = GradientDrawable().apply {
                setColor(surface)
                cornerRadius = dp(14).toFloat()
            }
            addView(image, LinearLayout.LayoutParams(dp(42), dp(42)))
            addView(text(title, 14, ink, true), LinearLayout.LayoutParams(-2, -2).apply { topMargin = dp(4) })
            addView(value, LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(4) })
        }

        fun update(label: String, tint: Int) {
            if (value.text != label) value.text = label
            value.setTextColor(tint)
            image.setColorFilter(tint)
        }
    }

    private fun field(hintText: String, kind: Int) = EditText(this).apply {
        hint = hintText
        contentDescription = hintText
        inputType = kind
        isSingleLine = true
        setTextColor(ink)
        setHintTextColor(muted)
        setPadding(dp(14), 0, dp(14), 0)
        background = panel(surface)
    }

    private fun button(label: String, color: Int) = Button(this).apply {
        text = label
        textSize = 16f
        isAllCaps = false
        setTextColor(ink)
        background = panel(color)
    }

    private fun text(label: String, size: Int, color: Int, bold: Boolean = false) = TextView(this).apply {
        text = label
        textSize = size.toFloat()
        setTextColor(color)
        if (bold) setTypeface(typeface, Typeface.BOLD)
    }

    private fun panel(color: Int) = RippleDrawable(
        ColorStateList.valueOf(0x33FFFFFF),
        GradientDrawable().apply {
            setColor(color)
            cornerRadius = dp(14).toFloat()
        },
        null
    )

    private fun dp(value: Int) = (value * resources.displayMetrics.density + 0.5f).toInt()

    companion object {
        private val screenColor = Color.rgb(14, 20, 28)
        private val surface = Color.rgb(31, 42, 55)
        private val ink = Color.rgb(244, 249, 253)
        private val muted = Color.rgb(164, 182, 199)
        private val green = Color.rgb(103, 226, 168)
        private val amber = Color.rgb(255, 202, 117)
        private val red = Color.rgb(255, 149, 141)
        private val idlePTT = Color.rgb(26, 82, 114)
        private val activePTT = Color.rgb(159, 46, 44)
        private const val androidMicHint = "En el PC, selecciona Micrófono Android (red) en Audio → TX."
    }
}
