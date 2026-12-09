@file:Suppress("MagicNumber")

package io.getstream.agents.android.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.Typography
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.mikepenz.markdown.compose.LocalMarkdownColors
import com.mikepenz.markdown.compose.LocalMarkdownDimens
import com.mikepenz.markdown.compose.LocalMarkdownPadding
import com.mikepenz.markdown.compose.components.MarkdownComponent
import com.mikepenz.markdown.compose.components.markdownComponents
import com.mikepenz.markdown.compose.elements.MarkdownCodeBackground
import com.mikepenz.markdown.compose.elements.MarkdownCodeBlock
import com.mikepenz.markdown.compose.elements.MarkdownCodeFence
import com.mikepenz.markdown.compose.elements.MarkdownHighlightedCode
import com.mikepenz.markdown.compose.elements.material.MarkdownBasicText
import com.mikepenz.markdown.m3.Markdown
import com.mikepenz.markdown.m3.markdownColor
import com.mikepenz.markdown.m3.markdownTypography
import com.mikepenz.markdown.model.rememberMarkdownState
import io.getstream.agents.android.ui.internal.DefaultLinkSchemes
import io.getstream.agents.android.ui.internal.isOpenableLink
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop

/** Precomputed chat markdown typography shared by [AgentSessionScreen] / [MessageList] across bubbles. */
internal val LocalChatMarkdownTypography = staticCompositionLocalOf<Typography?> { null }

/**
 * Renders an AI assistant message with native Material 3 Markdown support (headings, bold/italic,
 * lists, tables, syntax-highlighted code blocks), collapsible reasoning panels, tool call status
 * cards with live running timers, inline tool approval/authorization cards, attachments, **and**
 * LaTeX math extensions:
 * - Display/block math: `$$ ... $$` and `\[ ... \]` rendered as structured visual math blocks
 *   (stacked fractions, square roots, superscripts/subscripts, operators with limits, matrices)
 * - Inline math: `$ ... $` and `\( ... \)` formatted cleanly inside Markdown prose while keeping
 *   code fences, inline code spans, and currency amounts (`$5`, `$19.99`) untouched
 *
 * Inside a [MessageList] or [AgentSessionScreen] given a `ui` host, the UI the agent wrote for
 * the reply shows in place of its text when one of the host's renderers shows it.
 */
@Composable
public fun AIMessageItem(
    params: AssistantMessageParams,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = LocalShowToolCalls.current,
) {
    val message = params.message
    val partitioned = remember(message.parts) {
        if (message.parts.isEmpty()) {
            PartitionedParts.Empty
        } else {
            val textParts = ArrayList<MessagePart.Text>()
            val reasoning = ArrayList<MessagePart.Reasoning>()
            val passiveTools = ArrayList<ToolCall>()
            val actionTools = ArrayList<ToolCall>()
            val uiParts = ArrayList<MessagePart.UI>()
            val sources = ArrayList<MessagePart.Source>()
            for (part in message.parts) {
                when (part) {
                    is MessagePart.Text -> textParts += part
                    is MessagePart.Reasoning -> reasoning += part
                    is MessagePart.Tool -> {
                        // A call that is not this person's to answer has no approval or sign-in
                        // on it, and shows as a row, not a card.
                        val call = part.call
                        val asks = (call.status == ToolCallStatus.AwaitingApproval && call.approval != null) ||
                            (call.status == ToolCallStatus.AwaitingAuthorization && call.authorization != null)
                        if (asks) {
                            actionTools += call
                        } else {
                            passiveTools += call
                        }
                    }
                    is MessagePart.UI -> uiParts += part
                    is MessagePart.Source -> sources += part
                }
            }
            PartitionedParts(textParts, reasoning, passiveTools, actionTools, uiParts, sources)
        }
    }

    val fullText = remember(message.text, partitioned.textParts) {
        message.text.ifBlank {
            partitioned.textParts.joinToString("\n") { it.text }
        }
    }
    // A reply that arrives in bursts is typed out while it streams.
    val animationsEnabled = rememberAnimationsEnabled()
    val text by rememberRevealedText(text = fullText, animated = message.isGenerating && animationsEnabled)
    val hasMathSyntax = remember(text) {
        text.indexOf('$') >= 0 || text.indexOf('\\') >= 0
    }
    val segments = remember(text, hasMathSyntax) {
        if (hasMathSyntax) parseMarkdownWithLatex(text) else null
    }
    val hasBlockMath = remember(segments) {
        segments != null && segments.any { it is MarkdownSegment.LatexBlock }
    }

    val providedTypography = LocalChatMarkdownTypography.current
    val baseTypography = if (providedTypography == null) MaterialTheme.typography else null
    val chatTypography = providedTypography ?: remember(baseTypography) {
        chatMarkdownTypography(baseTypography!!)
    }

    val said = text.isNotBlank()
    val visibleToolCalls = remember(showToolCalls, partitioned.passiveTools, said) {
        if (showToolCalls) {
            // Once the reply has words, its calls that are over go, but a failure stays in its history.
            shownToolCalls(partitioned.passiveTools, text)
        } else {
            partitioned.passiveTools.filter { it.authorization?.canRetry == true }
        }
    }
    val renderToolCalls = visibleToolCalls.isNotEmpty()
    val factory = LocalAgentSessionComponentFactory.current

    // The UI the agent wrote for the reply shows in place of its text when the host shows it.
    val host = LocalAIUIHost.current
    val uiDocument = remember(partitioned.uiParts) { partitioned.uiParts.lastOrNull()?.document }
    val shownUI = uiDocument?.takeIf { host != null && host.showsUI(it, message.id) }

    val liveRegionModifier = if (message.isGenerating) {
        modifier.semantics { liveRegion = LiveRegionMode.Polite }
    } else {
        modifier
    }

    MaterialTheme(typography = chatTypography) {
        val hasExtras = partitioned.reasoning.isNotEmpty() ||
            renderToolCalls ||
            partitioned.actionTools.isNotEmpty() ||
            partitioned.sources.isNotEmpty() ||
            shownUI != null ||
            message.attachments.isNotEmpty()

        // Fast path for plain non-LaTeX text messages with no reasoning/tools/sources/attachments.
        if (!hasBlockMath && !hasExtras) {
            val formatted = if (segments == null) {
                text
            } else {
                remember(segments, text) {
                    (segments.firstOrNull() as? MarkdownSegment.Markdown)?.text ?: text
                }
            }
            if (formatted.isNotBlank()) {
                MarkdownBody(text = formatted, modifier = liveRegionModifier)
            }
            return@MaterialTheme
        }

        Column(
            modifier = liveRegionModifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            val turnThinkingSince = LocalThinkingSince.current
            partitioned.reasoning.forEachIndexed { index, step ->
                key(step.id) {
                    // The first step takes over from the turn's thinking, so its clock carries on.
                    ReasoningPanel(part = step, thinkingSince = turnThinkingSince.takeIf { index == 0 })
                }
            }

            if (renderToolCalls) {
                ToolCallsPanel(
                    toolCalls = visibleToolCalls,
                    showToolCalls = true,
                    onRetryAuthorization = params.onRetryAuthorization,
                )
            }

            if (host != null && shownUI != null) {
                AIUIContent(host = host, document = shownUI, messageId = message.id)
            } else if (!hasBlockMath) {
                val formatted = if (segments == null) {
                    text
                } else {
                    remember(segments, text) {
                        (segments.firstOrNull() as? MarkdownSegment.Markdown)?.text ?: text
                    }
                }
                if (formatted.isNotBlank()) {
                    MarkdownBody(text = formatted)
                }
            } else {
                val resolvedSegments = segments ?: remember(text) {
                    listOf(MarkdownSegment.Markdown(text))
                }
                resolvedSegments.forEachIndexed { index, segment ->
                    key(index) {
                        when (segment) {
                            is MarkdownSegment.Markdown -> {
                                val trimmed = segment.text.trim()
                                if (trimmed.isNotEmpty()) {
                                    MarkdownBody(text = trimmed)
                                }
                            }
                            is MarkdownSegment.LatexBlock -> {
                                LatexBlock(expression = segment.expression)
                            }
                        }
                    }
                }
            }

            if (partitioned.sources.isNotEmpty()) {
                SourcesRow(sources = partitioned.sources)
            }

            if (partitioned.actionTools.isNotEmpty()) {
                ActionRequiredToolCalls(
                    calls = partitioned.actionTools,
                    onDecideTool = params.onDecideTool,
                    onConnectTool = params.onConnectTool,
                    onDeclineAuthorization = params.onDeclineAuthorization,
                )
            }

            if (message.attachments.isNotEmpty()) {
                message.attachments.forEachIndexed { index, attachment ->
                    key(index, attachment.uri?.toString() ?: attachment.name) {
                        factory.Attachment(AttachmentParams(attachment = attachment))
                    }
                }
            }
        }
    }
}

