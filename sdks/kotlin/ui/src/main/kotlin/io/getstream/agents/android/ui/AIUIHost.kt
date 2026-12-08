package io.getstream.agents.android.ui

import android.content.ActivityNotFoundException
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.platform.UriHandler
import io.getstream.agents.android.core.AgentTool
import io.getstream.agents.android.ui.internal.DefaultLinkSchemes
import io.getstream.agents.android.ui.internal.isOpenableLink
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.json.JSONException
import java.util.Locale
import kotlin.coroutines.cancellation.CancellationException

/**
 * The generated UI of one conversation: the renderers of the formats it reads, the app's
 * components and tools, each reply's state, and where what the person does in it goes.
 *
 * A reply carries its UI as an [AIUIDocument], which shows in place of its text when one of the
 * host's renderers reads its format. Keep one host for as long as its conversation shows, such as
 * in a `ViewModel`, so each reply's UI keeps its state across scrolling and configuration
 * changes. It is confined to the main thread.
 *
 * ```
 * val ui = AIUIHost(
 *     renderers = listOf(OpenUIRenderer(), A2UIRenderer()),
 *     components = listOf(placeCard),
 * ) { action ->
 *     state.createResponse(action.label, uiAction = action.json)
 * }
 *
 * AgentSessionScreen(state = state, ui = ui)
 * ```
 *
 * @param renderers The renderer of each format the agent writes, the first one listed asked first.
 * @param components The app's views the agent can place.
 * @param tools The app's tools a reply's UI can run on this device, which the agent's instructions
 * list. They run without asking the person, and only when the person does something that runs
 * them, unless [readOnlyTools] names them. They are apart from the tools the agent calls.
 * @param readOnlyTools The names of the [tools] that only read, which run whenever the UI asks,
 * such as to load data while it shows.
 * @param linkSchemes The kinds of link a reply's UI may open: web and email links by default
 * (`http`, `https` and `mailto`). The agent writes every link, so add another scheme only when the
 * app wants it.
 * @param open Opens a link from a reply's UI that [linkSchemes] lets open, such as to show it inside
 * the app. By default, the link opens with the `UriHandler` the UI is given, such as
 * `LocalUriHandler.current`.
 * @param send Sends what the person did to the agent, as their next message.
 */
