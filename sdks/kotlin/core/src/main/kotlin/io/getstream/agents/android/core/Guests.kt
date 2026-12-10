package io.getstream.agents.android.core

import io.getstream.agents.android.core.generated.GuestUser as GuestSchema
import io.getstream.agents.android.core.generated.GuestUserRequest
import java.io.File
import java.io.IOException
import kotlin.time.Clock
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonObject

/**
 * Somewhere to keep a guest between launches.
 *
 * Narrow on purpose, so an app can put it wherever it keeps things, such as [FileGuestStore] in
 * `noBackupFilesDir`. What it holds is a guest's token and the secret that renews them, so keep
 * it out of Android's auto backup, which restores it onto another device: DataStore, shared
 * preferences and encrypted preferences are all backed up unless the app's backup rules leave
 * their files out, and an encrypted file restored without its Keystore key cannot be read.
 */
public interface GuestStore {
    /** What [write] last kept, or null when there is nothing, or it cannot be read. */
    public fun read(): String?

    /** Keeps [value], replacing what was there. It holds the guest's token and refresh secret. */
    public fun write(value: String)

    /** Forgets what was kept. */
    public fun clear()
}

/**
 * A guest kept in one file, such as `File(context.noBackupFilesDir, "stream-agents-guest.json")`.
 *
 * What it holds is a token scoped to one guest and the secret that renews it, so app-private
 * storage is enough. Keep it out of backups, as `noBackupFilesDir` does: a file in `filesDir` is
 * copied by Android's auto backup and restored onto another device, secret included.
 */
public class FileGuestStore(private val file: File) : GuestStore {
    override fun read(): String? = try {
        file.readText()
    } catch (_: IOException) {
        null
    }

    override fun write(value: String) {
        file.parentFile?.mkdirs()
        file.writeText(value)
    }

    override fun clear() {
        file.delete()
    }
}

/**
 * What a device asking for a guest with the key alone is told when the router refuses the key, or
 * the deployment in front of it, such as Stream's hosted gateway, mints no guest for a device.
 */
internal const val ANONYMOUS_GUEST_REFUSED =
    "the router minted no guest for this device: either the app's key is unknown or expired, or " +
        "this deployment admits no anonymous callers. Mint the guest on your backend with the " +
        "server SDK's guestUser and pass it to setUser"

/** Who a new guest is, for a transcript a person reads later. */
public data class GuestOptions(
    val name: String? = null,
    val custom: JsonObject? = null,
    /**
     * Mint a new guest even if one is remembered. For a "not me" button: the person holding
     * the phone is somebody else, and the remembered guest would hand them the last one's
     * conversations.
     */
    val fresh: Boolean = false,
)

/**
 * Gets the remembered guest, or creates one.
 *
 * A remembered guest whose token has expired comes back with their id and the refresh secret
 * they were last handed, which the router answers with the same guest and a fresh token.
 * Without the secret, or with one already spent, the router mints somebody new, since a guest id
 * is no proof of anything. Name and custom go along either way: a returning guest keeps their
 * own, and a new one is given these. Whatever comes back replaces what was remembered, its next
 * secret included, and the secret stays in the store: [Guest] does not carry it.
 *
 * [refused] is a token the router refused: a remembered guest holding it is renewed whatever its
 * expiry says, and one holding another was renewed since, so it is handed back. Such a renewal
 * runs behind a request rather than for the app, so a store that no longer holds what it was
 * renewed from (the guest was forgotten meanwhile) is left as it is, and the renewal is refused.
 *
 * [anonymously] is whether the router is asked with no token, decided from who is set now unless
 * the caller decided it already.
 */
internal suspend fun Backend.guest(
    options: GuestOptions,
    store: GuestStore?,
    refused: String? = null,
    anonymously: Boolean = anonymous,
): Guest {
    val stored = if (options.fresh) null else store?.read()
    val held = stored?.let(::remembered)
    if (held != null && held.token != refused) {
        val expiry = instantOrNull(held.expiresAt)
        if (expiry == null || expiry > Clock.System.now()) {
            store?.let { rememberGuest(held.id, it) }
            return Guest.of(held)
        }
    }

    // An id with no secret proves nothing and is ignored, so it is only sent with one.
    val secret = held?.refreshSecret?.takeIf { it.isNotEmpty() }
    val request = GuestUserRequest(
        id = held?.id?.takeIf { secret != null },
        refreshSecret = secret,
        name = options.name,
        custom = options.custom,
    )
    val mint: suspend () -> GuestSchema = {
        post(listOf("v1", "agents", "guests"), GuestUserRequest.serializer(), request, GuestSchema.serializer(), anonymously)
    }
    val minted = if (secret != null) renewing(secret, mint) else mint()
    if (refused != null && store != null && store.read() != stored) {
        throw AgentsException.Configuration("guest ${held?.id} was signed out while their token was renewed")
    }
    store?.write(wire.encodeToString(GuestSchema.serializer(), minted))
    store?.let { rememberGuest(minted.id, it) }
    return Guest.of(minted)
}

/**
 * What the store held, or null when it held nothing usable. Something else under the key, or a
 * truncated write, is answered by minting a new guest rather than by being unable to ask anything.
 */
private fun remembered(value: String): GuestSchema? = try {
    wire.decodeFromString(GuestSchema.serializer(), value).takeIf { it.id.isNotEmpty() && it.token.isNotEmpty() }
} catch (_: SerializationException) {
    null
} catch (_: IllegalArgumentException) {
    null
}
