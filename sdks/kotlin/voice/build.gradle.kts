import kotlinx.validation.KotlinApiBuildTask
import kotlinx.validation.KotlinApiCompareTask
import org.jetbrains.kotlin.gradle.tasks.KotlinJvmCompile

plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.binary.compatibility.validator)
    `maven-publish`
    signing
}

android {
    namespace = "io.getstream.agents.android.voice"
    compileSdk = 37
    defaultConfig {
        minSdk = 24
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        compose = true
    }
    publishing {
        singleVariant("release") { withSourcesJar() }
    }
    testOptions {
        // Compose runtime traces through android.os stubs in JVM tests.
        unitTests.isReturnDefaultValues = true
        unitTests.isIncludeAndroidResources = true
        unitTests.all { test ->
            test.useJUnitPlatform()
            test.systemProperty("junit.jupiter.execution.timeout.default", "60s")
            test.testLogging {
                events("passed", "failed", "skipped")
                exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
            }
        }
    }
}

base {
    archivesName = "stream-agents-android-voice"
}

publishing {
    publications {
        register<MavenPublication>("release") {
            artifactId = base.archivesName.get()
            afterEvaluate { from(components["release"]) }
            pom {
                name = artifactId
                description = "Voice call runtime (Stream Video / WebRTC) and Jetpack Compose voice UI for Stream Agents."
                url = "https://github.com/GetStream/Vision-Agents/tree/main/sdks/kotlin/voice"
                licenses {
                    license {
                        name = "Apache-2.0"
                        url = "https://github.com/GetStream/Vision-Agents/blob/main/LICENSE"
                    }
                }
                developers {
                    developer {
                        name = "Stream"
                        url = "https://getstream.io"
                    }
                }
                scm {
                    connection = "scm:git:github.com/GetStream/Vision-Agents.git"
                    url = "https://github.com/GetStream/Vision-Agents/tree/main/sdks/kotlin/voice"
                }
            }
        }
    }
    repositories {
        maven {
            name = "streamRepoStaging"
            url = uri(rootProject.layout.buildDirectory.dir("staged-repo"))
        }
    }
}

signing {
    val keyId = providers.environmentVariable("SIGNING_KEY_ID").orNull
    val key = providers.environmentVariable("SIGNING_KEY").orNull
    val password = providers.environmentVariable("SIGNING_PASSWORD").orNull
    if (keyId != null && key != null && password != null) {
        useInMemoryPgpKeys(keyId, key, password)
        sign(publishing.publications)
    }
}

kotlin {
    explicitApi()
}

// The public API is dumped to api/voice.api, and apiCheck (part of check) fails when the API and
// the dump differ: ./gradlew :voice:apiDump rewrites it. The validator wires itself up only when
// the kotlin-android plugin is applied, which AGP 9 replaces with its own Kotlin compilation, so
// its tasks are registered here against the release classes, Kotlin and Java alike.
val apiValidationRuntime = configurations.dependencyScope("apiValidationRuntime")
val apiValidationRuntimeClasspath = configurations.resolvable("apiValidationRuntimeClasspath") {
    extendsFrom(apiValidationRuntime.get())
}
val apiFile = layout.projectDirectory.file("api/${project.name}.api")
val apiBuild = tasks.register<KotlinApiBuildTask>("apiBuild") {
    inputClassesDirs.from(tasks.named<KotlinJvmCompile>("compileReleaseKotlin").flatMap { it.destinationDirectory })
    inputClassesDirs.from(tasks.named<JavaCompile>("compileReleaseJavaWithJavac").flatMap { it.destinationDirectory })
    outputApiFile = layout.buildDirectory.file("api/${project.name}.api")
    runtimeClasspath.from(apiValidationRuntimeClasspath)
}
val apiCheck = tasks.register<KotlinApiCompareTask>("apiCheck") {
    group = LifecycleBasePlugin.VERIFICATION_GROUP
    description = "Checks that the public API matches api/${project.name}.api."
    projectApiFile = apiFile
    generatedApiFile = apiBuild.flatMap { it.outputApiFile }
}
tasks.register<Copy>("apiDump") {
    group = LifecycleBasePlugin.VERIFICATION_GROUP
    description = "Writes the public API to api/${project.name}.api."
    from(apiBuild.flatMap { it.outputApiFile })
    into(apiFile.asFile.parentFile)
}
tasks.named("check") { dependsOn(apiCheck) }

dependencies {
    api(project(":core"))
    api(libs.stream.video.core)
    api(platform(libs.compose.bom))
    api(libs.compose.foundation)
    api(libs.compose.material3)
    api(libs.compose.runtime)
    api(libs.compose.ui)
    api(libs.compose.ui.tooling.preview)
    api(libs.lifecycle.runtime.compose)
    implementation(libs.activity.compose)
    implementation(libs.compose.material.icons)
    implementation(libs.lifecycle.viewmodel.compose)
    debugImplementation(libs.compose.ui.tooling)

    apiValidationRuntime(libs.asm)
    apiValidationRuntime(libs.asm.tree)
    apiValidationRuntime(libs.kotlin.metadata.jvm)

    testImplementation(libs.kotlin.test)
    testImplementation(libs.org.json)
    testImplementation(libs.coroutines.test)
    testImplementation(libs.ktor.server.cio)
    testImplementation(libs.ktor.server.websockets)
    testImplementation(libs.robolectric)
    testImplementation(libs.compose.ui.test.junit4)
    // Declares the ComponentActivity the Compose test rule starts.
    testImplementation(libs.compose.ui.test.manifest)
    testRuntimeOnly(libs.junit.vintage.engine)
}
