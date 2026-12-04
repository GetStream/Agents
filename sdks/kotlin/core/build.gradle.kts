import kotlinx.validation.KotlinApiBuildTask
import kotlinx.validation.KotlinApiCompareTask
import org.jetbrains.kotlin.gradle.tasks.KotlinJvmCompile

plugins {
    // AGP 9 compiles Kotlin itself, so the Kotlin Android plugin is not applied.
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.binary.compatibility.validator)
    `maven-publish`
    signing
}

android {
    namespace = "io.getstream.agents.android.core"
    compileSdk = 37
    defaultConfig {
        minSdk = 24
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    publishing {
        singleVariant("release") { withSourcesJar() }
    }
    testOptions {
        unitTests.all { test ->
            test.useJUnitPlatform()
            // Pointing the live tests at a router is a different test run, not an up-to-date one.
            test.inputs.property("live", providers.environmentVariable("VISION_AGENTS_URL").orElse(""))
            // A socket bug otherwise hangs the build instead of failing it.
            test.systemProperty("junit.jupiter.execution.timeout.default", "60s")
            test.testLogging {
                events("passed", "failed", "skipped")
                exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
            }
        }
    }
}

base {
    archivesName = "stream-agents-android-core"
}

/**
 * Writes the release this build is, which the SDK names itself with in X-Stream-Client, as an
 * internal constant: AGP's BuildConfig would be a public class, and so part of the SDK's API. A
 * release passes it as -Pversion, so it is never written back by hand.
 */
abstract class SdkVersion : DefaultTask() {
    @get:Input abstract val version: Property<String>

    @get:OutputDirectory abstract val output: DirectoryProperty

    @TaskAction
    fun write() {
        val dir = output.get().dir("io/getstream/agents/android/core").asFile
        dir.mkdirs()
        dir.resolve("SdkVersion.kt").writeText(
            "package io.getstream.agents.android.core\n\n" +
                "/** This SDK's release. */\n" +
                "internal const val SDK_VERSION: String = \"${version.get()}\"\n",
        )
    }
}

val sdkVersion = tasks.register<SdkVersion>("sdkVersion") {
    version = project.version.toString()
}

androidComponents {
    onVariants { variant ->
        variant.sources.kotlin?.addGeneratedSourceDirectory(sdkVersion, SdkVersion::output)
    }
}

// .github/workflows/publish-sdk-kotlin.yml publishes this to the Stream repository: Gradle signs
// and stages a Maven tree under build/staged-repo, and a job that never holds the signing key
// uploads it. The version is gradle.properties' unless the workflow passes -Pversion.
publishing {
    publications {
        register<MavenPublication>("release") {
            artifactId = base.archivesName.get()
            afterEvaluate { from(components["release"]) }
            pom {
                name = artifactId
                description = "Android client for Stream Agents."
                url = "https://github.com/GetStream/Vision-Agents/tree/main/sdks/kotlin"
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
                    url = "https://github.com/GetStream/Vision-Agents/tree/main/sdks/kotlin"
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

// The public API is dumped to api/core.api, and apiCheck (part of check) fails when the API and
// the dump differ: ./gradlew :core:apiDump rewrites it. The validator wires itself up only when the
// kotlin-android plugin is applied, which AGP 9 replaces with its own Kotlin compilation, so its
// tasks are registered here against the release classes, Kotlin and Java alike.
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
    api(libs.coroutines.core)
    api(libs.serialization.json)
    api(libs.okhttp)
    api(libs.stream.chat.client)
    api(libs.stream.video.core)
    api(libs.stream.chat.ai.compose)
    // ProcessLifecycleOwner, which Stream Chat and Video bring only at runtime.
    implementation(libs.lifecycle.process)
    implementation(libs.ktor.client.core)
    implementation(libs.ktor.client.okhttp)
    implementation(libs.ktor.client.websockets)

    apiValidationRuntime(libs.asm)
    apiValidationRuntime(libs.asm.tree)
    apiValidationRuntime(libs.kotlin.metadata.jvm)

    testImplementation(libs.kotlin.test)
    testImplementation(libs.org.json)
    testImplementation(libs.coroutines.test)
    testImplementation(libs.ktor.server.cio)
    testImplementation(libs.ktor.server.websockets)
}
