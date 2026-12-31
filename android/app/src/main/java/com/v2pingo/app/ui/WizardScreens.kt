package com.v2pingo.app.ui

import android.content.ClipboardManager
import android.content.Context
import androidx.annotation.StringRes
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.v2pingo.app.AppState
import com.v2pingo.app.HealthyResult
import com.v2pingo.app.R
import com.v2pingo.app.UiState
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin

@Composable
internal fun AppScaffold(
    bottomBar: @Composable () -> Unit = {},
    content: @Composable (PaddingValues) -> Unit,
) {
    Scaffold(
        modifier = Modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        contentColor = MaterialTheme.colorScheme.onBackground,
        bottomBar = bottomBar,
        content = content,
    )
}

// FloatingBottomBar lifts the primary action above the list with a soft
// shadow; it is the only elevated surface in the app.
@Composable
internal fun FloatingBottomBar(content: @Composable RowScope.() -> Unit) {
    Box(Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 20.dp, vertical = 10.dp)) {
        Surface(
            shape = RoundedCornerShape(22.dp),
            color = MaterialTheme.colorScheme.surface,
            border = BorderStroke(1.dp, appColors.hairline),
            shadowElevation = 6.dp,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(10.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
                content = content,
            )
        }
    }
}

@Composable
private fun AppField(
    value: String,
    onValueChange: (String) -> Unit,
    label: String,
    keyboardType: KeyboardType,
    modifier: Modifier = Modifier,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier.fillMaxWidth(),
        label = { Text(label) },
        singleLine = true,
        shape = RoundedCornerShape(14.dp),
        keyboardOptions = KeyboardOptions(keyboardType = keyboardType),
        colors = appTextFieldColors(),
        textStyle = MaterialTheme.typography.bodyMedium,
    )
}

// pasteTextFromClipboard returns the clipboard's plain text (or an empty string).
internal fun pasteTextFromClipboard(context: Context): String {
    val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    return clipboard.primaryClip
        ?.takeIf { it.itemCount > 0 }
        ?.getItemAt(0)
        ?.coerceToText(context)
        ?.toString()
        .orEmpty()
}

