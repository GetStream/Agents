package io.getstream.agents.android.core

import android.content.Context
import android.os.Build
import io.ktor.client.HttpClient
import io.ktor.client.engine.okhttp.OkHttp
import io.ktor.client.plugins.websocket.WebSockets
import io.ktor.http.URLBuilder
import io.ktor.http.URLProtocol
import io.ktor.http.appendPathSegments
import io.getstream.agents.android.core.generated.GuestUser as GuestSchema
import java.io.File
import java.io.IOException
import java.util.Locale
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.OkHttpClient

/**
 * Somebody a device is acting for, as Stream knows them.
 *
 * Only the id reaches the router; the token is what proves it. The name and image are carried
 * so chat and video have something to show without a second lookup.
 */
public data class User(
    val id: String,
    val name: String = "",
    val image: String = "",
)

/**
 * Hands over a token for the user, and a fresh one when asked again.
 *
 * A provider rather than a string, because a token expires and an hour-long conversation
 * should not end when it does. It is asked once, then again after a 401.
 */
public fun interface TokenProvider {
    /** A token for the user, minted by the app's backend. A failure here fails the request that asked. */
    public suspend fun token(): String
}

/** What Stream's own Chat and Video clients connect with: the app's key, the user and their token. */
public data class StreamCredentials(
    val apiKey: String,
    val user: User,
    val token: String,
) {
    /** The key and the user, never the token: a logged credential is the commonest way one leaks. */
    override fun toString(): String = "StreamCredentials(apiKey=$apiKey, user=$user, token=$REDACTED)"
}

/** What a credential is shown as where it is held but must not be printed. */
internal const val REDACTED: String = "[redacted]"

/**
 * Where the router is and who is asking.
 *
 * A phone holds no secret worth having, so there is no API secret here. A local router running
 * with `ROUTER_AUTH_MODE=noauth` and `DEVELOPMENT=true` is reached by [appId] (or its alias
 * [customerId]) and optional [organizationId], which sends an unsigned JWT; a deployment
 * verifying tokens is reached by [apiKey] and the token [setUser] is given, which the app's own
 * backend minted. Beside [appId] / [customerId] the key is Stream's alone: the router is still
 * reached with the unsigned token, and the key is what Chat and Video connect with.
 *
 * The key, user and token are the one identity for the router, Stream Chat and Stream Video.
 * Nothing connects when the user is set; each Stream client is built the first time a session
 * asks for it, once per key and user. Signing out, or setting another user, disconnects it, and
 * so does [StreamAgents.disconnect].
 *
 * Constructing one does no I/O. Pass an [OkHttpClient] to share the app's connection pool,
 * proxy and certificate pinning; [close] releases the HTTP client built around it.
 */
