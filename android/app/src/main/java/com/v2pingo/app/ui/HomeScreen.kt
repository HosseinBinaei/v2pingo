package com.v2pingo.app.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.v2pingo.app.CrashLog
import com.v2pingo.app.ExitInfo
import com.v2pingo.app.GeoInfo
import com.v2pingo.app.HealthyResult
import com.v2pingo.app.R
import com.v2pingo.app.TunnelController
import com.v2pingo.app.TunnelStats
import com.v2pingo.app.TunnelStatus
import com.v2pingo.app.UiState

private const val CHART_POINTS = 36

@Composable
fun HomeScreen(
    state: UiState,
    sorted: List<HealthyResult>,
    selected: HealthyResult?,
    onOpenServers: () -> Unit,
    onOpenWizard: () -> Unit,
    onAddConfig: () -> Unit,
    onConnect: (HealthyResult) -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val status = TunnelController.status
    val node = TunnelController.node
    val stats = TunnelController.stats
    val exit = TunnelController.exit
    val isConnected = status is TunnelStatus.Connected
    val isConnecting = status is TunnelStatus.Connecting
    val selectedGeo = rememberGeo(selected?.host.orEmpty())

    val onOrbClick: () -> Unit = {
        when {
            isConnected || isConnecting -> TunnelController.disconnect(context)
            selected != null -> onConnect(selected)
            else -> onOpenWizard()
        }
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp),
    ) {
        Spacer(Modifier.height(10.dp))
        HomeHeader(connected = isConnected, connecting = isConnecting)
        CrashLog.lastCrash?.let { crash ->
            Spacer(Modifier.height(8.dp))
            NoticeCard(
                text = stringResource(R.string.crash_notice, crash.lineSequence().drop(1).firstOrNull()?.take(140).orEmpty()),
                container = MaterialTheme.colorScheme.errorContainer,
                content = MaterialTheme.colorScheme.onErrorContainer,
                action = {
                    TextButton(onClick = { CrashLog.dismiss() }, modifier = Modifier.height(48.dp)) {
                        Text(
                            stringResource(R.string.tunnel_dismiss),
                            color = MaterialTheme.colorScheme.onErrorContainer,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                },
            )
        }
        Spacer(Modifier.height(8.dp))
        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
            PowerOrb(status = status, onClick = onOrbClick)
        }
        Spacer(Modifier.height(6.dp))
        val title = when {
            isConnected -> stringResource(R.string.status_connected)
            isConnecting -> stringResource(R.string.tunnel_connecting)
            status is TunnelStatus.Failed -> stringResource(R.string.status_failed)
            else -> stringResource(R.string.status_disconnected)
        }
        Text(
            title,
            style = MaterialTheme.typography.headlineMedium,
            color = if (isConnected) appColors.success else MaterialTheme.colorScheme.onBackground,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(4.dp))
        val subtitle = when {
            isConnecting -> node?.name.orEmpty()
            isConnected -> node?.name.orEmpty()
            status is TunnelStatus.Failed -> stringResource(R.string.tunnel_failed_hint)
            selected != null -> stringResource(R.string.tap_to_connect_hint)
            else -> stringResource(R.string.no_servers_short_hint)
        }
        Text(
            subtitle,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp),
        )
        if (status is TunnelStatus.Failed) {
            Spacer(Modifier.height(10.dp))
            NoticeCard(
                text = stringResource(R.string.tunnel_failed, status.message),
                container = MaterialTheme.colorScheme.errorContainer,
                content = MaterialTheme.colorScheme.onErrorContainer,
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
        Spacer(Modifier.height(18.dp))

        if (selected != null) {
            Text(
                stringResource(R.string.selected_server),
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(start = 4.dp, bottom = 6.dp),
            )
            SelectedServerCard(
                item = selected,
                geo = selectedGeo,
                connected = isConnected && node?.rawLink == selected.rawLink,
                onClick = onOpenServers,
            )
            Spacer(Modifier.height(12.dp))
        } else {
            EmptyServersCard(onOpenWizard)
            Spacer(Modifier.height(12.dp))
        }

        if (isConnected) {
            StatsCard(stats)
            Spacer(Modifier.height(12.dp))
            ExitIpCard(exit = exit, onRetry = { TunnelController.refreshExit(context) })
            Spacer(Modifier.height(12.dp))
            SecondaryButton(
                text = stringResource(R.string.add_new_config),
                onClick = onAddConfig,
                modifier = Modifier.fillMaxWidth(),
                iconRes = R.drawable.ic_add,
            )
            Spacer(Modifier.height(12.dp))
        }

        if (sorted.isNotEmpty()) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                SecondaryButton(
                    text = stringResource(R.string.test_again),
                    onClick = onOpenWizard,
                    modifier = Modifier.weight(1f),
                    iconRes = R.drawable.ic_refresh,
                )
                SecondaryButton(
                    text = stringResource(R.string.all_servers),
                    onClick = onOpenServers,
                    modifier = Modifier.weight(1f),
                    iconRes = R.drawable.ic_layers,
                )
            }
            Spacer(Modifier.height(12.dp))
        }
        Spacer(Modifier.height(16.dp))
    }
}

