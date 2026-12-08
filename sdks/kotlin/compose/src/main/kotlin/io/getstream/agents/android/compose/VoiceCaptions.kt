package io.getstream.agents.android.compose

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import io.getstream.agents.android.core.Turn
import kotlin.math.min

/** Live caption line synchronized to the voice call. */
@Immutable
public data class VoiceCaption(
    public val text: String,
    public val isUser: Boolean,
    public val isVisible: Boolean = true,
)

/**
 * Reveals agent speech at the pace of its audio rather than dumping the entire written turn
 * before it is spoken, and fades captions out cleanly after talking stops.
 */
internal class VoiceCaptionTracker {
    private var lastCaption: VoiceCaption? = null
    private var turnId: String? = null
    private var spokenMillis = 0L
    private var lastAudible = Long.MIN_VALUE / 2
    private var lastChange = Long.MIN_VALUE / 2

    fun update(
        turn: Turn?,
        agentIsAudible: Boolean,
        agentIsAnswering: Boolean,
        now: Long,
        elapsed: Long,
    ): VoiceCaption? {
        val next = when {
            turn == null -> null
            turn.isAgent -> {
                if (turn.id != turnId) {
                    turnId = turn.id
                    spokenMillis = 0L
                }
                if (agentIsAudible) {
                    spokenMillis += elapsed
                    lastAudible = now
                }
                val isOver = spokenMillis > 0 && !agentIsAnswering && now - lastAudible > FINISHED_MILLIS
                val count = if (isOver) {
                    turn.text.length
                } else {
                    min(turn.text.length, (spokenMillis * PACE / 1000).toInt())
                }
                said(turn.text, count).takeIf { it.isNotEmpty() }?.let {
                    VoiceCaption(text = it, isUser = false, isVisible = true)
                }
            }
            else -> said(turn.text, turn.text.length).takeIf { it.isNotEmpty() }?.let {
                VoiceCaption(text = it, isUser = true, isVisible = true)
            }
        }

        if (next != null && (next.text != lastCaption?.text || next.isUser != lastCaption?.isUser)) {
            lastCaption = next
            lastChange = now
        }
        val visible = lastCaption != null && (agentIsAudible || now - lastChange < LINGER_MILLIS)
        return lastCaption?.copy(isVisible = visible)
    }

    internal companion object {
        private const val PACE = 15
        private const val LINGER_MILLIS = 2_500L
        private const val FINISHED_MILLIS = 1_500L

        fun said(text: String, count: Int): String {
            var said = text.take(count)
            if (count < text.length) {
                val space = said.indexOfLast { it.isWhitespace() }
                said = if (space >= 0) said.substring(0, space) else ""
            }
            return said.trim()
        }
    }
}

/**
 * Two-line subtitle band rendered at the bottom of [AgentVoiceScreen]. User speech is italicized
 * and reserves a fixed height so the voice orb never jumps as captions appear and fade.
 */
@Composable
public fun VoiceCaptions(
    caption: VoiceCaption?,
    modifier: Modifier = Modifier,
) {
    val animationsEnabled = rememberAnimationsEnabled()
    val targetAlpha = if (caption?.isVisible == true) 1f else 0f
    val alpha = if (animationsEnabled) {
        val animated by animateFloatAsState(
            targetValue = targetAlpha,
            animationSpec = tween(350),
            label = "voice-caption-alpha",
        )
        animated
    } else {
        targetAlpha
    }
    val style = MaterialTheme.typography.bodyLarge.copy(
        fontWeight = FontWeight.Medium,
        fontStyle = if (caption?.isUser == true) FontStyle.Italic else FontStyle.Normal,
        color = Color.White,
        textAlign = TextAlign.Center,
    )
    val measurer = rememberTextMeasurer()

    BoxWithConstraints(
        modifier = modifier
            .fillMaxWidth()
            .height(72.dp)
            .padding(horizontal = 16.dp),
        contentAlignment = Alignment.BottomCenter,
    ) {
        val width = constraints.maxWidth - with(LocalDensity.current) { BAND_PADDING.roundToPx() * 2 }
        val page = remember(caption?.text, style, width) {
            caption?.text?.let {
                lastTwoLines(
                    measurer.measure(it, style, constraints = Constraints(maxWidth = width.coerceAtLeast(0))),
                    it,
                )
            }
        }
        if (!page.isNullOrEmpty()) {
            Text(
                text = page,
                style = style,
                maxLines = 2,
                modifier = Modifier
                    .alpha(alpha)
                    .background(Color.Black.copy(alpha = 0.7f), LocalStreamAIShapes.current.captionBand)
                    .padding(horizontal = BAND_PADDING, vertical = 8.dp)
                    .semantics { liveRegion = LiveRegionMode.Polite },
            )
        }
    }
}

private fun lastTwoLines(layout: TextLayoutResult, text: String): String {
    val first = (layout.lineCount - 1) / 2 * 2
    return text.substring(layout.getLineStart(first)).trim()
}

private val BAND_PADDING = 14.dp
