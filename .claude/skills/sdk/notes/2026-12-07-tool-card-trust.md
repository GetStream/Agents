A tool call card shows Allow/Deny or Sign in only on the agent's own reply, and only for the person the step waits for (Swift, PR #3085). Anybody in the channel can post a message that carries an `ai_tool_call` step, so a card built from any message's step lets someone else ask the user to approve a call or open a sign-in page of their choosing.

Swift now:

- builds `approval` and `authorization` only when the message is the agent's (`writtenBy == session.agentID`) or an incognito turn, and the step's `target_user_id` is empty or the user `Backend.setUser` named (`AgentMessage.asks`). It is not compared with the session's `user_id`: that is the user the agent joins the call as, `vision-agent` for a session a device opens under a config with no identity, while the router targets the person who wrote the message (`parts.go`). Swift's `AgentSession.decide` compared with the session's `user_id` until this PR and now uses `Backend.user` too, as Kotlin's `shownToolCall` already did;
- opens a sign-in only for the page the agent's own step shows (`MessageFeed.signIn`), never the URL the tapped card passes, and declines a sign-in the same way.

Kotlin does the same in `ui`: `buildChannelMessage` builds `approval` and `authorization` only on a message `Session.agentId` wrote, for a step whose `target_user_id` is empty or `backend.user`'s (`buildTurnMessage` checks only the target), and a card shows only where one was built. `doConnectTool` opens only the page `signInPage` finds on such a message, and only when it is the tapped card's; `doDeclineToolAuthorization` declines only a sign-in one shows.

Dart does the same in `stream_agents_ui`: `AIMessage.canAsk` is true for a channel message the session's agent wrote, an incognito turn, or a message the app built (a custom feed passes `false` for one the agent did not write), and `AIMessagePartsView` shows no card when it is false. `AgentSessionController.authorizeTool` opens only the page the newest message that can ask shows for the call, when it is the tapped card's, and `declineToolAuthorization` declines only a sign-in one shows.

JavaScript, React and React Native were not checked.
