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
