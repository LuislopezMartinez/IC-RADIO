package radio.ic.console

import android.app.Activity
import android.app.Instrumentation
import android.content.Intent
import android.os.Bundle

class ConnectionSmokeTest : Instrumentation() {
    override fun onCreate(arguments: Bundle?) {
        super.onCreate(arguments)
        start()
    }

    override fun onStart() {
        val result = Bundle()
        try {
            val activity = startActivitySync(
                Intent(targetContext, ConsoleActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            ) as ConsoleActivity
            // Exercise the same JNI entry point as the dialog without addressing a real radio.
            val connect = ConsoleActivity::class.java.getDeclaredMethod(
                "connectToRadio", String::class.java, Int::class.javaPrimitiveType,
                Int::class.javaPrimitiveType, String::class.java, String::class.java, Long::class.javaPrimitiveType
            ).apply { isAccessible = true }
            runOnMainSync {
                connect.invoke(activity, "127.0.0.1", 50001, 182, "test", "test", 0L)
            }
            waitForIdleSync()
            result.putString("stream", "Connection JNI smoke test passed")
            finish(Activity.RESULT_OK, result)
        } catch (error: Throwable) {
            result.putString("stream", "Connection JNI smoke test failed: ${error.cause ?: error}")
            finish(Activity.RESULT_CANCELED, result)
        }
    }
}
