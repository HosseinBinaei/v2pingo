package com.v2pingo.app

import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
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

// TunnelController is the UI-facing state of the VPN tunnel. The VpnService
// lifecycle lives in TunnelService; both run in the same process and talk
// through this object.
object TunnelController {
    var status by mutableStateOf<TunnelStatus>(TunnelStatus.Disconnected)
        private set

    val isActive: Boolean
        get() = status is TunnelStatus.Connecting || status is TunnelStatus.Connected

    fun connect(context: Context, rawLink: String, label: String) {
        if (isActive) return
        val config = JSONObject()
            .put("rawLink", rawLink)
            .put("bootstrapDns", JSONArray(systemDnsServers(context)))
            .toString()
        status = TunnelStatus.Connecting(label)
        val intent = Intent(context, TunnelService::class.java)
            .setAction(TunnelService.ACTION_CONNECT)
            .putExtra(TunnelService.EXTRA_CONFIG, config)
            .putExtra(TunnelService.EXTRA_LABEL, label)
        ContextCompat.startForegroundService(context, intent)
    }

    fun disconnect(context: Context) {
        when (status) {
            is TunnelStatus.Connecting, is TunnelStatus.Connected -> {
                val intent = Intent(context, TunnelService::class.java).setAction(TunnelService.ACTION_DISCONNECT)
                try {
                    context.startService(intent)
                } catch (e: Exception) {
                    context.stopService(Intent(context, TunnelService::class.java))
                }
            }
            is TunnelStatus.Failed -> status = TunnelStatus.Disconnected
            TunnelStatus.Disconnected -> Unit
        }
    }

    fun dismissFailure() {
        if (status is TunnelStatus.Failed) status = TunnelStatus.Disconnected
    }

    internal fun update(newStatus: TunnelStatus) {
        status = newStatus
    }

    private fun systemDnsServers(context: Context): List<String> {
        return try {
            val connectivity = context.getSystemService(ConnectivityManager::class.java)
            val linkProperties = connectivity?.getLinkProperties(connectivity.activeNetwork)
            linkProperties?.dnsServers?.mapNotNull { it.hostAddress }?.filter { it.isNotBlank() } ?: emptyList()
        } catch (e: Exception) {
            emptyList()
        }
    }
}