// AddConfigSheet lets the user add their own subscription URLs or config links
// at any time. The bundled default sources stay hidden and are controlled only
// by the "Default sources" switch.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AddConfigSheet(
    initialText: String,
    initialIncludeDefaults: Boolean,
    onDismiss: () -> Unit,
    onSave: (text: String, includeDefaults: Boolean) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val context = LocalContext.current
    var text by rememberSaveable { mutableStateOf(initialText) }
    var includeDefaults by rememberSaveable { mutableStateOf(initialIncludeDefaults) }
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = MaterialTheme.colorScheme.surface,
        shape = RoundedCornerShape(topStart = 26.dp, topEnd = 26.dp),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).imePadding(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                stringResource(R.string.add_config_title),
                style = MaterialTheme.typography.titleLarge,
                color = MaterialTheme.colorScheme.onSurface,
            )
            Text(
                stringResource(R.string.add_config_body),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                stringResource(R.string.add_config_excluded_hint),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Surface(
                shape = RoundedCornerShape(16.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
                border = BorderStroke(1.dp, appColors.hairline),
            ) {
                Column(Modifier.fillMaxWidth().padding(12.dp)) {
                    BasicTextField(
                        value = text,
                        onValueChange = { text = it },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 110.dp, max = 200.dp),
                        textStyle = MaterialTheme.typography.bodyMedium.copy(color = MaterialTheme.colorScheme.onSurface),
                        cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                        decorationBox = { inner ->
                            if (text.isEmpty()) {
                                Text(
                                    stringResource(R.string.add_config_placeholder),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            inner()
                        },
                    )
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                SecondaryButton(
                    text = stringResource(R.string.paste_button),
                    onClick = {
                        val pasted = pasteTextFromClipboard(context).trim()
                        if (pasted.isNotEmpty()) {
                            text = if (text.isBlank()) pasted else text.trimEnd() + "\n" + pasted
                        }
                    },
                    modifier = Modifier.weight(1f),
                    iconRes = R.drawable.ic_paste,
                )
                SecondaryButton(
                    text = stringResource(R.string.clear_button),
                    onClick = { text = "" },
                    modifier = Modifier.weight(1f),
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(
                        stringResource(R.string.include_defaults_label),
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.Medium,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                    Text(
                        stringResource(R.string.include_defaults_hint),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Spacer(Modifier.width(12.dp))
                Switch(
                    checked = includeDefaults,
                    onCheckedChange = { includeDefaults = it },
                    colors = SwitchDefaults.colors(
                        checkedThumbColor = MaterialTheme.colorScheme.onPrimary,
                        checkedTrackColor = MaterialTheme.colorScheme.primary,
                        uncheckedThumbColor = MaterialTheme.colorScheme.surface,
                        uncheckedTrackColor = MaterialTheme.colorScheme.surfaceVariant,
                        uncheckedBorderColor = appColors.outlineStrong,
                    ),
                )
            }
            Spacer(Modifier.height(2.dp))
            PrimaryButton(
                text = stringResource(R.string.add_config_save),
                onClick = { onSave(text.trim(), includeDefaults) },
                modifier = Modifier.fillMaxWidth(),
                enabled = text.trim().isNotEmpty() || includeDefaults,
            )
            Spacer(Modifier.height(22.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SettingsSheet(onDismiss: () -> Unit) {
    val state = AppState.state
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = MaterialTheme.colorScheme.surface,
        shape = RoundedCornerShape(topStart = 26.dp, topEnd = 26.dp),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).imePadding(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                stringResource(R.string.settings_title),
                style = MaterialTheme.typography.titleLarge,
                color = MaterialTheme.colorScheme.onSurface,
            )
            Spacer(Modifier.height(2.dp))
            AppField(state.targetUrl, AppState::setTargetUrl, stringResource(R.string.target_label), KeyboardType.Uri)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                AppField(state.concurrency, AppState::setConcurrency, stringResource(R.string.concurrency_label), KeyboardType.Number, Modifier.weight(1f))
                AppField(state.timeoutSeconds, AppState::setTimeoutSeconds, stringResource(R.string.timeout_label), KeyboardType.Number, Modifier.weight(1f))
            }
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                AppField(state.attempts, AppState::setAttempts, stringResource(R.string.attempts_label), KeyboardType.Number, Modifier.weight(1f))
                AppField(state.minSuccessRate, AppState::setMinSuccessRate, stringResource(R.string.min_success_label), KeyboardType.Decimal, Modifier.weight(1f))
            }
            AppField(state.batchSize, AppState::setBatchSize, stringResource(R.string.batch_size_label), KeyboardType.Number)
            Spacer(Modifier.height(4.dp))
            PrimaryButton(
                text = stringResource(R.string.settings_done),
                onClick = onDismiss,
                modifier = Modifier.fillMaxWidth(),
            )
            Text(
                stringResource(R.string.geo_attribution),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth(),
            )
            Spacer(Modifier.height(22.dp))
        }
    }
}

// LiveResultCard shows a healthy node as it arrives while a test is running.
@Composable
private fun LiveResultCard(item: HealthyResult, modifier: Modifier = Modifier) {
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.large,
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, appColors.hairline),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Surface(shape = RoundedCornerShape(12.dp), color = appColors.successSoft, contentColor = appColors.onSuccessSoft) {
                Box(Modifier.padding(horizontal = 10.dp, vertical = 8.dp), contentAlignment = Alignment.Center) {
                    Text(
                        "${item.latencyMs} ms",
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                    )
                }
            }
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    item.displayName,
                    style = MaterialTheme.typography.titleSmall,
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    "${item.protocol.uppercase()} · ${item.endpoint}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@StringRes
private fun phaseLabel(phase: String): Int = when (phase) {
    "testing" -> R.string.phase_testing
    "canceled" -> R.string.phase_canceled
    "error" -> R.string.phase_error
    "done" -> R.string.phase_done
    else -> R.string.phase_preparing
}

@Composable
internal fun RunningScreen(state: UiState) {
    val view = LocalView.current
    DisposableEffect(Unit) {
        view.keepScreenOn = true
        onDispose { view.keepScreenOn = false }
    }
    val progress = state.progress
    val fractionTarget = if (progress.total > 0) progress.tested.toFloat() / progress.total.toFloat() else 0f
    val fraction by animateFloatAsState(fractionTarget.coerceIn(0f, 1f), animationSpec = tween(600), label = "progress")
    val live = progress.phase == "testing" || progress.phase == "preparing"
    val targetHost = remember(state.targetUrl) {
        state.targetUrl.trim().removePrefix("https://").removePrefix("http://").trimEnd('/')
    }
    val percent = (fraction * 100f).roundToInt()
    val trackColor = appColors.track
    val primaryColor = MaterialTheme.colorScheme.primary
    val accentColor = appColors.accent

    AppScaffold(
        bottomBar = {
            Surface(color = MaterialTheme.colorScheme.background) {
                Box(Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 20.dp, vertical = 8.dp)) {
                    TextButton(
                        onClick = AppState::cancel,
                        enabled = !state.cancelRequested,
                        modifier = Modifier.fillMaxWidth().height(50.dp),
                    ) {
                        if (state.cancelRequested) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(16.dp),
                                strokeWidth = 2.dp,
                                color = MaterialTheme.colorScheme.error,
                            )
                            Spacer(Modifier.width(8.dp))
                        }
                        Text(
                            if (state.cancelRequested) stringResource(R.string.canceling) else stringResource(R.string.cancel_test),
                            style = MaterialTheme.typography.titleSmall,
                            color = MaterialTheme.colorScheme.error,
                        )
                    }
                }
            }
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            ScreenHeader(
                title = stringResource(R.string.running_title),
                subtitle = stringResource(R.string.running_target, targetHost),
                step = 3,
                trailing = {
                    Surface(
                        shape = RoundedCornerShape(10.dp),
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(1.dp, appColors.hairline),
                        contentColor = MaterialTheme.colorScheme.onSurface,
                    ) {
                        Text(
                            formatElapsed(progress.elapsedMs),
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        )
                    }
                },
            )
            Column(Modifier.fillMaxSize().padding(horizontal = 20.dp)) {
                Spacer(Modifier.height(4.dp))
                // Instrument panel: a white card with an animated progress ring
                // whose head carries the coral live accent.
                Surface(
                    shape = MaterialTheme.shapes.extraLarge,
                    color = MaterialTheme.colorScheme.surface,
                    border = BorderStroke(1.dp, appColors.hairline),
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth().padding(vertical = 18.dp, horizontal = 16.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Box(Modifier.size(196.dp), contentAlignment = Alignment.Center) {
                            Canvas(Modifier.fillMaxSize()) {
                                val strokeWidth = 14.dp.toPx()
                                val inset = strokeWidth / 2f
                                val arcSize = Size(size.width - strokeWidth, size.height - strokeWidth)
                                val topLeft = Offset(inset, inset)
                                drawArc(
                                    color = trackColor,
                                    startAngle = -90f,
                                    sweepAngle = 360f,
                                    useCenter = false,
                                    topLeft = topLeft,
                                    size = arcSize,
                                    style = Stroke(width = strokeWidth, cap = StrokeCap.Round),
                                )
                                if (fraction > 0.004f) {
                                    drawArc(
                                        color = primaryColor,
                                        startAngle = -90f,
                                        sweepAngle = 360f * fraction,
                                        useCenter = false,
                                        topLeft = topLeft,
                                        size = arcSize,
                                        style = Stroke(width = strokeWidth, cap = StrokeCap.Round),
                                    )
                                    val angle = Math.toRadians((-90f + 360f * fraction).toDouble())
                                    val radius = arcSize.width / 2f
                                    val headX = size.width / 2f + radius * cos(angle).toFloat()
                                    val headY = size.height / 2f + radius * sin(angle).toFloat()
                                    drawCircle(color = accentColor, radius = strokeWidth * 0.58f, center = Offset(headX, headY))
                                }
                            }
                            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                Text(
                                    "$percent%",
                                    style = MaterialTheme.typography.displayMedium,
                                    fontWeight = FontWeight.Bold,
                                    color = MaterialTheme.colorScheme.onSurface,
                                )
                                Spacer(Modifier.height(2.dp))
                                Text(
                                    stringResource(R.string.tested_of, progress.tested, progress.total),
                                    style = MaterialTheme.typography.labelMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                        Spacer(Modifier.height(10.dp))
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            PulsingRipple(Modifier.size(22.dp), active = live)
                            Spacer(Modifier.width(8.dp))
                            Text(
                                stringResource(phaseLabel(progress.phase)),
                                style = MaterialTheme.typography.titleSmall,
                                color = MaterialTheme.colorScheme.onSurface,
                            )
                        }
                        if (progress.total > 0) {
                            Spacer(Modifier.height(4.dp))
                            Text(
                                stringResource(R.string.healthy_so_far, progress.healthy, progress.tested),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
                Spacer(Modifier.height(12.dp))
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    StatTile(
                        stringResource(R.string.healthy_label),
                        progress.healthy.toString(),
                        Modifier.weight(1f),
                        container = appColors.successSoft,
                        content = appColors.onSuccessSoft,
                        labelColor = appColors.onSuccessSoft,
                    )
                    StatTile(stringResource(R.string.dead_label), progress.dead.toString(), Modifier.weight(1f))
                }
                Spacer(Modifier.height(8.dp))
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    StatTile(
                        stringResource(R.string.flaky_label),
                        progress.flaky.toString(),
                        Modifier.weight(1f),
                        container = appColors.warningSoft,
                        content = appColors.onWarningSoft,
                        labelColor = appColors.onWarningSoft,
                    )
                    StatTile(stringResource(R.string.unreachable_label), progress.unreachable.toString(), Modifier.weight(1f))
                }
                if (progress.coreErrors > 0) {
                    Spacer(Modifier.height(8.dp))
                    Text(
                        stringResource(R.string.core_errors_line, progress.coreErrors),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                progress.warnings.forEach { warning ->
                    Spacer(Modifier.height(8.dp))
                    NoticeCard(stringResource(R.string.warnings_prefix, warning), appColors.warningSoft, appColors.onWarningSoft)
                }
                Spacer(Modifier.height(16.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        stringResource(R.string.live_results_title),
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.onBackground,
                    )
                    if (state.results.isNotEmpty()) {
                        Spacer(Modifier.width(8.dp))
                        Text(
                            state.results.size.toString(),
                            style = MaterialTheme.typography.labelLarge,
                            color = appColors.accent,
                            fontWeight = FontWeight.Bold,
                        )
                    }
                }
                Spacer(Modifier.height(8.dp))
                if (state.results.isEmpty()) {
                    Surface(
                        shape = MaterialTheme.shapes.large,
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(1.dp, appColors.hairline),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            stringResource(R.string.live_empty),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(16.dp),
                            textAlign = TextAlign.Center,
                        )
                    }
                    Spacer(Modifier.weight(1f))
                } else {
                    LazyColumn(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                        contentPadding = PaddingValues(bottom = 8.dp),
                    ) {
                        items(state.results.asReversed(), key = { it.index }) { item ->
                            LiveResultCard(item, Modifier.animateItem())
                        }
                    }
                }
            }
        }
    }
}

