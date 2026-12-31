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
class TunnelService : VpnService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var tunnel: Tunnel? = null
    private var startJob: Job? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_CONNECT -> handleConnect(
                intent.getStringExtra(EXTRA_CONFIG).orEmpty(),
                intent.getStringExtra(EXTRA_LABEL).orEmpty(),
            )
            ACTION_DISCONNECT -> disconnectAndStop()
            else -> disconnectAndStop()
        }
        return START_NOT_STICKY
    }

    private fun handleConnect(configJson: String, label: String) {
        if (startJob?.isActive == true || tunnel != null) return
        startForegroundCompat(getString(R.string.tunnel_connecting))
        startJob = scope.launch {
            try {
                val created = withContext(Dispatchers.IO) {
                    val instance = Mobile.newTunnel(configJson, ServicePlatform())
                    instance.start()
                    instance
                }
                tunnel = created
                TunnelController.update(TunnelStatus.Connected(label))
                updateNotification(getString(R.string.tunnel_connected) + " · " + label)
            } catch (e: Exception) {
                tunnel = null
                TunnelController.update(TunnelStatus.Failed(e.message ?: getString(R.string.error_unknown)))
                stopForegroundCompat()
                stopSelf()
            }
        }
    }

    private fun disconnectAndStop() {
        val instance = tunnel
        tunnel = null
        startJob?.cancel()
        startJob = null
        TunnelController.update(TunnelStatus.Disconnected)
        scope.launch {
            withContext(Dispatchers.IO) {
                if (instance != null) {
                    runCatching { instance.stop() }
                    runCatching { instance.close() }
                }
            }
            stopForegroundCompat()
            stopSelf()
        }
    }

    override fun onRevoke() {
        disconnectAndStop()
        super.onRevoke()
    }

    override fun onDestroy() {
        val instance = tunnel
        tunnel = null
        if (instance != null) {
            TunnelController.update(TunnelStatus.Disconnected)
            Thread {
                runCatching { instance.stop() }
                runCatching { instance.close() }
            }.start()
        }
        scope.cancel()
        super.onDestroy()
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
            builder.setBlocking(false)
            val descriptor = builder.establish() ?: throw IllegalStateException("VPN permission was not granted")
            return descriptor.detachFd()
        }

        override fun protect(fd: Int) {
            if (!this@TunnelService.protect(fd)) {
                throw IllegalStateException("VpnService.protect failed")
            }
        }

        override fun startDefaultInterfaceMonitor(listener: InterfaceUpdateListener) {
            val callback = object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) = report(listener, network)

                override fun onLost(network: Network) {
                    listener.updateDefaultInterface("", -1, false, false)
                }

                override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) =
                    report(listener, network, capabilities)

                override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) =
                    report(listener, network)
            }
            callbacks[listener] = callback
            connectivity.registerDefaultNetworkCallback(callback)
            connectivity.activeNetwork?.let { report(listener, it) }
        }

        override fun closeDefaultInterfaceMonitor(listener: InterfaceUpdateListener) {
            callbacks.remove(listener)?.let { callback ->
                runCatching { connectivity.unregisterNetworkCallback(callback) }
            }
        }

        override fun getInterfaces(): String {
            val active = connectivity.activeNetwork
            val linkProperties = active?.let { connectivity.getLinkProperties(it) }
            val capabilities = active?.let { connectivity.getNetworkCapabilities(it) }
            val defaultName = linkProperties?.interfaceName
            val defaultDns = linkProperties?.dnsServers?.mapNotNull { it.hostAddress }.orEmpty()
            val defaultGateways = linkProperties?.routes
                ?.filter { it.isDefaultRoute }
                ?.mapNotNull { it.gateway?.hostAddress }
                .orEmpty()
            val defaultType = when {
                capabilities == null -> 3
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> 0
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> 1
                capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> 2
                else -> 3
            }
            val metered = capabilities != null && !capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
            val result = JSONArray()
            for (networkInterface in Collections.list(NetworkInterface.getNetworkInterfaces())) {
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
                result.put(
                    JSONObject()
                        .put("name", networkInterface.name)
                        .put("index", networkInterface.index)
                        .put("mtu", networkInterface.mtu)
                        .put("addresses", addresses)
                        .put("flags", flags)
                        .put("type", if (isDefault) defaultType else 3)
                        .put("dns", JSONArray(if (isDefault) defaultDns else emptyList<String>()))
                        .put("gateway", JSONArray(if (isDefault) defaultGateways else emptyList<String>()))
                        .put("metered", isDefault && metered)
                )
            }
            return result.toString()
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

        private fun report(listener: InterfaceUpdateListener, network: Network, capabilities: NetworkCapabilities? = null) {
            try {
                val linkProperties = connectivity.getLinkProperties(network) ?: return
                val name = linkProperties.interfaceName ?: return
                val index = NetworkInterface.getByName(name)?.index ?: -1
                if (index < 0) {
                    listener.updateDefaultInterface("", -1, false, false)
                    return
                }
                val caps = capabilities ?: connectivity.getNetworkCapabilities(network)
                val expensive = caps != null && !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
                val constrained = caps != null && !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_RESTRICTED)
                listener.updateDefaultInterface(name, index, expensive, constrained)
            } catch (e: Exception) {
                // A vanishing network is not fatal; the next callback reports the new state.
            }
        }
    }

    companion object {
        const val ACTION_CONNECT = "com.v2pingo.app.action.TUNNEL_CONNECT"
        const val ACTION_DISCONNECT = "com.v2pingo.app.action.TUNNEL_DISCONNECT"
        const val EXTRA_CONFIG = "config"
        const val EXTRA_LABEL = "label"
        private const val CHANNEL_ID = "tunnel"
        private const val NOTIFICATION_ID = 2
    }
}
