@file:Suppress("MagicNumber")

package io.getstream.agents.android.compose

import android.content.Context
import android.media.MediaPlayer
import android.media.MediaRecorder
import android.net.Uri
import android.os.Build
import android.os.SystemClock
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
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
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
import io.getstream.chat.android.ai.compose.conversation.AIMessage
import io.getstream.chat.android.ai.compose.conversation.AIMessageAttachment
import java.io.File
import java.util.UUID
import kotlin.math.min
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Attachment kind used for voice notes in [AIMessageAttachment]. */
public val AUDIO_NOTE_ATTACHMENT_KIND: AIMessageAttachment.Kind = AIMessageAttachment.Kind("audio")

/**
 * A recorded or received voice note with normalized waveform amplitudes (`0f..1f`).
 */
@Immutable
public data class AIAudioNote(
    public val uri: Uri? = null,
    public val durationMs: Long = 0L,
    public val waveform: List<Float> = DefaultAudioNoteWaveform,
    public val mimeType: String = "audio/mp4",
)

/** Converts an [AIAudioNote] into an [AIMessageAttachment] for messages and previews. */
public fun AIAudioNote.toAttachment(name: String? = null): AIMessageAttachment =
    AIMessageAttachment(
        kind = AUDIO_NOTE_ATTACHMENT_KIND,
        uri = uri,
        name = name ?: "voice-note.m4a",
        mimeType = mimeType,
        extraData = buildMap {
            if (durationMs > 0L) put("duration", durationMs)
            if (waveform.isNotEmpty()) put("waveform", waveform)
        },
    )

/** Extracts an [AIAudioNote] when this attachment represents an audio clip / voice note. */
public fun AIMessageAttachment.toAudioNote(): AIAudioNote? {
    val isAudio = kind == AUDIO_NOTE_ATTACHMENT_KIND || mimeType?.startsWith("audio/") == true
    if (!isAudio) return null
    val duration = when (val raw = extraData["duration"]) {
        is Number -> raw.toLong()
        else -> 0L
    }
    val waveform = parseWaveform(extraData["waveform"]) ?: DefaultAudioNoteWaveform
    return AIAudioNote(
        uri = uri,
        durationMs = duration,
        waveform = waveform,
        mimeType = mimeType ?: "audio/mp4",
    )
}

/** Returns all audio notes attached to this [AIMessage]. */
public fun AIMessage.audioNotes(): List<AIAudioNote> =
    attachments.mapNotNull { it.toAudioNote() }

/**
 * Playable audio-note waveform pill.
 *
 * Uses Android's [MediaPlayer] when [note.uri] is present, and supports interactive play/pause
 * progress in offline `@Preview`s when [note.uri] is `null`.
 */
private val AudioNoteBubbleShape = RoundedCornerShape(24.dp)

