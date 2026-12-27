package com.csuit.shell

import android.annotation.SuppressLint
import android.graphics.BitmapFactory
import android.util.Base64
import android.util.Log
import android.view.Gravity
import android.view.MotionEvent
import android.view.ViewGroup
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.SeekBar
import java.security.MessageDigest
import kotlin.math.atan2
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** The product's own puzzle: the person turns a picture upright while the phone does a small sum. */
class CaptchaView(private val host: PageHost, private val look: Look, private val node: JSONObject) {
    val root: LinearLayout = look.column()
    private val base = node.optString("url")
    private val texts = node.strings("labels")
    private val says = look.label("", 14f, look.muted)
    private val picture = ImageView(host.activity)
    private val slider = SeekBar(host.activity)
    private val again = look.button(texts["refresh"].orEmpty(), "sync", "soft") { host.scope.launch { start() } }
    private var id = ""
    private var nonce = ""
    private var solved = false
    private var checking: Job? = null
    private var expiry: Job? = null

    init {
        root.background = look.box(look.card, look.border)
        root.setPadding(look.dp(12), look.dp(12), look.dp(12), look.dp(12))
        root.addView(says)
        root.addView(picture, LinearLayout.LayoutParams(look.dp(170), look.dp(170)).apply {
            gravity = Gravity.CENTER_HORIZONTAL
            topMargin = look.dp(8)
        })
        slider.max = 360
        root.addView(slider, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, look.dp(48)))
        root.addView(again, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        slider.setOnSeekBarChangeListener(object : SeekBar.OnSeekBarChangeListener {
            override fun onProgressChanged(bar: SeekBar, value: Int, byPerson: Boolean) {
                picture.rotation = value.toFloat()
                if (byPerson) later(750, false)
            }

            override fun onStartTrackingTouch(bar: SeekBar) {}

            override fun onStopTrackingTouch(bar: SeekBar) = later(0, true)
        })
        turnByTouch()
        puzzle(false)
    }

    fun parts(): List<Part> = listOf(Part.Text("captcha_id", id), Part.Text("pow_nonce", nonce))

    fun check(): Boolean {
        if (!solved) {
            says.setTextColor(look.bad)
            says.text = texts["tooltip-disabled"].orEmpty().ifEmpty { node.optString("label") }
        }
        return solved
    }

    private fun puzzle(on: Boolean) {
        val v = if (on) android.view.View.VISIBLE else android.view.View.GONE
        picture.visibility = v
        slider.visibility = v
        again.visibility = v
    }

    @SuppressLint("ClickableViewAccessibility")
    private fun turnByTouch() {
        var from = 0.0
        var was = 0
        picture.setOnTouchListener { v, e ->
            if (solved) return@setOnTouchListener false
            val spot = IntArray(2)
            root.getLocationOnScreen(spot)
            val angle = Math.toDegrees(atan2(e.rawY - (spot[1] + v.top + v.height / 2.0), e.rawX - (spot[0] + v.left + v.width / 2.0)))
            when (e.action) {
                MotionEvent.ACTION_DOWN -> {
                    v.parent.requestDisallowInterceptTouchEvent(true)
                    from = angle
                    was = slider.progress
                }
                MotionEvent.ACTION_MOVE -> {
                    slider.progress = (((was + angle - from) % 360 + 360) % 360).toInt()
                    later(750, false)
                }
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> later(0, true)
            }
            true
        }
    }

    suspend fun start() {
        solved = false
        nonce = ""
        expiry?.cancel()
        says.setTextColor(look.muted)
        says.text = texts["busy"].orEmpty()
        val got = try {
            host.client.get(base + "new")
        } catch (e: ApiException) {
            return failed(e)
        } catch (e: ApiUnreachable) {
            return failed(e)
        }
        id = got.optString("id")
        val bits = id.split("_")
        if (bits.size != 4) return failed(IllegalStateException("puzzle id has ${bits.size} parts"))
        val visible = bits[3] != "0"
        if (visible) {
            val raw = got.optString("image")
            val bytes = Base64.decode(raw.substringAfter(','), Base64.DEFAULT)
            picture.setImageBitmap(BitmapFactory.decodeByteArray(bytes, 0, bytes.size))
            slider.isEnabled = true
            slider.progress = 0
            says.text = node.optString("label")
        }
        puzzle(visible)
        nonce = work(bits[1], bits[2].toIntOrNull() ?: 0)
        if (!visible) verify("0", true)
    }

    private fun failed(e: Exception) {
        Log.e("ShellCaptcha", "the puzzle could not be loaded", e)
        says.setTextColor(look.bad)
        says.setText(R.string.shell_load_error_text)
        again.visibility = android.view.View.VISIBLE
    }

    private suspend fun work(salt: String, zeros: Int): String {
        if (salt.isEmpty() || zeros <= 0) return ""
        return withContext(Dispatchers.Default) {
            val sha = MessageDigest.getInstance("SHA-256")
            var n = 0L
            while (true) {
                if (n % 1000 == 0L) ensureActive()
                val h = sha.digest((salt + n).toByteArray())
                var ok = true
                for (i in 0 until zeros) {
                    val half = if (i % 2 == 0) h[i / 2].toInt() shr 4 and 15 else h[i / 2].toInt() and 15
                    if (half != 0) {
                        ok = false
                        break
                    }
                }
                if (ok) return@withContext n.toString()
                n++
            }
            @Suppress("UNREACHABLE_CODE")
            ""
        }
    }

    private fun later(ms: Long, final: Boolean) {
        checking?.cancel()
        checking = host.scope.launch {
            delay(ms)
            verify((slider.progress % 360).toString(), final)
        }
    }

    private suspend fun verify(answer: String, final: Boolean) {
        while (nonce.isEmpty() && id.split("_").getOrNull(2)?.toIntOrNull().let { (it ?: 0) > 0 }) delay(50)
        val got = try {
            host.client.form(base + "verify", mapOf("captcha_id" to id, "captcha_solution" to answer, "pow_nonce" to nonce, "committed" to if (final) "1" else "0"))
        } catch (e: ApiException) {
            return failed(e)
        } catch (e: ApiUnreachable) {
            return failed(e)
        }
        if (got.optBoolean("success")) {
            solved = true
            puzzle(false)
            says.setTextColor(look.good)
            says.text = texts["verified"].orEmpty().ifEmpty { texts["secured"].orEmpty() }
            expiry?.cancel()
            expiry = host.scope.launch {
                delay(TTL_MS)
                start()
            }
        } else if (got.optBoolean("expired")) {
            start()
        } else if (id.endsWith("_0")) {
            failed(IllegalStateException("the sum was not accepted"))
        }
    }

    private companion object {
        const val TTL_MS = 5 * 60 * 1000L
    }
}
