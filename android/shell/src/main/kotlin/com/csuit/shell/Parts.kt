package com.csuit.shell

import android.app.DatePickerDialog
import android.app.TimePickerDialog
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.net.Uri
import android.text.format.DateFormat
import android.text.style.ReplacementSpan
import android.util.Log
import android.util.LruCache
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.appcompat.app.AlertDialog
import androidx.core.widget.doAfterTextChanged
import java.text.SimpleDateFormat
import java.time.DateTimeException
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

/**
 * Lays its children out in lines, as many beside each other as fit. A child that
 * grows takes at least its [LP.basis] and shares what is left of its line.
 * [align] is "", "center", "end" or "between"; [low] sets the children on the
 * bottom of their line instead of its middle.
 */
class FlowLayout(context: Context, private val gap: Int, private val align: String = "", private val low: Boolean = false) : ViewGroup(context) {
    class LP(width: Int, height: Int, val basis: Int = 0) : LayoutParams(width, height)

    private class Row(val views: List<View>, val top: Int, val tall: Int, val wide: Int)

    private var rows = emptyList<Row>()

    override fun checkLayoutParams(p: LayoutParams?): Boolean = p is LP

    override fun generateDefaultLayoutParams(): LayoutParams = LP(LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT)

    override fun generateLayoutParams(p: LayoutParams): LayoutParams = LP(p.width, p.height)

    private fun basis(v: View): Int = (v.layoutParams as? LP)?.basis ?: 0

    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        val free = MeasureSpec.getMode(widthSpec) == MeasureSpec.UNSPECIFIED
        val room = if (free) Int.MAX_VALUE / 4 else maxOf(0, MeasureSpec.getSize(widthSpec) - paddingLeft - paddingRight)
        val any = MeasureSpec.makeMeasureSpec(if (free) 0 else room, if (free) MeasureSpec.UNSPECIFIED else MeasureSpec.AT_MOST)
        fun fit(v: View, spec: Int) = v.measure(spec, getChildMeasureSpec(heightSpec, 0, v.layoutParams.height))
        val made = mutableListOf<Row>()
        var line = mutableListOf<View>()
        var used = 0
        var y = 0
        fun end() {
            if (line.isEmpty()) return
            val growing = line.filter { basis(it) > 0 }
            val spare = if (free || growing.isEmpty()) 0 else maxOf(0, room - used) / growing.size
            for (v in growing) fit(v, MeasureSpec.makeMeasureSpec(minOf(basis(v), room) + spare, MeasureSpec.EXACTLY))
            val tall = line.maxOf { it.measuredHeight }
            made.add(Row(line, y, tall, line.sumOf { it.measuredWidth } + gap * (line.size - 1)))
            y += tall + gap
            line = mutableListOf()
            used = 0
        }
        for (i in 0 until childCount) {
            val v = getChildAt(i)
            if (v.visibility == GONE) continue
            val basis = basis(v)
            if (basis == 0) fit(v, getChildMeasureSpec(any, 0, v.layoutParams.width))
            val wide = if (basis > 0) minOf(basis, room) else v.measuredWidth
            if (line.isNotEmpty() && used + gap + wide > room) end()
            used += wide + if (line.isEmpty()) 0 else gap
            line.add(v)
        }
        end()
        rows = made
        val wide = made.maxOfOrNull { it.wide } ?: 0
        setMeasuredDimension(resolveSize(wide + paddingLeft + paddingRight, widthSpec), maxOf(0, y - gap) + paddingTop + paddingBottom)
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        val room = r - l - paddingLeft - paddingRight
        val rtl = layoutDirection == View.LAYOUT_DIRECTION_RTL
        for (row in rows) {
            val spare = maxOf(0, room - row.wide)
            var x = when (align) {
                "center" -> spare / 2
                "end" -> spare
                else -> 0
            }
            val more = if (align == "between" && row.views.size > 1) spare / (row.views.size - 1) else 0
            for (v in row.views) {
                val left = if (rtl) r - l - paddingRight - x - v.measuredWidth else paddingLeft + x
                val top = paddingTop + row.top + if (low) row.tall - v.measuredHeight else (row.tall - v.measuredHeight) / 2
                v.layout(left, top, left + v.measuredWidth, top + v.measuredHeight)
                x += v.measuredWidth + gap + more
            }
        }
    }
}

