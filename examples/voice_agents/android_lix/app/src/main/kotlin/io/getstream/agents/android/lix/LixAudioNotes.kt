@file:Suppress("MagicNumber")

package io.getstream.agents.android.lix

import android.media.MediaPlayer
import android.net.Uri
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import io.getstream.agents.android.compose.MessageAttachment
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext

@Immutable
internal data class LixAudioNote(
    val uri: Uri? = null,
    val durationMs: Long = 0L,
    val waveform: List<Float> = DefaultLixAudioNoteWaveform,
    val mimeType: String = "audio/mp4",
)

internal fun LixAudioNote.toAttachment(name: String? = null): MessageAttachment =
    MessageAttachment(
        kind = MessageAttachment.Kind.Audio,
        uri = uri,
        name = name ?: "voice-note.m4a",
        mimeType = mimeType,
        extraData = buildMap {
            if (durationMs > 0L) put("duration", durationMs)
            if (waveform.isNotEmpty()) put("waveform", waveform)
        },
    )

internal fun MessageAttachment.toLixAudioNote(): LixAudioNote? {
    val isAudio = kind == MessageAttachment.Kind.Audio || mimeType?.startsWith("audio/") == true
    if (!isAudio) return null
    val duration = when (val raw = extraData["duration"]) {
        is Number -> raw.toLong()
        else -> 0L
    }
    val waveform = parseWaveform(extraData["waveform"]) ?: DefaultLixAudioNoteWaveform
    return LixAudioNote(
        uri = uri,
        durationMs = duration,
        waveform = waveform,
        mimeType = mimeType ?: "audio/mp4",
    )
}

private val LixAudioNoteBubbleShape = RoundedCornerShape(24.dp)

@Composable
internal fun LixAudioNoteBubble(
    note: LixAudioNote,
    modifier: Modifier = Modifier,
    containerColor: Color = MaterialTheme.colorScheme.primary,
    contentColor: Color = MaterialTheme.colorScheme.onPrimary,
    buttonColor: Color = contentColor,
    buttonIconColor: Color = containerColor,
) {
    val context = LocalContext.current.applicationContext
    var isPlaying by remember(note.uri) { mutableStateOf(false) }
    val progressState = remember(note.uri) { mutableFloatStateOf(0f) }
    var player by remember(note.uri) { mutableStateOf<MediaPlayer?>(null) }

    DisposableEffect(note.uri) {
        onDispose {
            runCatching { player?.release() }
            player = null
        }
    }

    LaunchedEffect(isPlaying, note.uri) {
        if (!isPlaying) return@LaunchedEffect
        val uri = note.uri
        if (uri != null) {
            val active = player ?: try {
                withContext(Dispatchers.IO) {
                    val prepared = MediaPlayer()
                    try {
                        prepared.setDataSource(context, uri)
                        prepared.prepare()
                        prepared
                    } catch (e: Throwable) {
                        runCatching { prepared.release() }
                        throw e
                    }
                }.apply {
                    setOnCompletionListener {
                        isPlaying = false
                        progressState.floatValue = 0f
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Throwable) {
                null
            }
            if (active == null) {
                isPlaying = false
                return@LaunchedEffect
            }
            player = active
            active.start()
            while (isActive && isPlaying) {
                val duration = active.duration.coerceAtLeast(1)
                progressState.floatValue = (active.currentPosition.toFloat() / duration).coerceIn(0f, 1f)
                delay(50L)
            }
            if (!isPlaying && runCatching { active.isPlaying }.getOrDefault(false)) {
                runCatching { active.pause() }
            }
        } else {
            val totalMs = note.durationMs.takeIf { it > 0L } ?: 4_000L
            val stepMs = 50L
            while (isActive && isPlaying) {
                delay(stepMs)
                val next = progressState.floatValue + stepMs.toFloat() / totalMs.toFloat()
                if (next >= 1f) {
                    progressState.floatValue = 0f
                    isPlaying = false
                } else {
                    progressState.floatValue = next
                }
            }
        }
    }

    val bars = remember(note.waveform) { resampleWaveform(note.waveform, count = 23) }
    val playedColor = contentColor
    val unplayedColor = remember(contentColor) { contentColor.copy(alpha = 0.42f) }
    val idleColor = remember(contentColor) { contentColor.copy(alpha = 0.9f) }

    Surface(
        onClick = { isPlaying = !isPlaying },
        modifier = modifier,
        shape = LixAudioNoteBubbleShape,
        color = containerColor,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(28.dp)
                    .clip(CircleShape)
                    .background(buttonColor),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = if (isPlaying) Icons.Rounded.Pause else Icons.Rounded.PlayArrow,
                    contentDescription = if (isPlaying) "Pause audio note" else "Play audio note",
                    tint = buttonIconColor,
                    modifier = Modifier.size(17.dp),
                )
            }
            val waveformWidth = (bars.size * 2 + (bars.size - 1).coerceAtLeast(0) * 3).dp
            Canvas(
                modifier = Modifier
                    .width(waveformWidth)
                    .height(26.dp),
            ) {
                val progress = progressState.floatValue
                val barWidthPx = 2.dp.toPx()
                val gapPx = 3.dp.toPx()
                val minHeightPx = 4.dp.toPx()
                val extraHeightPx = 22.dp.toPx()
                val corner = CornerRadius(barWidthPx / 2f, barWidthPx / 2f)
                val count = bars.size
                for (index in 0 until count) {
                    val amp = bars[index].coerceIn(0f, 1f)
                    val barHeight = minHeightPx + amp * extraHeightPx
                    val x = index * (barWidthPx + gapPx)
                    val y = (size.height - barHeight) / 2f
                    val fraction = (index + 1).toFloat() / count.toFloat()
                    val color = when {
                        isPlaying && fraction <= progress -> playedColor
                        isPlaying -> unplayedColor
                        else -> idleColor
                    }
                    drawRoundRect(
                        color = color,
                        topLeft = Offset(x, y),
                        size = Size(barWidthPx, barHeight),
                        cornerRadius = corner,
                    )
                }
            }
        }
    }
}

private fun parseWaveform(raw: Any?): List<Float>? = when (raw) {
    is List<*> -> raw.mapNotNull { (it as? Number)?.toFloat()?.coerceIn(0f, 1f) }.takeIf { it.isNotEmpty() }
    is FloatArray -> raw.map { it.coerceIn(0f, 1f) }.takeIf { it.isNotEmpty() }
    else -> null
}

private fun resampleWaveform(samples: List<Float>, count: Int): List<Float> {
    if (samples.isEmpty() || count <= 0) return DefaultLixAudioNoteWaveform
    if (samples.size == count) return samples
    return List(count) { i ->
        val pos = i.toFloat() / count * samples.size
        samples[pos.toInt().coerceIn(0, samples.lastIndex)]
    }
}

private val DefaultLixAudioNoteWaveform: List<Float> = listOf(
    0.15f, 0.38f, 0.69f, 0.31f, 0.85f, 0.54f, 1.0f, 0.46f,
    0.77f, 0.35f, 0.92f, 0.62f, 0.42f, 0.77f, 0.27f, 0.58f,
    0.85f, 0.38f, 0.54f, 0.23f, 0.46f, 0.31f, 0.19f,
)