@Immutable
private data class PartitionedParts(
    val textParts: List<MessagePart.Text>,
    val reasoning: List<MessagePart.Reasoning>,
    val passiveTools: List<ToolCall>,
    val actionTools: List<ToolCall>,
    val uiParts: List<MessagePart.UI>,
    val sources: List<MessagePart.Source>,
) {
    companion object {
        val Empty: PartitionedParts = PartitionedParts(
            textParts = emptyList(),
            reasoning = emptyList(),
            passiveTools = emptyList(),
            actionTools = emptyList(),
            uiParts = emptyList(),
            sources = emptyList(),
        )
    }
}

@Composable
private fun SourcesRow(
    sources: List<MessagePart.Source>,
    modifier: Modifier = Modifier,
) {
    val uriHandler = LocalUriHandler.current
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    Row(
        modifier = modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        sources.forEach { source ->
            key(source.id) {
                val sourceDescription = stringResource(R.string.stream_ai_source_open, source.title)
                Surface(
                    shape = LocalStreamAIShapes.current.sourceChip,
                    color = MaterialTheme.colorScheme.surfaceContainerLow,
                    border = border,
                    modifier = Modifier
                        .semantics { contentDescription = sourceDescription }
                        .clickable {
                            val safe = source.url.startsWith("https://") || source.url.startsWith("http://")
                            if (safe) {
                                runCatching { uriHandler.openUri(source.url) }
                            }
                        },
                ) {
                    Text(
                        text = source.title,
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun MarkdownBody(
    text: String,
    modifier: Modifier = Modifier,
) {
    val colorScheme = MaterialTheme.colorScheme
    val colors = markdownColor(
        text = colorScheme.onSurface,
        codeBackground = colorScheme.surfaceContainerHigh,
        inlineCodeBackground = colorScheme.surfaceContainerHigh,
        dividerColor = colorScheme.outlineVariant,
        tableBackground = colorScheme.surfaceContainerLow,
    )
    val typography = markdownTypography()
    val components = remember {
        markdownComponents(
            codeBlock = codeBlock(MaxHighlightedCodeLength),
            codeFence = codeFence(MaxHighlightedCodeLength),
        )
    }
    val markdownState = rememberMarkdownState(
        content = text,
        retainState = true,
    )
    Markdown(
        markdownState = markdownState,
        colors = colors,
        typography = typography,
        components = components,
        modifier = modifier.fillMaxWidth(),
    )
}

private fun codeFence(maxHighlightedLength: Int): MarkdownComponent = {
    MarkdownCodeFence(content = it.content, node = it.node, style = it.typography.code) { code, language, style ->
        Code(code, language, style, maxHighlightedLength)
    }
}

private fun codeBlock(maxHighlightedLength: Int): MarkdownComponent = {
    MarkdownCodeBlock(content = it.content, node = it.node, style = it.typography.code) { code, language, style ->
        Code(code, language, style, maxHighlightedLength)
    }
}

/**
 * How long a code block may be and still show with syntax highlighting. Each time highlighting
 * lands the whole block is laid out again, so a long block that streams in would stall the main
 * thread after every update.
 */
private const val MaxHighlightedCodeLength = 10_000

/** [code] with a header (language and copy) and syntax highlighting, or without it when too long. */
@Composable
private fun Code(code: String, language: String?, style: TextStyle, maxHighlightedLength: Int) {
    if (code.length <= maxHighlightedLength) {
        MarkdownHighlightedCode(code = code, language = language, style = style, showHeader = true)
    } else {
        MarkdownCodeBackground(
            color = LocalMarkdownColors.current.codeBackground,
            shape = RoundedCornerShape(LocalMarkdownDimens.current.codeBackgroundCornerSize),
            modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp),
            showHeader = true,
            language = language,
            code = code,
        ) {
            MarkdownBasicText(
                text = AnnotatedString(code),
                style = style,
                modifier = Modifier
                    .horizontalScroll(rememberScrollState())
                    .padding(LocalMarkdownPadding.current.codeBlock),
            )
        }
    }
}

/**
 * Whether a reasoning panel is open: what the person chose by tapping its header, or else open
 * while the model thinks and folded once it is done.
 */
internal fun reasoningOpens(choice: Boolean?, isStreaming: Boolean): Boolean = choice ?: isStreaming

/**
 * When the thinking of the latest turn began, in epoch milliseconds, so its first reasoning step
 * counts on from the thinking shown before it. `null` outside a [MessageList].
 */
internal val LocalThinkingSince = compositionLocalOf<Long?> { null }

/**
 * The seconds a live thinking header counts, such as `7s` or `1m 05s`, or `null` before a whole
 * second has passed.
 */
internal fun thinkingElapsedText(elapsedMs: Long): String? {
    if (elapsedMs < 1_000L) return null
    val totalSeconds = elapsedMs / 1_000L
    if (totalSeconds < 60L) return "${totalSeconds}s"
    val minutes = totalSeconds / 60L
    val seconds = totalSeconds % 60L
    return if (seconds < 10L) "${minutes}m 0${seconds}s" else "${minutes}m ${seconds}s"
}

/**
 * Milliseconds since [since], or since the first composition when it is `null`, and never less
 * than [floorMs]. Ticks on each whole second.
 */
@Composable
internal fun rememberThinkingClock(since: Long?, floorMs: Long = 0L): State<Long> {
    val start = remember(since) { since ?: System.currentTimeMillis() }
    return produceState(initialValue = maxOf(floorMs, System.currentTimeMillis() - start), start, floorMs) {
        while (true) {
            val elapsed = maxOf(floorMs, System.currentTimeMillis() - start)
            value = elapsed
            delay(1_000L - elapsed % 1_000L)
        }
    }
}

/**
 * Whether a scroll at [value] of [maxValue] is at its end, within [slop]: live reasoning keeps
 * its newest lines in view only while the reader is there.
 */
internal fun isAtScrollEnd(value: Int, maxValue: Int, slop: Int): Boolean = value >= maxValue - slop

/**
 * [text] with its inline Markdown applied: `**bold**`, `*italic*`, `` `code` `` in [codeStyle], and
 * `[links](https://…)` in [linkStyle] for the schemes that may open. Unclosed markers stay as they
 * are, and each line is read on its own.
 */
internal fun inlineMarkdown(text: String, codeStyle: SpanStyle, linkStyle: SpanStyle): AnnotatedString =
    buildAnnotatedString {
        text.split('\n').forEachIndexed { index, line ->
            if (index > 0) append('\n')
            appendInlineMarkdown(line, codeStyle, linkStyle, depth = 0)
        }
    }

private enum class InlineKind { Code, Bold, Italic, Link }

private class InlineSpan(val end: Int, val content: String, val kind: InlineKind, val url: String? = null)

// How deep emphasis nests before the rest shows as it is.
private const val MaxInlineDepth = 4

private fun AnnotatedString.Builder.appendInlineMarkdown(
    line: String,
    codeStyle: SpanStyle,
    linkStyle: SpanStyle,
    depth: Int,
) {
    var plainStart = 0
    var i = 0
    while (i < line.length) {
        val span = if (depth < MaxInlineDepth) inlineSpanAt(line, i) else null
        if (span == null) {
            i++
            continue
        }
        append(line, plainStart, i)
        when (span.kind) {
            InlineKind.Code -> withStyle(codeStyle) { append(span.content) }
            InlineKind.Bold -> withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) {
                appendInlineMarkdown(span.content, codeStyle, linkStyle, depth + 1)
            }
            InlineKind.Italic -> withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                appendInlineMarkdown(span.content, codeStyle, linkStyle, depth + 1)
            }
            InlineKind.Link -> {
                val url = span.url.orEmpty()
                if (isOpenableLink(url, DefaultLinkSchemes)) {
                    withLink(LinkAnnotation.Url(url, TextLinkStyles(style = linkStyle))) {
                        appendInlineMarkdown(span.content, codeStyle, linkStyle, depth + 1)
                    }
                } else {
                    appendInlineMarkdown(span.content, codeStyle, linkStyle, depth + 1)
                }
            }
        }
        i = span.end
        plainStart = i
    }
    append(line, plainStart, line.length)
}

private fun inlineSpanAt(line: String, i: Int): InlineSpan? = when (val c = line[i]) {
    '`' -> {
        val close = line.indexOf('`', i + 1)
        if (close > i + 1) InlineSpan(close + 1, line.substring(i + 1, close), InlineKind.Code) else null
    }
    '*', '_' -> emphasisAt(line, i, c)
    '[' -> linkAt(line, i)
    else -> null
}

private fun emphasisAt(line: String, i: Int, marker: Char): InlineSpan? {
    // An underscore inside a word, as in snake_case, is not emphasis.
    if (marker == '_' && i > 0 && line[i - 1].isLetterOrDigit()) return null
    val isBold = i + 1 < line.length && line[i + 1] == marker
    val delimiter = if (isBold) "$marker$marker" else "$marker"
    val start = i + delimiter.length
    if (start >= line.length || line[start].isWhitespace()) return null
    var close = line.indexOf(delimiter, start + 1)
    while (close > 0) {
        val after = close + delimiter.length
        val closesWord = marker != '_' || after >= line.length || !line[after].isLetterOrDigit()
        if (!line[close - 1].isWhitespace() && closesWord) {
            return InlineSpan(after, line.substring(start, close), if (isBold) InlineKind.Bold else InlineKind.Italic)
        }
        close = line.indexOf(delimiter, close + 1)
    }
    return null
}

private fun linkAt(line: String, i: Int): InlineSpan? {
    val closeBracket = line.indexOf(']', i + 1)
    if (closeBracket <= i + 1 || closeBracket + 1 >= line.length || line[closeBracket + 1] != '(') return null
    val closeParen = line.indexOf(')', closeBracket + 2)
    if (closeParen < 0) return null
    val url = line.substring(closeBracket + 2, closeParen).trim()
    return InlineSpan(closeParen + 1, line.substring(i + 1, closeBracket), InlineKind.Link, url)
}

private val ReasoningMaxHeight = 260.dp

// How near its end the reader may leave live reasoning and still follow it.
private val ReasoningFollowSlop = 24.dp

@Composable
private fun ReasoningPanel(
    part: MessagePart.Reasoning,
    modifier: Modifier = Modifier,
    thinkingSince: Long? = null,
) {
    val prose = part.text.takeIf { it.isNotBlank() }
    val hasProse = prose != null
    var choice by rememberSaveable(part.id) { mutableStateOf<Boolean?>(null) }
    val expanded = reasoningOpens(choice, part.isStreaming)

    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    val animationsEnabled = rememberAnimationsEnabled()
    val shimmerAlpha = if (part.isStreaming && animationsEnabled) {
        val transition = rememberInfiniteTransition(label = "reasoning-shimmer")
        val animated by transition.animateFloat(
            initialValue = 0.45f,
            targetValue = 1f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 850),
                repeatMode = RepeatMode.Reverse,
            ),
            label = "reasoning-alpha",
        )
        animated
    } else {
        1f
    }

    val thinkingLabel = stringResource(R.string.stream_ai_reasoning_thinking)
    val headerLabel = when {
        part.isStreaming -> {
            val elapsedMs by rememberThinkingClock(since = thinkingSince, floorMs = part.durationMs ?: 0L)
            thinkingElapsedText(elapsedMs)?.let { stringResource(R.string.stream_ai_reasoning_thinking_for, it) }
                ?: thinkingLabel
        }
        part.durationMs != null && part.durationMs > 0L -> stringResource(
            R.string.stream_ai_reasoning_thought_for,
            formatToolCallDuration(part.durationMs, isRunning = false),
        )
        else -> stringResource(R.string.stream_ai_reasoning_thought)
    }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .then(
                if (part.isStreaming) {
                    Modifier.semantics { liveRegion = LiveRegionMode.Polite }
                } else {
                    Modifier
                },
            ),
        shape = LocalStreamAIShapes.current.reasoningCard,
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = border,
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .then(
                        if (hasProse) {
                            Modifier.clickable { choice = !expanded }
                        } else {
                            Modifier
                        },
                    )
                    .padding(horizontal = 12.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.AutoAwesome,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier
                        .size(16.dp)
                        .alpha(shimmerAlpha),
                )
                Text(
                    text = headerLabel,
                    style = MaterialTheme.typography.labelLarge.copy(
                        fontWeight = FontWeight.Medium,
                        fontSize = 13.sp,
                    ),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier
                        .weight(1f)
                        .alpha(shimmerAlpha)
                        .then(
                            // The ticking seconds are left out of what is announced.
                            if (part.isStreaming) {
                                Modifier.clearAndSetSemantics { contentDescription = thinkingLabel }
                            } else {
                                Modifier
                            },
                        ),
                )
                if (hasProse) {
                    Icon(
                        imageVector = if (expanded) {
                            Icons.Rounded.KeyboardArrowUp
                        } else {
                            Icons.Rounded.KeyboardArrowDown
                        },
                        contentDescription = stringResource(
                            if (expanded) {
                                R.string.stream_ai_reasoning_collapse
                            } else {
                                R.string.stream_ai_reasoning_expand
                            },
                        ),
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }

            AnimatedVisibility(
                visible = expanded && hasProse,
                enter = if (animationsEnabled) expandVertically() + fadeIn() else EnterTransition.None,
                exit = if (animationsEnabled) shrinkVertically() + fadeOut() else ExitTransition.None,
            ) {
                val proseScroll = rememberScrollState()
                // Live thoughts that arrive in bursts read as a steady stream.
                val shownProse by rememberRevealedText(
                    text = prose.orEmpty().trim(),
                    animated = part.isStreaming && animationsEnabled,
                )
                // Live reasoning keeps its newest lines in view, unless the reader scrolled up
                // from them; scrolling back to the end follows again.
                var following by remember { mutableStateOf(true) }
                val followSlop = with(LocalDensity.current) { ReasoningFollowSlop.roundToPx() }
                LaunchedEffect(proseScroll, followSlop) {
                    snapshotFlow { proseScroll.isScrollInProgress }
                        .drop(1)
                        .collect { scrolling ->
                            if (!scrolling) {
                                following = isAtScrollEnd(proseScroll.value, proseScroll.maxValue, followSlop)
                            }
                        }
                }
                LaunchedEffect(shownProse, part.isStreaming) {
                    if (part.isStreaming && following) proseScroll.scrollTo(proseScroll.maxValue)
                }
                val codeBackground = MaterialTheme.colorScheme.surfaceContainerHigh
                val linkColor = MaterialTheme.colorScheme.primary
                val styledProse = remember(shownProse, codeBackground, linkColor) {
                    inlineMarkdown(
                        text = shownProse,
                        codeStyle = SpanStyle(fontFamily = FontFamily.Monospace, background = codeBackground),
                        linkStyle = SpanStyle(color = linkColor, textDecoration = TextDecoration.Underline),
                    )
                }
                Text(
                    text = styledProse,
                    style = MaterialTheme.typography.bodySmall.copy(
                        lineHeight = 19.sp,
                    ),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = ReasoningMaxHeight)
                        .verticalScroll(proseScroll)
                        .padding(start = 12.dp, end = 12.dp, bottom = 12.dp),
                )
            }
        }
    }
}

