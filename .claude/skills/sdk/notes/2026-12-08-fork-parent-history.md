A fork opens as an empty conversation: its Stream Chat channel starts empty, since the router hands the parent's history to the fork's model alone. The router now says where that history stops, as a read-only `fork_point` on `Session` (`messages`, and `response_id` when the parent had recorded a response). Swift and Kotlin show the parent's conversation above the fork's own, read-only.

Swift and Kotlin now:

- read `Session.forkPoint` (`ForkPoint(carriedHistory, responseID)`, `responseId` in Kotlin), nil for a session opened fresh and for a fork made before the router kept it;
- give `AgentSessionState` a `parentMessages` list, the parent's messages oldest first, which `MessageList` shows above `messages` with no actions, no generated UI (Swift) and no tool approval or sign-in (a waiting call is a passive row). `hasMessages` counts it. It stays empty while older messages of the fork's own are still to load;
- cut the parent's channel with `ForkHistory` (`ForkHistory.swift`, `ForkHistory.kt`):
  - `messages: false`, or no `fork_point`: nothing;
  - `response_id`: the channel up to the last agent reply whose `support_branch.response_id` is it. When no reply in the channel has that mark, because the parent regenerated or edited it after the fork, they read the hidden branch with `getResponseBranch` (every page) and show the channel before the branch's oldest `created_at`, then the branch up to that response. When the branch answers `active: true`, the response is on the conversation with no reply (one stopped before it wrote any): the channel up to its question. A turn spoken on a call carries no mark at all, so it shows nothing, and so does any failure;
  - no `response_id`: the channel's messages written by the fork's `created_at`;
- show one level only: a fork of a fork shows its parent's turns, not its grandparent's, since that is all the router hands the fork's model.

JS needs the same: `sdks/js` reads `forked_from` but nothing shows the parent's conversation. `AgentSessionState` (`src/agent-session-state.ts`, `src/agent-session-live.ts`) needs a `parentMessages`, the same cut, and `getResponseBranch` for a parent rewound after the fork (`src/branches.ts` already reads `support_branch`). React's `AgentSessionView` (`sdks/react/src/session/AgentSessionView.tsx`) then shows it above the fork's messages, read-only.

Dart needs the same: `stream_agents_core` `models.dart` and `convert.dart` carry `forkedFrom` but not `forkPoint`, and `stream_agents_ui` (`state/ai_session_controller.dart`) has nothing for the parent's messages. Dart's generated client (`lib/src/generated/api.dart`) was not regenerated in this PR (its generator runs in the Flutter image), so `fork_point` and `getResponseBranch` need regenerating first, if CI has not done it.
