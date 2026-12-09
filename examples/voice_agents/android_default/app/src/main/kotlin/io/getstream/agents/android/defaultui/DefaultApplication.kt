package io.getstream.agents.android.defaultui

import android.app.Application
import io.getstream.agents.android.core.StreamAgents
import io.getstream.agents.android.core.User

class DefaultApplication : Application() {
    lateinit var agents: StreamAgents
        private set

    override fun onCreate() {
        super.onCreate()
        agents = StreamAgents(
            apiKey = BuildConfig.STREAM_API_KEY.ifBlank { "demo-key" },
            context = applicationContext,
        )
        if (BuildConfig.STREAM_USER_TOKEN.isNotBlank()) {
            agents.setUser(
                user = User(id = BuildConfig.STREAM_USER_ID),
                token = BuildConfig.STREAM_USER_TOKEN,
            )
        }
    }
}