public class AIUIHost(
    renderers: List<AIUIRenderer>,
    components: List<AIUIComponent> = emptyList(),
    tools: List<AgentTool> = emptyList(),
    readOnlyTools: Set<String> = emptySet(),
    linkSchemes: Set<String> = DefaultLinkSchemes,
    open: ((url: String) -> Unit)? = null,
    private val send: (AIUIAction) -> Unit,
) {
    /** The renderer of each format the agent writes, the first one listed asked first. */
    public val renderers: List<AIUIRenderer> = renderers.toList()

    /** The app's views the agent can place. */
    public val components: List<AIUIComponent> = components.toList()

    private val tools: Map<String, AgentTool> = tools.distinctBy { it.name }.associateBy { it.name }
    private val readOnlyTools: Set<String> = readOnlyTools.toSet()

    // The app's tools a reply's UI can run, in a steady order for the agent's instructions.
    private val toolDefinitions: List<AIUIToolDefinition> = this.tools.values
        .map { tool ->
            AIUIToolDefinition(
                name = tool.name,
                description = tool.description,
                inputSchema = tool.parameters?.let(::plainObject),
                isReadOnly = tool.name in this.readOnlyTools,
            )
        }
        .sortedBy { it.name }
    private val openLink: ((url: String) -> Unit)? = open
    private val linkSchemes: Set<String> = linkSchemes.mapTo(mutableSetOf()) { it.lowercase(Locale.ROOT) }
    private val engines = mutableMapOf<Int, AIUIEngine>()
    private val states = mutableMapOf<String, Any?>()

    // Snapshot state like the engines' own, so a composition that is thrown away forgets what it
    // received along with what the engines did with it.
    private val received = mutableStateMapOf<String, AIUIDocument>()

    /**
     * The app's component the agent places by [name].
     *
     * @param name The component's name.
     */
    public fun component(name: String): AIUIComponent? = components.firstOrNull { it.name == name }

    /**
     * Whether one of its renderers reads [document]. The one that does can still show nothing of
     * its own for a reply, which then shows its text, as [showsUI] tells.
     *
     * @param document A reply's document.
     */
    public fun canShow(document: AIUIDocument): Boolean = position(document) != null

    /**
     * Whether a reply shows its UI rather than its text: one of the host's renderers reads
     * [document], and shows something of its own for the reply.
     *
     * @param document The reply's document.
     * @param messageId The reply's id.
     */
    public fun showsUI(document: AIUIDocument, messageId: String): Boolean = content(document, messageId) != null

    /**
     * Sends what the person did to the agent.
     *
     * @param action What they did, and in which reply's UI.
     */
    public fun send(action: AIUIAction) {
        send.invoke(action)
    }

    /**
     * Runs one of the app's tools for a reply's UI, such as to load data on this device.
     *
     * @param name The tool's name.
     * @param arguments Its arguments, as plain Kotlin values.
     * @param userInitiated Whether the person asked for it, such as with a tap, rather than the UI
     * while it shows. Only a read-only tool runs when they didn't.
     * @return The tool's output, as plain Kotlin values: its JSON read, its words when it answers
     * in words rather than JSON, or `null` when it says nothing.
     * @throws AIUIToolException When the host has no such tool, it is not read-only and the person
     * did not ask for it, or it fails or throws.
     */
    public suspend fun runTool(
        name: String,
        arguments: Map<String, Any?> = emptyMap(),
        userInitiated: Boolean = false,
    ): Any? {
        val tool = runnable(name, userInitiated)
        val text = run(tool, argumentsObject(arguments))
        if (text.isEmpty()) return null
        // A tool that answers in words rather than JSON gives the UI its words.
        return try {
            Json.parse(text)
        } catch (_: JSONException) {
            text
        }
    }

    // The tool of that name, when it may run: a read-only one whenever the UI asks, any other only
    // when the person asked for it.
    private fun runnable(name: String, userInitiated: Boolean): AgentTool {
        val tool = tools[name] ?: throw AIUIToolException("No tool named $name")
        if (!userInitiated && name !in readOnlyTools) {
            throw AIUIToolException("$name isn't read-only, so it runs only when the person asks for it")
        }
        return tool
    }

    // What the tool says. A tool that throws fails with its own reason, as the agent would be told.
    @Suppress("TooGenericExceptionCaught")
    private suspend fun run(tool: AgentTool, arguments: JsonObject): String = try {
        tool.run(arguments).text
    } catch (cancellation: CancellationException) {
        // Rethrows when the caller is cancelled; otherwise the tool's own timeout.
        currentCoroutineContext().ensureActive()
        throw AIUIToolException("${tool.name} timed out")
    } catch (error: Exception) {
        throw AIUIToolException(error.message?.takeIf { it.isNotBlank() } ?: "${tool.name} failed")
    }

    /**
     * Whether a reply's UI may open [url]: a link of one of the host's `linkSchemes`, web and
     * email links by default, with a host of its own when it is a web link.
     *
     * @param url The link the agent wrote.
     */
    public fun canOpen(url: String): Boolean = isOpenableLink(url, linkSchemes)

    /**
     * Opens a link from a reply's UI, when [canOpen] lets it: with the host's `open` when it has
     * one, otherwise with [uriHandler].
     *
     * @param url The link the agent wrote.
     * @param uriHandler What opens it when the host has no `open`, such as `LocalUriHandler.current`.
     * @return Whether the link was opened.
     */
    public fun open(url: String, uriHandler: UriHandler): Boolean {
        if (!canOpen(url)) return false
        openLink?.let { openLink ->
            openLink(url)
            return true
        }
        return try {
            uriHandler.openUri(url)
            true
        } catch (_: IllegalArgumentException) {
            // No app on the device opens it.
            false
        } catch (_: ActivityNotFoundException) {
            false
        }
    }

    /**
     * The state a reply's UI was left in, such as a form's values, kept while the host is.
     *
     * @param messageId The reply's id.
     */
    public fun state(messageId: String): Any? = states[messageId]

    /**
     * Keeps the state a reply's UI was left in, or forgets it when [state] is `null`.
     *
     * @param messageId The reply's id.
     * @param state The state to keep, as plain Kotlin values.
     */
    public fun setState(messageId: String, state: Any?) {
        if (state == null) states.remove(messageId) else states[messageId] = state
    }

    /**
     * Gives its renderers the UI of the conversation's replies, oldest first, as each arrives or
     * changes, whether or not the reply is on screen, so a format whose later replies change an
     * earlier one's UI follows them all. It also tells them when a reply leaves the conversation,
     * or its UI does, such as when it is deleted. `MessageList` does it when it is given the host:
     * call it with the conversation's messages when you show replies yourself with [AIUIContent].
     *
     * @param messages The conversation's messages, oldest first.
     */
    public fun receive(messages: List<AIMessage>) {
        val documents = LinkedHashMap<String, AIUIDocument>()
        messages.forEach { message ->
            val document = message.uiDocument
            if (message.role != MessageRole.User && document != null) documents[message.id] = document
        }
        // What it received is its own bookkeeping, not something to recompose for.
        Snapshot.withoutReadObservation {
            (received.keys - documents.keys).forEach { messageId ->
                val document = received.remove(messageId) ?: return@forEach
                states.remove(messageId)
                position(document)?.let { engine(it).remove(messageId) }
            }
            documents.forEach { (messageId, document) ->
                if (received[messageId] != document) {
                    received[messageId] = document
                    position(document)?.let { engine(it).receive(document, messageId) }
                }
            }
        }
    }

    /**
     * What the agent's backend needs to write UI this app shows, as plain Kotlin values: each
     * format it reads, with what its renderer adds, such as the instructions that list the app's
     * tools, and the app's components.
     */
    public val capabilities: Map<String, Any?>
        get() = mapOf(
            "v" to 1,
            "renderers" to renderers.map { renderer ->
                renderer.capabilities(components, toolDefinitions) + ("format" to renderer.format.rawValue)
            },
            "components" to components.map { it.definition.toJson() },
        )

    /** The content of a reply's document from the first renderer that reads its format and version. */
    internal fun content(document: AIUIDocument, messageId: String): (@Composable () -> Unit)? {
        val position = position(document) ?: return null
        return engine(position).content(document, messageId)
    }

    private fun position(document: AIUIDocument): Int? = renderers
        .indexOfFirst { it.format == document.format && it.supports(document.version) }
        .takeIf { it >= 0 }

    // The engine of the renderer at this position, made the first time it is needed.
    private fun engine(position: Int): AIUIEngine = engines.getOrPut(position) { renderers[position].makeEngine(this) }
}

/**
 * A tool a reply's UI ran that the host has none of, may not run, or that failed.
 *
 * @param message Why, for logs.
 */
public class AIUIToolException(message: String) : Exception(message)

// A tool's arguments as the JSON object it reads.
private fun argumentsObject(arguments: Map<String, Any?>): JsonObject =
    kotlinx.serialization.json.Json.parseToJsonElement(Json.write(arguments)).jsonObject

// A JSON object as plain Kotlin values.
private fun plainObject(json: JsonObject): Map<String, Any?> = Json.parseObject(json.toString())

/** The host [AIMessageItem] draws a reply's UI with, which [AgentSessionScreen] and [MessageList] provide. */
internal val LocalAIUIHost: ProvidableCompositionLocal<AIUIHost?> = staticCompositionLocalOf { null }
