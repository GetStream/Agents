package io.getstream.agents.android.ui

/**
 * The language a reply's generated UI is written in, such as OpenUI. It is an open set: each
 * renderer says which one it reads.
 *
 * @param rawValue The format's name, as the agent writes it in `ai_ui.format`.
 */
@JvmInline
public value class AIUIFormat(public val rawValue: String) {
    override fun toString(): String = rawValue

    public companion object {
        /** [OpenUI](https://github.com/thesysdev/openui) Lang, a compact program. */
        public val OpenUI: AIUIFormat = AIUIFormat("openui")

        /** [A2UI](https://a2ui.org), JSON messages that build surfaces. */
        public val A2UI: AIUIFormat = AIUIFormat("a2ui")
    }
}
