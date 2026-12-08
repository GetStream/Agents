@file:Suppress("MagicNumber")

package io.getstream.agents.android.compose

import android.provider.Settings
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.unit.dp

/** Themeable corner shapes used across Stream AI Compose components. */
@Immutable
public data class StreamAIShapes(
    public val composer: Shape = RoundedCornerShape(28.dp),
    public val userBubble: Shape = RoundedCornerShape(20.dp),
    public val imageAttachment: Shape = RoundedCornerShape(16.dp),
    public val queuedAttachment: Shape = RoundedCornerShape(12.dp),
    public val fileChip: Shape = RoundedCornerShape(14.dp),
    public val suggestionChip: Shape = RoundedCornerShape(16.dp),
    public val sourceChip: Shape = RoundedCornerShape(10.dp),
    public val reasoningCard: Shape = RoundedCornerShape(12.dp),
    public val latexBlock: Shape = RoundedCornerShape(14.dp),
    public val toolCallCard: Shape = RoundedCornerShape(12.dp),
    public val toolActionCard: Shape = RoundedCornerShape(16.dp),
    public val banner: Shape = RoundedCornerShape(16.dp),
    public val errorCard: Shape = RoundedCornerShape(24.dp),
    public val captionBand: Shape = RoundedCornerShape(10.dp),
)

/** Provides the active [StreamAIShapes] down the composition tree. */
public val LocalStreamAIShapes: ProvidableCompositionLocal<StreamAIShapes> =
    staticCompositionLocalOf { StreamAIShapes() }

/**
 * Curated Light and Dark Material 3 color schemes and [StreamAIShapes] for Stream AI components.
 *
 * Stream's AI UI components ([AgentSessionScreen], [MessageList], [MessageComposer], [Suggestions],
 * [VoiceGlow], [VoiceWave], [ToolApprovalCard]) read colors from `MaterialTheme.colorScheme` and
 * shapes from [LocalStreamAIShapes], so wrapping a screen in [StreamAITheme] gives every component
 * Stream's neutral AI palette automatically instead of default Material baseline purple.
 *
 * Wrapping in [StreamAITheme] is optional: if omitted, every component falls back cleanly to your
 * app's surrounding [MaterialTheme] and default [StreamAIShapes].
 */
@Composable
public fun StreamAITheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    colorScheme: ColorScheme = if (darkTheme) {
        StreamAIThemeDefaults.darkColorScheme()
    } else {
        StreamAIThemeDefaults.lightColorScheme()
    },
    typography: Typography = MaterialTheme.typography,
    shapes: StreamAIShapes = StreamAIThemeDefaults.shapes(),
    content: @Composable () -> Unit,
) {
    CompositionLocalProvider(LocalStreamAIShapes provides shapes) {
        MaterialTheme(
            colorScheme = colorScheme,
            typography = typography,
            content = content,
        )
    }
}

/** Default color palettes and shapes used by [StreamAITheme]. */
public object StreamAIThemeDefaults {
    private val Blue600 = Color(0xFF0169CC)
    private val Blue400 = Color(0xFF339CFF)
    private val White = Color(0xFFFFFFFF)
    private val Grey100 = Color(0xFFF3F3F3)
    private val Grey200 = Color(0xFFECECEC)
    private val Grey500 = Color(0xFF5D5D5D)
    private val Grey600 = Color(0xFF424242)
    private val Grey700 = Color(0xFF2F2F2F)
    private val Grey800 = Color(0xFF212121)
    private val Grey900 = Color(0xFF0D0D0D)
    private val Red500 = Color(0xFFE02E2A)
    private val BlueGrey40 = Color(0xFF6B7280)
    private val BlueGrey80 = Color(0xFF9CA3AF)

    private val DefaultLightColorScheme: ColorScheme = lightColorScheme(
        primary = Blue600,
        onPrimary = White,
        secondary = BlueGrey40,
        onSecondary = White,
        secondaryContainer = Blue600.copy(alpha = 0.1f),
        onSecondaryContainer = Blue600,
        background = White,
        onBackground = Grey900,
        surface = White,
        onSurface = Grey900,
        surfaceVariant = Grey200,
        onSurfaceVariant = Grey500,
        surfaceContainer = Grey100,
        surfaceContainerHigh = Grey200,
        outline = Grey900.copy(alpha = 0.1f),
        outlineVariant = Grey900.copy(alpha = 0.1f),
        error = Red500,
        onError = White,
    )

    private val DefaultDarkColorScheme: ColorScheme = darkColorScheme(
        primary = Blue400,
        onPrimary = White,
        secondary = BlueGrey80,
        onSecondary = White,
        secondaryContainer = Blue400.copy(alpha = 0.2f),
        onSecondaryContainer = Blue400,
        background = Grey800,
        onBackground = White,
        surface = Grey800,
        onSurface = White,
        surfaceVariant = Grey600,
        onSurfaceVariant = Grey100,
        surfaceContainer = Grey700,
        surfaceContainerHigh = Grey600,
        outline = White.copy(alpha = 0.15f),
        outlineVariant = White.copy(alpha = 0.15f),
        error = Red500,
        onError = White,
    )

    private val DefaultShapes: StreamAIShapes = StreamAIShapes()

    public fun lightColorScheme(): ColorScheme = DefaultLightColorScheme

    public fun darkColorScheme(): ColorScheme = DefaultDarkColorScheme

    public fun shapes(): StreamAIShapes = DefaultShapes
}

/**
 * Returns `false` when the user has disabled animations via `Settings.Global.ANIMATOR_DURATION_SCALE`
 * (reduced motion / accessibility setting), so Compose animations and frame loops are skipped.
 */
@Composable
internal fun rememberAnimationsEnabled(): Boolean {
    if (LocalInspectionMode.current) return true
    val context = LocalContext.current
    return remember(context) {
        runCatching {
            Settings.Global.getFloat(
                context.contentResolver,
                Settings.Global.ANIMATOR_DURATION_SCALE,
                1f,
            ) > 0f
        }.getOrDefault(true)
    }
}
