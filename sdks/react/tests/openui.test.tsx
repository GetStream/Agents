import { act } from "react";
import { beforeAll, describe, expect, it } from "vitest";

import { createOpenUIRenderer, OPENUI_FENCE, type OpenUIError, openUIInstructions, type OpenUIRendererOptions } from "../src/openui.js";
import { OpenUIEngine } from "../src/openui/OpenUIRenderer.js";
import {
  type AIUIAction,
  type AIUIClientTool,
  AIUIHost,
  defineAIUIComponent,
  parseAIUIComponentDefinition,
} from "../src/index.js";
import { allByTestId, byRole, byText, conversation, pageText, question, replyWithUI } from "./a2ui-conversation.js";
import { uiComponents } from "./a2ui-ohrid.js";
import { ohridProgram } from "./openui-ohrid.js";
import { click, render, typeInto, waitFor } from "./render.js";

const runtime = () => import("../src/openui/runtime.js");

// The renderer loads OpenUI's runtime the first time it shows a program. Loaded inside the first
// test, it ate that test's `waitFor`: on a CI runner the cold import takes longer than its 3 s.
beforeAll(async () => {
  await runtime();
}, 30_000);

const definitionOf = (name: string) => {
  const definition = parseAIUIComponentDefinition(uiComponents.find((component) => component.name === name));
  if (!definition) throw new Error(`no ${name}`);
  return definition;
};

const placeCard = defineAIUIComponent<{ note?: string; title: string }>(definitionOf("place_card"), ({ args, context }) => (
  <button
    data-testid="place-card"
    onClick={() => context.emit("ask_about", `Tell me more about ${args.title}`, { title: args.title })}
    type="button"
  >
    {args.title}
    {args.note ? ` (${args.note})` : ""}
  </button>
));

const tripMap = defineAIUIComponent<{ places: { name: string }[] }>(definitionOf("trip_map"), ({ args }) => (
  <p data-testid="trip-map">{args.places.map(({ name }) => name).join(", ")}</p>
));

const calendarCheck = defineAIUIComponent<{ end: Date; start: Date }>(definitionOf("calendar_check"), ({ args }) => (
  <p data-testid="calendar-check">
    {args.start.getDate()}–{args.end.getDate()}
  </p>
));

const setup = (options: OpenUIRendererOptions = {}) => {
  const sent: AIUIAction[] = [];
  const errors: OpenUIError[] = [];
  const opened: URL[] = [];
  const ui = new AIUIHost({
    components: [placeCard, tripMap, calendarCheck],
    open: (url) => opened.push(url),
    renderers: [createOpenUIRenderer({ ...options, onError: (error) => errors.push(error) })],
    send: (action) => {
      sent.push(action);
    },
  });
  return { errors, opened, sent, ui };
};

const replyWith = (program: string, { isStreaming = false, text = "A weekend in Ohrid." } = {}) =>
  replyWithUI("openui", program, { isStreaming, text });

const show = (ui: AIUIHost, program: string, options: { isStreaming?: boolean; text?: string } = {}) =>
  render(conversation([question, replyWith(program, options)], ui));

// Lets the reports queued in microtasks, after a render, arrive.
const reportsArrive = () => act(async () => undefined);

// OpenUI's Tabs open on the press of the primary button, as Radix's do.
const press = (element: Element) =>
  act(() => {
    element.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, button: 0, cancelable: true }));
  });

