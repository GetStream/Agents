package io.getstream.agents.android.ui

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Build
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import io.getstream.agents.android.core.AgentsException
import java.io.IOException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.shareIn

/**
 * Returns `true` when [error] (or any exception in its cause chain) indicates the device is
 * offline or could not reach the network.
 */
public fun isOfflineError(error: Throwable?): Boolean {
    var current = error
    val visited = HashSet<Throwable>()
    while (current != null && visited.add(current)) {
        when (current) {
            is AgentsException.Transport,
            is AgentsException.SocketClosed,
            is UnknownHostException,
            is ConnectException,
            is NoRouteToHostException,
            is SocketTimeoutException,
            is SocketException,
            is IOException,
            -> return true
        }
        val msg = current.message?.lowercase().orEmpty()
        if (OFFLINE_MESSAGE_HINTS.any { msg.contains(it) }) {
            return true
        }
        current = current.cause
    }
    return false
}

/** Formats a non-localized fallback message for [error]; offline and blank messages resolve from string resources at render time. */
internal fun userFacingErrorMessage(error: Throwable?, isOffline: Boolean): String = when {
    isOffline || isOfflineError(error) -> ""
    else -> error?.message?.takeIf { it.isNotBlank() }.orEmpty()
}

/**
 * Whether the network is gone: a reading of none that followed one of a network, until a network
 * is back. A first reading of none is not believed, as when a router on this device can still be
 * reached.
 */
internal fun Flow<Boolean>.wentOffline(): Flow<Boolean> = flow {
    var wasOnline = false
    var gone = false
    collect { offline ->
        if (!offline) {
            gone = false
        } else if (wasOnline) {
            gone = true
        }
        wasOnline = !offline
        emit(gone)
    }
}.distinctUntilChanged()

private val NetworkMonitorLock = Any()
private var SharedNetworkMonitorScope: CoroutineScope? = null
private var SharedNetworkOfflineFlow: Flow<Boolean>? = null

/**
 * Observes Android's default network connectivity as a shared [Flow] of `isOffline` booleans,
 * reusing a single `ConnectivityManager.NetworkCallback` while any screen or controller subscribes.
 */
internal fun observeNetworkOffline(context: Context): Flow<Boolean> {
    val appContext = context.applicationContext ?: context
    synchronized(NetworkMonitorLock) {
        SharedNetworkOfflineFlow?.let { return it }
        val scope = SharedNetworkMonitorScope ?: CoroutineScope(SupervisorJob() + Dispatchers.Default)
            .also { SharedNetworkMonitorScope = it }
        return createNetworkOfflineFlow(appContext)
            .shareIn(scope, SharingStarted.WhileSubscribed(stopTimeoutMillis = 0L), replay = 1)
            .also { SharedNetworkOfflineFlow = it }
    }
}

private fun createNetworkOfflineFlow(appContext: Context): Flow<Boolean> = callbackFlow {
    if (!hasNetworkStatePermission(appContext)) {
        trySend(false)
        close()
        return@callbackFlow
    }
    val cm = appContext.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
    if (cm == null) {
        trySend(false)
        close()
        return@callbackFlow
    }

    trySend(!cm.hasActiveInternet())

    val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            trySend(!cm.hasActiveInternet())
        }

        override fun onLost(network: Network) {
            trySend(!cm.hasActiveInternet())
        }

        override fun onUnavailable() {
            trySend(true)
        }

        override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) {
            val online = capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
                (Build.VERSION.SDK_INT < Build.VERSION_CODES.M ||
                    capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED))
            trySend(!online)
        }
    }

    val registered = runCatching {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            cm.registerDefaultNetworkCallback(callback)
            true
        } else {
            false
        }
    }.getOrDefault(false)

    awaitClose {
        if (registered) {
            runCatching { cm.unregisterNetworkCallback(callback) }
        }
    }
}.distinctUntilChanged()

/** Composable helper that tracks whether the Android device is currently offline. */
@Composable
internal fun rememberIsDeviceOffline(): State<Boolean> {
    val isPreview = LocalInspectionMode.current
    val context = LocalContext.current
    return produceState(initialValue = false, key1 = context, key2 = isPreview) {
        if (isPreview) {
            value = false
        } else {
            observeNetworkOffline(context).collect { offline ->
                value = offline
            }
        }
    }
}

