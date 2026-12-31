package com.v2pingo.app

import android.content.Context
import androidx.compose.runtime.mutableStateMapOf
import com.v2pingo.mobile.Mobile
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.util.Locale

// GeoCache resolves server hosts to their IP and country (offline DB-IP
// database bundled in the APK) and then enriches the result with city / region
// / ISP from ipwho.is when that service is reachable. Everything is cached in
// memory (and online results in SharedPreferences) so list rows only ask once.
object GeoCache {
    private const val PREFS = "v2pingo_geo"
    private const val GEO_V4_ASSET = "geoip-v4.mmdb"
    private const val GEO_V6_ASSET = "geoip-v6.mmdb"

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val cache = mutableStateMapOf<String, GeoInfo>()
    private val inFlight = mutableSetOf<String>()
    private val onlineAttempted = mutableSetOf<String>()
    private val ready = CompletableDeferred<Unit>()
    private var appContext: Context? = null
    private var started = false

    operator fun get(host: String): GeoInfo? = cache[normalize(host)]

    fun start(context: Context) {
        if (started) return
        started = true
        appContext = context.applicationContext
        scope.launch {
            withContext(Dispatchers.IO) { prepareDatabase(context.applicationContext) }
            ready.complete(Unit)
        }
    }

    // request fetches the offline country for host (once) and then kicks off
    // the optional online enrichment. Safe to call from composition effects.
    fun request(host: String) {
        val key = normalize(host)
        if (key.isEmpty()) return
        val existing = cache[key]
        if (existing?.resolved == true || key in inFlight) return
        inFlight += key
        scope.launch {
            try {
                ready.await()
                val raw = withContext(Dispatchers.IO) {
                    runCatching { Mobile.geoInfo(key) }.getOrNull()
                }
                val offline = raw?.let { JsonParsing.parseGeo(it) } ?: GeoInfo(resolved = true)
                val previous = cache[key]
                var merged = offline.copy(
                    city = previous?.city ?: offline.city,
                    region = previous?.region ?: offline.region,
                    isp = previous?.isp ?: offline.isp,
                )
                if (merged.ip.isNotEmpty()) {
                    val cachedOnline = readOnlineCache(merged.ip)
                    if (cachedOnline != null) {
                        merged = mergeOnline(merged, cachedOnline)
                    } else if (merged.ip !in onlineAttempted) {
                        onlineAttempted += merged.ip
                        enrichOnline(key, merged)
                    }
                }
                cache[key] = merged
            } finally {
                inFlight -= key
            }
        }
    }

    private suspend fun enrichOnline(key: String, offline: GeoInfo) {
        val online = withContext(Dispatchers.IO) { fetchOnline(offline.ip) } ?: return
        val current = cache[key] ?: offline
        if (current.ip.isNotEmpty() && current.ip != offline.ip) return
        cache[key] = mergeOnline(current, online)
    }

    private fun mergeOnline(base: GeoInfo, online: JSONObject): GeoInfo {
        val code = online.optString("countryCode").ifBlank { base.countryCode }
        val flag = online.optString("flag").ifBlank { base.flag.ifBlank { flagFor(code) } }
        return base.copy(
            countryCode = if (base.countryCode.isBlank()) code else base.countryCode,
            flag = if (base.flag.isBlank()) flag else base.flag,
            city = online.optString("city").ifBlank { base.city },
            region = online.optString("region").ifBlank { base.region },
            isp = online.optString("isp").ifBlank { base.isp },
        )
    }

    private fun readOnlineCache(ip: String): JSONObject? {
        val context = appContext ?: return null
        val raw = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString("online:$ip", null) ?: return null
        return try {
            JSONObject(raw)
        } catch (e: Exception) {
            null
        }
    }

    private fun writeOnlineCache(ip: String, value: JSONObject) {
        val context = appContext ?: return
        try {
            context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString("online:$ip", value.toString()).apply()
        } catch (e: Exception) {
            // Caching is best-effort.
        }
    }

    // fetchOnline queries ipwho.is for the city/region/ISP of ip. Any failure
    // (offline device, blocked service, timeout) returns null silently.
    private fun fetchOnline(ip: String): JSONObject? {
        var connection: HttpURLConnection? = null
        return try {
            connection = (URL("https://ipwho.is/$ip").openConnection() as HttpURLConnection).apply {
                connectTimeout = 3500
                readTimeout = 3500
                requestMethod = "GET"
                setRequestProperty("Accept", "application/json")
            }
            if (connection.responseCode != 200) return null
            val body = connection.inputStream.bufferedReader().use { it.readText() }
            val root = JSONObject(body)
            if (!root.optBoolean("success", false)) return null
            val flag = root.optJSONObject("flag")?.optString("emoji").orEmpty()
            val isp = root.optJSONObject("connection")?.optString("isp").orEmpty()
            val result = JSONObject()
                .put("countryCode", root.optString("country_code"))
                .put("flag", flag)
                .put("city", root.optString("city"))
                .put("region", root.optString("region"))
                .put("isp", isp)
            writeOnlineCache(ip, result)
            result
        } catch (e: Exception) {
            null
        } finally {
            connection?.disconnect()
        }
    }

    private fun prepareDatabase(context: Context) {
        try {
            val dir = File(context.filesDir, "geo").apply { mkdirs() }
            val v4 = copyAsset(context, GEO_V4_ASSET, File(dir, GEO_V4_ASSET))
            val v6 = copyAsset(context, GEO_V6_ASSET, File(dir, GEO_V6_ASSET))
            if (v4 != null || v6 != null) {
                runCatching { Mobile.initGeo(v4?.absolutePath.orEmpty(), v6?.absolutePath.orEmpty()) }
            }
        } catch (e: Exception) {
            // Without the database the app still shows IPs, just no flags.
        }
    }

    private fun copyAsset(context: Context, asset: String, target: File): File? {
        return try {
            val expected = runCatching { context.assets.openFd(asset).use { it.length } }.getOrNull()
            if (target.exists() && (expected == null || target.length() == expected)) {
                return target
            }
            context.assets.open(asset).use { input ->
                target.outputStream().use { output -> input.copyTo(output) }
            }
            target
        } catch (e: Exception) {
            null
        }
    }

    private fun normalize(host: String): String = host.trim().lowercase(Locale.US)

    // countryName localizes an ISO code ("DE" -> "Germany" / "آلمان") with the
    // platform's ICU data in the device language.
    fun countryName(code: String): String {
        if (code.length != 2) return ""
        return try {
            Locale.Builder().setRegion(code).build().getDisplayCountry(Locale.getDefault())
        } catch (e: Exception) {
            ""
        }
    }

    private fun flagFor(code: String): String {
        if (code.length != 2) return ""
        val first = code[0].uppercaseChar()
        val second = code[1].uppercaseChar()
        if (first !in 'A'..'Z' || second !in 'A'..'Z') return ""
        return String(Character.toChars(0x1F1E6 + (first - 'A'))) + String(Character.toChars(0x1F1E6 + (second - 'A')))
    }
}