describe("a reply written in OpenUI", () => {
  it("shows the Ohrid plan with OpenUI's chat library and the app's components", async () => {
    const { errors, ui } = setup();
    show(ui, ohridProgram);

    await waitFor(() => expect(allByTestId("trip-map")[0]?.textContent).toContain("Church of St. John at Kaneo"));
    expect(allByTestId("calendar-check")[0]?.textContent).toBe("14–15");
    expect(pageText()).toContain("A weekend in Ohrid");
    expect(pageText()).toContain("Two easy days by the lake");
    expect(byText("Find a hotel by the lake")).toBeDefined();
    // The UI shows in place of the reply's text.
    expect(pageText()).not.toContain("A weekend in Ohrid.");
    expect(errors).toEqual([]);
  });

  it("tells the agent what the person chose and submitted, in their words", async () => {
    const { sent, ui } = setup();
    show(ui, ohridProgram);

    click(await waitFor(() => byText("Packed")));
    click(byRole("button", "Update the plan"));
    await waitFor(() => expect(sent).toHaveLength(1));
    // The person's message is what the button they pressed says; what the program wrote for
    // the agent goes with it.
    expect(sent[0]).toMatchObject({
      format: "openui",
      label: "Update the plan",
      messageId: "a1",
      name: "continue_conversation",
      payload: { form: "refine", message: "Update the plan with my choices" },
    });
    expect(JSON.stringify(sent[0]?.payload.values)).toContain("packed");

    click(byText("Where should we eat?"));
    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent[1]).toMatchObject({ label: "Where should we eat?", name: "continue_conversation" });
    expect(sent[1]?.payload).not.toHaveProperty("values");
  });

  it("places the app's components where the agent wrote them, and they report their events", async () => {
    const { sent, ui } = setup();
    show(ui, ohridProgram);

    // OpenUI opens the tab written last; Saturday's places are on the first.
    press(await waitFor(() => byRole("tab", "Saturday")));
    const plaosnik = await waitFor(() => {
      const card = allByTestId("place-card").find((found) => found.textContent?.startsWith("Plaošnik"));
      if (!card) throw new Error("no Plaošnik");
      return card;
    });
    expect(plaosnik.textContent).toBe("Plaošnik (1 hour)");
    click(plaosnik);
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toEqual({
      format: "openui",
      label: "Tell me more about Plaošnik",
      messageId: "a1",
      name: "ask_about",
      payload: { component: "place_card", title: "Plaošnik" },
    });
  });

  it("opens links the way the host allows", async () => {
    const { opened, ui } = setup();
    show(
      ui,
      [
        "root = Card([intro, read])",
        'intro = TextContent("Read [about Ohrid](https://en.wikipedia.org/wiki/Ohrid) first.")',
        'read = Buttons([Button("Read about Ohrid", @OpenUrl("https://en.wikipedia.org/wiki/Ohrid"))])',
      ].join("\n"),
    );

    const link = await waitFor(() => byRole("link", "about Ohrid"));
    let followed = true;
    act(() => {
      followed = link.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    });
    // The browser does not follow it: the host opened it.
    expect(followed).toBe(false);
    expect(opened).toEqual([new URL("https://en.wikipedia.org/wiki/Ohrid")]);

    click(byRole("button", "Read about Ohrid"));
    await waitFor(() => expect(opened).toHaveLength(2));
    expect(opened[1]).toEqual(new URL("https://en.wikipedia.org/wiki/Ohrid"));
  });

  it("keeps what the person chose when the reply shows again", async () => {
    const { ui } = setup();
    const { unmount } = show(ui, ohridProgram);
    click(await waitFor(() => byText("Packed")));
    await waitFor(() => expect(JSON.stringify(ui.state("a1"))).toContain("packed"));
    unmount();

    show(ui, ohridProgram);
    await waitFor(() => byText("Packed"));
    expect(JSON.stringify(ui.state("a1"))).toContain("packed");
  });

  it("follows a program as the agent writes it, and says what is wrong once it is written", async () => {
    const { errors, ui } = setup();
    const lines = ohridProgram.split("\n");
    const { rerender, unmount } = show(ui, lines.slice(0, 3).join("\n"), { isStreaming: true });
    await waitFor(() => expect(pageText()).toContain("A weekend in Ohrid"));
    await reportsArrive();
    // What a program still being written lacks is still coming.
    expect(errors).toEqual([]);

    const wrong = `${lines.slice(0, 3).join("\n")}\nmap = Globe("Ohrid")`;
    rerender(conversation([question, replyWith(wrong, { isStreaming: true })], ui));
    rerender(conversation([question, replyWith(wrong)], ui));
    await waitFor(() => expect(errors.length).toBeGreaterThan(0));
    await reportsArrive();
    const reported = [...errors];
    // Each error once, though both OpenUI and the reply's being written say it.
    expect(new Set(reported.map((error) => JSON.stringify(error))).size).toBe(reported.length);
    rerender(conversation([question, replyWith(wrong)], ui));
    expect(pageText()).toContain("Two easy days by the lake");
    // Nor again when the reply shows again, such as after scrolling away from it.
    unmount();
    show(ui, wrong);
    await waitFor(() => expect(pageText()).toContain("Two easy days by the lake"));
    await reportsArrive();
    expect(errors).toEqual(reported);
  });
});

describe("a reply whose OpenUI draws nothing", () => {
  it("shows the reply's text once it is written, from history too", async () => {
    const { ui } = setup();
    show(ui, "Here is your weekend:\n\n- Saturday: the old town\n- Sunday: the lake", {
      text: "A weekend in Ohrid, in words.",
    });
    await waitFor(() => expect(byText("A weekend in Ohrid, in words.")).toBeDefined());
  });
});

