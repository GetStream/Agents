package io.getstream.agents.android.core

import io.ktor.http.HttpMethod
import java.io.File
import java.nio.file.Files
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Duration
import kotlin.time.Duration.Companion.minutes
import kotlin.time.Duration.Companion.seconds
import kotlin.time.Instant
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** A session as the router answers one: every required field and a handful of the optional ones. */
internal fun sessionJson(id: String = "s1", state: String = "live", callId: String = "", modality: String = "text") =
    """{"id":"$id","call_id":"$callId","call_type":"agent","user_id":"u1","agent_id":"a1","state":"$state",""" +
        """"modality":"$modality","created_at":"2026-09-24T04:03:19.979138Z","text":${callId.isEmpty()},"agent":"docs",""" +
        """"title":"Billing","project_id":"Health","custom":{"tenant":"acme"},"closed_at":"2026-09-24T04:03:20Z",""" +
        """"some_field_added_later":1}"""

internal fun responseJson(id: String, status: String = "completed") =
    """{"id":"$id","session_id":"s1","said":"hi","status":"$status","created_at":"2026-09-24T04:03:19Z"}"""

private fun itemJson(response: String, ordinal: Int, kind: String = "answer") =
    """{"response_id":"$response","ordinal":$ordinal,"kind":"$kind","text":"t$ordinal","at":"2026-09-24T04:03:19.5Z"}"""

internal fun pageJson(items: List<String>, next: String? = null) =
    """{"items":${items.joinToString(",", "[", "]")},"has_more":${next != null}""" +
        (if (next != null) ""","next_cursor":"$next"}""" else "}")

private val EMPTY_PAGE = pageJson(emptyList())

class VisionAgentsTest {
    private val router = TestRouter()
    private val agents = StreamAgents(url = router.url, customerId = "acme")
    private val deviceZone = deviceZoneId

    init {
        // Whatever zone the machine running these is in, a request asserted whole sends none.
        deviceZoneId = { null }
    }

    @AfterTest
    fun stop() {
        deviceZoneId = deviceZone
        agents.close()
        router.close()
    }

    @Test
    fun `naming no router reaches the hosted one`() {
        StreamAgents(apiKey = "key").use { hosted ->
            assertEquals(Backend.DEFAULT_URL, hosted.backend.url)
            assertEquals("https://accelerate.gcp.stream-io-api.com", hosted.backend.url)
        }
    }

    @Test
    fun `constructing a client builds no HTTP client until a request needs one`() = runBlocking {
        StreamAgents(url = router.url, customerId = "acme").use { fresh ->
            // Read off the backend's own fields: building Ktor's client loads kotlin-reflect, which
            // must not happen on whatever thread constructs the SDK, such as the main one.
            fun built(field: String): Boolean =
                (Backend::class.java.getDeclaredField(field).apply { isAccessible = true }.get(fresh.backend) as Lazy<*>)
                    .isInitialized()
            assertFalse(built("client"), "Ktor's client was built by the constructor")
            assertFalse(built("okHttp\$delegate"), "OkHttp's client was built by the constructor")

            fresh.backend.http()
            assertTrue(built("client"))
        }
    }

    @Test
    fun `a request after close fails as the client being closed, built or not`() = runBlocking {
        router.answer = { Reply(200, sessionJson()) }
        for (builtFirst in listOf(true, false)) {
            val backend = Backend(router.url, customerId = "acme")
            if (builtFirst) Sessions(backend).get("s1")
            backend.close()

            val refused = assertFailsWith<AgentsException.Configuration>("built first: $builtFirst") { Sessions(backend).get("s1") }

            assertEquals("the client is closed", refused.message)
        }
        assertEquals(1, router.requests.size, "a request after close reached the router")
    }

    @Test
    fun `a client still being built when the backend closes is closed once it is built`() = runBlocking {
        val backend = Backend(router.url, customerId = "acme")
        // Kotlin's lazy builds while holding its own monitor: holding it here keeps the client
        // being built until close() has run.
        val client = Backend::class.java.getDeclaredField("client").apply { isAccessible = true }.get(backend) as Lazy<*>
        val asked = java.util.concurrent.CompletableFuture<Result<io.ktor.client.HttpClient>>()
        synchronized(client) {
            Thread { asked.complete(runCatching { runBlocking { backend.http() } }) }.start()
            // Not until(), which suspends: the monitor is held by this thread.
            val deadline = System.nanoTime() + 5_000_000_000
            while (!buildWaits(client)) {
                check(System.nanoTime() < deadline) { "nothing started building the client" }
                Thread.sleep(10)
            }
            backend.close()
        }

        val refused = asked.get(10, java.util.concurrent.TimeUnit.SECONDS).exceptionOrNull()
        assertTrue(refused is AgentsException.Configuration, "$refused")
        assertTrue(client.isInitialized())
        val built = client.value as io.ktor.client.HttpClient
        assertFalse(built.coroutineContext[kotlinx.coroutines.Job]!!.isActive, "the client built after close was left open")
    }

    /** Whether a thread is waiting for [client]'s monitor to build it. */
    private fun buildWaits(client: Lazy<*>): Boolean = Thread.getAllStackTraces().keys.any { thread ->
        thread.state == Thread.State.BLOCKED &&
            java.lang.management.ManagementFactory.getThreadMXBean()
                .getThreadInfo(thread.id)?.lockName == "${client.javaClass.name}@${Integer.toHexString(System.identityHashCode(client))}"
    }

    @Test
    fun `a region is the hosted router there`() {
        assertEquals("https://accelerate-us-east4.gcp.stream-io-api.com", Backend.regionUrl("us-east4"))
        assertEquals("https://accelerate-europe-west4.gcp.stream-io-api.com", Backend.regionUrl("europe-west4"))
    }

    @Test
    fun `anything but a region name is refused`() {
        for (name in listOf("", "US-EAST4", "us-east4.evil.com/x", "us-east4\n", "us_east4", "useast4", "us-east")) {
            val refused = assertFailsWith<IllegalArgumentException>(name) { Backend.regionUrl(name) }
            assertTrue(name in refused.message.orEmpty(), refused.message)
        }
    }