/**
 * Renders inline approval and OAuth authorization cards for tool calls requiring user action.
 */
@Composable
private fun ActionRequiredToolCalls(
    calls: List<ToolCall>,
    onDecideTool: (toolCallId: String, allowed: Boolean) -> Unit,
    onConnectTool: (toolCallId: String, url: String) -> Unit,
    onDeclineAuthorization: (toolCallId: String) -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        calls.forEach { call ->
            key(call.id) {
                val approval = call.approval
                val authorization = call.authorization
                when {
                    call.status == ToolCallStatus.AwaitingApproval && approval != null -> {
                        val onDecide = remember(onDecideTool, call.id) {
                            { allowed: Boolean -> onDecideTool(call.id, allowed) }
                        }
                        ToolApprovalCard(
                            approval = approval,
                            onDecide = onDecide,
                        )
                    }
                    call.status == ToolCallStatus.AwaitingAuthorization && authorization != null -> {
                        val onConnect = remember(onConnectTool, call.id, authorization.url) {
                            { onConnectTool(call.id, authorization.url) }
                        }
                        val onDecline = remember(onDeclineAuthorization, call.id) {
                            { onDeclineAuthorization(call.id) }
                        }
                        LocalAgentSessionComponentFactory.current.ToolAuthorization(
                            ToolAuthorizationParams(
                                authorization = authorization,
                                onConnect = onConnect,
                                onDecline = onDecline,
                            ),
                        )
                    }
                }
            }
        }
    }
}

