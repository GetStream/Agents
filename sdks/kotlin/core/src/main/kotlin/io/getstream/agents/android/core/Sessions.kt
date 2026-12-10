package io.getstream.agents.android.core

import io.getstream.agents.android.core.generated.CreateSessionRequest
import io.getstream.agents.android.core.generated.Equals
import io.getstream.agents.android.core.generated.ForkSessionRequest
import io.getstream.agents.android.core.generated.Session as SessionSchema
import io.getstream.agents.android.core.generated.SessionFilter as FilterSchema
import io.getstream.agents.android.core.generated.SessionPage
import io.getstream.agents.android.core.generated.SessionQuery as QuerySchema
import io.getstream.agents.android.core.generated.TextMatch
import io.getstream.agents.android.core.generated.UpdateSessionRequest
import io.ktor.http.HttpMethod
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject

/**
 * Conversations: opening one, finding the ones there were, and everything done to one by its id.
 *
 * Opening one is holding it. The rest come back as the router's rows rather than live handles,
 * because reading a conversation back is not the same as holding one and most of them are
 * over; [resume] holds one by id.
 *
 * From [Agent.sessions] opening names that agent, and listing is narrowed to it. A call by id
 * acts on that session whichever agent holds it.
 */
public class Sessions internal constructor(
    private val backend: Backend,
    private val agent: String? = null,
) {
    /**
     * Opens a conversation and starts watching it, answering [SessionOptions.tools] here.
     *
     * It returns with the socket open, so a session that has opened is one that is already
     * listening. Without [SessionOptions.startVoice] it is held in writing: nothing is joined,
     * transcribed or spoken. With [SessionOptions.watch] false it opens no socket and declares
     * no tools, and its turns go through [AgentSession.responses].
     */
    public suspend fun create(options: SessionOptions = SessionOptions()): AgentSession {
        // A copy, so what is declared is what is answered here even if the caller's list changes.
        val tools = if (options.watch) options.tools.toList() else emptyList()
        val duplicate = tools.groupBy { it.name }.entries.firstOrNull { it.value.size > 1 }
        if (duplicate != null) {
            throw AgentsException.Configuration("${duplicate.key} is declared twice")
        }
        val request = CreateSessionRequest(
            id = options.id?.ifEmpty { null },
            startVoice = if (options.startVoice) true else null,
            agent = (options.agent ?: agent)?.ifEmpty { null },
            configId = options.configId?.ifEmpty { null },
            title = options.title,
            description = options.description,
            projectId = options.projectId,
            custom = options.custom,
            incognito = options.incognito,
            tools = tools.ifEmpty { null }?.map { it.schema },
            returnUrl = options.returnUrl?.ifEmpty { null },
            memory = options.memory?.schema(),
            timezone = options.timezone?.ifEmpty { null },
            ui = options.ui,
            // An Int in the spec, so a longer time is the longest an Int holds.
            toolTimeoutMs = options.toolTimeout?.wholeMilliseconds
                ?.coerceIn(Int.MIN_VALUE.toLong(), Int.MAX_VALUE.toLong())?.toInt(),
        )
        val created = backend.post(
            listOf("v1", "agents", "sessions"),
            CreateSessionRequest.serializer(),
            request,
            SessionSchema.serializer().kept,
        )
        val session = AgentSession(backend, Session.of(created), tools, watched = options.watch)
        if (!options.watch) return session
        try {
            session.start()
        } catch (e: Throwable) {
            // The session is live in the router even though nothing here can watch it, so it is
            // stopped rather than left holding a call nobody is listening to, whatever the
            // failure was. That includes a caller cancelled while the socket opened, such as a
            // screen that went away: the stop is sent in the background then, since a caller that
            // went away is not to be held up by it, which offline takes every timeout there is.
            val stop: suspend () -> Unit = {
                try {
                    close(created.schema.id)
                } catch (_: AgentsException) {
                    // What the caller needs to hear is why it could not be watched.
                }
            }
            if (e is CancellationException) backend.background(stop) else withContext(NonCancellable) { stop() }
            throw e
        }
        return session
    }

    /**
     * A page of this caller's conversations, the ones that ended included.
     *
     * [filter] narrows it and [sort] orders it: nothing is the most recent message first,
     * `listOf(SessionSort(SessionSortField.Pinned), SessionSort(SessionSortField.LastMessageAt))`
     * puts the pinned ones on top. [limit] is up to 200, and 25 when left out. Pass a page's
     * [Page.nextCursor] as [cursor], with the same filter and sort, for the next one.
     */
    public suspend fun query(
        filter: SessionFilter? = null,
        sort: List<SessionSort> = emptyList(),
        limit: Int? = null,
        cursor: String? = null,
    ): Page<Session> = page(sent(filter, text = ""), sort, limit, cursor)

    /**
     * Finds conversations by what they were called: their title, description, project and
     * agent name, best match first. It narrows and pages the way [query] does, and takes no
     * sort.
     *
     * What was said is not searched. An empty [text] is the same as [query], so a search box
     * nobody has typed in yet shows a person their conversations rather than nothing.
     */
    public suspend fun search(
        text: String,
        filter: SessionFilter? = null,
        limit: Int? = null,
        cursor: String? = null,
    ): Page<Session> = page(sent(filter, text), emptyList(), limit, cursor)

    /**
     * One session. Somebody else's is reported as not found, so this is not a way to find out
     * whose an id is.
     */
    public suspend fun get(id: String): Session =
        Session.of(backend.get(listOf("v1", "agents", "sessions", id), SessionSchema.serializer().kept))

    /**
     * Renames a session or relabels it, running or ended, and returns it as it now is. Null
     * leaves a field as it is; [custom] replaces the labels whole, and an empty one clears them.
     * [pinned] pins it or unpins it, which moves it nowhere in the most-recent-message order.
     */
    public suspend fun update(
        id: String,
        title: String? = null,
        description: String? = null,
        custom: JsonObject? = null,
        pinned: Boolean? = null,
    ): Session {
        val request = UpdateSessionRequest(title = title, description = description, custom = custom, pinned = pinned)
        val updated = backend.send(
            HttpMethod.Patch,
            listOf("v1", "agents", "sessions", id),
            SessionSchema.serializer().kept,
            body = wire.encodeToString(UpdateSessionRequest.serializer(), request),
        )!!
        return Session.of(updated)
    }

    /**
     * Pins a session, running or ended, and returns it with its [Session.pinnedAt]. Pinning one
     * that is already pinned keeps the time it was first pinned.
     */
    public suspend fun pin(id: String): Session = update(id, pinned = true)

    /** Unpins a session and returns it. Unpinning one that is not pinned does nothing. */
    public suspend fun unpin(id: String): Session = update(id, pinned = false)

    /**
     * Has the agent join a session's call, `agent:<session id>`, and carry the conversation on
     * there, and returns the session on it. Starting voice that is already on does nothing.
     */
    public suspend fun startVoice(id: String): Session = Session.of(
        backend.send(HttpMethod.Post, listOf("v1", "agents", "sessions", id, "voice"), SessionSchema.serializer().kept)!!,
    )

    /**
     * Takes the agent off a session's call and carries the conversation on in writing. Stopping
     * voice that is off does nothing.
     */
    public suspend fun stopVoice(id: String): Session = Session.of(
        backend.send(HttpMethod.Delete, listOf("v1", "agents", "sessions", id, "voice"), SessionSchema.serializer().kept)!!,
    )

    /**
     * Stops a session, which is how the agent leaves. What it recorded and remembered is kept;
     * [delete] takes it away.
     */
    public suspend fun close(id: String) {
        backend.send<Unit>(HttpMethod.Post, listOf("v1", "agents", "sessions", id, "stop"), answer = null)
    }

    /**
     * Deletes a session, running or ended: it is stopped, and its turns and what it remembered
     * are deleted with it. The user's other memories are kept.
     */
    public suspend fun delete(id: String) {
        backend.send<Unit>(HttpMethod.Delete, listOf("v1", "agents", "sessions", id), answer = null)
    }

    /**
     * Continues a conversation as a new session held in writing, leaving the parent as it was.
     *
     * Follow the fork the way any session is followed, with [resume].
     */
    public suspend fun fork(id: String, options: ForkOptions = ForkOptions()): Session {
        val request = ForkSessionRequest(
            agent = options.agent?.ifEmpty { null },
            configId = options.configId?.ifEmpty { null },
            title = options.title,
            description = options.description,
            projectId = options.projectId,
            custom = options.custom,
            incognito = options.incognito,
            messages = if (options.withoutHistory) false else null,
            responseId = options.responseId?.ifEmpty { null },
        )
        val forked = backend.post(
            listOf("v1", "agents", "sessions", id, "fork"),
            ForkSessionRequest.serializer(),
            request,
            SessionSchema.serializer().kept,
        )
        return Session.of(forked)
    }

    /** A session's turns: asking, reading back, and rewinding. */
    public fun responses(id: String): Responses = Responses(backend, id)

    /**
     * Follows a session this caller already has open, without creating one.
     *
     * Use this after a relaunch, on another screen, or for a fork: it is how a conversation is
     * carried on. A session opened by somebody else is not found, because reading one is
     * reading a conversation. One whose socket cannot open throws why, and is left running.
     *
     * With [start] false it comes back before its socket opens, which can take seconds while the
     * router carries an ended conversation on, so a screen can show the conversation's history
     * meanwhile. [AgentSession.start] then follows it.
     *
     * [tools] are what answer the tools the session was opened with: the router hands this device
     * the calls of its side's tools, and offers the model nothing new. A tool the session never
     * had is given to it with [AgentSession.addTools].
     */
    public suspend fun resume(
        id: String,
        tools: List<AgentTool> = emptyList(),
        start: Boolean = true,
    ): AgentSession {
        val attached = AgentSession(backend, get(id), tools)
        if (!start) return attached
        try {
            attached.start()
        } catch (e: Throwable) {
            // Nothing here follows it, but the session is the caller's to end, so it is let go of
            // rather than stopped, even when the caller was cancelled.
            withContext(NonCancellable) { attached.detach() }
            throw e
        }
        return attached
    }

    /**
     * The filter that is sent: the caller's, with the words of a search and this handle's agent
     * set beside its other top-level keys. It is not wrapped in an `$and`, because a text search
     * has to stay at the top of the filter.
     */
    private fun sent(filter: SessionFilter?, text: String): FilterSchema {
        var schema = filter?.schema() ?: FilterSchema()
        if (text.isNotEmpty()) schema = schema.copy(text = TextMatch(text))
        return if (agent.isNullOrEmpty()) schema else schema.copy(agent = Equals(agent))
    }

    private suspend fun page(filter: FilterSchema, sort: List<SessionSort>, limit: Int?, cursor: String?): Page<Session> {
        val request = QuerySchema(
            filter = filter,
            sort = sort.ifEmpty { null }?.map { it.schema() },
            limit = limit?.toLong(),
            cursor = cursor?.ifEmpty { null },
        )
        val page = backend.post(
            listOf("v1", "agents", "sessions", "query"),
            QuerySchema.serializer(),
            request,
            SessionPage.serializer().kept,
        )
        return Page(page.items(page.schema.items).map(Session::of), page.schema.hasMore, page.schema.nextCursor?.ifEmpty { null })
    }
}
