package com.csuit.shell

import android.app.Application
import androidx.appcompat.app.AppCompatActivity
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.os.LocaleListCompat

object Shell {
    private var installed: ShellConfig? = null
    private lateinit var app: Application

    val config: ShellConfig
        get() = installed ?: error("Shell.install must be called from Application.onCreate")

    val application: Application
        get() = app

    fun install(application: Application, config: ShellConfig) {
        app = application
        installed = config
        FcmPush.init(application, config.fcm)
    }

    /** Makes the app's own texts follow the language of the account. */
    fun syncLocale(activity: AppCompatActivity, lang: String) {
        if (lang.isEmpty()) return
        val wanted = LocaleListCompat.forLanguageTags(lang)
        if (wanted.toLanguageTags() == AppCompatDelegate.getApplicationLocales().toLanguageTags()) return
        activity.window.decorView.post { AppCompatDelegate.setApplicationLocales(wanted) }
    }
}
