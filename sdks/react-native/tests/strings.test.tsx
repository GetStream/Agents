import { render, renderHook, screen } from "@testing-library/react-native";
import { Text } from "react-native";

import { AIBranchSwitcher } from "../src/message/AIBranchSwitcher";
import { StreamingReasoningView } from "../src/reasoning/StreamingReasoningView";
import { AgentStringsProvider, defaultAgentStrings, useAgentStrings } from "../src/strings";
import { AIToolCallView } from "../src/tools/AIToolCallView";
import { ToolApprovalCard } from "../src/tools/ToolApprovalCard";
import { ToolAuthorizationCard } from "../src/tools/ToolAuthorizationCard";
import { approval, toolCall } from "./fixtures";

const ignore = () => undefined;

describe("AgentStringsProvider", () => {
  it("is English without a provider", () => {
    const { result } = renderHook(() => useAgentStrings());
    expect(result.current).toBe(defaultAgentStrings);

    render(<ToolApprovalCard approval={approval()} onDecide={ignore} />);
    expect(screen.getByRole("button", { name: "Allow" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Don't Allow" })).toBeTruthy();
  });

  it("shows an app's own words in the tool views, and no English", () => {
    render(
      <AgentStringsProvider
        strings={{ allow: "Dozvoli", dontAllow: "Ne dozvoljavaj", connect: "Poveži", notNow: "Ne sada", toolCallFailed: "Nije uspjelo" }}
      >
        <ToolApprovalCard approval={approval()} onDecide={ignore} />
        <ToolAuthorizationCard
          authorization={{
            id: "call-2",
            title: "Connect GitHub",
            providerName: "GitHub",
            message: "Sign in to read your issues.",
            url: "https://github.com/login",
            connectTitle: undefined,
            declineTitle: undefined,
            status: undefined,
            isSending: false,
            failed: false,
            canRetry: false,
          }}
          onConnect={ignore}
          onDecline={ignore}
        />
        <AIToolCallView part={toolCall({ status: "failed" })} />
      </AgentStringsProvider>,
    );

    expect(screen.getByRole("button", { name: "Dozvoli" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Ne dozvoljavaj" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Poveži" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Ne sada" })).toBeTruthy();
    expect(screen.getByText("Nije uspjelo")).toBeTruthy();
    expect(screen.queryByText(/^(Allow|Don't Allow|Connect|Not now|Didn't complete)$/)).toBeNull();
  });

  it("writes strings that take a value with the app's own function", () => {
    render(
      <AgentStringsProvider
        strings={{ versionOf: (index, count) => `Verzija ${index} od ${count}`, thinkingFor: (duration) => `Razmišlja… ${duration}` }}
      >
        <AIBranchSwitcher count={3} index={2} onNext={undefined} onPrevious={undefined} />
        <StreamingReasoningView isThinking since={Date.now() - 4_000} text="" />
      </AgentStringsProvider>,
    );

    expect(screen.getByTestId("ai-branch-switcher").props.accessibilityLabel).toBe("Verzija 2 od 3");
    expect(screen.getByText("Razmišlja… 4s")).toBeTruthy();
  });

  it("changes only the words it is given, over those of the provider around it", () => {
    const Shown = () => {
      const strings = useAgentStrings();
      return <Text>{[strings.send, strings.composerPlaceholder, strings.copy, strings.share].join("|")}</Text>;
    };
    render(
      <AgentStringsProvider strings={{ send: "Envoyer", copy: "Copier" }}>
        <AgentStringsProvider strings={{ composerPlaceholder: "Demandez", copy: "Copie" }}>
          <Shown />
        </AgentStringsProvider>
      </AgentStringsProvider>,
    );

    expect(screen.getByText("Envoyer|Demandez|Copie|Share")).toBeTruthy();
  });
});
