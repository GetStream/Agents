package io.getstream.agents.androidassistant

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.util.Base64
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.ImageSource
import java.io.ByteArrayOutputStream
import java.io.IOException
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal object Photos {
    const val LONGEST_SIDE = 1280
    private const val JPEG_QUALITY = 70

    suspend fun sources(context: Context, photos: Collection<Uri>): List<ImageSource> = withContext(Dispatchers.IO) {
        photos.map { photo ->
            val image = decode(context, photo) ?: throw AgentsException.Configuration(
                "${photo.lastPathSegment ?: photo} is not a photo: the agent takes only photos",
            )
            val jpeg = ByteArrayOutputStream().use {
                image.compress(Bitmap.CompressFormat.JPEG, JPEG_QUALITY, it)
                it.toByteArray()
            }
            image.recycle()
            ImageSource("data:image/jpeg;base64," + Base64.encodeToString(jpeg, Base64.NO_WRAP))
        }
    }

    private fun decode(context: Context, photo: Uri): Bitmap? = try {
        if (Build.VERSION.SDK_INT >= 28) {
            ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, photo)) { decoder, info, _ ->
                val scale = scale(info.size.width, info.size.height)
                decoder.setTargetSize((info.size.width * scale).roundToInt(), (info.size.height * scale).roundToInt())
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            }
        } else {
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            context.contentResolver.openInputStream(photo)?.use { BitmapFactory.decodeStream(it, null, bounds) }
            val sample = Integer.highestOneBit(max(1, (1 / scale(bounds.outWidth, bounds.outHeight)).toInt()))
            val decoded = context.contentResolver.openInputStream(photo)?.use {
                BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = sample })
            }
            decoded?.let {
                val scale = scale(it.width, it.height)
                if (scale >= 1f) {
                    it
                } else {
                    Bitmap.createScaledBitmap(it, (it.width * scale).roundToInt(), (it.height * scale).roundToInt(), true)
                        .also { _ -> it.recycle() }
                }
            }
        }
    } catch (_: IOException) {
        null
    }

    fun scale(width: Int, height: Int): Float =
        if (width <= 0 || height <= 0) 1f else minOf(1f, LONGEST_SIDE.toFloat() / max(width, height))
}