/** Writes times the way the phone does, in the business's zone when it has one. */
object When {
    fun show(context: Context, iso: String, form: String, zone: String): String? {
        val at = try {
            OffsetDateTime.parse(iso)
        } catch (e: DateTimeException) {
            Log.w("ShellTime", "not a time: $iso")
            return null
        }
        val place = try {
            if (zone.isEmpty()) ZoneId.systemDefault() else ZoneId.of(zone)
        } catch (e: DateTimeException) {
            Log.w("ShellTime", "not a zone: $zone")
            ZoneId.systemDefault()
        }
        val t = at.atZoneSameInstant(place)
        val lang = context.resources.configuration.locales[0]
        return when (form) {
            "date" -> t.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(lang))
            "time" -> t.format(DateTimeFormatter.ofPattern(clock(context, lang), lang))
            else -> t.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(lang)) + " " + t.format(DateTimeFormatter.ofPattern(clock(context, lang), lang))
        }
    }

    fun clock(context: Context, lang: Locale): String = DateFormat.getBestDateTimePattern(lang, if (DateFormat.is24HourFormat(context)) "Hm" else "hma")
}

/** Dates, times, months and colours, chosen in the phone's own dialogs. Values are what an HTML field sends. */
object Pick {
    fun show(context: Context, kind: String, value: String): String {
        if (value.isEmpty()) return ""
        val lang = context.resources.configuration.locales[0]
        return try {
            when (kind) {
                "date" -> LocalDate.parse(value).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(lang))
                "time" -> LocalTime.parse(value).format(DateTimeFormatter.ofPattern(When.clock(context, lang), lang))
                "datetime-local" -> LocalDateTime.parse(value).let { it.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(lang)) + " " + it.format(DateTimeFormatter.ofPattern(When.clock(context, lang), lang)) }
                "month" -> SimpleDateFormat(DateFormat.getBestDateTimePattern(lang, "MMMMy"), lang).format(SimpleDateFormat("yyyy-MM", Locale.ROOT).parse(value)!!)
                else -> value
            }
        } catch (e: DateTimeException) {
            value
        } catch (e: java.text.ParseException) {
            value
        }
    }

    fun color(value: String): Int? = try {
        if (value.isEmpty()) null else Color.parseColor(if (value.startsWith("#")) value else "#$value")
    } catch (e: IllegalArgumentException) {
        null
    }

    fun ask(context: Context, kind: String, value: String, clearable: Boolean, done: (String) -> Unit) {
        when (kind) {
            "time" -> time(context, value, clearable, done)
            "color" -> colour(context, value, done)
            "datetime-local" -> date(context, value.substringBefore('T'), clearable) { d ->
                if (d.isEmpty()) done("") else time(context, value.substringAfter('T', ""), false) { t -> done("${d}T$t") }
            }
            "month" -> date(context, if (value.isEmpty()) "" else "$value-01", clearable) { done(it.take(7)) }
            else -> date(context, value, clearable, done)
        }
    }

    private fun date(context: Context, value: String, clearable: Boolean, done: (String) -> Unit) {
        val at = try {
            LocalDate.parse(value)
        } catch (e: DateTimeException) {
            LocalDate.now()
        }
        val d = DatePickerDialog(context, { _, y, m, day -> done("%04d-%02d-%02d".format(Locale.ROOT, y, m + 1, day)) }, at.year, at.monthValue - 1, at.dayOfMonth)
        if (clearable && value.isNotEmpty()) d.setButton(DatePickerDialog.BUTTON_NEUTRAL, context.getString(R.string.shell_clear)) { _, _ -> done("") }
        d.show()
    }

    private fun time(context: Context, value: String, clearable: Boolean, done: (String) -> Unit) {
        val at = try {
            LocalTime.parse(value)
        } catch (e: DateTimeException) {
            LocalTime.now().withMinute(0)
        }
        val d = TimePickerDialog(context, { _, h, m -> done("%02d:%02d".format(Locale.ROOT, h, m)) }, at.hour, at.minute, DateFormat.is24HourFormat(context))
        if (clearable && value.isNotEmpty()) d.setButton(TimePickerDialog.BUTTON_NEUTRAL, context.getString(R.string.shell_clear)) { _, _ -> done("") }
        d.show()
    }

    private val SWATCHES = listOf("#8e44ad", "#2980b9", "#16a085", "#27ae60", "#f39c12", "#d35400", "#c0392b", "#e84393", "#2c3e50", "#7f8c8d", "#000000", "#ffffff")

    private fun colour(context: Context, value: String, done: (String) -> Unit) {
        val look = Look(context)
        val col = look.column(16)
        val hex = EditText(context)
        hex.setText(value)
        val flow = FlowLayout(context, look.dp(10))
        for (s in SWATCHES) {
            flow.addView(View(context).apply {
                background = look.box(Color.parseColor(s), look.border, 22)
                contentDescription = s
                setOnClickListener { hex.setText(s) }
            }, ViewGroup.LayoutParams(look.dp(44), look.dp(44)))
        }
        col.addView(flow)
        col.addView(hex)
        AlertDialog.Builder(context).setView(col)
            .setPositiveButton(android.R.string.ok) { _, _ ->
                val v = hex.text.toString().trim()
                if (color(v) != null) done(if (v.startsWith("#")) v else "#$v") else android.widget.Toast.makeText(context, R.string.shell_field_invalid, android.widget.Toast.LENGTH_SHORT).show()
            }
            .setNegativeButton(R.string.shell_cancel, null).show()
    }
}