/**
 * Scales Material 3 display/headline slots to chat-appropriate heading proportions for
 * `multiplatform-markdown-renderer-m3` (`h1`..`h6` map to `displayLarge`..`titleLarge`).
 */
internal fun chatMarkdownTypography(base: Typography): Typography = base.copy(
    displayLarge = base.titleLarge.copy(fontSize = 20.sp, lineHeight = 26.sp, fontWeight = FontWeight.Bold),
    displayMedium = base.titleMedium.copy(fontSize = 17.5.sp, lineHeight = 24.sp, fontWeight = FontWeight.SemiBold),
    displaySmall = base.titleMedium.copy(fontSize = 16.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold),
    headlineMedium = base.titleSmall.copy(fontSize = 15.sp, lineHeight = 21.sp, fontWeight = FontWeight.SemiBold),
    headlineSmall = base.titleSmall.copy(fontSize = 14.5.sp, lineHeight = 20.sp, fontWeight = FontWeight.SemiBold),
    titleLarge = base.titleSmall.copy(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.SemiBold),
    bodyLarge = base.bodyLarge.copy(fontSize = 15.sp, lineHeight = 22.sp),
    bodyMedium = base.bodyMedium.copy(fontSize = 14.sp, lineHeight = 20.sp),
)

/**
 * Renders a standalone display LaTeX expression (`$$...$$` or `\[...\]`) with structured math
 * layout: stacked fractions, radical signs, superscripts/subscripts, big operators with limits,
 * matrices, and Greek/mathematical symbols.
 */
