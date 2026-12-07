A tool call card shows Allow/Deny or Sign in only on the agent's own reply, and only for the person the step waits for (Swift, PR #3085). Anybody in the channel can post a message that carries an `ai_tool_call` step, so a card built from any message's step lets someone else ask the user to approve a call or open a sign-in page of their choosing.

Swift now:

- builds `approval` and `authorization` only when the message is the agent's (`writtenBy == session.agentID`) or an incognito turn, and the step's `target_user_id` is empty or the user `Backend.setUser` named (`AgentMessage.asks`). It is not compared with the session's `user_id`: that is the user the agent joins the call as, `vision-agent` for a session a device opens under a config with no identity, while the router targets the person who wrote the message (`parts.go`). Swift's `AgentSession.decide` compared with the session's `user_id` until this PR and now uses `Backend.user` too, as Kotlin's `shownToolCall` already did;
- opens a sign-in only for the page the agent's own step shows (`MessageFeed.signIn`), never the URL the tapped card passes, and declines a sign-in the same way.

Kotlin needs the same: `compose/ConversationState.kt` builds `parseToolApproval` and `parseToolAuthorization` for every message, and `doConnectTool` opens the `url` it is given. `core` `AgentSession.declineLogin` sends a decline for any id it is handed. `AgentSession.decide` already refuses a call that is not the agent's (`shownToolCall`), so the cards, the sign-in and its decline are what is left open. Dart was not checked.
