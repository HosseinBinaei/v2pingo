package com.v2pingo.app.ui

import android.Manifest
import android.app.Activity
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.v2pingo.app.AppState
import com.v2pingo.app.HealthyResult
import com.v2pingo.app.R
import com.v2pingo.app.Screen
import com.v2pingo.app.TunnelController
import com.v2pingo.app.TunnelStatus
import com.v2pingo.app.UiState
import com.v2pingo.app.toTunnelNode

@Composable
fun AppRoot() {
    val state = AppState.state
    val context = LocalContext.current

    // Ask once for the notification permission (Android 13+) so the ongoing
    // progress and VPN notifications are visible.
    val permissionLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    LaunchedEffect(Unit) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            permissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    BackHandler(enabled = state.screen == Screen.SCAN) { AppState.closeScanner() }
    BackHandler(enabled = state.screen == Screen.SERVERS) { AppState.showTab(Screen.HOME) }

    // The scan flow (auto-fetch -> type picker -> running) is a full-screen
    // flow over the two tabs; moving between them slides as a unit.
    val mode = when (state.screen) {
        Screen.SCAN -> 1
        Screen.RUNNING -> 2
        else -> 0
    }
    AnimatedContent(
        targetState = mode,
        contentKey = { it },
        transitionSpec = {
            val forward = targetState > initialState
            val direction = if (forward) 1 else -1
            (slideInHorizontally(animationSpec = tween(320, easing = FastOutSlowInEasing)) { width -> direction * width / 6 } +
                fadeIn(animationSpec = tween(240, delayMillis = 40))) togetherWith
                (slideOutHorizontally(animationSpec = tween(260, easing = FastOutSlowInEasing)) { width -> -direction * width / 12 } +
                    fadeOut(animationSpec = tween(160)))
        },
        label = "screens",
    ) { targetMode ->
        when (targetMode) {
            0 -> MainShell()
            1 -> ScanScreen(state)
            else -> RunningScreen(state)
        }
    }
}

@Composable
private fun MainShell() {
    val state = AppState.state
    val sorted = remember(state.results) { state.results.sortedBy { it.latencyMs } }
    val selected = remember(sorted, state.selectedLink) {
        sorted.firstOrNull { it.rawLink == state.selectedLink } ?: sorted.firstOrNull()
    }
    val connect = rememberVpnConnector()
    var showSettings by rememberSaveable { mutableStateOf(false) }
    var showAddConfig by rememberSaveable { mutableStateOf(false) }
    // Keep the last tab while the scan flow is open so the outgoing shell does
    // not flash the other tab during the transition.
    var lastTab by rememberSaveable { mutableStateOf(Screen.HOME) }
    val currentScreen = state.screen
    val tab = if (currentScreen == Screen.HOME || currentScreen == Screen.SERVERS) currentScreen else lastTab
    LaunchedEffect(currentScreen) {
        if (currentScreen == Screen.HOME || currentScreen == Screen.SERVERS) lastTab = currentScreen
    }

    Scaffold(
        modifier = Modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        contentColor = MaterialTheme.colorScheme.onBackground,
        bottomBar = {
            BottomTabBar(current = tab, healthyCount = sorted.size, onSelect = AppState::showTab)
        },
    ) { padding ->
        AnimatedContent(
            targetState = tab,
            transitionSpec = {
                val direction = if (targetState == Screen.SERVERS) 1 else -1
                (fadeIn(animationSpec = tween(220, delayMillis = 30)) +
                    slideInHorizontally(animationSpec = tween(260, easing = FastOutSlowInEasing)) { width -> width * direction / 10 }) togetherWith
                    (fadeOut(animationSpec = tween(140)) +
                        slideOutHorizontally(animationSpec = tween(220, easing = FastOutSlowInEasing)) { width -> -width * direction / 12 })
            },
            label = "tabs",
            modifier = Modifier.fillMaxSize().padding(padding),
        ) { targetTab ->
            when (targetTab) {
                Screen.SERVERS -> ServersScreen(
                    state = state,
                    sorted = sorted,
                    selected = selected,
                    onOpenWizard = AppState::openScanner,
                    onOpenSettings = { showSettings = true },
                    onAddConfig = { showAddConfig = true },
                    onConnect = connect,
                )
                else -> HomeScreen(
                    state = state,
                    sorted = sorted,
                    selected = selected,
                    onOpenServers = { AppState.showTab(Screen.SERVERS) },
                    onOpenWizard = AppState::openScanner,
                    onAddConfig = { showAddConfig = true },
                    onConnect = connect,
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
                AppState.openScanner()
            },
        )
    }
}

// rememberVpnConnector returns the connect action shared by Home and Servers:
// it selects the node and asks for the system VPN consent once, then hands the
// node to TunnelController.
@Composable
private fun rememberVpnConnector(): (HealthyResult) -> Unit {
    val context = LocalContext.current
    var pending by remember { mutableStateOf<HealthyResult?>(null) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        val target = pending
        pending = null
        if (result.resultCode == Activity.RESULT_OK && target != null) {
            AppState.selectNode(target.rawLink)
            TunnelController.connect(context, target.toTunnelNode())
        }
    }
    return { node ->
        AppState.selectNode(node.rawLink)
        val consent = VpnService.prepare(context)
        if (consent != null) {
            pending = node
            launcher.launch(consent)
        } else {
            TunnelController.connect(context, node.toTunnelNode())
        }
    }
}

@Composable
private fun BottomTabBar(current: Screen, healthyCount: Int, onSelect: (Screen) -> Unit) {
    Surface(color = MaterialTheme.colorScheme.background) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp, vertical = 8.dp)
                .clip(RoundedCornerShape(24.dp))
                .background(MaterialTheme.colorScheme.surface)
                .border(1.dp, appColors.hairline, RoundedCornerShape(24.dp))
                .padding(6.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            TabItem(
                selected = current == Screen.HOME,
                iconRes = R.drawable.ic_home,
                label = stringResource(R.string.tab_home),
                onClick = { onSelect(Screen.HOME) },
                modifier = Modifier.weight(1f),
            )
            TabItem(
                selected = current == Screen.SERVERS,
                iconRes = R.drawable.ic_layers,
                label = stringResource(R.string.tab_servers),
                badge = if (healthyCount > 0) healthyCount.toString() else null,
                onClick = { onSelect(Screen.SERVERS) },
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@Composable
private fun TabItem(
    selected: Boolean,
    iconRes: Int,
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    badge: String? = null,
) {
    val container by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.primary else Color.Transparent,
        label = "tabBg",
    )
    val content by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
        label = "tabFg",
    )
    Row(
        modifier = modifier
            .height(48.dp)
            .clip(RoundedCornerShape(18.dp))
            .background(container)
            .selectable(selected = selected, role = Role.Tab, onClick = onClick)
            .padding(horizontal = 10.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            painter = painterResource(iconRes),
            contentDescription = null,
            tint = content,
            modifier = Modifier.size(18.dp),
        )
        Spacer(Modifier.width(7.dp))
        Text(
            label,
            style = MaterialTheme.typography.titleSmall,
            color = content,
            maxLines = 1,
        )
        if (badge != null) {
            Spacer(Modifier.width(6.dp))
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .background(content.copy(alpha = 0.16f))
                    .padding(horizontal = 5.dp, vertical = 1.dp),
            ) {
                Text(
                    badge,
                    style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Bold),
                    color = content,
                    maxLines = 1,
                )
            }
        }
    }
}

