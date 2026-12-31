package com.v2pingo.app.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.v2pingo.app.AppState
import com.v2pingo.app.PreviewType
import com.v2pingo.app.PreviewResult
import com.v2pingo.app.R
import com.v2pingo.app.UiState

// ScanScreen is the single entry point for a scan: it loads the bundled default
// sources (plus the user's own links) automatically, shows how many configs
// each protocol has, and lets the user pick types and start scanning. The
// bundled subscription URLs are never shown.
@Composable
internal fun ScanScreen(state: UiState) {
    var showSettings by rememberSaveable { mutableStateOf(false) }
    var showAddConfig by rememberSaveable { mutableStateOf(false) }
    val preview = state.preview
    val types = preview?.types.orEmpty()
    val selectedCount = types.filter { it.type in state.selectedTypes }.sumOf { it.count }
    val customCount = remember(state.customSourcesText) { state.customSourcesText.lines().count { it.isNotBlank() } }

    AppScaffold(
        bottomBar = {
            FloatingBottomBar {
                PrimaryButton(
                    text = stringResource(R.string.start_test_count, selectedCount),
                    onClick = AppState::start,
                    modifier = Modifier.weight(1f),
                    enabled = preview != null && types.isNotEmpty() && state.selectedTypes.isNotEmpty(),
                    loading = state.busy && preview != null,
                    loadingText = stringResource(R.string.scan_starting),
                )
            }
        },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            ScreenHeader(
                title = stringResource(R.string.scan_title),
                subtitle = when {
                    state.busy -> stringResource(R.string.scan_loading)
                    preview != null -> stringResource(R.string.scan_links_found, preview.totalLinks)
                    else -> stringResource(R.string.scan_loading_hint)
                },
                onBack = AppState::closeScanner,
                trailing = {
                    IconButton(onClick = { AppState.prepareScan(true) }, enabled = !state.busy) {
                        Icon(
                            painter = painterResource(R.drawable.ic_refresh),
                            contentDescription = stringResource(R.string.refresh_sources),
                            tint = if (state.busy) appColors.outlineStrong else MaterialTheme.colorScheme.onBackground,
                        )
                    }
                },
            )
            when {
                state.busy && preview == null -> ScanLoading(Modifier.fillMaxWidth().weight(1f))
                preview == null -> ScanEmpty(
                    notice = state.notice,
                    onAddConfig = { showAddConfig = true },
                    onRetry = { AppState.prepareScan(true) },
                    modifier = Modifier.fillMaxWidth().weight(1f),
                )
                else -> ScanContent(
                    state = state,
                    preview = preview,
                    types = types,
                    customCount = customCount,
                    onAddConfig = { showAddConfig = true },
                    onOpenSettings = { showSettings = true },
                )
            }
        }
    }
    if (showSettings) {
        SettingsSheet(onDismiss = { showSettings = false })
    }
    if (showAddConfig) {
        AddConfigSheet(
            initialText = state.customSourcesText,
            initialIncludeDefaults = state.includeDefaults,
            onDismiss = { showAddConfig = false },
            onSave = { text, includeDefaults ->
                showAddConfig = false
                AppState.setIncludeDefaults(includeDefaults)
                AppState.setCustomSources(text)
                AppState.prepareScan(false)
            },
        )
    }
}

@Composable
private fun ScanLoading(modifier: Modifier = Modifier) {
    Column(
        modifier = modifier,
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Box(contentAlignment = Alignment.Center) {
            CircularProgressIndicator(
                modifier = Modifier.size(58.dp),
                strokeWidth = 4.dp,
                color = MaterialTheme.colorScheme.primary,
            )
            RippleMark(
                modifier = Modifier.size(26.dp),
                color = MaterialTheme.colorScheme.primary,
                dotColor = appColors.accent,
            )
        }
        Spacer(Modifier.height(16.dp))
        Text(
            stringResource(R.string.scan_loading),
            style = MaterialTheme.typography.titleMedium,
            color = MaterialTheme.colorScheme.onSurface,
        )
        Spacer(Modifier.height(6.dp))
        Text(
            stringResource(R.string.scan_loading_hint),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
            modifier = Modifier.padding(horizontal = 24.dp),
        )
    }
}

@Composable
private fun ScanEmpty(
    notice: String?,
    onAddConfig: () -> Unit,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier.padding(horizontal = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        RippleMark(modifier = Modifier.size(56.dp), color = appColors.outlineStrong)
        Spacer(Modifier.height(14.dp))
        if (notice != null) {
            NoticeCard(
                text = notice,
                container = MaterialTheme.colorScheme.errorContainer,
                content = MaterialTheme.colorScheme.onErrorContainer,
                modifier = Modifier.padding(bottom = 10.dp),
            )
        }
        Text(
            stringResource(R.string.no_types_found),
            style = MaterialTheme.typography.titleLarge,
            color = MaterialTheme.colorScheme.onBackground,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(6.dp))
        Text(
            stringResource(R.string.empty_types_body),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(18.dp))
        PrimaryButton(
            text = stringResource(R.string.scan_retry),
            onClick = onRetry,
            modifier = Modifier.fillMaxWidth(),
            iconRes = R.drawable.ic_refresh,
        )
        Spacer(Modifier.height(8.dp))
        SecondaryButton(
            text = stringResource(R.string.add_new_config),
            onClick = onAddConfig,
            modifier = Modifier.fillMaxWidth(),
            iconRes = R.drawable.ic_add,
        )
    }
}

