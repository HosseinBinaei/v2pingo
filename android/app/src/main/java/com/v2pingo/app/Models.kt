package com.v2pingo.app

import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.URLDecoder

data class PreviewType(val type: String, val count: Int)

data class PreviewResult(
    val totalLinks: Int,
    val types: List<PreviewType>,
    val warnings: List<String>,
)

data class RunProgress(
    val phase: String = "idle",
    val total: Int = 0,
    val tested: Int = 0,
    val healthy: Int = 0,
    val flaky: Int = 0,
    val dead: Int = 0,
    val coreErrors: Int = 0,
    val unreachable: Int = 0,
    val resultCount: Int = 0,
    val elapsedMs: Long = 0,
    val warnings: List<String> = emptyList(),
    val error: String = "",
)

data class HealthyResult(
    val index: Int,
    val protocol: String,
    val host: String,
    val port: Int,
    val endpoint: String,
    val rawLink: String,
    val successRate: Double,
    val statusCode: Int,
    val latencyMs: Long,
    val p95Ms: Long,
    val jitterMs: Long,
    val attempts: Int,
    val successes: Int,
    val quality: String = "",
    val minMs: Long = 0,
    val maxMs: Long = 0,
    val ttfbMs: Long = 0,
) {
    // The remark is the #fragment of the share link (often a country flag and
    // a name like "🇩🇪 Germany"); fall back to the host:port endpoint.
    val displayName: String
        get() {
            val fragment = rawLink.substringAfter('#', "")
            if (fragment.isBlank()) return endpoint
            val decoded = try {
                URLDecoder.decode(fragment, "UTF-8")
            } catch (e: Exception) {
                fragment
            }
            return decoded.trim().ifBlank { endpoint }
        }
}

// WireGuard and Hysteria2 are hidden from the app completely: the Go core
// filters their links out before Preview/Start, and this guard keeps older
// saved results of those types from ever appearing in the server list.
private val HIDDEN_PROTOCOLS = setOf("wireguard", "hysteria2", "wg", "hy2")

fun isHiddenProtocol(protocol: String): Boolean = protocol.trim().lowercase() in HIDDEN_PROTOCOLS

fun HealthyResult.toTunnelNode(): TunnelNode = TunnelNode(
    name = displayName,
    protocol = protocol,
    host = host,
    port = port,
    endpoint = endpoint,
    rawLink = rawLink,
    latencyMs = latencyMs,
)

// GeoInfo is the display data for an IP or server host: the offline country
// lookup from the bundled DB-IP database plus the optional online enrichment
// (city / region / ISP) from ipwho.is.
data class GeoInfo(
    val ip: String = "",
    val countryCode: String = "",
    val flag: String = "",
    val city: String = "",
    val region: String = "",
    val isp: String = "",
    val resolved: Boolean = false,
) {
    val hasCountry: Boolean get() = countryCode.length == 2
}

data class TrafficSnapshot(
    val upload: Long,
    val download: Long,
    val connections: Int,
    val running: Boolean,
)

data class ExitResult(
    val ip: String = "",
    val latencyMs: Long = 0,
    val error: String = "",
)

data class SavedSession(val results: List<HealthyResult>, val progress: RunProgress)

// The Go facade crosses the gomobile boundary as JSON strings; these helpers
// turn its snapshots into the plain data classes the UI renders.
object JsonParsing {
    fun parsePreview(raw: String): PreviewResult {
        val o = JSONObject(raw)
        val types = mutableListOf<PreviewType>()
        val array = o.optJSONArray("types") ?: JSONArray()
        for (i in 0 until array.length()) {
            val item = array.optJSONObject(i) ?: continue
            types.add(PreviewType(item.optString("type"), item.optInt("count")))
        }
        return PreviewResult(
            totalLinks = o.optInt("totalLinks"),
            types = types,
            warnings = stringList(o.optJSONArray("warnings")),
        )
    }

    fun parseProgress(raw: String): RunProgress {
        val o = JSONObject(raw)
        return RunProgress(
            phase = o.optString("phase", "idle"),
            total = o.optInt("total"),
            tested = o.optInt("tested"),
            healthy = o.optInt("healthy"),
            flaky = o.optInt("flaky"),
            dead = o.optInt("dead"),
            coreErrors = o.optInt("coreErrors"),
            unreachable = o.optInt("unreachable"),
            resultCount = o.optInt("resultCount"),
            elapsedMs = o.optLong("elapsedMs"),
            warnings = stringList(o.optJSONArray("warnings")),
            error = o.optString("error"),
        )
    }

    fun parseResults(raw: String): List<HealthyResult> {
        val o = JSONObject(raw)
        val items = o.optJSONArray("items") ?: return emptyList()
        val out = mutableListOf<HealthyResult>()
        for (i in 0 until items.length()) {
            val item = items.optJSONObject(i) ?: continue
            if (isHiddenProtocol(item.optString("protocol"))) continue
            out.add(parseResult(item))
        }
        return out
    }

