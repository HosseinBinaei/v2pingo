package com.v2pingo.app.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Share
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.v2pingo.app.AppState
import com.v2pingo.app.HealthyResult
import com.v2pingo.app.PreviewType
import com.v2pingo.app.R
import com.v2pingo.app.Screen
import com.v2pingo.app.UiState

@Composable
fun AppRoot() {
    val state = AppState.state
    val context = LocalContext.current

    // Ask once for the notification permission (Android 13+) so the ongoing
    // progress notification of the foreground service is visible.
    val permissionLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    LaunchedEffect(Unit) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            permissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    BackHandler(enabled = state.screen == Screen.TYPES) { AppState.backToSetup() }
    BackHandler(enabled = state.screen == Screen.RESULTS) { AppState.newRun() }

    when (state.screen) {
        Screen.SETUP -> SetupScreen(state)
        Screen.TYPES -> TypesScreen(state)
        Screen.RUNNING -> RunningScreen(state)
        Screen.RESULTS -> ResultsScreen(state)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ScreenScaffold(
    title: String,
    onBack: (() -> Unit)? = null,
    content: @Composable (Modifier) -> Unit,
) {
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                navigationIcon = {
                    if (onBack != null) {
                        IconButton(onClick = onBack) {
                            Icon(Icons.Filled.Close, contentDescription = stringResource(R.string.back))
                        }
                    }
                },
            )
        },
    ) { padding ->
        Box(modifier = Modifier.fillMaxSize().padding(padding)) {
            content(Modifier.fillMaxSize())
        }
    }
}

