package io.getstream.agents.android.ui

/**
 * What a person did in a reply's generated UI that the agent should hear about, such as tapping a
 * place or submitting a form.
 *
 * Send it as their next message: [label] is its text, what people read in the conversation, and
 * [json] holds the action for the agent.
 *
 * ```
 * state.createResponse(action.label, uiAction = action.json)
 * ```
 *
 * @param messageId The reply whose UI it came from.
 * @param format The format of that UI.
 * @param name What happened, such as an event of an app's component (`ask_about`) or OpenUI's
 * `continue_conversation`.
 * @param label What the person did, in their words, such as "Tell me more about St. Naum".
 * @param payload The details in the format's own shape, such as what was chosen and a form's
 * values, as plain Kotlin values.
 */
public data class AIUIAction(
    val messageId: String,
    val format: AIUIFormat,
    val name: String,
    val label: String,
    val payload: Map<String, Any?> = emptyMap(),
) {
    /** The action as the JSON object an agent's backend reads. */
    val json: Map<String, Any?>
        get() = mapOf(
            "v" to 1,
            "message_id" to messageId,
            "format" to format.rawValue,
            "name" to name,
            "payload" to payload,
        )

    /** The action as the custom data of the person's message, under [CUSTOM_DATA_KEY]. */
    val customData: Map<String, Any> get() = mapOf(CUSTOM_DATA_KEY to json)

    public companion object {
        /** The custom field of the person's message that holds the action. */
        public const val CUSTOM_DATA_KEY: String = "ai_ui_action"
    }
}

/** The most a `ui_action` may take as JSON: the agents router refuses a larger one. */
internal const val UI_ACTION_MAX_BYTES: Int = 8 * 1024

/**
 * Why the agent's backend would refuse [action], a `ui_action` such as an [AIUIAction]'s `json`,
 * or `null` when it would take it: it names its reply, its format and what happened, in at most
 * [UI_ACTION_MAX_BYTES] of JSON. The router's refusal would lose the person's message with it.
 */
internal fun uiActionProblem(action: Map<String, Any?>): String? {
    if ((action["message_id"] as? String).isNullOrEmpty()) return "an action names the reply it came from"
    if ((action["format"] as? String).isNullOrEmpty()) return "an action names the format of its UI"
    if ((action["name"] as? String).isNullOrEmpty()) return "an action names what happened"
    val json = try {
        Json.write(action)
    } catch (_: org.json.JSONException) {
        return "an action carries only JSON"
    }
    val bytes = json.toByteArray(Charsets.UTF_8).size
    return if (bytes > UI_ACTION_MAX_BYTES) {
        "an action takes at most $UI_ACTION_MAX_BYTES bytes as JSON, and this one takes $bytes"
    } else {
        null
    }
}
