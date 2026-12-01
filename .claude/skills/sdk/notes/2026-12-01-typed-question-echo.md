Swift's `Conversation` takes a `heard` for the echo of a question typed here even when that question is no longer the last turn (no spec change). On a call the router hears a typed question back as `heard` before it answers it (`respondTo` sends `Heard`, then `respondTurn` sends `Responding`), and a second question can be typed, or the reply to the first begun, before the first echo arrives. Matched only against the last turn, each echo became a line of its own: two questions typed quickly showed as four lines.

What Swift does now (`Conversation.swift`, `typedAndUnheard` and the `heard` and `responding` cases):

- **A `heard` is the echo of the oldest typed question not heard back yet** whose words it is. The words are the typed text, or the typed text followed by a blank line and a note the router adds, such as what the person did in a card (`ui_action`, `session.go` `RespondCommandWithAction`, `api/responses.go` `createResponse`).
- **A text session never hears a typed question back**: the router answers it as typed, so it would stay unheard for good, and the same words said later on a call would be taken for its echo. A `responding` whose `prompt` is a typed question not heard back settles it. An empty `prompt`, a reply carrying on after its tools, settles nothing.
- **The same words typed twice on a call are two questions.** The words of each echo are kept until the `responding` that answers it, so that `responding` does not settle the second question before its own echo arrives.

Other SDKs need to update: Kotlin (`Conversation.kt`, the `Heard` case: `turns.lastOrNull()`), JavaScript (`conversation.ts`, the `heard` case: "Only the last turn is matched") and Dart (`conversation.dart`, the `heard` case) still match only the last turn.
