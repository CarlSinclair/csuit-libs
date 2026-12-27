package com.csuit.shell

import android.view.View
import org.json.JSONObject

data class FcmConfig(
    val applicationId: String,
    val apiKey: String,
    val projectId: String,
    val senderId: String,
)

data class ShellConfig(
    val appName: String,
    val hostPrefix: String,
    val hostSuffix: String,
    val pushChannelName: String,
    val bottomNavPaths: List<String> = emptyList(),
    val mediaScrobble: Boolean = false,
    val scrobbleServices: Map<String, String> = ScrobbleServices.DEFAULT,
    val fcm: FcmConfig? = null,
    val fullDomain: Boolean = false,
    /** The one server of a product that has no addresses to choose from. */
    val fixedHost: String = "",
    /** Hosts whose links the app opens itself, beside its own. The manifest names them too. */
    val linkHosts: List<String> = emptyList(),
    /** Screens the app draws itself, by the name the server gives in a page. */
    val pages: Map<String, (PageHost, JSONObject) -> NativePage> = emptyMap(),
    /** Page parts only this product has, by their type. */
    val nodes: Map<String, (Surface.PartScope, JSONObject) -> View> = emptyMap(),
    /** What the product's own buttons do, by the name the server gives. */
    val natives: Map<String, (PageHost, Map<String, String>) -> Unit> = emptyMap(),
    /** Runs after every page of someone signed in. */
    val onSignedIn: (PageHost) -> Unit = {},
    /** More rows for the settings of the app. */
    val appSettings: ((PageHost, Look) -> View)? = null,
) {
    init {
        require(hostPrefix == "https://") { "hostPrefix must be https://" }
        require(fixedHost.isEmpty() || hostSuffix.isEmpty() && !fullDomain) { "a fixedHost leaves no address to choose" }
        require(if (fullDomain || fixedHost.isNotEmpty()) hostSuffix.isEmpty() else hostSuffix.startsWith(".") && hostSuffix.length > 1) { "hostSuffix must start with a dot, or be empty when fullDomain or fixedHost is set" }
        require((hostSuffix + fixedHost).none { it == '/' || it == ':' || it == '@' || it == '?' || it == '#' || it.isWhitespace() }) { "hostSuffix and fixedHost must be bare domains" }
    }

    fun baseUrl(subdomain: String): String = hostPrefix + host(subdomain)

    fun host(subdomain: String): String = fixedHost.ifEmpty { subdomain + hostSuffix }

    /** Whether the person chooses which server the app talks to. */
    val chooses: Boolean get() = fixedHost.isEmpty()
}

object ScrobbleServices {
    val DEFAULT: Map<String, String> = mapOf(
        "com.netflix.mediaclient" to "Netflix",
        "com.amazon.avod.thirdpartyclient" to "Prime Video",
        "com.disney.disneyplus" to "Disney+",
        "com.wbd.stream" to "Max",
        "com.hulu.plus" to "Hulu",
        "com.apple.atve.androidtv.appletv" to "Apple TV",
        "com.crunchyroll.crunchyroid" to "Crunchyroll",
        "com.plexapp.android" to "Plex",
        "org.jellyfin.mobile" to "Jellyfin",
        "com.google.android.youtube" to "YouTube",
    )
}
