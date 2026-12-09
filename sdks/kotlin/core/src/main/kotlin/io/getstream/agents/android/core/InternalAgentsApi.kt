package io.getstream.agents.android.core

/**
 * Marks internal SPI used by companion Stream Agents modules (`stream-agents-android-voice`,
 * `stream-agents-android-ui`). Not part of the stable public API for application code.
 */
@RequiresOptIn(
    level = RequiresOptIn.Level.ERROR,
    message = "Internal Stream Agents API for companion SDK modules. Do not call from application code.",
)
@Retention(AnnotationRetention.BINARY)
public annotation class InternalAgentsApi