@Composable
private fun HomeHeader(connected: Boolean, connecting: Boolean) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        RippleMark(
            modifier = Modifier.size(36.dp),
            color = MaterialTheme.colorScheme.primary,
            dotColor = appColors.accent,
        )
        Spacer(Modifier.width(8.dp))
        Column(Modifier.weight(1f)) {
            Text(
                stringResource(R.string.app_name),
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.Bold,
                color = MaterialTheme.colorScheme.onBackground,
            )
            Text(
                stringResource(R.string.tagline),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        StatusPill(connected = connected, connecting = connecting)
    }
}

@Composable
private fun StatusPill(connected: Boolean, connecting: Boolean) {
    val container by animateColorAsState(
        when {
            connected -> appColors.successSoft
            connecting -> appColors.warningSoft
            else -> MaterialTheme.colorScheme.surfaceVariant
        },
        label = "statusPillBg",
    )
    val content by animateColorAsState(
        when {
            connected -> appColors.onSuccessSoft
            connecting -> appColors.onWarningSoft
            else -> MaterialTheme.colorScheme.onSurfaceVariant
        },
        label = "statusPillFg",
    )
    val dot by animateColorAsState(
        when {
            connected -> appColors.success
            connecting -> appColors.warning
            else -> appColors.outlineStrong
        },
        label = "statusPillDot",
    )
    Surface(shape = RoundedCornerShape(50), color = container, contentColor = content) {
        Row(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(6.dp).clip(CircleShape).background(dot))
            Spacer(Modifier.width(6.dp))
            Text(
                stringResource(
                    when {
                        connected -> R.string.status_connected
                        connecting -> R.string.status_connecting
                        else -> R.string.status_disconnected
                    }
                ),
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}

// PowerOrb is the main connect control: a calm outlined button while off, a
// pine gradient orb with a rotating arc while connecting, and a glowing orb
// radiating signal rings while connected.
@Composable
private fun PowerOrb(status: TunnelStatus, onClick: () -> Unit) {
    val connected = status is TunnelStatus.Connected
    val connecting = status is TunnelStatus.Connecting
    val active = connected || connecting
    val primary = MaterialTheme.colorScheme.primary
    val transition = rememberInfiniteTransition(label = "orb")
    val ripple by transition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(tween(durationMillis = 2600, easing = LinearEasing)),
        label = "orbRipple",
    )
    val spin by transition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(tween(durationMillis = 1400, easing = LinearEasing)),
        label = "orbSpin",
    )
    val pulse by transition.animateFloat(
        initialValue = 0.95f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(tween(durationMillis = 1300, easing = FastOutSlowInEasing), repeatMode = RepeatMode.Reverse),
        label = "orbPulse",
    )

    Box(modifier = Modifier.size(268.dp), contentAlignment = Alignment.Center) {
        Canvas(Modifier.fillMaxSize()) {
            val center = Offset(size.width / 2f, size.height / 2f)
            val base = size.minDimension / 2f
            drawCircle(color = primary.copy(alpha = 0.07f), radius = base * 0.97f, center = center, style = Stroke(1.dp.toPx()))
            drawCircle(color = primary.copy(alpha = 0.10f), radius = base * 0.86f, center = center, style = Stroke(1.2.dp.toPx()))
            when {
                connected -> {
                    for (i in 0 until 3) {
                        val phase = (ripple + i / 3f) % 1f
                        val radius = base * (0.58f + 0.40f * phase)
                        drawCircle(
                            color = primary.copy(alpha = 0.30f * (1f - phase)),
                            radius = radius,
                            center = center,
                            style = Stroke(width = 2.2.dp.toPx()),
                        )
                    }
                }
                connecting -> {
                    val radius = base * 0.72f
                    drawArc(
                        color = primary.copy(alpha = 0.65f),
                        startAngle = spin * 360f,
                        sweepAngle = 100f,
                        useCenter = false,
                        topLeft = Offset(center.x - radius, center.y - radius),
                        size = Size(radius * 2f, radius * 2f),
                        style = Stroke(width = 3.dp.toPx(), cap = StrokeCap.Round),
                    )
                    drawCircle(color = primary.copy(alpha = 0.10f), radius = radius, center = center, style = Stroke(1.2.dp.toPx()))
                }
                else -> {
                    drawCircle(color = primary.copy(alpha = 0.12f), radius = base * 0.70f, center = center, style = Stroke(1.5.dp.toPx()))
                }
            }
        }
        val scale = if (connected) pulse else 1f
        val brush = if (active) {
            Brush.radialGradient(listOf(Color(0xFF218C7B), Color(0xFF0A3F37)))
        } else {
            Brush.radialGradient(listOf(Color(0xFFFFFFFF), Color(0xFFEDF2ED)))
        }
        Box(
            modifier = Modifier
                .size(158.dp)
                .graphicsLayer {
                    scaleX = scale
                    scaleY = scale
                }
                .shadow(
                    elevation = if (active) 18.dp else 8.dp,
                    shape = CircleShape,
                    clip = false,
                    ambientColor = primary.copy(alpha = if (connected) 0.5f else 0.2f),
                    spotColor = primary.copy(alpha = if (connected) 0.5f else 0.2f),
                )
                .clip(CircleShape)
                .background(brush)
                .then(if (active) Modifier else Modifier.border(1.5.dp, primary.copy(alpha = 0.30f), CircleShape))
                .clickable(role = Role.Button, onClick = onClick),
            contentAlignment = Alignment.Center,
        ) {
            if (connecting) {
                CircularProgressIndicator(
                    modifier = Modifier.size(44.dp),
                    strokeWidth = 3.dp,
                    color = Color.White,
                )
            } else {
                Icon(
                    painter = painterResource(R.drawable.ic_power),
                    contentDescription = stringResource(if (connected) R.string.tunnel_disconnect else R.string.tunnel_connect),
                    tint = if (active) Color.White else primary,
                    modifier = Modifier.size(58.dp),
                )
            }
        }
    }
}

