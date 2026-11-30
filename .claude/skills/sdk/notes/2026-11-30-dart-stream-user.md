Dart's `StreamAgents` takes a `StreamUser` (id, name, image), as `user:` beside `userId:` and in `withUser`, and connects Stream Chat and Stream Video with the name and image, as Swift and Kotlin do with `User`. Swift and Kotlin need nothing for it.

For Kotlin: the video client is built with `User(id, name)` only (`sdks/kotlin/core/src/main/kotlin/io/getstream/agents/android/core/VoiceSession.kt:298`), so a user's image shows in chat but not on the call. Pass `image` there too.
