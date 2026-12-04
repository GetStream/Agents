package io.getstream.agents.android.lix

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.tooling.preview.Preview
import io.getstream.agents.android.compose.AudioNote
import io.getstream.agents.android.compose.AgentSessionState
import io.getstream.agents.android.compose.VoicePhase
import io.getstream.agents.android.compose.VoiceState
import io.getstream.agents.android.compose.VoiceUIState
import io.getstream.agents.android.compose.PreviewMessage
import io.getstream.agents.android.compose.VoiceCaption
import io.getstream.agents.android.compose.rememberAgentSessionState
import io.getstream.agents.android.compose.toAttachment
import io.getstream.agents.android.core.AgentTool
import io.getstream.agents.android.core.SessionOptions
import io.getstream.agents.android.core.StreamAgents
import io.getstream.chat.android.ai.compose.conversation.AIMessageRole
import kotlinx.coroutines.delay
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

private enum class LixMode { Welcome, Voice, Chat }

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        val agents = (application as LixApplication).agents
        val liveMode = BuildConfig.STREAM_API_KEY.isNotBlank() && BuildConfig.STREAM_USER_TOKEN.isNotBlank()

        setContent {
            LixTheme {
                LixApp(agents = agents, liveMode = liveMode)
            }
        }
    }
}

@Composable
private fun LixApp(
    agents: StreamAgents,
    liveMode: Boolean,
) {
    var mode by rememberSaveable { mutableStateOf(LixMode.Welcome) }

    val previewVoice = remember {
        VoiceState.preview(
            initialState = VoiceUIState(
                phase = VoicePhase.Speaking,
                isCallJoined = true,
                caption = VoiceCaption(
                    text = "Hey, I'm trying to write something powerful for my portfolio — not too formal, but still confident. Can you help with that?",
                    isUser = true,
                ),
            ),
            initialAudioLevel = 0.62f,
        )
    }

    // One unified AgentSessionState owns BOTH the text conversation AND `.voice`!
    val sessionState = if (liveMode) {
        rememberAgentSessionState(key = "lix-live") {
            agents.agent(BuildConfig.STREAM_AGENT_ID).sessions.create(
                SessionOptions(tools = lixDemoTools()),
            )
        }
    } else {
        remember {
            AgentSessionState.preview(
                messages = emptyList(),
                voice = previewVoice,
                reply = ::lixDemoReply,
            )
        }
    }

    val seededChatState = remember {
        AgentSessionState.preview(
            messages = lixDemoMessages(),
            voice = previewVoice,
            reply = ::lixDemoReply,
        )
    }

    Box(modifier = Modifier.fillMaxSize()) {
        when (mode) {
            LixMode.Welcome -> LixChatScreen(
                state = sessionState,
                onOpenVoice = { mode = LixMode.Voice },
                onMenuClick = { mode = LixMode.Chat },
            )
            LixMode.Voice -> LixVoiceScreen(
                voiceState = sessionState.voice,
                onSwitchToChat = { mode = LixMode.Chat },
                onMenuClick = { mode = LixMode.Welcome },
            )
            LixMode.Chat -> LixChatScreen(
                state = if (liveMode) sessionState else seededChatState,
                onOpenVoice = { mode = LixMode.Voice },
                onMenuClick = { mode = LixMode.Welcome },
            )
        }
    }
}

private fun lixDemoTools(): List<AgentTool> = listOf(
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
            putJsonArray("required") { add(kotlinx.serialization.json.JsonPrimitive("city")) }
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
            putJsonArray("required") { add(kotlinx.serialization.json.JsonPrimitive("query")) }
        },
        run = { args ->
            val query = args["query"]?.jsonPrimitive?.contentOrNull ?: "all"
            delay(2_400L)
            """{"query":"$query","projects":[{"name":"LIX AI Assistant","impact":"+42% voice engagement"},{"name":"Pulse Design System","impact":"3.2x faster UI handoff"}]}"""
        },
    ),
)

private fun lixDemoReply(prompt: String): String {
    val lower = prompt.lowercase()
    return when {
        lower.contains("hello") || lower.contains("hi") || lower.contains("hey") ->
            "Hey Hendricks! I'm LIX — ready to help you brainstorm, draft portfolio copy, summarise docs, or generate visuals. What are we working on?"
        lower.contains("image") || lower.contains("visual") ->
            "I'm preparing a short write-up for these visuals, and I want it to sound confident without feeling overly formal."
        lower.contains("summari") ->
            "Here's the quick takeaway: keep the welcome screen calm, move smoothly between voice and text in one thread, and surface inline media without breaking flow."
        lower.contains("idea") || lower.contains("tagline") ->
            "Here are 3 punchy directions:\n• Design with clarity, ship with momentum.\n• Systems that feel effortless.\n• Interfaces built for real conversations."
        lower.contains("surprise") ->
            "Try opening your portfolio with a 10-second interactive voice prompt where visitors can ask about any case study instead of scrolling a wall of text."
        else ->
            "Got it — \"$prompt\". Right now LIX is running in offline preview mode; add stream.apiKey and stream.userToken in local.properties to connect to your live Stream Agent."
    }
}

private fun lixDemoMessages() = listOf(
    PreviewMessage("a-1", AIMessageRole.Assistant, "How can I help you?"),
    PreviewMessage(
        id = "u-1",
        role = AIMessageRole.User,
        text = "",
        attachments = listOf(AudioNote(durationMs = 5_400L).toAttachment()),
    ),
    PreviewMessage(
        id = "a-2",
        role = AIMessageRole.Assistant,
        text = "I'm preparing a short write-up for these visuals, and I want it to sound confident without feeling overly formal.",
    ),
)

@Preview(showBackground = true, name = "Screen 1 - LIX Welcome")
@Composable
private fun LixWelcomePreview() {
    LixTheme {
        LixChatScreen(
            state = remember { AgentSessionState.preview(messages = emptyList()) },
            onOpenVoice = {},
        )
    }
}

@Preview(showBackground = true, name = "Screen 2 - Speaking to LIX")
@Composable
private fun LixVoicePreview() {
    LixTheme {
        val state = remember { AgentSessionState.preview() }
        LixVoiceScreen(
            voiceState = state.voice,
            onSwitchToChat = {},
        )
    }
}

@Preview(showBackground = true, name = "Screen 3 - LIX Active Chat")
@Composable
private fun LixActiveChatPreview() {
    LixTheme {
        LixChatScreen(
            state = remember { AgentSessionState.preview(messages = lixDemoMessages()) },
            onOpenVoice = {},
        )
    }
}
