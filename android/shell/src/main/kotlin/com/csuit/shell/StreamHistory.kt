package com.csuit.shell

import android.content.Context
import android.net.Uri
import android.util.Log
import android.webkit.WebView
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

/** One finished episode of a streaming service's own watch history. */
class SeenEpisode(val id: String, val show: String, val season: Int, val episode: Int, val at: Long)

/**
 * A streaming service whose site shows what was watched. Its history covers every device
 * the profile is used on, not just this phone. None of them has a public API: these are the
 * requests their own sites make, so a change there ends in "extract_failed".
 */
abstract class StreamHistory(key: String, val service: String) : WebAccount(key) {
    /** Returns {signed: true} for a signed-in page and is used by [arrived]. */
    protected abstract val signed: String

    /**
     * Returns {items: [{id, show, season, episode, at}], skip: [id], known, next}. `seen` holds
     * the ids known already, and `cursor` the page to read, "" for the latest. `known` says the
     * page has one of `seen`, and `next` is the cursor of the page after it, "" at the end.
     */
    protected abstract val read: String

    // The mobile sites push their apps, the desktop ones show the history.
    override fun userAgent(default: String): String =
        super.userAgent(default).replace(Regex("\\(Linux; Android[^)]*\\)"), "(X11; Linux x86_64)").replace(" Mobile ", " ")

    override suspend fun arrived(view: WebView): Boolean {
        if (!owns(Uri.parse(view.url ?: "").host.orEmpty())) return false
        return withTimeoutOrNull(10_000) { view.answer(signed).optBoolean("signed") } == true
    }

    /**
     * Gives [take] the episodes finished since the last ones marked as sent, a page of the
     * history at a time and newest first. The first time that is the latest page only: the
     * ones before it are for [older].
     */
    suspend fun fresh(context: Context, take: suspend (List<SeenEpisode>) -> Unit) = visit(context) { view ->
        val first = !prefs(context).contains(OLDER)
        var cursor = ""
        var read = 0
        do {
            val page = page(context, view, cursor)
            take(page.items)
            markSent(context, (page.skip + page.items.map { it.id }).asReversed())
            if (first) reached(context, page.next)
            cursor = if (first || page.known || page.next == cursor || ++read == MOST_PAGES) "" else page.next
        } while (cursor.isNotEmpty())
    }

    override fun signOut(context: Context) {
        super.signOut(context)
        // Whoever signs in next may be someone else.
        prefs(context).edit().remove(OLDER).remove("sent").apply()
    }

    /** Whether there are pages of the history that were never read. */
    fun hasOlder(context: Context): Boolean = prefs(context).getString(OLDER, "").orEmpty().isNotEmpty()

    /** Goes through the pages [fresh] left, to the start of the history. It goes on where it was stopped. */
    suspend fun older(context: Context, take: suspend (List<SeenEpisode>) -> Unit) = visit(context) { view ->
        var cursor = prefs(context).getString(OLDER, "").orEmpty()
        while (cursor.isNotEmpty()) {
            val page = try {
                page(context, view, cursor)
            } catch (e: PhoneException) {
                // A mark the service no longer takes is no way on: the next time starts from the top.
                if (e.code == "extract_failed") prefs(context).edit().remove(OLDER).apply()
                throw e
            }
            take(page.items)
            cursor = if (page.next == cursor) "" else page.next
            reached(context, cursor)
        }
    }

    private fun reached(context: Context, cursor: String) = prefs(context).edit().putString(OLDER, cursor).apply()

    private suspend fun visit(context: Context, use: suspend (WebView) -> Unit) {
        if (!connected(context)) throw PhoneException("not_signed_in")
        onHistory(context, ALL_MS, use)
    }

    private class Page(val items: List<SeenEpisode>, val skip: List<String>, val known: Boolean, val next: String)

