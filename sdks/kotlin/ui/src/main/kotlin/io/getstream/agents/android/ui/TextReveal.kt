package io.getstream.agents.android.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import kotlinx.coroutines.delay

/**
 * Text that grows a little at a time, so thoughts that arrive in bursts read as a steady stream.
 *
 * While [animated], text that carries on from what is shown is revealed half of the backlog ten
 * times a second: each step parses the Markdown again, so steps are few. Text that is
 * replaced, or not animated, shows at once.
 */
@Composable
internal fun rememberRevealedText(text: String, animated: Boolean): State<String> {
    val shown = remember { mutableStateOf(text) }
    LaunchedEffect(text, animated) {
        if (!animated || !text.startsWith(shown.value)) {
            shown.value = text
            return@LaunchedEffect
        }
        while (shown.value.length < text.length) {
            delay(RevealFrameMs)
            shown.value = revealStep(shown.value, text)
        }
    }
    return shown
}

/** What shows of [target] a step after [shown]: half of the backlog, at least one character. */
internal fun revealStep(shown: String, target: String): String {
    if (shown.length >= target.length) return target
    var end = shown.length + maxOf(1, (target.length - shown.length) / 2)
    // Never split a surrogate pair.
    if (end < target.length && Character.isHighSurrogate(target[end - 1])) end += 1
    return target.substring(0, end)
}

// A step ten times a second.
private const val RevealFrameMs = 1000L / 10
