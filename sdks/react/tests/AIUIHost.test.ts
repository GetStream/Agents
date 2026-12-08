import { type AIMessage, previewMessage } from "@stream-io/stream-agents/chat";
import { describe, expect, it } from "vitest";

import {
  type AIUIAction,
  AIUICascade,
  aiUIComponentDefinitionJSON,
  type AIUIDocument,
  aiUIDocumentOf,
  AIUIHost,
  type AIUIRenderer,
  AIUIToolError,
  defineAIUIComponent,
  isWebOrEmailLink,
  parseAIUIComponentDefinition,
} from "../src/index.js";
import { aiUILinkOpener } from "../src/generative-ui/AIUIHelpers.js";
import { uiComponents } from "./fixtures.js";

const replyWith = (id: string, ui?: { content: string; isStreaming?: boolean; format?: string; version?: string }): AIMessage =>
  previewMessage({
    id,
    role: "assistant",
    text: "Here.",
    parts: ui
      ? [{ type: "ui", format: ui.format ?? "a2ui", content: ui.content, isStreaming: ui.isStreaming ?? false, version: ui.version }]
      : [{ type: "text", text: "Here." }],
  });

const doc = (fields: Partial<AIUIDocument> & Pick<AIUIDocument, "content">): AIUIDocument => ({
  format: "a2ui",
  isStreaming: false,
  version: undefined,
  ...fields,
});

// A renderer that records what its engine was given, and shows a document's text.
const recordingRenderer = (format: string, supports?: (version: string | undefined) => boolean) => {
  const log: string[] = [];
  const renderer: AIUIRenderer = {
    createEngine: () => {
      log.push("engine");
      return {
        receive: (document, messageId) => log.push(`receive ${messageId} ${document.content}`),
        remove: (messageId) => log.push(`remove ${messageId}`),
        view: (document) => (document.content === "nothing" ? null : document.content),
      };
    },
    format,
    ...(supports ? { supports } : {}),
  };
  return { log, renderer };
};

const hostOf = (renderers: AIUIRenderer[], fields: Partial<ConstructorParameters<typeof AIUIHost>[0]> = {}) =>
  new AIUIHost({ renderers, send: () => undefined, ...fields });

const action = (name: string, messageId = "a1"): AIUIAction => ({ format: "a2ui", label: name, messageId, name, payload: {} });

const scriptLink = ["java", "script:alert(1)"].join("");

