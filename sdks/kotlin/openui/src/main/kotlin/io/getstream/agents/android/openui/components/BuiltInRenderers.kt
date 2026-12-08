package io.getstream.agents.android.openui.components

import io.getstream.agents.android.openui.rendering.ComponentRenderer

/** Registry of the built-in renderers (data-only components such as `Series` have none). */
internal object BuiltInRenderers {
    enum class Flavor { Chat, Standard }

    /** Renderers shared by both libraries. */
    private val shared: Map<String, ComponentRenderer>
        get() = contentRenderers + tableRenderers + chartRenderers + formRenderers + actionRenderers + layoutRenderers +
            cardRenderers

    fun forLibrary(flavor: Flavor): Map<String, ComponentRenderer?> = when (flavor) {
        Flavor.Chat -> shared + chatContentRenderers + chatActionRenderers + chatLayoutRenderers
        Flavor.Standard -> shared + standardContentRenderers + standardLayoutRenderers
    }
}
