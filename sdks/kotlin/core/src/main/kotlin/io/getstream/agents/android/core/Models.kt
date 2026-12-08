package io.getstream.agents.android.core

import io.getstream.agents.android.core.generated.ActivatedBranch as ActivatedBranchSchema
import io.getstream.agents.android.core.generated.AgentResponse as ResponseSchema
import io.getstream.agents.android.core.generated.AgentResponseItem as ItemSchema
import io.getstream.agents.android.core.generated.AudioSource as AudioSchema
import io.getstream.agents.android.core.generated.BranchMessage as BranchMessageSchema
import io.getstream.agents.android.core.generated.BranchMessagePage as BranchMessagePageSchema
import io.getstream.agents.android.core.generated.GuestUser as GuestSchema
import io.getstream.agents.android.core.generated.ImageSource as ImageSchema
import io.getstream.agents.android.core.generated.ResponseBranch as ResponseBranchSchema
import io.getstream.agents.android.core.generated.ResponseSibling as ResponseSiblingSchema
import io.getstream.agents.android.core.generated.RewoundTo as RewoundToSchema
import io.getstream.agents.android.core.generated.Session as SessionSchema
import kotlin.time.Instant
import kotlinx.serialization.KSerializer
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject

/** A running or finished conversation. */
public data class Session(
    /**
     * What the router holds this session by. This addresses the session and its socket, and
     * it is not the call id.
     */
    val id: String,
    /** The Stream call the agent joined, which is what a video SDK joins. Empty for a text session. */
    val callId: String,
    val callType: String,
    /** Keys the transcript, and names the chat channel it is written to. */
    val agentId: String,
    /** The name the agent was addressed as, when it was addressed by one. */
    val agent: String,
    val configId: String,
    val isText: Boolean,
    val state: State,
    /** How the user took part. It only moves up, from text or voice to video. */
    val modality: Modality,
    val title: String,
    val description: String,
    val projectId: String,
    /** The team the session's usage is counted under, or empty. */
    val team: String,
    val custom: JsonObject,
    val instructions: String,
    val llm: String,
    /** The Stream Chat channel a text conversation is kept in, or empty when it is incognito. */
    val conversationId: String,
    /** The session this one was forked from, or empty. */
    val forkedFrom: String,
    val isIncognito: Boolean,
    val createdAt: Instant,
    val closedAt: Instant?,
    val lastResponseAt: Instant?,
    /** When this was pinned, or null for one that is not. */
    val pinnedAt: Instant? = null,
) {
    /**
     * Whether the session is still running. A state the router added after this SDK shipped
     * keeps its name in [wire] and is none of the constants here, so a `when` over it needs an
     * `else`.
     */
    @JvmInline
    public value class State(public val wire: String) {
        public companion object {
            /** Running: it can be watched and asked things. */
            public val Live: State = State("live")

            /** Stopped. It can still be read, renamed and deleted. */
            public val Ended: State = State("ended")
        }
    }

    /**
     * How the user took part. A modality the router added after this SDK shipped keeps its name
     * in [wire] and is none of the constants here.
     */
    @JvmInline
    public value class Modality(public val wire: String) {
        public companion object {
            /** Held in writing. */
            public val Text: Modality = Modality("text")

            /** A call. */
            public val Voice: Modality = Modality("voice")

            /** A call in which the agent has seen the user's video. */
            public val Video: Modality = Modality("video")
        }
    }

    internal companion object {
        fun of(read: Read<SessionSchema>): Session = of(read.schema, read)

        private fun of(schema: SessionSchema, read: Read<SessionSchema>): Session = Session(
            id = schema.id,
            callId = schema.callId,
            callType = schema.callType,
            agentId = schema.agentId,
            agent = schema.agent.orEmpty(),
            configId = schema.configId.orEmpty(),
            isText = schema.text ?: false,
            state = State(read.wire("state")),
            modality = Modality(read.wire("modality")),
            title = schema.title.orEmpty(),
            description = schema.description.orEmpty(),
            projectId = schema.projectId.orEmpty(),
            team = schema.team.orEmpty(),
            custom = JsonObject(schema.custom.orEmpty()),
            instructions = schema.instructions.orEmpty(),
            llm = schema.llm.orEmpty(),
            conversationId = schema.conversationId.orEmpty(),
            forkedFrom = schema.forkedFrom.orEmpty(),
            isIncognito = schema.incognito ?: false,
            createdAt = instant(schema.createdAt),
            closedAt = instantOrNull(schema.closedAt),
            lastResponseAt = instantOrNull(schema.lastResponseAt),
            pinnedAt = instantOrNull(schema.pinnedAt),
        )
    }
}

