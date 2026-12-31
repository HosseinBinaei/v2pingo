package com.v2pingo.app

import android.app.Application

class V2PingoApp : Application() {
    override fun onCreate() {
        super.onCreate()
        CrashLog.install(this)
        AppState.init(this)
    }
}