    private fun parseResult(item: JSONObject): HealthyResult = HealthyResult(
        index = item.optInt("index"),
        protocol = item.optString("protocol"),
        host = item.optString("host"),
        port = item.optInt("port"),
        endpoint = item.optString("endpoint"),
        rawLink = item.optString("rawLink"),
        successRate = item.optDouble("successRate", 0.0),
        statusCode = item.optInt("statusCode"),
        latencyMs = item.optLong("latencyMs"),
        p95Ms = item.optLong("p95Ms"),
        jitterMs = item.optLong("jitterMs"),
        attempts = item.optInt("attempts"),
        successes = item.optInt("successes"),
        quality = item.optString("quality"),
        minMs = item.optLong("minMs"),
        maxMs = item.optLong("maxMs"),
        ttfbMs = item.optLong("ttfbMs"),
    )

    private fun resultJson(item: HealthyResult): JSONObject = JSONObject()
        .put("index", item.index)
        .put("protocol", item.protocol)
        .put("host", item.host)
        .put("port", item.port)
        .put("endpoint", item.endpoint)
        .put("rawLink", item.rawLink)
        .put("successRate", item.successRate)
        .put("statusCode", item.statusCode)
        .put("latencyMs", item.latencyMs)
        .put("p95Ms", item.p95Ms)
        .put("jitterMs", item.jitterMs)
        .put("attempts", item.attempts)
        .put("successes", item.successes)
        .put("quality", item.quality)
        .put("minMs", item.minMs)
        .put("maxMs", item.maxMs)
        .put("ttfbMs", item.ttfbMs)

    // saveSession persists the last test summary and healthy nodes so the
    // server list and connect button survive an app restart.
    fun saveSession(file: File, results: List<HealthyResult>, progress: RunProgress) {
        val items = JSONArray()
        for (item in results) items.put(resultJson(item))
        val json = JSONObject()
            .put("results", items)
            .put("progress", JSONObject()
                .put("phase", "done")
                .put("total", progress.total)
                .put("tested", progress.tested)
                .put("healthy", results.size)
                .put("flaky", progress.flaky)
                .put("dead", progress.dead)
                .put("coreErrors", progress.coreErrors)
                .put("unreachable", progress.unreachable)
                .put("resultCount", results.size)
                .put("elapsedMs", progress.elapsedMs)
                .put("error", progress.error))
        try {
            val dir = file.parentFile
            dir?.mkdirs()
            // Write to a sibling temp file and rename so a process killed
            // mid-write never leaves a truncated session file behind.
            val tmp = File(dir, file.name + ".tmp")
            tmp.writeText(json.toString())
            if (!tmp.renameTo(file)) {
                tmp.copyTo(file, overwrite = true)
                tmp.delete()
            }
        } catch (e: Exception) {
            // Persistence is best-effort; a failed write only loses the cache.
        }
    }

    fun loadSession(file: File): SavedSession? {
        return try {
            if (!file.exists()) return null
            val json = JSONObject(file.readText())
            val array = json.optJSONArray("results") ?: return null
            val results = mutableListOf<HealthyResult>()
            for (i in 0 until array.length()) {
                val item = array.optJSONObject(i) ?: continue
                if (isHiddenProtocol(item.optString("protocol"))) continue
                results.add(parseResult(item))
            }
            val p = json.optJSONObject("progress") ?: JSONObject()
            val progress = RunProgress(
                phase = "done",
                total = p.optInt("total", results.size),
                tested = p.optInt("tested", results.size),
                healthy = results.size,
                flaky = p.optInt("flaky"),
                dead = p.optInt("dead"),
                coreErrors = p.optInt("coreErrors"),
                unreachable = p.optInt("unreachable"),
                resultCount = results.size,
                elapsedMs = p.optLong("elapsedMs"),
                error = p.optString("error"),
            )
            SavedSession(results, progress)
        } catch (e: Exception) {
            null
        }
    }

    fun parseTraffic(raw: String): TrafficSnapshot? = try {
        val o = JSONObject(raw)
        TrafficSnapshot(
            upload = o.optLong("upload"),
            download = o.optLong("download"),
            connections = o.optInt("connections"),
            running = o.optBoolean("running"),
        )
    } catch (e: Exception) {
        null
    }

    fun parseExit(raw: String): ExitResult = try {
        val o = JSONObject(raw)
        ExitResult(
            ip = o.optString("ip"),
            latencyMs = o.optLong("latencyMs"),
            error = o.optString("error"),
        )
    } catch (e: Exception) {
        ExitResult(error = "invalid response")
    }

    fun parseGeo(raw: String): GeoInfo? = try {
        val o = JSONObject(raw)
        if (o.has("error") && o.optString("error").isNotEmpty()) {
            null
        } else {
            GeoInfo(
                ip = o.optString("ip"),
                countryCode = o.optString("countryCode"),
                flag = o.optString("flag"),
                resolved = true,
            )
        }
    } catch (e: Exception) {
        null
    }

    private fun stringList(array: JSONArray?): List<String> {
        if (array == null) return emptyList()
        val out = mutableListOf<String>()
        for (i in 0 until array.length()) out.add(array.optString(i))
        return out
    }
}