@Composable
public fun LatexBlock(
    expression: String,
    modifier: Modifier = Modifier,
    containerColor: Color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.55f),
    borderColor: Color = MaterialTheme.colorScheme.outlineVariant,
    textColor: Color = MaterialTheme.colorScheme.onSurface,
) {
    val nodes = remember(expression) { parseLatexAst(expression) }
    val border = remember(borderColor) { BorderStroke(1.dp, borderColor) }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = LocalStreamAIShapes.current.latexBlock,
        color = containerColor,
        border = border,
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 14.dp),
            contentAlignment = Alignment.Center,
        ) {
            MathNodeRow(nodes = nodes, fontSize = 18.sp, color = textColor)
        }
    }
}

// ---------------------------------------------------------------------------
// Markdown + LaTeX segmentation (code-fence and inline-code aware)
// ---------------------------------------------------------------------------

internal sealed interface MarkdownSegment {
    @Immutable data class Markdown(val text: String) : MarkdownSegment
    @Immutable data class LatexBlock(val expression: String) : MarkdownSegment
}

internal fun parseMarkdownWithLatex(input: String): List<MarkdownSegment> {
    if (input.isEmpty()) return listOf(MarkdownSegment.Markdown(""))
    // Fast path for non-LaTeX messages: avoids scanning and copying every streaming token.
    if (input.indexOf('$') < 0 && input.indexOf('\\') < 0) {
        return listOf(MarkdownSegment.Markdown(input))
    }

    val out = mutableListOf<MarkdownSegment>()
    val md = StringBuilder()
    var i = 0
    val n = input.length

    fun flushMarkdown() {
        if (md.isNotEmpty()) {
            out += MarkdownSegment.Markdown(md.toString())
            md.clear()
        }
    }

    while (i < n) {
        // 1. Preserve fenced code blocks ```...``` verbatim
        if (input.startsWith("```", i)) {
            val end = input.indexOf("```", i + 3)
            val closeEnd = if (end >= 0) end + 3 else n
            md.append(input, i, closeEnd)
            i = closeEnd
            continue
        }

        // 2. Preserve inline code spans `...` verbatim
        if (input[i] == '`') {
            val end = input.indexOf('`', i + 1)
            if (end > i) {
                md.append(input, i, end + 1)
                i = end + 1
                continue
            }
        }

        // 3. Display math: $$ ... $$
        if (input.startsWith("$$", i) && !isEscaped(input, i)) {
            val end = findClosingDelimiter(input, i + 2, "$$")
            if (end > i + 2) {
                val expr = input.substring(i + 2, end).trim()
                if (expr.isNotEmpty()) {
                    flushMarkdown()
                    out += MarkdownSegment.LatexBlock(expr)
                    i = end + 2
                    continue
                }
            }
        }

        // 4. Display math: \[ ... \]
        if (input.startsWith("\\[", i) && !isEscaped(input, i)) {
            val end = findClosingDelimiter(input, i + 2, "\\]")
            if (end > i + 2) {
                val expr = input.substring(i + 2, end).trim()
                if (expr.isNotEmpty()) {
                    flushMarkdown()
                    out += MarkdownSegment.LatexBlock(expr)
                    i = end + 2
                    continue
                }
            }
        }

        // 5. Inline math: \( ... \)
        if (input.startsWith("\\(", i) && !isEscaped(input, i)) {
            val end = findClosingDelimiter(input, i + 2, "\\)")
            if (end > i + 2) {
                val expr = input.substring(i + 2, end).trim()
                md.append(formatInlineLatex(expr))
                i = end + 2
                continue
            }
        }

        // 6. Inline math: $ ... $ (skip currency like "$5" or "$19.99 and $20")
        if (input[i] == '$' && !isEscaped(input, i) && i + 1 < n && !input[i + 1].isWhitespace()) {
            val end = findInlineDollarEnd(input, i + 1)
            if (end > i + 1) {
                val expr = input.substring(i + 1, end)
                if (looksLikeLatex(expr)) {
                    md.append(formatInlineLatex(expr))
                    i = end + 1
                    continue
                }
            }
        }

        md.append(input[i])
        i++
    }

    flushMarkdown()
    return out.ifEmpty { listOf(MarkdownSegment.Markdown("")) }
}

private fun isEscaped(text: String, index: Int): Boolean {
    var backslashes = 0
    var pos = index - 1
    while (pos >= 0 && text[pos] == '\\') {
        backslashes++
        pos--
    }
    return backslashes % 2 == 1
}

private fun findClosingDelimiter(text: String, from: Int, delimiter: String): Int {
    var pos = from
    while (pos < text.length) {
        val idx = text.indexOf(delimiter, pos)
        if (idx < 0) return -1
        if (!isEscaped(text, idx)) return idx
        pos = idx + delimiter.length
    }
    return -1
}

private fun findInlineDollarEnd(text: String, from: Int): Int {
    var pos = from
    while (pos < text.length) {
        val ch = text[pos]
        if (ch == '\n') return -1
        if (ch == '$' && !isEscaped(text, pos)) {
            if (pos > from && text[pos - 1].isWhitespace()) return -1
            if (pos + 1 < text.length && text[pos + 1].isDigit()) return -1
            return pos
        }
        pos++
    }
    return -1
}

private fun looksLikeLatex(expr: String): Boolean {
    val trimmed = expr.trim()
    if (trimmed.isEmpty()) return false
    // Reject obvious currency ranges like "5 and " or "10.00"
    if (trimmed.first().isDigit() && trimmed.all { it.isDigit() || it == '.' || it == ',' }) return false
    if (trimmed.contains("  ")) return false
    return true
}

/** Converts an inline LaTeX expression into clean Unicode mathematical typography. */
internal fun formatInlineLatex(raw: String): String {
    val nodes = parseLatexAst(raw)
    return renderNodesToInlineUnicode(nodes).trim()
}

// ---------------------------------------------------------------------------
// Visual LaTeX AST & Compose renderer
// ---------------------------------------------------------------------------

@Immutable
internal sealed interface MathNode {
    @Immutable data class TextRun(val text: String, val italic: Boolean = false, val bold: Boolean = false) : MathNode
    @Immutable data class Group(val children: List<MathNode>) : MathNode
    @Immutable data class Fraction(val numerator: List<MathNode>, val denominator: List<MathNode>) : MathNode
    @Immutable data class Sqrt(val radicand: List<MathNode>, val index: List<MathNode>? = null) : MathNode
    @Immutable data class Script(
        val base: MathNode,
        val sup: List<MathNode>? = null,
        val sub: List<MathNode>? = null,
    ) : MathNode
    @Immutable data class BigOp(
        val symbol: String,
        val lower: List<MathNode>? = null,
        val upper: List<MathNode>? = null,
    ) : MathNode
    @Immutable data class Matrix(val rows: List<List<List<MathNode>>>, val leftDelim: String, val rightDelim: String) : MathNode
}