/** One page of a list, and where the next one starts. */
public data class Page<T>(
    val items: List<T>,
    val hasMore: Boolean,
    /** Pass as `cursor`, with the same filters, for the next page. Null on the last one. */
    val nextCursor: String?,
)

/**
 * One turn of a session as the router wrote it down: what was asked, and how answering it
 * ended. This is what a rewind or a fork names.
 *
 * Its [id] is not the `turn_id` socket events carry.
 */
public data class AgentResponse(
    val id: String,
    val sessionId: String,
    /** What the person asked. Empty for a turn the agent started on its own, like a greeting. */
    val said: String,
    val status: Status,
    /** What went wrong, for a failed turn. */
    val error: String,
    val createdAt: Instant,
    val finishedAt: Instant?,
    /** Where a regenerate or an edit stands among its alternatives. */
    val branch: ResponseBranch? = null,
    /** Where a regenerate or an edit rewound the conversation's channel to. */
    val rewoundTo: RewoundTo? = null,
) {
    /**
     * How answering the turn went. A status the router added after this SDK shipped keeps its
     * name in [wire] and is none of the constants here.
     */
    @JvmInline
    public value class Status(public val wire: String) {
        public companion object {
            /** Still being answered. */
            public val Running: Status = Status("running")

            /** Answered. */
            public val Completed: Status = Status("completed")

            /** Ended by a failure, which [AgentResponse.error] says. */
            public val Failed: Status = Status("failed")

            /** Interrupted by the caller, which is not a failure: what was said still counts. */
            public val Cancelled: Status = Status("cancelled")

            /**
             * Refused by the prompt injection screen. A rewind or a fork carries what it asked
             * forward as withheld.
             */
            public val Refused: Status = Status("refused")
        }
    }

    internal companion object {
        fun of(read: Read<ResponseSchema>): AgentResponse = of(read.schema, read)

        private fun of(schema: ResponseSchema, read: Read<ResponseSchema>): AgentResponse {
            val branchJson = read.json["branch"] as? JsonObject
            return AgentResponse(
                id = schema.id,
                sessionId = schema.sessionId,
                said = schema.said.orEmpty(),
                status = Status(read.wire("status")),
                error = schema.error.orEmpty(),
                createdAt = instant(schema.createdAt),
                finishedAt = instantOrNull(schema.finishedAt),
                branch = schema.branch?.let { ResponseBranch.of(it, branchJson) },
                rewoundTo = schema.rewoundTo?.let(RewoundTo::of),
            )
        }
    }
}

/** Where a regenerate or an edit stands among its alternatives (`‹ index/count ›`). */
public data class ResponseBranch(
    /** Whether this counts replies to one question (`reply`) or edits of a question (`question`). */
    val of: Of,
    /** Its place, from 1, oldest first. */
    val index: Int,
    /** How many alternatives there are. */
    val count: Int,
) {
    /** Which axis of alternatives a branch counts. */
    @JvmInline
    public value class Of(public val wire: String) {
        public companion object {
            /** Answers to the same question (regenerations). */
            public val Reply: Of = Of("reply")

            /** Questions asked at the same point (edits). */
            public val Question: Of = Of("question")
        }
    }

    internal companion object {
        fun of(schema: ResponseBranchSchema, json: JsonObject? = null): ResponseBranch {
            val raw = (json?.get("of") as? JsonPrimitive)?.contentOrNull ?: schema.of.value
            return ResponseBranch(of = Of(raw), index = schema.index, count = schema.count)
        }
    }
}

/** Where a regenerate, edit, or branch activation rewound the conversation's channel to. */
public data class RewoundTo(
    /** The message the channel was rewound to. Every message after it is hidden. */
    val messageId: String,
    /** Whether the message itself is hidden too. */
    val inclusive: Boolean,
) {
    internal companion object {
        fun of(schema: RewoundToSchema): RewoundTo = RewoundTo(
            messageId = schema.messageId,
            inclusive = schema.inclusive,
        )
    }
}

