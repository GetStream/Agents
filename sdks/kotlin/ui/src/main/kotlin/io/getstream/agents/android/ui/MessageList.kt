@file:Suppress("MagicNumber")

package io.getstream.agents.android.ui

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.net.Uri
import android.os.FileUriExposedException
import android.util.LruCache
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Videocam
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SmallFloatingActionButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.exifinterface.media.ExifInterface
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.io.ByteArrayInputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val MAX_DECODE_DIMENSION = 1024
private const val NETWORK_TIMEOUT_MS = 10_000
private const val MAX_IMAGE_BYTES = 16 * 1024 * 1024

/**
 * Process-wide in-memory LRU cache of decoded [ImageBitmap]s keyed by URI string so scrolling
 * [MessageList] or recomposing attachment thumbnails never re-decodes bitmaps.
 */
private val AttachmentBitmapCache: LruCache<String, ImageBitmap> = run {
    val maxMemoryBytes = (Runtime.getRuntime().maxMemory() / 16L)
        .coerceIn(4L * 1024L * 1024L, 24L * 1024L * 1024L)
        .toInt()
    object : LruCache<String, ImageBitmap>(maxMemoryBytes) {
        override fun sizeOf(key: String, value: ImageBitmap): Int =
            (value.width * value.height * 4).coerceAtLeast(1)
    }
}

/**
 * Scrollable AI message list backed by [AgentSessionState]: top-down turn layout, streaming
 * markdown + LaTeX, syntax-highlighted code blocks, collapsible reasoning, tool calls with live
 * running timers & inline approvals, audio notes, image/file attachments, pagination, and
 * auto-scroll with a floating scroll-to-latest button. A fork shows the conversation it was
 * forked from, up to where its history stops, above its own and read-only
 * ([AgentSessionState.parentMessages]).
 *
 * With [ui], a reply shows the UI the agent wrote for it in place of its text when one of the
 * host's renderers shows it, and grows it as the agent writes it. Keep one host for as long as
 * the conversation shows, so each reply's UI keeps its state. Inside [AgentSessionScreen], it is
 * the screen's.
 */
@Composable
public fun MessageList(
    state: AgentSessionState,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = LocalShowToolCalls.current,
    componentFactory: AgentSessionComponentFactory? = null,
    ui: AIUIHost? = LocalAIUIHost.current,
) {
    CompositionLocalProvider(LocalShowToolCalls provides showToolCalls, LocalAIUIHost provides ui) {
        WithAgentSessionComponentFactory(componentFactory) {
            MessageListContent(
                state = state,
                ui = ui,
                modifier = modifier,
                showToolCalls = showToolCalls,
            )
        }
    }
}

