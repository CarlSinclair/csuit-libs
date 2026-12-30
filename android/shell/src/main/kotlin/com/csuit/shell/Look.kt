package com.csuit.shell

import android.content.Context
import android.content.res.Configuration
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.text.InputType
import android.text.method.DigitsKeyListener
import android.util.Log
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.HorizontalScrollView
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.content.ContextCompat
import org.json.JSONObject

/** The colours of the products' own pages, light and dark, and the small parts drawn with them. */
class Look(val context: Context) {
    val dark: Boolean = isDark(context)
    val bg = c(if (dark) "#1a1a2e" else "#f4f6f8")
    val card = c(if (dark) "#16213e" else "#ffffff")
    val text = c(if (dark) "#e0e0e0" else "#2c3e50")
    val muted = c(if (dark) "#9ca3af" else "#6b7280")
    val border = c(if (dark) "#334155" else "#d6dbe1")
    val side = c(if (dark) "#0f3460" else "#243447")
    val sideText = c("#f2f3f7")
    val primary = ContextCompat.getColor(context, R.color.shell_accent)
    val onPrimary = ContextCompat.getColor(context, R.color.shell_on_accent)
    val bad = c(if (dark) "#f87171" else "#c0392b")
    val good = c(if (dark) "#4ade80" else "#1e8449")
    val warn = c(if (dark) "#fbbf24" else "#b7791f")
    val info = c(if (dark) "#60a5fa" else "#2471a3")

    private val density = context.resources.displayMetrics.density

    fun dp(v: Int): Int = (v * density).toInt()

    fun tone(name: String): Int = when (name) {
        "bad", "error", "danger" -> bad
        "good", "success" -> good
        "warn", "warning" -> warn
        "info" -> info
        "accent" -> primary
        else -> muted
    }

    /** What a badge of a tone is filled with. */
    fun solid(name: String): Int = when (name) {
        "bad", "error", "danger" -> c("#c0392b")
        "good", "success" -> c("#1e8449")
        "warn", "warning" -> c("#b7791f")
        "info" -> c("#2471a3")
        "accent" -> primary
        else -> c("#64748b")
    }

    /** The colour written as #rrggbb, or null when it is none. */
    fun color(hex: String): Int? = try {
        if (hex.isEmpty()) null else Color.parseColor(hex)
    } catch (e: IllegalArgumentException) {
        Log.w("ShellLook", "'$hex' is not a colour", e)
        null
    }

    /** Black or white, whichever is easier to read on [fill]. */
    fun inkOn(fill: Int): Int = if (androidx.core.graphics.ColorUtils.calculateContrast(Color.WHITE, fill) >= 3.5) Color.WHITE else c("#111827")

    fun faint(color: Int, alpha: Int = 40): Int = Color.argb(alpha, Color.red(color), Color.green(color), Color.blue(color))

    fun box(fill: Int, stroke: Int = 0, radius: Int = 10): GradientDrawable = GradientDrawable().apply {
        setColor(fill)
        cornerRadius = dp(radius).toFloat()
        if (stroke != 0) setStroke(maxOf(1, dp(1)), stroke)
    }

    /** Fills the view with its picture and crops it to a circle. */
    fun round(v: ImageView) = crop(v) { w, h, o -> o.setOval(0, 0, w, h) }

    fun rounded(v: ImageView, radius: Int) = crop(v) { w, h, o -> o.setRoundRect(0, 0, w, h, dp(radius).toFloat()) }

    private fun crop(v: ImageView, shape: (Int, Int, android.graphics.Outline) -> Unit) {
        v.scaleType = ImageView.ScaleType.CENTER_CROP
        v.clipToOutline = true
        v.outlineProvider = object : android.view.ViewOutlineProvider() {
            override fun getOutline(view: View, outline: android.graphics.Outline) = shape(view.width, view.height, outline)
        }
    }

    fun ring(color: Int, width: Int): GradientDrawable = GradientDrawable().apply {
        shape = GradientDrawable.OVAL
        setStroke(dp(width), color)
    }

    fun touch(view: View, base: GradientDrawable) {
        val mask = GradientDrawable().apply {
            setColor(Color.WHITE)
            cornerRadius = base.cornerRadius
        }
        view.background = RippleDrawable(android.content.res.ColorStateList.valueOf(faint(text, 50)), base, mask)
    }

    fun label(value: CharSequence, size: Float = 15f, color: Int = text, bold: Boolean = false): TextView = TextView(context).apply {
        text = value
        setTextColor(color)
        setTextSize(TypedValue.COMPLEX_UNIT_SP, size)
        if (bold) setTypeface(typeface, Typeface.BOLD)
    }

    /** Gives a field to type in the look of the page. */
    fun dress(e: EditText) {
        e.setTextColor(text)
        e.setHintTextColor(faint(muted, 160))
        e.setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
        e.setPadding(dp(12), dp(10), dp(12), dp(10))
        e.background = box(bg, border)
        e.minimumHeight = dp(46)
    }

    /** A field to type in, for the parts a product draws itself. [kind] is "", "number" or "money". */
    fun entry(value: String, hint: String = "", kind: String = ""): EditText = EditText(context).apply {
        inputType = InputType.TYPE_CLASS_TEXT
        if (kind == "number") inputType = InputType.TYPE_CLASS_NUMBER
        if (kind == "money") {
            inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL
            keyListener = DigitsKeyListener.getInstance("0123456789.,")
        }
        setText(value)
        setHint(hint)
        contentDescription = hint.ifEmpty { null }
        dress(this)
    }

