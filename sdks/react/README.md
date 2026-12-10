# Stream Agents React SDK

<p align="center">
  <a href="https://www.npmjs.com/package/@stream-io/stream-agents-react"><img src="https://img.shields.io/npm/v/@stream-io/stream-agents-react" alt="npm" /></a>
  <a href="https://react.dev"><img src="https://img.shields.io/badge/React-18%2B-61dafb" alt="React 18+" /></a>
  <a href="https://www.typescriptlang.org"><img src="https://img.shields.io/badge/TypeScript-ready-blue" alt="TypeScript" /></a>
</p>

The official React SDK for [Stream Agents](https://getstream.io/agents/docs/). Build AI chat and voice into a web app: use the drop-in views, or build your own on the same state.

## Quick Links

- [Quickstart](https://getstream.io/agents/docs/quickstart/?client=react&server=go-golang): build an agent and connect a React app to it
- [Documentation](https://getstream.io/agents/docs/): agents, sessions, tools, connectors and auth
- [State](https://getstream.io/agents/docs/state/?client=react): a custom UI on `AgentSessionState` and `VoiceState`
- [UI and theming](https://getstream.io/agents/docs/ui/?client=react): CSS variables, strings, component factories and generative UI
- [`react_assistant`](https://github.com/GetStream/Agents/tree/main/examples/voice_agents/react_assistant): a complete sample app, with a list of conversations, generated UI and voice mode
- [`stream-react` agent skill](https://getstream.io/agent-skills/docs/skills/stream-react/): teaches Claude Code, Cursor or Codex to build with this SDK. Add it with `getstream skills stream-react`, or start from [getstream.io/SKILL.md](https://getstream.io/SKILL.md)
- [MCP server](https://getstream.io/cli/docs/mcp/): gives your coding agent access to your Stream apps

## Requirements

React 18 or later. The views render in the browser only: in a server-rendered app such as Next.js, mount them in a `"use client"` component loaded with `ssr: false`.

## Packages

| Package | What it provides |
| --- | --- |
| `@stream-io/stream-agents` | The client (`Client`), sessions, tools (`Tools`), and the conversation state: `AgentSessionState` in `/chat`, `VoiceState` in `/video`. No UI. |
| `@stream-io/stream-agents-react` | Drop-in views: `AgentSessionView`, `MessageList`, `MessageComposer`, reasoning, tool call and approval cards, connector sign-in, and `styles.css`. |
| `@stream-io/stream-agents-react/code` | Syntax highlighting for fenced code blocks in replies (`AICodeHighlighter`). Needs `react-syntax-highlighter`. |
| `@stream-io/stream-agents-react/charts` | Chart.js rendering for `chartjs` / `json` blocks in replies (`AIChart`, `chartCodeBlocks`). Needs `chart.js`. |
| `@stream-io/stream-agents-react/voice` | A voice call with the agent: `VoiceView`, `VoiceGlow`, `VoiceWave`. Needs `@stream-io/video-client`. |
| `@stream-io/stream-agents-react/openui`, `/a2ui` | Render the interactive UI an agent writes, in OpenUI or A2UI. Each needs its own peers, listed in [Generative UI](https://getstream.io/agents/docs/ui/?client=react#show-it-in-your-app). |

## Installation

```bash
npm install @stream-io/stream-agents @stream-io/stream-agents-react
# Optional: syntax highlighting and/or charts in Markdown replies
npm install react-syntax-highlighter chart.js
# Only for real-time voice
npm install @stream-io/video-client
```

Apps that already hold a `stream-chat` 9 or 10 client can still share it via `client.use({ chat })`, but `stream-chat` is not required.

## Quickstart

### 1. Sign in

Create a `Client` with your Stream API key and set the user. In development, paste a token from `getstream token jlahey --ttl 2h`. In production, pass a function that fetches the token from your backend; it is called again before the token expires.

```ts
import { Client } from "@stream-io/stream-agents";

export const api = new Client({ apiKey: "your_api_key" });

export async function signIn() {
  await api.setUser("jlahey", "your_user_token");
}
```

### 2. Show a chat

`useAgentSessionState` opens a session with the agent and closes it when the component unmounts. `AgentSessionView` shows it: messages streaming in, reasoning, tool calls and the composer.

```tsx
import { AgentSessionView, useAgentSessionState } from "@stream-io/stream-agents-react";
import "@stream-io/stream-agents-react/styles.css";

export function Chat() {
  const state = useAgentSessionState(api.agent("my-agent"));
  if (!state) return null;
  return <AgentSessionView state={state} suggestions={["What can you help with?"]} />;
}
```

Render it once `signIn()` has resolved. To carry on an earlier conversation, pass its id: `useAgentSessionState(agent, { sessionId })`.

### 3. Add real-time voice

`VoiceState.forSession(state)` carries the chat's conversation on over a call, so chat and voice share one transcript. A browser opens the microphone only after a click, so start the call from one:

```tsx
import { useState } from "react";
import { VoiceState } from "@stream-io/stream-agents/video";
import { VoiceView } from "@stream-io/stream-agents-react/voice";

export function ChatWithVoice() {
  const state = useAgentSessionState(api.agent("my-agent"));
  const [talking, setTalking] = useState(false);
  if (!state) return null;
  const voice = VoiceState.forSession(state);

  if (talking) return <VoiceView voice={voice} onHangUp={() => setTalking(false)} />;
  return (
    <>
      <button type="button" onClick={() => { voice.start(); setTalking(true); }}>Talk</button>
      <AgentSessionView state={state} />
    </>
  );
}
```

For a call without a chat, use `VoiceState.create(() => VoiceSession.start(api.agent("my-agent")))`. To let an agent with the `vision` skill see through the camera, call `voice.setCameraEnabled(true)` once the call is on.

### 4. Run tools in the browser

A tool you register in the app runs in the browser, so it can use what only the page knows. The agent only sees what the tool returns. Its parameters here are a zod schema (`npm install zod`); a JSON Schema object works too:

```tsx
import { Tools } from "@stream-io/stream-agents";
import { z } from "zod";

const tools = new Tools().register({
  name: "lookup_order",
  description: "Look up one of the user's orders by order number.",
  parameters: z.object({ order_id: z.string().describe("The order number") }),
  displayTitle: "Looking up your order",
  run: async ({ order_id }) => orders.find(order_id),
});

const state = useAgentSessionState(api.agent("my-agent"), { tools });
```

Pass `approval` to have the person allow each call before it runs. See [Client-side tools](https://getstream.io/agents/docs/tool-calling-and-dispatch/?client=react#client-side-tools).

## What else is in the box

- **Custom UI at any depth.** Restyle the views with `--str-agents__` CSS variables (the dark theme is the `str-agents__theme-dark` class), translate them with `AgentStringsProvider`, replace single slots with `componentFactory`, or build your own views on `AgentSessionState` and `VoiceState`.
- **Syntax highlighting and charts in replies** are opt-in via `@stream-io/stream-agents-react/code` and `/charts` with `AIMarkdownCodeProvider`, so apps that don't need them don't install `react-syntax-highlighter` or `chart.js`.
- **Images in replies stay links** until you allow their hosts with `AIMarkdownImageUrlProvider`, since loading one sends a request wherever the model pointed it.
- **Connector sign-ins** open in a popup with `popupSignIn()`. See [Each user's account](https://getstream.io/agents/docs/connectors/each-user-account/?client=react).
- **Conversation history.** Query, search, pin, rename and fork sessions, and keep a guest's history before they sign up.

The app only does what a browser may: the agent's config, minting user tokens and moving a guest's history onto an account are your backend's, through a server SDK or the Stream CLI.

## Development

From the repository root:

```bash
yarn install && yarn sdk:build
cd sdks/react && yarn test
```

Dependencies, the iOS and Android names of each view, and releasing are in [DEVELOPMENT.md](https://github.com/GetStream/Agents/blob/main/sdks/react/DEVELOPMENT.md).