@Composable
private fun MessageListContent(
    state: AgentSessionState,
    ui: AIUIHost?,
    modifier: Modifier,
    showToolCalls: Boolean,
) {
    val factory = LocalAgentSessionComponentFactory.current
    val footer: @Composable () -> Unit = { factory.Footer(FooterParams(state = state, showToolCalls = showToolCalls)) }
    val messages by state.messages.collectAsStateWithLifecycle()
    val parentMessages by state.parentMessages.collectAsStateWithLifecycle()
    val status by state.status.collectAsStateWithLifecycle()
    val hasOlderMessages by state.hasOlderMessages.collectAsStateWithLifecycle()
    val isLoadingOlder by state.isLoadingOlderMessages.collectAsStateWithLifecycle()

    // The rows show only the replies on screen, so the host takes every reply's UI first, and a
    // streamed card grows from its first piece to the whole document.
    ui?.receive(messages)

    val thinking = status as? ThinkingStatus.Thinking

    if (messages.isEmpty() && parentMessages.isEmpty() && thinking == null) {
        Column(modifier = modifier.fillMaxSize()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
            ) {
                factory.EmptyContent(EmptyContentParams(state = state))
            }
            footer()
        }
        return
    }

    val listState = rememberLazyListState()
    val coroutineScope = rememberCoroutineScope()
    val animationsEnabled = rememberAnimationsEnabled()
    val onDecideTool = remember(state) { state::decideTool }
    val onConnectTool = remember(state) { state::connectTool }
    val onDeclineAuthorization = remember(state) { state::declineToolAuthorization }
    val onRetryAuthorization = remember(state) { state::retryToolAuthorization }

    val latestAssistantId = remember(messages) {
        messages.lastOrNull { it.role == MessageRole.Assistant }?.id
    }
    val latestUserId = remember(messages) {
        messages.lastOrNull { it.role == MessageRole.User }?.id
    }

    val lastMessage = messages.lastOrNull()
    val isStreamingAssistantText = lastMessage != null &&
        lastMessage.role == MessageRole.Assistant &&
        lastMessage.isGenerating &&
        lastMessage.text.isNotBlank()
    val showThinking = thinking != null && !isStreamingAssistantText
    val activeThinking = thinking?.takeIf { !isStreamingAssistantText }

    var autoScrollEnabled by remember { mutableStateOf(true) }

    // When the latest turn began thinking, so its clock counts on into the reply's first reasoning.
    var thinkingSince by remember(latestUserId) { mutableStateOf<Long?>(null) }
    LaunchedEffect(latestUserId, thinking != null) {
        if (thinking != null && thinkingSince == null) thinkingSince = System.currentTimeMillis()
    }

    // Pause auto-scroll when the user manually scrolls away from the bottom; resume when they return.
    LaunchedEffect(listState) {
        snapshotFlow { listState.isScrollInProgress to listState.canScrollForward }
            .distinctUntilChanged()
            .collect { (scrolling, canScrollForward) ->
                if (!canScrollForward) {
                    autoScrollEnabled = true
                } else if (scrolling) {
                    autoScrollEnabled = false
                }
            }
    }

    // Re-engage auto-scroll whenever the user sends a new prompt.
    LaunchedEffect(latestUserId, animationsEnabled) {
        if (latestUserId != null) {
            autoScrollEnabled = true
            val target = (listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(0)
            if (target > 0) {
                if (animationsEnabled) {
                    listState.animateScrollToItem(target)
                } else {
                    listState.scrollToItem(target)
                }
            }
        }
    }

    // Follow new messages, thinking indicators, and streaming text while pinned to the bottom.
    val streamingLength = if (status == ThinkingStatus.Streaming || lastMessage?.isGenerating == true) {
        lastMessage?.text?.length ?: 0
    } else {
        0
    }
    LaunchedEffect(messages.size, parentMessages.size, showThinking, streamingLength, animationsEnabled) {
        if (!autoScrollEnabled) return@LaunchedEffect
        val total = listState.layoutInfo.totalItemsCount
        if (total <= 0) return@LaunchedEffect
        val target = total - 1
        if (streamingLength > 0 || !animationsEnabled) {
            listState.scrollToItem(target)
        } else {
            listState.animateScrollToItem(target)
        }
    }

    // A reply that is typed out grows between updates, so keep following it while pinned.
    val isGenerating = lastMessage?.isGenerating == true
    LaunchedEffect(isGenerating, listState) {
        if (!isGenerating) return@LaunchedEffect
        snapshotFlow { listState.canScrollForward }
            .collect { canScrollForward ->
                if (canScrollForward && autoScrollEnabled && !listState.isScrollInProgress) {
                    listState.scrollToItem((listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(0))
                }
            }
    }

    // Load older pages when scrolling to the top.
    val shouldLoadOlder by remember(listState, hasOlderMessages, messages.size) {
        derivedStateOf {
            hasOlderMessages &&
                messages.isNotEmpty() &&
                listState.layoutInfo.totalItemsCount > 0 &&
                listState.firstVisibleItemIndex == 0 &&
                listState.firstVisibleItemScrollOffset < 64
        }
    }
    LaunchedEffect(shouldLoadOlder) {
        if (shouldLoadOlder) {
            state.loadOlderMessages()
        }
    }

    val showScrollToLatest by remember(listState) {
        derivedStateOf { listState.canScrollForward }
    }

    Box(modifier = modifier.fillMaxSize()) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // A fork's parent's conversation, above the fork's own: read-only, so nothing to
            // decide and no reply to act on.
            items(
                items = parentMessages,
                key = { "parent:${it.id}" },
                contentType = { it.role },
            ) { msg ->
                when (msg.role) {
                    MessageRole.User -> factory.UserMessage(UserMessageParams(message = msg))
                    MessageRole.Assistant -> factory.AssistantMessage(AssistantMessageParams(message = msg))
                }
            }
            items(
                items = messages,
                key = { it.id },
                contentType = { it.role },
            ) { msg ->
                when (msg.role) {
                    MessageRole.User -> {
                        factory.UserMessage(UserMessageParams(message = msg))
                    }
                    MessageRole.Assistant -> {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            CompositionLocalProvider(LocalThinkingSince provides thinkingSince) {
                                factory.AssistantMessage(
                                    AssistantMessageParams(
                                        message = msg,
                                        onDecideTool = onDecideTool,
                                        onConnectTool = onConnectTool,
                                        onDeclineAuthorization = onDeclineAuthorization,
                                        onRetryAuthorization = onRetryAuthorization,
                                    ),
                                )
                            }
                            factory.ReplyActions(
                                ReplyActionsParams(
                                    message = msg,
                                    isLatestReply = msg.id == latestAssistantId,
                                ),
                            )
                        }
                    }
                }
            }

            if (activeThinking != null) {
                item(
                    key = "__agent_thinking__",
                    contentType = "thinking",
                ) {
                    AgentThinkingIndicator(thinking = activeThinking, since = thinkingSince)
                }
            }

            item(
                key = "__conversation_footer__",
                contentType = "footer",
            ) {
                footer()
            }

            item(
                key = "__bottom_anchor__",
                contentType = "anchor",
            ) {
                Spacer(Modifier.height(1.dp))
            }
        }

        if (isLoadingOlder) {
            val loadingDescription = stringResource(R.string.stream_ai_loading_older)
            CircularProgressIndicator(
                strokeWidth = 2.dp,
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .padding(top = 8.dp)
                    .size(20.dp)
                    .semantics { contentDescription = loadingDescription },
            )
        }

        AnimatedVisibility(
            visible = showScrollToLatest,
            enter = if (animationsEnabled) {
                fadeIn(tween(150)) + scaleIn(tween(150), initialScale = 0.85f)
            } else {
                EnterTransition.None
            },
            exit = if (animationsEnabled) {
                fadeOut(tween(150)) + scaleOut(tween(150), targetScale = 0.85f)
            } else {
                ExitTransition.None
            },
            modifier = Modifier
                .align(Alignment.BottomEnd)
                .padding(16.dp),
        ) {
            SmallFloatingActionButton(
                onClick = {
                    autoScrollEnabled = true
                    val target = (listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(0)
                    coroutineScope.launch {
                        if (animationsEnabled) {
                            listState.animateScrollToItem(target)
                        } else {
                            listState.scrollToItem(target)
                        }
                    }
                },
                shape = CircleShape,
                containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                contentColor = MaterialTheme.colorScheme.onSurface,
            ) {
                Icon(
                    imageVector = Icons.Rounded.KeyboardArrowDown,
                    contentDescription = stringResource(R.string.stream_ai_scroll_to_latest),
                )
            }
        }
    }
}

