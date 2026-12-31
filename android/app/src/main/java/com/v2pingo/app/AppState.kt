package com.v2pingo.app

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.os.SystemClock
import android.widget.Toast
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import com.v2pingo.mobile.Mobile
import com.v2pingo.mobile.Session
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

enum class Screen { HOME, SERVERS, SCAN, RUNNING }

const val DEFAULT_TARGET_URL = "https://cp.cloudflare.com/generate_204"
const val DEFAULT_CONCURRENCY = "48"

data class UiState(
    val screen: Screen = Screen.HOME,
    val busy: Boolean = false,
    // Only the user's own extra subscription URLs / config links are typed
    // here; the bundled default sources live in the APK asset and are always
    // added behind the scenes.
    val customSourcesText: String = "",
    val includeDefaults: Boolean = true,
    val targetUrl: String = DEFAULT_TARGET_URL,
    val concurrency: String = DEFAULT_CONCURRENCY,
    val timeoutSeconds: String = "30",
    val attempts: String = "3",
    val minSuccessRate: String = "0.5",
    val batchSize: String = "1000",
    val refresh: Boolean = false,
    val preview: PreviewResult? = null,
    val selectedTypes: Set<String> = emptySet(),
    val progress: RunProgress = RunProgress(),
    val results: List<HealthyResult> = emptyList(),
    val selectedLink: String? = null,
    val notice: String? = null,
    val cancelRequested: Boolean = false,
)

// AppState owns the single gomobile Session of the process and polls it while
// a run is active. Everything runs on the main dispatcher; the blocking Go
// calls and file writes hop to Dispatchers.IO.
object AppState {
    private const val PREFS = "v2pingo"
    private const val DEFAULT_SUBS_ASSET = "sub-input.txt"
    private const val PREFS_DEFAULTS_VERSION = 2

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var session: Session? = null
    private var pollJob: Job? = null
    private var persistJob: Job? = null
    private var appContext: Context? = null
    private var defaultSources: String = ""
    private var resultsFile: File? = null
    private var scannerReturn: Screen = Screen.SERVERS

    // The default subscription list bundled from the repository's
    // sub-input.txt. It is never shown in the UI; scans include it
    // automatically unless the user switches it off.
    val defaultSourcesText: String
        get() = defaultSources

    var state by mutableStateOf(UiState())
        private set

    fun init(context: Context) {
        if (appContext != null) return
        val app = context.applicationContext
        appContext = app
        defaultSources = loadDefaultSources(app)
        resultsFile = File(app.filesDir, "last_session.json")
        val prefs = app.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

        var savedTarget = prefs.getString("target", DEFAULT_TARGET_URL) ?: DEFAULT_TARGET_URL
        var savedConcurrency = prefs.getString("concurrency", DEFAULT_CONCURRENCY) ?: DEFAULT_CONCURRENCY
        var savedCustom = prefs.getString("customSources", null)
        val savedIncludeDefaults = prefs.getBoolean("includeDefaults", true)
        if (prefs.getInt("defaultsVersion", 0) < PREFS_DEFAULTS_VERSION) {
            // Upgrade old defaults once without touching user-picked values:
            // - the site homepage target redirected and inflated every ping,
            // - 32 / 16 workers made scans of the full source list very slow.
            if (savedTarget == "https://cloudflare.com") savedTarget = DEFAULT_TARGET_URL
            if (savedConcurrency == "32" || savedConcurrency == "16") savedConcurrency = DEFAULT_CONCURRENCY
            if (savedCustom == null) {
                // Versions before 1.4 kept a visible sources textarea. Keep the
                // user's own extra lines (everything that is not a bundled
                // default source) as custom sources; the bundled list itself
                // is now implicit.
                val defaults = defaultSources.lines().map { it.trim() }.filter { it.isNotEmpty() }.toSet()
                val old = prefs.getString("sources", "") ?: ""
                savedCustom = old.lines().map { it.trim() }.filter { it.isNotEmpty() && it !in defaults }.joinToString("\n")
            }
            prefs.edit()
                .putString("target", savedTarget)
                .putString("concurrency", savedConcurrency)
                .putString("customSources", savedCustom)
                .putBoolean("includeDefaults", savedIncludeDefaults)
                .putInt("defaultsVersion", PREFS_DEFAULTS_VERSION)
                .apply()
        }
        GeoCache.start(app)
        state = state.copy(
            customSourcesText = savedCustom ?: "",
            includeDefaults = savedIncludeDefaults,
            targetUrl = savedTarget,
            concurrency = savedConcurrency,
            timeoutSeconds = prefs.getString("timeout", "30") ?: "30",
            attempts = prefs.getString("attempts", "3") ?: "3",
            minSuccessRate = prefs.getString("minSuccess", "0.5") ?: "0.5",
            batchSize = prefs.getString("batchSize", "1000") ?: "1000",
            refresh = false,
            selectedLink = prefs.getString("selectedLink", null),
        )
        // Reading a big saved session can take a moment; keep it off the main thread.
        scope.launch {
            val saved = withContext(Dispatchers.IO) { resultsFile?.let { JsonParsing.loadSession(it) } } ?: return@launch
            if (state.results.isEmpty() && state.screen == Screen.HOME) {
                state = state.copy(results = saved.results, progress = saved.progress)
                dropStaleSelection(saved)
            }
        }
    }

