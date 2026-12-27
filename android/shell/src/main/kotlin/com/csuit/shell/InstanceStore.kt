package com.csuit.shell

import android.content.Context
import java.util.Locale

object Subdomain {
    private val pattern = Regex("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")
    private val domainPattern = Regex("^(?=.{1,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z]{2,63}$")

    fun sanitize(raw: String): String? {
        var value = raw.trim().lowercase(Locale.ROOT)
        if (Shell.config.fullDomain) {
            value = value.removePrefix("https://").removePrefix("http://").substringBefore("/").substringBefore("?").substringBefore("#").trimEnd('.')
            return if (domainPattern.matches(value)) value else null
        }
        return if (pattern.matches(value)) value else null
    }
}

class InstanceStore(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences("shell_instance", Context.MODE_PRIVATE)

    fun subdomain(): String? = if (!Shell.config.chooses) Shell.config.fixedHost else prefs.getString("subdomain", null)?.let { Subdomain.sanitize(it) }

    fun save(subdomain: String) {
        prefs.edit().putString("subdomain", subdomain).apply()
    }

    fun clear() {
        prefs.edit().remove("subdomain").apply()
    }
}
