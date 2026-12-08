package io.getstream.agents.android.core

import io.getstream.agents.android.core.generated.ActivatedBranch as ActivatedBranchSchema
import io.getstream.agents.android.core.generated.AgentResponse as ResponseSchema
import io.getstream.agents.android.core.generated.AgentResponseItemPage
import io.getstream.agents.android.core.generated.AgentResponsePage
import io.getstream.agents.android.core.generated.BranchMessagePage as BranchMessagePageSchema
import io.getstream.agents.android.core.generated.CreateResponseRequest
import io.getstream.agents.android.core.generated.ResponseSiblingPage as ResponseSiblingPageSchema
import io.getstream.agents.android.core.generated.RewindSessionRequest
import io.ktor.http.HttpMethod
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.UnknownHostException
import javax.net.ssl.SSLHandshakeException
import javax.net.ssl.SSLPeerUnverifiedException
import java.util.UUID
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** How many items are read per request while unwinding. */
private const val ITEM_PAGE = 200

/**
 * A session's turns, as the router wrote them down.
 *
 * Read rather than watched: this is the same whether the conversation is still going or ended
 * last week. Deltas are not here — a hundred fragments of one sentence are the sentence — so a
 * caller who wants to watch words arrive reads [AgentSession.conversation].
 */
public class Responses internal constructor(
    private val backend: Backend,
    /** The session whose turns these are. */
    public val sessionId: String,
    /**
     * Shows what was asked in a live transcript, before the router has started on it, and names
     * the turn it is shown as.
     */
    private val asked: (String) -> String? = { null },
    /** Takes the turn [asked] showed back out, once it is certain it started nothing. */
    private val takeBack: (String) -> Unit = {},
    /**
     * Tells the [AgentSession] asking which question it is waiting on, by the request id it was
     * sent with, and how to ask it again under a request id of its own, should the router stop
     * answering it on its way down.
     */
    private val asking: (String, () -> CreateResponseRequest) -> Unit = { _, _ -> },
) {
    /**
     * Asks the agent something and names the turn it answers as.
     *
     * It returns as soon as the agent has started answering rather than when it has finished,
     * so the result is a handle on an answer in progress: [items] with its id reads what has
     * been written down so far. Its id is empty where the router names no turn, as for an
     * incognito session, and then the answer is followed on [AgentSession.events] instead. The
     * question carries a request id of its own, so the request sent again after a refused token
     * starts no second turn; calling this again asks again. In a conversation kept in Stream
     * Chat, [images] are data URIs, which the router shows on the person's message.
     *
     * From [AgentSession.responses] the question shows in [AgentSession.conversation] at once. If
     * this throws because the router refused it (a 4xx), or before it left the device (the app's
     * token provider failing, no connection to be had, or the caller cancelled while its token was
     * fetched), it is taken back out; a gateway's 5xx, a connection lost midway or a cancellation
     * once it was sent may come after the turn started, so then it stays. It is sent once: OkHttp
     * does not send it again on a connection that drops before the answer.
     *
     * [maxOutputTokens] caps this answer, reasoning included, and [reasoningEffort] is how long
     * the model may think first, one of the efforts the session's model accepts. Both cover the
     * replies that finish it after its tools; left null, the session's own apply.
     *
     * [uiAction] is what the person did in the generated UI of an earlier reply (an object with
     * `message_id`, `format`, `name` and `payload`, at most 8 KB as JSON), sent as `ui_action`;
     * [text] then says it in their words, such as the action's label.
     */
    public suspend fun create(
        text: String,
        images: List<ImageSource> = emptyList(),
        audio: AudioSource? = null,
        maxOutputTokens: Int? = null,
        reasoningEffort: String? = null,
        uiAction: Map<String, Any?>? = null,
    ): AgentResponse {
        // Each one is the question under a request id of its own.
        val question = {
            CreateResponseRequest(
                text = text,
                audio = audio?.schema,
                images = images.ifEmpty { null }?.map { it.schema },
                maxOutputTokens = maxOutputTokens,
                reasoningEffort = reasoningEffort,
                requestId = UUID.randomUUID().toString(),
                uiAction = uiAction?.mapValues { (_, value) -> value.toJsonElement() },
            )
        }
        val request = question()
        val shown = asked(text)
        asking(request.requestId!!, question)
        // Whether the question may have reached the router: until it goes out, any failure,
        // the app's token provider throwing or the caller going away included, started nothing.
        var left = false
        val created = try {
            send(request) { left = it }
        } catch (e: Throwable) {
            if (shown != null && (!left || startedNothing(e))) takeBack(shown)
            throw e
        }
        return AgentResponse.of(created)
    }

    /** Asks [request] as it is, shown nowhere, as a question the router stopped answering is asked again. */
    internal suspend fun ask(request: CreateResponseRequest) {
        send(request) {}
    }

    private suspend fun send(request: CreateResponseRequest, leaving: (Boolean) -> Unit): Read<ResponseSchema> =
        backend.send(
            HttpMethod.Post,
            path(),
            ResponseSchema.serializer().kept,
            body = wire.encodeToString(CreateResponseRequest.serializer(), request),
            // Never sent again by OkHttp on a dropped connection, so a failure to connect is
            // one that never reached the router, rather than a resend's after it did.
            once = true,
            leaving = leaving,
        )!!

    /**
     * A page of the turns so far, oldest first. Pass its [Page.nextCursor] as [cursor] for the
     * next one.
     *
     * A session that records nothing has none, and one rewound has none after the response it
     * went back to.
     */
    public suspend fun list(limit: Int? = null, cursor: String? = null): Page<AgentResponse> {
        val page = backend.get(path(), AgentResponsePage.serializer().kept, queryOf("limit" to limit, "cursor" to cursor))
        return Page(page.items(page.schema.items).map(AgentResponse::of), page.schema.hasMore, page.schema.nextCursor?.ifEmpty { null })
    }

    /**
     * One page of what the agent did, turn by turn, in the order it happened.
     *
     * Every turn in the session, or only [responseId]'s. Nothing comes back for an incognito
     * session, which has none to return.
     *
     * @throws AgentsException.Configuration for an empty [responseId], the id of a turn the router
     *   named none for, rather than reading every turn as that one's.
     */
    public suspend fun items(responseId: String? = null, limit: Int? = null, cursor: String? = null): Page<ResponseItem> {
        // The router reads an empty id as none, which is every turn in the session.
        if (responseId?.isEmpty() == true) throw AgentsException.Configuration(UNNAMED_TURN)
        val page = backend.get(
            path("items"),
            AgentResponseItemPage.serializer().kept,
            queryOf("response_id" to responseId, "limit" to limit, "cursor" to cursor),
        )
        return Page(page.items(page.schema.items).map(ResponseItem::of), page.schema.hasMore, page.schema.nextCursor?.ifEmpty { null })
    }

    /**
     * Every item, oldest first, a page at a time.
     *
     * Paging is inside rather than outside because a conversation's length is not something the
     * caller chose: a turn or a thousand are read the same way. An empty [responseId] fails as
     * [items] does.
     */
    public fun unwind(responseId: String? = null): Flow<ResponseItem> = flow {
        var cursor: String? = null
        while (true) {
            val page = items(responseId, ITEM_PAGE, cursor)
            page.items.forEach { emit(it) }
            cursor = page.nextCursor
            if (!page.hasMore || cursor == null) return@flow
        }
    }

    /**
     * Goes back to a response and carries on from there, as though nothing after it was said.
     *
     * The model forgets the later turns and they drop out of [list] and [items]. A transcript
     * an [AgentSession] is showing still has them, so read it back after this. A conversation
     * kept in Stream Chat is rewound there too: the later turns are hidden in the channel and
     * kept as a branch that can be brought back.
     */
    public suspend fun rewind(responseId: String) {
        if (responseId.isEmpty()) {
            throw AgentsException.Configuration("a response that was never recorded cannot be rewound to")
        }
        backend.send<Unit>(
            HttpMethod.Post,
            listOf("v1", "agents", "sessions", sessionId, "rewind"),
            answer = null,
            body = wire.encodeToString(RewindSessionRequest.serializer(), RewindSessionRequest(responseId)),
        )
    }

    /** Goes back to this response. */
    public suspend fun rewind(to: AgentResponse): Unit = rewind(to.id)

    /** Goes back to the response this item belongs to, which is what a transcript renders. */
    public suspend fun rewind(to: ResponseItem): Unit = rewind(to.responseId)

    /**
     * Answers the question of [responseId] again as a new response beside it, in a conversation
     * kept in Stream Chat. The previous reply and everything after it are hidden and kept as a
     * branch that [siblings], [branch], and [activate] read and bring back.
     */
    public suspend fun regenerate(
        responseId: String,
        maxOutputTokens: Int? = null,
        reasoningEffort: String? = null,
    ): AgentResponse = replace(
        responseId = responseId,
        text = "",
        maxOutputTokens = maxOutputTokens,
        reasoningEffort = reasoningEffort,
        action = "regenerated",
    )

    /** Answers the question of [response] again as a new response beside it. */
    public suspend fun regenerate(
        response: AgentResponse,
        maxOutputTokens: Int? = null,
        reasoningEffort: String? = null,
    ): AgentResponse = regenerate(response.id, maxOutputTokens = maxOutputTokens, reasoningEffort = reasoningEffort)

    /**
     * Asks [text] in place of the question of [responseId] as a new branch beside it. The original
     * question, its reply, and everything after them are hidden and kept as a branch.
     */
    public suspend fun edit(
        responseId: String,
        text: String,
        maxOutputTokens: Int? = null,
        reasoningEffort: String? = null,
    ): AgentResponse {
        if (text.isEmpty()) {
            throw AgentsException.Configuration(
                "an edit asks text in place of the question: regenerate answers it again as it was",
            )
        }
        return replace(
            responseId = responseId,
            text = text,
            maxOutputTokens = maxOutputTokens,
            reasoningEffort = reasoningEffort,
            action = "edited",
        )
    }

    /** Asks [text] in place of the question of [response]. */
    public suspend fun edit(
        response: AgentResponse,
        text: String,
        maxOutputTokens: Int? = null,
        reasoningEffort: String? = null,
    ): AgentResponse = edit(response.id, text = text, maxOutputTokens = maxOutputTokens, reasoningEffort = reasoningEffort)

    /**
     * A page of the alternatives to [responseId], oldest first, itself among them.
     *
     * With [of] set to [ResponseBranch.Of.Reply] (the router default), lists regenerations of the
     * reply; with [ResponseBranch.Of.Question], lists edits of the question.
     */
    public suspend fun siblings(
        responseId: String,
        of: ResponseBranch.Of? = null,
        limit: Int? = null,
        cursor: String? = null,
    ): Page<ResponseSibling> {
        requireRecorded(responseId, "listed the siblings of")
        val page = backend.get(
            path(responseId, "siblings"),
            ResponseSiblingPageSchema.serializer(),
            queryOf("of" to of?.wire, "limit" to limit, "cursor" to cursor),
        )
        return Page(page.items.map(ResponseSibling::of), page.hasMore, page.nextCursor?.ifEmpty { null })
    }

    /** A page of the alternatives to [response]. */
    public suspend fun siblings(
        response: AgentResponse,
        of: ResponseBranch.Of? = null,
        limit: Int? = null,
        cursor: String? = null,
    ): Page<ResponseSibling> = siblings(response.id, of = of, limit = limit, cursor = cursor)

    /**
     * A page of the messages a hidden branch shows, oldest first, from where it leaves the
     * conversation down to the newest response under [responseId].
     */
    public suspend fun branch(
        responseId: String,
        limit: Int? = null,
        cursor: String? = null,
    ): BranchMessagePage {
        requireRecorded(responseId, "read the branch of")
        val page = backend.get(
            path(responseId, "branch"),
            BranchMessagePageSchema.serializer(),
            queryOf("limit" to limit, "cursor" to cursor),
        )
        return BranchMessagePage.of(page)
    }

    /** A page of the messages on the hidden branch of [response]. */
    public suspend fun branch(
        response: AgentResponse,
        limit: Int? = null,
        cursor: String? = null,
    ): BranchMessagePage = branch(response.id, limit = limit, cursor = cursor)

    /**
     * Makes the hidden branch of [responseId] the active conversation again. Call before asking
     * anything while viewing a hidden branch.
     */
    public suspend fun activate(responseId: String): ActivatedBranch {
        requireRecorded(responseId, "activated")
        val activated = backend.send(
            HttpMethod.Post,
            path(responseId, "activate"),
            ActivatedBranchSchema.serializer(),
        )!!
        return ActivatedBranch.of(activated)
    }

    /** Makes the hidden branch of [response] the active conversation again. */
    public suspend fun activate(response: AgentResponse): ActivatedBranch = activate(response.id)

    private suspend fun replace(
        responseId: String,
        text: String,
        maxOutputTokens: Int?,
        reasoningEffort: String?,
        action: String,
    ): AgentResponse {
        requireRecorded(responseId, action)
        val request = CreateResponseRequest(
            text = text,
            replaces = responseId,
            maxOutputTokens = maxOutputTokens,
            reasoningEffort = reasoningEffort,
            requestId = UUID.randomUUID().toString(),
        )
        val created = send(request) {}
        return AgentResponse.of(created)
    }

    private fun requireRecorded(responseId: String, action: String) {
        if (responseId.isEmpty()) {
            throw AgentsException.Configuration(
                "a response that was never recorded cannot be $action: a session that records nothing hands back no id",
            )
        }
    }

    private fun path(vararg rest: String) = listOf("v1", "agents", "sessions", sessionId, "responses") + rest
}