    private fun dropStaleSelection(saved: SavedSession) {
        val link = state.selectedLink
        if (link != null && saved.results.none { it.rawLink == link }) {
            state = state.copy(selectedLink = null)
        }
    }

    private fun loadDefaultSources(context: Context): String {
        return try {
            val raw = context.assets.open(DEFAULT_SUBS_ASSET).bufferedReader().use { it.readText() }
            raw.lines().map { it.trim() }.filter { it.isNotEmpty() && !it.startsWith("#") }.joinToString("\n")
        } catch (e: Exception) {
            ""
        }
    }

    // Custom sources are the user's own extra subscription URLs or config
    // links. They are stored alongside the implicit default sources.
    fun setCustomSources(text: String) {
        state = state.copy(customSourcesText = text, notice = null)
        savePrefs()
    }

    // setIncludeDefaults turns the bundled default sources on or off for
    // scans (on by default).
    fun setIncludeDefaults(value: Boolean) {
        state = state.copy(includeDefaults = value)
        savePrefs()
    }

    fun setTargetUrl(text: String) { state = state.copy(targetUrl = text) }
    fun setConcurrency(text: String) { state = state.copy(concurrency = text) }
    fun setTimeoutSeconds(text: String) { state = state.copy(timeoutSeconds = text) }
    fun setAttempts(text: String) { state = state.copy(attempts = text) }
    fun setMinSuccessRate(text: String) { state = state.copy(minSuccessRate = text) }
    fun setBatchSize(text: String) { state = state.copy(batchSize = text) }
    fun setRefresh(value: Boolean) { state = state.copy(refresh = value) }

    // showTab switches between the two main tabs (Home and Servers).
    fun showTab(screen: Screen) {
        if (screen != Screen.HOME && screen != Screen.SERVERS) return
        if (state.screen == screen) return
        state = state.copy(screen = screen, notice = null)
    }

    // selectNode remembers the server the user picked on the Servers tab so
    // the Home screen connects to it; null selects the fastest node.
    fun selectNode(rawLink: String) {
        state = state.copy(selectedLink = rawLink)
        savePrefs()
    }

    fun toggleType(type: String) {
        val selected = state.selectedTypes
        state = state.copy(selectedTypes = if (type in selected) selected - type else selected + type)
    }

    fun selectAllTypes() {
        state = state.copy(selectedTypes = state.preview?.types?.map { it.type }?.toSet() ?: emptySet())
    }

    fun clearTypes() { state = state.copy(selectedTypes = emptySet()) }

    // openScanner opens the scan screen. It fetches the sources automatically
    // (defaults + the user's own links), so the first thing the user sees is
    // the protocol list with counts to pick from.
    fun openScanner() {
        val current = state.screen
        if (current == Screen.HOME || current == Screen.SERVERS) scannerReturn = current
        closeSession()
        state = state.copy(
            screen = Screen.SCAN,
            preview = null,
            selectedTypes = emptySet(),
            notice = null,
            busy = false,
            cancelRequested = false,
        )
        prepareScan(false)
    }

    // prepareScan fetches the sources for the scan screen and refreshes the
    // protocol counts. forceRefresh downloads the subscriptions again instead
    // of reading the cache.
    fun prepareScan(forceRefresh: Boolean = false) {
        if (state.busy || state.screen != Screen.SCAN) return
        val configJson = buildConfig(forceRefresh) ?: return
        state = state.copy(busy = true, notice = null, preview = null, selectedTypes = emptySet())
        scope.launch {
            try {
                val created = withContext(Dispatchers.IO) { Mobile.newSession(configJson) }
                session?.close()
                session = created
                val raw = withContext(Dispatchers.IO) { created.preview() }
                val preview = JsonParsing.parsePreview(raw)
                savePrefs()
                state = state.copy(
                    busy = false,
                    preview = preview,
                    selectedTypes = preview.types.map { it.type }.toSet(),
                )
            } catch (e: Exception) {
                state = state.copy(busy = false, notice = e.message ?: errorText())
            }
        }
    }