@Composable
private fun ColumnScope.ScanContent(
    state: UiState,
    preview: PreviewResult,
    types: List<PreviewType>,
    customCount: Int,
    onAddConfig: () -> Unit,
    onOpenSettings: () -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 20.dp).weight(1f),
    ) {
        Spacer(Modifier.height(4.dp))
        if (types.isEmpty()) {
            Column(
                modifier = Modifier.fillMaxWidth().weight(1f),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                RippleMark(modifier = Modifier.size(56.dp), color = appColors.outlineStrong)
                Spacer(Modifier.height(14.dp))
                Text(
                    stringResource(R.string.no_types_found),
                    style = MaterialTheme.typography.titleLarge,
                    color = MaterialTheme.colorScheme.onBackground,
                    textAlign = TextAlign.Center,
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    stringResource(R.string.empty_types_body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
                Spacer(Modifier.height(18.dp))
                PrimaryButton(
                    text = stringResource(R.string.add_new_config),
                    onClick = onAddConfig,
                    modifier = Modifier.fillMaxWidth(),
                    iconRes = R.drawable.ic_add,
                )
            }
            SettingsRow(onClick = onOpenSettings)
            Spacer(Modifier.height(4.dp))
            return
        }
        Row(verticalAlignment = Alignment.Bottom) {
            Text(
                preview.totalLinks.toString(),
                style = MaterialTheme.typography.displaySmall,
                color = MaterialTheme.colorScheme.primary,
                fontWeight = FontWeight.Bold,
            )
            Spacer(Modifier.width(8.dp))
            Text(
                stringResource(R.string.types_found_suffix),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(bottom = 5.dp),
            )
        }
        preview.warnings.forEach { warning ->
            Spacer(Modifier.height(8.dp))
            NoticeCard(
                text = stringResource(R.string.warnings_prefix, warning),
                container = appColors.warningSoft,
                content = appColors.onWarningSoft,
            )
        }
        state.notice?.let { notice ->
            Spacer(Modifier.height(8.dp))
            NoticeCard(
                text = notice,
                container = MaterialTheme.colorScheme.errorContainer,
                content = MaterialTheme.colorScheme.onErrorContainer,
            )
        }
        Spacer(Modifier.height(10.dp))
        // Sources card: the bundled defaults are implicit; only the user's own
        // additions are managed (and never the default URLs themselves).
        Surface(
            shape = MaterialTheme.shapes.large,
            color = MaterialTheme.colorScheme.surface,
            border = BorderStroke(1.dp, appColors.hairline),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.fillMaxWidth().padding(start = 12.dp, end = 4.dp, top = 8.dp, bottom = 8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Surface(shape = RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.primaryContainer, contentColor = MaterialTheme.colorScheme.onPrimaryContainer) {
                        Box(Modifier.size(34.dp), contentAlignment = Alignment.Center) {
                            Icon(painterResource(R.drawable.ic_add), contentDescription = null, modifier = Modifier.size(18.dp))
                        }
                    }
                    Spacer(Modifier.width(10.dp))
                    Column(Modifier.weight(1f)) {
                        Text(
                            stringResource(R.string.my_sources_title),
                            style = MaterialTheme.typography.titleSmall,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                        Text(
                            if (customCount > 0) stringResource(R.string.my_sources_count, customCount)
                            else stringResource(R.string.my_sources_empty),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    TextButton(onClick = onAddConfig, modifier = Modifier.height(48.dp)) {
                        Text(
                            if (customCount > 0) stringResource(R.string.my_sources_edit)
                            else stringResource(R.string.add_new_config_short),
                            color = MaterialTheme.colorScheme.primary,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
                if (!state.includeDefaults) {
                    NoticeCard(
                        text = stringResource(R.string.default_off_hint),
                        container = appColors.warningSoft,
                        content = appColors.onWarningSoft,
                        modifier = Modifier.padding(top = 6.dp, end = 8.dp, bottom = 2.dp),
                    )
                }
            }
        }
        Spacer(Modifier.height(8.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                stringResource(R.string.scan_types_title),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.weight(1f),
            )
            TextButton(onClick = AppState::selectAllTypes, contentPadding = PaddingValues(horizontal = 8.dp)) {
                Text(
                    stringResource(R.string.select_all),
                    style = MaterialTheme.typography.labelLarge,
                    color = MaterialTheme.colorScheme.primary,
                )
            }
            TextButton(onClick = AppState::clearTypes, contentPadding = PaddingValues(horizontal = 8.dp)) {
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
        SettingsRow(onClick = onOpenSettings)
        Spacer(Modifier.height(4.dp))
    }
}

@Composable
private fun SettingsRow(onClick: () -> Unit) {
    val shape = RoundedCornerShape(14.dp)
    Surface(
        shape = shape,
        color = Color.Transparent,
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .clickable(role = Role.Button, onClick = onClick),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 6.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(
                painter = painterResource(R.drawable.ic_settings),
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
                painter = painterResource(R.drawable.ic_chevron_right),
                contentDescription = null,
                modifier = Modifier.size(20.dp),
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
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