@Composable
private fun EmptyServersCard(onOpenWizard: () -> Unit) {
    Surface(
        shape = MaterialTheme.shapes.extraLarge,
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, appColors.hairline),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(18.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            RippleMark(modifier = Modifier.size(46.dp), color = MaterialTheme.colorScheme.primary, dotColor = appColors.accent)
            Spacer(Modifier.height(10.dp))
            Text(
                stringResource(R.string.no_servers_title),
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurface,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(4.dp))
            Text(
                stringResource(R.string.no_servers_body),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(14.dp))
            PrimaryButton(
                text = stringResource(R.string.start_testing),
                onClick = onOpenWizard,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
private fun StatsCard(stats: TunnelStats) {
    Surface(
        shape = MaterialTheme.shapes.extraLarge,
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, appColors.hairline),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.fillMaxWidth().padding(16.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(
                        stringResource(R.string.live_traffic_title),
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                    Text(
                        stringResource(R.string.live_traffic_subtitle, stats.connections),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .clip(RoundedCornerShape(10.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant)
                        .padding(horizontal = 8.dp, vertical = 5.dp),
                ) {
                    Icon(
                        painter = painterResource(R.drawable.ic_clock),
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(13.dp),
                    )
                    Spacer(Modifier.width(4.dp))
                    Text(
                        formatElapsedSeconds(stats.elapsedSeconds),
                        style = MaterialTheme.typography.labelMedium.copy(
                            fontWeight = FontWeight.SemiBold,
                            textDirection = TextDirection.Ltr,
                        ),
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                }
            }
            Spacer(Modifier.height(12.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                TrafficMetric(
                    label = stringResource(R.string.download_label),
                    speed = stats.downloadSpeed,
                    total = stats.downloadTotal,
                    color = MaterialTheme.colorScheme.primary,
                    iconRes = R.drawable.ic_download,
                    modifier = Modifier.weight(1f),
                )
                TrafficMetric(
                    label = stringResource(R.string.upload_label),
                    speed = stats.uploadSpeed,
                    total = stats.uploadTotal,
                    color = appColors.accent,
                    iconRes = R.drawable.ic_upload,
                    modifier = Modifier.weight(1f),
                )
            }
            Spacer(Modifier.height(12.dp))
            TrafficChart(
                upload = stats.uploadHistory,
                download = stats.downloadHistory,
                modifier = Modifier.fillMaxWidth().height(76.dp),
            )
            Spacer(Modifier.height(6.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(8.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary))
                Spacer(Modifier.width(5.dp))
                Text(
                    stringResource(R.string.download_label),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.width(12.dp))
                Box(Modifier.size(8.dp).clip(CircleShape).background(appColors.accent))
                Spacer(Modifier.width(5.dp))
                Text(
                    stringResource(R.string.upload_label),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.weight(1f))
                Text(
                    stringResource(R.string.total_traffic_short, formatBytes(stats.uploadTotal + stats.downloadTotal)),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (stats.elapsedSeconds >= 10 && stats.uploadTotal + stats.downloadTotal == 0L) {
                Spacer(Modifier.height(10.dp))
                NoticeCard(
                    text = stringResource(R.string.traffic_idle_hint),
                    container = appColors.warningSoft,
                    content = appColors.onWarningSoft,
                )
            }
        }
    }
}

@Composable
private fun TrafficMetric(
    label: String,
    speed: Long,
    total: Long,
    color: Color,
    iconRes: Int,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(16.dp),
        color = color.copy(alpha = 0.08f),
    ) {
        Column(Modifier.padding(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    modifier = Modifier.size(24.dp).clip(CircleShape).background(color.copy(alpha = 0.16f)),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        painter = painterResource(iconRes),
                        contentDescription = null,
                        tint = color,
                        modifier = Modifier.size(14.dp),
                    )
                }
                Spacer(Modifier.width(6.dp))
                Text(
                    label,
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Spacer(Modifier.height(8.dp))
            Text(
                formatSpeed(speed),
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.Bold,
                color = color,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(2.dp))
            Text(
                stringResource(R.string.total_traffic, formatBytes(total)),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun TrafficChart(
    upload: List<Long>,
    download: List<Long>,
    modifier: Modifier = Modifier,
) {
    val downloadColor = MaterialTheme.colorScheme.primary
    val uploadColor = appColors.accent
    val gridColor = appColors.hairline
    Canvas(modifier) {
        val w = size.width
        val h = size.height
        val verticalPad = 4.dp.toPx()
        val usable = (h - verticalPad * 2f).coerceAtLeast(1f)
        for (i in 0..2) {
            val y = verticalPad + usable * (i / 2f)
            drawLine(
                color = gridColor,
                start = Offset(0f, y),
                end = Offset(w, y),
                strokeWidth = 1.dp.toPx(),
            )
        }
        val downloadPoints = download.takeLast(CHART_POINTS)
        val uploadPoints = upload.takeLast(CHART_POINTS)
        val maxValue = maxOf(
            downloadPoints.maxOrNull() ?: 0L,
            uploadPoints.maxOrNull() ?: 0L,
            1L,
        ).toFloat()
        val stepX = w / (CHART_POINTS - 1).toFloat()

        fun seriesPath(values: List<Long>): Path? {
            if (values.isEmpty()) return null
            val path = Path()
            val startIndex = CHART_POINTS - values.size
            values.forEachIndexed { index, value ->
                val x = (startIndex + index) * stepX
                val y = verticalPad + usable * (1f - value / maxValue)
                if (index == 0) path.moveTo(x, y) else path.lineTo(x, y)
            }
            return path
        }

        fun drawSeries(values: List<Long>, color: Color, fillAlpha: Float) {
            val line = seriesPath(values) ?: return
            val filled = Path().apply {
                addPath(line)
                val lastX = w
                val firstX = (CHART_POINTS - values.size) * stepX
                lineTo(lastX, h)
                lineTo(firstX, h)
                close()
            }
            drawPath(
                path = filled,
                brush = Brush.verticalGradient(
                    colors = listOf(color.copy(alpha = fillAlpha), color.copy(alpha = 0f)),
                    startY = 0f,
                    endY = h,
                ),
            )
            drawPath(
                path = line,
                color = color,
                style = Stroke(width = 2.2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
            )
        }

        drawSeries(downloadPoints, downloadColor, 0.20f)
        drawSeries(uploadPoints, uploadColor, 0.12f)
    }
}

@Composable
private fun ExitIpCard(exit: ExitInfo, onRetry: () -> Unit) {
    val exitGeo = rememberGeo(exit.ip)
    Surface(
        shape = MaterialTheme.shapes.large,
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, appColors.hairline),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier.padding(start = 12.dp, end = 4.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            FlagBadge(info = exitGeo, size = 42.dp)
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    stringResource(R.string.exit_ip_label),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                when {
                    exit.loading -> Row(verticalAlignment = Alignment.CenterVertically) {
                        CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.primary)
                        Spacer(Modifier.width(6.dp))
                        Text(
                            stringResource(R.string.exit_ip_checking),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                    }
                    exit.ip.isNotBlank() -> {
                        Text(
                            exit.ip,
                            style = MaterialTheme.typography.titleMedium.copy(textDirection = TextDirection.Ltr),
                            color = MaterialTheme.colorScheme.onSurface,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        val latencyText = stringResource(R.string.exit_ip_latency, exit.latencyMs)
                        val location = locationText(exitGeo)
                        val isp = exitGeo?.isp.orEmpty()
                        val details = buildList {
                            if (location.isNotBlank()) add(location)
                            if (isp.isNotBlank()) add(isp)
                            add(latencyText)
                        }.joinToString(" · ")
                        Text(
                            details,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    else -> Text(
                        exit.error.ifBlank { stringResource(R.string.exit_check_failed) },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (exit.loading) {
                Spacer(Modifier.width(8.dp))
            } else {
                IconButton(onClick = onRetry, modifier = Modifier.size(48.dp)) {
                    Icon(
                        painter = painterResource(R.drawable.ic_refresh),
                        contentDescription = stringResource(R.string.exit_ip_retry),
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
        }
    }
}
