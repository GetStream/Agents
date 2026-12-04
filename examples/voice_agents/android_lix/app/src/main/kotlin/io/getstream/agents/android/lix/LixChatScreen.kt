@file:Suppress("MagicNumber")

package io.getstream.agents.android.lix

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.ThumbDown
import androidx.compose.material.icons.outlined.ThumbUp
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Stop
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.zIndex
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.getstream.agents.android.compose.AIAudioNoteBubble
import io.getstream.agents.android.compose.AIMarkdownMessage
import io.getstream.agents.android.compose.AISessionScreen
import io.getstream.agents.android.compose.AISessionState
import io.getstream.agents.android.compose.LocalShowToolCalls
import io.getstream.agents.android.compose.toAudioNote
import io.getstream.chat.android.ai.compose.conversation.AIConversationState
import io.getstream.chat.android.ai.compose.conversation.AIConversationStatus
import io.getstream.chat.android.ai.compose.conversation.AIMessage
import io.getstream.chat.android.ai.compose.ui.component.AIConversationAssistantMessageParams
import io.getstream.chat.android.ai.compose.ui.component.AIConversationReplyActionsParams
import io.getstream.chat.android.ai.compose.ui.component.AIConversationUserMessageParams
import io.getstream.chat.android.ai.compose.ui.component.ChatAiComponentFactory

@Immutable
private data class StarterCard(
    val icon: ImageVector,
    val title: String,
    val subtitle: String,
    val prompt: String,
)

private val LixBubbleShape = RoundedCornerShape(18.dp)
private val LixBubbleBorder = BorderStroke(1.dp, LixColors.SubtleBorder)
private val LixActionRequiredToolStatuses = setOf("awaiting_approval", "awaiting_authorization")

private val LixStarters = listOf(
    StarterCard(
        icon = Icons.Outlined.AutoAwesome,
        title = "Surprise me!",
        subtitle = "Surprise me with a creative idea or story.",
        prompt = "Surprise me with a creative idea for my design portfolio.",
    ),
    StarterCard(
        icon = Icons.Outlined.Image,
        title = "Create image",
        subtitle = "Create an image from your idea or prompt.",
        prompt = "Create three moody lavender visual concepts for my hero section.",
    ),
    StarterCard(
        icon = Icons.Outlined.Description,
        title = "Summarise",
        subtitle = "Summarise a document or text in seconds.",
        prompt = "Summarise the key points of a mobile AI assistant UX.",
    ),
    StarterCard(
        icon = Icons.Outlined.Bolt,
        title = "Generate ideas",
        subtitle = "Brainstorm concepts, names, features.",
        prompt = "Brainstorm 5 punchy taglines for an AI portfolio assistant.",
    ),
)

/**
 * Implements BOTH Screen 1 (Welcome + 2x2 starter cards + Pro composer card) and Screen 3
 * (Speaking to LIX chat bubbles + playable audio note + fanned visuals + pill composer) using
 * a single [AISessionScreen]:
 * - `topBar = { hasMessages -> ... }` adapts automatically with zero manual flow unwrapping
 * - `LixComponentFactory` renders [AIAudioNoteBubble] for typed audio-note attachments and
 *   replaces Stream's default reply actions via `AIConversationReplyActions`
 */
@Composable
fun LixChatScreen(
    state: AISessionState,
    userName: String = "Hendricks",
    initialShowToolCalls: Boolean = true,
    onOpenVoice: () -> Unit,
    onMenuClick: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val hasMessages by state.hasMessages.collectAsStateWithLifecycle()
    var showToolCalls by rememberSaveable { mutableStateOf(initialShowToolCalls) }

    LixGradientBackground(modifier = modifier) {
        AISessionScreen(
            state = state,
            containerColor = Color.Transparent,
            showToolCalls = showToolCalls,
            componentFactory = LixComponentFactory,
            topBar = { active ->
                LixTopBar(
                    title = if (active) "Speaking to LIX" else null,
                    trailingIcon = if (active) Icons.Outlined.Description else Icons.Outlined.MoreHoriz,
                    trailingContentDescription = if (active) "Notes" else "More",
                    onMenuClick = onMenuClick,
                    onTrailingClick = onOpenVoice,
                )
            },
            emptyContent = {
                LixWelcomeContent(
                    userName = userName,
                    onStarterClick = { state.createResponse(it.prompt) },
                )
            },
            messageInput = { active ->
                if (hasMessages) {
                    LixChatPillComposer(
                        conversation = active,
                        showToolCalls = showToolCalls,
                        onToggleToolCalls = { showToolCalls = !showToolCalls },
                        onMicClick = onOpenVoice,
                    )
                } else {
                    LixWelcomeProComposer(
                        conversation = active,
                        showToolCalls = showToolCalls,
                        onToggleToolCalls = { showToolCalls = !showToolCalls },
                        onMicClick = onOpenVoice,
                    )
                }
            },
        )
    }
}

