package com.v2pingo.app.ui

import android.Manifest
import android.app.Activity
import android.content.ClipboardManager
import android.content.Context
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.StringRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.v2pingo.app.AppState
import com.v2pingo.app.HealthyResult
import com.v2pingo.app.PreviewType
import com.v2pingo.app.R
import com.v2pingo.app.Screen
import com.v2pingo.app.TunnelController
import com.v2pingo.app.TunnelStatus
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

    // The wizard moves forward and back as a unit; the slide direction follows
    // the step order so the motion explains where the user is going.
    AnimatedContent(
        targetState = state,
        contentKey = { it.screen },
        transitionSpec = {
            val forward = targetState.screen.ordinal > initialState.screen.ordinal
            val direction = if (forward) 1 else -1
            (slideInHorizontally(animationSpec = tween(300, easing = FastOutSlowInEasing)) { width -> direction * width / 7 } +
                fadeIn(animationSpec = tween(220, delayMillis = 40))) togetherWith
                (slideOutHorizontally(animationSpec = tween(260, easing = FastOutSlowInEasing)) { width -> -direction * width / 10 } +
                    fadeOut(animationSpec = tween(160)))
        },
        label = "screens",
    ) { snapshot ->
        when (snapshot.screen) {
            Screen.SETUP -> SetupScreen(snapshot)
            Screen.TYPES -> TypesScreen(snapshot)
            Screen.RUNNING -> RunningScreen(snapshot)
            Screen.RESULTS -> ResultsScreen(snapshot)
        }
    }
}

