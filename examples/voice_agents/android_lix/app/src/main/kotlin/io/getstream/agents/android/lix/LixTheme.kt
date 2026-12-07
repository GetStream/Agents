@file:Suppress("MagicNumber")

package io.getstream.agents.android.lix

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Menu
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.getstream.agents.android.compose.StreamAITheme
import io.getstream.agents.android.compose.StreamAIThemeDefaults

internal object LixColors {
    val Purple = Color(0xFF7B42F6)
    val Magenta = Color(0xFFC056E8)
    val Pink = Color(0xFFF39AC1)
    val SoftLavender = Color(0xFFEBDDFB)
    val PaleLavender = Color(0xFFF6F1FC)
    val Ink = Color(0xFF13131A)
    val Muted = Color(0xFF8B8B99)
    val SubtleBorder = Color(0xFFEAE5F3)
    val White = Color(0xFFFFFFFF)

    /** Branded color stops passed directly into Stream's audio-reactive `AIVoiceGlow`. */
    val OrbColors = listOf(Purple, Magenta, Pink)
    val OrbListeningColors = listOf(Magenta, Purple, Color(0xFF9F7AEA))
}

/**
 * Customizes [StreamAITheme] with LIX's soft lavender & ink brand tokens.
 */
@Composable
fun LixTheme(content: @Composable () -> Unit) {
    val colors = StreamAIThemeDefaults.lightColorScheme().copy(
        primary = LixColors.Ink,
        onPrimary = LixColors.White,
        secondary = LixColors.Purple,
        secondaryContainer = LixColors.PaleLavender,
        onSecondaryContainer = LixColors.Purple,
        background = LixColors.White,
        surface = LixColors.White,
        onSurface = LixColors.Ink,
        onSurfaceVariant = LixColors.Muted,
        surfaceContainer = LixColors.White,
        surfaceContainerHigh = LixColors.PaleLavender,
        outline = LixColors.SubtleBorder,
        outlineVariant = LixColors.SubtleBorder,
    )
    StreamAITheme(
        darkTheme = false,
        colorScheme = colors,
        content = content,
    )
}

/** Atmospheric lavender glow background matching Screens 1 & 3 of the LIX design. */
@Composable
fun LixGradientBackground(
    modifier: Modifier = Modifier,
    content: @Composable BoxScope.() -> Unit,
) {
    Box(
        modifier = modifier
            .fillMaxSize()
            .background(Color(0xFFFAF9FC))
            .background(
                Brush.radialGradient(
                    colors = listOf(LixColors.SoftLavender.copy(alpha = 0.85f), Color.Transparent),
                    center = Offset(900f, 320f),
                    radius = 900f,
                ),
            )
            .background(
                Brush.radialGradient(
                    colors = listOf(LixColors.Pink.copy(alpha = 0.28f), Color.Transparent),
                    center = Offset(820f, 1650f),
                    radius = 850f,
                ),
            ),
        content = content,
    )
}

/** Small layered purple-pink orb avatar shown beside LIX's assistant bubbles. */
@Composable
fun LixOrbAvatar(
    size: Dp = 28.dp,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .background(
                Brush.linearGradient(
                    colors = listOf(LixColors.Purple, LixColors.Magenta, LixColors.Pink),
                ),
            ),
    )
}

/** Minimal floating top bar with circular white icon buttons and optional centered title. */
@Composable
fun LixTopBar(
    title: String? = null,
    trailingIcon: ImageVector,
    trailingContentDescription: String,
    onMenuClick: () -> Unit = {},
    onTrailingClick: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .statusBarsPadding()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        LixCircleIconButton(
            icon = Icons.Rounded.Menu,
            contentDescription = "Menu",
            onClick = onMenuClick,
        )
        if (!title.isNullOrEmpty()) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
                color = LixColors.Ink,
            )
        }
        LixCircleIconButton(
            icon = trailingIcon,
            contentDescription = trailingContentDescription,
            onClick = onTrailingClick,
        )
    }
}

@Composable
internal fun LixCircleIconButton(
    icon: ImageVector,
    contentDescription: String,
    onClick: () -> Unit,
    size: Dp = 40.dp,
    containerColor: Color = LixColors.White.copy(alpha = 0.9f),
    iconTint: Color = LixColors.Ink,
    modifier: Modifier = Modifier,
) {
    Surface(
        onClick = onClick,
        modifier = modifier.size(size),
        shape = CircleShape,
        color = containerColor,
        border = BorderStroke(1.dp, LixColors.SubtleBorder),
        shadowElevation = 1.dp,
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                imageVector = icon,
                contentDescription = contentDescription,
                tint = iconTint,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}
