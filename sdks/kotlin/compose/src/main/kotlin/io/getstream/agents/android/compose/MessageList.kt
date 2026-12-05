@file:Suppress("MagicNumber")

package io.getstream.agents.android.compose

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.net.Uri
import android.util.LruCache
import androidx.compose.animation.AnimatedVisibility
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Videocam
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
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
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

private val UserBubbleShape = RoundedCornerShape(20.dp)
private val ImageAttachmentShape = RoundedCornerShape(16.dp)
private val FileChipShape = RoundedCornerShape(14.dp)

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
 * Scrollable AI message list backed by [ConversationState]: top-down turn layout, streaming
 * markdown + LaTeX, syntax-highlighted code blocks, collapsible reasoning, tool calls with live
 * running timers & inline approvals, audio notes, image/file attachments, pagination, and
 * auto-scroll with a floating scroll-to-latest button.
 */
@Composable
public fun MessageList(
    conversation: ConversationState,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = LocalShowToolCalls.current,
    componentFactory: SessionComponentFactory? = null,
    emptyContent: @Composable () -> Unit = { DefaultSessionEmptyState() },
    footer: @Composable () -> Unit = { DefaultConversationFooter(conversation, null, showToolCalls) },
) {
    CompositionLocalProvider(LocalShowToolCalls provides showToolCalls) {
        WithSessionComponentFactory(componentFactory) {
            MessageListContent(
                conversation = conversation,
                modifier = modifier,
                emptyContent = emptyContent,
                footer = footer,
            )
        }
    }
}