    /** [view] under a small [name]. */
    fun named(name: String, view: View): LinearLayout = column().apply {
        if (name.isNotEmpty()) addView(label(name, 14f, muted).apply { setPadding(0, 0, 0, dp(4)) })
        addView(view, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
    }

    /** Puts [views] into [into] one below the other with room between them. */
    fun stack(into: LinearLayout, vararg views: View?) {
        for (v in views) if (v != null) into.addView(v, below(if (into.childCount == 0) 0 else 8))
    }

    fun below(gap: Int = 8): LinearLayout.LayoutParams =
        LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = dp(gap) }

    /** The rest of the width of a row. */
    fun wide(): LinearLayout.LayoutParams = LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f)

    /** A choice out of [opts], pairs of value and text. */
    fun choice(title: String, opts: List<Pair<String, String>>, value: String, done: (String) -> Unit): View {
        val v = row()
        v.minimumHeight = dp(46)
        v.setPadding(dp(12), dp(8), dp(12), dp(8))
        touch(v, box(bg, border))
        var now = value
        val shown = label("", 16f)
        fun show() {
            shown.text = opts.firstOrNull { it.first == now }?.second ?: title
        }
        show()
        v.addView(shown, wide())
        v.addView(icon("chevron-down", muted, 16))
        v.setOnClickListener {
            choose(title, opts, now) {
                now = it
                show()
                done(now)
            }
        }
        return v
    }

    /** Asks for one of [opts], pairs of value and text. */
    fun choose(title: String, opts: List<Pair<String, String>>, value: String, done: (String) -> Unit) =
        Chooser.show(context, this, title, opts.map { JSONObject().put("v", it.first).put("x", it.second) }, setOf(value), false) { got -> done(got.firstOrNull().orEmpty()) }

    fun column(pad: Int = 0): LinearLayout = LinearLayout(context).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(dp(pad), dp(pad), dp(pad), dp(pad))
        layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
    }

    fun row(): LinearLayout = LinearLayout(context).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
    }

    fun iconRes(icon: String): Int {
        if (icon.isEmpty()) return 0
        val plain = icon.lowercase().replace(Regex("[^a-z0-9]"), "_")
        for (name in listOf("shell_icon_fa_$plain", "shell_icon_$plain")) {
            val id = context.resources.getIdentifier(name, "drawable", context.packageName)
            if (id != 0) return id
        }
        Log.w("ShellLook", "no drawing for the icon '$icon'")
        return 0
    }

    fun icon(name: String, tint: Int, size: Int = 20): ImageView = ImageView(context).apply {
        val res = iconRes(name)
        if (res != 0) {
            setImageResource(res)
            setColorFilter(tint)
        }
        layoutParams = LinearLayout.LayoutParams(dp(size), dp(size))
    }

    /** One of a row of choices, filled when it is the one [on]. */
    fun pill(name: String, on: Boolean, edge: Boolean = true): TextView = label(name, 14f).apply {
        setPadding(dp(14), dp(8), dp(14), dp(8))
        gravity = Gravity.CENTER
        isFocusable = true
        mark(this, on, edge)
    }

    fun mark(pill: TextView, on: Boolean, edge: Boolean = true) {
        pill.isSelected = on
        pill.setTextColor(if (on) onPrimary else text)
        touch(pill, box(if (on) primary else Color.TRANSPARENT, if (on || !edge) 0 else border, if (edge) 20 else 8))
    }

    /** One row that scrolls sideways. */
    fun strip(views: List<View>): HorizontalScrollView = HorizontalScrollView(context).apply {
        isHorizontalScrollBarEnabled = false
        val row = LinearLayout(context)
        for (v in views) row.addView(v, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginEnd = dp(8) })
        addView(row)
        layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
        row.addOnLayoutChangeListener(object : View.OnLayoutChangeListener {
            override fun onLayoutChange(v: View, l: Int, t: Int, r: Int, b: Int, ol: Int, ot: Int, or: Int, ob: Int) {
                row.removeOnLayoutChangeListener(this)
                views.firstOrNull { it.isSelected }?.let { on -> post { scrollTo(on.left - (width - on.width) / 2, 0) } }
            }
        })
    }

    /** A button in the product's style. [tone] is "", "soft", "bad", "good" or "warn". Without a label it is only as large as its icon needs. */
    fun button(label: String, icon: String = "", tone: String = "", onClick: () -> Unit): LinearLayout {
        val bare = label.isEmpty()
        val fill = when (tone) {
            "" -> primary
            "soft" -> Color.TRANSPARENT
            else -> solid(tone)
        }
        val ink = if (tone == "soft") text else if (!bare) onPrimary else if (tone.isEmpty()) primary else this.tone(tone)
        return LinearLayout(context).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER
            minimumHeight = dp(if (bare) 36 else 44)
            minimumWidth = minimumHeight
            setPadding(dp(if (bare) 9 else 16), dp(if (bare) 9 else 8), dp(if (bare) 9 else 16), dp(if (bare) 9 else 8))
            touch(this, box(if (bare) Color.TRANSPARENT else fill, if (tone == "soft" && !bare) border else 0))
            if (icon.isNotEmpty()) addView(icon(icon, ink, if (bare) 18 else 20))
            if (label.isNotEmpty()) {
                addView(label(label, 15f, ink, true).apply { if (icon.isNotEmpty()) setPaddingRelative(dp(8), 0, 0, 0) })
            }
            isFocusable = true
            setOnClickListener { onClick() }
        }
    }

    private fun c(hex: String): Int = Color.parseColor(hex)

    companion object {
        private const val PREFS = "shell_look"
        private const val KEY = "dark"

        fun isDark(context: Context): Boolean {
            val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            if (prefs.contains(KEY)) return prefs.getBoolean(KEY, true)
            return context.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK != Configuration.UI_MODE_NIGHT_NO
        }

        fun setDark(context: Context, on: Boolean) {
            context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putBoolean(KEY, on).apply()
        }
    }
}