    // closeScanner leaves the scan screen and returns to the tab it was opened
    // from.
    fun closeScanner() {
        if (state.screen != Screen.SCAN) return
        closeSession()
        state = state.copy(
            screen = scannerReturn,
            preview = null,
            selectedTypes = emptySet(),
            notice = null,
            busy = false,
        )
    }

    private fun closeSession() {
        pollJob?.cancel()
        pollJob = null
        session?.close()
        session = null
    }

    private fun errorText(): String = appContext?.getString(R.string.error_unknown) ?: "Error"

    // scanSourceLines combines the implicit bundled default sources (when
    // enabled) with the user's own lines.
    private fun scanSourceLines(): List<String> {
        val s = state
        val lines = mutableListOf<String>()
        if (s.includeDefaults && defaultSources.isNotBlank()) {
            lines.addAll(defaultSources.lines())
        }
        lines.addAll(s.customSourcesText.lines())
        return lines.map { it.trim() }.filter { it.isNotEmpty() }
    }

    // buildConfig validates the form and returns the session config JSON, or
    // sets a notice naming the first invalid field and returns null.
    private fun buildConfig(refresh: Boolean): String? {
        val s = state
        val context = appContext ?: return null
        val lines = scanSourceLines()
        val subs = lines.filter { it.startsWith("http://", true) || it.startsWith("https://", true) }
        val links = lines.filter { !(it.startsWith("http://", true) || it.startsWith("https://", true)) }
        if (subs.isEmpty() && links.isEmpty()) {
            state = state.copy(notice = context.getString(R.string.error_no_sources))
            return null
        }
        val target = s.targetUrl.trim()
        if (!target.startsWith("http://", true) && !target.startsWith("https://", true)) {
            state = state.copy(notice = context.getString(R.string.error_target_url))
            return null
        }
        val concurrency = s.concurrency.trim().toIntOrNull()
        if (concurrency == null || concurrency < 1 || concurrency > 200) {
            state = state.copy(notice = context.getString(R.string.error_concurrency))
            return null
        }
        val timeout = s.timeoutSeconds.trim().toIntOrNull()
        if (timeout == null || timeout < 1 || timeout > 300) {
            state = state.copy(notice = context.getString(R.string.error_timeout))
            return null
        }
        val attempts = s.attempts.trim().toIntOrNull()
        if (attempts == null || attempts < 1 || attempts > 10) {
            state = state.copy(notice = context.getString(R.string.error_attempts))
            return null
        }
        val minSuccess = s.minSuccessRate.trim().toDoubleOrNull()
        if (minSuccess == null || minSuccess <= 0.0 || minSuccess > 1.0) {
            state = state.copy(notice = context.getString(R.string.error_min_success))
            return null
        }
        val batch = s.batchSize.trim().toIntOrNull()
        if (batch == null || batch < 100 || batch > 5000) {
            state = state.copy(notice = context.getString(R.string.error_batch_size))
            return null
        }
        val json = JSONObject()
            .put("subscriptions", JSONArray(subs))
            .put("rawLinks", JSONArray(links))
            .put("targetUrl", target)
            .put("concurrency", concurrency)
            .put("timeoutSeconds", timeout)
            .put("attempts", attempts)
            .put("minSuccessRate", minSuccess)
            .put("batchSize", batch)
            .put("dataDir", File(context.filesDir, "v2pingo").absolutePath)
            .put("refresh", refresh)
        return json.toString()
    }

    private fun savePrefs() {
        val context = appContext ?: return
        val s = state
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putString("customSources", s.customSourcesText)
            .putBoolean("includeDefaults", s.includeDefaults)
            .putString("target", s.targetUrl)
            .putString("concurrency", s.concurrency)
            .putString("timeout", s.timeoutSeconds)
            .putString("attempts", s.attempts)
            .putString("minSuccess", s.minSuccessRate)
            .putString("batchSize", s.batchSize)
            .putBoolean("refresh", s.refresh)
            .putString("selectedLink", s.selectedLink)
            .apply()
    }

    // persistSessionAsync saves a snapshot of the healthy results on an IO
    // thread (never on the main thread: large result lists made the UI freeze
    // and could get the app killed).
    private fun persistSessionAsync() {
        val file = resultsFile ?: return
        val snapshot = state
        persistJob?.cancel()
        persistJob = scope.launch(Dispatchers.IO) {
            JsonParsing.saveSession(file, snapshot.results, snapshot.progress)
        }
    }

