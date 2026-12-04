import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import { createElement } from "react";

import type { AgentChat, AgentChatMessage, AgentTransport } from "../src/chat.js";
import { Client, Tools } from "../src/index.js";
import { messageField } from "../src/message-field.js";
import {
  useAgentConversation,
  type AgentConversation,
  type AgentConversationApprover,
  type AgentConversationOptions,
} from "../src/react.js";
import { mounted, type Mounted } from "./mounted.js";
import { TestRouter } from "./router.js";
import { QUERY_PATH, channelPage, chatClient, until } from "./stream-chat.js";

/** What the kit's `fromStreamMessage` makes of a message, as far as these tests read it. */
interface Shown {
  readonly id: string;
  readonly assistant: boolean;
  readonly steps: readonly Record<string, unknown>[];
}

/** The kit's controller, as far as the hook drives it: made from what the hook hands it, and disposed. */
class Controller {
  disposed = false;
  shown: readonly Shown[] = [];
  private disconnect: (() => void) | undefined;

  constructor(
    readonly options: { transport: AgentTransport<Shown>; approver?: AgentConversationApprover },
    readonly chat: AgentChat<AgentChatMessage>,
  ) {}

  connect(): void {
    this.disconnect = this.options.transport.connect({
      isConnected: true,
      updateMessages: (messages) => {
        this.shown = messages;
      },
      updateHasOlderMessages: () => undefined,
      updateActivity: () => undefined,
    });
  }

  dispose(): void {
    this.disposed = true;
    this.disconnect?.();
  }
}

/** The kit's adapter: a message, and how to read each of its reasoning steps whole. */
function fromStreamMessage(message: AgentChatMessage, _options: { reasoningText: (messageId: string, stepId: string) => string | undefined }): Shown {
  return {
    id: message.id,
    assistant: messageField(message, "ai_generated") === true,
    steps: ((message as { attachments?: Record<string, unknown>[] }).attachments ?? []).filter((one) =>
      String(one["type"]).startsWith("ai_"),
    ),
  };
}

