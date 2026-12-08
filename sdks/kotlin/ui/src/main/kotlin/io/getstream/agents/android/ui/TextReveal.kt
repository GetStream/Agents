package io.getstream.agents.android.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.delay

/**
 * Text that types out as it streams in.
 *
 * While [reveal] is true, every addition to [text] is shown word by word. A new text that does not
 * continue the previous one starts again from the beginning. When [reveal] turns false mid-way, the
 * rest is still typed out; otherwise the full text shows at once.
 *
 * [reveal] stays in effect for a moment after it turns false, so a reply whose last words arrive in
 * the same update that finishes it still types them out.
 */
@Composable
internal fun rememberRevealedText(
    text: String,
    reveal: Boolean,
    chunkDelayMs: Long = 30,
): State<String> {
    var writing by remember { mutableStateOf(reveal) }
    LaunchedEffect(reveal) {
        if (reveal) {
            writing = true
        } else {
            delay(WritingTailMs)
            writing = false
        }
    }

    val displayed = remember { mutableStateOf(if (writing) "" else text) }
    var previousText by remember { mutableStateOf("") }
    var previousWriting by remember { mutableStateOf(writing) }

    LaunchedEffect(text, writing) {
        val stoppedWriting = previousWriting && !writing
        previousWriting = writing
        val from = revealStart(
            previousText = previousText,
            displayedText = displayed.value,
            text = text,
            writing = writing,
            stoppedWriting = stoppedWriting,
        )
        previousText = text
        if (from == null) {
            displayed.value = text
        } else {
            revealText(from, text, chunkDelayMs) { displayed.value = it }
        }
    }
    return displayed
}

/**
 * Where typing [text] starts from, or `null` when it shows at once.
 *
 * While [writing], a continuation of [previousText] types on from [displayedText] and anything else
 * types from the beginning. Once writing stopped, only a continuation that was still being typed is
 * finished off.
 */
internal fun revealStart(
    previousText: String,
    displayedText: String,
    text: String,
    writing: Boolean,
    stoppedWriting: Boolean,
): String? {
    val continues = displayedText.length < text.length && text.startsWith(displayedText)
    return when {
        !writing -> if (stoppedWriting && continues) displayedText else null
        text.isEmpty() -> null
        previousText.isEmpty() || !text.startsWith(previousText) -> ""
        text.length > previousText.length && continues -> displayedText
        else -> null
    }
}

/** Shows [fullText] chunk by chunk, starting from [currentText]. */
internal suspend fun revealText(
    currentText: String,
    fullText: String,
    chunkDelayMs: Long,
    onUpdate: (String) -> Unit,
) {
    val builder = StringBuilder(currentText)
    for (chunk in revealChunks(fullText.substring(currentText.length))) {
        builder.append(chunk)
        onUpdate(builder.toString())
        delay(chunkDelayMs)
    }
}

/** Splits [text] into runs of words and of whitespace, each line break its own chunk. */
internal fun revealChunks(text: String): List<String> {
    if (text.isEmpty()) return emptyList()
    val chunks = ArrayList<String>()
    val lines = text.split('\n')
    lines.forEachIndexed { index, line ->
        WordSplitRegex.findAll(line).mapTo(chunks) { it.value }
        if (index < lines.lastIndex) chunks += "\n"
    }
    return chunks
}

private val WordSplitRegex = Regex("""\s+|\S+""")

/** How long a reply keeps typing after it finishes, for text that came with the end. */
private const val WritingTailMs = 100L
