package io.getstream.agents.android.core

import kotlin.time.Instant
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.longOrNull

/** Who said something. */
public data class Participant(
    val id: String,
    val userId: String,
    val name: String,
) {
    /** What to show for this participant: their name, or their user id when they have none. */
    public val display: String get() = name.ifEmpty { userId }
}

/**
 * One event on a session's socket.
 *
 * The fields are kept as they arrived so that an event added to the router after this SDK
 * shipped still reaches the caller, its [kind] carrying the router's name for it. A `when` over
 * [kind] with an `else` covers what is known; `event["whatever"]` covers the rest.
 */
public data class AgentEvent(
    /** The router's own name for this event, always present. */
    val type: String,
    /** The event's fields, flattened as the router sends them, without `type`. */
    val fields: JsonObject = JsonObject(emptyMap()),
) {
    /**
     * What kind of event this is, which is one of the constants on [Kind] unless the router added
     * it after this SDK shipped.
     */
    public val kind: Kind get() = Kind(type)

    /** One field, or [JsonNull] when the event has none by that name. */
    public operator fun get(key: String): JsonElement = fields[key] ?: JsonNull

    /** What was said, transcribed or generated, depending on the event. */
    public val text: String get() = string("text")

    /** The turn this belongs to, or the empty string for events outside a turn. */
    public val turnId: String get() = string("turn_id")

    /** What went wrong, for `error` and for the events that carry a failure of their own. */
    public val errorText: String get() = string("error")

    /** Who this is about, or null for the events that are about nobody. */
    public val participant: Participant?
        get() {
            val fields = this["participant"] as? JsonObject ?: return null
            return Participant(
                id = fields.string("id"),
                userId = fields.string("user_id"),
                name = fields.string("name"),
            )
        }

    /** A tool the model wants run, or null when this event is not a tool call. */
    public val toolCall: ToolCall?
        get() = if (kind != Kind.ToolCall) null else ToolCall(
            id = string("id"),
            name = string("name"),
            arguments = string("arguments"),
            requestId = string("request_id"),
            turnId = turnId,
            run = (this["run"] as? JsonPrimitive)?.booleanOrNull ?: true,
            approved = (this["approved"] as? JsonPrimitive)?.booleanOrNull ?: false,
        )

    /**
     * The call's whole state on a `tool_call.started`, `tool_call.progress` or
     * `tool_call.finished`, or null for any other event.
     */
    public val toolCallState: ToolCallState?
        get() {
            if (kind != Kind.ToolCallStarted && kind != Kind.ToolCallProgress && kind != Kind.ToolCallFinished) return null
            val id = string("tool_call_id").ifEmpty { return null }
            return ToolCallState(
                id = id,
                tool = string("tool"),
                turnId = turnId,
                status = ToolCallState.Status(string("status")),
                progress = string("progress"),
                startedAt = timestamp("started_at"),
                durationMs = (this["duration_ms"] as? JsonPrimitive)?.longOrNull ?: 0,
                approvedAt = timestamp("approved_at"),
                rejectedAt = timestamp("rejected_at"),
                error = string("error"),
                displayTitle = string("display_title"),
                custom = this["custom"] as? JsonObject ?: JsonObject(emptyMap()),
            )
        }

    /**
     * A connector tool call the provider refused because the person's own connection lacks
     * access it asked for, and the step-up consent the router began for it, or null when this
     * event is not one. The old grant keeps working until the step-up succeeds, and the same
     * call works afterwards in the same session.
     *
     * The person grants it as they sign in to a connector: in a session opened with a
     * [SessionOptions.returnUrl] in the app's own scheme, open
     * [ConnectorScopeRequired.authorizationUrl] in a Custom Tab, and the router carries the
     * consent back to the app at that scheme. In a session opened without one, the launch page
     * waits for a page of the dashboard to hand it the token, so an app cannot finish it.
     */
    public val connectorScopeRequired: ConnectorScopeRequired?
        get() = if (kind != Kind.ConnectorScopeRequired) null else ConnectorScopeRequired(
            name = string("name"),
            connectorId = string("connector_id"),
            connectionId = string("connection_id"),
            scopes = (this["scopes"] as? JsonArray).orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull },
            authorizationId = string("authorization_id"),
            launchUrl = string("launch_url"),
            handoffToken = string("handoff_token"),
            expiresAt = timestamp("expires_at"),
        )

    /**
     * What an `error` event reports, or null when this event is not one: which part of the agent
     * failed, the router's code for it, and its words.
     */
    public val error: Error?
        get() = if (kind != Kind.Error) null else Error(
            context = ErrorContext(string("context")),
            code = string("code"),
            message = errorText,
        )

    /** A string field, or the empty string. */
    public fun string(key: String): String = fields.string(key)

    /**
     * A timestamp field, or null when it is missing or not one: a frame is read tolerantly, so a
     * time it cannot read is left out rather than ending the conversation.
     */
    private fun timestamp(key: String): Instant? = try {
        instantOrNull(string(key))
    } catch (_: AgentsException.Unreadable) {
        null
    }

    /**
     * The router's name for an event. The events it documents are named here, and one it added
     * after this SDK shipped is kept as it came, so a `when` with an `else` covers both, and an
     * event named here later breaks no app. [AgentSession.on] takes any of them.
     */
    @JvmInline
    public value class Kind(public val wire: String) {
        public companion object {
            public val Joined: Kind = Kind("joined")

            public val ParticipantJoined: Kind = Kind("participant_joined")

            public val ParticipantLeft: Kind = Kind("participant_left")

            public val SpeechStarted: Kind = Kind("speech_started")

            public val SpeechStopped: Kind = Kind("speech_stopped")

            public val Hearing: Kind = Kind("hearing")

            public val Heard: Kind = Kind("heard")

            public val Decision: Kind = Kind("decision")

            public val Responding: Kind = Kind("responding")

            public val ResponseDelta: Kind = Kind("response_delta")

            public val ReasoningDelta: Kind = Kind("reasoning_delta")

            public val Responded: Kind = Kind("responded")

            public val UiDelta: Kind = Kind("ui_delta")

            public val UiCompleted: Kind = Kind("ui_completed")

            public val Blocked: Kind = Kind("blocked")

            public val Spoke: Kind = Kind("spoke")

            public val Turn: Kind = Kind("turn")

            public val Delegated: Kind = Kind("delegated")

            public val TaskSettled: Kind = Kind("task_settled")

            public val TaskCancelled: Kind = Kind("task_cancelled")

            public val ToolCall: Kind = Kind("tool_call")

            public val ToolCancel: Kind = Kind("tool_cancel")

            public val ToolHeld: Kind = Kind("tool_held")

            public val ToolStarted: Kind = Kind("tool_started")

            public val ToolUpdated: Kind = Kind("tool_updated")

            public val ToolRan: Kind = Kind("tool_ran")

            public val ToolCallStarted: Kind = Kind("tool_call.started")

            public val ToolCallProgress: Kind = Kind("tool_call.progress")

            public val ToolCallFinished: Kind = Kind("tool_call.finished")

            public val Transferred: Kind = Kind("transferred")

            public val Pressed: Kind = Kind("pressed")

            public val LookedUp: Kind = Kind("looked_up")

            public val Backchannel: Kind = Kind("backchannel")

            public val Interrupted: Kind = Kind("interrupted")

            public val OverlapDecided: Kind = Kind("overlap_decided")

            public val ConversationCompacted: Kind = Kind("conversation_compacted")

            public val ConversationUpdated: Kind = Kind("conversation_updated")

            public val ConnectorScopeRequired: Kind = Kind("connector_scope_required")

            public val CommandAccepted: Kind = Kind("command_accepted")

            public val CommandStopped: Kind = Kind("command_stopped")

            public val ModelsChanged: Kind = Kind("models_changed")

            public val Error: Kind = Kind("error")

            public val Left: Kind = Kind("left")

            /**
             * A line the agent says as written rather than asking the model, such as its
             * greeting. On a call it comes in place of `responded`, the model's answer to
             * somebody.
             */
            public val Said: Kind = Kind("said")

            /**
             * One of the agent's utterances started being heard on the call. It comes before its
             * `spoke`.
             */
            public val Speaking: Kind = Kind("speaking")

            /** One attempt at a provider: what for, which model, and how long it took. */
            public val ModelCall: Kind = Kind("model_call")

            /** A `tool_approval` no waiting call took, with the ids it named and `reason`. */
            public val ToolApprovalIgnored: Kind = Kind("tool_approval_ignored")

            /** A `tool_result` no call took, with the ids it named and `reason`. */
            public val ToolResultIgnored: Kind = Kind("tool_result_ignored")

            /** An optional connector the session opened without: `name`, `connector_id` and `reason`. */
            public val ConnectorUnavailable: Kind = Kind("connector_unavailable")

            /**
             * The first frame of a socket opened to resume: the `cursor` it carries on from, and
             * `complete`, false when some frames after it were no longer kept.
             */
            public val Resumed: Kind = Kind("resumed")

            /**
             * Sent every `interval_ms` to a socket opened with `healthcheck=true`, so a client that
             * cannot see the WebSocket pings can tell the socket is dead. It carries no `cursor`.
             */
            public val Healthcheck: Kind = Kind("healthcheck")
        }
    }

    /** A request from the model to run one of the caller's functions. */
    public data class ToolCall(
        val id: String,
        val name: String,
        /** The arguments as the model wrote them, which is a JSON object encoded as a string. */
        val arguments: String,
        /** Repeated on the answer, so a result cannot be adopted by another request or turn. */
        val requestId: String,
        val turnId: String,
        /** Whether this device is the one to run it: every watcher is sent every call. */
        val run: Boolean = true,
        /** Whether the person already said yes to it, on a voice call, so nobody asks again. */
        val approved: Boolean = false,
    ) {
        /** The arguments decoded, or an empty object if the model wrote something else. */
        public val argumentValues: JsonObject
            get() = try {
                wire.parseToJsonElement(arguments).jsonObject
            } catch (_: SerializationException) {
                JsonObject(emptyMap())
            } catch (_: IllegalArgumentException) {
                JsonObject(emptyMap())
            }
    }

    /** One tool call as the session last reported it, whichever process runs it. */
    public data class ToolCallState(
        /** The call's `tool_call_id`. */
        val id: String,
        val tool: String,
        val turnId: String,
        val status: Status,
        /** The last thing said about the call while it runs, such as "Searching for flights", or the question it waits on. */
        val progress: String,
        val startedAt: Instant?,
        /** From [startedAt] to this report; once finished, how long the call took. */
        val durationMs: Long,
        /** When a person allowed the call. */
        val approvedAt: Instant?,
        /** When a person declined the call, or its wait for them passed. */
        val rejectedAt: Instant?,
        /** Why a failed call failed, or what a declined one shows. */
        val error: String,
        /** What the call is doing, such as "Checking the weather", as its tool was declared with, or empty for none. */
        val displayTitle: String = "",
        /** What the tool last sent for the app to show, such as a card under the message. Kept once the call finishes. */
        val custom: JsonObject = JsonObject(emptyMap()),
    ) {
        /**
         * What to call the call in the conversation: [progress] while it runs or waits, otherwise
         * [displayTitle], or [tool] for a tool declared without one.
         */
        public val title: String
            get() = when {
                (status == Status.InProgress || status == Status.Waiting) && progress.isNotEmpty() -> progress
                else -> displayTitle.ifEmpty { tool }
            }

        /**
         * Where a call stands. A status the router added after this SDK shipped keeps its name in
         * [wire] and is none of the constants here, so a `when` over it needs an `else`.
         */
        @JvmInline
        public value class Status(public val wire: String) {
            /** Whether the call is over. A status this SDK does not know is not. */
            public val isFinished: Boolean get() = this == Success || this == Failed || this == Cancelled

            public companion object {
                public val InProgress: Status = Status("in_progress")

                /** Held for a person's approval. */
                public val Waiting: Status = Status("waiting")

                public val Success: Status = Status("success")

                public val Failed: Status = Status("failed")

                public val Cancelled: Status = Status("cancelled")
            }
        }
    }

    /** The access a connector tool call needs, and where the person grants it. */
    public data class ConnectorScopeRequired(
        /** The binding's alias. */
        val name: String,
        val connectorId: String,
        val connectionId: String,
        /** What the provider asked for, empty for a claims challenge. */
        val scopes: List<String>,
        val authorizationId: String,
        val launchUrl: String,
        val handoffToken: String,
        val expiresAt: Instant?,
    ) {
        /**
         * What an app opens to grant it: [launchUrl] with [handoffToken] in its fragment, which
         * no server and no Referer sees.
         */
        public val authorizationUrl: String get() = "$launchUrl#handoff_token=$handoffToken"
    }

    /** A failure the router reports on the session's socket, which does not end the session. */
    public data class Error(
        /** The part of the agent that failed. */
        val context: ErrorContext,
        /**
         * The router's code for the failure, such as `prompt_injection` for a question the screen
         * refused, or the empty string when it names none.
         */
        val code: String,
        /** What went wrong, as the router said it. */
        val message: String,
    )

    /**
     * The part of the agent an [Error] is about. One the router added after this SDK shipped
     * keeps its name in [wire] and is none of the constants here, so a `when` over it needs an
     * `else`.
     */
    @JvmInline
    public value class ErrorContext(public val wire: String) {
        public companion object {
            /** The model writing a reply. */
            public val Llm: ErrorContext = ErrorContext("llm")

            /** The speech-to-speech model answering on a call. */
            public val Sts: ErrorContext = ErrorContext("sts")

            /** The transcriber. */
            public val Stt: ErrorContext = ErrorContext("stt")

            /** The voice. */
            public val Tts: ErrorContext = ErrorContext("tts")

            /** The call's connection. */
            public val Edge: ErrorContext = ErrorContext("edge")

            /** The agent's flow. */
            public val Flow: ErrorContext = ErrorContext("flow")

            /** Compacting the conversation. */
            public val Compaction: ErrorContext = ErrorContext("compaction")

            /** A tool result or approval the router could not take. */
            public val Tool: ErrorContext = ErrorContext("tool")

            /** A command the router could not take. */
            public val Command: ErrorContext = ErrorContext("command")

            /** Handing the conversation to the agent's server. */
            public val Dispatch: ErrorContext = ErrorContext("dispatch")

            /** The router named no part. */
            public val Unnamed: ErrorContext = ErrorContext("")
        }
    }

    public companion object {
        /**
         * Reads one frame, or null for one that is not a JSON object with a type.
         *
         * A frame this SDK cannot read is skipped rather than ending the conversation, which is
         * what the router does with a command it cannot read.
         */
        public fun decode(frame: String): AgentEvent? {
            val fields = try {
                wire.parseToJsonElement(frame) as? JsonObject
            } catch (_: SerializationException) {
                null
            } ?: return null
            val type = (fields["type"] as? JsonPrimitive)?.takeIf { it.isString }?.content
                ?: return null
            return AgentEvent(type, JsonObject(fields - "type"))
        }
    }
}

private fun JsonObject.string(key: String): String =
    (this[key] as? JsonPrimitive)?.contentOrNull.orEmpty()
