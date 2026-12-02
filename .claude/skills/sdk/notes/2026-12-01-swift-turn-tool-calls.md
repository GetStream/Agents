Swift's `Turn` has `toolCalls` (no spec change): the turn's `.toolCall` steps, in the order the agent called them, each as the router last reported it. A view under a reply reads `turn.toolCalls` rather than filtering `steps` itself, which is what `session.toolCalls(forTurn:)` did before a turn's steps became the one place a call's state is kept.

Kotlin (#2872) and Dart have the same `Turn.toolCalls`. JavaScript (`useTurnToolCalls`) still reads a session-wide list; when it moves a call's state into the turn's steps, give its turns this too.