    private suspend fun page(context: Context, view: WebView, cursor: String): Page {
        val seen = JSONArray(sent(context))
        val a = withTimeoutOrNull(WAIT_MS) { view.answer("var cursor=${JSONObject.quote(cursor)},seen=new Set($seen);$read") } ?: throw PhoneException("timeout")
        val error = a.optString("error")
        if (error.isNotEmpty()) {
            Log.e("Shell", "the $service history could not be read: $error")
            throw PhoneException(if (error == "not_signed_in") error else "extract_failed")
        }
        val skip = a.optJSONArray("skip") ?: JSONArray()
        val items = try {
            a.optJSONArray("items").objects().map { e: JSONObject ->
                SeenEpisode(e.getString("id"), e.getString("show"), e.getInt("season"), e.getInt("episode"), e.getLong("at"))
            }
        } catch (e: JSONException) {
            Log.e("Shell", "the $service history has an episode without its numbers", e)
            throw PhoneException("extract_failed")
        }
        return Page(items, List(skip.length()) { skip.getString(it) }, a.optBoolean("known"), a.optString("next"))
    }

    private companion object {
        const val OLDER = "older"
        // A history without one known entry must not be read whole every time.
        const val MOST_PAGES = 20
        const val ALL_MS = 60 * 60 * 1000L
    }
}

object NetflixHistory : StreamHistory("netflix", "Netflix") {
    override val home = "https://www.netflix.com/"
    override val history = "https://www.netflix.com/settings/viewed/"

    // Through the start page, where the person picks the profile.
    override val signInUrl = "https://www.netflix.com/login?nextpage=https%3A%2F%2Fwww.netflix.com%2Fbrowse"

    override fun owns(host: String) = host.endsWith("netflix.com")

    private const val PERSON = """
var info=null;
try{info=window.netflix.reactContext.models.userInfo.data}catch(e){}
"""
    override val signed = """$PERSON
if(/\/(login|signup|profilesgate)/i.test(location.pathname))return {signed:false};
if(document.querySelector(".list-profiles,.profile-gate-label,[data-uia='profile-choices-page']"))return {signed:false};
return {signed:!!(info&&info.name)};
"""
    override val read = """$PERSON
if(!info||!info.name)return {error:"not_signed_in"};
var at=Number(cursor||0);
var path=encodeURIComponent('["aui","viewingActivity",'+at+',50]');
var r=await fetch("/api/aui/pathEvaluator/web/%5E2.0.0?method=call&callPath="+path+"&falcor_server=0.1.0",{
method:"POST",credentials:"include",
headers:{"Content-Type":"application/x-www-form-urlencoded","x-netflix.request.routing":'{"path":"/nq/aui/endpoint/%5E1.0.0-web/pathEvaluator","control_tag":"auinqweb"}'},
body:"param="+encodeURIComponent(JSON.stringify({guid:info.userGuid}))});
if(!r.ok)return {error:"history answered "+r.status};
var list=(await r.json()).jsonGraph.aui.viewingActivity.value.viewedItems||[];
var items=[],skip=[],shows=window.__shellShows=window.__shellShows||{},asked=0,failed=0,known=false;
function done(offset,length){return typeof offset==="number"&&typeof length==="number"&&length>0?offset/length>=0.8:null}
for(var it of list){
var id=it.movieID+":"+it.date;
if(seen.has(id)){known=true;continue}
if(!it.series){skip.push(id);continue}
if(!(it.series in shows)){
asked++;
shows[it.series]=null;
try{
var m=await fetch("/nq/website/memberapi/release/metadata?languages=en-US&movieid="+it.series,{credentials:"include"});
if(m.ok)shows[it.series]=(await m.json()).video||null
}catch(e){}
if(!shows[it.series])failed++
}
var v=shows[it.series];
if(!v||!v.seasons)continue;
for(var s of v.seasons){
var ep=s.episodes.find(function(x){return x.id===it.movieID});
if(!ep)continue;
var full=done(ep.bookmark&&ep.bookmark.offset,ep.runtime);
if(full===null)full=done(it.bookmark,it.duration);
if(full)items.push({id:id,show:v.title||it.seriesTitle,season:s.seq,episode:ep.seq,at:it.date});
break
}
}
if(failed&&failed===asked)return {error:"no show details for "+failed+" shows"};
return {items:items,skip:skip,known:known,next:list.length?String(at+1):""};
"""
}

