import { AgentSessionState, type AIMessage } from "@stream-io/stream-agents/chat";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react-native";
import { Modal } from "react-native";
import { GestureHandlerRootView } from "react-native-gesture-handler";

import { thinkHarderChatOption } from "../src/composer/ChatOptions";
import { MessageComposer, type MessageComposerProps } from "../src/composer/MessageComposer";

import { AIReplyActionsView } from "../src/message/AIReplyActionsView";
import { AgentSessionView, type AgentSessionViewProps } from "../src/session/AgentSessionView";
import { defaultAgentStrings } from "../src/strings";
import { renderList, reply, update, user } from "./list";

// Under the root an app has, which a code block's scroller needs.
const show = (state: AgentSessionState, props: Partial<AgentSessionViewProps> = {}) =>
  renderList(
    <GestureHandlerRootView>
      <AgentSessionView state={state} {...props} />
    </GestureHandlerRootView>,
  );

const input = () => screen.queryByPlaceholderText("Ask anything");

const failed = (isOffline: boolean) =>
  ({ cause: undefined, isOffline, kind: "failed", message: "The agent wasn't found" }) as const;

const conversation: readonly AIMessage[] = [user("u1", "What's the weather?"), reply("a1", "Sunny, 24°C.")];

describe("AgentSessionView", () => {
  it("shows the preview's conversation: the question, and the reply's markdown with its code", async () => {
    await show(AgentSessionState.preview({ reply: null }));
    // A view that dropped the messages, or the reply's markdown, fails here.
    expect(
      within(screen.getByTestId("ai-user-message")).getByText("How do I show a conversation with an agent in React?"),
    ).toBeTruthy();
    const answer = screen.getByTestId("ai-assistant-message");
    // Its inline code and its code block show without their backticks.
    expect(within(answer).getAllByText("AgentSessionState").length).toBeGreaterThan(0);
    expect(within(answer).queryByText(/`/)).toBeNull();
    await waitFor(() => expect(within(answer).getByText(/<AgentSessionView state=\{state\} \/>/)).toBeTruthy());
    expect(input()).toBeTruthy();
  });

  it("shows the empty state, and no messages, for a conversation without any", async () => {
    await show(AgentSessionState.preview({ messages: [], reply: null }));
    expect(screen.getByTestId("ai-session-empty")).toBeTruthy();
    expect(screen.queryByTestId("ai-user-message")).toBeNull();
    // The person can ask the first question.
    expect(input()).toBeTruthy();
  });

  it("shows why the session failed in place of the conversation, with a retry", async () => {
    await show(AgentSessionState.preview({ connection: failed(false), reply: null }));
    expect(screen.getByText("Couldn't connect")).toBeTruthy();
    expect(screen.getByText("The agent wasn't found")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
    expect(screen.queryByTestId("ai-message-list")).toBeNull();
    expect(input()).toBeNull();
  });

  it("says the device is offline, not the session's error, when that is why it failed", async () => {
    await show(AgentSessionState.preview({ connection: failed(true), reply: null }));
    expect(screen.getByText("You're offline")).toBeTruthy();
    expect(screen.queryByText("The agent wasn't found")).toBeNull();
  });

  it("shows the conversation under a banner while the device is offline", async () => {
    const state = AgentSessionState.preview({ messages: conversation, reply: null });
    await show(state);
    expect(screen.queryByText("You're offline. Messages will send when you're back.")).toBeNull();

    await update(() => state.state.partialNext({ isOffline: true }));
    expect(screen.getByText("You're offline. Messages will send when you're back.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
    expect(screen.getByText("Sunny, 24°C.")).toBeTruthy();
    expect(input()).toBeTruthy();
  });

  it("shows that it connects in place of an empty conversation, and over one it already has", async () => {
    const connecting = { kind: "connecting" } as const;
    const fresh = await show(AgentSessionState.preview({ connection: connecting, messages: [], reply: null }));
    // There's nothing to show yet, nor to ask in.
    expect(screen.getByText("Connecting…")).toBeTruthy();
    expect(screen.queryByTestId("ai-message-list")).toBeNull();
    expect(input()).toBeNull();
    fresh.unmount();

    // A conversation that reconnects keeps its messages, and the composer to write the next one.
    await show(AgentSessionState.preview({ connection: connecting, messages: conversation, reply: null }));
    expect(screen.getByText("Connecting…")).toBeTruthy();
    expect(screen.getByText("Sunny, 24°C.")).toBeTruthy();
    expect(input()).toBeTruthy();
  });

  it("asks a suggestion the person picks, and offers suggestions only while the conversation is empty", async () => {
    const state = AgentSessionState.preview({ messages: [], reply: null });
    await show(state, { suggestions: ["Where is my order?"] });
    const suggestions = screen.getByTestId("ai-suggestions");
    fireEvent.press(within(suggestions).getByRole("button", { name: "Where is my order?" }));

    expect(state.state.getLatestValue().messages.map(({ role, text }) => ({ role, text }))).toEqual([
      { role: "user", text: "Where is my order?" },
    ]);
    await update(() => undefined);
    expect(screen.queryByTestId("ai-suggestions")).toBeNull();
    state.interrupt();
  });

  it("offers its suggestions above the composer, where they ride the keyboard with it", async () => {
    await show(AgentSessionState.preview({ messages: [], reply: null }), { suggestions: ["Where is my order?"] });
    // Suggestions laid out apart from the composer's keyboard-sticky view stayed behind the keyboard.
    expect(within(screen.getByTestId("ai-composer-sticky")).getByTestId("ai-suggestions")).toBeTruthy();
  });

  it("asks a suggestion with the reasoning effort of the way to ask picked in the composer", async () => {
    const state = AgentSessionState.preview({ messages: [], reply: null });
    const createResponse = jest.spyOn(state, "createResponse");
    const option = thinkHarderChatOption(defaultAgentStrings);
    const WithOptions = (props: MessageComposerProps) => <MessageComposer {...props} chatOptions={[option]} />;
    await show(state, { componentFactory: { MessageComposer: WithOptions }, suggestions: ["Plan my trip"] });

    await act(async () => {
      fireEvent.press(screen.getByRole("button", { name: "Add attachments" }));
    });
    fireEvent.press(screen.getByRole("radio"));
    await waitFor(() => expect(screen.UNSAFE_getByType(Modal).props.visible).toBe(false));
    fireEvent.press(within(screen.getByTestId("ai-suggestions")).getByRole("button", { name: "Plan my trip" }));

    // A suggestion asked past the composer, as before, went without the effort the person picked.
    expect(option.reasoningEffort).toBeDefined();
    expect(createResponse).toHaveBeenCalledWith("Plan my trip", { reasoningEffort: option.reasoningEffort });
    state.interrupt();
  });

  it("shows no reply actions by default, and those of the ReplyActions slot when given", async () => {
    const plain = await show(AgentSessionState.preview({ messages: conversation, reply: null }));
    // A default that showed copy or rate buttons under every reply fails here.
    expect(screen.queryByRole("button", { name: "Share" })).toBeNull();
    expect(screen.queryByTestId("ai-reply-actions")).toBeNull();
    plain.unmount();

    await show(AgentSessionState.preview({ messages: conversation, reply: null }), {
      componentFactory: { ReplyActions: AIReplyActionsView },
    });
    // Share, as Copy needs the clipboard package an app installs.
    expect(await screen.findByRole("button", { name: "Share" })).toBeTruthy();
  });

  it("edits a question in its own composer", async () => {
    const state = AgentSessionState.preview({ messages: conversation, reply: null });
    // A session that can edit its questions, which the preview can't.
    state.canEdit = () => true;
    await show(state, { actions: ["edit"] });
    expect(input()?.props.value).toBe("");

    fireEvent.press(screen.getByRole("button", { name: "Edit" }));
    // A list handed a composer of its own would fill one nobody sees.
    expect(input()?.props.value).toBe("What's the weather?");
  });
});