/**
 * Compact error banner shown when the device goes offline mid-session or when a message fails to
 * send, pairing a clear explanation with an inline **Retry** button.
 */
@Composable
public fun OfflineBanner(
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
    title: String = stringResource(R.string.stream_ai_offline_title),
    message: String = stringResource(R.string.stream_ai_offline_message),
    retryLabel: String = stringResource(R.string.stream_ai_action_retry),
) {
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 8.dp)
            .semantics { liveRegion = LiveRegionMode.Polite },
        shape = LocalStreamAIShapes.current.banner,
        color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.7f),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.error.copy(alpha = 0.28f)),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .background(MaterialTheme.colorScheme.error.copy(alpha = 0.14f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Rounded.WifiOff,
                    contentDescription = title,
                    tint = MaterialTheme.colorScheme.error,
                    modifier = Modifier.size(19.dp),
                )
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = title,
                    style = MaterialTheme.typography.titleSmall.copy(fontWeight = FontWeight.SemiBold),
                    color = MaterialTheme.colorScheme.onErrorContainer,
                )
                Text(
                    text = message,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onErrorContainer.copy(alpha = 0.85f),
                )
            }
            FilledTonalButton(
                onClick = onRetry,
                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                colors = ButtonDefaults.filledTonalButtonColors(
                    containerColor = MaterialTheme.colorScheme.error,
                    contentColor = MaterialTheme.colorScheme.onError,
                ),
            ) {
                Icon(
                    imageVector = Icons.Rounded.Refresh,
                    contentDescription = null,
                    modifier = Modifier.size(16.dp),
                )
                Spacer(Modifier.width(4.dp))
                Text(retryLabel)
            }
        }
    }
}

/**
 * Full-screen connection failure card used by [AgentSessionScreen] when opening the agent session
 * fails, with dedicated offline copy and a prominent **Retry** button.
 */
@Composable
public fun SessionErrorState(
    failed: SessionConnectionState.Failed,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
    isOffline: Boolean = failed.isOffline,
) {
    val offline = isOffline || failed.isOffline
    val title = if (offline) {
        stringResource(R.string.stream_ai_offline_title)
    } else {
        stringResource(R.string.stream_ai_error_connect_title)
    }
    val body = if (offline) {
        stringResource(R.string.stream_ai_offline_message)
    } else {
        failed.message.ifBlank { stringResource(R.string.stream_ai_error_connect_message) }
    }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 24.dp),
        shape = LocalStreamAIShapes.current.errorCard,
        color = MaterialTheme.colorScheme.surface.copy(alpha = 0.96f),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
        shadowElevation = 2.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 24.dp, vertical = 28.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box(
                modifier = Modifier
                    .size(56.dp)
                    .clip(CircleShape)
                    .background(MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.8f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = if (offline) Icons.Rounded.WifiOff else Icons.Outlined.ErrorOutline,
                    contentDescription = title,
                    tint = MaterialTheme.colorScheme.error,
                    modifier = Modifier.size(28.dp),
                )
            }
            Spacer(Modifier.height(16.dp))
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.SemiBold),
                color = MaterialTheme.colorScheme.onSurface,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(6.dp))
            Text(
                text = body,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(20.dp))
            Button(
                onClick = onRetry,
                shape = CircleShape,
                contentPadding = PaddingValues(horizontal = 24.dp, vertical = 12.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.Refresh,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
                Spacer(Modifier.width(8.dp))
                Text(stringResource(R.string.stream_ai_action_retry))
            }
        }
    }
}

private fun hasNetworkStatePermission(context: Context): Boolean =
    ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_NETWORK_STATE) ==
        PackageManager.PERMISSION_GRANTED

private fun ConnectivityManager.hasActiveInternet(): Boolean {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
        val network = activeNetwork ?: return false
        val capabilities = getNetworkCapabilities(network) ?: return false
        return capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
            capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)
    }
    @Suppress("DEPRECATION")
    return activeNetworkInfo?.isConnected == true
}

private val OFFLINE_MESSAGE_HINTS = listOf(
    "unable to resolve host",
    "no address associated with hostname",
    "network is unreachable",
    "failed to connect",
    "connection reset",
    "connection aborted",
    "software caused connection abort",
    "no internet",
    "offline",
    "timed out",
    "could not get through",
)