/**
 * Default user message bubble: right-aligned attachments followed by a rounded pill surface
 * for text.
 */
@Composable
internal fun DefaultUserMessage(params: UserMessageParams) {
    val factory = LocalAgentSessionComponentFactory.current
    val message = params.message
    Column(
        modifier = params.modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (message.attachments.isNotEmpty()) {
            message.attachments.forEachIndexed { index, attachment ->
                key(index, attachment.uri?.toString() ?: attachment.name) {
                    factory.Attachment(AttachmentParams(attachment = attachment))
                }
            }
        }
        if (message.text.isNotBlank()) {
            // A long press copies the message.
            val clipboard = LocalClipboard.current
            val haptics = LocalHapticFeedback.current
            val scope = rememberCoroutineScope()
            val copyLabel = stringResource(R.string.stream_ai_reply_copy)
            val copy = remember(message.text, clipboard, scope) {
                fun() {
                    scope.launch { clipboard.setClipEntry(ClipEntry(ClipData.newPlainText(null, message.text))) }
                }
            }
            Surface(
                shape = LocalStreamAIShapes.current.userBubble,
                color = MaterialTheme.colorScheme.surfaceVariant,
                modifier = Modifier
                    .widthIn(max = 312.dp)
                    .pointerInput(copy) {
                        detectTapGestures(
                            onLongPress = {
                                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                copy()
                            },
                        )
                    }
                    .semantics {
                        onLongClick(label = copyLabel) {
                            copy()
                            true
                        }
                    },
            ) {
                Text(
                    text = message.text,
                    style = MaterialTheme.typography.bodyLarge,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                )
            }
        }
    }
}