public class Backend(
    url: String = DEFAULT_URL,
    /** Alias for [appId] when reaching a local router in `noauth` mode, or empty. */
    customerId: String = "",
    /** The app's public Stream key, or empty. Never a secret: a device holds none. */
    public val apiKey: String = "",
    okHttpClient: OkHttpClient? = null,
    /** The app identifier placed in unsigned `noauth` JWTs (`ROUTER_AUTH_MODE=noauth`, `DEVELOPMENT=true`), or empty. Falls back to [customerId]. */
    appId: String = "",
    /** The organization identifier placed in unsigned `noauth` JWTs, or empty to leave it to the router. */
    public val organizationId: String = "",
) : AutoCloseable {
    /** The app identifier placed in unsigned `noauth` JWTs, or empty. */
    public val appId: String

    /** Alias for [appId] when reaching a local router in `noauth` mode, or empty. */
    public val customerId: String

    init {
        if (appId.isNotEmpty() && customerId.isNotEmpty() && appId != customerId) {
            throw AgentsException.Configuration("pass either appId or customerId, not two different values")
        }
        val resolved = appId.ifEmpty { customerId }
        if (organizationId.isNotEmpty() && resolved.isEmpty()) {
            throw AgentsException.Configuration("organizationId needs an appId (or customerId) for a local noauth router")
        }
        this.appId = resolved
        this.customerId = resolved
    }

    public companion object {
        /** Stream's hosted router in the nearest healthy region, which is where a client goes when nothing says otherwise. */
        public const val DEFAULT_URL: String = "https://accelerate.gcp.stream-io-api.com"

        /**
         * The shape of a region name, such as us-east4 or europe-west4. Only the shape is
         * checked: which regions are served is the hosted router's to say, so offering another
         * needs no release of this SDK.
         */
        private val REGION = Regex("[a-z]+-[a-z]+[0-9]+")

        internal const val CLIENT_HEADER: String = "X-Stream-Client"
        internal const val WS_PROTOCOL: String = "stream-agents.v1"
        internal const val WS_AUTH_PREFIX: String = "stream-auth."

        private const val BASE64_URL = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

        internal fun base64Url(input: ByteArray): String {
            val out = StringBuilder((input.size * 4 + 2) / 3)
            var i = 0
            while (i < input.size) {
                val b0 = input[i].toInt() and 0xff
                val b1 = if (i + 1 < input.size) input[i + 1].toInt() and 0xff else 0
                val b2 = if (i + 2 < input.size) input[i + 2].toInt() and 0xff else 0
                out.append(BASE64_URL[b0 ushr 2])
                out.append(BASE64_URL[((b0 and 0x03) shl 4) or (b1 ushr 4)])
                if (i + 1 < input.size) out.append(BASE64_URL[((b1 and 0x0f) shl 2) or (b2 ushr 6)])
                if (i + 2 < input.size) out.append(BASE64_URL[b2 and 0x3f])
                i += 3
            }
            return out.toString()
        }

        internal fun unsignedToken(appId: String, userId: String?, organizationId: String = ""): String {
            val header = base64Url("""{"typ":"JWT"}""".encodeToByteArray())
            val payloadJson = buildJsonObject {
                if (!userId.isNullOrEmpty()) {
                    put("kind", "authenticated")
                    put("app_id", appId)
                    if (organizationId.isNotEmpty()) put("organization_id", organizationId)
                    put("user_id", userId)
                } else {
                    put("kind", "anonymous")
                    put("app_id", appId)
                    if (organizationId.isNotEmpty()) put("organization_id", organizationId)
                }
            }.toString()
            return "$header.${base64Url(payloadJson.encodeToByteArray())}."
        }

        /**
         * This SDK and its release, then the device it runs on in the fields Stream's Android SDKs
         * send: the router counts any client named stream-agents- as an SDK, and only logs the rest.
         * The app's name and version are left out, since only a `Context` can read them.
         */
        internal val CLIENT: String = client(
            os = "Android ${Build.VERSION.RELEASE.orEmpty()}",
            apiLevel = Build.VERSION.SDK_INT,
            deviceModel = "${Build.MANUFACTURER.orEmpty()} ${Build.MODEL.orEmpty()}",
        )

        /**
         * `stream-agents-kotlin-v<release>|os=…|api_version=…|device_model=…`. A field keeps
         * printable ASCII only, since OkHttp refuses any other character in a header, and no `|`,
         * which separates the fields.
         */
        internal fun client(os: String, apiLevel: Int, deviceModel: String): String =
            "stream-agents-kotlin-v" + SDK_VERSION +
                "|os=" + field(os) + "|api_version=" + apiLevel + "|device_model=" + field(deviceModel)

        private fun field(raw: String): String =
            raw.map { if (it in ' '..'~' && it != '|') it else '_' }.joinToString("").trim().ifEmpty { "unknown" }

        /** This SDK and its release, for the router's request log, in place of OkHttp's own. */
        internal const val USER_AGENT: String = "stream-agents-kotlin/" + SDK_VERSION

        /**
         * Stream's hosted router held to one [region], such as us-east4: requests to it are
         * served there and nowhere else, even when that region is full or down.
         *
         * @throws IllegalArgumentException when [region] is not shaped like a region name.
         */
        public fun regionUrl(region: String): String {
            require(REGION.matches(region)) { "\"$region\" is not a region, such as us-east4" }
            return "https://accelerate-$region.gcp.stream-io-api.com"
        }
    }

    /** The router's base URL, with no trailing slash. */
    public val url: String = url.trimEnd('/')

    /**
     * The application's context, from [StreamAgents]: what a text session watches the device's
     * network and the app's state with. Null when none was given, and then nothing is watched.
     */
    @Volatile public var appContext: Context? = null
        internal set

    /**
     * This install, as Stream's AI components name it (`AIClientIdentity.installId`), read from
     * the file they keep it in or made there. Each question names it, so a device tool's call on
     * the reply is addressed to the client that asks about it. Null without [appContext].
     */
    internal val installId: String? by lazy { appContext?.let(::installIdIn) }

    /** The app's OkHttp client, or one built here on first use. */
    private val okHttp: OkHttpClient by lazy { okHttpClient ?: OkHttpClient() }

    /**
     * How long a client built next waits for the last user's to be disconnected: no longer than
     * OkHttp waits to connect and read an answer, since a token fetch or a connect can hang. Zero
     * when both of those wait for good, and so does this.
     */
    private val letGoLimit: Long get() = okHttp.connectTimeoutMillis.toLong() + okHttp.readTimeoutMillis

    /**
     * Ktor's client, built on first use rather than here: building it loads Ktor's plugins, which
     * resolve their types through kotlin-reflect when the app has it, and that took seconds on a
     * cold start. A caller constructing this on the main thread does none of it.
     */
    private val client = lazy {
        val client = okHttp
        HttpClient(OkHttp) {
            expectSuccess = false
            install(WebSockets)
            engine {
                preconfigured = client
                webSocketFactory = Handshakes(client)
            }
        }
    }

    /** Whether [close] was called, after which no request is made and no client is kept. */
    @Volatile private var closed = false

    /**
     * Ktor's client, built off the caller's thread the first time it is needed. Once [close] was
     * called there is none: it fails with [closedClient]. One that [close] found still being built,
     * and so could not close, is closed here as it is finished, in the same block, so a caller that
     * went away meanwhile does not leave it open.
     */
    internal suspend fun http(): HttpClient {
        if (closed) throw closedClient()
        val built = if (client.isInitialized()) {
            client.value
        } else {
            withContext(Dispatchers.IO) { client.value.also { if (closed) it.close() } }
        }
        if (closed) throw closedClient()
        return built
    }

    private val lock = Mutex()
    /** What the model is told when one of the app's tools throws. See [StreamAgents.onToolError]. */
    @Volatile internal var onToolError: ((call: AgentEvent.ToolCall, error: Throwable) -> String)? = null
    @Volatile private var identity: Identity? = null
    /** The token held, with whom it was fetched for, so a request pinned to another is never sent with it. */
    @Volatile private var cached: Held? = null
    /** Held while [cached] is compared and dropped, so a token fetched meanwhile is not. */
    private val tokenHeld = Any()
    /** The store each guest handed out here came from, by guest id, so their token can be renewed through it. */
    private val guestStores = ConcurrentHashMap<String, GuestStore>()
    /**
     * Each guest renewal by the refresh secret it spends. Kept once it succeeded: a caller that read
     * the secret before the store was written gets what it was spent on rather than spending it again.
     */
    private val renewals = ConcurrentHashMap<String, Deferred<GuestSchema>>()

    /** Opens shared clients outside any one caller, so a session going away does not cancel another's. */
    private val opening = CoroutineScope(SupervisorJob())
    /** The app's own clients by kind, kept whoever signs in. */
    private val given = ConcurrentHashMap<String, Any>()
    /** The clients built here, by kind, key and user. */
    private val built = mutableMapOf<String, Built>()
    /**
     * Disconnecting the clients built for whoever signed out or was replaced, which a client
     * built next waits for, so two of a kind are never connected at once. Guarded by [built].
     */
    private var leaving: Job? = null

    /**
     * The sessions following a conversation for the user set now, which a change of user lets
     * go of. A session joins as it starts and leaves once it stops following, so none is held
     * here past that.
     */
    private val live = ConcurrentHashMap.newKeySet<AgentSession>()

    /** Who this is acting for, or null until [setUser]. */
    public val user: User? get() = identity?.user

    /**
     * Who this is acting for, and how to prove it, as one value: a request reads it once and builds
     * every attempt's [headers] from it, so a user set in between never has it sent as theirs.
     */
    internal val acting: Identity? get() = identity

    /**
     * Whom a retry of a request first sent as [who] goes as: [who] set again with a new token is
     * still them, and goes with it. Null once anybody else is set, or nobody: the retry is not
     * sent, and its first refusal stands, since a token for [who] would come from the provider
     * of a user signed out, which for a guest with a store renews the guest who left.
     */
    internal fun againAs(who: Identity?): Identity? = identity?.takeIf { it.user.id == who?.user?.id }

    /**
     * Says who this device is acting for, and how to prove it.
     *
     * Against a router reached by customer id the token is not read, and the user id is what
     * names the end user; behind a verifying deployment the token is the whole of it.
     *
     * Another user than the one set disconnects the Stream Chat and Video clients built for the
     * last one, which would go on receiving what was theirs, and detaches every session still
     * following a conversation for them, as [AgentSession.detach] does: its socket closes, its
     * [AgentSession.conversation] stops changing and its tools stop answering, while the
     * conversation stays on the router. The first user set does the same to a session opened
     * before any was, which would otherwise go on as nobody. The same user with a new token keeps
     * all of it.
     */
    public fun setUser(user: User, token: TokenProvider) {
        if (user.id.isEmpty()) throw AgentsException.Configuration("a user needs an id")
        val left = synchronized(built) {
            val changed = identity?.user?.id != user.id
            if (changed) letGo()
            identity = Identity(user, token)
            cached = null
            changed
        }
        if (left) detachAll()
    }

    /** Says who this device is acting for, with a token that will not be refreshed. */
    public fun setUser(user: User, token: String) {
        setUser(user, TokenProvider { token })
    }

    /**
     * Acts as a guest from here on. A guest from [StreamAgents.guestUser] with a store is renewed
     * through that store once the router refuses their token, which expires a day after it was
     * minted; one from anywhere else keeps the token it came with.
     */
    public fun setUser(guest: Guest) {
        setUser(User(guest.id, guest.name), tokenFor(guest))
    }

    /**
     * Forgets the user, which is what signing out is, and disconnects the Stream Chat and Video
     * clients built for them. The ones the app gave with `use` stay connected. Every session still
     * following a conversation for them is detached, as [AgentSession.detach] does: its socket
     * closes, its [AgentSession.conversation] stops changing and its tools stop answering, while
     * the conversation stays on the router. A guest set again afterwards keeps the token they
     * came with: they are renewed through a store only once [StreamAgents.guestUser] hands them
     * out of it again.
     */
    public fun clearUser() {
        synchronized(built) {
            letGo()
            identity = null
            cached = null
            guestStores.clear()
        }
        detachAll()
    }

    /** Counts [session] as following a conversation for the user set now, until it [left]. */
    internal fun following(session: AgentSession) {
        live += session
    }

    /** [session] stopped following its conversation. */
    internal fun left(session: AgentSession) {
        live -= session
    }

    /**
     * Detaches every session following a conversation for the user who was set, so nothing more
     * of theirs is shown or answered here. Each lets go of its socket, its scope and its tools
     * before this returns, and the close frame goes out in the background.
     */
    private fun detachAll() {
        val sessions = live.toList()
        live.removeAll(sessions.toSet())
        for (session in sessions) opening.launch(start = CoroutineStart.UNDISPATCHED) { session.detach() }
    }

    /**
     * The key, user and token for Stream Chat, Stream Video or any other Stream product.
     *
     * [refresh] is for a token the caller was told has expired: the one held is fetched again,
     * unless somebody else already did, so two clients refreshing at once fetch one token.
     */
    public suspend fun streamCredentials(refresh: Boolean = false): StreamCredentials {
        val who = identity
        if (apiKey.isEmpty() || who == null) {
            throw AgentsException.Configuration(
                "Stream Chat and Video need the app's Stream key and a user: build StreamAgents " +
                    "with apiKey and call setUser",
            )
        }
        val token = token(who, stale = if (refresh) cached?.takeIf { it.who === who }?.token ?: "" else null)
        return StreamCredentials(apiKey, who.user, token)
    }

    /**
     * A fresh token for a Stream Chat or Video client whose token, [refused], expired, or the
     * empty string when none can be had, such as offline or with the app's provider throwing.
     * Both take a provider that never throws, and read an empty token as none: the request that
     * needed it fails, rather than the exception reaching the thread that asked, which can be one
     * of OkHttp's.
     *
     * The provider is asked only while [refused] is still the token held: one renewed since, for
     * a router request refused for the same token, is handed over as it is, since asking again
     * would renew a guest twice.
     */
    @InternalAgentsApi
    public suspend fun refreshedStreamToken(refused: String): String = try {
        val who = identity ?: throw AgentsException.Configuration("Stream Chat and Video need a user: call setUser")
        if (apiKey.isEmpty()) throw AgentsException.Configuration("Stream Chat and Video need the app's Stream key")
        token(who, stale = refused)
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        // Nothing reaches the app through Stream's own clients, so why is written where it shows,
        // logcat: such as a guest renewed into somebody new, whom setUser has to be given.
        warn("a token for Stream Chat or Video could not be had, so it is empty (${described(e)})")
        ""
    }

    /** Records a Stream client the app owns, so it is used rather than another being built. */
    @InternalAgentsApi
    public fun give(kind: String, client: Any) {
        given[kind] = client
    }

    /**
     * Refuses a [client] Stream client connected as [connected] unless that is the user set, since
     * opening [what] on it would act as somebody else. With no user set it is refused too: it can
     * only be the last user's, who signed out. One built here already needs a user, so it is the
     * app's own that this can refuse.
     */
    @InternalAgentsApi
    public fun checkConnectedAs(client: String, connected: String, what: String) {
        val user = user
        if (connected == user?.id) return
        throw AgentsException.Configuration(
            if (user != null) {
                "the $client client is connected as $connected but setUser named ${user.id}: " +
                    "connect it as the same user, or the $what is somebody else's"
            } else {
                "the $client client is still connected as $connected but no user is set, as after " +
                    "signing out: call setUser with the user it is for, or disconnect it, or the " +
                    "$what would be opened as somebody who signed out"
            },
        )
    }

    /**
     * The client the app gave for [kind], or the one built for the current key and user.
     *
     * Built once however many sessions ask, keyed before any token is asked for, so a second
     * session mints nothing. One that failed to open is not kept. None is opened while the last
     * user's are still being disconnected.
     */
    @InternalAgentsApi
    @Suppress("UNCHECKED_CAST")
    public suspend fun <T : Any> shared(
        kind: String,
        open: suspend (StreamCredentials) -> T,
        disconnect: suspend (T) -> Unit,
    ): T {
        given[kind]?.let { return it as T }
        var held: Pair<String, Built>?
        do {
            val gone = synchronized(built) { leaving }
            gone?.join()
            held = synchronized(built) {
                // Read with the user, so a sign-out in between is waited for rather than missed.
                if (leaving !== gone) return@synchronized null
                val who = identity
                if (apiKey.isEmpty() || who == null) {
                    throw AgentsException.Configuration(
                        "$kind connects to Stream rather than to the router, so it needs the app's " +
                            "Stream key and a user: build StreamAgents with apiKey and call setUser",
                    )
                }
                val key = "$kind:$apiKey:${who.user.id}"
                key to built.getOrPut(key) {
                    Built(opening.async { open(streamCredentials()) }) { disconnect(it as T) }
                }
            }
        } while (held == null)
        val (key, entry) = held
        try {
            return entry.opening.await() as T
        } catch (e: Exception) {
            // Only a client that failed to open is forgotten. A caller cancelled while it was
            // opening leaves it to whoever asks next, or a second would be built beside it.
            if (entry.opening.isCompleted) {
                synchronized(built) { if (built[key] === entry) built.remove(key) }
            }
            throw e
        }
    }

    /**
     * Disconnects every Stream client built here, once those being let go are. The ones the app
     * gave are left alone.
     */
    internal suspend fun disconnectStream() {
        val (opened, gone) = synchronized(built) { built.values.toList().also { built.clear() } to leaving }
        gone?.join()
        for (entry in opened) goodbye(entry)
    }

    /**
     * Disconnects one client built here once it has opened. One that never opened has nothing to
     * disconnect, and its opener was told why. One that fails to disconnect, a cancellation of its
     * own included, is written to logcat, and the clients after it are disconnected all the same:
     * nobody else is waiting to hear of it.
     */
    private suspend fun goodbye(entry: Built) {
        val client = try {
            entry.opening.await()
        } catch (_: CancellationException) {
            currentCoroutineContext().ensureActive()
            return
        } catch (_: Exception) {
            return
        }
        try {
            entry.disconnect(client)
        } catch (e: CancellationException) {
            currentCoroutineContext().ensureActive()
            warn("a Stream client could not be disconnected (${described(e)})")
        } catch (e: Exception) {
            warn("a Stream client could not be disconnected (${described(e)})")
        }
    }

    /**
     * Takes every client built here out of [built] and disconnects them in the background. A
     * client built next waits for that, after whatever was being let go before, but no longer
     * than [letGoLimit]: one still opening may never finish, and is disconnected whenever it
     * does. Called holding [built].
     */
    private fun letGo() {
        if (built.isEmpty()) return
        val gone = built.values.toList()
        built.clear()
        val goodbyes = opening.launch {
            for (entry in gone) goodbye(entry)
        }
        val before = leaving
        leaving = opening.launch {
            before?.join()
            if (letGoLimit > 0) withTimeoutOrNull(letGoLimit) { goodbyes.join() } else goodbyes.join()
        }
    }

    /**
     * The headers every request and every socket handshake carries:
     * `Authorization: Bearer <jwt>`, `X-Stream-Client`, and `User-Agent`.
     */
    internal suspend fun headers(who: Identity? = identity): Map<String, String> {
        val headers = linkedMapOf(
            CLIENT_HEADER to CLIENT,
            "User-Agent" to USER_AGENT,
        )
        if (appId.isNotEmpty()) {
            headers["Authorization"] = "Bearer ${unsignedToken(appId, who?.user?.id, organizationId)}"
            return headers
        }
        if (apiKey.isEmpty()) {
            throw AgentsException.Configuration(
                "pass an appId (or customerId) for a local noauth router, or an apiKey and setUser",
            )
        }
        if (who == null) {
            throw AgentsException.Configuration(
                "an api key needs a user token to go with it; call setUser first",
            )
        }
        headers["Authorization"] = "Bearer ${token(who)}"
        return headers
    }

    /**
     * Whether this device holds the app's key and nobody to act for yet, or acts for a guest it
     * has a store for, which is how a guest is asked for: the key alone, with no
     * token. A guest's own token is not sent, since renewing it is what the request is for once
     * it has expired, and the refresh secret is the proof.
     */
    internal val anonymous: Boolean
        get() {
            if (appId.isNotEmpty() || apiKey.isEmpty()) return false
            val who = identity ?: return true
            return guestStores.containsKey(who.user.id)
        }

    /** Remembers which store a guest handed out here came from. */
    internal fun rememberGuest(id: String, store: GuestStore) {
        guestStores[id] = store
    }

    /**
     * Spends a refresh [secret] with [renew], unless it already went to a renewal, which is
     * answered instead: a secret works once, and spending it again would be answered with somebody
     * new. One that failed is forgotten, so the secret can be tried again.
     */
    internal suspend fun renewing(secret: String, renew: suspend () -> GuestSchema): GuestSchema {
        val renewal = renewals.computeIfAbsent(secret) { opening.async { renew() } }
        try {
            return renewal.await()
        } catch (e: Exception) {
            if (renewal.isCompleted) renewals.remove(secret, renewal)
            throw e
        }
    }

    /**
     * What [setUser] acts as a guest with: the token they came with, and once the router refused
     * it (the provider is asked again after a 401), the one their store is renewed to.
     */
    private fun tokenFor(guest: Guest): TokenProvider {
        val store = guestStores[guest.id] ?: return TokenProvider { guest.token }
        // Decided now, for a guest with a store, rather than from whoever is set when the token
        // is renewed: this is asked holding the token lock, and a user set meanwhile would make
        // the renewal ask for that user's token, waiting on the lock it holds, for good.
        val anonymously = appId.isEmpty() && apiKey.isNotEmpty()
        // The token handed out last, null until the first is: asked again, it is the one refused.
        val handed = AtomicReference<String?>(null)
        return TokenProvider {
            val refused = handed.get()
            if (refused == null) {
                handed.set(guest.token)
                return@TokenProvider guest.token
            }
            val renewed = guest(GuestOptions(), store, refused, anonymously)
            // Signed out while it was renewed: the store keeps the renewal, the request does not.
            if (identity?.user?.id != guest.id) {
                throw AgentsException.Configuration("guest ${guest.id} was signed out while their token was renewed")
            }
            if (renewed.id != guest.id) {
                throw AgentsException.Configuration(
                    "guest ${guest.id} could not be renewed, so the router made another, ${renewed.id}, " +
                        "which the store now holds: pass it to setUser",
                )
            }
            handed.set(renewed.token)
            renewed.token
        }
    }

    /**
     * Drops the token held if it is [refused], the token a request was refused for, so the next
     * request asks the provider again; one fetched since is kept, and the retry goes with it. Null
     * drops whatever is held. Reports whether a retry could go any differently and should be sent:
     * there is a provider to ask, and it is still for [sentFor], the id of the user the request was
     * sent for. A request is written for whoever sent it, so once another user is set, or none, its
     * 401 is final and nothing is dropped; the same user with a new token is still them.
     */
    internal fun expireToken(refused: String?, sentFor: String?): Boolean {
        if (identity?.user?.id != sentFor) return false
        val held = refused?.removePrefix("Bearer ")
        synchronized(tokenHeld) {
            // A token fetched since the refused one went out is kept: it is what the refused
            // request is tried again with, and asking again would renew a guest twice.
            if (held == null || cached?.token == held) cached = null
        }
        return appId.isEmpty() && apiKey.isNotEmpty() && identity != null
    }

    /**
     * The URL for a path under the router, with its segments encoded and the API key, the
     * public half of the credential, in the query.
     *
     * A segment that is empty, `.` or `..` is refused: encoding leaves it as it is, and the URL
     * would then name another path of the router, with this caller's credentials. An empty one
     * makes `sessions/` or `sessions//responses`, which a router cleans into another route.
     */
    internal fun url(vararg segments: String, query: List<Pair<String, String>> = emptyList()): String {
        segments.firstOrNull { it.isEmpty() || it == "." || it == ".." }?.let {
            throw AgentsException.Configuration("\"$it\" is not an id: as a path segment it names another path")
        }
        return URLBuilder(url).apply {
            appendPathSegments(segments.toList(), encodeSlash = true)
            if (appId.isEmpty() && apiKey.isNotEmpty()) parameters.append("api_key", apiKey)
            query.forEach { (name, value) -> parameters.append(name, value) }
        }.buildString()
    }

    /**
     * The socket URL for a path under the router.
     *
     * The token goes in the handshake's `Sec-WebSocket-Protocol` and `Authorization` headers
     * rather than the query string: a token in a URL ends up in every log that URL passes
     * through.
     */
    internal fun socketUrl(vararg segments: String, query: List<Pair<String, String>>): String =
        URLBuilder(url(*segments, query = query)).apply {
            protocol = if (protocol == URLProtocol.HTTPS) URLProtocol.WSS else URLProtocol.WS
        }.buildString()

    /** Runs [block] outside any caller, for what must be done whether or not anybody waits for it. */
    internal fun background(block: suspend () -> Unit) {
        opening.launch { block() }
    }

    override fun close() {
        // Before the client is looked at: one still being built then sees it once it is finished.
        closed = true
        opening.cancel()
        if (client.isInitialized()) client.value.close()
    }

    /**
     * [who]'s token held, or a fresh one when the one held is [stale]. One held for somebody set
     * since is not theirs: their provider is asked, and what it gives is not kept.
     */
    private suspend fun token(who: Identity, stale: String? = null): String {
        if (stale == null) cached?.takeIf { it.who === who }?.let { return it.token }
        return lock.withLock {
            // Asked once however many requests were waiting for it.
            cached?.takeIf { it.who === who && it.token != stale }?.token ?: who.token.token().also {
                synchronized(tokenHeld) { if (identity === who) cached = Held(who, it) }
            }
        }
    }

    /** A user and their token provider, as [setUser] was given them. */
    internal class Identity(val user: User, val token: TokenProvider)

    /** A token, and whom it was fetched for. */
    private class Held(val who: Identity, val token: String)

    private class Built(val opening: Deferred<Any>, val disconnect: suspend (Any) -> Unit)
}

/** What a request or a socket fails with once the client it would go through is closed. */
internal fun closedClient(): AgentsException.Configuration = AgentsException.Configuration("the client is closed")

/** The file under `noBackupFilesDir` Stream's AI components keep the install's id in. */
private const val INSTALL_ID_FILE = "io.getstream.ai.client-id"

/** The install's id [context] keeps, made as Stream's AI components make it when there is none. */
private fun installIdIn(context: Context): String? = try {
    val file = File(context.noBackupFilesDir, INSTALL_ID_FILE)
    file.takeIf { it.exists() }?.readText()?.takeIf { it.isNotBlank() }
        ?: ("android-" + UUID.randomUUID().toString().uppercase(Locale.ROOT)).also { file.writeText(it) }
} catch (_: IOException) {
    // Storage that cannot be read or written, such as a full disk: the question still goes,
    // naming no install.
    null
}