/** A list to choose from, with a search field once it is long. */
object Chooser {
    fun show(context: Context, look: Look, title: String, opts: List<JSONObject>, on: Set<String>, multi: Boolean, done: (List<String>) -> Unit) {
        val marked = opts.map { it.optString("v") }.filter { it in on }.toMutableList()
        val col = look.column(12)
        val list = look.column()
        val scroll = ScrollView(context).apply { addView(list) }
        val b = AlertDialog.Builder(context)
        if (title.isNotEmpty()) b.setTitle(title)
        if (multi) b.setPositiveButton(android.R.string.ok) { _, _ -> done(marked.toList()) }
        b.setNegativeButton(R.string.shell_cancel, null)
        val dialog = b.setView(col).create()
        fun fill(q: String) {
            list.removeAllViews()
            var group = ""
            for (o in opts.filter { q.isEmpty() || it.optString("x").contains(q, true) || it.optString("h").contains(q, true) }.take(300)) {
                val g = o.optString("g")
                if (g != group && g.isNotEmpty()) list.addView(look.label(g, 13f, look.muted, true).apply { setPadding(look.dp(8), look.dp(12), 0, look.dp(4)) })
                group = g
                val v = o.optString("v")
                val row = look.row()
                row.minimumHeight = look.dp(48)
                row.setPadding(look.dp(8), look.dp(6), look.dp(8), look.dp(6))
                val words = look.column()
                words.addView(look.label(o.optString("x").ifEmpty { "–" }, 16f))
                if (o.optString("h").isNotEmpty()) words.addView(look.label(o.optString("h"), 13f, look.muted))
                row.addView(words, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                val mark = look.icon("check", look.primary)
                mark.visibility = if (v in marked) View.VISIBLE else View.INVISIBLE
                row.addView(mark)
                row.setOnClickListener {
                    if (!multi) {
                        dialog.dismiss()
                        done(listOf(v))
                    } else {
                        if (!marked.remove(v)) marked.add(v)
                        mark.visibility = if (v in marked) View.VISIBLE else View.INVISIBLE
                    }
                }
                list.addView(row)
            }
            if (list.childCount == 0) list.addView(look.label(context.getString(R.string.shell_empty), 15f, look.muted))
        }
        if (opts.size > 12) {
            val find = EditText(context)
            find.hint = context.getString(R.string.shell_search)
            find.setSingleLine()
            find.doAfterTextChanged { fill(it.toString().trim()) }
            col.addView(find)
        }
        col.addView(scroll, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        fill("")
        dialog.show()
    }
}

/** Loads the pictures of pages, once each. */
class Images(private val client: PageClient, private val scope: CoroutineScope) {
    private val cache = object : LruCache<String, Bitmap>(16 * 1024 * 1024) {
        override fun sizeOf(key: String, value: Bitmap): Int = value.byteCount
    }

    fun into(view: ImageView, src: String, size: Int) {
        if (src.isEmpty()) return
        val key = "$size:$src"
        view.tag = key
        cache.get(key)?.let {
            view.setImageBitmap(it)
            return
        }
        scope.launch {
            val got = try {
                load(src, size)
            } catch (e: ApiUnreachable) {
                null
            } catch (e: IllegalArgumentException) {
                Log.w("ShellImages", "not an address of a picture")
                null
            }
            if (got == null) {
                if (view.tag == key) view.visibility = View.GONE
                return@launch
            }
            cache.put(key, got)
            if (view.tag == key) view.setImageBitmap(got)
        }
    }

    /** Shows a picture picked on the phone, before it is sent. */
    fun chosen(view: ImageView, uri: Uri, size: Int) {
        view.tag = null
        scope.launch {
            val got = withContext(Dispatchers.IO) {
                try {
                    view.context.contentResolver.openInputStream(uri)?.use { read(it.readBytes(), size) }
                } catch (e: java.io.IOException) {
                    Log.w("ShellImages", "the chosen picture could not be read", e)
                    null
                } catch (e: SecurityException) {
                    Log.w("ShellImages", "the chosen picture may not be read", e)
                    null
                }
            }
            view.visibility = if (got == null) View.GONE else View.VISIBLE
            if (got != null) view.setImageBitmap(got)
        }
    }

    private fun read(bytes: ByteArray, size: Int): Bitmap? {
        val o = BitmapFactory.Options()
        o.inJustDecodeBounds = true
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
        var step = 1
        while (minOf(o.outWidth, o.outHeight) / (step * 2) >= size) step *= 2
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = step })
    }

