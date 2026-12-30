package com.csuit.shell

import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.util.Log
import android.os.Bundle
import android.text.InputFilter
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.widget.Button
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.launch

class InstanceActivity : AppCompatActivity() {
    private lateinit var input: EditText
    private lateinit var error: TextView
    private lateinit var button: Button

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        WindowCompat.setDecorFitsSystemWindows(window, false)
        val config = Shell.config
        val density = resources.displayMetrics.density
        fun dp(v: Int) = (v * density).toInt()
        val text = ContextCompat.getColor(this, R.color.shell_on_background)
        val accent = ContextCompat.getColor(this, R.color.shell_accent)
        val background = ContextCompat.getColor(this, R.color.shell_background)

        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(dp(28), dp(28), dp(28), dp(28))
            setBackgroundColor(background)
        }
        ViewCompat.setOnApplyWindowInsetsListener(root) { v, insets ->
            val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout() or WindowInsetsCompat.Type.ime())
            v.setPadding(dp(28) + bars.left, dp(28) + bars.top, dp(28) + bars.right, dp(28) + bars.bottom)
            WindowInsetsCompat.CONSUMED
        }

        val logo = ImageView(this).apply {
            try {
                setImageDrawable(packageManager.getApplicationIcon(packageName))
            } catch (e: Exception) {
                Log.w("Shell", "app icon unavailable for the address screen", e)
            }
            layoutParams = LinearLayout.LayoutParams(dp(96), dp(96)).apply { bottomMargin = dp(16) }
        }
        val name = TextView(this).apply {
            this.text = config.appName
            textSize = 28f
            gravity = Gravity.CENTER
            typeface = Typeface.DEFAULT_BOLD
            setTextColor(text)
        }
        val prompt = TextView(this).apply {
            setText(R.string.shell_instance_title)
            textSize = 16f
            gravity = Gravity.CENTER
            setTextColor(withAlpha(text, 170))
            setPadding(0, dp(8), 0, dp(24))
        }

        input = EditText(this).apply {
            setHint(if (config.fullDomain) R.string.shell_instance_host else R.string.shell_instance_hint)
            setTextColor(text)
            setHintTextColor(withAlpha(text, 110))
            this.background = null
            textSize = 17f
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            imeOptions = EditorInfo.IME_ACTION_DONE
            isSingleLine = true
            filters = arrayOf(InputFilter.LengthFilter(if (config.fullDomain) 253 else 63))
            layoutParams = LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f)
            setOnEditorActionListener { _, actionId, _ ->
                if (actionId == EditorInfo.IME_ACTION_DONE) {
                    submit()
                    true
                } else {
                    false
                }
            }
        }
        val suffix = TextView(this).apply {
            this.text = config.hostSuffix
            textSize = 17f
            setTextColor(withAlpha(text, 170))
        }
        val field = GradientDrawable().apply {
            cornerRadius = dp(14).toFloat()
            setColor(withAlpha(text, 24))
            setStroke(dp(1), withAlpha(text, 60))
        }
        val row = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(16), dp(6), dp(16), dp(6))
            this.background = field
            addView(input)
            if (!config.fullDomain) addView(suffix)
        }

        error = TextView(this).apply {
            setTextColor(ContextCompat.getColor(this@InstanceActivity, R.color.shell_error))
            setPadding(dp(4), dp(8), dp(4), 0)
            visibility = View.GONE
        }

        val buttonBg = GradientDrawable().apply {
            cornerRadius = dp(14).toFloat()
            setColor(accent)
        }
        button = Button(this).apply {
            setText(R.string.shell_instance_continue)
            setTextColor(ContextCompat.getColor(this@InstanceActivity, R.color.shell_on_accent))
            this.background = buttonBg
            isAllCaps = false
            textSize = 16f
            setOnClickListener { submit() }
            layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(52)).apply { topMargin = dp(20) }
        }

        root.addView(logo)
        root.addView(name)
        root.addView(prompt)
        root.addView(row, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        root.addView(error, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        root.addView(button)
        setContentView(root)
    }

    private fun withAlpha(c: Int, a: Int): Int = Color.argb(a, Color.red(c), Color.green(c), Color.blue(c))

    private fun submit() {
        if (!button.isEnabled) return
        val config = Shell.config
        val clean = Subdomain.sanitize(input.text.toString())
        if (clean == null) {
            fail(if (config.fullDomain) getString(R.string.shell_instance_host_invalid, getString(R.string.shell_instance_host)) else getString(R.string.shell_instance_invalid))
            return
        }
        error.visibility = View.GONE
        button.isEnabled = false
        lifecycleScope.launch {
            val found = try {
                PageClient(this@InstanceActivity, config.baseUrl(clean)).page("/")
            } catch (e: ApiUnreachable) {
                Log.w("Shell", "the address did not answer", e)
                null
            }
            button.isEnabled = true
            when {
                found == null || found.status in 500..599 -> fail(getString(R.string.shell_load_error_text))
                !found.isPage -> {
                    Log.w("Shell", "the address is not one of a server, status=${found.status} type=${found.type}")
                    fail(getString(R.string.shell_instance_none, config.appName))
                }
                else -> {
                    InstanceStore(this@InstanceActivity).save(clean)
                    startActivity(Intent(this@InstanceActivity, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP))
                    finish()
                }
            }
        }
    }

    private fun fail(text: String) {
        error.text = text
        error.visibility = View.VISIBLE
    }
}
