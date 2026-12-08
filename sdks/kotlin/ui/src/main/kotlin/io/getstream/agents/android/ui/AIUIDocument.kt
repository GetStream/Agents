package io.getstream.agents.android.ui

/**
 * The UI a reply shows in place of its text, which the agent wrote in a format such as OpenUI.
 *
 * The agent's backend writes it in the reply's `ai_ui` custom field, which [AgentSessionState]
 * reads into a [MessagePart.UI]. The reply's text stays readable on its own, for wherever the UI
 * can't show, such as a push notification or an app without a renderer for the format:
 *
 * ```json
 * "ai_ui": { "v": 1, "format": "openui", "status": "streaming", "content": "root = Card([title])" }
 * ```
 *
 * @param format The format it is written in.
 * @param version The format's version, when the agent names one.
 * @param isStreaming Whether the agent is still writing it.
 * @param content The document in its format's own shape: a program's text, or JSON as plain
 * Kotlin values (maps, lists, strings, numbers, booleans and `null`).
 */
public data class AIUIDocument(
    val format: AIUIFormat,
    val version: String? = null,
    val isStreaming: Boolean = false,
    val content: Any?,
) {
    /** The content when it is text, such as an OpenUI program. */
    val text: String? get() = content as? String

    public companion object {
        /** The custom field of a message that holds its document. */
        public const val CUSTOM_DATA_KEY: String = "ai_ui"

        /** The newest version of the `ai_ui` field this SDK reads. */
        public const val SUPPORTED_VERSION: Int = 1

        /**
         * Reads the document a message carries in its custom data, or returns `null` when it
         * carries none this SDK can read.
         *
         * @param customData The message's custom data.
         */
        public fun from(customData: Map<String, Any?>): AIUIDocument? {
            val fields = customData[CUSTOM_DATA_KEY] as? Map<*, *> ?: return null
            val format = (fields["format"] as? String)?.takeIf { it.isNotEmpty() } ?: return null
            val content = fields["content"] ?: return null
            // A newer field may mean something else.
            val envelope = fields["v"]
            if (envelope is Number && envelope.toDouble() > SUPPORTED_VERSION) return null
            return AIUIDocument(
                format = AIUIFormat(format),
                version = (fields["version"] as? String)?.takeIf { it.isNotEmpty() },
                isStreaming = fields["status"] == "streaming",
                content = content,
            )
        }
    }
}

/**
 * The document of a reply's [MessagePart.UI]. Its content is the part's text, or, for a format
 * other than OpenUI, the JSON object or array that text holds, as plain Kotlin values.
 */
internal fun AIUIDocument.Companion.from(part: MessagePart.UI): AIUIDocument = AIUIDocument(
    format = AIUIFormat(part.format),
    version = part.version?.takeIf { it.isNotEmpty() },
    isStreaming = part.isStreaming,
    content = if (part.format == AIUIFormat.OpenUI.rawValue) part.content else jsonOrText(part.content),
)

// The JSON object or array a part's content holds whole, or its text: a document still being
// written, or a stream of JSON objects one after another, stays text.
private fun jsonOrText(content: String): Any? {
    val start = content.trimStart().firstOrNull()
    if (start != '{' && start != '[') return content
    return Json.parseOrNull(content) ?: content
}

/**
 * The UI a message shows, from its last [MessagePart.UI], or `null` when it carries none or one
 * this SDK can't read, such as an `ai_ui` field of a newer `v`.
 */
internal val AIMessage.uiDocument: AIUIDocument?
    get() = (parts.lastOrNull { it is MessagePart.UI } as MessagePart.UI?)?.document

/** The part's document, or `null` when the `ai_ui` field it came in is one this SDK can't read. */
internal val MessagePart.UI.document: AIUIDocument?
    get() {
        if (raw.isNotEmpty() && AIUIDocument.from(mapOf(AIUIDocument.CUSTOM_DATA_KEY to raw)) == null) return null
        return AIUIDocument.from(this)
    }
