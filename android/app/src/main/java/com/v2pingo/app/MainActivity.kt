package com.v2pingo.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import com.v2pingo.app.ui.AppRoot
import com.v2pingo.app.ui.V2PingoTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        AppState.init(applicationContext)
        setContent {
            V2PingoTheme {
                AppRoot()
            }
        }
    }
}