@Composable
private fun MathNodeRow(
    nodes: List<MathNode>,
    fontSize: TextUnit,
    color: Color,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        nodes.forEach { node ->
            MathNodeView(node = node, fontSize = fontSize, color = color)
        }
    }
}

@Composable
private fun MathNodeView(
    node: MathNode,
    fontSize: TextUnit,
    color: Color,
) {
    when (node) {
        is MathNode.TextRun -> Text(
            text = node.text,
            color = color,
            fontSize = fontSize,
            fontFamily = FontFamily.Serif,
            fontStyle = if (node.italic) FontStyle.Italic else FontStyle.Normal,
            fontWeight = if (node.bold) FontWeight.Bold else FontWeight.Normal,
        )

        is MathNode.Group -> MathNodeRow(node.children, fontSize, color)

        is MathNode.Fraction -> {
            val childSize = (fontSize.value * 0.82f).coerceAtLeast(12f).sp
            Column(
                modifier = Modifier
                    .width(IntrinsicSize.Max)
                    .padding(horizontal = 3.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Box(modifier = Modifier.padding(horizontal = 4.dp, vertical = 1.dp)) {
                    MathNodeRow(node.numerator, childSize, color)
                }
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.2.dp)
                        .background(color.copy(alpha = 0.85f)),
                )
                Box(modifier = Modifier.padding(horizontal = 4.dp, vertical = 1.dp)) {
                    MathNodeRow(node.denominator, childSize, color)
                }
            }
        }

        is MathNode.Sqrt -> {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (node.index != null) {
                    Box(modifier = Modifier.padding(bottom = 10.dp, end = 1.dp)) {
                        MathNodeRow(node.index, (fontSize.value * 0.58f).coerceAtLeast(10f).sp, color)
                    }
                }
                val radicalWidth = (fontSize.value * 0.72f).dp
                val radicalColor = color.copy(alpha = 0.9f)
                Box(
                    modifier = Modifier
                        .drawWithCache {
                            val strokePx = 1.3.dp.toPx()
                            val radW = radicalWidth.toPx()
                            val topY = strokePx
                            val botY = size.height - strokePx
                            val midY = size.height * 0.56f
                            val path = Path().apply {
                                moveTo(0f, midY + 1.5.dp.toPx())
                                lineTo(radW * 0.22f, midY)
                                lineTo(radW * 0.52f, botY)
                                lineTo(radW * 0.94f, topY)
                                lineTo(size.width, topY)
                            }
                            val stroke = Stroke(
                                width = strokePx,
                                cap = StrokeCap.Round,
                                join = StrokeJoin.Miter,
                            )
                            onDrawBehind {
                                drawPath(
                                    path = path,
                                    color = radicalColor,
                                    style = stroke,
                                )
                            }
                        }
                        .padding(start = radicalWidth + 3.dp, top = 3.dp, end = 4.dp, bottom = 1.dp),
                ) {
                    MathNodeRow(node.radicand, fontSize, color)
                }
            }
        }

        is MathNode.Script -> {
            val scriptSize = (fontSize.value * 0.68f).coerceAtLeast(10f).sp
            Row(verticalAlignment = Alignment.CenterVertically) {
                MathNodeView(node.base, fontSize, color)
                Column(verticalArrangement = Arrangement.spacedBy(0.dp)) {
                    if (node.sup != null) {
                        Box(modifier = Modifier.padding(bottom = if (node.sub == null) 8.dp else 0.dp)) {
                            MathNodeRow(node.sup, scriptSize, color)
                        }
                    }
                    if (node.sub != null) {
                        Box(modifier = Modifier.padding(top = if (node.sup == null) 8.dp else 0.dp)) {
                            MathNodeRow(node.sub, scriptSize, color)
                        }
                    }
                }
            }
        }

        is MathNode.BigOp -> {
            val limitSize = (fontSize.value * 0.62f).coerceAtLeast(10f).sp
            Column(
                modifier = Modifier.padding(horizontal = 3.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                if (node.upper != null) {
                    MathNodeRow(node.upper, limitSize, color)
                }
                Text(
                    text = node.symbol,
                    color = color,
                    fontSize = (fontSize.value * 1.35f).sp,
                    fontFamily = FontFamily.Serif,
                )
                if (node.lower != null) {
                    MathNodeRow(node.lower, limitSize, color)
                }
            }
        }

        is MathNode.Matrix -> {
            val cellSize = (fontSize.value * 0.88f).coerceAtLeast(12f).sp
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (node.leftDelim.isNotEmpty()) {
                    Text(
                        text = node.leftDelim,
                        color = color,
                        fontSize = (fontSize.value * 1.5f).sp,
                        fontFamily = FontFamily.Serif,
                    )
                }
                Column(
                    modifier = Modifier.padding(horizontal = 6.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    node.rows.forEach { row ->
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            row.forEach { cell ->
                                MathNodeRow(cell, cellSize, color)
                            }
                        }
                    }
                }
                if (node.rightDelim.isNotEmpty()) {
                    Text(
                        text = node.rightDelim,
                        color = color,
                        fontSize = (fontSize.value * 1.5f).sp,
                        fontFamily = FontFamily.Serif,
                    )
                }
            }
        }
    }
}

// ---------------------------------------------------------------------------
// Recursive-descent LaTeX parser
// ---------------------------------------------------------------------------

internal fun parseLatexAst(input: String): List<MathNode> = LatexParser(input.trim()).parseSequence()

private class LatexParser(private val src: String) {
    private var pos = 0

    fun parseSequence(stopChar: Char? = null): List<MathNode> {
        val nodes = mutableListOf<MathNode>()
        while (pos < src.length) {
            val ch = src[pos]
            if (stopChar != null && ch == stopChar) {
                pos++
                break
            }
            if (ch.isWhitespace()) {
                pos++
                continue
            }
            val expectUnary = nodes.isEmpty() || isUnaryPrefix(nodes.last())
            val atom = parseAtom(expectUnary = expectUnary) ?: break
            nodes += attachScripts(atom)
        }
        return nodes
    }

    private fun isUnaryPrefix(node: MathNode): Boolean {
        val run = node as? MathNode.TextRun ?: return false
        val t = run.text.trim()
        return t in UNARY_PREFIX_TOKENS
    }