object PrimeVideoHistory : StreamHistory("primevideo", "Prime Video") {
    override val home = "https://www.primevideo.com/"
    override val history = "https://www.primevideo.com/settings/watch-history"
    override val signInUrl = "https://www.primevideo.com/auth-redirect?signin=1&returnUrl=%2Fsettings%2Fwatch-history"

    override fun owns(host: String) = host.endsWith("primevideo.com")

    private const val PAGE = """
var region=(location.pathname.match(/\/region\/([a-z]+)/)||[])[1];
async function config(){
var c=await fetch("https://atv-ps.primevideo.com/cdp/usage/GetAppStartupConfig?deviceID=&deviceTypeID=AOAGZA014O5RE&firmware=1&gascEnabled=false&version=1",{credentials:"include"});
if(!c.ok)throw new Error("config answered "+c.status);
return (await c.json()).customerConfig.homeRegion.toLowerCase()
}
if(!region)region=await config();
var api="/region/"+region+"/api/";
async function ask(url){
var r=await fetch(url,{credentials:"include",headers:{"x-requested-with":"XMLHttpRequest"}});
if(r.status===401||r.status===403)throw new Error("not_signed_in");
if(!r.ok)throw new Error(url.split("?")[0]+" answered "+r.status);
try{return await r.json()}catch(e){throw new Error("not_signed_in")}
}
var page=await ask(api+"getWatchHistorySettingsPage?widgetArgs="+encodeURIComponent(JSON.stringify(mark?{nextToken:mark}:{})));
"""
    override val signed = """
if(/\/(ap|auth-redirect)(\/|$)/.test(location.pathname))return {signed:false};
var mark="";
$PAGE
return {signed:Array.isArray(page.widgets)};
"""
    override val read = """var mark=cursor;
$PAGE
var widget=(page.widgets||[]).find(function(w){return w.widgetType==="watch-history"});
if(!widget)return {error:"no watch history on the page"};
var next=widget.content.content.nextToken||"",known=false;
var days=widget.content.content.titles||[];
var list=[],items=[],skip=[],failed=0;
function walk(titles){for(var t of titles){if(t.children&&t.children.length)walk(t.children);else list.push({gti:t.gti,at:t.time,id:t.gti+":"+t.time})}}
for(var d of days)walk(d.titles);
list=list.filter(function(x){if(seen.has(x.id)){known=true;return false}return true});
var more={};
for(var i=0;i<list.length;i+=50){
var ids=encodeURIComponent(JSON.stringify(list.slice(i,i+50).map(function(x){return x.gti})));
Object.assign(more,(await ask(api+"enrichItemMetadata?metadataToEnrich=%7B%22playback%22%3Atrue%7D&titleIDsToEnrich="+ids)).enrichments||{})
}
var host="https://atv-ps"+(region==="na"?"":"-"+region)+".primevideo.com";
for(var x of list){
var p=more[x.gti]&&more[x.gti].progress;
if(p&&p.percentage<80)continue;
var meta=null;
try{
var m=await fetch(host+"/cdp/catalog/GetPlaybackResources?asin="+encodeURIComponent(x.gti)+"&consumptionType=Streaming&desiredResources=CatalogMetadata&deviceID="+crypto.randomUUID()+"&deviceTypeID=AOAGZA014O5RE&firmware=1&gascEnabled=true&resourceUsage=CacheResources&videoMaterialType=Feature&titleDecorationScheme=primary-content&uxLocale=en_US",{credentials:"include"});
if(m.ok)meta=(await m.json()).catalogMetadata||null
}catch(e){}
if(!meta||!meta.catalog){failed++;continue}
var up=meta.family&&meta.family.tvAncestors;
if(meta.catalog.entityType!=="TV Show"||!up||up.length<2||!meta.catalog.episodeNumber){skip.push(x.id);continue}
items.push({id:x.id,show:up[1].catalog.title.replace(/ \[[\w.]+\/[\w.]+\]$/,""),season:up[0].catalog.seasonNumber,episode:meta.catalog.episodeNumber,at:x.at});
}
if(failed&&failed===list.length)return {error:"no details for "+failed+" titles"};
return {items:items,skip:skip,known:known,next:next};
"""
}
