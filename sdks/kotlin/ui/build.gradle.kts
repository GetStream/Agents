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
    namespace = "io.getstream.agents.android.ui"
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
        // Compose runtime traces and logs through android.os stubs in JVM tests.
        unitTests.isReturnDefaultValues = true
        unitTests.isIncludeAndroidResources = true
        unitTests.all { test ->
            test.useJUnitPlatform()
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
    archivesName = "stream-agents-android-ui"
}

publishing {
    publications {
        register<MavenPublication>("release") {
            artifactId = base.archivesName.get()
            afterEvaluate { from(components["release"]) }
            pom {
                name = artifactId
                description = "Jetpack Compose chat UI and state holders for Stream Agents."
                url = "https://github.com/GetStream/Vision-Agents/tree/main/sdks/kotlin/ui"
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
                    url = "https://github.com/GetStream/Vision-Agents/tree/main/sdks/kotlin/ui"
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

// The public API is dumped to api/ui.api, and apiCheck (part of check) fails when the API and
// the dump differ: ./gradlew :ui:apiDump rewrites it. The validator wires itself up only when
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
    // What the SDK's own modules share with each other, such as the image loader, isn't the API.
    ignoredPackages.add("io.getstream.agents.android.ui.internal")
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
    implementation(libs.exifinterface)
    implementation(libs.markdown)
    implementation(libs.markdown.renderer)
    implementation(libs.markdown.renderer.m3)
    implementation(libs.markdown.renderer.code)
    debugImplementation(libs.compose.ui.tooling)

    apiValidationRuntime(libs.asm)
    apiValidationRuntime(libs.asm.tree)
    apiValidationRuntime(libs.kotlin.metadata.jvm)

    testImplementation(libs.kotlin.test)
    testImplementation(libs.org.json)
    testImplementation(libs.coroutines.test)
    testImplementation(libs.ktor.server.cio)
    testImplementation(libs.ktor.server.websockets)
    // The generative UI host tests are JUnit 4, run on the JUnit Platform through the vintage engine.
    testImplementation(libs.junit4)
    testImplementation(libs.robolectric)
    testImplementation(libs.compose.ui.test.junit4)
    // Declares the ComponentActivity the Compose test rule starts.
    testImplementation(libs.compose.ui.test.manifest)
    testRuntimeOnly(libs.junit.vintage.engine)
}
