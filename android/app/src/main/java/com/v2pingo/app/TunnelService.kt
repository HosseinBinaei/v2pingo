package com.v2pingo.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.VpnService
import android.os.Build
import android.os.SystemClock
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import com.v2pingo.mobile.InterfaceUpdateListener
import com.v2pingo.mobile.Mobile
import com.v2pingo.mobile.Platform
import com.v2pingo.mobile.Tunnel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.net.NetworkInterface
import java.util.Collections
import java.util.concurrent.ConcurrentHashMap

// TunnelService is the VpnService that hosts the TUN interface. It owns the
// Go Tunnel (through the gomobile facade): the Go side calls back into
// ServicePlatform to establish the TUN, protect sockets and watch the default
// network, and this service keeps the tunnel in the foreground with a
// notification carrying a Disconnect action.
//
// All intents are queued into a single actor coroutine so connect, server
// switch and disconnect never race each other.
class TunnelService : VpnService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val commands = Channel<Command>(Channel.UNLIMITED)
    private var tunnel: Tunnel? = null
    private var monitorJob: Job? = null
    private var exitJob: Job? = null

    private sealed interface Command {
        data class Connect(val configJson: String, val node: TunnelNode?) : Command
        data object Disconnect : Command
        data object CheckExit : Command
    }

    override fun onCreate() {
        super.onCreate()
        scope.launch {
            for (command in commands) {
                handleCommand(command)
            }
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_CONNECT -> commands.trySend(
                Command.Connect(
                    intent.getStringExtra(EXTRA_CONFIG).orEmpty(),
                    parseNode(intent.getStringExtra(EXTRA_NODE)),
                )
            )
            ACTION_DISCONNECT -> commands.trySend(Command.Disconnect)
            ACTION_CHECK_EXIT -> commands.trySend(Command.CheckExit)
            else -> commands.trySend(Command.Disconnect)
        }
        return START_NOT_STICKY
    }

    override fun onRevoke() {
        commands.trySend(Command.Disconnect)
        super.onRevoke()
    }

    override fun onDestroy() {
        monitorJob?.cancel()
        exitJob?.cancel()
        monitorJob = null
        exitJob = null
        commands.close()
        val instance = tunnel
        tunnel = null
        if (instance != null) {
            Thread {
                runCatching { instance.stop() }
                runCatching { instance.close() }
            }.start()
        }
        if (TunnelController.status is TunnelStatus.Connected || TunnelController.status is TunnelStatus.Connecting) {
            TunnelController.onDisconnected()
        }
        scope.cancel()
        super.onDestroy()
    }

    private suspend fun handleCommand(command: Command) {
        when (command) {
            is Command.Connect -> startTunnel(command)
            Command.Disconnect -> stopTunnel()
            Command.CheckExit -> if (tunnel != null && TunnelController.status is TunnelStatus.Connected) {
                startExitCheck()
            }
        }
    }

    private suspend fun startTunnel(command: Command.Connect) {
        val node = command.node
        val label = node?.name?.takeIf { it.isNotBlank() } ?: getString(R.string.app_name)
        TunnelController.onConnecting(node)
        startForegroundCompat(getString(R.string.tunnel_connecting_to, label))
        stopMonitor()
        cancelExitCheck()
        // Switching servers: close the previous tunnel before dialing the new node.
        val previous = tunnel
        tunnel = null
        if (previous != null) {
            withContext(Dispatchers.IO) {
                runCatching { previous.stop() }
                runCatching { previous.close() }
            }
        }
        try {
            val created = withContext(Dispatchers.IO) {
                val instance = Mobile.newTunnel(command.configJson, ServicePlatform())
                try {
                    instance.start()
                } catch (e: Exception) {
                    runCatching { instance.close() }
                    throw e
                }
                instance
            }
            tunnel = created
            TunnelController.onConnected(node)
            updateNotification(getString(R.string.tunnel_connected) + " · " + label)
            startMonitor(created)
            startExitCheck()
        } catch (e: Exception) {
            tunnel = null
            TunnelController.onFailed(e.message ?: getString(R.string.error_unknown))
            stopForegroundCompat()
            stopSelf()
        }
    }

    private suspend fun stopTunnel() {
        stopMonitor()
        cancelExitCheck()
        val instance = tunnel
        tunnel = null
        if (instance != null) {
            withContext(Dispatchers.IO) {
                runCatching { instance.stop() }
                runCatching { instance.close() }
            }
        }
        TunnelController.onDisconnected()
        stopForegroundCompat()
        stopSelf()
    }

    // startMonitor polls the Go tunnel once a second and turns the byte totals
    // into live speeds plus a short history for the throughput chart.
    private fun startMonitor(instance: Tunnel) {
        stopMonitor()
        monitorJob = scope.launch {
            var first = true
            var lastUpload = 0L
            var lastDownload = 0L
            var uploadHistory = emptyList<Long>()
            var downloadHistory = emptyList<Long>()
            val startedAt = SystemClock.elapsedRealtime()
            while (isActive) {
                val raw = withContext(Dispatchers.IO) { runCatching { instance.traffic() }.getOrNull() }
                val snapshot = raw?.let { JsonParsing.parseTraffic(it) }
                if (snapshot != null) {
                    val upDelta = if (first) 0L else (snapshot.upload - lastUpload).coerceAtLeast(0L)
                    val downDelta = if (first) 0L else (snapshot.download - lastDownload).coerceAtLeast(0L)
                    first = false
                    lastUpload = snapshot.upload
                    lastDownload = snapshot.download
                    uploadHistory = (uploadHistory + upDelta).takeLast(TRAFFIC_HISTORY)
                    downloadHistory = (downloadHistory + downDelta).takeLast(TRAFFIC_HISTORY)
                    TunnelController.updateStats(
                        TunnelStats(
                            uploadTotal = snapshot.upload,
                            downloadTotal = snapshot.download,
                            uploadSpeed = upDelta,
                            downloadSpeed = downDelta,
                            connections = snapshot.connections,
                            elapsedSeconds = (SystemClock.elapsedRealtime() - startedAt) / 1000L,
                            uploadHistory = uploadHistory,
                            downloadHistory = downloadHistory,
                        )
                    )
                }
                delay(1000)
            }
        }
    }

    private fun stopMonitor() {
        monitorJob?.cancel()
        monitorJob = null
    }

    private fun startExitCheck() {
        cancelExitCheck()
        val instance = tunnel ?: return
        TunnelController.updateExit(ExitInfo(loading = true))
        exitJob = scope.launch {
            val raw = withContext(Dispatchers.IO) { runCatching { instance.checkExit() }.getOrNull() }
            if (tunnel !== instance) return@launch
            val result = raw?.let { JsonParsing.parseExit(it) } ?: ExitResult(error = getString(R.string.exit_check_failed))
            TunnelController.updateExit(
                ExitInfo(
                    loading = false,
                    ip = result.ip,
                    latencyMs = result.latencyMs,
                    error = if (result.ip.isEmpty()) result.error.ifBlank { getString(R.string.exit_check_failed) } else "",
                )
            )
        }
    }

    private fun cancelExitCheck() {
        exitJob?.cancel()
        exitJob = null
    }

    private fun parseNode(raw: String?): TunnelNode? {
        if (raw.isNullOrBlank()) return null
        return try {
            val o = JSONObject(raw)
            TunnelNode(
                name = o.optString("name"),
                protocol = o.optString("protocol"),
                host = o.optString("host"),
                port = o.optInt("port"),
                endpoint = o.optString("endpoint"),
                rawLink = o.optString("rawLink"),
                latencyMs = o.optLong("latencyMs"),
            )
        } catch (e: Exception) {
            null
        }
    }

    private fun startForegroundCompat(text: String) {
        val manager = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            manager.createNotificationChannel(
                NotificationChannel(CHANNEL_ID, getString(R.string.tunnel_channel_name), NotificationManager.IMPORTANCE_LOW)
            )
        }
        val type = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            ServiceInfo.FOREGROUND_SERVICE_TYPE_SYSTEM_EXEMPTED
        } else {
            0
        }
        ServiceCompat.startForeground(this, NOTIFICATION_ID, buildNotification(text), type)
    }

    private fun updateNotification(text: String) {
        getSystemService(NotificationManager::class.java).notify(NOTIFICATION_ID, buildNotification(text))
    }

    private fun stopForegroundCompat() {
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
    }

    private fun buildNotification(text: String): Notification {
        val contentIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val disconnectIntent = PendingIntent.getService(
            this,
            2,
            Intent(this, TunnelService::class.java).setAction(ACTION_DISCONNECT),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_stat_pingo)
            .setContentTitle(getString(R.string.tunnel_notification_title))
            .setContentText(text)
            .setContentIntent(contentIntent)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .addAction(0, getString(R.string.tunnel_disconnect), disconnectIntent)
            .build()
    }

    // ServicePlatform implements the Go Platform interface on top of this
    // VpnService. The Go side calls these methods from its own goroutines.
    private inner class ServicePlatform : Platform {
        private val connectivity = getSystemService(ConnectivityManager::class.java)
        private val callbacks = ConcurrentHashMap<InterfaceUpdateListener, ConnectivityManager.NetworkCallback>()

        override fun openTun(optionsJSON: String): Int {
            val options = JSONObject(optionsJSON)
            val builder = Builder()
            builder.setSession(getString(R.string.app_name))
            builder.setMtu(options.optInt("mtu", 9000))
            addPrefixes(builder, options.optJSONArray("addresses"), addresses = true)
            addPrefixes(builder, options.optJSONArray("routes"), addresses = false)
            options.optJSONArray("dnsServers")?.let { servers ->
                for (i in 0 until servers.length()) {
                    val server = servers.optString(i)
                    if (server.isNotBlank()) builder.addDnsServer(server)
                }
            }
            val includePackages = options.optJSONArray("includePackages")
            if (includePackages == null || includePackages.length() == 0) {
                // Keep this app outside the tunnel so its own traffic (and the
                // tunnel's protected sockets) can never loop back into it.
                runCatching { builder.addDisallowedApplication(packageName) }
                options.optJSONArray("excludePackages")?.let { excluded ->
                    for (i in 0 until excluded.length()) {
                        val other = excluded.optString(i)
                        if (other.isNotBlank() && other != packageName) {
                            runCatching { builder.addDisallowedApplication(other) }
                        }
                    }
                }
            } else {
                for (i in 0 until includePackages.length()) {
                    val allowed = includePackages.optString(i)
                    if (allowed.isNotBlank()) runCatching { builder.addAllowedApplication(allowed) }
                }
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                builder.setMetered(false)
            }
            val descriptor = builder.establish() ?: throw IllegalStateException("VPN permission was not granted")
            return descriptor.detachFd()
        }

        // Sockets created by this app already bypass the tunnel (the app is
        // disallowed above), so a failed protect is logged, not fatal.
        override fun protect(fd: Int) {
            if (!runCatching { this@TunnelService.protect(fd) }.getOrDefault(false)) {
                Log.w(TAG, "VpnService.protect($fd) returned false")
            }
        }

        override fun startDefaultInterfaceMonitor(listener: InterfaceUpdateListener) {
            val callback = object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) = report(listener, network)

                override fun onLost(network: Network) {
                    if (!isVpnNetwork(network)) reportUnderlying(listener)
                }

                override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) =
                    report(listener, network, capabilities)

                override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) =
                    report(listener, network)
            }
            callbacks[listener] = callback
            try {
                connectivity.registerDefaultNetworkCallback(callback)
            } catch (e: Exception) {
                Log.w(TAG, "registerDefaultNetworkCallback failed", e)
            }
            // Report the current underlying network right away so sing-box has
            // interfaces before the tunnel is up. Callbacks may report the VPN
            // network itself, which must never become the default interface.
            reportUnderlying(listener)
        }

        override fun closeDefaultInterfaceMonitor(listener: InterfaceUpdateListener) {
            callbacks.remove(listener)?.let { callback ->
                runCatching { connectivity.unregisterNetworkCallback(callback) }
            }
        }

        override fun getInterfaces(): String {
            val active = runCatching { connectivity.activeNetwork }.getOrNull()
            val linkProperties = active?.let { runCatching { connectivity.getLinkProperties(it) }.getOrNull() }
            val capabilities = active?.let { runCatching { connectivity.getNetworkCapabilities(it) }.getOrNull() }
            val defaultName = linkProperties?.interfaceName
            val defaultDns = linkProperties?.dnsServers?.mapNotNull { it.hostAddress }.orEmpty()
            val defaultGateways = linkProperties?.routes
                ?.filter { it.isDefaultRoute }
                ?.mapNotNull { it.gateway?.hostAddress }
                .orEmpty()
            val defaultType = interfaceType(capabilities)
            val metered = capabilities != null && !capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
            val result = JSONArray()
            val all = runCatching { Collections.list(NetworkInterface.getNetworkInterfaces()) }.getOrNull().orEmpty()
            for (networkInterface in all) {
                val addresses = JSONArray()
                for (interfaceAddress in networkInterface.interfaceAddresses) {
                    val address = interfaceAddress.address?.hostAddress ?: continue
                    addresses.put("$address/${interfaceAddress.networkPrefixLength}")
                }
                val flags = (if (networkInterface.isUp) 1 else 0) or
                    (if (networkInterface.isLoopback) 4 else 0) or
                    (if (networkInterface.isPointToPoint) 8 else 0) or
                    (if (networkInterface.supportsMulticast()) 16 else 0)
                val isDefault = networkInterface.name == defaultName
                val item = JSONObject()
                    .put("name", networkInterface.name)
                    .put("index", networkInterface.index)
                    .put("mtu", runCatching { networkInterface.mtu }.getOrDefault(1500))
                    .put("addresses", addresses)
                    .put("flags", flags)
                    .put("type", if (isDefault) defaultType else 3)
                    .put("dns", JSONArray(if (isDefault) defaultDns else emptyList<String>()))
                    .put("gateway", JSONArray(if (isDefault) defaultGateways else emptyList<String>()))
                    .put("metered", isDefault && metered)
                result.put(item)
            }
            return result.toString()
        }

        private fun interfaceType(capabilities: NetworkCapabilities?): Int = when {
            capabilities == null -> 3
            capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> 0
            capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> 1
            capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> 2
            else -> 3
        }

        private fun addPrefixes(builder: Builder, array: JSONArray?, addresses: Boolean) {
            if (array == null) return
            for (i in 0 until array.length()) {
                val value = array.optString(i)
                val slash = value.indexOf('/')
                if (slash <= 0) continue
                val address = value.substring(0, slash)
                val prefix = value.substring(slash + 1).toIntOrNull() ?: continue
                if (addresses) builder.addAddress(address, prefix) else builder.addRoute(address, prefix)
            }
        }

        private fun isVpnNetwork(network: Network): Boolean {
            val caps = runCatching { connectivity.getNetworkCapabilities(network) }.getOrNull() ?: return false
            return caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
        }

        // reportUnderlying finds the network the VPN runs on: the active network
        // unless it is the VPN itself, else an internet-capable non-VPN network.
        private fun reportUnderlying(listener: InterfaceUpdateListener) {
            try {
                var best: Network? = null
                var bestCaps: NetworkCapabilities? = null
                val active = runCatching { connectivity.activeNetwork }.getOrNull()
                if (active != null) {
                    val caps = runCatching { connectivity.getNetworkCapabilities(active) }.getOrNull()
                    if (caps != null && !caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) {
                        best = active
                        bestCaps = caps
                    }
                }
                if (best == null) {
                    val all = runCatching { connectivity.allNetworks }.getOrNull().orEmpty()
                    for (network in all) {
                        val caps = runCatching { connectivity.getNetworkCapabilities(network) }.getOrNull() ?: continue
                        if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) continue
                        if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) continue
                        if (best == null || caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                            best = network
                            bestCaps = caps
                        }
                        if (caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) break
                    }
                }
                if (best == null) {
                    listener.updateDefaultInterface("", -1, false, false)
                } else {
                    report(listener, best, bestCaps)
                }
            } catch (e: Exception) {
                Log.w(TAG, "report underlying network failed", e)
            }
        }

        private fun report(listener: InterfaceUpdateListener, network: Network, capabilities: NetworkCapabilities? = null) {
            try {
                val caps = capabilities ?: runCatching { connectivity.getNetworkCapabilities(network) }.getOrNull() ?: return
                if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) {
                    // Never report the tunnel itself as the default network: its
                    // interface is excluded from outbound dialing, which would
                    // leave the dialer with no interface at all.
                    reportUnderlying(listener)
                    return
                }
                val linkProperties = connectivity.getLinkProperties(network) ?: return
                val name = linkProperties.interfaceName ?: return
                val index = runCatching { NetworkInterface.getByName(name)?.index ?: -1 }.getOrDefault(-1)
                if (index < 0) {
                    listener.updateDefaultInterface("", -1, false, false)
                    return
                }
                val expensive = !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
                val constrained = !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_RESTRICTED)
                listener.updateDefaultInterface(name, index, expensive, constrained)
            } catch (e: Exception) {
                // A vanishing network is not fatal; the next callback reports the new state.
                Log.w(TAG, "report default interface failed", e)
            }
        }
    }

    companion object {
        private const val TAG = "v2pingoTunnel"
        private const val TRAFFIC_HISTORY = 36
        const val ACTION_CONNECT = "com.v2pingo.app.action.TUNNEL_CONNECT"
        const val ACTION_DISCONNECT = "com.v2pingo.app.action.TUNNEL_DISCONNECT"
        const val ACTION_CHECK_EXIT = "com.v2pingo.app.action.TUNNEL_CHECK_EXIT"
        const val EXTRA_CONFIG = "config"
        const val EXTRA_NODE = "node"
        private const val CHANNEL_ID = "tunnel"
        private const val NOTIFICATION_ID = 2
    }
}