describe("useAgentConversation", () => {
  let router: TestRouter;
  let api: Client;
  let page: Mounted | undefined;
  /** What the hook answered on its latest render. */
  let made: AgentConversation<AgentChatMessage, Controller> | undefined;
  let controllers: Controller[];
  /** Each render: what it asked for, and what the hook answered. */
  let renders: { readonly agent: string; readonly sessionId: string | undefined; readonly made: typeof made }[];

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, customerId: "local" });
    // Incognito, so the conversation is read off the session's socket and needs no channel.
    router.serve("POST", "/v1/agents/sessions", {
      status: 201,
      body: {
        id: "sess_1",
        call_id: "",
        call_type: "agent",
        user_id: "jlahey",
        agent_id: "trips",
        state: "live",
        incognito: true,
        created_at: "2026-11-18T09:00:00Z",
      },
    });
    router.serve("POST", "/v1/agents/sessions/sess_1/responses", {
      status: 202,
      body: { id: "response-1", session_id: "sess_1", status: "running", created_at: "2026-11-18T09:00:00Z" },
    });
    made = undefined;
    controllers = [];
    renders = [];
  });

  afterEach(async () => {
    await page?.unmount();
    page = undefined;
    await router.stop();
  });

  function options(more: Partial<AgentConversationOptions<AgentChatMessage, Shown, Controller>> = {}) {
    return {
      adapt: fromStreamMessage,
      controller: (given: ConstructorParameters<typeof Controller>[0], chat: AgentChat<AgentChatMessage>) => {
        const controller = new Controller(given, chat);
        controllers.push(controller);
        return controller;
      },
      ...more,
    };
  }

  function Probe(props: { agent: string; options: AgentConversationOptions<AgentChatMessage, Shown, Controller> }) {
    made = useAgentConversation(api.agent(props.agent), props.options);
    renders.push({ agent: props.agent, sessionId: props.options.sessionId, made });
    return createElement("p", null, made ? "ready" : "opening");
  }

  function render(given: AgentConversationOptions<AgentChatMessage, Shown, Controller>, agent = "trips"): void {
    if (page) {
      page.render(createElement(Probe, { agent, options: given }));
    } else {
      page = mounted(createElement(Probe, { agent, options: given }));
    }
  }

  /** Asks the conversation the hook answered something, which opens its session. */
  async function ask(conversation: Controller) {
    conversation.connect();
    const sending = conversation.options.transport.send({ kind: "message", messageId: "m1", text: "Hello", attachments: [] });
    const connection = await router.socket();
    await sending;
    return connection;
  }

  it("opens a session of the agent with the app's tools once asked, and answers a call that asks first as the person chose", async () => {
    const tools = new Tools().register({
      name: "share_location",
      description: "Where the person is",
      approval: { title: "Share your location?" },
      run: () => "Lisbon",
    });
    render(options({ tools, approver: { userId: "jlahey", clientId: "install-1" } }));
    await page!.settle(() => made !== undefined);
    const { conversation } = made!;
    assert.equal(router.requestsTo("POST", "/v1/agents/sessions").length, 0, "nothing is opened for a conversation only looked at");

    conversation.connect();
    const sending = conversation.options.transport.send({ kind: "message", messageId: "m1", text: "Plan a weekend in Lisbon", attachments: [] });
    const connection = await router.socket();
    await sending;
    connection.send({ type: "responding", turn_id: "t1" });
    connection.send({ type: "tool_started", tool_call_id: "call_9", tool: "share_location", turn_id: "t1", started_at: "2026-11-18T09:00:01Z" });
    connection.send({ type: "tool_call", id: "call_9", name: "share_location", arguments: "{}", turn_id: "t1" });
    await until(() => conversation.shown.at(-1)?.steps[0]?.["status"] === "awaiting_approval", "the call never asked");

    assert.equal(conversation.shown.at(-1)?.assistant, true, "the kit's adapter made what the conversation shows");
    const approver = conversation.options.approver;
    assert.ok(approver, "the controller is handed the approver");
    assert.equal(approver.userId, "jlahey");
    assert.equal(approver.clientId, "install-1");
    await approver.decide({ id: "call_9" }, true);

    assert.deepEqual(await connection.next(), { type: "tool_approval", tool_call_id: "call_9", allowed: true, turn_id: "t1" });
    assert.deepEqual(
      await connection.next(),
      { type: "tool_result", tool_call_id: "call_9", turn_id: "t1", output: "Lisbon" },
      "the tool ran here, as one of the app's",
    );
  });

  it("hands the controller no approver when none is given, so the kit asks nobody", async () => {
    render(options());
    await page!.settle(() => made !== undefined);

    assert.equal("approver" in made!.conversation.options, false);
  });

  it("lets the conversation go on unmount: the controller is disposed and the session ended", async () => {
    render(options());
    await page!.settle(() => made !== undefined);
    const { chat, conversation } = made!;
    conversation.connect();
    const sending = conversation.options.transport.send({ kind: "message", messageId: "m1", text: "Hello", attachments: [] });
    const connection = await router.socket();
    await sending;

    await page!.unmount();
    page = undefined;

    assert.equal(conversation.disposed, true);
    assert.equal(chat.isClosed, true);
    assert.deepEqual(await connection.next(), { type: "close" }, "an incognito conversation ends when it is let go of");
  });

  it("still disposes of the controller on unmount when the app closed the chat itself, and shows none meanwhile", async () => {
    render(options());
    await page!.settle(() => made !== undefined);
    const { chat, conversation } = made!;

    await chat.close();
    render(options());
    assert.equal(made, undefined, "a chat the app closed is not shown, nor made again");
    assert.equal(controllers.length, 1);

    await page!.unmount();
    page = undefined;
    assert.equal(conversation.disposed, true, "the kit's controller lets go of what it follows");
  });

  it("keeps the conversation through a render with new options, and makes a new one for another session id", async () => {
    render(options());
    await page!.settle(() => made !== undefined);
    const first = made!;

    render(options({ approver: { userId: "jlahey", clientId: "install-1" } }));
    assert.equal(made, first, "options made afresh on each render are not a new conversation");
    assert.equal(controllers.length, 1);

    render(options({ sessionId: "sess_2" }));
    await page!.settle(() => made !== undefined && made !== first);

    assert.equal(first.conversation.disposed, true, "the last conversation is let go of");
    assert.equal(first.chat.isClosed, true);
    assert.equal(made!.chat.id, "sess_2");
    assert.equal(
      renders.some((one) => one.sessionId === "sess_2" && one.made === first),
      false,
      "the last conversation is never shown under the new id, not even until the next is made",
    );
  });

  it("keeps a new conversation going when the app passes back the id its session was given, and starts afresh once it is cleared", async () => {
    render(options());
    await page!.settle(() => made !== undefined);
    const first = made!;
    const connection = await ask(first.conversation);
    assert.equal(first.chat.id, "sess_1");

    render(options({ sessionId: "sess_1" }));
    await new Promise((resolve) => setTimeout(resolve, 20));

    assert.equal(made, first, "the conversation the person is in, its reply on its way, is the same one");
    assert.equal(first.conversation.disposed, false);
    assert.equal(controllers.length, 1);
    assert.equal(renders.at(-1)?.made, first, "not even one render without it");

    const cleared = renders.length;
    render(options());
    await page!.settle(() => made !== undefined && made !== first);

    assert.equal(first.conversation.disposed, true, "a cleared id is a new conversation");
    assert.deepEqual(await connection.next(), { type: "close" });
    assert.equal(
      renders.slice(cleared).some((one) => one.made === first),
      false,
      "the last conversation is never shown once the id is cleared",
    );
  });

  it("creates the session with the app's options beside its tools, and asks with the transport's options", async () => {
    const tools = new Tools().register({ name: "share_location", description: "Where the person is", run: () => "Lisbon" });
    render(
      options({
        tools,
        session: { incognito: true, title: "Lisbon" },
        transport: { reasoningEffort: (option) => (option?.id === "think_harder" ? "high" : undefined) },
      }),
    );
    await page!.settle(() => made !== undefined);
    const { conversation } = made!;
    conversation.connect();
    const sending = conversation.options.transport.send({
      kind: "message",
      messageId: "m1",
      text: "Plan a weekend",
      attachments: [],
      chatOption: { id: "think_harder" },
    });
    await router.socket();
    await sending;

    const created = router.requestsTo("POST", "/v1/agents/sessions")[0]?.body as Record<string, unknown>;
    assert.equal(created["incognito"], true);
    assert.equal(created["title"], "Lisbon");
    assert.equal((created["tools"] as { name: string }[])[0]?.name, "share_location", "the tools still go with them");
    const asked = router.requestsTo("POST", "/v1/agents/sessions/sess_1/responses")[0]?.body as Record<string, unknown>;
    assert.equal(asked["reasoning_effort"], "high");
  });

  it("opens the session the app's own way when it gives one, and hands the controller the chat", async () => {
    const opened: (string | undefined)[] = [];
    render(
      options({
        sessionId: "sess_1",
        open: (id) => {
          opened.push(id);
          return api.agent("trips").sessions.create();
        },
      }),
    );
    await page!.settle(() => made !== undefined);
    const { chat, conversation } = made!;
    assert.equal(controllers[0]?.chat, chat, "the controller is made with the conversation's chat");

    await ask(conversation);

    assert.deepEqual(opened, ["sess_1"]);
    assert.equal(router.requestsTo("POST", "/v1/agents/sessions").length, 1, "opened as the app said, not attached to sess_1");
  });

  it("reads a channel the conversation follows a page of the app's size at a time", async () => {
    router.serve("POST", QUERY_PATH, channelPage([]));
    const streamChat = await chatClient(router.url);
    render(options({ sessionId: "sess_1", pageSize: 7 }));
    await page!.settle(() => made !== undefined);

    await made!.chat.follow(streamChat.channel("agent", "support-1"));

    const query = router.requestsTo("POST", QUERY_PATH)[0]?.body as { messages?: { limit?: number } };
    assert.equal(query.messages?.limit, 7);
  });

  it("makes another conversation for another agent, and the next question opens that agent's session", async () => {
    render(options());
    await page!.settle(() => made !== undefined);
    const first = made!;

    render(options(), "sales");
    await page!.settle(() => made !== undefined && made !== first);

    assert.equal(first.conversation.disposed, true);
    assert.equal(
      renders.some((one) => one.agent === "sales" && one.made === first),
      false,
      "the first agent's conversation is never shown for the second",
    );
    await ask(made!.conversation);
    const created = router.requestsTo("POST", "/v1/agents/sessions");
    assert.equal(created.length, 1);
    assert.equal((created[0]?.body as Record<string, unknown>)["agent"], "sales");
  });
});