@Composable
private fun LixWelcomeContent(
    userName: String,
    onStarterClick: (StarterCard) -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .fillMaxSize()
            .padding(horizontal = 20.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Text(
            text = "Hi, $userName",
            style = MaterialTheme.typography.headlineSmall,
            color = LixColors.Muted,
            fontWeight = FontWeight.Medium,
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = "How can I help today?",
            style = MaterialTheme.typography.headlineMedium,
            color = LixColors.Ink,
            fontWeight = FontWeight.Bold,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(8.dp))
        Text(
            text = "I'm here to help — from quick answers to\nsmart recommendations.",
            style = MaterialTheme.typography.bodyMedium,
            color = LixColors.Muted,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(28.dp))

        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            LixStarters.chunked(2).forEach { row ->
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    for (card in row) {
                        LixStarterCard(
                            card = card,
                            onClick = { onStarterClick(card) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun LixStarterCard(
    card: StarterCard,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        onClick = onClick,
        modifier = modifier.height(112.dp),
        shape = RoundedCornerShape(20.dp),
        color = LixColors.White.copy(alpha = 0.94f),
        border = BorderStroke(1.dp, LixColors.SubtleBorder),
        shadowElevation = 1.dp,
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(
                    imageVector = card.icon,
                    contentDescription = null,
                    tint = LixColors.Ink,
                    modifier = Modifier.size(18.dp),
                )
                Text(
                    text = card.title,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    color = LixColors.Ink,
                )
            }
            Text(
                text = card.subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = LixColors.Muted,
                lineHeight = 16.sp,
            )
        }
    }
}

/** Screen 1 elevated composer card with the "Unlock more features with Pro" banner. */
@Composable
private fun LixWelcomeProComposer(
    conversation: AIConversationState<out AIMessage>,
    showToolCalls: Boolean,
    onToggleToolCalls: () -> Unit,
    onMicClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var draft by rememberSaveable { mutableStateOf("") }
    val status by conversation.status.collectAsStateWithLifecycle()
    val isResponding = status == AIConversationStatus.Streaming || status == AIConversationStatus.Submitted

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        shape = RoundedCornerShape(24.dp),
        color = LixColors.PaleLavender.copy(alpha = 0.95f),
        border = BorderStroke(1.dp, LixColors.SubtleBorder),
    ) {
        Column {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Bolt,
                    contentDescription = null,
                    tint = LixColors.Ink,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    text = "Unlock more features with Pro",
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Medium,
                    color = LixColors.Ink,
                )
            }

            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(22.dp),
                color = LixColors.White,
            ) {
                Column(modifier = Modifier.padding(14.dp)) {
                    Box(modifier = Modifier.fillMaxWidth().padding(bottom = 18.dp)) {
                        if (draft.isEmpty()) {
                            Text(
                                text = "Ask me anything ...",
                                style = MaterialTheme.typography.bodyLarge,
                                color = LixColors.Muted,
                            )
                        }
                        BasicTextField(
                            value = draft,
                            onValueChange = { draft = it },
                            modifier = Modifier.fillMaxWidth(),
                            textStyle = MaterialTheme.typography.bodyLarge.copy(color = LixColors.Ink),
                            cursorBrush = SolidColor(LixColors.Purple),
                        )
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            LixCircleIconButton(
                                icon = Icons.Outlined.AttachFile,
                                contentDescription = "Attach",
                                onClick = {},
                                size = 36.dp,
                            )
                            LixCircleIconButton(
                                icon = Icons.Outlined.Tune,
                                contentDescription = if (showToolCalls) "Hide tool calls" else "Show tool calls",
                                onClick = onToggleToolCalls,
                                size = 36.dp,
                            )
                        }
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            IconButton(onClick = onMicClick, modifier = Modifier.size(36.dp)) {
                                Icon(Icons.Outlined.Mic, contentDescription = "Voice", tint = LixColors.Ink)
                            }
                            LixSendOrStopButton(
                                isResponding = isResponding,
                                canSend = draft.isNotBlank(),
                                onSend = {
                                    val text = draft.trim()
                                    if (text.isNotEmpty()) {
                                        draft = ""
                                        conversation.send(text)
                                    }
                                },
                                onStop = conversation::stop,
                            )
                        }
                    }
                }
            }
        }
    }
}