    private fun parseAtom(expectUnary: Boolean = false): MathNode? {
        skipWhitespace()
        if (pos >= src.length) return null
        return when (val ch = src[pos]) {
            '{' -> {
                pos++
                MathNode.Group(parseSequence('}'))
            }
            '\\' -> parseCommand()
            in BINARY_OPS -> {
                pos++
                val sym = BINARY_OPS.getValue(ch)
                if (expectUnary && (ch == '-' || ch == '+')) {
                    MathNode.TextRun(sym)
                } else {
                    MathNode.TextRun(" $sym ")
                }
            }
            else -> {
                pos++
                val isVar = ch.isLetter()
                MathNode.TextRun(ch.toString(), italic = isVar)
            }
        }
    }

    private fun attachScripts(base: MathNode): MathNode {
        var sup: List<MathNode>? = null
        var sub: List<MathNode>? = null
        while (true) {
            skipWhitespace()
            if (pos >= src.length) break
            when (src[pos]) {
                '^' -> {
                    pos++
                    sup = parseArgAsList()
                }
                '_' -> {
                    pos++
                    sub = parseArgAsList()
                }
                else -> break
            }
        }
        if (sup == null && sub == null) return base
        return if (base is MathNode.BigOp) {
            base.copy(lower = sub ?: base.lower, upper = sup ?: base.upper)
        } else {
            MathNode.Script(base = base, sup = sup, sub = sub)
        }
    }

    private fun parseArgAsList(): List<MathNode> {
        skipWhitespace()
        if (pos >= src.length) return emptyList()
        return if (src[pos] == '{') {
            pos++
            parseSequence('}')
        } else {
            listOfNotNull(parseAtom())
        }
    }

    private fun parseRawBraceGroup(): String {
        skipWhitespace()
        if (pos >= src.length || src[pos] != '{') return ""
        pos++
        val start = pos
        var depth = 1
        while (pos < src.length && depth > 0) {
            when (src[pos]) {
                '{' -> depth++
                '}' -> depth--
            }
            if (depth > 0) pos++
        }
        val content = src.substring(start, pos)
        if (pos < src.length && src[pos] == '}') pos++
        return content
    }

    private fun parseCommand(): MathNode {
        pos++ // consume '\'
        if (pos >= src.length) return MathNode.TextRun("")
        val first = src[pos]
        if (!first.isLetter()) {
            pos++
            return when (first) {
                ',', ';', ' ' -> MathNode.TextRun(" ")
                '!' -> MathNode.TextRun("")
                '{', '}' -> MathNode.TextRun(first.toString())
                else -> MathNode.TextRun(first.toString())
            }
        }

        val start = pos
        while (pos < src.length && src[pos].isLetter()) pos++
        val cmd = src.substring(start, pos)

        return when (cmd) {
            "frac", "dfrac", "tfrac" -> {
                val num = parseArgAsList()
                val den = parseArgAsList()
                MathNode.Fraction(num, den)
            }
            "sqrt" -> {
                skipWhitespace()
                val index = if (pos < src.length && src[pos] == '[') {
                    pos++
                    parseSequence(']')
                } else {
                    null
                }
                val radicand = parseArgAsList()
                MathNode.Sqrt(radicand, index)
            }
            "text", "textrm", "mathrm", "operatorname" -> {
                MathNode.TextRun(parseRawBraceGroup(), italic = false)
            }
            "mathbf", "textbf", "boldsymbol" -> {
                MathNode.TextRun(parseRawBraceGroup(), italic = false, bold = true)
            }
            "mathbb" -> {
                val inner = parseRawBraceGroup()
                val mapped = inner.map { BLACKBOARD_BOLD[it] ?: it.toString() }.joinToString("")
                MathNode.TextRun(mapped, italic = false)
            }
            "left", "right", "limits", "displaystyle", "textstyle" -> {
                if (cmd == "left" || cmd == "right") {
                    skipWhitespace()
                    if (pos < src.length && src[pos] == '.') {
                        pos++
                        MathNode.TextRun("")
                    } else if (pos < src.length && src[pos] == '\\') {
                        parseCommand()
                    } else if (pos < src.length) {
                        val delim = src[pos++].toString()
                        MathNode.TextRun(delim)
                    } else {
                        MathNode.TextRun("")
                    }
                } else {
                    MathNode.TextRun("")
                }
            }
            "begin" -> parseEnvironment()
            in BIG_OPERATORS -> MathNode.BigOp(BIG_OPERATORS.getValue(cmd))
            in SYMBOLS -> MathNode.TextRun(SYMBOLS.getValue(cmd))
            in FUNCTIONS -> MathNode.TextRun(cmd, italic = false)
            else -> MathNode.TextRun(cmd)
        }
    }

    private fun parseEnvironment(): MathNode {
        val env = parseRawBraceGroup()
        val endMarker = "\\end{$env}"
        val endIdx = src.indexOf(endMarker, pos)
        val body = if (endIdx >= 0) {
            src.substring(pos, endIdx).also { pos = endIdx + endMarker.length }
        } else {
            src.substring(pos).also { pos = src.length }
        }
        val (left, right) = when (env) {
            "pmatrix" -> "(" to ")"
            "bmatrix" -> "[" to "]"
            "Bmatrix" -> "{" to "}"
            "vmatrix" -> "|" to "|"
            "Vmatrix" -> "‖" to "‖"
            else -> "" to ""
        }
        val rows = body.split("\\\\")
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .map { row ->
                row.split("&").map { cell -> parseLatexAst(cell) }
            }
        return MathNode.Matrix(rows, left, right)
    }

    private fun skipWhitespace() {
        while (pos < src.length && src[pos].isWhitespace()) pos++
    }
}

private fun renderNodesToInlineUnicode(nodes: List<MathNode>): String = buildString {
    nodes.forEach { node ->
        when (node) {
            is MathNode.TextRun -> append(node.text)
            is MathNode.Group -> append(renderNodesToInlineUnicode(node.children))
            is MathNode.Fraction -> {
                val num = renderNodesToInlineUnicode(node.numerator).trim()
                val den = renderNodesToInlineUnicode(node.denominator).trim()
                val numStr = if (num.length > 1 && num.any { it == ' ' || it == '+' || it == '-' }) "($num)" else num
                val denStr = if (den.length > 1 && den.any { it == ' ' || it == '+' || it == '-' }) "($den)" else den
                append("$numStr/$denStr")
            }
            is MathNode.Sqrt -> {
                val inner = renderNodesToInlineUnicode(node.radicand).trim()
                append(if (inner.length > 1) "√($inner)" else "√$inner")
            }
            is MathNode.Script -> {
                append(renderNodesToInlineUnicode(listOf(node.base)))
                node.sub?.let { append(toSubscript(renderNodesToInlineUnicode(it))) }
                node.sup?.let { append(toSuperscript(renderNodesToInlineUnicode(it))) }
            }
            is MathNode.BigOp -> {
                append(node.symbol)
                node.lower?.let { append(toSubscript(renderNodesToInlineUnicode(it))) }
                node.upper?.let { append(toSuperscript(renderNodesToInlineUnicode(it))) }
            }
            is MathNode.Matrix -> {
                append(node.leftDelim)
                append(
                    node.rows.joinToString("; ") { row ->
                        row.joinToString(", ") { cell -> renderNodesToInlineUnicode(cell).trim() }
                    },
                )
                append(node.rightDelim)
            }
        }
    }
}