    private suspend fun load(src: String, size: Int): Bitmap? {
        val bytes = if (src.startsWith("data:")) {
            android.util.Base64.decode(src.substringAfter(','), android.util.Base64.DEFAULT)
        } else {
            val r = client.file(src)
            if (!r.ok) {
                Log.w("ShellImages", "picture ${src.substringBefore('?')} status=${r.status}")
                return null
            }
            r.body
        }
        return withContext(Dispatchers.Default) {
            read(bytes, size).also {
                if (it == null) Log.w("ShellImages", "picture ${src.take(80)} has a format the phone cannot draw")
            }
        }
    }
}

/** Amounts in cents, written as the page's language writes them. */
object Money {
    /** Cents out of an amount as people type it; the last comma or dot starts the decimals. */
    fun cents(s: String): Long {
        val t = s.filter { it.isDigit() || it == '.' || it == ',' }
        val at = t.indexOfLast { it == '.' || it == ',' }
        val plain = if (at < 0) t else t.take(at).filter { it.isDigit() } + "." + t.drop(at + 1)
        return Math.round((plain.toDoubleOrNull() ?: 0.0) * 100)
    }

    /** An amount as the server's money fields read it. */
    fun typed(cents: Long): String = "%d,%02d".format(Locale.ROOT, cents / 100, cents % 100)

    fun show(cents: Long, currency: String, lang: String): String {
        val at = if (lang.isEmpty()) Locale.getDefault() else Locale.forLanguageTag(lang)
        val f = java.text.NumberFormat.getCurrencyInstance(at)
        try {
            f.currency = java.util.Currency.getInstance(currency.ifEmpty { "USD" })
        } catch (e: IllegalArgumentException) {
            android.util.Log.w("ShellMoney", "the currency '$currency' is not known", e)
            return "%.2f %s".format(at, cents / 100.0, currency)
        }
        f.minimumFractionDigits = 2
        f.maximumFractionDigits = 2
        return f.format(cents / 100.0)
    }
}

/** Views of one width in as many columns as fit, each at least [least] wide. */
class GridLayout(context: Context, private val gap: Int, private val least: Int) : ViewGroup(context) {
    private var cols = 1

    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        val free = MeasureSpec.getSize(widthSpec)
        for (i in 0 until childCount) getChildAt(i).measure(MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED), MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
        val need = maxOf(least, (0 until childCount).maxOfOrNull { getChildAt(it).measuredWidth } ?: 0)
        cols = ((free + gap) / (need + gap)).coerceIn(1, maxOf(1, childCount))
        val wide = maxOf(0, (free - gap * (cols - 1)) / cols)
        for (i in 0 until childCount) getChildAt(i).measure(MeasureSpec.makeMeasureSpec(wide, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
        val rows = (childCount + cols - 1) / cols
        setMeasuredDimension(free, rows * tall() + maxOf(0, rows - 1) * gap)
    }

    private fun tall(): Int = (0 until childCount).maxOfOrNull { getChildAt(it).measuredHeight } ?: 0

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        val tall = tall()
        for (i in 0 until childCount) {
            val v = getChildAt(i)
            val at = (i % cols) * (v.measuredWidth + gap)
            val left = if (layoutDirection == LAYOUT_DIRECTION_RTL) width - at - v.measuredWidth else at
            val top = i / cols * (tall + gap)
            v.layout(left, top, left + v.measuredWidth, top + tall)
        }
    }
}

/** A text in a filled pill. */
class BadgeSpan(private val fill: Int, private val ink: Int, private val side: Int, private val rise: Int) : ReplacementSpan() {
    private fun dress(paint: Paint) {
        paint.textSize *= 0.88f
        paint.isFakeBoldText = true
    }

    override fun getSize(paint: Paint, text: CharSequence, start: Int, end: Int, fm: Paint.FontMetricsInt?): Int {
        if (fm != null) {
            paint.getFontMetricsInt(fm)
            fm.ascent -= rise
            fm.top = minOf(fm.top, fm.ascent)
            fm.descent += rise
            fm.bottom = maxOf(fm.bottom, fm.descent)
        }
        val own = Paint(paint).also { dress(it) }
        return (own.measureText(text, start, end) + side * 2).toInt()
    }

    override fun draw(canvas: Canvas, text: CharSequence, start: Int, end: Int, x: Float, top: Int, y: Int, bottom: Int, paint: Paint) {
        val own = Paint(paint).also { dress(it) }
        own.isUnderlineText = false
        val wide = own.measureText(text, start, end) + side * 2
        val m = own.fontMetrics
        own.color = fill
        val up = y + m.ascent - rise
        val down = y + m.descent + rise
        canvas.drawRoundRect(x, up, x + wide, down, (down - up) / 2, (down - up) / 2, own)
        own.color = ink
        canvas.drawText(text, start, end, x + side, y.toFloat(), own)
    }
}
