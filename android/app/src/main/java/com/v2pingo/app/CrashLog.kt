package com.v2pingo.app

import android.content.Context
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.io.File
import java.util.Date

// CrashLog records the last uncaught JVM exception so the next launch can show
// a short note about it (and the user can report it) instead of the app
// silently disappearing.
object CrashLog {
    var lastCrash by mutableStateOf<String?>(null)
        private set

    fun install(context: Context) {
        val app = context.applicationContext
        val file = File(app.filesDir, "last_crash.txt")
        runCatching {
            if (file.exists() && file.length() > 0) {
                lastCrash = file.readText().take(6000)
                file.delete()
            }
        }
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, error ->
            runCatching { file.writeText("${Date()} (${thread.name})\n${Log.getStackTraceString(error)}") }
            previous?.uncaughtException(thread, error)
        }
    }

    fun dismiss() {
        lastCrash = null
    }
}
