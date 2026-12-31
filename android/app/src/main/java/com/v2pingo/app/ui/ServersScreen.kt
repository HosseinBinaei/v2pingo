package com.v2pingo.app.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.v2pingo.app.AppState
import com.v2pingo.app.HealthyResult
import com.v2pingo.app.R
import com.v2pingo.app.TunnelController
import com.v2pingo.app.UiState

@Composable
fun ServersScreen(
    state: UiState,
    sorted: List<HealthyResult>,
    selected: HealthyResult?,
    onOpenWizard: () -> Unit,
    onOpenSettings: () -> Unit,
    onAddConfig: () -> Unit,
    onConnect: (HealthyResult) -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val tunnelStatus = TunnelController.status
    val connectedNode = TunnelController.node
    val progress = state.progress

    Column(modifier.fillMaxSize().padding(horizontal = 20.dp)) {
        Spacer(Modifier.height(10.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(
                    stringResource(R.string.servers_title),
                    style = MaterialTheme.typography.headlineMedium,
                    color = MaterialTheme.colorScheme.onBackground,
                )
                Text(
                    if (sorted.isEmpty()) stringResource(R.string.servers_subtitle_empty)
                    else stringResource(R.string.servers_subtitle, sorted.size),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                )
            }
            IconButton(onClick = onOpenSettings) {
                Icon(
                    painter = painterResource(R.drawable.ic_settings),
                    contentDescription = stringResource(R.string.settings_title),
                    tint = MaterialTheme.colorScheme.onBackground,
                )
            }
        }
        Spacer(Modifier.height(6.dp))
        TunnelBanner()

        when (progress.phase) {
            "canceled" -> NoticeCard(
                text = stringResource(R.string.run_canceled_note),
                container = appColors.warningSoft,
                content = appColors.onWarningSoft,
                modifier = Modifier.padding(bottom = 8.dp),
            )
            "error" -> NoticeCard(
                text = stringResource(R.string.run_error_prefix, progress.error),
                container = MaterialTheme.colorScheme.errorContainer,
                content = MaterialTheme.colorScheme.onErrorContainer,
                modifier = Modifier.padding(bottom = 8.dp),
            )
        }

        if (sorted.isEmpty()) {
            Column(
                modifier = Modifier.fillMaxWidth().weight(1f),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                Surface(shape = CircleShape, color = MaterialTheme.colorScheme.primaryContainer) {
                    Box(Modifier.size(92.dp), contentAlignment = Alignment.Center) {
                        RippleMark(
                            modifier = Modifier.size(48.dp),
                            color = MaterialTheme.colorScheme.onPrimaryContainer,
                            dotColor = appColors.accent,
                        )
                    }
                }
                Spacer(Modifier.height(18.dp))
                Text(
                    stringResource(R.string.no_servers_title),
                    style = MaterialTheme.typography.titleLarge,
                    color = MaterialTheme.colorScheme.onBackground,
                    textAlign = TextAlign.Center,
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    stringResource(R.string.no_servers_body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.padding(horizontal = 12.dp),
                )
                Spacer(Modifier.height(22.dp))
                PrimaryButton(
                    text = stringResource(R.string.start_testing),
                    onClick = onOpenWizard,
                    modifier = Modifier.fillMaxWidth(),
                    iconRes = R.drawable.ic_refresh,
                )
                Spacer(Modifier.height(24.dp))
            }
        } else {
            Spacer(Modifier.height(4.dp))
            Row(verticalAlignment = Alignment.Bottom) {
                Text(
                    sorted.size.toString(),
                    style = MaterialTheme.typography.displayMedium,
                    color = MaterialTheme.colorScheme.primary,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.width(8.dp))
                Column(Modifier.padding(bottom = 5.dp)) {
                    Text(
                        stringResource(R.string.healthy_nodes_unit),
                        style = MaterialTheme.typography.titleSmall,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                    Text(
                        stringResource(R.string.breakdown_line, progress.tested, progress.dead, progress.flaky, progress.unreachable),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                    )
                }
            }
            if (progress.coreErrors > 0) {
                Spacer(Modifier.height(2.dp))
                Text(
                    stringResource(R.string.core_errors_line, progress.coreErrors),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Spacer(Modifier.height(10.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                PrimaryButton(
                    text = stringResource(R.string.new_test),
                    onClick = onOpenWizard,
                    modifier = Modifier.weight(1f),
                    iconRes = R.drawable.ic_refresh,
                )
                SquareIconButton(
                    iconRes = R.drawable.ic_add,
                    contentDescription = stringResource(R.string.add_new_config),
                    onClick = onAddConfig,
                )
                SquareIconButton(
                    iconRes = R.drawable.ic_copy,
                    contentDescription = stringResource(R.string.copy_links),
                    onClick = { AppState.copyHealthyLinks(context) },
                )
                SquareIconButton(
                    iconRes = R.drawable.ic_share,
                    contentDescription = stringResource(R.string.share_links),
                    onClick = { AppState.shareHealthyLinks(context) },
                )
            }
            Spacer(Modifier.height(14.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    stringResource(R.string.results_list_title),
                    style = MaterialTheme.typography.titleSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    stringResource(R.string.best_latency, sorted.first().latencyMs),
                    style = MaterialTheme.typography.labelMedium,
                    color = appColors.accent,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            Spacer(Modifier.height(8.dp))
            LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                contentPadding = PaddingValues(bottom = 8.dp),
            ) {
                itemsIndexed(sorted, key = { _, item -> item.index }) { _, item ->
                    ServerCard(
                        item = item,
                        geo = rememberGeo(item.host),
                        selected = item.rawLink == selected?.rawLink,
                        tunnelStatus = tunnelStatus,
                        connectedNode = connectedNode,
                        onSelect = { AppState.selectNode(item.rawLink) },
                        onConnect = { onConnect(item) },
                        modifier = Modifier.animateItem(),
                    )
                }
            }
        }
    }
}
