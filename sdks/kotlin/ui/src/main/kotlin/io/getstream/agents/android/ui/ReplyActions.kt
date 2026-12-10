package io.getstream.agents.android.ui

import android.app.Activity
import android.content.ClipData
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ThumbDown
import androidx.compose.material.icons.outlined.ThumbUp
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material.icons.rounded.ThumbDown
import androidx.compose.material.icons.rounded.ThumbUp
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateMap
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** How the person rated a reply. */
internal enum class MessageRating { Positive, Negative }

/**
 * The buttons under a finished reply: copy and share, then regenerate and the thumbs when their
 * callbacks are set.
 *
 * Copying puts the reply's text on the clipboard and shows a check mark for a moment. Sharing opens
 * the system share sheet. The thumb that matches [rating] is filled and reads as selected; tapping
 * it again takes the rating back.
 */
@Composable
internal fun ReplyActionsRow(
    message: AIMessage,
    modifier: Modifier = Modifier,
    rating: MessageRating? = null,
    onRate: ((MessageRating?) -> Unit)? = null,
    onRegenerate: (() -> Unit)? = null,
) {
    val context = LocalContext.current
    val text = remember(message.text, message.parts) { replyText(message) }
    val tint = MaterialTheme.colorScheme.onSurfaceVariant
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically) {
        CopyButton(text = text, tint = tint)
        ActionButton(
            icon = Icons.Rounded.Share,
            description = stringResource(R.string.stream_ai_reply_share),
            tint = tint,
            onClick = { shareText(context, text) },
        )
        if (onRegenerate != null) {
            ActionButton(
                icon = Icons.Rounded.Refresh,
                description = stringResource(R.string.stream_ai_reply_regenerate),
                tint = tint,
                onClick = onRegenerate,
            )
        }
        if (onRate != null) {
            val positive = rating == MessageRating.Positive
            val negative = rating == MessageRating.Negative
            ActionButton(
                icon = if (positive) Icons.Rounded.ThumbUp else Icons.Outlined.ThumbUp,
                description = stringResource(R.string.stream_ai_reply_rate_positive),
                tint = tint,
                selected = positive,
                onClick = { onRate(toggledRating(rating, MessageRating.Positive)) },
            )
            ActionButton(
                icon = if (negative) Icons.Rounded.ThumbDown else Icons.Outlined.ThumbDown,
                description = stringResource(R.string.stream_ai_reply_rate_negative),
                tint = tint,
                selected = negative,
                onClick = { onRate(toggledRating(rating, MessageRating.Negative)) },
            )
        }
    }
}

/** Ratings kept in memory for the screen's lifetime, by message id. */
@Composable
internal fun rememberMessageRatings(): SnapshotStateMap<String, MessageRating> =
    remember { mutableStateMapOf() }

/** The rating after tapping [tapped]: the selected thumb clears it, the other one sets it. */
internal fun toggledRating(current: MessageRating?, tapped: MessageRating): MessageRating? =
    if (current == tapped) null else tapped

/** What copy and share hand on: the message's text, or its text parts joined. */
internal fun replyText(message: AIMessage): String =
    message.text.ifBlank {
        message.parts.filterIsInstance<MessagePart.Text>().joinToString("\n") { it.text }
    }

@Composable
private fun CopyButton(text: String, tint: Color) {
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    var isCopied by remember { mutableStateOf(false) }
    // Bumped on every copy so a second copy keeps the check mark for the full time again.
    var copies by remember { mutableIntStateOf(0) }
    LaunchedEffect(copies) {
        if (copies > 0) {
            delay(CopiedDurationMs)
            isCopied = false
        }
    }
    ActionButton(
        icon = if (isCopied) Icons.Rounded.Check else Icons.Rounded.ContentCopy,
        description = stringResource(if (isCopied) R.string.stream_ai_reply_copied else R.string.stream_ai_reply_copy),
        tint = tint,
        onClick = {
            scope.launch { clipboard.setClipEntry(ClipEntry(ClipData.newPlainText(null, text))) }
            isCopied = true
            copies++
        },
    )
}

@Composable
private fun ActionButton(
    icon: ImageVector,
    description: String,
    tint: Color,
    onClick: () -> Unit,
    selected: Boolean? = null,
) {
    IconButton(
        onClick = onClick,
        modifier = Modifier.semantics { selected?.let { this.selected = it } },
        colors = IconButtonDefaults.iconButtonColors(contentColor = tint),
    ) {
        Icon(imageVector = icon, contentDescription = description, modifier = Modifier.size(IconSize))
    }
}

private fun shareText(context: Context, text: String) {
    val send = Intent(Intent.ACTION_SEND).apply {
        type = "text/plain"
        putExtra(Intent.EXTRA_TEXT, text)
    }
    val chooser = Intent.createChooser(send, null)
    // Outside an activity the share sheet needs a task of its own.
    if (context.findActivity() == null) chooser.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    context.startActivity(chooser)
}

internal tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

private const val CopiedDurationMs = 1_500L
private val IconSize = 18.dp