// TunnelBanner shows the VPN state (and the Disconnect action) at the top of
// the Servers tab. It renders nothing while disconnected.
@Composable
fun TunnelBanner() {
    val status = TunnelController.status
    val context = LocalContext.current
    when (status) {
        TunnelStatus.Disconnected -> Unit
        is TunnelStatus.Connecting -> Surface(
            shape = MaterialTheme.shapes.medium,
            color = MaterialTheme.colorScheme.primaryContainer,
            contentColor = MaterialTheme.colorScheme.onPrimaryContainer,
            modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
        ) {
            Row(
                modifier = Modifier.padding(start = 12.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                CircularProgressIndicator(
                    modifier = Modifier.size(16.dp),
                    strokeWidth = 2.dp,
                    color = MaterialTheme.colorScheme.onPrimaryContainer,
                )
                Spacer(Modifier.width(8.dp))
                Text(
                    stringResource(R.string.tunnel_connecting_to, status.label.ifBlank { stringResource(R.string.tunnel_connecting) }),
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.weight(1f),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                TextButton(onClick = { TunnelController.disconnect(context) }, modifier = Modifier.height(48.dp)) {
                    Text(
                        stringResource(R.string.cancel),
                        color = MaterialTheme.colorScheme.onPrimaryContainer,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
        is TunnelStatus.Connected -> Surface(
            shape = MaterialTheme.shapes.medium,
            color = appColors.successSoft,
            contentColor = appColors.onSuccessSoft,
            modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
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
                TextButton(onClick = { TunnelController.disconnect(context) }, modifier = Modifier.height(48.dp)) {
                    Text(
                        stringResource(R.string.tunnel_disconnect),
                        color = appColors.onSuccessSoft,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
        is TunnelStatus.Failed -> NoticeCard(
            text = stringResource(R.string.tunnel_failed, status.message),
            container = MaterialTheme.colorScheme.errorContainer,
            content = MaterialTheme.colorScheme.onErrorContainer,
            modifier = Modifier.padding(bottom = 8.dp),
            action = {
                TextButton(onClick = { TunnelController.disconnect(context) }, modifier = Modifier.height(48.dp)) {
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
