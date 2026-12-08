@file:Suppress("MagicNumber")

package io.getstream.agents.android.ui

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.Mic
import androidx.compose.material.icons.rounded.Stop
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.util.Locale

/**
 * Pill-styled AI message composer with send/stop controls, photo attachment picker, queued
 * attachment preview chips, and optional Android voice dictation.
 */
@Composable
public fun MessageComposer(
    state: AgentSessionState,
    modifier: Modifier = Modifier,
    placeholder: String = stringResource(R.string.stream_ai_composer_placeholder),
    enableAttachments: Boolean = true,
    enableVoiceDictation: Boolean = true,
    leadingActions: (@Composable RowScope.() -> Unit)? = null,
    trailingActions: (@Composable RowScope.() -> Unit)? = null,
    reasoningEffort: String? = null,
) {
    val context = LocalContext.current
    val isPreview = LocalInspectionMode.current
    val status by state.status.collectAsStateWithLifecycle()
    val isBusy = status.isBusy

    var draft by rememberSaveable { mutableStateOf("") }
    var attachedUris by remember { mutableStateOf<List<Uri>>(emptyList()) }
    var isListening by remember { mutableStateOf(false) }
    var dictationPrefix by remember { mutableStateOf("") }
    var speechRecognizer by remember { mutableStateOf<SpeechRecognizer?>(null) }

    val canSend = draft.isNotBlank() || attachedUris.isNotEmpty()

    val dictationAvailable = remember(context, isPreview) {
        !isPreview && runCatching { SpeechRecognizer.isRecognitionAvailable(context) }.getOrDefault(false)
    }

    val remainingAttachments = MaxAttachments - attachedUris.size
    val photoPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickVisualMedia(),
    ) { uri ->
        attachedUris = mergeAttachments(attachedUris, listOfNotNull(uri), MaxAttachments)
    }
    val multiPhotoPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickMultipleVisualMedia(MaxAttachments),
    ) { uris ->
        attachedUris = mergeAttachments(attachedUris, uris, MaxAttachments)
    }

    fun pickPhotos() {
        // The multi-picker needs a limit of at least 2, so the last free slot uses the single one.
        if (remainingAttachments >= 2) {
            multiPhotoPicker.launch(
                PickVisualMediaRequest(
                    mediaType = ActivityResultContracts.PickVisualMedia.ImageOnly,
                    maxItems = remainingAttachments,
                ),
            )
        } else if (remainingAttachments == 1) {
            photoPicker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
        }
    }

    fun stopDictation() {
        isListening = false
        runCatching { speechRecognizer?.stopListening() }
    }

    fun appendDictated(prefix: String, spoken: String): String {
        val clean = spoken.trim()
        if (clean.isEmpty()) return prefix
        return if (prefix.isBlank()) clean else "${prefix.trimEnd()} $clean"
    }

    val currentDraft by rememberUpdatedState(draft)

    fun startDictation() {
        if (!dictationAvailable) return
        val recognizer = speechRecognizer ?: runCatching {
            SpeechRecognizer.createSpeechRecognizer(context.applicationContext)
        }.getOrNull()?.also { created ->
            created.setRecognitionListener(
                object : RecognitionListener {
                    override fun onReadyForSpeech(params: Bundle?) {
                        isListening = true
                    }

                    override fun onBeginningOfSpeech() = Unit
                    override fun onRmsChanged(rmsdB: Float) = Unit
                    override fun onBufferReceived(buffer: ByteArray?) = Unit
                    override fun onEndOfSpeech() {
                        isListening = false
                    }

                    override fun onError(error: Int) {
                        isListening = false
                    }

                    override fun onPartialResults(partialResults: Bundle?) {
                        val spoken = partialResults
                            ?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)
                            ?.firstOrNull()
                            .orEmpty()
                        if (spoken.isNotBlank()) {
                            draft = appendDictated(dictationPrefix, spoken)
                        }
                    }

                    override fun onResults(results: Bundle?) {
                        isListening = false
                        val spoken = results
                            ?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)
                            ?.firstOrNull()
                            .orEmpty()
                        if (spoken.isNotBlank()) {
                            draft = appendDictated(dictationPrefix, spoken)
                        }
                    }

                    override fun onEvent(eventType: Int, params: Bundle?) = Unit
                },
            )
            speechRecognizer = created
        } ?: return

        dictationPrefix = currentDraft
        val intent = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
            putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            putExtra(RecognizerIntent.EXTRA_LANGUAGE, Locale.getDefault())
            putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true)
        }
        val started = runCatching {
            recognizer.startListening(intent)
            true
        }.getOrDefault(false)
        isListening = started
    }

    val requestAudioPermission = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) startDictation()
    }

    fun toggleDictation() {
        if (isListening) {
            stopDictation()
            return
        }
        val granted = ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.RECORD_AUDIO,
        ) == PackageManager.PERMISSION_GRANTED
        if (granted) {
            startDictation()
        } else {
            requestAudioPermission.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            runCatching { speechRecognizer?.destroy() }
            speechRecognizer = null
        }
    }

    fun submit() {
        val textToSend = draft.trim()
        val attachmentsToSend = attachedUris
        if (textToSend.isEmpty() && attachmentsToSend.isEmpty()) return
        if (isListening) stopDictation()
        draft = ""
        attachedUris = emptyList()
        state.createResponse(textToSend, attachmentsToSend, reasoningEffort = reasoningEffort)
    }

    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val pillBorder = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }
    val textStyle = MaterialTheme.typography.bodyLarge.copy(
        color = MaterialTheme.colorScheme.onSurface,
    )

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (attachedUris.isNotEmpty()) {
            LazyRow(
                modifier = Modifier.fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(
                    items = attachedUris,
                    key = { it.toString() },
                ) { uri ->
                    QueuedAttachmentChip(
                        uri = uri,
                        onRemove = { attachedUris = attachedUris.filterNot { it == uri } },
                    )
                }
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (leadingActions != null) {
                leadingActions()
            } else if (enableAttachments) {
                Box(
                    modifier = Modifier.size(44.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Surface(
                        onClick = { pickPhotos() },
                        enabled = !isBusy && remainingAttachments > 0,
                        shape = CircleShape,
                        color = Color.Transparent,
                        modifier = Modifier.requiredSize(48.dp),
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Box(
                                modifier = Modifier
                                    .size(44.dp)
                                    .clip(CircleShape)
                                    .background(MaterialTheme.colorScheme.surfaceContainerHigh),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.Add,
                                    contentDescription = stringResource(R.string.stream_ai_composer_attach_photo),
                                    tint = if (isBusy || remainingAttachments <= 0) {
                                        MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.4f)
                                    } else {
                                        MaterialTheme.colorScheme.onSurface
                                    },
                                    modifier = Modifier.size(22.dp),
                                )
                            }
                        }
                    }
                }
            }

            Surface(
                modifier = Modifier.weight(1f),
                shape = LocalStreamAIShapes.current.composer,
                color = MaterialTheme.colorScheme.surfaceContainerLow,
                border = pillBorder,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 16.dp, end = 6.dp, top = 5.dp, bottom = 5.dp),
                    verticalAlignment = Alignment.Bottom,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .padding(vertical = 7.dp),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        if (draft.isEmpty()) {
                            Text(
                                text = if (isListening) {
                                    stringResource(R.string.stream_ai_composer_listening)
                                } else {
                                    placeholder
                                },
                                style = MaterialTheme.typography.bodyLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        BasicTextField(
                            value = draft,
                            onValueChange = { draft = it },
                            modifier = Modifier.fillMaxWidth(),
                            textStyle = textStyle,
                            cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                            maxLines = 6,
                            keyboardOptions = KeyboardOptions(
                                capitalization = KeyboardCapitalization.Sentences,
                                imeAction = ImeAction.Send,
                            ),
                            keyboardActions = KeyboardActions(
                                onSend = {
                                    if (!isBusy && canSend) submit()
                                },
                            ),
                        )
                    }

                    trailingActions?.invoke(this)

                    when {
                        isBusy -> {
                            ComposerActionCircle(
                                onClick = { state.interrupt() },
                                containerColor = MaterialTheme.colorScheme.onSurface,
                                contentColor = MaterialTheme.colorScheme.surface,
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.Stop,
                                    contentDescription = stringResource(R.string.stream_ai_composer_stop_generating),
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                        canSend -> {
                            ComposerActionCircle(
                                onClick = ::submit,
                                containerColor = MaterialTheme.colorScheme.primary,
                                contentColor = MaterialTheme.colorScheme.onPrimary,
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.ArrowUpward,
                                    contentDescription = stringResource(R.string.stream_ai_composer_send_message),
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                        }
                        enableVoiceDictation && dictationAvailable -> {
                            ComposerActionCircle(
                                onClick = ::toggleDictation,
                                containerColor = if (isListening) {
                                    MaterialTheme.colorScheme.error
                                } else {
                                    Color.Transparent
                                },
                                contentColor = if (isListening) {
                                    MaterialTheme.colorScheme.onError
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant
                                },
                            ) {
                                Icon(
                                    imageVector = if (isListening) Icons.Rounded.GraphicEq else Icons.Rounded.Mic,
                                    contentDescription = stringResource(
                                        if (isListening) {
                                            R.string.stream_ai_composer_stop_dictation
                                        } else {
                                            R.string.stream_ai_composer_voice_dictation
                                        },
                                    ),
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                        }
                        else -> {
                            ComposerActionCircle(
                                onClick = {},
                                enabled = false,
                                containerColor = MaterialTheme.colorScheme.surfaceVariant,
                                contentColor = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.45f),
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.ArrowUpward,
                                    contentDescription = stringResource(R.string.stream_ai_composer_send_message),
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ComposerActionCircle(
    onClick: () -> Unit,
    containerColor: Color,
    contentColor: Color,
    enabled: Boolean = true,
    content: @Composable () -> Unit,
) {
    // Keep the 36 dp layout footprint while expanding the interactive touch target to 48 dp.
    // Material 3's minimumInteractiveComponentSize() does not work here because an outer .size(36.dp) wins.
    Box(
        modifier = Modifier.size(36.dp),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            onClick = onClick,
            enabled = enabled,
            shape = CircleShape,
            color = Color.Transparent,
            contentColor = contentColor,
            modifier = Modifier.requiredSize(48.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Box(
                    modifier = Modifier
                        .size(36.dp)
                        .clip(CircleShape)
                        .background(containerColor),
                    contentAlignment = Alignment.Center,
                ) {
                    content()
                }
            }
        }
    }
}

@Composable
private fun QueuedAttachmentChip(
    uri: Uri,
    onRemove: () -> Unit,
) {
    val bitmap by rememberAsyncImageBitmap(uri)
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    Box(modifier = Modifier.size(64.dp)) {
        Surface(
            modifier = Modifier
                .fillMaxSize()
                .padding(top = 4.dp, end = 4.dp),
            shape = LocalStreamAIShapes.current.queuedAttachment,
            color = MaterialTheme.colorScheme.surfaceContainerHigh,
            border = border,
        ) {
            val loaded = bitmap
            if (loaded != null) {
                Image(
                    bitmap = loaded,
                    contentDescription = stringResource(R.string.stream_ai_composer_attached_photo),
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            } else {
                Box(contentAlignment = Alignment.Center) {
                    Icon(
                        imageVector = Icons.Rounded.Image,
                        contentDescription = stringResource(R.string.stream_ai_composer_attached_photo),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
        }

        Box(
            modifier = Modifier
                .align(Alignment.TopEnd)
                .size(20.dp),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                onClick = onRemove,
                shape = CircleShape,
                color = Color.Transparent,
                modifier = Modifier.requiredSize(48.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Box(
                        modifier = Modifier
                            .size(20.dp)
                            .clip(CircleShape)
                            .background(MaterialTheme.colorScheme.onSurface),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Close,
                            contentDescription = stringResource(R.string.stream_ai_composer_remove_attachment),
                            tint = MaterialTheme.colorScheme.surface,
                            modifier = Modifier.size(13.dp),
                        )
                    }
                }
            }
        }
    }
}

/** How many photos one message can carry. */
private const val MaxAttachments = 3

/** [current] plus the [picked] items it lacks, up to [max] in all. */
internal fun <T> mergeAttachments(current: List<T>, picked: List<T>, max: Int): List<T> =
    (current + picked).distinct().take(max.coerceAtLeast(current.size))
