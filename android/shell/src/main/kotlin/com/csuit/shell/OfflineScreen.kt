package com.csuit.shell

import android.content.res.ColorStateList
import android.graphics.Color
import android.view.Gravity
import android.view.View
import android.widget.Button
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat

class OfflineScreen(activity: AppCompatActivity, onRetry: () -> Unit, onChange: () -> Unit) : FrameLayout(activity) {
    private val text = TextView(activity)

    init {
        setBackgroundColor(ContextCompat.getColor(activity, R.color.shell_background))
        visibility = View.GONE
        isClickable = true
        val density = activity.resources.displayMetrics.density
        val pad = (32 * density).toInt()
        val column = LinearLayout(activity)
        column.orientation = LinearLayout.VERTICAL
        column.gravity = Gravity.CENTER_HORIZONTAL
        column.setPadding(pad, pad, pad, pad)

        val title = TextView(activity)
        title.setText(R.string.shell_load_error_title)
        title.textSize = 20f
        title.setTextColor(ContextCompat.getColor(activity, R.color.shell_on_background))
        title.gravity = Gravity.CENTER
        column.addView(title, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))

        text.setText(R.string.shell_load_error_text)
        text.textSize = 15f
        text.setTextColor(Color.argb(190, 242, 243, 247))
        text.gravity = Gravity.CENTER
        val textParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
        textParams.topMargin = (12 * density).toInt()
        column.addView(text, textParams)

        val retry = Button(activity)
        retry.setText(R.string.shell_retry)
        retry.setTextColor(ContextCompat.getColor(activity, R.color.shell_on_accent))
        retry.backgroundTintList = ColorStateList.valueOf(ContextCompat.getColor(activity, R.color.shell_accent))
        retry.setOnClickListener { onRetry() }
        val retryParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT)
        retryParams.topMargin = (28 * density).toInt()
        column.addView(retry, retryParams)

        val change = Button(activity)
        change.setText(R.string.shell_change_instance)
        change.setTextColor(ContextCompat.getColor(activity, R.color.shell_on_background))
        change.backgroundTintList = ColorStateList.valueOf(ContextCompat.getColor(activity, R.color.shell_surface))
        change.setOnClickListener { onChange() }
        if (!Shell.config.chooses) change.visibility = View.GONE
        val changeParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT)
        changeParams.topMargin = (12 * density).toInt()
        column.addView(change, changeParams)

        addView(column, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.WRAP_CONTENT, Gravity.CENTER))
    }

    /** Covers the screen, and says [why] when it is not the connection. */
    fun showScreen(why: String = "") {
        text.text = why.ifEmpty { context.getString(R.string.shell_load_error_text) }
        visibility = View.VISIBLE
    }

    fun hideScreen() {
        visibility = View.GONE
    }

    fun showing(): Boolean = visibility == View.VISIBLE
}
