package com.v2pingo.app.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.v2pingo.app.GeoCache
import com.v2pingo.app.GeoInfo
import com.v2pingo.app.HealthyResult
import com.v2pingo.app.R
import com.v2pingo.app.TunnelNode
import com.v2pingo.app.TunnelStatus

// rememberGeo requests the geo lookup for host once and returns the cached
// result (null until the offline lookup finishes).
@Composable
fun rememberGeo(host: String): GeoInfo? {
    LaunchedEffect(host) { GeoCache.request(host) }
    return GeoCache[host]
}

private fun serverLocation(item: HealthyResult, geo: GeoInfo?): String {
    val location = locationText(geo)
    return if (location.isNotBlank()) location else item.host
}

// ServerCard is one healthy node in the Servers list: flag and country first,
// then the share link's remark, protocol / latency / IP chips, and the connect
// action (or the live state of this node's tunnel).
@Composable
fun ServerCard(
    item: HealthyResult,
    geo: GeoInfo?,
    selected: Boolean,
    tunnelStatus: TunnelStatus,
    connectedNode: TunnelNode?,
    onSelect: () -> Unit,
    onConnect: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val isCurrent = connectedNode?.rawLink == item.rawLink
    val connectingThis = tunnelStatus is TunnelStatus.Connecting && isCurrent
    val connectedThis = tunnelStatus is TunnelStatus.Connected && isCurrent
    val connectingOther = tunnelStatus is TunnelStatus.Connecting && !isCurrent
    val shape = MaterialTheme.shapes.large
    val background by animateColorAsState(
        when {
            connectedThis -> appColors.successSoft.copy(alpha = 0.65f)
            selected -> MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.38f)
            else -> MaterialTheme.colorScheme.surface
        },
        label = "serverCardBg",
    )
    val borderColor by animateColorAsState(
        when {
            connectedThis -> appColors.success.copy(alpha = 0.45f)
            selected -> MaterialTheme.colorScheme.primary.copy(alpha = 0.45f)
            else -> appColors.hairline
        },
        label = "serverCardBorder",
    )
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .clickable(role = Role.RadioButton, onClick = onSelect),
        shape = shape,
        color = background,
        border = BorderStroke(1.dp, borderColor),
    ) {
        Row(
            modifier = Modifier.padding(start = 12.dp, end = 8.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            FlagBadge(info = geo, size = 42.dp)
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        item.displayName,
                        style = MaterialTheme.typography.titleSmall,
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (selected) {
                        Spacer(Modifier.width(5.dp))
                        Icon(
                            painter = painterResource(R.drawable.ic_check),
                            contentDescription = stringResource(R.string.server_selected_desc),
                            tint = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.size(14.dp),
                        )
                    }
                }
                Spacer(Modifier.height(1.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(
                        painter = painterResource(R.drawable.ic_location),
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(12.dp),
                    )
                    Spacer(Modifier.width(3.dp))
                    Text(
                        serverLocation(item, geo),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
                Spacer(Modifier.height(6.dp))
                Row(
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    TagChip(
                        text = item.protocol.uppercase(),
                        container = MaterialTheme.colorScheme.surfaceVariant,
                        content = MaterialTheme.colorScheme.primary,
                        ltr = true,
                    )
                    TagChip(
                        text = "${item.latencyMs} ms",
                        container = appColors.successSoft,
                        content = appColors.onSuccessSoft,
                        ltr = true,
                    )
                    TagChip(
                        text = geo?.ip?.ifBlank { item.host } ?: item.host,
                        container = MaterialTheme.colorScheme.surfaceVariant,
                        content = MaterialTheme.colorScheme.onSurfaceVariant,
                        ltr = true,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
            }
            Spacer(Modifier.width(6.dp))
            when {
                connectedThis -> TagChip(
                    text = stringResource(R.string.status_connected),
                    container = appColors.success,
                    content = MaterialTheme.colorScheme.onPrimary,
                    leadingIconRes = R.drawable.ic_shield,
                )
                connectingThis -> Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(modifier = Modifier.size(22.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.primary)
                }
                else -> IconActionButton(
                    iconRes = R.drawable.ic_power,
                    contentDescription = stringResource(R.string.tunnel_connect_desc, item.displayName),
                    onClick = onConnect,
                    enabled = !connectingOther,
                )
            }
        }
    }
}

// SelectedServerCard is the larger server summary on the Home screen. Tapping
// it opens the Servers tab to pick another node.
@Composable
fun SelectedServerCard(
    item: HealthyResult,
    geo: GeoInfo?,
    connected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val shape = RoundedCornerShape(22.dp)
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .clickable(role = Role.Button, onClick = onClick),
        shape = shape,
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, if (connected) appColors.success.copy(alpha = 0.45f) else appColors.hairline),
    ) {
        Row(
            modifier = Modifier.padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            FlagBadge(info = geo, size = 48.dp)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    item.displayName,
                    style = MaterialTheme.typography.titleMedium,
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(2.dp))
                Text(
                    serverLocation(item, geo),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(8.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically) {
                    TagChip(
                        text = item.protocol.uppercase(),
                        container = MaterialTheme.colorScheme.primaryContainer,
                        content = MaterialTheme.colorScheme.onPrimaryContainer,
                        ltr = true,
                    )
                    TagChip(
                        text = "${item.latencyMs} ms",
                        container = appColors.successSoft,
                        content = appColors.onSuccessSoft,
                        ltr = true,
                    )
                    if (geo?.ip?.isNotBlank() == true) {
                        TagChip(
                            text = geo.ip,
                            container = MaterialTheme.colorScheme.surfaceVariant,
                            content = MaterialTheme.colorScheme.onSurfaceVariant,
                            ltr = true,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                    }
                }
            }
            Spacer(Modifier.width(8.dp))
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                if (connected) {
                    Icon(
                        painter = painterResource(R.drawable.ic_shield),
                        contentDescription = stringResource(R.string.status_connected),
                        tint = appColors.success,
                        modifier = Modifier.size(22.dp),
                    )
                    Spacer(Modifier.height(4.dp))
                    Text(
                        stringResource(R.string.status_connected),
                        style = MaterialTheme.typography.labelSmall,
                        color = appColors.success,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                    )
                } else {
                    Icon(
                        painter = painterResource(R.drawable.ic_chevron_right),
                        contentDescription = stringResource(R.string.change_server),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
        }
    }
}