/**
 * Default attachment renderer supporting LRU-cached async images and compact Material 3 chips
 * for audio, video, and generic files.
 */
@Composable
internal fun DefaultAttachmentView(params: AttachmentParams) {
    val attachment = params.attachment
    val isImage = attachment.kind == MessageAttachment.Kind.Image ||
        attachment.mimeType?.startsWith("image/") == true
    // A tap opens the attachment in an app that shows it.
    val context = LocalContext.current
    val openIntent = remember(attachment) { attachmentViewIntent(attachment) }
    val openModifier = if (openIntent != null) {
        Modifier.clickable(
            onClickLabel = stringResource(R.string.stream_ai_attachment_open),
            role = Role.Button,
        ) { openAttachment(context, openIntent) }
    } else {
        Modifier
    }
    if (isImage) {
        ImageAttachmentCard(
            uri = attachment.uri,
            contentDescription = attachment.name ?: stringResource(R.string.stream_ai_attachment_image),
            modifier = params.modifier,
            openModifier = openModifier,
        )
        return
    }

    FileAttachmentChip(
        attachment = attachment,
        modifier = params.modifier,
        openModifier = openModifier,
    )
}

/**
 * The type an attachment opens as: its MIME type, or a wildcard for its kind. `null` for a web
 * address, which opens in whatever app handles the link.
 */
internal fun attachmentViewType(kind: MessageAttachment.Kind, mimeType: String?, scheme: String?): String? {
    val lowerScheme = scheme?.lowercase(Locale.US)
    if (lowerScheme == "http" || lowerScheme == "https") return null
    return mimeType?.takeIf { it.contains('/') } ?: when (kind) {
        MessageAttachment.Kind.Image -> "image/*"
        MessageAttachment.Kind.Video -> "video/*"
        MessageAttachment.Kind.Audio -> "audio/*"
        MessageAttachment.Kind.File -> "*/*"
    }
}

/** An intent that views [attachment], or `null` when it has no URI. */
internal fun attachmentViewIntent(attachment: MessageAttachment): Intent? {
    val uri = attachment.uri ?: return null
    val type = attachmentViewType(attachment.kind, attachment.mimeType, uri.scheme)
    return Intent(Intent.ACTION_VIEW).apply {
        if (type != null) setDataAndType(uri, type) else data = uri
        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    }
}

/** Opens [intent] in the app that views its attachment, and does nothing when none can. */
internal fun openAttachment(context: Context, intent: Intent) {
    // Outside an activity the viewer needs a task of its own.
    if (context.findActivity() == null) intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    try {
        context.startActivity(intent)
    } catch (_: ActivityNotFoundException) {
        // No app on the device views this attachment.
    } catch (_: FileUriExposedException) {
        // A file:// address can't be handed to another app.
    } catch (_: SecurityException) {
        // The right to read it is gone, as after a restart, so it can't be handed on.
    }
}

@Composable
private fun ImageAttachmentCard(
    uri: Uri?,
    contentDescription: String,
    modifier: Modifier = Modifier,
    openModifier: Modifier = Modifier,
) {
    val bitmap by rememberAsyncImageBitmap(uri)
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }
    val shape = LocalStreamAIShapes.current.imageAttachment

    Surface(
        modifier = modifier.clip(shape).then(openModifier),
        shape = shape,
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        border = border,
    ) {
        val loaded = bitmap
        if (loaded != null) {
            Image(
                bitmap = loaded,
                contentDescription = contentDescription,
                contentScale = ContentScale.Crop,
                modifier = Modifier
                    .widthIn(min = 120.dp, max = 260.dp)
                    .heightIn(min = 120.dp, max = 260.dp),
            )
        } else {
            Box(
                modifier = Modifier.size(width = 180.dp, height = 140.dp),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Rounded.Image,
                    contentDescription = contentDescription,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f),
                    modifier = Modifier.size(32.dp),
                )
            }
        }
    }
}