@Composable
public fun AIAudioNoteBubble(
    note: AIAudioNote,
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
        shape = AudioNoteBubbleShape,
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
            // Drawn on a single Canvas so 20Hz playback progress triggers draw-only updates
            // with zero Compose recompositions or layout passes.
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

/**
 * Records AAC/M4A voice notes with live waveform metering for [AISessionState.sendAudioNote].
 *
 * Caller must hold `Manifest.permission.RECORD_AUDIO` before calling [start].
 */
@Stable
public class AIAudioNoteRecorder internal constructor(
    private val context: Context,
    private val scope: CoroutineScope,
) {
    private val _isRecording = MutableStateFlow(false)
    public val isRecording: StateFlow<Boolean> = _isRecording.asStateFlow()

    private val _elapsedMs = MutableStateFlow(0L)
    public val elapsedMs: StateFlow<Long> = _elapsedMs.asStateFlow()

    private val _amplitudes = MutableStateFlow<List<Float>>(emptyList())
    public val amplitudes: StateFlow<List<Float>> = _amplitudes.asStateFlow()

    private var recorder: MediaRecorder? = null
    private var outputFile: File? = null
    private var startedAtMs: Long = 0L
    private var meterJob: Job? = null

    /** Starts recording into a temporary `.m4a` file in the app cache directory. */
    public fun start(): Boolean {
        if (_isRecording.value) return true
        val dir = File(context.cacheDir, "stream_audio_notes").apply { mkdirs() }
        val file = File(dir, "note-${UUID.randomUUID()}.m4a")
        val mediaRecorder = try {
            @Suppress("DEPRECATION")
            val r = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                MediaRecorder(context)
            } else {
                MediaRecorder()
            }
            r.apply {
                setAudioSource(MediaRecorder.AudioSource.MIC)
                setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
                setAudioEncoder(MediaRecorder.AudioEncoder.AAC)
                setAudioEncodingBitRate(64_000)
                setAudioSamplingRate(44_100)
                setOutputFile(file.absolutePath)
                prepare()
                start()
            }
        } catch (_: Exception) {
            runCatching { file.delete() }
            return false
        }

        recorder = mediaRecorder
        outputFile = file
        startedAtMs = SystemClock.elapsedRealtime()
        _amplitudes.value = emptyList()
        _elapsedMs.value = 0L
        _isRecording.value = true

        meterJob?.cancel()
        meterJob = scope.launch {
            while (isActive && _isRecording.value) {
                val amp = runCatching { mediaRecorder.maxAmplitude }.getOrDefault(0)
                val normalized = min(1f, amp / 18_000f)
                _elapsedMs.value = SystemClock.elapsedRealtime() - startedAtMs
                _amplitudes.value = (_amplitudes.value + normalized).takeLast(64)
                delay(60L)
            }
        }
        return true
    }

    /** Stops recording and returns the finished [AIAudioNote], or `null` if nothing was recorded. */
    public fun stop(): AIAudioNote? {
        if (!_isRecording.value) return null
        val duration = (SystemClock.elapsedRealtime() - startedAtMs).coerceAtLeast(250L)
        val samples = _amplitudes.value.ifEmpty { DefaultAudioNoteWaveform }
        val file = outputFile
        releaseRecorder(deleteFile = false)
        if (file == null || !file.exists() || file.length() == 0L) return null
        return AIAudioNote(
            uri = Uri.fromFile(file),
            durationMs = duration,
            waveform = resampleWaveform(samples, count = 24),
            mimeType = "audio/mp4",
        )
    }

    /** Cancels any active recording and deletes the temporary audio file. */
    public fun cancel() {
        releaseRecorder(deleteFile = true)
    }

    private fun releaseRecorder(deleteFile: Boolean) {
        meterJob?.cancel()
        meterJob = null
        _isRecording.value = false
        val r = recorder
        recorder = null
        runCatching { r?.stop() }
        runCatching { r?.release() }
        val file = outputFile
        outputFile = null
        if (deleteFile) {
            runCatching { file?.delete() }
        }
    }
}

/** Remembers an [AIAudioNoteRecorder] and releases it cleanly when the composable leaves composition. */
@Composable
public fun rememberAIAudioNoteRecorder(): AIAudioNoteRecorder {
    val context = LocalContext.current.applicationContext
    val scope = rememberCoroutineScope()
    val recorder = remember(context) { AIAudioNoteRecorder(context, scope) }
    DisposableEffect(recorder) {
        onDispose { recorder.cancel() }
    }
    return recorder
}

private fun parseWaveform(raw: Any?): List<Float>? = when (raw) {
    is List<*> -> raw.mapNotNull { (it as? Number)?.toFloat()?.coerceIn(0f, 1f) }.takeIf { it.isNotEmpty() }
    is FloatArray -> raw.map { it.coerceIn(0f, 1f) }.takeIf { it.isNotEmpty() }
    else -> null
}

private fun resampleWaveform(samples: List<Float>, count: Int): List<Float> {
    if (samples.isEmpty() || count <= 0) return DefaultAudioNoteWaveform
    if (samples.size == count) return samples
    return List(count) { i ->
        val pos = i.toFloat() / count * samples.size
        samples[pos.toInt().coerceIn(0, samples.lastIndex)]
    }
}

internal val DefaultAudioNoteWaveform: List<Float> = listOf(
    0.15f, 0.38f, 0.69f, 0.31f, 0.85f, 0.54f, 1.0f, 0.46f,
    0.77f, 0.35f, 0.92f, 0.62f, 0.42f, 0.77f, 0.27f, 0.58f,
    0.85f, 0.38f, 0.54f, 0.23f, 0.46f, 0.31f, 0.19f,
)