/** Why a turn with no id has no items to read, in the words every SDK uses. */
private const val UNNAMED_TURN =
    "the turn has no id, so it has no items of its own to read: the router names no turn for an incognito " +
        "session, a speech-to-speech session or the retry of a request_id already taken; follow the answer on " +
        "AgentSession.events(), or read responses.items() for a session that records its turns"

/**
 * Whether a question that failed certainly started no turn: the router refused it, or it never
 * left the device. A 5xx can come from a gateway after the router started the turn, and a
 * connection lost midway may have carried the request there.
 *
 * Never leaving covers a connection refused, timed out ([ConnectException], which Ktor's connect
 * timeout is too) or never found, and a TLS handshake that failed or a certificate that did not
 * match, since a request goes out only over a connection that is through both.
 */
internal fun startedNothing(error: Throwable): Boolean = when (error) {
    is AgentsException.Http -> error.status in 400..499
    is AgentsException.Configuration -> true
    is AgentsException.Transport -> error.cause.let {
        it is ConnectException || it is UnknownHostException || it is NoRouteToHostException ||
            it is SSLHandshakeException || it is SSLPeerUnverifiedException
    }
    else -> false
}

/** Plain values (maps, lists, strings, numbers, booleans) as JSON, for a [Responses.create] ui action. */
internal fun Any?.toJsonElement(): JsonElement = when (this) {
    null -> JsonNull
    is JsonElement -> this
    is String -> JsonPrimitive(this)
    is Number -> JsonPrimitive(this)
    is Boolean -> JsonPrimitive(this)
    is Map<*, *> -> JsonObject(entries.associate { (key, value) -> key.toString() to value.toJsonElement() })
    is Iterable<*> -> JsonArray(map { it.toJsonElement() })
    is Array<*> -> JsonArray(map { it.toJsonElement() })
    else -> JsonPrimitive(toString())
}