/** One alternative to a response, as returned by [Responses.siblings]. */
public data class ResponseSibling(
    /** The response id, which [Responses.branch] reads and [Responses.activate] brings back. */
    val id: String,
    /** Its place among the siblings, from 1, oldest first. */
    val index: Int,
    /** Whether the conversation goes through this sibling now. */
    val active: Boolean,
    /** The question the response answers. */
    val said: String,
    val createdAt: Instant,
) {
    internal companion object {
        fun of(schema: ResponseSiblingSchema): ResponseSibling = ResponseSibling(
            id = schema.id,
            index = schema.index,
            active = schema.active,
            said = schema.said.orEmpty(),
            createdAt = instant(schema.createdAt),
        )
    }
}

/** One message of a hidden branch, shaped like a Stream Chat message for rendering. */
public data class BranchMessage(
    /** The id the message had in Stream Chat. */
    val id: String,
    /** Who wrote it: the person, or the agent's Stream user. */
    val userId: String,
    /** `"user"` or `"assistant"` for messages written by the router, or `null` otherwise. */
    val role: String?,
    val text: String,
    val attachments: List<JsonObject>,
    val custom: JsonObject,
    val createdAt: Instant,
) {
    internal companion object {
        fun of(schema: BranchMessageSchema): BranchMessage = BranchMessage(
            id = schema.id,
            userId = schema.userId,
            role = schema.role,
            text = schema.text,
            attachments = schema.attachments.map(::JsonObject),
            custom = JsonObject(schema.custom),
            createdAt = instant(schema.createdAt),
        )
    }
}

/** One page of messages from a hidden branch, as returned by [Responses.branch]. */
public data class BranchMessagePage(
    val items: List<BranchMessage>,
    /** Whether the response is already on the active conversation (so [items] is empty). */
    val active: Boolean,
    val hasMore: Boolean,
    val nextCursor: String?,
) {
    internal companion object {
        fun of(schema: BranchMessagePageSchema): BranchMessagePage = BranchMessagePage(
            items = schema.items.map(BranchMessage::of),
            active = schema.active,
            hasMore = schema.hasMore,
            nextCursor = schema.nextCursor?.ifEmpty { null },
        )
    }
}

/** Result of bringing a hidden branch back onto the active conversation via [Responses.activate]. */
public data class ActivatedBranch(
    /** The newest response of the branch, which the next question is answered after. */
    val leafResponseId: String,
    /** How many messages were sent again. */
    val resent: Int,
    /** Whether the branch was already active and nothing changed. */
    val alreadyActive: Boolean,
    /** Where the channel was rewound to before resending the branch, when applicable. */
    val rewoundTo: RewoundTo?,
) {
    internal companion object {
        fun of(schema: ActivatedBranchSchema): ActivatedBranch = ActivatedBranch(
            leafResponseId = schema.leafResponseId,
            resent = schema.resent,
            alreadyActive = schema.alreadyActive,
            rewoundTo = schema.rewoundTo?.let(RewoundTo::of),
        )
    }
}

/** One thing that happened inside a turn: the question, a thought, a tool, the answer. */
public data class ResponseItem(
    /** The response this belongs to, which is what rewinding to it names. */
    val responseId: String,
    /** Where in its response it happened. */
    val ordinal: Int,
    val kind: Kind,
    val text: String,
    val toolName: String,
    /**
     * What the kind carries that [text] cannot, as the router wrote it: the `call_id` that ties a
     * tool call to its result, a result's `arguments` and `error`, a guardrail's reason. A tool
     * item a retention policy redacted has `redacted: true`, and no arguments. Empty for none.
     */
    val payload: JsonObject,
    val at: Instant,
) {
    /**
     * What the item is. A kind the router added after this SDK shipped keeps its name in [wire]
     * and is none of the constants here.
     */
    @JvmInline
    public value class Kind(public val wire: String) {
        public companion object {
            /** What the person asked: [ResponseItem.text] is their words. */
            public val Said: Kind = Kind("said")

            /** The model's reasoning before it answered: [ResponseItem.text] is what it thought. */
            public val Thought: Kind = Kind("thought")

            /**
             * The model calling a tool: [ResponseItem.toolName] is which, and
             * `payload["call_id"]` names the call, as its result does.
             */
            public val ToolCall: Kind = Kind("tool_call")

            /**
             * What a tool answered: [ResponseItem.toolName] is which, [ResponseItem.text] is what it
             * returned, `payload["arguments"]` what it was called with, and `payload["error"]` why
             * it failed, if it did.
             */
            public val ToolResult: Kind = Kind("tool_result")

            /** The agent's reply: [ResponseItem.text] is what it said. */
            public val Answer: Kind = Kind("answer")

            /** A guardrail stopped the turn: [ResponseItem.payload] holds why. */
            public val Blocked: Kind = Kind("blocked")

            /** The turn failed: [ResponseItem.text] says how. */
            public val Error: Kind = Kind("error")
        }
    }

    internal companion object {
        fun of(read: Read<ItemSchema>): ResponseItem = of(read.schema, read)

        private fun of(schema: ItemSchema, read: Read<ItemSchema>): ResponseItem = ResponseItem(
            responseId = schema.responseId,
            ordinal = schema.ordinal,
            kind = Kind(read.wire("kind")),
            text = schema.text.orEmpty(),
            toolName = schema.toolName.orEmpty(),
            payload = JsonObject(schema.payload.orEmpty()),
            at = instant(schema.at),
        )
    }
}