@Composable
private fun FileAttachmentChip(
    attachment: MessageAttachment,
    modifier: Modifier = Modifier,
    openModifier: Modifier = Modifier,
) {
    val isVideo = attachment.kind == MessageAttachment.Kind.Video ||
        attachment.mimeType?.startsWith("video/") == true
    val displayName = attachment.name?.takeIf { it.isNotBlank() }
        ?: stringResource(if (isVideo) R.string.stream_ai_attachment_video else R.string.stream_ai_attachment_file)
    val sizeText = attachment.size?.takeIf { it > 0L }?.let { formatAttachmentSize(it) }
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    val shape = LocalStreamAIShapes.current.fileChip

    Surface(
        modifier = modifier
            .widthIn(max = 260.dp)
            .clip(shape)
            .then(openModifier),
        shape = shape,
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = border,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = if (isVideo) Icons.Rounded.Videocam else Icons.Rounded.Description,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.primary,
                modifier = Modifier.size(20.dp),
            )
            Column(verticalArrangement = Arrangement.spacedBy(1.dp)) {
                Text(
                    text = displayName,
                    style = MaterialTheme.typography.labelLarge.copy(fontWeight = FontWeight.Medium),
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (sizeText != null) {
                    Text(
                        text = sizeText,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                    )
                }
            }
        }
    }
}

@Composable
private fun AgentThinkingIndicator(
    thinking: ThinkingStatus.Thinking,
    since: Long?,
    modifier: Modifier = Modifier,
) {
    val label = when {
        !thinking.label.isNullOrBlank() -> thinking.label
        thinking.skills.isNotEmpty() -> {
            val separator = stringResource(R.string.stream_ai_list_conjunction)
            val formatted = thinking.skills.joinToString(separator) { it.replace('_', ' ') }
            stringResource(R.string.stream_ai_thinking_working_on, formatted)
        }
        thinking.isWorking -> stringResource(R.string.stream_ai_thinking_checking_sources)
        else -> null
    }
    val announcedLabel = label ?: stringResource(R.string.stream_ai_thinking)
    // Plain thinking counts the seconds it takes.
    val displayLabel = label ?: run {
        val elapsedMs by rememberThinkingClock(since)
        thinkingElapsedText(elapsedMs)?.let { stringResource(R.string.stream_ai_reasoning_thinking_for, it) }
            ?: announcedLabel
    }

    val animationsEnabled = rememberAnimationsEnabled()
    val pulseAlpha = if (animationsEnabled) {
        val transition = rememberInfiniteTransition(label = "thinking-pulse")
        val animated by transition.animateFloat(
            initialValue = 0.35f,
            targetValue = 1f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 800),
                repeatMode = RepeatMode.Reverse,
            ),
            label = "thinking-alpha",
        )
        animated
    } else {
        1f
    }

    Row(
        modifier = modifier
            .padding(vertical = 4.dp)
            .semantics { liveRegion = LiveRegionMode.Polite },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            modifier = Modifier
                .size(8.dp)
                .clip(CircleShape)
                .alpha(pulseAlpha)
                .background(MaterialTheme.colorScheme.primary),
        )
        Text(
            text = displayLabel,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier
                .alpha(pulseAlpha)
                // The ticking seconds are left out of what is announced.
                .clearAndSetSemantics { contentDescription = announcedLabel },
        )
    }
}

/**
 * Decodes [uri] off the main thread on [Dispatchers.IO] with downsampling, EXIF orientation
 * handling, and an in-memory [LruCache] so scrolling and recomposition never re-decode.
 */
@Composable
internal fun rememberAsyncImageBitmap(uri: Uri?): State<ImageBitmap?> {
    val isPreview = LocalInspectionMode.current
    val context = LocalContext.current.applicationContext
    val key = uri?.toString()
    val cached = remember(key) { key?.let { AttachmentBitmapCache.get(it) } }

    return produceState(initialValue = cached, key1 = key, key2 = isPreview) {
        if (cached != null || uri == null || key == null || isPreview) {
            value = cached
            return@produceState
        }
        val decoded = withContext(Dispatchers.IO) {
            decodeImageBitmap(context, uri)
        }
        if (decoded != null) {
            AttachmentBitmapCache.put(key, decoded)
            value = decoded
        }
    }
}

