package io.getstream.agents.android.defaultui

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.DarkMode
import androidx.compose.material.icons.outlined.LightMode
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import io.getstream.agents.android.compose.AgentSessionState
import io.getstream.agents.android.compose.SessionScreen
import io.getstream.agents.android.compose.StreamAITheme
import io.getstream.agents.android.compose.VoiceCaption
import io.getstream.agents.android.compose.VoiceControls
import io.getstream.agents.android.compose.VoicePhase
import io.getstream.agents.android.compose.VoiceScreen
import io.getstream.agents.android.compose.VoiceState
import io.getstream.agents.android.compose.VoiceUIState
import io.getstream.agents.android.compose.rememberAgentSessionState
import io.getstream.agents.android.core.AgentTool
import io.getstream.agents.android.core.SessionOptions
import io.getstream.agents.android.core.StreamAgents
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        val agents = (application as DefaultApplication).agents
        val liveMode = BuildConfig.STREAM_API_KEY.isNotBlank() && BuildConfig.STREAM_USER_TOKEN.isNotBlank()

        setContent {
            val systemDark = isSystemInDarkTheme()
            var darkTheme by rememberSaveable { mutableStateOf(systemDark) }

            StreamAITheme(darkTheme = darkTheme) {
                DefaultAgentApp(
                    agents = agents,
                    liveMode = liveMode,
                    darkTheme = darkTheme,
                    onToggleTheme = { darkTheme = !darkTheme },
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun DefaultAgentApp(
    agents: StreamAgents,
    liveMode: Boolean,
    darkTheme: Boolean,
    onToggleTheme: () -> Unit,
) {
    val state = if (liveMode) {
        rememberAgentSessionState(key = "default-ui-live") {
            agents.agent(BuildConfig.STREAM_AGENT_ID).sessions.create(
                SessionOptions(tools = demoTools()),
            )
        }
    } else {
        remember {
            AgentSessionState.preview(
                messages = emptyList(),
                voice = VoiceState.preview(
                    initialState = VoiceUIState(
                        phase = VoicePhase.Speaking,
                        isCallJoined = true,
                        caption = VoiceCaption(
                            text = "Hi! I'm your Stream Agent running in offline preview mode.",
                            isUser = false,
                        ),
                    ),
                    initialAudioLevel = 0.55f,
                ),
                reply = ::demoOfflineReply,
            )
        }
    }
    var inVoice by rememberSaveable { mutableStateOf(false) }

    val leaveVoice = {
        state.voice.hangUp()
        inVoice = false
    }

    if (inVoice) {
        BackHandler(onBack = leaveVoice)
        VoiceScreen(
            state = state.voice,
            autoStart = true,
            topBar = {
                TopAppBar(
                    title = { Text("Voice") },
                    actions = {
                        IconButton(onClick = onToggleTheme) {
                            Icon(
                                imageVector = if (darkTheme) Icons.Outlined.LightMode else Icons.Outlined.DarkMode,
                                contentDescription = "Toggle theme",
                            )
                        }
                        IconButton(onClick = leaveVoice) {
                            Icon(Icons.Outlined.Close, contentDescription = "Back to chat")
                        }
                    },
                )
            },
            controls = { ui, onStart ->
                VoiceControls(
                    ui = ui,
                    onStart = onStart,
                    onToggleMute = state.voice::toggleMute,
                    onHangUp = leaveVoice,
                )
            },
        )
    } else {
        SessionScreen(
            state = state,
            suggestions = listOf(
                "What's the weather in Amsterdam?",
                "Derive the quadratic formula in LaTeX",
                "Search my portfolio projects",
                "Compare REST vs GraphQL in a table",
            ),
            topBar = {
                TopAppBar(
                    title = { Text("Stream Agent") },
                    actions = {
                        IconButton(onClick = onToggleTheme) {
                            Icon(
                                imageVector = if (darkTheme) Icons.Outlined.LightMode else Icons.Outlined.DarkMode,
                                contentDescription = "Toggle theme",
                            )
                        }
                        IconButton(onClick = { inVoice = true }) {
                            Icon(Icons.Outlined.Mic, contentDescription = "Voice mode")
                        }
                    },
                )
            },
        )
    }
}

private fun demoOfflineReply(prompt: String): String {
    val lower = prompt.lowercase()
    return when {
        lower.contains("weather") ->
            "In Amsterdam right now it's **16°C** and partly cloudy, with a 18 km/h breeze and 68% humidity."
        lower.contains("quadratic") || lower.contains("latex") ->
            """
            ### Quadratic Formula

            For ${'$'}ax^2 + bx + c = 0${'$'} with ${'$'}a \neq 0${'$'}, completing the square yields:

            ${'$'}${'$'}
            x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}
            ${'$'}${'$'}
            """.trimIndent()
        lower.contains("portfolio") ->
            """
            Here are your top portfolio projects:
            - **LIX AI Assistant** — +42% voice engagement
            - **Pulse Design System** — 3.2x faster UI handoff
            """.trimIndent()
        lower.contains("rest") || lower.contains("graphql") || lower.contains("table") ->
            """
            | Dimension | REST | GraphQL |
            | --- | --- | --- |
            | Endpoints | Multiple resource URLs | Single query endpoint |
            | Payload shape | Fixed by server | Chosen by client |
            | Caching | Native HTTP caching | Normalized client cache |
            """.trimIndent()
        else ->
            "Offline preview reply to \"$prompt\". Add `stream.apiKey` and `stream.userToken` to `local.properties` to connect to your live Stream Agent."
    }
}

private fun demoTools(): List<AgentTool> = listOf(
    AgentTool(
        name = "get_weather",
        description = "Look up the live weather conditions and temperature for a city.",
        displayTitle = "Checking live weather",
        parameters = buildJsonObject {
            put("type", "object")
            putJsonObject("properties") {
                putJsonObject("city") {
                    put("type", "string")
                    put("description", "City name, e.g. Amsterdam or San Francisco")
                }
            }
            putJsonArray("required") { add(JsonPrimitive("city")) }
        },
        run = { args ->
            val city = args["city"]?.jsonPrimitive?.contentOrNull ?: "Amsterdam"
            delay(3_200L)
            """{"city":"$city","temp_c":16,"condition":"Partly cloudy","wind_kph":18,"humidity":68}"""
        },
    ),
    AgentTool(
        name = "search_portfolio",
        description = "Search Hendricks' design portfolio projects, case studies, and metrics.",
        displayTitle = "Searching portfolio projects",
        parameters = buildJsonObject {
            put("type", "object")
            putJsonObject("properties") {
                putJsonObject("query") {
                    put("type", "string")
                    put("description", "Search query for portfolio projects")
                }
            }
            putJsonArray("required") { add(JsonPrimitive("query")) }
        },
        run = { args ->
            val query = args["query"]?.jsonPrimitive?.contentOrNull ?: "all"
            delay(2_400L)
            """{"query":"$query","projects":[{"name":"LIX AI Assistant","impact":"+42% voice engagement"},{"name":"Pulse Design System","impact":"3.2x faster UI handoff"}]}"""
        },
    ),
)
