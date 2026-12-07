pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
        maven("https://stream-io-repo.com") {
            content { includeGroup("io.getstream") }
        }
    }
}

rootProject.name = "android-default-ui"

includeBuild("../../../sdks/kotlin") {
    dependencySubstitution {
        substitute(module("io.getstream:stream-agents-android-core")).using(project(":core"))
        substitute(module("io.getstream:stream-agents-android-compose")).using(project(":compose"))
    }
}

include(":app")