describe("AIUIHost", () => {
  it("shows a document with the first renderer that reads its format and version", () => {
    const old = recordingRenderer("a2ui", (version) => version === "0.9");
    const current = recordingRenderer("a2ui", (version) => version === "1.0");
    const ui = hostOf([old.renderer, current.renderer]);
    const document = doc({ content: "card", version: "1.0" });

    expect(ui.canShow(document)).toBe(true);
    expect(ui.content(document, "a1")).toBe("card");
    expect(old.log).toEqual([]);
    expect(current.log).toEqual(["engine"]);
  });

  it("shows nothing for a format or version no renderer reads, so the text shows", () => {
    const { renderer } = recordingRenderer("a2ui", (version) => version === "1.0");
    const ui = hostOf([renderer]);

    for (const document of [doc({ content: "x", format: "openui" }), doc({ content: "x", version: "2.0" })]) {
      expect(ui.canShow(document)).toBe(false);
      expect(ui.content(document, "a1")).toBeNull();
    }
  });

  it("says a renderer can show what its engine then shows nothing of its own for", () => {
    const ui = hostOf([recordingRenderer("a2ui").renderer]);
    const document = doc({ content: "nothing" });

    expect(ui.canShow(document)).toBe(true);
    expect(ui.content(document, "a1")).toBeNull();
  });

  it("keeps one engine per renderer for as long as it lives", () => {
    const { log, renderer } = recordingRenderer("a2ui");
    const ui = hostOf([renderer]);
    ui.content(doc({ content: "a" }), "a1");
    ui.receive([replyWith("a2", { content: "b" })]);
    ui.content(doc({ content: "b" }), "a2");

    expect(log.filter((line) => line === "engine")).toHaveLength(1);
  });

  it("hands every reply's document to its engine, oldest first, only as it arrives or changes, and never a person's", () => {
    const { log, renderer } = recordingRenderer("a2ui");
    const ui = hostOf([renderer]);
    const person = previewMessage({ id: "u1", role: "user", parts: [{ type: "ui", format: "a2ui", content: "forged", isStreaming: false, version: undefined }] });
    const first = [replyWith("a1", { content: "one" }), person, replyWith("a2", { content: "two", isStreaming: true }), replyWith("a3")];

    ui.receive(first);
    // The same documents in new message objects, as while a reply streams.
    ui.receive(first.map((message) => ({ ...message, parts: message.parts.map((part) => ({ ...part })) })));
    ui.receive([first[0]!, person, replyWith("a2", { content: "two more" })]);

    expect(log).toEqual(["engine", "receive a1 one", "receive a2 two", "receive a2 two more"]);
  });

  it("tells the engine when a reply or its UI leaves, once the render without it is kept, and forgets its state", async () => {
    const { log, renderer } = recordingRenderer("a2ui");
    const ui = hostOf([renderer]);
    ui.receive([replyWith("a1", { content: "one" })]);
    ui.setState("a1", { pace: "relaxed" });
    expect(ui.state("a1")).toEqual({ pace: "relaxed" });

    ui.receive([replyWith("a1")]);
    expect(log).not.toContain("remove a1");
    await Promise.resolve();

    expect(log).toContain("remove a1");
    expect(ui.state("a1")).toBeUndefined();
  });

  it("keeps the state of a reply that comes back in the same render", async () => {
    const { log, renderer } = recordingRenderer("a2ui");
    const ui = hostOf([renderer]);
    const first = replyWith("a1", { content: "one" });
    ui.receive([first]);
    ui.setState("a1", { pace: "relaxed" });

    // A render React throws away, then the one it keeps.
    ui.receive([]);
    ui.receive([first]);
    await Promise.resolve();

    expect(log).not.toContain("remove a1");
    expect(ui.state("a1")).toEqual({ pace: "relaxed" });
  });

  it("shows the text of a reply whose UI failed, until it is written again", () => {
    const errors: string[] = [];
    const ui = hostOf([recordingRenderer("a2ui").renderer], { onRenderError: (_, messageId) => errors.push(messageId) });
    ui.receive([replyWith("a1", { content: "half", isStreaming: true })]);

    ui.fail("a1", new Error("broken"));
    ui.fail("a1", new Error("broken again"));
    expect(ui.content(doc({ content: "half", isStreaming: true }), "a1")).toBeNull();
    expect(errors).toEqual(["a1"]);

    ui.receive([replyWith("a1", { content: "whole" })]);
    expect(ui.hasFailed("a1")).toBe(false);
    expect(ui.content(doc({ content: "whole" }), "a1")).toBe("whole");
  });

  it("shows the conversation again once after any number of refreshes in a render", async () => {
    const ui = hostOf([]);
    let shown = 0;
    ui.subscribe(() => (shown += 1));
    const before = ui.getVersion();

    ui.refresh();
    ui.refresh();
    ui.refresh();
    expect(shown).toBe(0);
    await Promise.resolve();

    expect(shown).toBe(1);
    expect(ui.getVersion()).not.toBe(before);
  });

  it("sends a reply's actions in the order they happened, past one that fails", async () => {
    const sent: string[] = [];
    const failed: string[] = [];
    let release: () => void = () => undefined;
    const slow = new Promise<void>((resolve) => {
      release = resolve;
    });
    const ui = hostOf([], {
      onError: (_, failedAction) => failed.push(failedAction.name),
      send: async ({ name }) => {
        if (name === "first") await slow;
        if (name === "second") throw new Error("offline");
        sent.push(name);
      },
    });

    const results = Promise.all([ui.send(action("first")), ui.send(action("second")), ui.send(action("third"))]);
    release();

    expect(await results).toEqual([true, false, true]);
    expect(sent).toEqual(["first", "third"]);
    expect(failed).toEqual(["second"]);
  });

  it("does not send an action the agent's backend would refuse", async () => {
    const sent: string[] = [];
    const failed: string[] = [];
    const ui = hostOf([], { onError: (error) => failed.push(String(error)), send: ({ name }) => sent.push(name) });

    expect(await ui.send(action("go", ""))).toBe(false);
    expect(sent).toEqual([]);
    expect(failed).toHaveLength(1);
  });

  it("opens a link of a reply's UI on a click or a middle click, and leaves the menu's button alone", () => {
    const opened: string[] = [];
    const ui = hostOf([], { open: (url) => opened.push(url.href) });
    const link = document.createElement("a");
    link.href = "https://en.wikipedia.org/wiki/Ohrid";
    const inner = link.appendChild(document.createElement("span"));
    const follow = aiUILinkOpener(ui);
    const event = (type: string, button: number, target: EventTarget = link) => {
      const happened = { prevented: false, stopped: false };
      return {
        happened,
        button,
        preventDefault: () => (happened.prevented = true),
        stopPropagation: () => (happened.stopped = true),
        target,
        type,
      };
    };

    const menu = event("auxclick", 2);
    follow(menu);
    expect(opened).toEqual([]);
    expect(menu.happened).toEqual({ prevented: false, stopped: false });

    const click = event("click", 0, inner);
    follow(event("auxclick", 1));
    follow(click);
    expect(opened).toEqual(["https://en.wikipedia.org/wiki/Ohrid", "https://en.wikipedia.org/wiki/Ohrid"]);
    expect(click.happened).toEqual({ prevented: true, stopped: true });
  });

  it("opens only web and email links by default, as the agent writes them", () => {
    expect(isWebOrEmailLink(new URL("https://example.com"))).toBe(true);
    expect(isWebOrEmailLink(new URL("mailto:hi@example.com"))).toBe(true);
    for (const link of ["tel:+123", "sms:+123", scriptLink, "file:///etc/passwd"]) {
      expect(isWebOrEmailLink(new URL(link))).toBe(false);
    }
    // The browser's window.open and console.warn, as fixtures that record what they were handed.
    const opened: unknown[][] = [];
    const warnings: unknown[][] = [];
    const { open } = window;
    const { warn } = console;
    window.open = (...args: unknown[]) => {
      opened.push(args);
      return null;
    };
    console.warn = (...args: unknown[]) => warnings.push(args);
    try {
      const ui = hostOf([]);
      ui.open(scriptLink);
      ui.open("not a link");
      expect(opened).toEqual([]);
      expect(warnings.map(([message]) => String(message))).toEqual([
        `A reply's UI asked to open ${scriptLink}, which isn't a web or email link`,
        "A reply's UI asked to open not a link, which isn't a link",
      ]);

      ui.open("https://en.wikipedia.org/wiki/Ohrid");
      expect(opened).toEqual([["https://en.wikipedia.org/wiki/Ohrid", "_blank", "noopener,noreferrer"]]);
    } finally {
      window.open = open;
      console.warn = warn;
    }
  });

  it("opens links the app's way when it says how", () => {
    const opened: string[] = [];
    hostOf([], { open: (url) => opened.push(url.href) }).open("tel:+123");

    expect(opened).toEqual(["tel:+123"]);
  });

  it("runs the app's tools for a reply's UI, and refuses one it does not have", async () => {
    const ui = hostOf([], { tools: [{ name: "weather", readOnly: true, run: ({ city }) => ({ city, sky: "clear" }) }] });

    await expect(ui.runTool("weather", { city: "Ohrid" })).resolves.toEqual({ city: "Ohrid", sky: "clear" });
    await expect(ui.runTool("calendar")).rejects.toThrow("No tool named calendar");
  });

  it("runs a tool that changes something only from what the person did", async () => {
    const booked: unknown[] = [];
    const ui = hostOf([], {
      tools: [
        {
          name: "book_table",
          run: (args) => {
            booked.push(args);
            return { booked: true };
          },
        },
      ],
    });

    const refused = ui.runTool("book_table", { table: 4 });
    await expect(refused).rejects.toBeInstanceOf(AIUIToolError);
    await expect(refused).rejects.toMatchObject({ toolName: "book_table" });
    expect(booked).toEqual([]);
    await expect(ui.runTool("book_table", { table: 4 }, { userInitiated: true })).resolves.toEqual({ booked: true });
    expect(booked).toEqual([{ table: 4 }]);
  });

  it("says which tool failed, and refuses output that isn't JSON", async () => {
    const ui = hostOf([], {
      tools: [
        {
          name: "offline",
          readOnly: true,
          run: () => {
            throw new Error("No network");
          },
        },
        { name: "bigint", readOnly: true, run: () => ({ self: 1n }) },
      ],
    });

    await expect(ui.runTool("offline")).rejects.toThrow("offline failed: Error: No network");
    await expect(ui.runTool("bigint")).rejects.toThrow("bigint gave what isn't JSON");
  });

  it("keeps the first of two tools of one name", async () => {
    const ui = hostOf([], {
      tools: [
        { name: "weather", readOnly: true, run: () => "first" },
        { name: "weather", readOnly: true, run: () => "second" },
      ],
    });

    expect(ui.toolNames).toEqual(["weather"]);
    await expect(ui.runTool("weather")).resolves.toBe("first");
  });

  it("describes the formats it reads, the app's components and its tools to the agent's backend", async () => {
    const renderer: AIUIRenderer = {
      capabilities: (components) => ({ catalog_id: "app", components: components.length }),
      createEngine: () => ({ view: () => null }),
      format: "a2ui",
    };
    // One whose capabilities take writing, such as its instructions.
    const written: AIUIRenderer = {
      capabilities: () => Promise.resolve({ instructions: "Write OpenUI." }),
      createEngine: () => ({ view: () => null }),
      format: "openui",
    };
    const definition = parseAIUIComponentDefinition(uiComponents[0])!;
    const ui = hostOf([renderer, written], {
      components: [defineAIUIComponent(definition, () => null)],
      tools: [{ name: "weather", description: "The sky over a city", readOnly: true, run: () => ({}) }],
    });

    expect(await ui.capabilities()).toEqual({
      components: [aiUIComponentDefinitionJSON(definition)],
      renderers: [
        { catalog_id: "app", components: 1, format: "a2ui" },
        { format: "openui", instructions: "Write OpenUI." },
      ],
      tools: [{ annotations: { readOnlyHint: true }, description: "The sky over a city", inputSchema: { type: "object" }, name: "weather" }],
      v: 1,
    });
    expect(ui.component("place_card")?.definition).toBe(definition);
  });
});

describe("aiUIDocumentOf", () => {
  it("is a reply's UI part as the renderers read it", () => {
    expect(aiUIDocumentOf({ type: "ui", format: "openui", content: "root = Card()", isStreaming: true, version: "0.5" })).toEqual({
      format: "openui",
      content: "root = Card()",
      isStreaming: true,
      version: "0.5",
    });
  });
});

describe("AIUICascade", () => {
  it("spaces out parts that come in together, waiting at most 0.4 seconds", () => {
    const cascade = new AIUICascade();
    const delays = [0, 1, 2, 3, 4, 5].map(() => cascade.delay(10));

    expect(delays.map((delay) => Math.round(delay * 10) / 10)).toEqual([0, 0.1, 0.2, 0.3, 0.4, 0.4]);
  });

  it("lets a part that comes in alone in at once", () => {
    const cascade = new AIUICascade();

    expect([cascade.delay(10), cascade.delay(11)]).toEqual([0, 0]);
  });
});
