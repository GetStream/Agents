package io.getstream.agents.android.core

import io.ktor.client.request.header
import io.ktor.client.request.request
import io.ktor.client.request.setBody
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsText
import io.ktor.http.ContentType
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import io.ktor.http.content.OutgoingContent
import io.ktor.http.contentType
import io.ktor.http.isSuccess
import io.ktor.utils.io.ByteReadChannel
import java.io.IOException
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * The one JSON configuration, for requests and frames alike.
 *
 * `explicitNulls` off is what makes a field left unset stay off the wire, so the config or the
 * router decides it. The generated models carry no schema defaults (`generate.py` strips them),
 * so every field starts null and anything a caller set is sent, `false` included.
 */
internal val wire = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    encodeDefaults = true
}

/** How much of a body that is not the router's error is kept for the error it becomes. */
private const val MAX_ERROR_BODY = 512

/**
 * Sends one request and reads its answer.
 *
 * A request refused with a 401 is sent once more with a fresh token, because the likeliest
 * reason is that the one held expired, but only while the user it was sent for is still the one
 * set: its body was written for them, and sent again after another signed in it would act as
 * that one. A failure to reach the router is [AgentsException.Transport];
 * an answer is [AgentsException.Http], whatever it says. One sent [anonymously] carries only the
 * app's key: a 401 to it is the key refused, and a 501 a deployment that mints no guest for a
 * device, as Stream's hosted gateway does not yet.
 *
 * One sent [once] is never sent again by OkHttp itself, as a request otherwise is when its
 * connection drops before the answer: the router may have acted on it, and the answer to a copy
 * would be taken for its own. The drop is then [AgentsException.Transport].
 *
 * [leaving] hears `true` just before a request goes out, once its token is in hand, and `false`
 * when the router refused it for its token, which it then acted on no more than on one never sent.
 */
internal suspend fun <T> Backend.send(
    method: HttpMethod,
    path: List<String>,
    answer: KSerializer<T>?,
    query: List<Pair<String, String>> = emptyList(),
    body: String? = null,
    anonymously: Boolean = false,
    once: Boolean = false,
    leaving: (Boolean) -> Unit = {},
): T? {
    // Read once, before the token is: both attempts go as this user, so a refusal is tried again
    // only for whoever it was refused for, and never as somebody set in between.
    val who = acting
    var response = attempt(method, path, query, body, anonymously, once, leaving, who)
    if (anonymously && (response.status.value == 401 || response.status.value == 501)) {
        throw AgentsException.Configuration(ANONYMOUS_GUEST_REFUSED)
    }
    if (response.status.value == 401 && expireToken(response.call.request.headers[HttpHeaders.Authorization].orEmpty(), who?.user?.id)) {
        leaving(false)
        // Checked again as the retry goes out: a user set since the refusal was checked leaves it
        // the answer, rather than a token asked of the user signed out.
        val again = againAs(who)
        if (again != null) response = attempt(method, path, query, body, anonymously, once, leaving, again)
    }

    val text = try {
        response.bodyAsText()
    } catch (e: IOException) {
        throw AgentsException.Transport(e)
    }
    if (!response.status.isSuccess()) {
        throw refusal(response.status.value, text) { response.headers[it] }
    }
    if (answer == null) return null
    return try {
        wire.decodeFromString(answer, text)
    } catch (e: SerializationException) {
        throw AgentsException.Unreadable("${path.joinToString("/")}: ${e.message}", e)
    } catch (e: IllegalArgumentException) {
        throw AgentsException.Unreadable("${path.joinToString("/")}: ${e.message}", e)
    }
}

internal suspend fun <T> Backend.get(
    path: List<String>,
    answer: KSerializer<T>,
    query: List<Pair<String, String>> = emptyList(),
): T = send(HttpMethod.Get, path, answer, query)!!

internal suspend fun <B, T> Backend.post(
    path: List<String>,
    request: KSerializer<B>,
    body: B,
    answer: KSerializer<T>,
    anonymously: Boolean = false,
): T = send(HttpMethod.Post, path, answer, body = wire.encodeToString(request, body), anonymously = anonymously)!!

private suspend fun Backend.attempt(
    method: HttpMethod,
    path: List<String>,
    query: List<Pair<String, String>>,
    body: String?,
    anonymously: Boolean,
    once: Boolean,
    leaving: (Boolean) -> Unit,
    who: Backend.Identity?,
): HttpResponse {
    val headers = if (anonymously) {
        mapOf(
            Backend.CLIENT_HEADER to Backend.CLIENT,
            "User-Agent" to Backend.USER_AGENT,
        )
    } else {
        headers(who)
    }
    val url = url(*path.toTypedArray(), query = query)
    leaving(true)
    return try {
        http().request(url) {
            this.method = method
            headers.forEach { (name, value) -> header(name, value) }
            if (once) {
                setBody(OneShot(body.orEmpty().encodeToByteArray(), body?.let { ContentType.Application.Json }))
            } else if (body != null) {
                contentType(ContentType.Application.Json)
                setBody(body)
            }
        }
    } catch (e: IOException) {
        throw AgentsException.Transport(e)
    }
}

/**
 * A body OkHttp is told it can send only once, which it then never sends again, even on a
 * connection that dropped before the answer. The same bytes and headers as a body sent the usual
 * way, an empty one included.
 */
private class OneShot(private val bytes: ByteArray, override val contentType: ContentType?) : OutgoingContent.ReadChannelContent() {
    override val contentLength: Long get() = bytes.size.toLong()

    override fun readFrom(): ByteReadChannel = ByteReadChannel(bytes)
}

/**
 * The error a refusal is, whether a request or a socket's handshake was refused.
 *
 * Every failure the router answers is `{"error": {"message", "type", "code", "doc_url"}}`. A
 * body that is not, such as a proxy's page, an empty one or an older router's `{"error": "..."}`,
 * keeps its text as the reason with no type or code, since a parse error in its place would hide
 * what went wrong. The request id is read either way, since a proxy may pass it on.
 */
internal fun refusal(status: Int, body: String, header: (String) -> String?): AgentsException.Http {
    val error = envelope(body)
    return AgentsException.Http(
        status = status,
        reason = error?.text("message")
            ?: body.trim().take(MAX_ERROR_BODY).ifEmpty { HttpStatusCode.fromValue(status).description },
        retryAfterSeconds = header("Retry-After")?.toLongOrNull(),
        type = error?.text("type"),
        code = error?.text("code"),
        docUrl = error?.text("doc_url"),
        requestId = header("X-Request-Id")?.ifEmpty { null },
    )
}

/**
 * The envelope's `error`, or null when the body is anything else.
 *
 * Read as JSON rather than through the generated `ErrorResponse`, so that a type this SDK never
 * heard of is kept as it came rather than folded into unknown.
 */
private fun envelope(body: String): JsonObject? {
    val parsed = try {
        wire.parseToJsonElement(body)
    } catch (_: SerializationException) {
        return null
    }
    val error = (parsed as? JsonObject)?.get("error") as? JsonObject ?: return null
    return error.takeIf { it.text("message") != null }
}

private fun JsonObject.text(key: String): String? =
    (get(key) as? JsonPrimitive)?.takeIf { it.isString }?.content?.ifEmpty { null }

/** The optional query parameters that were set, as the wire spells them. */
internal fun queryOf(vararg pairs: Pair<String, Any?>): List<Pair<String, String>> =
    pairs.mapNotNull { (name, value) ->
        when (value) {
            null -> null
            is String -> if (value.isEmpty()) null else name to value
            else -> name to value.toString()
        }
    }