describe("what is wrong with the renderer rather than a reply", () => {
  it("is told without a reply's id, such as an app's component whose name OpenUI has", async () => {
    const told: { code: string; messageId: string | undefined }[] = [];
    const card = defineAIUIComponent({ ...definitionOf("place_card"), name: "card" }, () => null);
    const ui = new AIUIHost({
      components: [card],
      renderers: [createOpenUIRenderer({ onError: ({ code }, messageId) => told.push({ code, messageId }) })],
      send: () => undefined,
    });
    show(ui, 'root = Card([TextContent("A weekend in Ohrid")])');
    await waitFor(() => expect(told).toContainEqual({ code: "component-name-taken", messageId: undefined }));
  });
});

describe("the app's page", () => {
  it("keeps OpenUI's development inspector off it", async () => {
    const { ui } = setup();
    show(ui, ohridProgram);
    await waitFor(() => expect(allByTestId("trip-map")).toHaveLength(1));
    expect((globalThis as Record<symbol, unknown>)[Symbol.for("openui.devtools.autoMount")]).toBe(true);
    expect(document.querySelector("[data-openui-devtools-auto-mount]")).toBeNull();
  });
});

describe("OpenUI actions", () => {
  const engineSending = (sent: AIUIAction[], errors: { code: string; messageId: string | undefined }[] = []) =>
    new OpenUIEngine(new AIUIHost({ renderers: [], send: (action) => void sent.push(action) }), {
      onError: ({ code }, messageId) => errors.push({ code, messageId }),
    });

  it("leaves what the person typed in a password field out of what goes to the agent", async () => {
    const { actOn } = await runtime();
    const sent: AIUIAction[] = [];
    actOn(
      engineSending(sent),
      "a1",
      {
        formName: "sign_in",
        formState: {
          sign_in: {
            email: { componentType: "Input", value: "ana@example.com" },
            password: { componentType: "Input", value: "hunter2" },
          },
        },
        humanFriendlyMessage: "Sign in as ana with hunter2",
        params: { context: { echo: "hunter2", plan: "weekend" } },
        type: "continue_conversation",
      },
      {
        pressed: { at: Date.now(), words: "Sign in" },
        secrets: { fields: new Set(["password"]), variables: new Set() },
      },
    );
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({ label: "Sign in" });
    expect(sent[0]?.payload).toEqual({
      context: { echo: "", plan: "weekend" },
      form: "sign_in",
      message: "Sign in as ana with",
      values: { sign_in: { email: { componentType: "Input", value: "ana@example.com" } } },
    });
    expect(JSON.stringify(sent[0])).not.toContain("hunter2");
  });

  it("leaves a password out of the words of the control the person pressed", async () => {
    const { actOn } = await runtime();
    const sent: AIUIAction[] = [];
    actOn(
      engineSending(sent),
      "a1",
      {
        formName: "sign_in",
        formState: { sign_in: { password: { componentType: "Input", value: "hunter2" } } },
        humanFriendlyMessage: "",
        params: {},
        type: "continue_conversation",
      },
      {
        pressed: { at: Date.now(), words: "Sign in with hunter2" },
        secrets: { fields: new Set(["password"]), variables: new Set() },
      },
    );
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.label).toBe("Sign in with ");
    expect(JSON.stringify(sent[0])).not.toContain("hunter2");
  });

  it("keeps a password the person types out of the action and of what the host keeps", async () => {
    const { sent, ui } = setup();
    show(
      ui,
      [
        "root = Card([f])",
        'f = Form("sign_in", b, [c1, c2])',
        'c1 = FormControl("Email", Input("email", "Email"))',
        'c2 = FormControl("Password", Input("password", "Password", "password"))',
        'b = Buttons([Button("Sign in", Action([@ToAssistant("Sign me in")]), "primary")])',
      ].join("\n"),
    );
    const email = (await waitFor(() => byRole("textbox"))) as HTMLInputElement;
    const password = document.querySelector<HTMLInputElement>('input[type="password"]');
    if (!password) throw new Error("no password field");
    typeInto(email, "ana@example.com");
    typeInto(password, "hunter2");
    click(byRole("button", "Sign in"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.label).toBe("Sign in");
    expect(JSON.stringify(sent[0])).toContain("ana@example.com");
    expect(JSON.stringify(sent[0])).not.toContain("hunter2");
    expect(JSON.stringify(ui.state("a1") ?? {})).not.toContain("hunter2");
  });

  it("keeps a password bound to a $variable out of an action that sends it as context", async () => {
    const { sent, ui } = setup();
    show(
      ui,
      [
        '$pw = ""',
        "root = Card([f])",
        'f = Form("sign_in", b, [c0, c1])',
        'c1 = FormControl("Password", Input("password", "Password", "password", null, $pw))',
        'c0 = FormControl("Email", Input("email", "Email"))',
        'b = Buttons([Button("Sign in", Action([@ToAssistant("Sign me in", {pw: $pw, plan: "weekend"})]), "primary")])',
      ].join("\n"),
    );
    const password = await waitFor(() => {
      const found = document.querySelector<HTMLInputElement>('input[type="password"]');
      if (!found) throw new Error("no password field");
      return found;
    });
    typeInto(password, "hunter2");
    typeInto(byRole("textbox") as HTMLInputElement, "ana@example.com");
    click(byRole("button", "Sign in"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(JSON.stringify(sent[0]?.payload)).toContain("weekend");
    expect(JSON.stringify(sent[0])).not.toContain("hunter2");
    expect(JSON.stringify(ui.state("a1") ?? {})).not.toContain("hunter2");
  });

  it("sends no action the library defines but the agent can't take, and says so", async () => {
    const { actOn } = await runtime();
    const sent: AIUIAction[] = [];
    const errors: { code: string; messageId: string | undefined }[] = [];
    actOn(engineSending(sent, errors), "a1", {
      humanFriendlyMessage: "Delete everything",
      params: {},
      type: "delete_all",
    });
    await waitFor(() => expect(errors).toEqual([{ code: "unknown-action", messageId: "a1" }]));
    expect(sent).toEqual([]);
  });
});

describe("the app's tools in a program", () => {
  const engineWith = (tools: AIUIClientTool[]) => new OpenUIEngine(new AIUIHost({ renderers: [], send: () => undefined, tools }), {});

  it("runs one that changes something only while the person acts", async () => {
    const { hostToolProvider } = await runtime();
    const booked: unknown[] = [];
    let acting = false;
    const provider = hostToolProvider(
      engineWith([{ name: "book_table", run: (args) => (booked.push(args), { booked: true }) }]),
      () => acting,
    );
    await expect(provider.book_table?.({ table: 4 })).rejects.toThrow(
      "changes something, so it runs only from something the person did",
    );
    expect(booked).toEqual([]);
    acting = true;
    await expect(provider.book_table?.({ table: 4 })).resolves.toEqual({ booked: true });
    expect(booked).toEqual([{ table: 4 }]);
  });

  it("runs one that changes something from a tap on the reply's button", async () => {
    const booked: unknown[] = [];
    const ui = new AIUIHost({
      renderers: [createOpenUIRenderer()],
      send: () => undefined,
      tools: [{ name: "book_table", run: (args) => (booked.push(args), { booked: true }) }],
    });
    show(
      ui,
      [
        'booking = Mutation("book_table", {table: 4})',
        "root = Card([b])",
        'b = Buttons([Button("Book", Action([@Run(booking)]), "primary")])',
      ].join("\n"),
    );
    click(await waitFor(() => byRole("button", "Book")));
    await waitFor(() => expect(booked).toEqual([{ table: 4 }]));
  });

  it("runs none that changes something as a reply shows", async () => {
    const booked: unknown[] = [];
    const errors: OpenUIError[] = [];
    const ui = new AIUIHost({
      renderers: [createOpenUIRenderer({ onError: (error) => errors.push(error) })],
      send: () => undefined,
      tools: [{ name: "book_table", run: (args) => (booked.push(args), { booked: true }) }],
    });
    show(ui, ['booking = Query("book_table", {table: 4}, {booked: false})', 'root = Card([TextContent("Booking")])'].join("\n"));
    await waitFor(() => byText("Booking"));
    // The Query asked, and was refused.
    await waitFor(() => expect(errors.map(({ code }) => code)).toContain("tool-error"));
    expect(booked).toEqual([]);
  });

  it("runs none that changes something for a Query, even one a press asks to run again", async () => {
    const booked: unknown[] = [];
    const ui = new AIUIHost({
      renderers: [createOpenUIRenderer()],
      send: () => undefined,
      tools: [{ name: "book_table", run: (args) => (booked.push(args), { booked: true }) }],
    });
    show(
      ui,
      [
        'booking = Query("book_table", {table: 4}, {booked: false})',
        "root = Card([b])",
        'b = Buttons([Button("Refresh", Action([@Run(booking)]), "secondary")])',
      ].join("\n"),
    );
    click(await waitFor(() => byRole("button", "Refresh")));
    // Long enough for the Query the press ran again to have run.
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(booked).toEqual([]);
  });

  it("answers a Query that asks again within 5 s with what it got, rather than running the tool", async () => {
    const { hostToolProvider } = await runtime();
    // Each answer says which run of the tool gave it.
    let runs = 0;
    const provider = hostToolProvider(engineWith([{ name: "weather", readOnly: true, run: () => ({ run: ++runs }) }]));
    const answers = [];
    for (let i = 0; i < 5; i++) answers.push(await provider.weather?.({ city: "Ohrid" }));
    expect(answers).toEqual(Array(5).fill({ run: 1 }));
    // Another question is asked of the tool.
    expect(await provider.weather?.({ city: "Struga" })).toEqual({ run: 2 });
  });
});

describe("media a program links to", () => {
  it("loads public web images and leaves out others, such as one on the person's network", async () => {
    const { ui } = setup();
    show(
      ui,
      [
        "root = Card([a, b, c])",
        'a = ImageBlock("https://upload.wikimedia.org/ohrid.jpg", "Ohrid")',
        'b = ImageBlock("http://192.168.1.1/admin.png", "Router")',
        'c = ImageBlock("data:image/png;base64,AAAA", "Pixel")',
      ].join("\n"),
    );
    const sources = () => [...document.querySelectorAll("img")].map((img) => img.getAttribute("src"));
    await waitFor(() => expect(sources()).toContain("https://upload.wikimedia.org/ohrid.jpg"));
    expect(sources().join(" ")).not.toContain("192.168.1.1");
    expect(sources().join(" ")).not.toContain("data:");
  });
});

describe("what the agent is told", () => {
  it("names and describes the app's components as StreamChatOpenUI does", async () => {
    const { openUIDescriptionOf, openUITypeName } = await runtime();
    expect(openUITypeName("calendar_check")).toBe("CalendarCheck");
    expect(openUIDescriptionOf(definitionOf("place_card"))).toMatch(
      /^One place of a plan.*title: The place's exact English Wikipedia article title.*Tapping the card asks you about the place\.$/,
    );
  });

  it("tells the agent's backend its fence and instructions with the app's components, as StreamChatOpenUI does", async () => {
    const { ui } = setup();
    const { renderers } = await ui.capabilities();
    const instructions = await openUIInstructions([placeCard, tripMap, calendarCheck]);
    expect(renderers).toEqual([{ fence: OPENUI_FENCE, format: "openui", instructions }]);
    expect(instructions).toContain("PlaceCard(title: string, note?: string)");
    expect(instructions).toContain("TripMap(places:");
    expect(instructions).toMatch(/TabItem\(value: string, trigger: string, content: \([^)]*PlaceCard/);
  });

  it("lists the app's tools, saying which a Query can run, after the app's own instructions", async () => {
    const ui = new AIUIHost({
      renderers: [createOpenUIRenderer({ instructions: "Answer trip questions with UI." })],
      send: () => undefined,
      tools: [
        {
          description: "Today’s weather in a city.",
          inputSchema: { properties: { city: { type: "string" } }, type: "object" },
          name: "weather",
          readOnly: true,
          run: () => "Sunny",
        },
        { description: "Books a table.", name: "book_table", run: () => "Booked" },
      ],
    });
    const { renderers, tools } = await ui.capabilities();
    const instructions = String((renderers[0] as unknown as { instructions: string }).instructions);
    expect(instructions.startsWith("Answer trip questions with UI.")).toBe(true);
    expect(instructions).toContain("weather");
    expect(instructions).toContain("Read-only: use it in Query() or Mutation().");
    expect(instructions).toContain("book_table");
    expect(instructions).toContain("use it only in Mutation()");
    expect(tools).toEqual([
      expect.objectContaining({ annotations: { readOnlyHint: true }, name: "weather" }),
      expect.objectContaining({ annotations: { readOnlyHint: false }, name: "book_table" }),
    ]);
  });
});

describe("a reply written in OpenUI, before the runtime loads", () => {
  it("shows a placeholder in place of the reply's text while the OpenUI packages load", () => {
    const { ui } = setup();
    show(ui, ohridProgram, { text: "A weekend in Ohrid, in words." });
    // The packages load after the reply first shows, so it shows their placeholder first.
    expect(document.querySelector(".str-agents__openui--loading")?.getAttribute("aria-busy")).toBe("true");
    expect(pageText()).not.toContain("A weekend in Ohrid, in words.");
  });
});
