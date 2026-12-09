import { useCallback, useEffect, useMemo, useState } from 'react';
import { ScrollView, StyleSheet } from 'react-native';
import Animated, { FadeIn, FadeOut } from 'react-native-reanimated';

import type { Session, SessionState, Turn } from '@stream-io/stream-agents';
import { type AgentSessionStateValue, previewMessage, type UIPart } from '@stream-io/stream-agents/chat';
import { useStateStore } from '@stream-io/stream-agents/react';
import {
  AIUIHost,
  AIUIView,
  aiUIActionJSON,
  aiUIDocumentOf,
} from '@stream-io/stream-agents-react-native';
import { createA2UIRenderer } from '@stream-io/stream-agents-react-native/a2ui';

import type { Conversation } from '../../agent/conversation';
import { tripComponents } from '../TripComponents';

type UITurn = Turn & { readonly ui: NonNullable<Turn['ui']> };

const sessionOf = ({ session }: AgentSessionStateValue) => ({ session });

/** The newest of the agent's turns on the call that wrote UI: none before the call, which the chat showed. */
const latestCallUITurn = (turns: readonly Turn[], before: ReadonlySet<string>): UITurn | undefined => {
  for (let i = turns.length - 1; i >= 0; i--) {
    const turn = turns[i]!;
    if (before.has(turn.id)) return undefined;
    if (turn.speaker === 'agent' && turn.ui) return turn as UITurn;
  }
  return undefined;
};

/**
 * The agent's latest turn on the call that wrote UI, and the session it is on: none until the
 * conversation has a session, and none from before the call, whose UI the chat showed.
 */
export const useLiveUITurn = (conversation: Conversation) => {
  const { session } = useStateStore(conversation.state.state, sessionOf);
  // The turns there were as the call started.
  const [before, setBefore] = useState<{ session: Session; ids: ReadonlySet<string> }>();
  if (session && before?.session !== session) {
    setBefore({ ids: new Set(session.state.getLatestValue().turns.map((turn) => turn.id)), session });
  }
  const latest = useCallback(
    ({ turns }: SessionState) => ({
      turn: before ? latestCallUITurn(turns, before.ids) : undefined,
    }),
    [before],
  );
  const { turn } = useStateStore(session?.state, latest) ?? {};
  return session && turn ? { session, turn } : undefined;
};

/**
 * What the agent shows while it talks, such as a restaurant's tables, under the glow as the
 * call's session streams it, as in the Swift, Android and Flutter samples. Tapping it asks the
 * agent on the call, as the chat does in writing.
 */
export const VoiceLiveUI = ({ session, turn }: { session: Session; turn: UITurn }) => (
  <LiveUICard key={turn.id} session={session} turn={turn} />
);

const LiveUICard = ({ session, turn }: { session: Session; turn: UITurn }) => {
  const [host] = useState(
    () =>
      new AIUIHost({
        components: tripComponents,
        renderers: [createA2UIRenderer()],
        send: async (action) => {
          await session.responses.create(action.label, { uiAction: aiUIActionJSON(action) });
        },
      }),
  );
  const part = useMemo<UIPart>(
    () => ({
      content: turn.ui.content,
      format: turn.ui.format,
      isStreaming: turn.ui.status === 'streaming',
      type: 'ui',
      version: turn.ui.version,
    }),
    [turn.ui],
  );
  const document = useMemo(() => aiUIDocumentOf(part), [part]);

  useEffect(() => {
    host.receive([
      previewMessage({
        id: turn.id,
        isGenerating: part.isStreaming,
        parts: [part],
        role: 'assistant',
        text: turn.text,
      }),
    ]);
  }, [host, part, turn.id, turn.text]);

  return (
    <Animated.View entering={FadeIn} exiting={FadeOut} style={styles.card}>
      <ScrollView contentContainerStyle={styles.content}>
        <AIUIView document={document} host={host} messageId={turn.id} />
      </ScrollView>
    </Animated.View>
  );
};

const styles = StyleSheet.create({
  card: { alignSelf: 'stretch', maxHeight: 320, paddingHorizontal: 16 },
  content: { paddingVertical: 8 },
});