@Composable
private fun AppScaffold(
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

@Composable
private fun BottomBar(content: @Composable RowScope.() -> Unit) {
    Surface(color = MaterialTheme.colorScheme.background) {
        Row(
            modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 20.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
            content = content,
        )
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

@Composable
private fun SourceChip(iconRes: Int, text: String, container: Color, content: Color, onClick: () -> Unit) {
    val shape = RoundedCornerShape(12.dp)
    Surface(
        shape = shape,
        color = container,
        contentColor = content,
        modifier = Modifier.height(48.dp).clip(shape).clickable(role = Role.Button, onClick = onClick),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(painterResource(iconRes), contentDescription = null, modifier = Modifier.size(15.dp))
            Spacer(Modifier.width(6.dp))
            Text(
                text,
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
            )
        }
    }
}

private fun pasteFromClipboard(context: Context) {
    val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    val text = clipboard.primaryClip
        ?.takeIf { it.itemCount > 0 }
        ?.getItemAt(0)
        ?.coerceToText(context)
        ?.toString()
        .orEmpty()
    if (text.isNotBlank()) AppState.appendSources(text)
}

@Composable
private fun SetupScreen(state: UiState) {
    var showAdvanced by rememberSaveable { mutableStateOf(false) }
    val chevronRotation by animateFloatAsState(if (showAdvanced) 180f else 0f, label = "chevron")
    val lineCount = remember(state.sourcesText) { state.sourcesText.lines().count { it.isNotBlank() } }
    val usingDefaults = AppState.defaultSourcesText.isNotBlank() &&
        state.sourcesText.trim() == AppState.defaultSourcesText.trim()
    val context = LocalContext.current

    AppScaffold { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp),
        ) {
            Spacer(Modifier.height(12.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                RippleMark(modifier = Modifier.size(46.dp))
                Spacer(Modifier.width(12.dp))
                Column {
                    Text(
                        stringResource(R.string.app_name),
                        style = MaterialTheme.typography.headlineMedium,
                        fontWeight = FontWeight.Bold,
                        color = MaterialTheme.colorScheme.onBackground,
                    )
                    Text(
                        stringResource(R.string.tagline),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            Spacer(Modifier.height(26.dp))
            Text(
                stringResource(R.string.hero_title),
                style = MaterialTheme.typography.headlineLarge,
                color = MaterialTheme.colorScheme.onBackground,
            )
            Spacer(Modifier.height(8.dp))
            Text(
                stringResource(R.string.hero_body),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.height(12.dp))
            TunnelBanner()
            Spacer(Modifier.height(10.dp))

            Surface(
                shape = MaterialTheme.shapes.extraLarge,
                color = MaterialTheme.colorScheme.surface,
                border = BorderStroke(1.dp, appColors.hairline),
            ) {
                Column(Modifier.fillMaxWidth().padding(16.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            stringResource(R.string.sources_title),
                            style = MaterialTheme.typography.titleSmall,
                            color = MaterialTheme.colorScheme.primary,
                        )
                        Spacer(Modifier.weight(1f))
                        SourceChip(
                            iconRes = R.drawable.ic_paste,
                            text = stringResource(R.string.paste_button),
                            container = MaterialTheme.colorScheme.primaryContainer,
                            content = MaterialTheme.colorScheme.onPrimaryContainer,
                            onClick = { pasteFromClipboard(context) },
                        )
                    }
                    Spacer(Modifier.height(10.dp))
                    BasicTextField(
                        value = state.sourcesText,
                        onValueChange = AppState::setSources,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 124.dp, max = 220.dp),
                        textStyle = MaterialTheme.typography.bodyLarge.copy(color = MaterialTheme.colorScheme.onSurface),
                        cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                        decorationBox = { inner ->
                            if (state.sourcesText.isEmpty()) {
                                Text(
                                    stringResource(R.string.sources_placeholder),
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            inner()
                        },
                    )
                    Spacer(Modifier.height(10.dp))
                    HorizontalDivider(color = appColors.hairline)
                    Spacer(Modifier.height(10.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            stringResource(if (usingDefaults) R.string.sources_default_hint else R.string.sources_hint),
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.weight(1f),
                        )
                        if (lineCount > 0) {
                            Spacer(Modifier.width(8.dp))
                            Text(
                                stringResource(R.string.sources_count, lineCount),
                                style = MaterialTheme.typography.labelMedium,
                                color = MaterialTheme.colorScheme.primary,
                            )
                        }
                    }
                    if (!usingDefaults && AppState.defaultSourcesText.isNotBlank()) {
                        TextButton(
                            onClick = AppState::restoreDefaultSources,
                            contentPadding = PaddingValues(start = 0.dp, end = 8.dp, top = 0.dp, bottom = 0.dp),
                        ) {
                            Icon(painterResource(R.drawable.ic_refresh), contentDescription = null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text(
                                stringResource(R.string.restore_defaults),
                                style = MaterialTheme.typography.labelLarge,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }
            }
            Spacer(Modifier.height(10.dp))

            val toggleShape = RoundedCornerShape(14.dp)
            Surface(
                shape = toggleShape,
                color = Color.Transparent,
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(toggleShape)
                    .clickable(role = Role.Button) { showAdvanced = !showAdvanced },
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 6.dp, vertical = 13.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(
                        painterResource(R.drawable.ic_settings),
                        contentDescription = null,
                        modifier = Modifier.size(19.dp),
                        tint = MaterialTheme.colorScheme.primary,
                    )
                    Spacer(Modifier.width(10.dp))
                    Text(
                        stringResource(R.string.advanced_settings),
                        style = MaterialTheme.typography.titleSmall,
                        color = MaterialTheme.colorScheme.onBackground,
                        modifier = Modifier.weight(1f),
                    )
                    Icon(
                        painterResource(R.drawable.ic_expand_more),
                        contentDescription = null,
                        modifier = Modifier.size(20.dp).rotate(chevronRotation),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            AnimatedVisibility(
                visible = showAdvanced,
                enter = expandVertically(animationSpec = tween(240)) + fadeIn(animationSpec = tween(200)),
                exit = shrinkVertically(animationSpec = tween(200)) + fadeOut(animationSpec = tween(140)),
            ) {
                Surface(
                    shape = MaterialTheme.shapes.large,
                    color = MaterialTheme.colorScheme.surface,
                    border = BorderStroke(1.dp, appColors.hairline),
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth().padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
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
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text(
                                    stringResource(R.string.refresh_label),
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.Medium,
                                    color = MaterialTheme.colorScheme.onSurface,
                                )
                                Text(
                                    stringResource(R.string.refresh_hint),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Spacer(Modifier.width(12.dp))
                            Switch(
                                checked = state.refresh,
                                onCheckedChange = AppState::setRefresh,
                                colors = SwitchDefaults.colors(
                                    checkedThumbColor = appColors.onAccent,
                                    checkedTrackColor = appColors.accent,
                                    uncheckedThumbColor = MaterialTheme.colorScheme.onSurfaceVariant,
                                    uncheckedTrackColor = MaterialTheme.colorScheme.surfaceVariant,
                                    uncheckedBorderColor = appColors.outlineStrong,
                                ),
                            )
                        }
                    }
                }
            }

            state.notice?.let { notice ->
                Spacer(Modifier.height(14.dp))
                NoticeCard(notice, MaterialTheme.colorScheme.errorContainer, MaterialTheme.colorScheme.onErrorContainer)
            }
            Spacer(Modifier.height(20.dp))
            PrimaryButton(
                text = stringResource(R.string.preview_button),
                onClick = AppState::preview,
                modifier = Modifier.fillMaxWidth(),
                loading = state.busy,
                loadingText = stringResource(R.string.preview_loading),
            )
            Spacer(Modifier.height(14.dp))
            Text(
                stringResource(R.string.privacy_note),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth(),
            )
            Spacer(Modifier.height(28.dp))
        }
    }
}

@Composable
private fun TypesScreen(state: UiState) {
    val preview = state.preview
    val types = preview?.types.orEmpty()
    val selectedCount = types.filter { it.type in state.selectedTypes }.sumOf { it.count }

    AppScaffold(
        bottomBar = {
            BottomBar {
                SecondaryButton(
                    text = stringResource(R.string.back),
                    onClick = AppState::backToSetup,
                    modifier = Modifier.weight(1f),
                )
                PrimaryButton(
                    text = if (state.selectedTypes.isEmpty()) {
                        stringResource(R.string.start_test_count, 0)
                    } else {
                        stringResource(R.string.start_test_count, selectedCount)
                    },
                    onClick = AppState::start,
                    modifier = Modifier.weight(1.6f),
                    enabled = types.isNotEmpty() && state.selectedTypes.isNotEmpty(),
                    loading = state.busy,
                )
            }
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            ScreenHeader(
                title = stringResource(R.string.types_screen_title),
                subtitle = stringResource(R.string.step_of, 2, 3),
                onBack = AppState::backToSetup,
            )
            if (types.isEmpty()) {
                Column(
                    modifier = Modifier.fillMaxSize().padding(horizontal = 24.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center,
                ) {
                    RippleMark(Modifier.size(72.dp), color = appColors.outlineStrong)
                    Spacer(Modifier.height(18.dp))
                    Text(
                        stringResource(R.string.no_types_found),
                        style = MaterialTheme.typography.titleLarge,
                        textAlign = TextAlign.Center,
                    )
                    Spacer(Modifier.height(6.dp))
                    Text(
                        stringResource(R.string.empty_types_body),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                    preview?.warnings?.forEach { warning ->
                        Spacer(Modifier.height(10.dp))
                        NoticeCard(stringResource(R.string.warnings_prefix, warning), appColors.warningSoft, appColors.onWarningSoft)
                    }
                    Spacer(Modifier.height(20.dp))
                    PrimaryButton(
                        text = stringResource(R.string.edit_sources),
                        onClick = AppState::backToSetup,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            } else {
                Column(Modifier.fillMaxSize().padding(horizontal = 20.dp)) {
                    Spacer(Modifier.height(8.dp))
                    Row(verticalAlignment = Alignment.Bottom) {
                        Text(
                            (preview?.totalLinks ?: 0).toString(),
                            style = MaterialTheme.typography.displaySmall,
                            color = appColors.accent,
                        )
                        Spacer(Modifier.width(8.dp))
                        Text(
                            stringResource(R.string.types_found_suffix),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(bottom = 5.dp),
                        )
                    }
                    Spacer(Modifier.height(2.dp))
                    Text(
                        stringResource(R.string.select_hint),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    preview?.warnings?.forEach { warning ->
                        Spacer(Modifier.height(8.dp))
                        NoticeCard(stringResource(R.string.warnings_prefix, warning), appColors.warningSoft, appColors.onWarningSoft)
                    }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Spacer(Modifier.weight(1f))
                        TextButton(
                            onClick = AppState::selectAllTypes,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                        ) {
                            Text(
                                stringResource(R.string.select_all),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.primary,
                            )
                        }
                        TextButton(
                            onClick = AppState::clearTypes,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                        ) {
                            Text(
                                stringResource(R.string.select_none),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    LazyColumn(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                        contentPadding = PaddingValues(bottom = 10.dp),
                    ) {
                        items(types, key = { it.type }) { item ->
                            TypeCard(item, item.type in state.selectedTypes, Modifier.animateItem())
                        }
                    }
                    state.notice?.let { notice ->
                        NoticeCard(
                            notice,
                            MaterialTheme.colorScheme.errorContainer,
                            MaterialTheme.colorScheme.onErrorContainer,
                            Modifier.padding(bottom = 4.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun TypeCard(item: PreviewType, selected: Boolean, modifier: Modifier = Modifier) {
    val shape = RoundedCornerShape(18.dp)
    val container by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surface,
        label = "typeContainer",
    )
    val content by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurface,
        label = "typeContent",
    )
    val checkScale by animateFloatAsState(if (selected) 1f else 0.4f, label = "checkScale")
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .toggleable(value = selected, role = Role.Checkbox, onValueChange = { AppState.toggleType(item.type) }),
        shape = shape,
        color = container,
        contentColor = content,
        border = BorderStroke(
            if (selected) 1.5.dp else 1.dp,
            if (selected) MaterialTheme.colorScheme.primary else appColors.hairline,
        ),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier
                    .size(26.dp)
                    .clip(CircleShape)
                    .background(if (selected) MaterialTheme.colorScheme.primary else Color.Transparent)
                    .border(
                        1.5.dp,
                        if (selected) MaterialTheme.colorScheme.primary else appColors.outlineStrong,
                        CircleShape,
                    ),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    painter = painterResource(R.drawable.ic_check),
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onPrimary,
                    modifier = Modifier.size(16.dp).scale(checkScale),
                )
            }
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    item.type.uppercase(),
                    style = MaterialTheme.typography.titleMedium,
                    letterSpacing = 0.4.sp,
                    maxLines = 1,
                )
                Spacer(Modifier.height(1.dp))
                Text(
                    stringResource(R.string.type_count, item.count),
                    style = MaterialTheme.typography.bodySmall,
                    color = if (selected) content else MaterialTheme.colorScheme.onSurfaceVariant,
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
private fun RunningScreen(state: UiState) {
    val view = LocalView.current
    DisposableEffect(Unit) {
        view.keepScreenOn = true
        onDispose { view.keepScreenOn = false }
    }
    val progress = state.progress
    val fractionTarget = if (progress.total > 0) progress.tested.toFloat() / progress.total.toFloat() else 0f
    val fraction by animateFloatAsState(fractionTarget.coerceIn(0f, 1f), animationSpec = tween(450), label = "progress")
    val live = progress.phase == "testing" || progress.phase == "preparing"
    val targetHost = remember(state.targetUrl) {
        state.targetUrl.trim().removePrefix("https://").removePrefix("http://").trimEnd('/')
    }

    AppScaffold(
        bottomBar = {
            BottomBar {
                SecondaryButton(
                    text = if (state.cancelRequested) stringResource(R.string.canceling) else stringResource(R.string.cancel_test),
                    onClick = AppState::cancel,
                    enabled = !state.cancelRequested,
                    modifier = Modifier.fillMaxWidth(),
                    contentColor = MaterialTheme.colorScheme.error,
                )
            }
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            ScreenHeader(
                title = stringResource(R.string.running_title),
                subtitle = stringResource(R.string.running_target, targetHost),
                trailing = {
                    Surface(
                        shape = RoundedCornerShape(12.dp),
                        color = MaterialTheme.colorScheme.surfaceVariant,
                        contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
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
                Spacer(Modifier.height(6.dp))
                // Instrument panel: the run's single focal point, with the live
                // ripple marking that tests are actually in flight.
                Surface(
                    shape = MaterialTheme.shapes.extraLarge,
                    color = appColors.heroCard,
                    contentColor = appColors.onHeroCard,
                ) {
                    Column(Modifier.fillMaxWidth().padding(20.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            PulsingRipple(Modifier.size(34.dp), active = live)
                            Spacer(Modifier.width(10.dp))
                            Text(
                                stringResource(phaseLabel(progress.phase)),
                                style = MaterialTheme.typography.titleSmall,
                                color = appColors.onHeroCard,
                            )
                        }
                        Spacer(Modifier.height(16.dp))
                        Row(verticalAlignment = Alignment.Bottom) {
                            Text(
                                "${(fraction * 100).toInt()}%",
                                style = MaterialTheme.typography.displayLarge,
                                color = appColors.onHeroCard,
                                fontWeight = FontWeight.Bold,
                            )
                            Spacer(Modifier.weight(1f))
                            Column(horizontalAlignment = Alignment.End) {
                                Text(
                                    stringResource(R.string.tested_label),
                                    style = MaterialTheme.typography.labelMedium,
                                    color = appColors.onHeroCardMuted,
                                )
                                Text(
                                    stringResource(R.string.tested_of, progress.tested, progress.total),
                                    style = MaterialTheme.typography.titleMedium,
                                    color = appColors.onHeroCard,
                                )
                            }
                        }
                        Spacer(Modifier.height(14.dp))
                        Box(
                            Modifier
                                .fillMaxWidth()
                                .height(10.dp)
                                .clip(RoundedCornerShape(5.dp))
                                .background(appColors.onHeroCard.copy(alpha = 0.16f)),
                        ) {
                            Box(
                                Modifier
                                    .fillMaxHeight()
                                    .fillMaxWidth(fraction)
                                    .clip(RoundedCornerShape(5.dp))
                                    .background(appColors.accent),
                            )
                        }
                        Spacer(Modifier.height(12.dp))
                        Text(
                            stringResource(R.string.healthy_so_far, progress.healthy, progress.tested),
                            style = MaterialTheme.typography.bodySmall,
                            color = appColors.onHeroCardMuted,
                        )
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
                    Text(stringResource(R.string.live_results_title), style = MaterialTheme.typography.titleMedium)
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
                        color = MaterialTheme.colorScheme.surfaceVariant,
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
                            ResultCard(item, Modifier.animateItem())
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ResultsScreen(state: UiState) {
    val context = LocalContext.current
    val progress = state.progress
    val sorted = remember(state.results) { state.results.sortedBy { it.latencyMs } }

    // Connecting shows the system VPN consent dialog once; after approval the
    // same node is dialed through TunnelService's VpnService.
    var pendingConnect by remember { mutableStateOf<Pair<String, String>?>(null) }
    val vpnConsentLauncher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        val pending = pendingConnect
        pendingConnect = null
        if (result.resultCode == Activity.RESULT_OK && pending != null) {
            TunnelController.connect(context, pending.first, pending.second)
        }
    }
    val requestConnect: (HealthyResult) -> Unit = { node ->
        val label = node.protocol.uppercase() + " · " + node.endpoint
        val consent = VpnService.prepare(context)
        if (consent != null) {
            pendingConnect = node.rawLink to label
            vpnConsentLauncher.launch(consent)
        } else {
            TunnelController.connect(context, node.rawLink, label)
        }
    }

    AppScaffold(
        bottomBar = {
            BottomBar {
                SecondaryButton(
                    text = stringResource(R.string.new_run),
                    onClick = AppState::newRun,
                    modifier = Modifier.fillMaxWidth(),
                    iconRes = R.drawable.ic_refresh,
                )
            }
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            ScreenHeader(
                title = stringResource(R.string.results_title),
                subtitle = stringResource(R.string.step_of, 3, 3),
                onBack = AppState::newRun,
            )
            Column(Modifier.fillMaxSize().padding(horizontal = 20.dp)) {
                TunnelBanner()
                when (progress.phase) {
                    "canceled" -> NoticeCard(
                        stringResource(R.string.run_canceled_note),
                        appColors.warningSoft,
                        appColors.onWarningSoft,
                    )
                    "error" -> NoticeCard(
                        stringResource(R.string.run_error_prefix, progress.error),
                        MaterialTheme.colorScheme.errorContainer,
                        MaterialTheme.colorScheme.onErrorContainer,
                    )
                }
                Spacer(Modifier.height(12.dp))
                Row(verticalAlignment = Alignment.Bottom) {
                    Text(
                        progress.healthy.toString(),
                        style = MaterialTheme.typography.displayMedium,
                        color = if (progress.healthy > 0) appColors.accent else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Spacer(Modifier.width(10.dp))
                    Text(
                        stringResource(R.string.healthy_nodes_unit),
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(bottom = 7.dp),
                    )
                }
                Spacer(Modifier.height(2.dp))
                Text(
                    stringResource(R.string.breakdown_line, progress.tested, progress.dead, progress.flaky, progress.unreachable),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (progress.coreErrors > 0) {
                    Spacer(Modifier.height(2.dp))
                    Text(
                        stringResource(R.string.core_errors_line, progress.coreErrors),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (sorted.isNotEmpty()) {
                    Spacer(Modifier.height(16.dp))
                    PrimaryButton(
                        text = stringResource(R.string.tunnel_connect_best),
                        onClick = { requestConnect(sorted.first()) },
                        modifier = Modifier.fillMaxWidth(),
                        iconRes = R.drawable.ic_power,
                        enabled = !TunnelController.isActive,
                    )
                    Spacer(Modifier.height(8.dp))
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        SecondaryButton(
                            text = stringResource(R.string.copy_links),
                            onClick = { AppState.copyHealthyLinks(context) },
                            modifier = Modifier.weight(1.25f),
                            iconRes = R.drawable.ic_copy,
                        )
                        SecondaryButton(
                            text = stringResource(R.string.share_file),
                            onClick = { AppState.shareHealthyLinks(context) },
                            modifier = Modifier.weight(1f),
                            iconRes = R.drawable.ic_share,
                        )
                    }
                    Spacer(Modifier.height(18.dp))
                    Text(
                        stringResource(R.string.results_list_title) + " (" + sorted.size + ")",
                        style = MaterialTheme.typography.titleSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Spacer(Modifier.height(8.dp))
                    LazyColumn(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                        contentPadding = PaddingValues(bottom = 8.dp),
                    ) {
                        items(sorted, key = { it.index }) { item ->
                            ResultCard(item, Modifier.animateItem(), trailing = {
                                ConnectChip(
                                    onClick = { requestConnect(item) },
                                    enabled = !TunnelController.isActive,
                                )
                            })
                        }
                    }
                } else {
                    Column(
                        modifier = Modifier.fillMaxWidth().weight(1f),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Center,
                    ) {
                        RippleMark(Modifier.size(64.dp), color = appColors.outlineStrong)
                        Spacer(Modifier.height(16.dp))
                        Text(
                            stringResource(R.string.no_healthy_title),
                            style = MaterialTheme.typography.titleLarge,
                            textAlign = TextAlign.Center,
                        )
                        Spacer(Modifier.height(6.dp))
                        Text(
                            stringResource(R.string.no_healthy_body),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textAlign = TextAlign.Center,
                        )
                        Spacer(Modifier.height(20.dp))
                    }
                }
            }
        }
    }
}

// TunnelBanner shows the VPN tunnel state wherever the user can act on it
// (setup and results). It renders nothing while disconnected.
@Composable
private fun TunnelBanner() {
    val status = TunnelController.status
    val context = LocalContext.current
    when (status) {
        TunnelStatus.Disconnected -> Unit
        is TunnelStatus.Connecting -> NoticeCard(
            stringResource(R.string.tunnel_connecting_to, status.label),
            MaterialTheme.colorScheme.primaryContainer,
            MaterialTheme.colorScheme.onPrimaryContainer,
            Modifier.padding(top = 4.dp, bottom = 10.dp),
        )
        is TunnelStatus.Connected -> Surface(
            shape = MaterialTheme.shapes.medium,
            color = appColors.successSoft,
            contentColor = appColors.onSuccessSoft,
            modifier = Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 10.dp),
        ) {
            Row(
                modifier = Modifier.padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RippleMark(Modifier.size(28.dp), color = appColors.success)
                Spacer(Modifier.width(10.dp))
                Column(Modifier.weight(1f)) {
                    Text(stringResource(R.string.tunnel_connected), style = MaterialTheme.typography.titleSmall)
                    Text(
                        status.label,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                TextButton(
                    onClick = { TunnelController.disconnect(context) },
                    modifier = Modifier.height(48.dp),
                ) {
                    Text(
                        stringResource(R.string.tunnel_disconnect),
                        color = appColors.onSuccessSoft,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
        is TunnelStatus.Failed -> Surface(
            shape = MaterialTheme.shapes.medium,
            color = MaterialTheme.colorScheme.errorContainer,
            contentColor = MaterialTheme.colorScheme.onErrorContainer,
            modifier = Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 10.dp),
        ) {
            Row(
                modifier = Modifier.padding(start = 14.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(painterResource(R.drawable.ic_warning), contentDescription = null, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(8.dp))
                Text(
                    stringResource(R.string.tunnel_failed, status.message),
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.weight(1f),
                )
                TextButton(
                    onClick = { TunnelController.dismissFailure() },
                    modifier = Modifier.height(48.dp),
                ) {
                    Text(
                        stringResource(R.string.tunnel_dismiss),
                        color = MaterialTheme.colorScheme.onErrorContainer,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

// ConnectChip is the per-node Connect action on each healthy result row.
@Composable
private fun ConnectChip(onClick: () -> Unit, enabled: Boolean) {
    val shape = RoundedCornerShape(14.dp)
    Surface(
        shape = shape,
        color = if (enabled) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant,
        contentColor = if (enabled) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier
            .height(48.dp)
            .clip(shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                stringResource(R.string.tunnel_connect),
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
            )
        }
    }
}
