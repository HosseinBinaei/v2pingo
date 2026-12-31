package com.v2pingo.app

import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.ContextCompat
import org.json.JSONArray
import org.json.JSONObject

sealed interface TunnelStatus {
    data object Disconnected : TunnelStatus
    data class Connecting(val label: String) : TunnelStatus
    data class Connected(val label: String) : TunnelStatus
    data class Failed(val message: String) : TunnelStatus
}

// TunnelNode is the server a tunnel belongs to, kept for the dashboard while
// the VPN is connected (and while switching servers).
data class TunnelNode(
    val name: String,
    val protocol: String,
    val host: String,
    val port: Int,
    val endpoint: String,
    val rawLink: String,
    val latencyMs: Long,
)

data class ExitInfo(
    val loading: Boolean = false,
    val ip: String = "",
    val latencyMs: Long = 0,
    val error: String = "",
)

data class TunnelStats(
    val uploadTotal: Long = 0,
    val downloadTotal: Long = 0,
    val uploadSpeed: Long = 0,
    val downloadSpeed: Long = 0,
    val connections: Int = 0,
    val elapsedSeconds: Long = 0,
    val uploadHistory: List<Long> = emptyList(),
    val downloadHistory: List<Long> = emptyList(),
)

// TunnelController is the UI-facing state of the VPN tunnel. The VpnService
// lifecycle lives in TunnelService; both run in the same process and talk
// through this object.
object TunnelController {
    var status by mutableStateOf<TunnelStatus>(TunnelStatus.Disconnected)
        private set
    var node by mutableStateOf<TunnelNode?>(null)
        private set
    var stats by mutableStateOf(TunnelStats())
        private set
    var exit by mutableStateOf(ExitInfo())
        private set

    val isActive: Boolean
        get() = status is TunnelStatus.Connecting || status is TunnelStatus.Connected

    val isConnected: Boolean
        get() = status is TunnelStatus.Connected

    fun connect(context: Context, node: TunnelNode) {
        if (status is TunnelStatus.Connecting) return
        val config = JSONObject()
            .put("rawLink", node.rawLink)
            .put("bootstrapDns", JSONArray(systemDnsServers(context)))
            .toString()
        val meta = JSONObject()
            .put("name", node.name)
            .put("protocol", node.protocol)
            .put("host", node.host)
            .put("port", node.port)
            .put("endpoint", node.endpoint)
            .put("rawLink", node.rawLink)
            .put("latencyMs", node.latencyMs)
            .toString()
        val intent = Intent(context, TunnelService::class.java)
            .setAction(TunnelService.ACTION_CONNECT)
            .putExtra(TunnelService.EXTRA_CONFIG, config)
            .putExtra(TunnelService.EXTRA_NODE, meta)
        try {
            ContextCompat.startForegroundService(context, intent)
        } catch (e: Exception) {
            status = TunnelStatus.Failed(e.message ?: "could not start VPN service")
        }
    }

    fun disconnect(context: Context) {
        when (status) {
            is TunnelStatus.Connecting, is TunnelStatus.Connected, is TunnelStatus.Failed -> {
                val intent = Intent(context, TunnelService::class.java).setAction(TunnelService.ACTION_DISCONNECT)
                try {
                    context.startService(intent)
                } catch (e: Exception) {
                    context.stopService(Intent(context, TunnelService::class.java))
                    onDisconnected()
                }
            }
            TunnelStatus.Disconnected -> Unit
        }
    }

    // refreshExit asks the running service to repeat the exit-IP check through
    // the proxy outbound (for example after the first check timed out).
    fun refreshExit(context: Context) {
        if (status !is TunnelStatus.Connected) return
        val intent = Intent(context, TunnelService::class.java).setAction(TunnelService.ACTION_CHECK_EXIT)
        try {
            context.startService(intent)
        } catch (e: Exception) {
            // The service is gone; the next connect will run the check again.
        }
    }

    // Service callbacks below; they run on the main thread inside TunnelService.

    internal fun onConnecting(node: TunnelNode?) {
        this.node = node
        stats = TunnelStats()
        exit = ExitInfo()
        status = TunnelStatus.Connecting(node?.name.orEmpty())
    }

    internal fun onConnected(node: TunnelNode?) {
        if (node != null) this.node = node
        status = TunnelStatus.Connected(this.node?.name.orEmpty())
    }

    internal fun onDisconnected() {
        status = TunnelStatus.Disconnected
        node = null
        stats = TunnelStats()
        exit = ExitInfo()
    }

    internal fun onFailed(message: String) {
        status = TunnelStatus.Failed(message)
        node = null
        stats = TunnelStats()
        exit = ExitInfo()
    }

    internal fun updateStats(newStats: TunnelStats) {
        stats = newStats
    }

    internal fun updateExit(newExit: ExitInfo) {
        exit = newExit
    }

    // systemDnsServers reads the resolvers of the real (non-VPN) internet
    // network. Bootstrap DNS resolves the proxy server's own domain, so it
    // must never be pointed at this app's tunnel DNS addresses (that would
    // loop the lookup back into the tunnel and stall domain-based nodes).
    private fun systemDnsServers(context: Context): List<String> {
        return try {
            val connectivity = context.getSystemService(ConnectivityManager::class.java) ?: return emptyList()
            val candidates = mutableListOf<Network>()
            connectivity.activeNetwork?.let { candidates.add(it) }
            @Suppress("DEPRECATION")
            connectivity.allNetworks?.forEach { network ->
                if (!candidates.contains(network)) candidates.add(network)
            }
            val servers = mutableListOf<String>()
            for (network in candidates) {
                val caps = connectivity.getNetworkCapabilities(network) ?: continue
                if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) continue
                if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) continue
                val dns = connectivity.getLinkProperties(network)?.dnsServers?.mapNotNull { it.hostAddress }.orEmpty()
                for (server in dns) {
                    if (server.isNotBlank() && server !in TUNNEL_DNS) servers.add(server)
                }
            }
            servers
        } catch (e: Exception) {
            emptyList()
        }
    }

    private val TUNNEL_DNS = setOf("172.19.0.2", "fdfe:dcba:9876::2")
}
