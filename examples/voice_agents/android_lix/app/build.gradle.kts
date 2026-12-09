import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
}

val local = Properties().apply {
    rootProject.file("local.properties").takeIf { it.exists() }?.inputStream()?.use(::load)
}

fun setting(name: String, environment: String, default: String): String =
    local.getProperty(name) ?: providers.environmentVariable(environment).orNull ?: default

android {
    namespace = "io.getstream.agents.android.lix"
    compileSdk = 37
    defaultConfig {
        applicationId = "io.getstream.agents.android.lix"
        minSdk = 24
        targetSdk = 37
        versionCode = 1
        versionName = "1.0"

        buildConfigField("String", "STREAM_API_KEY", "\"${setting("stream.apiKey", "STREAM_API_KEY", "")}\"")
        buildConfigField("String", "STREAM_USER_ID", "\"${setting("stream.userId", "STREAM_USER_ID", "hendricks")}\"")
        buildConfigField("String", "STREAM_USER_TOKEN", "\"${setting("stream.userToken", "STREAM_USER_TOKEN", "")}\"")
        buildConfigField("String", "STREAM_AGENT_ID", "\"${setting("stream.agentId", "STREAM_AGENT_ID", "lix")}\"")
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        buildConfig = true
        compose = true
    }
}

dependencies {
    implementation(libs.stream.agents.android.ui)
    implementation(libs.stream.agents.android.voice)

    implementation(platform(libs.compose.bom))
    implementation(libs.compose.ui)
    implementation(libs.compose.material3)
    implementation(libs.compose.material.icons)
    implementation(libs.compose.ui.tooling.preview)
    implementation(libs.activity.compose)
    implementation(libs.lifecycle.viewmodel.compose)
    implementation(libs.lifecycle.runtime.compose)
    debugImplementation(libs.compose.ui.tooling)
}
