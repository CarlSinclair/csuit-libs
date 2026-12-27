package com.csuit.shell

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.view.MotionEvent
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import kotlin.math.PI
import kotlin.math.asinh
import kotlin.math.floor
import kotlin.math.pow
import kotlin.math.tan
import org.json.JSONObject

/** Streets with pins on them, centred on the first pin. It is moved with a finger. */
@SuppressLint("ViewConstructor")
class StreetMap(private val host: PageHost, private val look: Look, n: JSONObject) : FrameLayout(host.activity) {
    private class Pin(val x: Double, val y: Double, val color: Int, val label: String)

    private val zoom = 15
    private val side = look.dp(256)
    private val pins = n.optJSONObject("data")?.nodes("pins").orEmpty().map {
        val lat = it.optDouble("lat") * PI / 180
        val all = 2.0.pow(zoom)
        Pin((it.optDouble("lng") + 180) / 360 * all, (1 - asinh(tan(lat)) / PI) / 2 * all, Color.parseColor(it.optString("color")), it.optString("label"))
    }
    private var midX = pins.firstOrNull()?.x ?: 0.0
    private var midY = pins.firstOrNull()?.y ?: 0.0
    private val tiles = mutableMapOf<Pair<Int, Int>, ImageView>()
    private val ground = FrameLayout(context)
    private val marks = Marks(context)

    init {
        layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, look.dp(320))
        clipChildren = true
        setBackgroundColor(look.border)
        contentDescription = pins.joinToString(", ") { it.label }
        val full = LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT)
        addView(ground, full)
        addView(marks, full)
        addView(look.label("© OpenStreetMap", 11f, Color.BLACK).apply {
            setBackgroundColor(Color.argb(190, 255, 255, 255))
            setPadding(look.dp(4), look.dp(1), look.dp(4), look.dp(1))
        }, LayoutParams(LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT, android.view.Gravity.BOTTOM or android.view.Gravity.END))
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        post { place() }
    }

    private fun place() {
        if (width == 0) return
        val left = midX - width / 2.0 / side
        val top = midY - height / 2.0 / side
        val across = floor(left).toInt()..floor(left + width.toDouble() / side).toInt()
        val down = floor(top).toInt()..floor(top + height.toDouble() / side).toInt()
        for (at in tiles.keys.toList()) if (at.first !in across || at.second !in down) ground.removeView(tiles.remove(at))
        for (x in across) for (y in down) {
            val v = tiles.getOrPut(x to y) {
                ImageView(context).also {
                    it.scaleType = ImageView.ScaleType.FIT_XY
                    ground.addView(it, LayoutParams(side, side))
                    host.images.into(it, "https://tile.openstreetmap.org/$zoom/$x/$y.png", side)
                }
            }
            v.translationX = ((x - left) * side).toFloat()
            v.translationY = ((y - top) * side).toFloat()
        }
        marks.invalidate()
    }

    private var lastX = 0f
    private var lastY = 0f

    @SuppressLint("ClickableViewAccessibility")
    override fun onTouchEvent(e: MotionEvent): Boolean {
        when (e.actionMasked) {
            MotionEvent.ACTION_DOWN -> parent.requestDisallowInterceptTouchEvent(true)
            MotionEvent.ACTION_MOVE -> {
                midX -= (e.x - lastX) / side
                midY -= (e.y - lastY) / side
                place()
            }
        }
        lastX = e.x
        lastY = e.y
        return true
    }

    private inner class Marks(context: Context) : android.view.View(context) {
        private val fill = Paint(Paint.ANTI_ALIAS_FLAG)
        private val rim = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE
            strokeWidth = look.dp(3).toFloat()
            color = Color.WHITE
        }
        private val words = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            textSize = look.dp(13).toFloat()
            textAlign = Paint.Align.CENTER
            isFakeBoldText = true
            setShadowLayer(look.dp(2).toFloat(), 0f, 0f, Color.WHITE)
        }

        override fun onDraw(canvas: Canvas) {
            for (p in pins.asReversed()) {
                val x = ((p.x - midX) * side + width / 2.0).toFloat()
                val y = ((p.y - midY) * side + height / 2.0).toFloat()
                fill.color = p.color
                words.color = p.color
                canvas.drawCircle(x, y, look.dp(9).toFloat(), fill)
                canvas.drawCircle(x, y, look.dp(9).toFloat(), rim)
                canvas.drawText(p.label, x, y - look.dp(15), words)
            }
        }
    }
}
