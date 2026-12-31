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
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.animateIntAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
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
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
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
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin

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
            (slideInHorizontally(animationSpec = tween(320, easing = FastOutSlowInEasing)) { width -> direction * width / 6 } +
                fadeIn(animationSpec = tween(240, delayMillis = 40))) togetherWith
                (slideOutHorizontally(animationSpec = tween(260, easing = FastOutSlowInEasing)) { width -> -direction * width / 12 } +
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

// FloatingBottomBar lifts the primary action above the list with a soft
// shadow; it is the only elevated surface in the app.
@Composable
private fun FloatingBottomBar(content: @Composable RowScope.() -> Unit) {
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

// ActionChip is the tonal button used inside the sources card ("Default
// configs" and "Paste").
@Composable
private fun ActionChip(
    iconRes: Int,
    text: String,
    container: Color,
    content: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val shape = RoundedCornerShape(14.dp)
    Surface(
        shape = shape,
        color = container,
        contentColor = content,
        modifier = modifier.height(48.dp).clip(shape).clickable(role = Role.Button, onClick = onClick),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(painterResource(iconRes), contentDescription = null, modifier = Modifier.size(16.dp))
            Spacer(Modifier.width(6.dp))
            Text(
                text,
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SetupScreen(state: UiState) {
    var showSettings by rememberSaveable { mutableStateOf(false) }
    val lineCount = remember(state.sourcesText) { state.sourcesText.lines().count { it.isNotBlank() } }
    val context = LocalContext.current
    val hasDefaults = AppState.defaultSourcesText.isNotBlank()

    AppScaffold { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp),
        ) {
            Spacer(Modifier.height(10.dp))
            // Masthead: the ripple mark with its coral dot plus the wordmark.
            Row(verticalAlignment = Alignment.CenterVertically) {
                RippleMark(
                    modifier = Modifier.size(44.dp),
                    color = MaterialTheme.colorScheme.primary,
                    dotColor = appColors.accent,
                )
                Spacer(Modifier.width(10.dp))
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
            Spacer(Modifier.height(22.dp))
            TunnelBanner()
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
            Spacer(Modifier.height(18.dp))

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
                        if (lineCount > 0) {
                            Surface(
                                shape = RoundedCornerShape(8.dp),
                                color = MaterialTheme.colorScheme.surfaceVariant,
                                contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
                            ) {
                                Text(
                                    stringResource(R.string.sources_count, lineCount),
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                                )
                            }
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                    BasicTextField(
                        value = state.sourcesText,
                        onValueChange = AppState::setSources,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 118.dp, max = 210.dp),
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
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (hasDefaults) {
                            ActionChip(
                                iconRes = R.drawable.ic_layers,
                                text = stringResource(R.string.default_configs),
                                container = MaterialTheme.colorScheme.primaryContainer,
                                content = MaterialTheme.colorScheme.onPrimaryContainer,
                                onClick = AppState::applyDefaultSources,
                                modifier = Modifier.weight(1f),
                            )
                        }
                        ActionChip(
                            iconRes = R.drawable.ic_paste,
                            text = stringResource(R.string.paste_button),
                            container = MaterialTheme.colorScheme.surfaceVariant,
                            content = MaterialTheme.colorScheme.primary,
                            onClick = { pasteFromClipboard(context) },
                            modifier = if (hasDefaults) Modifier.weight(1f) else Modifier.fillMaxWidth(),
                        )
                    }
                    Spacer(Modifier.height(10.dp))
                    Text(
                        stringResource(R.string.sources_hint),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            Spacer(Modifier.height(8.dp))

            val settingsShape = RoundedCornerShape(14.dp)
            Surface(
                shape = settingsShape,
                color = Color.Transparent,
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(settingsShape)
                    .clickable(role = Role.Button) { showSettings = true },
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 6.dp, vertical = 12.dp),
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
                        painterResource(R.drawable.ic_chevron_right),
                        contentDescription = null,
                        modifier = Modifier.size(20.dp),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            state.notice?.let { notice ->
                Spacer(Modifier.height(8.dp))
                NoticeCard(notice, MaterialTheme.colorScheme.errorContainer, MaterialTheme.colorScheme.onErrorContainer)
            }
            Spacer(Modifier.height(14.dp))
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
            Spacer(Modifier.height(26.dp))
        }
    }

    if (showSettings) {
        SettingsSheet(onDismiss = { showSettings = false })
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SettingsSheet(onDismiss: () -> Unit) {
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
                        checkedThumbColor = MaterialTheme.colorScheme.onPrimary,
                        checkedTrackColor = MaterialTheme.colorScheme.primary,
                        uncheckedThumbColor = MaterialTheme.colorScheme.surface,
                        uncheckedTrackColor = MaterialTheme.colorScheme.surfaceVariant,
                        uncheckedBorderColor = appColors.outlineStrong,
                    ),
                )
            }
            Spacer(Modifier.height(4.dp))
            PrimaryButton(
                text = stringResource(R.string.settings_done),
                onClick = onDismiss,
                modifier = Modifier.fillMaxWidth(),
            )
            Spacer(Modifier.height(22.dp))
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
            FloatingBottomBar {
                SecondaryButton(
                    text = stringResource(R.string.back),
                    onClick = AppState::backToSetup,
                    modifier = Modifier.weight(1f),
                )
                PrimaryButton(
                    text = stringResource(R.string.start_test_count, selectedCount),
                    onClick = AppState::start,
                    modifier = Modifier.weight(1.5f),
                    enabled = types.isNotEmpty() && state.selectedTypes.isNotEmpty(),
                    loading = state.busy,
                )
            }
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            ScreenHeader(
                title = stringResource(R.string.types_screen_title),
                subtitle = stringResource(R.string.select_hint),
                onBack = AppState::backToSetup,
                step = 2,
            )
            if (types.isEmpty()) {
                Column(
                    modifier = Modifier.fillMaxSize().padding(horizontal = 24.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center,
                ) {
                    RippleMark(Modifier.size(64.dp), color = appColors.outlineStrong)
                    Spacer(Modifier.height(16.dp))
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
                    Spacer(Modifier.height(6.dp))
                    Row(verticalAlignment = Alignment.Bottom) {
                        Text(
                            (preview?.totalLinks ?: 0).toString(),
                            style = MaterialTheme.typography.displaySmall,
                            color = MaterialTheme.colorScheme.primary,
                        )
                        Spacer(Modifier.width(8.dp))
                        Text(
                            stringResource(R.string.types_found_suffix),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(bottom = 5.dp),
                        )
                    }
                    preview?.warnings?.forEach { warning ->
                        Spacer(Modifier.height(8.dp))
                        NoticeCard(stringResource(R.string.warnings_prefix, warning), appColors.warningSoft, appColors.onWarningSoft)
                    }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Spacer(Modifier.weight(1f))
                        TextButton(
                            onClick = AppState::selectAllTypes,
                            contentPadding = PaddingValues(horizontal = 10.dp),
                        ) {
                            Text(
                                stringResource(R.string.select_all),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.primary,
                            )
                        }
                        TextButton(
                            onClick = AppState::clearTypes,
                            contentPadding = PaddingValues(horizontal = 10.dp),
                        ) {
                            Text(
                                stringResource(R.string.select_none),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    Surface(
                        shape = MaterialTheme.shapes.large,
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(1.dp, appColors.hairline),
                        modifier = Modifier.fillMaxWidth().weight(1f),
                    ) {
                        LazyColumn(
                            modifier = Modifier.fillMaxSize().clip(MaterialTheme.shapes.large),
                            contentPadding = PaddingValues(vertical = 4.dp),
                        ) {
                            itemsIndexed(types, key = { _, item -> item.type }) { index, item ->
                                TypeRow(
                                    item = item,
                                    selected = item.type in state.selectedTypes,
                                    modifier = Modifier.animateItem(),
                                )
                                if (index < types.lastIndex) {
                                    HorizontalDivider(color = appColors.hairline, modifier = Modifier.padding(horizontal = 16.dp))
                                }
                            }
                        }
                    }
                    state.notice?.let { notice ->
                        Spacer(Modifier.height(8.dp))
                        NoticeCard(notice, MaterialTheme.colorScheme.errorContainer, MaterialTheme.colorScheme.onErrorContainer)
                    }
                    Spacer(Modifier.height(8.dp))
                }
            }
        }
    }
}

@Composable
private fun TypeRow(item: PreviewType, selected: Boolean, modifier: Modifier = Modifier) {
    val background by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.55f) else Color.Transparent,
        label = "typeRowBg",
    )
    val checkColor by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.primary else Color.Transparent,
        label = "typeCheckColor",
    )
    val borderColor by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.primary else appColors.outlineStrong,
        label = "typeBorder",
    )
    val checkScale by animateFloatAsState(if (selected) 1f else 0.4f, label = "typeCheckScale")
    Row(
        modifier = modifier
            .fillMaxWidth()
            .background(background)
            .toggleable(value = selected, role = Role.Checkbox, onValueChange = { AppState.toggleType(item.type) })
            .padding(horizontal = 16.dp, vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val boxShape = RoundedCornerShape(8.dp)
        Box(
            modifier = Modifier
                .size(24.dp)
                .clip(boxShape)
                .background(checkColor)
                .border(1.5.dp, borderColor, boxShape),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                painter = painterResource(R.drawable.ic_check),
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onPrimary,
                modifier = Modifier.size(15.dp).scale(checkScale),
            )
        }
        Spacer(Modifier.width(12.dp))
        Text(
            item.type.uppercase(),
            style = MaterialTheme.typography.titleMedium,
            letterSpacing = 0.4.sp,
            color = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.weight(1f),
            maxLines = 1,
        )
        Text(
            stringResource(R.string.type_count, item.count),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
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
    val healthyCount by animateIntAsState(targetValue = progress.healthy, animationSpec = tween(600), label = "healthyCount")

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
            FloatingBottomBar {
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
                subtitle = stringResource(R.string.results_subtitle),
                onBack = AppState::newRun,
                step = 3,
            )
            Column(Modifier.fillMaxSize().padding(horizontal = 20.dp)) {
                TunnelBanner()
                when (progress.phase) {
                    "canceled" -> {
                        NoticeCard(
                            stringResource(R.string.run_canceled_note),
                            appColors.warningSoft,
                            appColors.onWarningSoft,
                            Modifier.padding(bottom = 8.dp),
                        )
                    }
                    "error" -> {
                        NoticeCard(
                            stringResource(R.string.run_error_prefix, progress.error),
                            MaterialTheme.colorScheme.errorContainer,
                            MaterialTheme.colorScheme.onErrorContainer,
                            Modifier.padding(bottom = 8.dp),
                        )
                    }
                }
                Spacer(Modifier.height(4.dp))
                Row(verticalAlignment = Alignment.Bottom) {
                    Text(
                        healthyCount.toString(),
                        style = MaterialTheme.typography.displayMedium,
                        color = if (progress.healthy > 0) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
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
                    Spacer(Modifier.height(6.dp))
                    Text(
                        stringResource(R.string.best_latency, sorted.first().latencyMs),
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.SemiBold,
                        color = appColors.accent,
                    )
                    Spacer(Modifier.height(14.dp))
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
                            modifier = Modifier.weight(1.15f),
                            iconRes = R.drawable.ic_copy,
                        )
                        SecondaryButton(
                            text = stringResource(R.string.share_file),
                            onClick = { AppState.shareHealthyLinks(context) },
                            modifier = Modifier.weight(1f),
                            iconRes = R.drawable.ic_share,
                        )
                    }
                    Spacer(Modifier.height(16.dp))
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
                                IconActionButton(
                                    iconRes = R.drawable.ic_power,
                                    contentDescription = stringResource(R.string.tunnel_connect_desc, item.endpoint),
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
            Modifier.padding(bottom = 10.dp),
        )
        is TunnelStatus.Connected -> Surface(
            shape = MaterialTheme.shapes.medium,
            color = appColors.successSoft,
            contentColor = appColors.onSuccessSoft,
            modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
        ) {
            Row(
                modifier = Modifier.padding(start = 12.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RippleMark(Modifier.size(26.dp), color = appColors.onSuccessSoft, dotColor = appColors.accent)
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
        is TunnelStatus.Failed -> NoticeCard(
            stringResource(R.string.tunnel_failed, status.message),
            MaterialTheme.colorScheme.errorContainer,
            MaterialTheme.colorScheme.onErrorContainer,
            Modifier.padding(bottom = 10.dp),
            action = {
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
            },
        )
    }
}
