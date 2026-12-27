package com.csuit.shell

import android.app.DatePickerDialog
import android.app.TimePickerDialog
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import android.text.format.DateFormat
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

/** Lays its children out in lines, as many beside each other as fit. */
class FlowLayout(context: Context, private val gap: Int) : ViewGroup(context) {
    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        val room = if (MeasureSpec.getMode(widthSpec) == MeasureSpec.UNSPECIFIED) Int.MAX_VALUE else MeasureSpec.getSize(widthSpec) - paddingLeft - paddingRight
        var x = 0
        var y = 0
        var tall = 0
        var wide = 0
        for (i in 0 until childCount) {
            val c = getChildAt(i)
            if (c.visibility == GONE) continue
            c.measure(getChildMeasureSpec(MeasureSpec.makeMeasureSpec(room, if (room == Int.MAX_VALUE) MeasureSpec.UNSPECIFIED else MeasureSpec.AT_MOST), 0, c.layoutParams.width), getChildMeasureSpec(heightSpec, 0, c.layoutParams.height))
            if (x > 0 && x + c.measuredWidth > room) {
                x = 0
                y += tall + gap
                tall = 0
            }
            x += c.measuredWidth + gap
            wide = maxOf(wide, x - gap)
            tall = maxOf(tall, c.measuredHeight)
        }
        setMeasuredDimension(resolveSize(wide + paddingLeft + paddingRight, widthSpec), y + tall + paddingTop + paddingBottom)
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        val room = r - l - paddingLeft - paddingRight
        val rtl = layoutDirection == View.LAYOUT_DIRECTION_RTL
        var x = 0
        var y = paddingTop
        var tall = 0
        for (i in 0 until childCount) {
            val c = getChildAt(i)
            if (c.visibility == GONE) continue
            if (x > 0 && x + c.measuredWidth > room) {
                x = 0
                y += tall + gap
                tall = 0
            }
            val left = if (rtl) r - l - paddingRight - x - c.measuredWidth else paddingLeft + x
            c.layout(left, y, left + c.measuredWidth, y + c.measuredHeight)
            x += c.measuredWidth + gap
            tall = maxOf(tall, c.measuredHeight)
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
            val o = BitmapFactory.Options()
            o.inJustDecodeBounds = true
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
            var step = 1
            while (minOf(o.outWidth, o.outHeight) / (step * 2) >= size) step *= 2
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = step }).also {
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
