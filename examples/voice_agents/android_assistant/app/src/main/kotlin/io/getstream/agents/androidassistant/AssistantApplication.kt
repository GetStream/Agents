package io.getstream.agents.androidassistant

import android.app.Application

/** Hands [Assistant] the app before any screen reaches for its client. */
class AssistantApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        Assistant.application = this
    }
}
