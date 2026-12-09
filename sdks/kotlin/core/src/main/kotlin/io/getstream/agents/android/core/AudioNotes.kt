package io.getstream.agents.android.core

import android.content.Context
import android.net.Uri
import android.util.Base64
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * Encodes local audio recordings (voice notes) as base64 data URIs accepted by the router's
 * `CreateResponseRequest.audio` field (at most [MAX_BYTES] bytes).
 */
public object AudioNotes {
    /** Maximum audio clip size accepted by the router (8 MiB). */
    public const val MAX_BYTES: Int = 8 * 1024 * 1024

    /** Encodes raw audio [bytes] with [mimeType] into an [AudioSource] data URI. */
    public fun fromBytes(bytes: ByteArray, mimeType: String = "audio/mp4"): AudioSource {
        if (bytes.isEmpty()) {
            throw AgentsException.Configuration("audio note is empty")
        }
        if (bytes.size > MAX_BYTES) {
            throw AgentsException.Configuration(
                "audio note is ${bytes.size} bytes, exceeding the ${MAX_BYTES / (1024 * 1024)} MiB limit",
            )
        }
        val cleanMime = mimeType.ifBlank { "audio/mp4" }
        return AudioSource("data:$cleanMime;base64," + Base64.encodeToString(bytes, Base64.NO_WRAP))
    }

    /** Reads [uri] on [Dispatchers.IO] and encodes it into an [AudioSource] data URI. */
    public suspend fun source(
        context: Context,
        uri: Uri,
        mimeType: String? = null,
    ): AudioSource = withContext(Dispatchers.IO) {
        val resolvedMime = mimeType
            ?: context.contentResolver.getType(uri)
            ?: inferAudioMime(uri)
            ?: "audio/mp4"
        val bytes = try {
            context.contentResolver.openInputStream(uri)?.use { it.readBytes() }
        } catch (e: IOException) {
            throw AgentsException.Configuration("couldn't read audio note ${uri.lastPathSegment ?: uri}: ${e.message}")
        } ?: throw AgentsException.Configuration("couldn't open audio note ${uri.lastPathSegment ?: uri}")
        fromBytes(bytes, resolvedMime)
    }

    /** Returns true when [uri] resolves to an audio MIME type or common audio file extension. */
    public fun isAudioUri(context: Context, uri: Uri): Boolean {
        val mime = context.contentResolver.getType(uri)
        if (mime != null) return mime.startsWith("audio/")
        return inferAudioMime(uri) != null
    }

    private fun inferAudioMime(uri: Uri): String? {
        val path = uri.lastPathSegment?.lowercase().orEmpty()
        return when {
            path.endsWith(".m4a") || path.endsWith(".mp4") -> "audio/mp4"
            path.endsWith(".mp3") -> "audio/mpeg"
            path.endsWith(".wav") -> "audio/wav"
            path.endsWith(".ogg") || path.endsWith(".opus") -> "audio/ogg"
            path.endsWith(".webm") -> "audio/webm"
            path.endsWith(".aac") -> "audio/aac"
            else -> null
        }
    }
}
