package io.getstream.agents.android.core

import android.content.Context
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient

/**
 * The router, as a phone sees it.
 *
 * Two lines get a conversation going:
 *
 *     val agents = StreamAgents(url = "https://your-router", customerId = "acme")
 *     val chat = agents.agent("docs").sessions.create()
 *
 * Opening a conversation, reading back its turns, going back to one of them, branching off and
 * ending it is the whole of what is here, because it is the whole of what the router lets a
 * device do. Configuring an agent and minting a token to join a call are server-side only: they
 * belong to a backend, which has the Go, Python or Node SDK and hands down what the app needs.
 *
 * Stream is set up once: the key, and the user and token [setUser] is given, are what the router,
 * Stream Chat and Stream Video all connect with, and
 * every session shares one client of each.
 */
public class StreamAgents(
    public val backend: Backend,
    /**
     * Any context of the app, whose application context is kept. With one, a text session's
     * socket is let go of when the network goes, and opened again only once it is back, at once.
     * It is kept for 10 seconds once the app is in the background, so a reply in flight can
     * finish, then let go of, and opened again when the app is back; a session moved onto a call
     * keeps it. Without one it is found dropped by the router's healthchecks, and opened again on
     * the waits alone.
     */
    context: Context? = null,
) : AutoCloseable {
    /** A client on a [Backend] built from these. See [Backend], and the primary constructor for [context]. */
    public constructor(
        url: String = Backend.DEFAULT_URL,
        customerId: String = "",
        apiKey: String = "",
        okHttpClient: OkHttpClient? = null,
        context: Context? = null,
    ) : this(Backend(url, customerId, apiKey, okHttpClient), context)

    init {
        if (context != null) backend.appContext = context.applicationContext ?: context
    }

    /** Every conversation this caller has, whichever agent holds it. */
    public val sessions: Sessions = Sessions(backend)

    /** The reminders and later work agents hold for this user. */
    public val scheduledTasks: ScheduledTasks = ScheduledTasks(backend)

    /**
     * What the model is told when one of the app's tools throws, in place of the error's message.
     *
     * Left null, the message goes to the model as it is, which is how it can say something useful
     * about a tool that did not work, and is why a tool may throw words meant for it. The model
     * may repeat it to the person, and the conversation keeps it, and an error from a library a
     * tool calls can name an internal host, a table or a value from a record. The safe hook passes
     * on only an error of the app's own, thrown with words meant for the model, and says something
     * plain for anything else. Either way it is cut to 1,024 characters, and a hook that throws
     * tells the model only that the tool failed.
     *
     *     class ToolError(message: String) : Exception(message)
     *
     *     agents.onToolError = { call, error -> if (error is ToolError) error.message.orEmpty() else "${call.name} failed" }
     *
     * It covers every session of this client, those already open included.
     */
    public var onToolError: ((call: AgentEvent.ToolCall, error: Throwable) -> String)?
        get() = backend.onToolError
        set(value) {
            backend.onToolError = value
        }

    /**
     * Says who this device is acting for, and how to prove it. See [Backend.setUser]: another
     * user than the one set disconnects the Stream clients built for the last one.
     */
    public fun setUser(user: User, token: TokenProvider): Unit = backend.setUser(user, token)

    /** Says who this device is acting for, with a token that will not be refreshed. See [Backend.setUser]. */
    public fun setUser(user: User, token: String): Unit = backend.setUser(user, token)

    /**
     * Acts as this guest from here on. A guest from [guestUser] with a store is renewed through
     * that store once the router refuses their token, which lasts a day, so an app left running
     * carries on as them.
     */
    public fun setUser(guest: Guest): Unit = backend.setUser(guest)

    /** Forgets the user, which is what signing out is. See [Backend.clearUser]. */
    public fun clearUser(): Unit = backend.clearUser()

    /** One agent, by the name its config was synced under. */
    public fun agent(name: String): Agent = Agent(this, name)

    /** Looking something up, under a stored router config or none. */
    public fun router(config: String = "", tags: Map<String, String> = emptyMap()): Router =
        Router(backend, config, tags)

    /**
     * Holds a conversation in writing: no call is joined, nothing is transcribed or spoken.
     * [Sessions.create] without [SessionOptions.startVoice].
     *
     * The replies still come through the model with the same instructions, skills and knowledge
     * a call would have had, and stream into [AgentSession.conversation].
     */
    public suspend fun chat(options: SessionOptions = SessionOptions()): AgentSession =
        sessions.create(options.copy(startVoice = false))

    /**
     * Puts an agent on the session's own call, `agent:<session id>`, and follows it.
     * [Sessions.create] with [SessionOptions.startVoice] and [SessionOptions.watch], which are
     * always on, since the call and its transcript are what this is for.
     *
     * The agent joins as soon as this returns. Joining the same call from this device is what
     * [VoiceSession] is for; this only starts the agent and gives you the state.
     */
    public suspend fun voice(options: SessionOptions = SessionOptions()): AgentSession =
        sessions.create(options.copy(startVoice = true, watch = true))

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
     */
    public suspend fun attach(
        sessionId: String,
        tools: List<AgentTool> = emptyList(),
        start: Boolean = true,
    ): AgentSession {
        val attached = AgentSession(backend, sessions.get(sessionId), tools)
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
     * Gets or creates a guest, so somebody can talk to an agent before they sign up.
     *
     * Remembered in [store] where there is one, so the next launch is the same guest and not a
     * second one with an empty history. Once its token expires it comes back with the refresh
     * secret the store keeps beside it, which works once; a store that lost it, or holds one
     * already spent, gets a new guest. Pass it to [setUser] to act as them. With no user set it
     * is asked for anonymously, which a router must admit; one that does not is answered with a
     * guest your backend mints instead. Moving a guest's
     * conversations onto the account they turn out to be is server-side only: it is the backend
     * that just authenticated them that knows which guest they were.
     */
    public suspend fun guestUser(options: GuestOptions = GuestOptions(), store: GuestStore? = null): Guest =
        backend.guest(options, store)

    /**
     * Forgets the remembered guest without minting another, which is what signing out is, and
     * disconnects the Stream clients built for them, as [Backend.clearUser] does.
     */
    public fun forgetGuest(store: GuestStore) {
        store.clear()
        backend.clearUser()
    }

    /**
     * Disconnects the Stream Chat and Video clients built for the app's sessions. Clients the
     * app handed over with `use` are its own and stay connected; closing or leaving a session
     * disconnects nothing.
     */
    public suspend fun disconnect() {
        backend.disconnectStream()
    }

    override fun close() {
        backend.close()
    }
}

/**
 * One agent, and the conversations held with it.
 *
 * The name is the one the agent's config was synced under, which the router resolves; a name
 * that matches nothing is refused rather than starting an agent with no config.
 */
public class Agent internal constructor(private val agents: StreamAgents, public val name: String) {
    /** This agent's conversations: opening one names it, and listing is narrowed to it. */
    public val sessions: Sessions = Sessions(agents.backend, name)

    /** Holds a conversation with this agent in writing. [Sessions.create] without voice. */
    public suspend fun chat(options: SessionOptions = SessionOptions()): AgentSession =
        sessions.create(options.copy(startVoice = false))

    /** Holds a conversation with this agent in writing, answering these tools here. */
    public suspend fun chat(vararg tools: AgentTool): AgentSession =
        chat(SessionOptions(tools = tools.toList()))

    /**
     * Puts this agent on the session's own call and follows it. [Sessions.create] with voice,
     * watched whatever [SessionOptions.watch] says.
     */
    public suspend fun voice(options: SessionOptions = SessionOptions()): AgentSession =
        sessions.create(options.copy(startVoice = true, watch = true))
}