/** Somebody talking to an agent before they have signed up. */
public data class Guest(
    val id: String,
    /** A Stream user token with role guest, which chat and video connect with as well. */
    val token: String,
    val name: String,
    val custom: JsonObject,
    /** When the token stops working, or null when the router did not say. */
    val expiresAt: Instant?,
) {
    /** Who the guest is, never their token. */
    override fun toString(): String =
        "Guest(id=$id, token=$REDACTED, name=$name, custom=$custom, expiresAt=$expiresAt)"

    internal companion object {
        fun of(schema: GuestSchema): Guest = Guest(
            id = schema.id,
            token = schema.token,
            name = schema.name.orEmpty(),
            custom = JsonObject(schema.custom.orEmpty()),
            expiresAt = instantOrNull(schema.expiresAt),
        )
    }
}

/** An image handed to the model alongside a question: an HTTP(S) URL or a data URI. */
public data class ImageSource(
    val url: String,
    val detail: Detail? = null,
) {
    /** How closely the model looks at the image. Null leaves it to the model. */
    public enum class Detail {
        /** The model picks how closely to look. */
        Auto,

        /** A quick, low-resolution look, which costs fewer tokens. */
        Low,

        /** A close, high-resolution look, which costs more tokens. */
        High,
    }

    internal val schema: ImageSchema
        get() = ImageSchema(
            url = url,
            detail = when (detail) {
                Detail.Auto -> ImageSchema.Detail.auto
                Detail.Low -> ImageSchema.Detail.low
                Detail.High -> ImageSchema.Detail.high
                null -> null
            },
        )
}

/**
 * A voice note or audio clip handed to the model alongside (or instead of) text: a public
 * HTTP(S) URL or a base64 audio data URI (`data:audio/mp4;base64,...`, at most 8 MiB).
 */
public data class AudioSource(
    val url: String,
) {
    internal val schema: AudioSchema
        get() = AudioSchema(url = url)
}

/** An empty map is the same as none: it is left off the wire. */
internal fun Map<String, JsonElement>.orNull(): Map<String, JsonElement>? = ifEmpty { null }

/**
 * A generated model and the object it was read from. The generated enums read a value they were
 * not generated with as `unknown_default_open_api`, so a value the router added later is taken
 * from [json] as it came.
 */
internal class Read<T>(val schema: T, val json: JsonObject) {
    /** The string the router sent as [key], or the empty string. */
    fun wire(key: String): String = (json[key] as? JsonPrimitive)?.contentOrNull.orEmpty()

    /** Each of [items], the ones this object holds as `items`, with the object it was read from. */
    fun <I> items(items: List<I>): List<Read<I>> {
        val objects = json["items"] as? JsonArray
        return items.mapIndexed { index, item ->
            Read(item, objects?.getOrNull(index) as? JsonObject ?: JsonObject(emptyMap()))
        }
    }
}

/** Reads what [this] reads, keeping the object it was read from. */
internal val <T> KSerializer<T>.kept: KSerializer<Read<T>> get() = Keeping(this)

private class Keeping<T>(private val schema: KSerializer<T>) : KSerializer<Read<T>> {
    override val descriptor: SerialDescriptor get() = schema.descriptor

    override fun deserialize(decoder: Decoder): Read<T> {
        val input = decoder as JsonDecoder
        val json = input.decodeJsonElement().jsonObject
        return Read(input.json.decodeFromJsonElement(schema, json), json)
    }

    override fun serialize(encoder: Encoder, value: Read<T>) {
        encoder.encodeSerializableValue(schema, value.schema)
    }
}