@Composable
private fun MessageListContent(
    conversation: ConversationState,
    modifier: Modifier,
    emptyContent: @Composable () -> Unit,
    footer: @Composable () -> Unit,
) {
    val messages by conversation.messages.collectAsStateWithLifecycle()
    val pendingMessage by conversation.pendingMessage.collectAsStateWithLifecycle()
    val activity by conversation.activity.collectAsStateWithLifecycle()
    val status by conversation.status.collectAsStateWithLifecycle()
    val hasOlderMessages by conversation.hasOlderMessages.collectAsStateWithLifecycle()

    val activeActivity = activity?.takeIf { it.state != AgentActivity.State.Error }
    val pending = pendingMessage

    if (messages.isEmpty() && pending == null && activeActivity == null) {
        Column(modifier = modifier.fillMaxSize()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
            ) {
                emptyContent()
            }
            footer()
        }
        return
    }

    val listState = rememberLazyListState()
    val coroutineScope = rememberCoroutineScope()
    val factory = LocalSessionComponentFactory.current

    val latestAssistantId = remember(messages) {
        messages.lastOrNull { it.role == MessageRole.Assistant }?.id
    }

    val lastMessage = messages.lastOrNull()
    val isStreamingAssistantText = lastMessage != null &&
        lastMessage.role == MessageRole.Assistant &&
        lastMessage.isGenerating &&
        lastMessage.text.isNotBlank()
    val showThinking = activeActivity != null && !isStreamingAssistantText

    var autoScrollEnabled by remember { mutableStateOf(true) }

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
    LaunchedEffect(pendingMessage) {
        if (pendingMessage != null) {
            autoScrollEnabled = true
            val target = (listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(0)
            if (target > 0) {
                listState.animateScrollToItem(target)
            }
        }
    }

    // Follow new messages, thinking indicators, and streaming text while pinned to the bottom.
    val streamingLength = if (status == ConversationStatus.Streaming || lastMessage?.isGenerating == true) {
        lastMessage?.text?.length ?: 0
    } else {
        0
    }
    LaunchedEffect(messages.size, pendingMessage != null, showThinking, streamingLength) {
        if (!autoScrollEnabled) return@LaunchedEffect
        val total = listState.layoutInfo.totalItemsCount
        if (total <= 0) return@LaunchedEffect
        val target = total - 1
        if (streamingLength > 0) {
            listState.scrollToItem(target)
        } else {
            listState.animateScrollToItem(target)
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
            conversation.loadOlderMessages()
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
                            factory.AssistantMessage(
                                AssistantMessageParams(
                                    message = msg,
                                    approver = conversation.approver,
                                ),
                            )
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

            if (pending != null) {
                item(
                    key = "__pending_message__",
                    contentType = "pending",
                ) {
                    val synthetic = remember(pending) { PendingConversationMessage(pending) }
                    factory.UserMessage(UserMessageParams(message = synthetic))
                }
            }

            if (showThinking) {
                val indicatorActivity = activeActivity
                if (indicatorActivity != null) {
                    item(
                        key = "__agent_activity__",
                        contentType = "activity",
                    ) {
                        AgentThinkingIndicator(activity = indicatorActivity)
                    }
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

        AnimatedVisibility(
            visible = showScrollToLatest,
            enter = fadeIn(tween(150)) + scaleIn(tween(150), initialScale = 0.85f),
            exit = fadeOut(tween(150)) + scaleOut(tween(150), targetScale = 0.85f),
            modifier = Modifier
                .align(Alignment.BottomEnd)
                .padding(16.dp),
        ) {
            SmallFloatingActionButton(
                onClick = {
                    autoScrollEnabled = true
                    val target = (listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(0)
                    coroutineScope.launch {
                        listState.animateScrollToItem(target)
                    }
                },
                shape = CircleShape,
                containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                contentColor = MaterialTheme.colorScheme.onSurface,
            ) {
                Icon(
                    imageVector = Icons.Rounded.KeyboardArrowDown,
                    contentDescription = "Scroll to latest message",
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
    val factory = LocalSessionComponentFactory.current
    Column(
        modifier = params.modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (params.attachments.isNotEmpty()) {
            params.attachments.forEachIndexed { index, attachment ->
                key(index, attachment.uri?.toString() ?: attachment.name) {
                    factory.Attachment(AttachmentParams(attachment = attachment))
                }
            }
        }
        if (params.text.isNotBlank()) {
            Surface(
                shape = UserBubbleShape,
                color = MaterialTheme.colorScheme.surfaceVariant,
                modifier = Modifier.widthIn(max = 312.dp),
            ) {
                Text(
                    text = params.text,
                    style = MaterialTheme.typography.bodyLarge,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                )
            }
        }
    }
}

/**
 * Default attachment renderer supporting audio notes ([AudioNoteBubble]), LRU-cached async
 * images, and compact Material 3 chips for video and generic files.
 */
@Composable
internal fun DefaultAttachmentView(params: AttachmentParams) {
    val attachment = params.attachment
    val audioNote = remember(attachment) { attachment.toAudioNote() }
    if (audioNote != null) {
        AudioNoteBubble(note = audioNote, modifier = params.modifier)
        return
    }

    val isImage = attachment.kind == MessageAttachment.Image ||
        attachment.mimeType?.startsWith("image/") == true
    if (isImage) {
        ImageAttachmentCard(
            uri = attachment.uri,
            contentDescription = attachment.name ?: "Image attachment",
            modifier = params.modifier,
        )
        return
    }

    FileAttachmentChip(
        attachment = attachment,
        modifier = params.modifier,
    )
}

@Composable
private fun ImageAttachmentCard(
    uri: Uri?,
    contentDescription: String,
    modifier: Modifier = Modifier,
) {
    val bitmap by rememberAsyncImageBitmap(uri)
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    Surface(
        modifier = modifier,
        shape = ImageAttachmentShape,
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
) {
    val isVideo = attachment.kind == MessageAttachment.Video ||
        attachment.mimeType?.startsWith("video/") == true
    val displayName = attachment.name?.takeIf { it.isNotBlank() }
        ?: if (isVideo) "Video" else "Attachment"
    val sizeText = remember(attachment.size) {
        attachment.size?.takeIf { it > 0L }?.let(::formatAttachmentSize)
    }
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    Surface(
        modifier = modifier.widthIn(max = 260.dp),
        shape = FileChipShape,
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
    activity: AgentActivity,
    modifier: Modifier = Modifier,
) {
    val label = activity.label?.takeIf { it.isNotBlank() } ?: when (activity.state) {
        AgentActivity.State.Thinking -> "Thinking…"
        AgentActivity.State.CheckingExternalSources -> "Checking sources…"
        AgentActivity.State.Error -> "Something went wrong"
    }

    val transition = rememberInfiniteTransition(label = "thinking-pulse")
    val pulseAlpha by transition.animateFloat(
        initialValue = 0.35f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 800),
            repeatMode = RepeatMode.Reverse,
        ),
        label = "thinking-alpha",
    )

    Row(
        modifier = modifier.padding(vertical = 4.dp),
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
            text = label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.alpha(pulseAlpha),
        )
    }
}

@Immutable
private class PendingConversationMessage(
    private val pending: PendingMessage,
) : ConversationMessage {
    override val id: String = "__pending__"
    override val role: MessageRole = MessageRole.User
    override val text: String = pending.text
    override val isGenerating: Boolean = false
    override val parts: List<MessagePart> = emptyList()
    override val attachments: List<MessageAttachment> =
        pending.attachments.map { MessageAttachment.image(it) }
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

private fun formatAttachmentSize(bytes: Long): String {
    if (bytes < 1024L) return "$bytes B"
    val kb = bytes / 1024.0
    if (kb < 1024.0) return String.format(Locale.US, "%.0f KB", kb)
    val mb = kb / 1024.0
    if (mb < 1024.0) return String.format(Locale.US, "%.1f MB", mb)
    val gb = mb / 1024.0
    return String.format(Locale.US, "%.1f GB", gb)
}
