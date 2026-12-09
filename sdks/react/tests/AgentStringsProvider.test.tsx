import { AgentSessionState } from "@stream-io/stream-agents/chat";
import { describe, expect, it } from "vitest";

import {
  AgentStringsProvider,
  AIBranchSwitcher,
  MessageComposer,
  MessageComposerState,
  StreamingReasoningView,
  useAgentStrings,
} from "../src/index.js";
import { byLabel, click, queryByLabel, render } from "./render.js";

const composer = () => <MessageComposer state={AgentSessionState.preview({ messages: [], reply: null })} />;

describe("AgentStringsProvider", () => {
  it("shows English without a provider", () => {
    const { container } = render(composer());

    expect(container.querySelector("textarea")?.placeholder).toBe("Ask anything");
    expect(byLabel(container, "Send")).toBeDefined();
    expect(byLabel(container, "Add attachments")).toBeDefined();
  });

  it("shows an app's own words for the composer's placeholder and buttons", () => {
    const { container } = render(
      <AgentStringsProvider strings={{ composerPlaceholder: "Pitaj bilo što", send: "Pošalji", addAttachments: "Dodaj privitke" }}>
        {composer()}
      </AgentStringsProvider>,
    );

    expect(container.querySelector("textarea")?.placeholder).toBe("Pitaj bilo što");
    expect(byLabel(container, "Pošalji")).toBeDefined();
    expect(byLabel(container, "Dodaj privitke")).toBeDefined();
    expect(queryByLabel(container, "Send")).toBeUndefined();
  });

  it("writes strings that take a value with the app's own function", () => {
    const { container } = render(
      <AgentStringsProvider strings={{ versionOf: (index, count) => `Verzija ${index} od ${count}`, thinkingFor: (duration) => `Razmišlja… ${duration}` }}>
        <AIBranchSwitcher count={3} index={2} onNext={undefined} onPrevious={undefined} />
        <StreamingReasoningView isThinking since={Date.now() - 4_000} text="" />
      </AgentStringsProvider>,
    );

    expect(container.querySelector('[role="group"]')?.getAttribute("aria-label")).toBe("Verzija 2 od 3");
    expect(container.querySelector(".str-agents__reasoning__title")?.textContent).toBe("Razmišlja… 4s");
  });

  it("names the chat options and the chips in the app's words", () => {
    const state = new MessageComposerState({ chatOptions: [{ id: "web", title: "Search the web" }] });
    const { container } = render(
      <AgentStringsProvider strings={{ chatOptions: "Načini", removeChatOption: (title) => `Ukloni ${title}` }}>
        <MessageComposer composerState={state} state={AgentSessionState.preview({ messages: [], reply: null })} />
      </AgentStringsProvider>,
    );
    click(byLabel(container, "Add attachments"));
    expect(container.querySelector('[role="menu"]')?.getAttribute("aria-label")).toBe("Načini");
    click(container.querySelector('[role="menuitemradio"]')!);

    expect(byLabel(container, "Ukloni Search the web")).toBeDefined();
  });

  it("changes only the words it is given, over those of the provider around it", () => {
    const Shown = () => {
      const strings = useAgentStrings();
      return <output>{[strings.send, strings.composerPlaceholder, strings.copy].join("|")}</output>;
    };
    const { container } = render(
      <AgentStringsProvider strings={{ send: "Envoyer", copy: "Copier" }}>
        <AgentStringsProvider strings={{ composerPlaceholder: "Demandez", copy: "Copie" }}>
          <Shown />
        </AgentStringsProvider>
      </AgentStringsProvider>,
    );

    expect(container.querySelector("output")?.textContent).toBe("Envoyer|Demandez|Copie");
  });
});
