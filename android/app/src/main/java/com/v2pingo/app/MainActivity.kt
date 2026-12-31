package com.v2pingo.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import com.v2pingo.app.ui.AppRoot
import com.v2pingo.app.ui.V2PingoTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        AppState.init(applicationContext)
        setContent {
            V2PingoTheme {
                AppRoot()
            }
        }
    }
}
