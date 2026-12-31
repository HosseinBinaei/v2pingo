package com.v2pingo.app

import org.json.JSONArray
import org.json.JSONObject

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
)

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
            out.add(
                HealthyResult(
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
                )
            )
        }
        return out
    }

    private fun stringList(array: JSONArray?): List<String> {
        if (array == null) return emptyList()
        val out = mutableListOf<String>()
        for (i in 0 until array.length()) out.add(array.optString(i))
        return out
    }
}
