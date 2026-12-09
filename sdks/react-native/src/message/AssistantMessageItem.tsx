import type { MessagePart, SourcePart } from "@stream-io/stream-agents/chat";
import { type ReactNode, useState } from "react";
import { StyleSheet, View } from "react-native";
import Animated, { Easing, FadeIn } from "react-native-reanimated";

import { useAIThinkingTurn } from "../reasoning/thinkingClock";
import { type AssistantMessageParams, useComponentFactory } from "../session/AgentSessionComponentFactory";
import { useAgentTheme } from "../theme";
import { AIMessagePartView, toolCallActions } from "./AIMessagePartView";
import { SourcesRow } from "./SourcesRow";
import { StreamingMessageView } from "./StreamingMessageView";

type Shown = { part: MessagePart } | { sources: SourcePart[] };

// The parts in order, the sources next to each other in one row.
const shownParts = (parts: readonly MessagePart[]): Shown[] => {
  const shown: Shown[] = [];
  for (const part of parts) {
    if (part.type !== "source") {
      shown.push({ part });
      continue;
    }
    const last = shown[shown.length - 1];
    if (last && "sources" in last) {
      last.sources.push(part);
    } else {
      shown.push({ sources: [part] });
    }
  }
  return shown;
};

const STEP_IN = FadeIn.duration(200).easing(Easing.out(Easing.ease));

const StepView = ({ children, comesIn }: { children: ReactNode; comesIn: boolean }) => {
  const [animated] = useState(comesIn);
  return animated ? <Animated.View entering={STEP_IN}>{children}</Animated.View> : <View>{children}</View>;
};

export type AssistantMessageItemProps = AssistantMessageParams;

/**
 * A reply of the agent's: its parts in the order it has them, rounds of thinking, tool calls with
 * their questions and sign-ins, its text, typed out as it streams in, the UI it wrote, in place of
 * its text when the list shows it, and the pages it cites, then what it sent with it. A step that
 * appears while the reply is written fades in.
 */
export const AssistantMessageItem = ({
  attachments,
  generatedUI,
  isGenerating,
  message,
  onConnectTool,
  onDecideTool,
  onDeclineAuthorization,
  onRetryAuthorization,
  onWritingChange,
  parts,
  showToolCalls,
  state,
  text,
}: AssistantMessageItemProps) => {
  const { Attachment } = useComponentFactory();
  const { message: messageTheme } = useAgentTheme();
  const turn = useAIThinkingTurn();
  const styles = messageTheme?.assistantMessage;
  const actions = toolCallActions(state, { onConnectTool, onDecideTool, onDeclineAuthorization, onRetryAuthorization });
  const showsUI = generatedUI !== undefined && generatedUI !== null;
  // The round of thinking that takes over the seconds the turn was seen thinking is already there.
  const takesOverThinking = (part: MessagePart) =>
    part.type === "reasoning" && !!turn && turn.firstStepId === part.id && turn.clock.start(turn.key) !== undefined;
  let lastText: MessagePart | undefined;
  for (const part of parts) {
    if (part.type === "text") lastText = part;
  }
  let hasText = false;
  let hasUI = false;
  // Kept by position: a row the list reuses for another reply updates the views it has, and each
  // step starts afresh for another step itself.
  const rendered: ReactNode[] = shownParts(parts).map((shown, index) => {
    if ("sources" in shown) {
      return <SourcesRow key={index} sources={shown.sources} />;
    }
    const { part } = shown;
    if (part.type === "text") {
      hasText = true;
      // The UI the agent wrote shows in place of its words.
      if (showsUI) return null;
      return (
        <AIMessagePartView
          actions={actions}
          key={index}
          message={message}
          onWritingChange={part === lastText ? onWritingChange : undefined}
          part={part}
        />
      );
    }
    if (part.type === "ui") {
      hasUI = true;
      return showsUI ? <View key={index}>{generatedUI}</View> : null;
    }
    return (
      <StepView comesIn={isGenerating && !takesOverThinking(part)} key={index}>
        <AIMessagePartView actions={actions} message={message} part={part} showToolCalls={showToolCalls} />
      </StepView>
    );
  });
  return (
    <View
      accessibilityState={{ busy: isGenerating }}
      style={[defaultStyles.container, styles?.container]}
      testID="ai-assistant-message"
    >
      {rendered}
      {/* A reply whose text is not among its parts shows it after them. */}
      {!hasText && !showsUI && text !== "" ? (
        <StreamingMessageView text={text} {...(onWritingChange ? { onWritingChange } : {})} />
      ) : null}
      {showsUI && !hasUI ? generatedUI : null}
      {attachments.length > 0 ? (
        <View style={[defaultStyles.attachments, styles?.attachments]}>
          {attachments.map((attachment, index) => (
            <Attachment attachment={attachment} key={`${index}-${attachment.url ?? ""}`} role="assistant" />
          ))}
        </View>
      ) : null}
    </View>
  );
};

const defaultStyles = StyleSheet.create({
  attachments: { alignItems: "flex-start", gap: 8 },
  container: { gap: 8 },
});
