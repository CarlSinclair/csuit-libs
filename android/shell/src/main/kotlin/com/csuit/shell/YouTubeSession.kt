package com.csuit.shell

import android.content.Context
import android.net.Uri
import android.webkit.WebView
import org.json.JSONArray

object YouTubeSession : WebAccount("youtube") {
    override val home = "https://www.youtube.com/"
    override val history = "https://www.youtube.com/feed/history"
    override val signInUrl = "https://accounts.google.com/ServiceLogin?service=youtube&continue=https%3A%2F%2Fwww.youtube.com%2Fsignin%3Faction_handle_signin%3Dtrue%26next%3D%252F"

    private val extract = """
(function(){
var out=[];
var seen={};
function add(id){
if(typeof id==="string"&&/^[A-Za-z0-9_-]{11}${'$'}/.test(id)&&!seen[id]){seen[id]=1;out.push(id)}
}
function walk(o,depth){
if(!o||typeof o!=="object"||depth>40)return;
if(Array.isArray(o)){for(var i=0;i<o.length;i++)walk(o[i],depth+1);return}
if(o.videoRenderer&&o.videoRenderer.videoId)add(o.videoRenderer.videoId);
var l=o.lockupViewModel;
if(l&&l.contentType==="LOCKUP_CONTENT_TYPE_VIDEO"&&l.contentId)add(l.contentId);
for(var k in o)walk(o[k],depth+1)
}
walk(window.ytInitialData,0);
return JSON.stringify(out)
})()
""".trimIndent()

    private fun signedIn(): Boolean = cookies().contains("SAPISID=")

    override fun owns(host: String) = host.endsWith("youtube.com")

    override fun connected(context: Context): Boolean = super.connected(context) && signedIn()

    override suspend fun arrived(view: WebView): Boolean = owns(Uri.parse(view.url ?: "").host.orEmpty()) && signedIn()

    /** The videos watched since the last ones marked as sent. */
    suspend fun fresh(context: Context): List<String> {
        if (!connected(context)) throw PhoneException("not_signed_in")
        val already = sent(context).toSet()
        val ids = onHistory(context) { view -> JSONArray(view.value(extract) as? String ?: throw PhoneException("extract_failed")) }
        return List(ids.length()) { ids.getString(it) }.filter { it !in already }.take(200)
    }
}