/** Screen 3 sleek floating pill composer (`+ | Toggle tool calls | Message... | Mic | Send`). */
@Composable
private fun LixChatPillComposer(
    conversation: AIConversationState<out AIMessage>,
    showToolCalls: Boolean,
    onToggleToolCalls: () -> Unit,
    onMicClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var draft by rememberSaveable { mutableStateOf("") }
    val status by conversation.status.collectAsStateWithLifecycle()
    val isResponding = status == AIConversationStatus.Streaming || status == AIConversationStatus.Submitted

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        shape = RoundedCornerShape(30.dp),
        color = LixColors.White,
        border = BorderStroke(1.dp, LixColors.SubtleBorder),
        shadowElevation = 2.dp,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 10.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            IconButton(onClick = {}, modifier = Modifier.size(34.dp)) {
                Icon(Icons.Rounded.Add, contentDescription = "Attach", tint = LixColors.Ink)
            }
            IconButton(onClick = onToggleToolCalls, modifier = Modifier.size(34.dp)) {
                Icon(
                    imageVector = Icons.Outlined.Tune,
                    contentDescription = if (showToolCalls) "Hide tool calls" else "Show tool calls",
                    tint = if (showToolCalls) LixColors.Purple else LixColors.Muted,
                    modifier = Modifier.size(19.dp),
                )
            }
            Box(modifier = Modifier.weight(1f)) {
                if (draft.isEmpty()) {
                    Text(
                        text = "Message...",
                        style = MaterialTheme.typography.bodyLarge,
                        color = LixColors.Muted,
                    )
                }
                BasicTextField(
                    value = draft,
                    onValueChange = { draft = it },
                    modifier = Modifier.fillMaxWidth(),
                    textStyle = MaterialTheme.typography.bodyLarge.copy(color = LixColors.Ink),
                    cursorBrush = SolidColor(LixColors.Purple),
                )
            }
            IconButton(onClick = onMicClick, modifier = Modifier.size(36.dp)) {
                Icon(Icons.Outlined.Mic, contentDescription = "Voice", tint = LixColors.Ink)
            }
            LixSendOrStopButton(
                isResponding = isResponding,
                canSend = draft.isNotBlank(),
                onSend = {
                    val text = draft.trim()
                    if (text.isNotEmpty()) {
                        draft = ""
                        conversation.send(text)
                    }
                },
                onStop = conversation::stop,
            )
        }
    }
}