private fun toSuperscript(text: String): String {
    val clean = text.trim()
    val mapped = clean.map { SUPERSCRIPTS[it] ?: return "^($clean)" }
    return mapped.joinToString("")
}

private fun toSubscript(text: String): String {
    val clean = text.trim()
    val mapped = clean.map { SUBSCRIPTS[it] ?: return "_($clean)" }
    return mapped.joinToString("")
}

private val BINARY_OPS = mapOf(
    '+' to "+",
    '-' to "−",
    '=' to "=",
    '<' to "<",
    '>' to ">",
)

private val UNARY_PREFIX_TOKENS = setOf(
    "=", "+", "−", "-", "<", ">", "≤", "≥", "≠", "≈", "±", "∓", "(", "[", "{", ",", ":", "→", "⇒",
)

private val BIG_OPERATORS = mapOf(
    "sum" to "∑",
    "prod" to "∏",
    "int" to "∫",
    "iint" to "∬",
    "oint" to "∮",
    "lim" to "lim",
    "bigcup" to "⋃",
    "bigcap" to "⋂",
)

private val FUNCTIONS = setOf(
    "sin", "cos", "tan", "cot", "sec", "csc",
    "arcsin", "arccos", "arctan", "sinh", "cosh", "tanh",
    "log", "ln", "exp", "det", "dim", "gcd", "max", "min", "arg", "mod",
)

private val BLACKBOARD_BOLD = mapOf(
    'R' to "ℝ", 'N' to "ℕ", 'Z' to "ℤ", 'Q' to "ℚ", 'C' to "ℂ", 'E' to "𝔼", 'P' to "ℙ",
)

private val SYMBOLS = mapOf(
    // Greek lowercase
    "alpha" to "α", "beta" to "β", "gamma" to "γ", "delta" to "δ", "epsilon" to "ϵ",
    "varepsilon" to "ε", "zeta" to "ζ", "eta" to "η", "theta" to "θ", "vartheta" to "ϑ",
    "iota" to "ι", "kappa" to "κ", "lambda" to "λ", "mu" to "μ", "nu" to "ν",
    "xi" to "ξ", "pi" to "π", "rho" to "ρ", "sigma" to "σ", "tau" to "τ",
    "upsilon" to "υ", "phi" to "ϕ", "varphi" to "φ", "chi" to "χ", "psi" to "ψ", "omega" to "ω",
    // Greek uppercase
    "Gamma" to "Γ", "Delta" to "Δ", "Theta" to "Θ", "Lambda" to "Λ", "Xi" to "Ξ",
    "Pi" to "Π", "Sigma" to "Σ", "Upsilon" to "Υ", "Phi" to "Φ", "Psi" to "Ψ", "Omega" to "Ω",
    // Operators & relations
    "pm" to " ± ", "mp" to " ∓ ", "times" to " × ", "div" to " ÷ ", "cdot" to " · ",
    "ast" to " ∗ ", "star" to " ⋆ ", "circ" to " ∘ ", "oplus" to " ⊕ ", "otimes" to " ⊗ ",
    "leq" to " ≤ ", "le" to " ≤ ", "geq" to " ≥ ", "ge" to " ≥ ", "neq" to " ≠ ", "ne" to " ≠ ",
    "approx" to " ≈ ", "equiv" to " ≡ ", "sim" to " ∼ ", "simeq" to " ≃ ", "propto" to " ∝ ",
    "ll" to " ≪ ", "gg" to " ≫ ", "in" to " ∈ ", "notin" to " ∉ ", "subset" to " ⊂ ",
    "subseteq" to " ⊆ ", "supset" to " ⊃ ", "supseteq" to " ⊇ ", "cup" to " ∪ ", "cap" to " ∩ ",
    "emptyset" to "∅", "varnothing" to "∅",
    // Logic & arrows
    "forall" to "∀", "exists" to "∃", "neg" to "¬", "land" to " ∧ ", "lor" to " ∨ ",
    "to" to " → ", "rightarrow" to " → ", "leftarrow" to " ← ", "leftrightarrow" to " ↔ ",
    "Rightarrow" to " ⇒ ", "Leftarrow" to " ⇐ ", "Leftrightarrow" to " ⇔ ", "iff" to " ⇔ ",
    "mapsto" to " ↦ ", "implies" to " ⇒ ",
    // Misc
    "infty" to "∞", "partial" to "∂", "nabla" to "∇", "degree" to "°",
    "ldots" to "…", "cdots" to "⋯", "dots" to "…", "vdots" to "⋮", "ddots" to "⋱",
    "angle" to "∠", "perp" to " ⊥ ", "parallel" to " ∥ ", "therefore" to " ∴ ", "because" to " ∵ ",
    "quad" to "  ", "qquad" to "    ",
)

private val SUPERSCRIPTS = mapOf(
    '0' to '⁰', '1' to '¹', '2' to '²', '3' to '³', '4' to '⁴',
    '5' to '⁵', '6' to '⁶', '7' to '⁷', '8' to '⁸', '9' to '⁹',
    '+' to '⁺', '-' to '⁻', '−' to '⁻', '=' to '⁼', '(' to '⁽', ')' to '⁾',
    'n' to 'ⁿ', 'i' to 'ⁱ', 'x' to 'ˣ', 'y' to 'ʸ', 'a' to 'ᵃ', 'b' to 'ᵇ',
    'c' to 'ᶜ', 'd' to 'ᵈ', 'e' to 'ᵉ', 'k' to 'ᵏ', 'm' to 'ᵐ', 't' to 'ᵗ',
)

private val SUBSCRIPTS = mapOf(
    '0' to '₀', '1' to '₁', '2' to '₂', '3' to '₃', '4' to '₄',
    '5' to '₅', '6' to '₆', '7' to '₇', '8' to '₈', '9' to '₉',
    '+' to '₊', '-' to '₋', '−' to '₋', '=' to '₌', '(' to '₍', ')' to '₎',
    'a' to 'ₐ', 'e' to 'ₑ', 'i' to 'ᵢ', 'j' to 'ⱼ', 'k' to 'ₖ', 'm' to 'ₘ',
    'n' to 'ₙ', 'o' to 'ₒ', 'p' to 'ₚ', 'r' to 'ᵣ', 's' to 'ₛ', 't' to 'ₜ',
    'u' to 'ᵤ', 'v' to 'ᵥ', 'x' to 'ₓ',
)