    @Test
    fun `every request says it comes from a device, even to a router with nothing in front of it`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }

        agents.sessions.query()

        val arrived = router.requests.single()
        assertNull(arrived.header("Stream-Auth-Type"))
        assertNull(arrived.header("X-Customer-Id"))
        assertNull(arrived.header("X-Stream-User-Id"))
        assertEquals("Bearer ${Backend.unsignedToken("acme", null)}", arrived.header("Authorization"))
        assertEquals(Backend.CLIENT, arrived.header("X-Stream-Client"))
        assertEquals("stream-agents-kotlin/${SDK_VERSION}", arrived.header("User-Agent"))
    }

    @Test
    fun `a device on a router with nothing in front is its user, or anonymous without one`() {
        val named = unsignedParts(Backend.unsignedToken("acme", "jlahey"))
        assertEquals("""{"typ":"JWT"}""", named.header)
        assertEquals("", named.signature)
        assertEquals(
            buildJsonObject { put("kind", "authenticated"); put("app_id", "acme"); put("user_id", "jlahey") },
            named.claims,
        )

        val nobody = unsignedParts(Backend.unsignedToken("acme", null)).claims
        assertEquals(buildJsonObject { put("kind", "anonymous"); put("app_id", "acme") }, nobody)

        val withOrg = unsignedParts(Backend.unsignedToken("acme", "jlahey", "org-1"))
        assertEquals("""{"typ":"JWT"}""", withOrg.header)
        assertEquals("", withOrg.signature)
        assertEquals(
            buildJsonObject {
                put("kind", "authenticated")
                put("app_id", "acme")
                put("organization_id", "org-1")
                put("user_id", "jlahey")
            },
            withOrg.claims,
        )

        val anonWithOrg = unsignedParts(Backend.unsignedToken("acme", null, "org-1")).claims
        assertEquals(
            buildJsonObject { put("kind", "anonymous"); put("app_id", "acme"); put("organization_id", "org-1") },
            anonWithOrg,
        )
    }

    @Test
    fun `appId and organizationId reach a local noauth router without customerId`() = runTest {
        val local = StreamAgents(url = router.url, appId = "acme", organizationId = "org-1")
        local.setUser(User("jlahey"), "unused")
        router.answer = { Reply(200, EMPTY_PAGE) }

        local.sessions.query()

        val arrived = router.requests.single()
        assertEquals("acme", local.backend.appId)
        assertEquals("acme", local.backend.customerId)
        assertEquals("org-1", local.backend.organizationId)
        assertNull(arrived.query["api_key"])
        assertEquals(
            "Bearer ${Backend.unsignedToken("acme", "jlahey", "org-1")}",
            arrived.header("Authorization"),
        )
        local.close()
    }

    @Test
    fun `conflicting appId and customerId, or organizationId without appId, are refused`() {
        assertFailsWith<AgentsException.Configuration> {
            Backend(url = router.url, customerId = "acme", appId = "other")
        }
        assertFailsWith<AgentsException.Configuration> {
            Backend(url = router.url, organizationId = "org-1")
        }
        // Passing the same value in both is accepted.
        Backend(url = router.url, customerId = "acme", appId = "acme").use {
            assertEquals("acme", it.appId)
        }
    }

    @Test
    fun `a control character or a quote in a user id still makes a token the router can read`() {
        val awkward = "ja\"n\\e\u0001\n"

        val claims = unsignedParts(Backend.unsignedToken("a\tcme", awkward)).claims

        assertEquals(awkward, claims.getValue("user_id").jsonPrimitive.content)
        assertEquals("a\tcme", claims.getValue("app_id").jsonPrimitive.content)
    }

    private class Unsigned(val header: String, val claims: kotlinx.serialization.json.JsonObject, val signature: String)

    private fun unsignedParts(token: String): Unsigned {
        val parts = token.split(".", limit = 3)
        fun decoded(part: String) = String(java.util.Base64.getUrlDecoder().decode(part))
        return Unsigned(decoded(parts[0]), Json.parseToJsonElement(decoded(parts[1])).jsonObject, parts[2])
    }

    @Test
    fun `the client names the SDK first, then the OS and the device, as Stream's Android SDKs do`() {
        assertEquals(
            "stream-agents-kotlin-v${SDK_VERSION}|os=Android 16|api_version=36|device_model=Google Pixel 9",
            Backend.client(os = "Android 16", apiLevel = 36, deviceModel = "Google Pixel 9"),
        )
        // The router counts it as the SDK by its start alone, in any case.
        assertTrue(Backend.CLIENT.lowercase().startsWith("stream-agents-kotlin-v${SDK_VERSION}|os="))
        // OkHttp refuses a header with anything but printable ASCII, and | separates the fields.
        assertEquals(
            "stream-agents-kotlin-v${SDK_VERSION}|os=unknown|api_version=0|device_model=Xiaomi Redmi_K__ Pro",
            Backend.client(os = "  ", apiLevel = 0, deviceModel = " Xiaomi Redmi\u00a0K|\u7d05 Pro "),
        )
    }

    @Test
    fun `a user set on a router reached by customer id is named rather than proven`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }
        agents.setUser(User("jlahey", "Jim Lahey"), "unused")

        agents.sessions.query()

        assertEquals(
            "Bearer ${Backend.unsignedToken("acme", "jlahey")}",
            router.requests.single().header("Authorization"),
        )
    }

    @Test
    fun `a key beside a customer id is Stream's, and the router is still reached by customer id`() = runTest {
        val local = StreamAgents(url = router.url, customerId = "acme", apiKey = "stream-key")
        local.setUser(User("jlahey"), "token-for-jlahey")
        router.answer = { Reply(200, EMPTY_PAGE) }

        local.sessions.query()

        val arrived = router.requests.single()
        assertNull(arrived.header("X-Customer-Id"))
        assertNull(arrived.header("X-Stream-User-Id"))
        assertNull(arrived.query["api_key"])
        assertEquals("Bearer ${Backend.unsignedToken("acme", "jlahey")}", arrived.header("Authorization"))
        assertEquals("stream-key", local.backend.streamCredentials().apiKey)
        local.close()
    }

    @Test
    fun `behind a verifying deployment the token is the credential, asked for once`() = runTest {
        val asked = AtomicInteger()
        val keyed = StreamAgents(url = router.url, apiKey = "key-1")
        keyed.setUser(User("jlahey")) { "token-${asked.incrementAndGet()}" }
        router.answer = { Reply(200, EMPTY_PAGE) }

        keyed.sessions.query()
        keyed.sessions.query()

        assertEquals(listOf("Bearer token-1", "Bearer token-1"), router.requests.map { it.header("Authorization") })
        assertEquals(listOf("key-1"), router.requests.first().query["api_key"])
        assertNull(router.requests.first().header("X-Api-Key"))
        assertNull(router.requests.first().header("Stream-Auth-Type"))
        assertEquals(Backend.CLIENT, router.requests.first().header("X-Stream-Client"))
        assertEquals("stream-agents-kotlin/${SDK_VERSION}", router.requests.first().header("User-Agent"))
        assertNull(router.requests.first().header("X-Customer-Id"))
        keyed.close()
    }

    @Test
    fun `an expired token is asked for again and the request retried once`() = runTest {
        val asked = AtomicInteger()
        val keyed = StreamAgents(url = router.url, apiKey = "key-1")
        keyed.setUser(User("jlahey")) { "token-${asked.incrementAndGet()}" }
        router.answer = {
            if (it.header("Authorization") == "Bearer token-1") Reply(401, envelope("authentication", "unauthenticated", "expired"))
            else Reply(200, EMPTY_PAGE)
        }

        keyed.sessions.query()

        assertEquals(listOf("Bearer token-1", "Bearer token-2"), router.requests.map { it.header("Authorization") })
        keyed.close()
    }

    /**
     * Another user set after the refusal was checked, as the retry is about to go out, with their
     * token already held: the retry is not sent, and the provider of the user signed out is not
     * asked again, which for a guest with a store would renew the guest who left.
     */
    @Test
    fun `a request refused as another user signs in before its retry is not retried`() = runTest {
        val keyed = StreamAgents(url = router.url, apiKey = "key-1")
        val adaAsked = AtomicInteger()
        keyed.setUser(User("ada")) { adaAsked.incrementAndGet(); "ada" }
        router.answer = {
            if (it.header("Authorization") == "Bearer ada" && router.requests.size == 1) {
                Reply(401, envelope("authentication", "unauthenticated", "expired"))
            } else {
                Reply(200, EMPTY_PAGE)
            }
        }

        val refused = assertFailsWith<AgentsException.Http> {
            keyed.backend.send<Unit>(HttpMethod.Get, listOf("v1", "agents", "sessions"), null, leaving = { sending ->
                if (!sending) {
                    keyed.setUser(User("bob")) { "bob" }
                    runBlocking { keyed.backend.headers() }
                }
            })
        }

        assertEquals(401, refused.status)
        assertEquals(1, adaAsked.get())
        assertEquals(listOf("Bearer ada"), router.requests.map { it.header("Authorization") })
        keyed.close()
    }

    @Test
    fun `a request refused after another user signed in is not sent again as them`() = runTest {
        val keyed = StreamAgents(url = router.url, apiKey = "key-1")
        keyed.setUser(User("ada")) { "ada" }
        router.answer = {
            // Bob signs in while Ada's request is being refused.
            keyed.setUser(User("bob")) { "bob" }
            Reply(401, envelope("authentication", "unauthenticated", "expired"))
        }

        val refused = assertFailsWith<AgentsException.Http> { keyed.sessions.query() }

        assertEquals(401, refused.status)
        assertEquals(listOf("Bearer ada"), router.requests.map { it.header("Authorization") })
        keyed.close()
    }

    @Test
    fun `a request refused while its user is set again with a new token is retried with it`() = runTest {
        val keyed = StreamAgents(url = router.url, apiKey = "key-1")
        keyed.setUser(User("ada")) { "first" }
        router.answer = {
            if (it.header("Authorization") == "Bearer first") {
                keyed.setUser(User("ada")) { "second" }
                Reply(401, envelope("authentication", "unauthenticated", "expired"))
            } else {
                Reply(200, EMPTY_PAGE)
            }
        }

        keyed.sessions.query()

        assertEquals(listOf("Bearer first", "Bearer second"), router.requests.map { it.header("Authorization") })
        keyed.close()
    }

    @Test
    fun `an api key with nobody to act for is refused before any request`() = runTest {
        val keyed = StreamAgents(url = router.url, apiKey = "key-1")

        assertFailsWith<AgentsException.Configuration> { keyed.sessions.query() }
        assertTrue(router.requests.isEmpty())
        keyed.close()
    }

    @Test
    fun `a device signed out acts for nobody`() = runTest {
        val keyed = StreamAgents(url = router.url, apiKey = "key-1")
        keyed.setUser(User("u1"), "token-1")

        keyed.clearUser()

        assertNull(keyed.backend.user)
        assertFailsWith<AgentsException.Configuration> { keyed.sessions.query() }
        assertTrue(router.requests.isEmpty())
        keyed.close()
    }

    @Test
    fun `a session request carries what was set and nothing the schema defaults`() = runTest {
        router.answer = { Reply(201, sessionJson()) }

        val session = agents.agent("docs").sessions.create(
            SessionOptions(
                id = "order-1042",
                title = "Billing",
                projectId = "Health",
                incognito = false,
                custom = buildJsonObject { put("tenant", "acme") },
                returnUrl = "com.example.app:/connected",
                watch = false,
            ),
        ).session

        val body = Json.parseToJsonElement(router.requests.single().body).jsonObject
        assertEquals(
            setOf(
                "id", "agent", "title", "project_id", "incognito", "custom", "return_url",
            ),
            body.keys,
        )
        assertEquals(JsonPrimitive("com.example.app:/connected"), body["return_url"])
        assertEquals(JsonPrimitive("order-1042"), body["id"])
        assertEquals(JsonPrimitive("docs"), body["agent"])
        assertEquals("s1", session.id)
        assertEquals("Billing", session.title)
        assertEquals("Health", session.projectId)
        assertEquals(Session.Modality.Text, session.modality)
        assertEquals(Instant.parse("2026-09-24T04:03:19.979138Z"), session.createdAt)
    }

    @Test
    fun `a session's tool timeout is sent in milliseconds, and nothing when it is not set`() = runTest {
        router.answer = { Reply(201, sessionJson()) }

        agents.sessions.create(SessionOptions(toolTimeout = 10.minutes, timezone = null, watch = false))
        agents.sessions.create(SessionOptions(toolTimeout = Duration.INFINITE, timezone = null, watch = false))
        agents.sessions.create(SessionOptions(timezone = null, watch = false))

        val (set, endless, unset) = router.requests.map { it.body }
        assertEquals("""{"tool_timeout_ms":600000}""", set)
        // The spec's field is an Int: the longest one holds, for the router to judge, never one wrapped round.
        assertEquals("""{"tool_timeout_ms":${Int.MAX_VALUE}}""", endless)
        assertEquals("{}", unset)
    }

    @Test
    fun `a session is in the device's zone unless it names its own`() = runTest {
        router.answer = { Reply(201, sessionJson()) }
        deviceZoneId = { "Asia/Kolkata" }

        agents.sessions.create(SessionOptions(watch = false))
        agents.agent("docs").sessions.create(SessionOptions(title = "Billing", watch = false))
        agents.sessions.create(SessionOptions(timezone = "Europe/Skopje", watch = false))

        val (device, agent, named) = router.requests.map { Json.parseToJsonElement(it.body).jsonObject }
        assertEquals("""{"timezone":"Asia/Kolkata"}""", device.toString())
        assertEquals(JsonPrimitive("Asia/Kolkata"), agent["timezone"])
        assertEquals(JsonPrimitive("Europe/Skopje"), named["timezone"])
    }

    @Test
    fun `a session that asks for no zone sends none, whatever the device is in`() = runTest {
        router.answer = { Reply(201, sessionJson()) }
        deviceZoneId = { "Asia/Kolkata" }

        agents.sessions.create(SessionOptions(timezone = null, watch = false))
        agents.sessions.create(SessionOptions(timezone = "", watch = false))

        assertEquals(listOf("{}", "{}"), router.requests.map { it.body })
    }

    @Test
    fun `a device set to a bare offset sends no zone, but one the app names is sent as it is`() = runTest {
        router.answer = { Reply(201, sessionJson()) }
        deviceZoneId = { "GMT+05:30" }

        agents.sessions.create(SessionOptions(watch = false))
        // The router is the one that knows which zones it knows, so what the app names is its to refuse.
        agents.sessions.create(SessionOptions(timezone = "GMT+05:30", watch = false))

        val (device, named) = router.requests.map { it.body }
        assertEquals("{}", device)
        assertEquals("""{"timezone":"GMT+05:30"}""", named)
    }

    @Test
    fun `only a device zone named the IANA way is taken`() {
        val taken = listOf<String?>("Europe/Skopje", "America/Argentina/Buenos_Aires", "Etc/GMT-5", "UTC", "GMT")
        val left = listOf<String?>("GMT+05:30", "GMT-08:00", "EST", "Local", "", null)

        for (id in taken + left) {
            deviceZoneId = { id }
            assertEquals(id.takeIf { it in taken }, SessionOptions().timezone, "the device in $id")
        }
    }

    @Test
    fun `memory is the signed-in user's, narrowed by the labels asked for`() = runTest {
        router.answer = { Reply(201, sessionJson()) }
        agents.setUser(User("jlahey"), "unused")

        agents.sessions.create(
            SessionOptions(memory = SessionOptions.Memory(filter = mapOf("topic" to "billing"), appId = "web"), watch = false),
        )
        agents.sessions.create(SessionOptions(memory = SessionOptions.Memory(), incognito = true, watch = false))

        val (narrowed, incognito) = router.requests.map { Json.parseToJsonElement(it.body).jsonObject }
        assertEquals("""{"enabled":true,"app_id":"web","filter":{"topic":"billing"}}""", narrowed["memory"].toString())
        // The router keeps nothing of an incognito session, so the two are sent as asked and it decides.
        assertEquals(setOf("incognito", "memory"), incognito.keys)
        assertEquals("""{"enabled":true}""", incognito["memory"].toString())
    }

    @Test
    fun `a session without memory sends none, whoever is signed in`() = runTest {
        router.answer = { Reply(201, sessionJson()) }
        agents.setUser(User("jlahey"), "unused")

        agents.sessions.create(SessionOptions(watch = false))

        assertEquals("{}", router.requests.single().body)
    }

    @Test
    fun `a session that shows no UI says so, and one that says nothing leaves it to the config`() = runTest {
        router.answer = { Reply(201, sessionJson()) }

        agents.sessions.create(SessionOptions(ui = false))
        agents.sessions.create(SessionOptions(ui = true))
        agents.sessions.create()

        assertEquals(listOf("""{"ui":false}""", """{"ui":true}""", "{}"), router.requests.map { it.body })
    }

    @Test
    fun `a state or modality the router added later keeps its name and is none of the known ones`() = runTest {
        router.answer = { Reply(200, sessionJson(state = "archived", modality = "telepathy")) }

        val session = agents.sessions.get("s1")

        assertEquals("archived", session.state.wire)
        assertNotEquals(Session.State.Live, session.state)
        assertNotEquals(Session.State.Ended, session.state)
        assertEquals("telepathy", session.modality.wire)
        assertEquals(Session.Modality("telepathy"), session.modality)
    }

    @Test
    fun `a session found by a query keeps a state the router added later`() = runTest {
        router.answer = { Reply(200, pageJson(listOf(sessionJson(state = "archived", modality = "screen")))) }

        val found = agents.sessions.query().items.single()

        assertEquals(Session.State("archived"), found.state)
        assertEquals(Session.Modality("screen"), found.modality)
    }

    @Test
    fun `a voice session asks to start voice and is on its own call`() = runTest {
        router.answer = { Reply(201, sessionJson(callId = "s1")) }

        val session = agents.sessions.create(SessionOptions(configId = "cfg-1", startVoice = true, watch = false)).session

        val body = Json.parseToJsonElement(router.requests.single().body).jsonObject
        assertEquals(setOf("config_id", "start_voice"), body.keys)
        assertEquals(JsonPrimitive(true), body["start_voice"])
        assertEquals("s1", session.callId)
    }

    @Test
    fun `starting and stopping voice moves a session onto its call and off it`() = runTest {
        router.answer = { Reply(200, sessionJson(callId = if (it.method == "POST") "s1" else "")) }

        val started = agents.sessions.startVoice("s1")
        val stopped = agents.sessions.stopVoice("s1")

        assertEquals(
            listOf("POST /v1/agents/sessions/s1/voice", "DELETE /v1/agents/sessions/s1/voice"),
            router.requests.map { "${it.method} ${it.path}" },
        )
        assertEquals("s1", started.callId)
        assertEquals("", stopped.callId)
    }

    @Test
    fun `listing an agent's sessions with no filter sends just the agent`() = runTest {
        router.answer = { Reply(200, pageJson(listOf(sessionJson(state = "ended", modality = "voice")), next = "c2")) }

        val found = agents.agent("docs").sessions.query()
        agents.sessions.query()

        val arrived = router.requests.first()
        assertEquals("POST /v1/agents/sessions/query", "${arrived.method} ${arrived.path}")
        assertEquals("""{"filter":{"agent":{"${'$'}eq":"docs"}}}""", arrived.body)
        assertEquals("""{"filter":{}}""", router.requests.last().body)
        assertEquals(Session.State.Ended, found.items.single().state)
        assertEquals(Session.Modality.Voice, found.items.single().modality)
        assertTrue(found.hasMore)
        assertEquals("c2", found.nextCursor)
    }

    @Test
    fun `a project filter is sent beside the agent, as one project or as one of several`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }
        val sessions = agents.agent("docs").sessions

        sessions.query(filter = SessionFilter.ProjectId(eq = "a"))
        sessions.query(filter = SessionFilter.ProjectIdIn(listOf("a", "b")))

        val (one, several) = router.requests.map { it.body }
        assertEquals("""{"filter":{"agent":{"${'$'}eq":"docs"},"project_id":{"${'$'}eq":"a"}}}""", one)
        assertEquals("""{"filter":{"agent":{"${'$'}eq":"docs"},"project_id":{"${'$'}in":["a","b"]}}}""", several)
    }

    @Test
    fun `an or of two projects, and a nested and, are sent as they are with the agent beside them`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }
        val sessions = agents.agent("docs").sessions
        val either = SessionFilter.Or(SessionFilter.ProjectId("a"), SessionFilter.ProjectId("b"))

        sessions.query(filter = either)
        sessions.query(filter = SessionFilter.And(either, SessionFilter.ProjectIdIn(listOf("a", "c"))))

        val (or, nested) = router.requests.map { it.body }
        assertEquals(
            """{"filter":{"${'$'}or":[{"project_id":{"${'$'}eq":"a"}},{"project_id":{"${'$'}eq":"b"}}],"agent":{"${'$'}eq":"docs"}}}""",
            or,
        )
        assertEquals(
            """{"filter":{"${'$'}and":[{"${'$'}or":[{"project_id":{"${'$'}eq":"a"}},{"project_id":{"${'$'}eq":"b"}}]},""" +
                """{"project_id":{"${'$'}in":["a","c"]}}],"agent":{"${'$'}eq":"docs"}}}""",
            nested,
        )
    }

    @Test
    fun `an agent's sessions are that agent's whatever the filter names, and any agent's from the top`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }

        agents.agent("docs").sessions.query(filter = SessionFilter.Agent("billing"))
        agents.sessions.query(filter = SessionFilter.Agent("billing"))

        val (scoped, open) = router.requests.map { it.body }
        assertEquals("""{"filter":{"agent":{"${'$'}eq":"docs"}}}""", scoped)
        assertEquals("""{"filter":{"agent":{"${'$'}eq":"billing"}}}""", open)
    }

    @Test
    fun `a filter serialises to the wire's own keys`() {
        val filter = SessionFilter.And(
            SessionFilter.Or(SessionFilter.ProjectId("a"), SessionFilter.ProjectIdIn(listOf("b", "c"))),
            SessionFilter.Agent("billing"),
        )

        assertEquals(
            """{"${'$'}and":[{"${'$'}or":[{"project_id":{"${'$'}eq":"a"}},{"project_id":{"${'$'}in":["b","c"]}}]},{"agent":{"${'$'}eq":"billing"}}]}""",
            filter.toJson().toString(),
        )
    }

    @Test
    fun `each sort sends its field and direction, and no sort sends none`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }
        val sessions = agents.sessions

        sessions.query(sort = listOf(SessionSort(SessionSortField.LastMessageAt)))
        sessions.query(sort = listOf(SessionSort(SessionSortField.LastMessageAt, direction = 1)))
        sessions.query(sort = listOf(SessionSort(SessionSortField.Pinned)))
        sessions.query(sort = listOf(SessionSort(SessionSortField.Pinned), SessionSort(SessionSortField.LastMessageAt, 1)))

        assertEquals(
            listOf(
                """{"filter":{},"sort":[{"field":"last_message_at","direction":-1}]}""",
                """{"filter":{},"sort":[{"field":"last_message_at","direction":1}]}""",
                """{"filter":{},"sort":[{"field":"pinned","direction":-1}]}""",
                """{"filter":{},"sort":[{"field":"pinned","direction":-1},{"field":"last_message_at","direction":1}]}""",
            ),
            router.requests.map { it.body },
        )
        assertFailsWith<AgentsException.Configuration> {
            sessions.query(sort = listOf(SessionSort(SessionSortField.LastMessageAt, direction = 0)))
        }
    }

    @Test
    fun `the next page is asked for with the cursor of the one before`() = runTest {
        router.answer = { Reply(200, pageJson(listOf(sessionJson()), next = "c2")) }
        val sessions = agents.agent("docs").sessions
        val filter = SessionFilter.ProjectId("a")

        val first = sessions.query(filter = filter, limit = 20)
        sessions.query(filter = filter, limit = 20, cursor = first.nextCursor)

        val (opening, following) = router.requests.map { it.body }
        assertEquals("""{"filter":{"agent":{"${'$'}eq":"docs"},"project_id":{"${'$'}eq":"a"}},"limit":20}""", opening)
        assertEquals(
            """{"cursor":"c2","filter":{"agent":{"${'$'}eq":"docs"},"project_id":{"${'$'}eq":"a"}},"limit":20}""",
            following,
        )
    }

    @Test
    fun `searching sends the words, and an empty box falls through to the list`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }

        val found = agents.sessions.search("billing \"q3\"")
        agents.sessions.search("")

        assertEquals("/v1/agents/sessions/query", router.requests[0].path)
        assertEquals("""{"filter":{"text":{"${'$'}q":"billing \"q3\""}}}""", router.requests[0].body)
        assertEquals("""{"filter":{}}""", router.requests[1].body)
        assertFalse(found.hasMore)
        assertNull(found.nextCursor)
    }

    @Test
    fun `a search within a project sets the words beside the filter, and pages`() = runTest {
        router.answer = { Reply(200, EMPTY_PAGE) }
        val sessions = agents.agent("docs").sessions

        sessions.search("billing", filter = SessionFilter.ProjectId("a"))
        sessions.search("billing", filter = SessionFilter.Or(SessionFilter.ProjectId("a"), SessionFilter.ProjectId("b")), limit = 10, cursor = "c1")

        val (within, paged) = router.requests.map { it.body }
        assertEquals(
            """{"filter":{"agent":{"${'$'}eq":"docs"},"project_id":{"${'$'}eq":"a"},"text":{"${'$'}q":"billing"}}}""",
            within,
        )
        assertEquals(
            """{"cursor":"c1","filter":{"${'$'}or":[{"project_id":{"${'$'}eq":"a"}},{"project_id":{"${'$'}eq":"b"}}],""" +
                """"agent":{"${'$'}eq":"docs"},"text":{"${'$'}q":"billing"}},"limit":10}""",
            paged,
        )
    }

    @Test
    fun `pinning and unpinning send only the pin, and a pinned session says when`() = runTest {
        val pinned = sessionJson().dropLast(1) + ""","pinned_at":"2026-11-10T09:00:00Z"}"""
        router.answer = { if (it.body.contains("true")) Reply(200, pinned) else Reply(200, sessionJson()) }

        val held = agents.sessions.pin("s1")
        val released = agents.sessions.unpin("s1")
        agents.sessions.update("s1", title = "Billing", pinned = true)

        val (pin, unpin, both) = router.requests
        assertEquals("PATCH /v1/agents/sessions/s1", "${pin.method} ${pin.path}")
        assertEquals("""{"pinned":true}""", pin.body)
        assertEquals("PATCH /v1/agents/sessions/s1", "${unpin.method} ${unpin.path}")
        assertEquals("""{"pinned":false}""", unpin.body)
        assertEquals("""{"pinned":true,"title":"Billing"}""", both.body)
        assertEquals(Instant.parse("2026-11-10T09:00:00Z"), held.pinnedAt)
        assertNull(released.pinnedAt)
    }

    @Test
    fun `a page of sessions carries which are pinned`() = runTest {
        val pinned = sessionJson(id = "s2").dropLast(1) + ""","pinned_at":"2026-11-10T09:00:00Z"}"""
        router.answer = { Reply(200, pageJson(listOf(pinned, sessionJson()))) }

        val found = agents.sessions.query(sort = listOf(SessionSort(SessionSortField.Pinned)))

        assertEquals(listOf(Instant.parse("2026-11-10T09:00:00Z"), null), found.items.map { it.pinnedAt })
    }

    @Test
    fun `an id is a path segment, however it is spelled`() = runTest {
        router.answer = { Reply(200, sessionJson()) }

        agents.sessions.get("a/b c")

        assertEquals("/v1/agents/sessions/a%2Fb%20c", router.requests.single().path)
    }

    @Test
    fun `an id that is a dot segment or empty is refused, since it would name another path`() = runTest {
        router.answer = { Reply(200, sessionJson()) }

        for (id in listOf(".", "..", "")) {
            assertFailsWith<AgentsException.Configuration> { agents.sessions.get(id) }
            assertFailsWith<AgentsException.Configuration> { agents.sessions.delete(id) }
            assertFailsWith<AgentsException.Configuration> { agents.sessions.responses(id).rewind("r1") }
            assertFailsWith<AgentsException.Configuration> { agents.scheduledTasks.pause(id) }
        }
        assertEquals(emptyList(), router.requests.map { "${it.method} ${it.path}" })
    }

    @Test
    fun `stopping, deleting, rewinding and forking are the requests the router takes`() = runTest {
        router.answer = { arrived ->
            when {
                arrived.path.endsWith("/fork") -> Reply(201, sessionJson(id = "s2"))
                else -> Reply(204)
            }
        }

        agents.sessions.responses("s1").rewind("r1")
        val fork = agents.sessions.fork("s1", ForkOptions(responseId = "r1", projectId = "Health"))
        agents.sessions.close("s2")
        agents.sessions.delete("s2")

        val (rewind, forked, stopped, deleted) = router.requests
        assertEquals("POST /v1/agents/sessions/s1/rewind", "${rewind.method} ${rewind.path}")
        assertEquals("""{"response_id":"r1"}""", rewind.body)
        assertEquals("POST /v1/agents/sessions/s1/fork", "${forked.method} ${forked.path}")
        assertEquals("""{"project_id":"Health","response_id":"r1"}""", forked.body)
        assertEquals("POST /v1/agents/sessions/s2/stop", "${stopped.method} ${stopped.path}")
        assertEquals("DELETE /v1/agents/sessions/s2", "${deleted.method} ${deleted.path}")
        assertEquals("s2", fork.id)
    }

    @Test
    fun `an update sends only what changes and returns the session as it now is`() = runTest {
        router.answer = { Reply(200, sessionJson(state = "ended")) }

        val updated = agents.sessions.update("s1", title = "Billing", custom = buildJsonObject {})

        val arrived = router.requests.single()
        assertEquals("PATCH /v1/agents/sessions/s1", "${arrived.method} ${arrived.path}")
        assertEquals("""{"custom":{},"title":"Billing"}""", arrived.body)
        assertEquals("Billing", updated.title)
        assertEquals(Session.State.Ended, updated.state)
    }

    @Test
    fun `a fork without history says so, and only then`() = runTest {
        router.answer = { Reply(201, sessionJson(id = "s2")) }

        agents.sessions.fork("s1", ForkOptions(withoutHistory = true, title = "again"))

        assertEquals("""{"messages":false,"title":"again"}""", router.requests.single().body)
    }

    @Test
    fun `a persistent conversation refused a rewind reports what the router said`() = runTest {
        router.answer = {
            Reply(400, envelope("invalid_request", "invalid_request", "a persistent conversation cannot be rewound; fork it at the response instead"))
        }

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.responses("s1").rewind("r1") }

        assertEquals(400, refused.status)
        assertTrue(refused.reason.contains("fork it"))
    }

    @Test
    fun `text filter and relevance sort serialize as the router expects`() = runTest {
        router.answer = { Reply(200, """{"items":[],"has_more":false}""") }

        agents.sessions.query(
            filter = SessionFilter.Text("refund"),
            sort = listOf(SessionSort(SessionSortField.Relevance)),
        )

        val arrived = router.requests.single()
        assertEquals("POST /v1/agents/sessions/query", "${arrived.method} ${arrived.path}")
        assertEquals(
            """{"filter":{"text":{"${'$'}q":"refund"}},"sort":[{"field":"relevance","direction":-1}]}""",
            arrived.body,
        )
    }

    @Test
    fun `branching operations regenerate, edit, siblings, branch and activate match the router wire contract`() = runTest {
        router.answer = { request ->
            when {
                request.method == "POST" && request.path == "/v1/agents/sessions/s1/responses" -> Reply(
                    201,
                    """{"id":"r2","session_id":"s1","status":"running","created_at":"2026-04-01T12:00:00Z","branch":{"of":"reply","index":2,"count":2},"rewound_to":{"message_id":"m-q1","inclusive":false}}""",
                )
                request.method == "GET" && request.path == "/v1/agents/sessions/s1/responses/r2/siblings" -> Reply(
                    200,
                    """{"items":[{"id":"r1","index":1,"active":false,"said":"Hi","created_at":"2026-04-01T11:59:00Z"},{"id":"r2","index":2,"active":true,"said":"Hi","created_at":"2026-04-01T12:00:00Z"}],"has_more":true,"next_cursor":"c2"}""",
                )
                request.method == "GET" && request.path == "/v1/agents/sessions/s1/responses/r1/branch" -> Reply(
                    200,
                    """{"active":false,"has_more":false,"items":[{"id":"m1","user_id":"agent-1","role":"assistant","text":"First answer","attachments":[],"custom":{"support_branch":{"index":1,"count":2}},"created_at":"2026-04-01T11:59:05Z"}]}""",
                )
                request.method == "POST" && request.path == "/v1/agents/sessions/s1/responses/r1/activate" -> Reply(
                    200,
                    """{"leaf_response_id":"r1","resent":2,"already_active":false,"rewound_to":{"message_id":"m-q1","inclusive":true}}""",
                )
                else -> Reply(404, envelope("not_found", "not_found", "unexpected ${request.method} ${request.path}"))
            }
        }

        val responses = agents.sessions.responses("s1")
        val regenerated = responses.regenerate("r1", maxOutputTokens = 256, reasoningEffort = "high")
        assertEquals("r2", regenerated.id)
        assertEquals(ResponseBranch(ResponseBranch.Of.Reply, index = 2, count = 2), regenerated.branch)
        assertEquals(RewoundTo(messageId = "m-q1", inclusive = false), regenerated.rewoundTo)

        val edited = responses.edit("r1", text = "Better question", reasoningEffort = "medium")
        assertEquals("r2", edited.id)

        val siblings = responses.siblings(edited, of = ResponseBranch.Of.Question, limit = 10, cursor = "c1")
        assertEquals(2, siblings.items.size)
        assertEquals("r1", siblings.items[0].id)
        assertEquals(true, siblings.items[1].active)
        assertEquals("c2", siblings.nextCursor)

        val branch = responses.branch("r1", limit = 20)
        assertFalse(branch.active)
        assertEquals("First answer", branch.items.single().text)
        assertEquals("assistant", branch.items.single().role)

        val activated = responses.activate("r1")
        assertEquals("r1", activated.leafResponseId)
        assertEquals(2, activated.resent)
        assertFalse(activated.alreadyActive)
        assertEquals(RewoundTo("m-q1", inclusive = true), activated.rewoundTo)

        val (regenReq, editReq, siblingsReq, branchReq, activateReq) = router.requests
        val regenBody = Json.parseToJsonElement(regenReq.body).jsonObject
        assertEquals("", regenBody["text"]?.jsonPrimitive?.content)
        assertEquals("r1", regenBody["replaces"]?.jsonPrimitive?.content)
        assertEquals("high", regenBody["reasoning_effort"]?.jsonPrimitive?.content)
        assertTrue(!regenBody["request_id"]?.jsonPrimitive?.content.isNullOrEmpty())

        val editBody = Json.parseToJsonElement(editReq.body).jsonObject
        assertEquals("Better question", editBody["text"]?.jsonPrimitive?.content)
        assertEquals("r1", editBody["replaces"]?.jsonPrimitive?.content)
        assertEquals("medium", editBody["reasoning_effort"]?.jsonPrimitive?.content)

        assertEquals(mapOf("of" to listOf("question"), "limit" to listOf("10"), "cursor" to listOf("c1")), siblingsReq.query)
        assertEquals(mapOf("limit" to listOf("20")), branchReq.query)
        assertEquals("POST /v1/agents/sessions/s1/responses/r1/activate", "${activateReq.method} ${activateReq.path}")

        assertFailsWith<AgentsException.Configuration> { responses.regenerate("") }
        assertFailsWith<AgentsException.Configuration> { responses.edit("", "hi") }
        assertFailsWith<AgentsException.Configuration> { responses.edit("r1", "") }
        assertFailsWith<AgentsException.Configuration> { responses.siblings("") }
        assertFailsWith<AgentsException.Configuration> { responses.branch("") }
        assertFailsWith<AgentsException.Configuration> { responses.activate("") }
    }

    @Test
    fun `a device that has used up its day is told when it can ask again`() = runTest {
        router.answer = { Reply(429, envelope("rate_limited", "rate_limited", "daily limit"), mapOf("Retry-After" to "3600")) }

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.responses("s1").create("hi") }

        assertEquals(3600L, refused.retryAfterSeconds)
    }

    @Test
    fun `a server-side path refused is recognisable as one`() = runTest {
        router.answer = { Reply(403, envelope("permission", "server_side_only", "server-side only")) }

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.get("s1") }

        assertTrue(refused.isServerSideOnly)
        assertEquals("server_side_only", refused.code)
    }

    @Test
    fun `a 403 for any other reason than a server-side path is not one`() = runTest {
        for (code in listOf("account_suspended", "telephony_suspended", "forbidden")) {
            router.answer = { Reply(403, envelope("permission", code, "refused")) }

            val refused = assertFailsWith<AgentsException.Http> { agents.sessions.get("s1") }

            assertFalse(refused.isServerSideOnly, code)
        }
    }

    @Test
    fun `a refusal carries what the router said and the request id to quote`() = runTest {
        router.answer = {
            Reply(404, envelope("not_found", "not_found", "no session s1"), mapOf("X-Request-Id" to "req-1"))
        }

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.get("s1") }

        assertEquals(404, refused.status)
        assertEquals("not_found", refused.type)
        assertEquals("not_found", refused.code)
        assertEquals("no session s1", refused.reason)
        assertEquals("https://getstream.io/agents/docs/api/errors/#not_found", refused.docUrl)
        assertEquals("req-1", refused.requestId)
        assertTrue(refused.message.orEmpty().contains("req-1"))
    }

    @Test
    fun `a type or code the SDK never heard of is kept as it came`() = runTest {
        router.answer = { Reply(402, envelope("payment_required", "credits_exhausted", "top up")) }

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.query() }

        assertEquals("payment_required", refused.type)
        assertEquals("credits_exhausted", refused.code)
        assertEquals("top up", refused.reason)
    }

    @Test
    fun `a proxy's page in place of the router's error is the reason, with no type or code`() = runTest {
        router.answer = { Reply(502, "<html>bad gateway</html>\n", mapOf("X-Request-Id" to "req-2")) }

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.query() }

        assertEquals(502, refused.status)
        assertEquals("<html>bad gateway</html>", refused.reason)
        assertNull(refused.type)
        assertNull(refused.code)
        assertNull(refused.docUrl)
        assertEquals("req-2", refused.requestId)
    }

    @Test
    fun `an older router's error string and an empty body are reported as they came`() = runTest {
        router.answer = { if (it.path.endsWith("/s1")) Reply(400, """{"error":"bad id"}""") else Reply(503) }

        val old = assertFailsWith<AgentsException.Http> { agents.sessions.get("s1") }
        val empty = assertFailsWith<AgentsException.Http> { agents.sessions.query() }

        assertEquals("""{"error":"bad id"}""", old.reason)
        assertNull(old.type)
        assertNull(old.code)
        assertEquals("Service Unavailable", empty.reason)
        assertNull(empty.type)
        assertNull(empty.requestId)
    }

    @Test
    fun `an error body that is not json is still reported, cut short`() = runTest {
        router.answer = { Reply(500, "store: query sessions: " + "x".repeat(2000)) }

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.query() }

        assertTrue(refused.reason.startsWith("store: query sessions"))
        assertEquals(512, refused.reason.length)
    }

    @Test
    fun `a router that is not there is a transport failure, not a status`() = runTest {
        val nowhere = StreamAgents(url = "http://127.0.0.1:1", customerId = "acme")

        assertFailsWith<AgentsException.Transport> { nowhere.sessions.query() }
        nowhere.close()
    }

    @Test
    fun `an answer that is not what the spec says is unreadable`() = runTest {
        router.answer = { Reply(200, """{"not":"a list"}""") }

        assertFailsWith<AgentsException.Unreadable> { agents.sessions.query() }
    }

    @Test
    fun `asking something returns a handle on the turn it starts`() = runTest {
        router.answer = { Reply(202, responseJson("r1", status = "running")) }

        val response = agents.sessions.responses("s1").create("What changed?", listOf(ImageSource("data:image/png;base64,AAAA")))

        val body = Json.parseToJsonElement(router.requests.single().body).jsonObject
        assertEquals(setOf("text", "images", "request_id"), body.keys)
        assertEquals("""[{"url":"data:image/png;base64,AAAA"}]""", body["images"].toString())
        assertEquals(AgentResponse.Status.Running, response.status)
        assertEquals("r1", response.id)
    }

    @Test
    fun `a status or kind the router added later keeps its name rather than crashing`() = runTest {
        router.answer = { arrived ->
            if (arrived.path.endsWith("/items")) Reply(200, pageJson(listOf(itemJson("r1", 0, kind = "pondered"))))
            else Reply(200, pageJson(listOf(responseJson("r1", status = "paused"), responseJson("r2", status = "refused"))))
        }

        val responses = agents.sessions.responses("s1")
        val listed = responses.list().items

        assertEquals("paused", listed[0].status.wire)
        assertEquals(AgentResponse.Status("paused"), listed[0].status)
        assertEquals(AgentResponse.Status.Refused, listed[1].status)
        assertEquals("pondered", responses.items().items.single().kind.wire)
    }

    @Test
    fun `listing turns pages by cursor`() = runTest {
        router.answer = { Reply(200, pageJson(listOf(responseJson("r2")), next = "c3")) }

        val page = agents.sessions.responses("s1").list(limit = 1, cursor = "c2")

        assertEquals(mapOf("limit" to listOf("1"), "cursor" to listOf("c2")), router.requests.single().query)
        assertEquals("r2", page.items.single().id)
        assertEquals("c3", page.nextCursor)
    }

    @Test
    fun `unwinding follows the cursor until there is no more`() = runTest {
        router.answer = { arrived ->
            if (arrived.query["cursor"] == null) Reply(200, pageJson((0 until 200).map { itemJson("r1", it) }, next = "c1"))
            else Reply(200, pageJson((200 until 203).map { itemJson("r1", it) }))
        }

        val items = agents.sessions.responses("s1").unwind(responseId = "r1").toList()

        assertEquals(203, items.size)
        assertEquals((0 until 203).toList(), items.map { it.ordinal })
        assertEquals(listOf(null, listOf("c1")), router.requests.map { it.query["cursor"] })
        assertEquals(listOf("r1"), router.requests.first().query["response_id"])
    }

    @Test
    fun `a turn with no id has no items of its own to read`() = runTest {
        router.answer = { Reply(200, pageJson(listOf(itemJson("r1", 0), itemJson("r2", 0)))) }
        val responses = agents.sessions.responses("s1")

        val refused = assertFailsWith<AgentsException.Configuration> { responses.items(responseId = "") }
        assertTrue(refused.message.orEmpty().startsWith("the turn has no id"), refused.message)
        assertFailsWith<AgentsException.Configuration> { responses.unwind(responseId = "").toList() }
        assertTrue(router.requests.isEmpty(), "nothing is asked")

        assertEquals(listOf("r1", "r2"), responses.items().items.map { it.responseId })
    }

    @Test
    fun `search is one round trip under the config named`() = runTest {
        router.answer = {
            Reply(200, """{"provider":"exa","model":"exa-fast","answer":"Yes.","results":[{"url":"https://a","title":"A","score":0.5}]}""")
        }

        val found = agents.router(config = "healthcare").search("pricing")

        assertEquals("""{"query":"pricing","config_id":"healthcare"}""", router.requests.single().body)
        assertEquals("Yes.", found.answer)
        assertEquals(0.5, found.results.single().score)
    }

    @Test
    fun `a remembered guest is the same guest on the next launch`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        router.answer = { Reply(201, """{"id":"guest-1","token":"tok","name":"Guest","expires_at":"2999-01-01T00:00:00Z"}""") }

        val first = agents.guestUser(GuestOptions(name = "Guest"), store)
        val again = agents.guestUser(GuestOptions(name = "Guest"), store)

        assertEquals(first, again)
        assertEquals(1, router.requests.size)
        assertEquals("""{"name":"Guest"}""", router.requests.single().body)
    }

    @Test
    fun `a guest printed shows who they are, never their token`() = runTest {
        router.answer = { Reply(201, """{"id":"guest-1","token":"tok-guest-secret","name":"Ada","expires_at":"2999-01-01T00:00:00Z"}""") }

        val printed = agents.guestUser(GuestOptions(name = "Ada")).toString()

        assertFalse("tok-guest-secret" in printed, printed)
        assertTrue("guest-1" in printed && "Ada" in printed && "[redacted]" in printed, printed)
    }

    @Test
    fun `a minted guest has its refresh secret remembered`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        router.answer = { Reply(201, """{"id":"guest-1","token":"tok","refresh_secret":"s1"}""") }

        agents.guestUser(store = store)

        assertEquals("s1", Json.parseToJsonElement(store.read()!!).jsonObject["refresh_secret"]?.jsonPrimitive?.content)
    }

    @Test
    fun `a guest whose token expired comes back with their refresh secret`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"s1"}""")
        router.answer = { Reply(201, """{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}""") }

        val guest = agents.guestUser(store = store)

        assertEquals("""{"id":"guest-1","refresh_secret":"s1"}""", router.requests.single().body)
        assertEquals("new", guest.token)
        assertEquals("s2", Json.parseToJsonElement(store.read()!!).jsonObject["refresh_secret"]?.jsonPrimitive?.content)
    }

    @Test
    fun `a spent secret is answered with somebody new, who is remembered instead`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"spent"}""")
        router.answer = { Reply(201, """{"id":"guest-2","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s9"}""") }

        val guest = agents.guestUser(store = store)
        val again = agents.guestUser(store = store)

        assertEquals("guest-2", guest.id)
        assertEquals(guest, again)
        assertEquals(1, router.requests.size)
        val stored = Json.parseToJsonElement(store.read()!!).jsonObject
        assertEquals("guest-2", stored["id"]?.jsonPrimitive?.content)
        assertEquals("s9", stored["refresh_secret"]?.jsonPrimitive?.content)
    }

    @Test
    fun `a guest whose token is refused is renewed through their store and the request goes through`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}""")
        router.answer = {
            when {
                it.method == "POST" ->
                    Reply(201, """{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}""")
                // The router stops taking a guest token a day after it was minted.
                it.header("Authorization") == "Bearer old" -> Reply(401, envelope("authentication", "unauthenticated", "expired"))
                else -> Reply(200, sessionJson())
            }
        }
        val keyed = StreamAgents(url = router.url, apiKey = "key")
        keyed.setUser(keyed.guestUser(store = store))

        val session = keyed.sessions.get("s1")

        assertEquals("s1", session.id)
        val (refused, renewal, retried) = router.requests.toList()
        assertEquals("Bearer old", refused.header("Authorization"))
        assertEquals("/v1/agents/guests", renewal.path)
        assertNull(renewal.header("Stream-Auth-Type"))
        assertNull(renewal.header("Authorization"), "the expired token proves nothing")
        assertEquals("""{"id":"guest-1","refresh_secret":"s1"}""", renewal.body)
        assertEquals("Bearer new", retried.header("Authorization"))
        assertEquals("s2", Json.parseToJsonElement(store.read()!!).jsonObject["refresh_secret"]?.jsonPrimitive?.content)
        keyed.close()
    }

    @Test
    fun `two renewals at once spend the secret once`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"s1"}""")
        router.answer = {
            // Long enough for the second renewal to start before the first is answered.
            Thread.sleep(200)
            Reply(201, """{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}""")
        }

        val renewed = coroutineScope {
            listOf(async { agents.guestUser(store = store) }, async { agents.guestUser(store = store) }).awaitAll()
        }

        assertEquals(listOf("new", "new"), renewed.map { it.token })
        assertEquals(1, router.requests.size, "a secret works once")
    }

    @Test
    fun `two requests refused for one expired guest token renew the guest once`() = runBlocking {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}""")
        val minted = AtomicInteger()
        router.answer = {
            when {
                it.method == "POST" -> {
                    val n = minted.incrementAndGet()
                    Reply(201, """{"id":"guest-1","token":"new-$n","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s${n + 1}"}""")
                }
                it.header("Authorization") == "Bearer old" -> {
                    // Long enough for the second refusal to arrive after the first was renewed.
                    Thread.sleep(300)
                    Reply(401, envelope("authentication", "unauthenticated", "expired"))
                }
                else -> Reply(200, sessionJson())
            }
        }
        val keyed = StreamAgents(url = router.url, apiKey = "key")
        keyed.setUser(keyed.guestUser(store = store))

        listOf(
            async(Dispatchers.IO) { keyed.sessions.get("s1") },
            async(Dispatchers.IO) {
                Thread.sleep(100)
                keyed.sessions.get("s1")
            },
        ).awaitAll()

        assertEquals(1, minted.get(), "a refusal of a token already renewed spent another secret")
        keyed.close()
    }

    @Test
    fun `a guest set again after signing out is not renewed through the store they left`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}""")
        router.answer = {
            if (it.method == "POST") Reply(201, """{"id":"guest-1","token":"new","refresh_secret":"s2"}""")
            else Reply(401, envelope("authentication", "unauthenticated", "expired"))
        }
        val keyed = StreamAgents(url = router.url, apiKey = "key")
        val guest = keyed.guestUser(store = store)
        keyed.setUser(guest)

        keyed.backend.clearUser()
        keyed.setUser(guest)

        assertFailsWith<AgentsException.Http> { keyed.sessions.get("s1") }
        assertEquals(emptyList(), router.requests.filter { it.method == "POST" }.map { it.path })
        keyed.close()
    }

    @Test
    fun `a guest forgotten while their token is renewed stays forgotten`() = runBlocking {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}""")
        router.answer = {
            when {
                it.method == "POST" -> {
                    // Long enough for the person to sign out before the renewal is answered.
                    Thread.sleep(300)
                    Reply(201, """{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}""")
                }
                it.header("Authorization") == "Bearer old" -> Reply(401, envelope("authentication", "unauthenticated", "expired"))
                else -> Reply(200, sessionJson())
            }
        }
        val keyed = StreamAgents(url = router.url, apiKey = "key")
        keyed.setUser(keyed.guestUser(store = store))

        val request = async(Dispatchers.IO) { runCatching { keyed.sessions.get("s1") } }
        Thread.sleep(150)
        keyed.forgetGuest(store)
        val answered = request.await()

        assertNull(store.read(), "the renewal wrote the forgotten guest back")
        assertTrue(answered.isFailure, "the request went through as the guest signed out")
        assertEquals(emptyList(), router.requests.filter { it.header("Authorization") == "Bearer new" }.map { it.path })
        keyed.close()
    }

    @Test
    fun `signing out while a guest is renewed keeps the renewal but not the request`() = runBlocking {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}""")
        router.answer = {
            when {
                it.method == "POST" -> {
                    Thread.sleep(300)
                    Reply(201, """{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}""")
                }
                it.header("Authorization") == "Bearer old" -> Reply(401, envelope("authentication", "unauthenticated", "expired"))
                else -> Reply(200, sessionJson())
            }
        }
        val keyed = StreamAgents(url = router.url, apiKey = "key")
        keyed.setUser(keyed.guestUser(store = store))

        val request = async(Dispatchers.IO) { runCatching { keyed.sessions.get("s1") } }
        Thread.sleep(150)
        keyed.backend.clearUser()
        val answered = request.await()

        assertEquals("s2", Json.parseToJsonElement(store.read()!!).jsonObject["refresh_secret"]?.jsonPrimitive?.content)
        assertTrue(answered.isFailure, "the request went through as the guest signed out")
        keyed.close()
    }

    @Test
    fun `another user set while a guest is renewed does not leave the request waiting for good`() = runBlocking {
        val file = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        file.write("""{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}""")
        router.answer = {
            when {
                it.method == "POST" ->
                    Reply(201, """{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}""")
                it.header("Authorization") == "Bearer old" -> Reply(401, envelope("authentication", "unauthenticated", "expired"))
                else -> Reply(200, sessionJson())
            }
        }
        val keyed = StreamAgents(url = router.url, apiKey = "key")
        // Somebody else signs in at the moment the renewal reads the store: after the token was
        // asked for, holding its lock, and before the renewal is sent.
        val signIn = AtomicReference<(() -> Unit)?>(null)
        val store = object : GuestStore by file {
            override fun read(): String? {
                signIn.getAndSet(null)?.invoke()
                return file.read()
            }
        }
        keyed.setUser(keyed.guestUser(store = store))
        signIn.set { keyed.setUser(User("jane"), "jane-token") }

        // Before the fix the renewal asked for Jane's token, waiting on the lock it held.
        val failure = assertFailsWith<AgentsException.Configuration> { withTimeout(5.seconds) { keyed.sessions.get("s1") } }

        assertTrue("signed out" in failure.message.orEmpty(), failure.message)
        val renewal = router.requests.single { it.method == "POST" }
        assertNull(renewal.header("Stream-Auth-Type"))
        assertNull(renewal.header("Authorization"), "the guest's renewal went as somebody else")
        assertEquals("s2", Json.parseToJsonElement(file.read()!!).jsonObject["refresh_secret"]?.jsonPrimitive?.content)
        keyed.close()
    }

    @Test
    fun `a renewal answered with somebody new is not acted on`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"spent"}""")
        router.answer = {
            if (it.method == "POST") Reply(201, """{"id":"guest-2","token":"other","refresh_secret":"s9"}""")
            else Reply(401, envelope("authentication", "unauthenticated", "expired"))
        }
        val keyed = StreamAgents(url = router.url, apiKey = "key")
        keyed.setUser(keyed.guestUser(store = store))

        val refused = assertFailsWith<AgentsException.Configuration> { keyed.sessions.get("s1") }

        assertTrue("guest-2" in refused.message.orEmpty() && "setUser" in refused.message.orEmpty(), refused.message)
        assertEquals("guest-1", keyed.backend.user?.id)
        keyed.close()
    }

    @Test
    fun `an expired guest with no secret does not name an id it cannot prove`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("""{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z"}""")
        router.answer = { Reply(201, """{"id":"guest-2","token":"new"}""") }

        val guest = agents.guestUser(GuestOptions(name = "Guest"), store)

        assertEquals("""{"name":"Guest"}""", router.requests.single().body)
        assertEquals("guest-2", guest.id)
    }

    @Test
    fun `a device with only the app key asks for a guest anonymously`() = runTest {
        router.answer = { Reply(201, """{"id":"guest-1","token":"t"}""") }

        val guest = StreamAgents(url = router.url, apiKey = "key").use { it.guestUser() }

        assertEquals("guest-1", guest.id)
        val arrived = router.requests.single()
        assertNull(arrived.header("Stream-Auth-Type"))
        assertEquals(Backend.CLIENT, arrived.header("X-Stream-Client"))
        assertEquals("stream-agents-kotlin/${SDK_VERSION}", arrived.header("User-Agent"))
        assertNull(arrived.header("Authorization"))
        assertEquals(listOf("key"), arrived.query["api_key"])
    }

    @Test
    fun `a router admitting no anonymous callers says to mint the guest on the backend`() = runTest {
        for (status in listOf(401, 501)) {
            router.requests.clear()
            router.answer = {
                Reply(status, """{"code":2,"message":"anonymous access is not available on the acceleration api","StatusCode":$status}""")
            }

            val refused = StreamAgents(url = router.url, apiKey = "key").use {
                assertFailsWith<AgentsException.Configuration> { it.guestUser() }
            }

            assertTrue(refused.message.orEmpty().contains("setUser"), "status=$status: ${refused.message}")
            assertEquals(1, router.requests.size)
        }
    }

    @Test
    fun `not me mints somebody new, and a store holding rubbish is not fatal`() = runTest {
        val store = FileGuestStore(File(Files.createTempDirectory("guest").toFile(), "guest.json"))
        store.write("{truncated")
        router.answer = { Reply(201, """{"id":"guest-${router.requests.size}","token":"t"}""") }

        val first = agents.guestUser(store = store)
        val second = agents.guestUser(GuestOptions(fresh = true), store)

        assertEquals(2, router.requests.size)
        assertFalse(first.id == second.id)
        agents.forgetGuest(store)
        assertNull(store.read())
    }
}
