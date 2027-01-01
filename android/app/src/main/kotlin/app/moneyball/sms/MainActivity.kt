package app.moneyball.sms

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color

class MainActivity : ComponentActivity() {
    /** Bumped every time the screen comes back, so the counts and banners are read fresh. */
    private val resumed = mutableIntStateOf(0)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            MaterialTheme(
                colorScheme = lightColorScheme(
                    primary = Color(0xFF5B3DF5), onPrimary = Color.White,
                    secondary = Color(0xFF12A594), tertiary = Color(0xFFE5484D),
                    background = Color(0xFFF7F5FF), surface = Color.White,
                ),
            ) {
                Surface(color = MaterialTheme.colorScheme.background) {
                    var screen by remember { mutableStateOf(Screen.HOME) }
                    var changes by remember { mutableIntStateOf(0) }
                    val key = resumed.intValue * 1000 + changes
                    BackHandler(enabled = screen != Screen.HOME) { screen = Screen.HOME }
                    val onChanged: () -> Unit = { changes++ }
                    when (screen) {
                        Screen.HOME -> HomeScreen(key, onOpen = { screen = it }, onChanged = onChanged)
                        Screen.SETUP -> SetupScreen(onBack = { screen = Screen.HOME }, onChanged = onChanged)
                        Screen.RULES -> RulesScreen(onBack = { screen = Screen.HOME })
                        Screen.SETTINGS -> SettingsScreen(onBack = { screen = Screen.HOME }, onChanged = onChanged)
                    }
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        resumed.intValue++
        val app = applicationContext
        Thread { CatalogSync.refreshIfStale(app) }.start()
    }
}

enum class Screen { HOME, SETUP, RULES, SETTINGS }