private fun decodeImageBitmap(context: Context, uri: Uri): ImageBitmap? = runCatching {
    val bytes = readUriBytes(context, uri) ?: return@runCatching null
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
    if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return@runCatching null

    val sampleSize = calculateInSampleSize(
        width = bounds.outWidth,
        height = bounds.outHeight,
        maxDimension = MAX_DECODE_DIMENSION,
    )
    val decodeOpts = BitmapFactory.Options().apply { inSampleSize = sampleSize }
    val rawBitmap = BitmapFactory.decodeByteArray(bytes, 0, bytes.size, decodeOpts)
        ?: return@runCatching null
    val oriented = applyExifOrientation(rawBitmap, bytes)
    oriented.asImageBitmap()
}.getOrNull()

private fun readUriBytes(context: Context, uri: Uri): ByteArray? {
    val scheme = uri.scheme?.lowercase(Locale.US)
    return if (scheme == "http" || scheme == "https") {
        val connection = (URL(uri.toString()).openConnection() as? HttpURLConnection)
            ?: return null
        try {
            connection.connectTimeout = NETWORK_TIMEOUT_MS
            connection.readTimeout = NETWORK_TIMEOUT_MS
            connection.instanceFollowRedirects = true
            connection.inputStream.use { stream -> readCappedBytes(stream) }
        } finally {
            connection.disconnect()
        }
    } else {
        context.contentResolver.openInputStream(uri)?.use { stream -> readCappedBytes(stream) }
    }
}

private fun readCappedBytes(input: java.io.InputStream): ByteArray? {
    val buffer = java.io.ByteArrayOutputStream()
    val chunk = ByteArray(8 * 1024)
    var total = 0
    while (true) {
        val read = input.read(chunk)
        if (read <= 0) break
        total += read
        if (total > MAX_IMAGE_BYTES) return null
        buffer.write(chunk, 0, read)
    }
    return buffer.toByteArray()
}

private fun calculateInSampleSize(width: Int, height: Int, maxDimension: Int): Int {
    var inSampleSize = 1
    var halfW = width
    var halfH = height
    while (halfW > maxDimension || halfH > maxDimension) {
        inSampleSize *= 2
        halfW /= 2
        halfH /= 2
    }
    return inSampleSize.coerceAtLeast(1)
}

private fun applyExifOrientation(bitmap: Bitmap, bytes: ByteArray): Bitmap {
    val orientation = runCatching {
        ExifInterface(ByteArrayInputStream(bytes)).getAttributeInt(
            ExifInterface.TAG_ORIENTATION,
            ExifInterface.ORIENTATION_NORMAL,
        )
    }.getOrDefault(ExifInterface.ORIENTATION_NORMAL)

    val matrix = Matrix()
    when (orientation) {
        ExifInterface.ORIENTATION_ROTATE_90 -> matrix.postRotate(90f)
        ExifInterface.ORIENTATION_ROTATE_180 -> matrix.postRotate(180f)
        ExifInterface.ORIENTATION_ROTATE_270 -> matrix.postRotate(270f)
        ExifInterface.ORIENTATION_FLIP_HORIZONTAL -> matrix.preScale(-1f, 1f)
        ExifInterface.ORIENTATION_FLIP_VERTICAL -> matrix.preScale(1f, -1f)
        ExifInterface.ORIENTATION_TRANSPOSE -> {
            matrix.postRotate(90f)
            matrix.preScale(-1f, 1f)
        }
        ExifInterface.ORIENTATION_TRANSVERSE -> {
            matrix.postRotate(270f)
            matrix.preScale(-1f, 1f)
        }
        else -> return bitmap
    }

    return runCatching {
        val rotated = Bitmap.createBitmap(bitmap, 0, 0, bitmap.width, bitmap.height, matrix, true)
        if (rotated !== bitmap) bitmap.recycle()
        rotated
    }.getOrDefault(bitmap)
}

@Composable
private fun formatAttachmentSize(bytes: Long): String {
    if (bytes < 1024L) return stringResource(R.string.stream_ai_size_bytes, bytes)
    val kb = bytes / 1024.0
    if (kb < 1024.0) return stringResource(R.string.stream_ai_size_kb, kb)
    val mb = kb / 1024.0
    if (mb < 1024.0) return stringResource(R.string.stream_ai_size_mb, mb)
    val gb = mb / 1024.0
    return stringResource(R.string.stream_ai_size_gb, gb)
}