@Composable
private fun LixSendOrStopButton(
    isResponding: Boolean,
    canSend: Boolean,
    onSend: () -> Unit,
    onStop: () -> Unit,
) {
    Surface(
        onClick = { if (isResponding) onStop() else if (canSend) onSend() },
        modifier = Modifier.size(38.dp),
        shape = CircleShape,
        color = if (isResponding || canSend) LixColors.Ink else LixColors.Ink.copy(alpha = 0.85f),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                imageVector = if (isResponding) Icons.Rounded.Stop else Icons.AutoMirrored.Rounded.Send,
                contentDescription = if (isResponding) "Stop" else "Send",
                tint = LixColors.White,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

/**
 * Customizes Stream's [AIConversation] bubbles and reply actions to match Screen 3 of LIX:
 * - Assistant messages: small purple-pink orb avatar + white rounded card + fanned visual deck
 * - Reply actions: cleanly replaces Stream's default bar with LIX's `Regenerate | 👍 | 👎` row
 * - User messages: renders SDK [AIAudioNoteBubble] for audio-note attachments, or black text pill
 */
private object LixComponentFactory : ChatAiComponentFactory {
    @Composable
    override fun AIConversationAssistantMessage(params: AIConversationAssistantMessageParams) {
        val showToolCalls = LocalShowToolCalls.current
        val hasVisibleParts = remember(params.parts, showToolCalls) {
            params.parts.any { part ->
                val call = part.toolCall
                call == null || showToolCalls || call.status.rawValue in LixActionRequiredToolStatuses
            }
        }
        if (params.text.isBlank() && params.attachments.isEmpty() && !hasVisibleParts) return

        val showVisualDeck = remember(params.text) {
            params.text.contains("write-up for these visuals", ignoreCase = true)
        }
        Row(
            modifier = params.modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 4.dp),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            LixOrbAvatar(size = 28.dp, modifier = Modifier.padding(top = 4.dp))
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Surface(
                    shape = LixBubbleShape,
                    color = LixColors.White,
                    border = LixBubbleBorder,
                    shadowElevation = 1.dp,
                ) {
                    AIMarkdownMessage(
                        params = params,
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                        showToolCalls = showToolCalls,
                    )
                }
                if (showVisualDeck) {
                    LixFannedVisualDeck()
                }
            }
        }
    }

    @Composable
    override fun AIConversationReplyActions(params: AIConversationReplyActionsParams) {
        Row(
            modifier = params.modifier.padding(start = 54.dp, top = 2.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (params.isLatestReply) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        Icons.Outlined.Refresh,
                        contentDescription = "Regenerate",
                        tint = LixColors.Muted,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = "Regenerate",
                        style = MaterialTheme.typography.labelSmall,
                        color = LixColors.Muted,
                    )
                }
            }
            Icon(
                Icons.Outlined.ThumbUp,
                contentDescription = "Like",
                tint = LixColors.Muted,
                modifier = Modifier.size(14.dp),
            )
            Icon(
                Icons.Outlined.ThumbDown,
                contentDescription = "Dislike",
                tint = LixColors.Muted,
                modifier = Modifier.size(14.dp),
            )
        }
    }

    @Composable
    override fun AIConversationUserMessage(params: AIConversationUserMessageParams) {
        val audioNote = remember(params.attachments) {
            params.attachments.firstNotNullOfOrNull { it.toAudioNote() }
        }
        Row(
            modifier = params.modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.End,
        ) {
            if (audioNote != null) {
                AIAudioNoteBubble(
                    note = audioNote,
                    containerColor = LixColors.Ink,
                    contentColor = LixColors.White,
                )
            } else {
                Surface(
                    shape = LixBubbleShape,
                    color = LixColors.Ink,
                ) {
                    Text(
                        text = params.text,
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                        style = MaterialTheme.typography.bodyMedium,
                        color = LixColors.White,
                    )
                }
            }
        }
    }
}

/** Three tilted, overlapping rounded visual cards matching Screen 3's media deck. */
@Composable
private fun LixFannedVisualDeck(modifier: Modifier = Modifier) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(106.dp)
            .padding(vertical = 4.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        LixVisualCard(
            colors = listOf(Color(0xFFC4B5FD), Color(0xFF8B5CF6)),
            modifier = Modifier
                .padding(start = 2.dp)
                .rotate(-7f)
                .zIndex(1f),
        )
        LixVisualCard(
            colors = listOf(Color(0xFF4C1D95), Color(0xFF7E22CE), Color(0xFF3F6212)),
            modifier = Modifier
                .padding(start = 74.dp, top = 8.dp)
                .rotate(2f)
                .zIndex(2f),
        )
        LixVisualCard(
            colors = listOf(Color(0xFFA855F7), Color(0xFFEC4899)),
            modifier = Modifier
                .padding(start = 148.dp)
                .rotate(7f)
                .zIndex(3f),
        )
    }
}

@Composable
private fun LixVisualCard(
    colors: List<Color>,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier.size(86.dp),
        shape = RoundedCornerShape(16.dp),
        border = BorderStroke(2.dp, LixColors.White),
        shadowElevation = 4.dp,
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(Brush.linearGradient(colors)),
        )
    }
}
