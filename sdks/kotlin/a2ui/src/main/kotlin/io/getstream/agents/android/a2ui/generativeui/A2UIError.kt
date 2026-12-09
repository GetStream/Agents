package io.getstream.agents.android.a2ui.generativeui

import io.getstream.agents.android.a2ui.core.RendererError

/**
 * A problem with a reply's A2UI, as A2UI reports it to the agent: a message that doesn't read, a
 * component or function its catalog doesn't have, or a value its data model can't take.
 *
 * @param code The error's code in A2UI 1.0, such as `VALIDATION_FAILED`.
 * @param message What went wrong, written for the agent.
 * @param surfaceId The surface it happened on, when it belongs to one.
 * @param path A JSON Pointer to the part of the agent's message at fault, when there is one.
 */
public data class A2UIError internal constructor(
    public val code: String,
    public val message: String,
    public val surfaceId: String? = null,
    public val path: String? = null,
) {
    internal constructor(error: RendererError) : this(error.code, error.message, error.surfaceId, error.path)

    override fun toString(): String = "$code: $message"
}