    // start launches the selected types in the Go session, starts the
    // foreground service and begins polling progress and results.
    fun start() {
        val s = state
        val current = session ?: return
        if (s.busy) return
        if (s.selectedTypes.isEmpty()) {
            state = s.copy(notice = appContext?.getString(R.string.select_type_required))
            return
        }
        state = s.copy(busy = true, notice = null, cancelRequested = false)
        scope.launch {
            try {
                val typesJson = JSONArray(s.selectedTypes.toList()).toString()
                withContext(Dispatchers.IO) { current.start(typesJson) }
                state = state.copy(
                    busy = false,
                    screen = Screen.RUNNING,
                    cancelRequested = false,
                    results = emptyList(),
                    progress = RunProgress(phase = "preparing"),
                )
                startRunService()
                pollResults(current)
            } catch (e: Exception) {
                state = state.copy(busy = false, notice = e.message ?: errorText())
            }
        }
    }

    private fun pollResults(current: Session) {
        pollJob?.cancel()
        pollJob = scope.launch {
            var lastPersistAt = 0L
            var lastPersistCount = -1
            while (isActive) {
                val progress = try {
                    JsonParsing.parseProgress(withContext(Dispatchers.IO) { current.progress() })
                } catch (e: Exception) {
                    break
                }
                var items = state.results
                if (progress.resultCount > items.size) {
                    items = items + fetchResults(current, items.size)
                }
                val terminal = progress.phase == "done" || progress.phase == "canceled" || progress.phase == "error"
                if (terminal && progress.resultCount > items.size) {
                    items = items + fetchResults(current, items.size)
                }
                state = state.copy(progress = progress, results = items)
                if (terminal) {
                    stopRunService()
                    val selected = state.selectedLink?.takeIf { link -> items.any { it.rawLink == link } }
                    state = state.copy(
                        screen = Screen.SERVERS,
                        busy = false,
                        selectedLink = selected,
                    )
                    persistSessionAsync()
                    savePrefs()
                    break
                }
                // Throttle result snapshots: writing thousands of items every
                // tick was both slow and memory hungry.
                val now = SystemClock.elapsedRealtime()
                if (items.isNotEmpty() && items.size != lastPersistCount && (lastPersistAt == 0L || now - lastPersistAt > 4000L)) {
                    lastPersistAt = now
                    lastPersistCount = items.size
                    persistSessionAsync()
                }
                delay(300)
            }
        }
    }

    private suspend fun fetchResults(current: Session, offset: Int): List<HealthyResult> {
        return try {
            // Fetch and parse off the main thread: bursts of new healthy
            // results can make this JSON large.
            withContext(Dispatchers.IO) {
                val raw = current.results(offset.toLong())
                JsonParsing.parseResults(raw)
            }
        } catch (e: Exception) {
            emptyList()
        }
    }

    fun cancel() {
        if (state.screen != Screen.RUNNING) return
        state = state.copy(cancelRequested = true)
        session?.cancel()
    }

    private fun startRunService() {
        val context = appContext ?: return
        // The test itself runs in AppState; the foreground service only keeps
        // the process alive and shows progress. A service start failure must
        // not crash the app.
        runCatching {
            ContextCompat.startForegroundService(context, Intent(context, RunService::class.java))
        }
    }

    private fun stopRunService() {
        val context = appContext ?: return
        runCatching { context.stopService(Intent(context, RunService::class.java)) }
    }

    // The healthy links live in state (also restored after a restart), so
    // copying and sharing do not depend on a live Go session.
    fun copyHealthyLinks(context: Context) {
        scope.launch {
            val text = state.results.joinToString("\n") { it.rawLink }
            if (text.isBlank()) return@launch
            val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            clipboard.setPrimaryClip(ClipData.newPlainText("v2pingo", text))
            Toast.makeText(context, R.string.copied_links, Toast.LENGTH_SHORT).show()
        }
    }

    fun shareHealthyLinks(context: Context) {
        scope.launch {
            val text = state.results.joinToString("\n") { it.rawLink }
            if (text.isBlank()) return@launch
            val file = try {
                withContext(Dispatchers.IO) {
                    val dir = File(context.cacheDir, "share").apply { mkdirs() }
                    File(dir, "v2pingo-healthy.txt").apply { writeText(text) }
                }
            } catch (e: Exception) {
                return@launch
            }
            try {
                val uri = FileProvider.getUriForFile(context, context.packageName + ".fileprovider", file)
                val send = Intent(Intent.ACTION_SEND).apply {
                    type = "text/plain"
                    putExtra(Intent.EXTRA_STREAM, uri)
                    addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                }
                val chooser = Intent.createChooser(send, context.getString(R.string.share_links)).apply {
                    addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                }
                context.startActivity(chooser)
            } catch (e: Exception) {
                // No share target available; nothing else to do.
            }
        }
    }
}