@Composable
private fun NoticeBanner(text: String, modifier: Modifier = Modifier) {
    Card(
        modifier = modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.errorContainer,
            contentColor = MaterialTheme.colorScheme.onErrorContainer,
        ),
    ) {
        Text(text, modifier = Modifier.padding(12.dp), style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
private fun SetupScreen(state: UiState) {
    var showAdvanced by rememberSaveable { mutableStateOf(false) }
    ScreenScaffold(title = stringResource(R.string.app_name)) { modifier ->
        Column(
            modifier = modifier.verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(stringResource(R.string.setup_hint), style = MaterialTheme.typography.bodyMedium)
            OutlinedTextField(
                value = state.sourcesText,
                onValueChange = { AppState.setSources(it) },
                modifier = Modifier.fillMaxWidth(),
                label = { Text(stringResource(R.string.sources_label)) },
                placeholder = { Text(stringResource(R.string.sources_placeholder)) },
                minLines = 4,
                maxLines = 8,
            )
            TextButton(onClick = { showAdvanced = !showAdvanced }) {
                Text(stringResource(R.string.advanced_settings))
            }
            if (showAdvanced) {
                OutlinedTextField(
                    value = state.targetUrl,
                    onValueChange = { AppState.setTargetUrl(it) },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.target_label)) },
                    singleLine = true,
                )
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = state.concurrency,
                        onValueChange = { AppState.setConcurrency(it) },
                        modifier = Modifier.weight(1f),
                        label = { Text(stringResource(R.string.concurrency_label)) },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    )
                    OutlinedTextField(
                        value = state.timeoutSeconds,
                        onValueChange = { AppState.setTimeoutSeconds(it) },
                        modifier = Modifier.weight(1f),
                        label = { Text(stringResource(R.string.timeout_label)) },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    )
                }
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = state.attempts,
                        onValueChange = { AppState.setAttempts(it) },
                        modifier = Modifier.weight(1f),
                        label = { Text(stringResource(R.string.attempts_label)) },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    )
                    OutlinedTextField(
                        value = state.minSuccessRate,
                        onValueChange = { AppState.setMinSuccessRate(it) },
                        modifier = Modifier.weight(1f),
                        label = { Text(stringResource(R.string.min_success_label)) },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    )
                }
                OutlinedTextField(
                    value = state.batchSize,
                    onValueChange = { AppState.setBatchSize(it) },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.batch_size_label)) },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                )
                Row(
                    modifier = Modifier.fillMaxWidth().clickable { AppState.setRefresh(!state.refresh) },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Checkbox(checked = state.refresh, onCheckedChange = { AppState.setRefresh(it) })
                    Text(stringResource(R.string.refresh_label), modifier = Modifier.weight(1f))
                }
            }
            state.notice?.let { NoticeBanner(it) }
            Button(
                onClick = { AppState.preview() },
                enabled = !state.busy,
                modifier = Modifier.fillMaxWidth().height(52.dp),
            ) {
                if (state.busy) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(20.dp),
                        strokeWidth = 2.dp,
                        color = MaterialTheme.colorScheme.onPrimary,
                    )
                    Spacer(Modifier.width(8.dp))
                }
                Text(stringResource(R.string.preview_button))
            }
            Text(
                stringResource(R.string.privacy_note),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun TypesScreen(state: UiState) {
    val preview = state.preview
    ScreenScaffold(title = stringResource(R.string.app_name), onBack = { AppState.backToSetup() }) { modifier ->
        Column(modifier = modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(
                stringResource(R.string.types_title, preview?.totalLinks ?: 0),
                style = MaterialTheme.typography.titleMedium,
            )
            Text(
                stringResource(R.string.select_hint),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            preview?.warnings?.forEach { warning ->
                Text(
                    stringResource(R.string.warnings_prefix, warning),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }
            if (preview == null || preview.types.isEmpty()) {
                Text(
                    stringResource(R.string.no_types_found),
                    style = MaterialTheme.typography.bodyLarge,
                    modifier = Modifier.padding(vertical = 24.dp),
                )
                Spacer(Modifier.weight(1f))
            } else {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TextButton(onClick = { AppState.selectAllTypes() }) { Text(stringResource(R.string.select_all)) }
                    TextButton(onClick = { AppState.clearTypes() }) { Text(stringResource(R.string.select_none)) }
                }
                LazyColumn(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    items(preview.types, key = { it.type }) { item ->
                        TypeRow(item, item.type in state.selectedTypes)
                    }
                }
            }
            state.notice?.let { NoticeBanner(it) }
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(onClick = { AppState.backToSetup() }, modifier = Modifier.weight(1f)) {
                    Text(stringResource(R.string.back))
                }
                Button(
                    onClick = { AppState.start() },
                    enabled = !state.busy && preview?.types?.isNotEmpty() == true && state.selectedTypes.isNotEmpty(),
                    modifier = Modifier.weight(1f),
                ) {
                    Text(stringResource(R.string.start_test))
                }
            }
        }
    }
}

@Composable
private fun TypeRow(item: PreviewType, checked: Boolean) {
    Row(
        modifier = Modifier.fillMaxWidth().clickable { AppState.toggleType(item.type) }.padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(checked = checked, onCheckedChange = { AppState.toggleType(item.type) })
        Text(item.type.uppercase(), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
        Text(
            "× " + item.count,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun RunningScreen(state: UiState) {
    val view = LocalView.current
    DisposableEffect(Unit) {
        view.keepScreenOn = true
        onDispose { view.keepScreenOn = false }
    }
    val progress = state.progress
    ScreenScaffold(title = stringResource(R.string.app_name)) { modifier ->
        Column(modifier = modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(
                stringResource(
                    when (progress.phase) {
                        "testing" -> R.string.phase_testing
                        "canceled" -> R.string.phase_canceled
                        "error" -> R.string.phase_error
                        "done" -> R.string.phase_done
                        else -> R.string.phase_preparing
                    }
                ),
                style = MaterialTheme.typography.titleMedium,
            )
            val fraction = if (progress.total > 0) progress.tested.toFloat() / progress.total.toFloat() else 0f
            LinearProgressIndicator(
                progress = { fraction.coerceIn(0f, 1f) },
                modifier = Modifier.fillMaxWidth().height(8.dp),
            )
            Text(
                "${progress.tested} / ${progress.total}",
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.SemiBold,
            )
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                StatCard(stringResource(R.string.healthy_label), progress.healthy.toString(), Modifier.weight(1f))
                StatCard(stringResource(R.string.dead_label), progress.dead.toString(), Modifier.weight(1f))
            }
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                StatCard(stringResource(R.string.flaky_label), progress.flaky.toString(), Modifier.weight(1f))
                StatCard(stringResource(R.string.unreachable_label), progress.unreachable.toString(), Modifier.weight(1f))
                StatCard(stringResource(R.string.core_error_label), progress.coreErrors.toString(), Modifier.weight(1f))
            }
            Text(
                stringResource(R.string.elapsed_label) + ": " + formatElapsed(progress.elapsedMs),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            progress.warnings.forEach { warning ->
                Text(
                    stringResource(R.string.warnings_prefix, warning),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }
            HorizontalDivider()
            Text(
                stringResource(R.string.live_results_title) + " (" + state.results.size + ")",
                style = MaterialTheme.typography.titleSmall,
            )
            LazyColumn(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(state.results.asReversed()) { item -> ResultRow(item) }
            }
            Button(
                onClick = { AppState.cancel() },
                enabled = !state.cancelRequested,
                modifier = Modifier.fillMaxWidth().height(48.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = MaterialTheme.colorScheme.error,
                    contentColor = MaterialTheme.colorScheme.onError,
                ),
            ) {
                Text(if (state.cancelRequested) stringResource(R.string.canceling) else stringResource(R.string.cancel_test))
            }
        }
    }
}

@Composable
private fun ResultsScreen(state: UiState) {
    val context = LocalContext.current
    val progress = state.progress
    val sorted = remember(state.results) { state.results.sortedBy { it.latencyMs } }
    ScreenScaffold(title = stringResource(R.string.app_name), onBack = { AppState.newRun() }) { modifier ->
        Column(modifier = modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            when (progress.phase) {
                "canceled" -> Text(
                    stringResource(R.string.run_canceled_note),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.error,
                )
                "error" -> NoticeBanner(stringResource(R.string.run_error_prefix, progress.error))
                else -> Text(stringResource(R.string.run_finished), style = MaterialTheme.typography.titleMedium)
            }
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                StatCard(stringResource(R.string.healthy_label), progress.healthy.toString(), Modifier.weight(1f))
                StatCard(stringResource(R.string.tested_label), progress.tested.toString(), Modifier.weight(1f))
                StatCard(stringResource(R.string.elapsed_label), formatElapsed(progress.elapsedMs), Modifier.weight(1f))
            }
            Card(modifier = Modifier.fillMaxWidth()) {
                Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    BreakdownRow(stringResource(R.string.healthy_label), progress.healthy)
                    BreakdownRow(stringResource(R.string.dead_label), progress.dead)
                    BreakdownRow(stringResource(R.string.flaky_label), progress.flaky)
                    BreakdownRow(stringResource(R.string.core_error_label), progress.coreErrors)
                    BreakdownRow(stringResource(R.string.unreachable_label), progress.unreachable)
                }
            }
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = { AppState.copyHealthyLinks(context) },
                    enabled = sorted.isNotEmpty(),
                    modifier = Modifier.weight(1f),
                ) {
                    Text(stringResource(R.string.copy_links), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                OutlinedButton(
                    onClick = { AppState.shareHealthyLinks(context) },
                    enabled = sorted.isNotEmpty(),
                    modifier = Modifier.weight(1f),
                ) {
                    Icon(Icons.Filled.Share, contentDescription = null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text(stringResource(R.string.share_file), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            Text(
                stringResource(R.string.results_summary_title, sorted.size),
                style = MaterialTheme.typography.titleSmall,
            )
            if (sorted.isEmpty()) {
                Text(
                    stringResource(R.string.no_healthy_results),
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.padding(vertical = 16.dp),
                )
                Spacer(Modifier.weight(1f))
            } else {
                LazyColumn(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    items(sorted) { item -> ResultRow(item) }
                }
            }
            OutlinedButton(onClick = { AppState.newRun() }, modifier = Modifier.fillMaxWidth()) {
                Icon(Icons.Filled.Refresh, contentDescription = null, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(6.dp))
                Text(stringResource(R.string.new_run))
            }
        }
    }
}

@Composable
private fun StatCard(label: String, value: String, modifier: Modifier = Modifier) {
    Card(modifier = modifier) {
        Column(modifier = Modifier.padding(10.dp)) {
            Text(value, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
            Text(
                label,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun BreakdownRow(label: String, value: Int) {
    Row(modifier = Modifier.fillMaxWidth()) {
        Text(label, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
        Text(value.toString(), style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
private fun ResultRow(item: HealthyResult) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant),
    ) {
        Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    item.protocol.uppercase(),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Bold,
                    color = MaterialTheme.colorScheme.primary,
                )
                Spacer(Modifier.width(8.dp))
                Text(
                    item.endpoint,
                    style = MaterialTheme.typography.bodyMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Text("${item.latencyMs} ms", style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.SemiBold)
            }
            Text(
                "p95 ${item.p95Ms} ms · jitter ${item.jitterMs} ms · ${item.successes}/${item.attempts} · HTTP ${item.statusCode}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

private fun formatElapsed(ms: Long): String {
    val totalSeconds = (ms / 1000).coerceAtLeast(0)
    val minutes = totalSeconds / 60
    val seconds = totalSeconds % 60
    return if (minutes > 0) "%d:%02d".format(minutes, seconds) else "%ds".format(seconds)
}
