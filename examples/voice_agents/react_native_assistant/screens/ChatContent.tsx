import { useMemo, useState } from 'react';
import {
  ActivityIndicator,
  Alert,
  Platform,
  Pressable,
  StatusBar,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import Animated, { FadeIn, FadeOut } from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import type { AgentSessionStateValue } from '@stream-io/stream-agents/chat';
import { useStateStore } from '@stream-io/stream-agents/react';
import {
  type AgentSessionComponentFactory,
  AIReplyActionsView,
  aiUIActionJSON,
  AIUIHost,
  isAnswering,
  MessageComposer,
  type MessageComposerFactory,
  MessageComposerState,
  MessageList,
  type MessageListActions,
  SuggestionsView,
} from '@stream-io/stream-agents-react-native';
import { createA2UIRenderer } from '@stream-io/stream-agents-react-native/a2ui';

import type { Conversation } from '../agent/conversation';
import { imagesOf } from '../agent/photos';
import { chatOptions, STARTERS } from '../chatOptions';
import { AnsweringContext, tripComponents } from '../components/TripComponents';
import { VoiceMode } from '../components/VoiceMode';
import { useAppContext } from '../contexts/AppContext';

const composerSelector = ({ connection, status }: AgentSessionStateValue) => ({
  connection,
  status,
});

// The way into voice mode, after the composer.
const COMPOSER: Partial<MessageComposerFactory> = { TrailingComposerView: VoiceMode };

/**
 * The composer, with what rides the keyboard above it: why something failed, with a way to try
 * again, and the starters, which share the composer's picked option. And the way into voice mode
 * beside it. A question that failed says why itself, under the conversation.
 */
const ComposerArea = ({
  composer,
  conversation,
  failure,
}: {
  composer: MessageComposerState;
  conversation: Conversation;
  failure: string | undefined;
}) => {
  const { state } = conversation;
  const { connection, status } = useStateStore(state.state, composerSelector);
  const openFailure =
    connection.kind === 'failed' && status.kind !== 'error' ? connection.message : undefined;

  const safeAreaInsets = useSafeAreaInsets();
  const insets = useMemo(
    () => ({
      ...safeAreaInsets,
      bottom:
        safeAreaInsets.bottom +
        (Platform.OS === 'android' ? (StatusBar.currentHeight ?? 0) * 2 : 0),
    }),
    [safeAreaInsets],
  );

  return (
    <MessageComposer
      bottomSheetInsets={insets}
      chatOptions={chatOptions}
      composerFactory={COMPOSER}
      composerState={composer}
      header={
        <>
          {failure ? <Text style={styles.failureText}>{failure}</Text> : null}
          {openFailure ? (
            <Pressable accessibilityRole='button' onPress={() => state.retry()}>
              <Text style={styles.failureText}>{openFailure}</Text>
              <Text style={styles.retryText}>Try again</Text>
            </Pressable>
          ) : null}
          <Starters composer={composer} conversation={conversation} />
        </>
      }
      images={imagesOf}
      state={state}
    />
  );
};

const EmptyState = () => <Text style={styles.emptyText}>What can I help with ?</Text>;

const loadingSelector = ({ connection, hasMessages }: AgentSessionStateValue) => ({
  connection,
  hasMessages,
});

// A conversation carried on from the drawer isn't empty: it shows no starters while it opens.
const isLoading = (conversation: Conversation, connection: AgentSessionStateValue['connection']) =>
  conversation.carriesOn && (connection.kind === 'idle' || connection.kind === 'connecting');

/** What an empty conversation shows, or a spinner while a listed one opens. */
const Empty = () => {
  const { conversation } = useAppContext();
  const shown = useStateStore(conversation?.state.state, loadingSelector);
  return conversation && shown && isLoading(conversation, shown.connection) ? (
    <ActivityIndicator />
  ) : (
    <EmptyState />
  );
};

/**
 * Starters, above the composer, until the conversation has a first question. One is asked with the
 * option picked in the composer, as the composer would ask it.
 */
const Starters = ({
  composer,
  conversation,
}: {
  composer: MessageComposerState;
  conversation: Conversation;
}) => {
  const { connection, hasMessages } = useStateStore(conversation.state.state, loadingSelector);
  if (hasMessages || isLoading(conversation, connection)) return null;
  const onSuggestionTap = (text: string) => {
    const { selectedChatOption } = composer.getSnapshot();
    conversation.state.createResponse(text, {
      reasoningEffort: selectedChatOption?.reasoningEffort,
    });
  };
  return <SuggestionsView onSuggestionTap={onSuggestionTap} suggestions={STARTERS} />;
};

const answeringSelector = ({ status }: AgentSessionStateValue) => ({
  answering: isAnswering(status),
});

// Any reply can be written again and any question edited: the router keeps the earlier versions,
// and a ‹ i/n › switcher under each shows them. Replies can be rated, copied and shared.
const ACTIONS: MessageListActions = ['regenerate', 'rate', 'edit'];

const COMPONENTS: Partial<AgentSessionComponentFactory> = {
  EmptyView: Empty,
  ReplyActions: AIReplyActionsView,
};

/** The open conversation, as its `AgentSessionState` has it. */
const ConversationView = ({
  composer,
  conversation,
}: {
  composer: MessageComposerState;
  conversation: Conversation;
}) => {
  const { state } = conversation;

  // The UI the agent writes for its replies, in A2UI, with the trip planner's own components. One
  // host per conversation, for as long as it shows, so what a reply's UI holds survives scrolling.
  // What the person does in it goes to the agent as their next message.
  const [ui] = useState(
    () =>
      new AIUIHost({
        components: tripComponents,
        renderers: [createA2UIRenderer()],
        send: (action) => {
          if (isAnswering(state.state.getLatestValue().status)) {
            throw new Error('The agent is still answering');
          }
          state.createResponse(action.label, { uiAction: aiUIActionJSON(action) });
        },
        // What the person did didn't reach the agent, so they can do it again.
        onError: (error) =>
          Alert.alert("Couldn't send that", error instanceof Error ? error.message : String(error)),
      }),
  );
  const { answering } = useStateStore(state.state, answeringSelector);

  // What the agent is doing while it runs skills shows under the latest turn, as does a question
  // that failed, with a way to ask it again.
  return (
    <AnsweringContext.Provider value={answering}>
      <MessageList
        actions={ACTIONS}
        componentFactory={COMPONENTS}
        composerState={composer}
        state={state}
        ui={ui}
      />
    </AnsweringContext.Provider>
  );
};

/** The conversation and the composer, which share the draft: editing a question fills it. */
const OpenConversation = ({
  conversation,
  failure,
}: {
  conversation: Conversation;
  failure: string | undefined;
}) => {
  const [composer] = useState(() => new MessageComposerState());
  return (
    <>
      {/* The keyboard is the SDK's: the conversation makes room for it, the composer rides it. */}
      <ConversationView composer={composer} conversation={conversation} />
      <ComposerArea composer={composer} conversation={conversation} failure={failure} />
    </>
  );
};

export const ChatContent = () => {
  const { conversation, failure } = useAppContext();
  const { bottom } = useSafeAreaInsets();

  if (!conversation) {
    return (
      <View style={styles.emptyContainer}>
        {failure ? <Text style={styles.failureText}>{failure}</Text> : <ActivityIndicator />}
      </View>
    );
  }

  return (
    <Animated.View
      key={conversation.key}
      style={[styles.wrapper, { paddingBottom: bottom }]}
      entering={FadeIn.duration(200)}
      exiting={FadeOut.duration(200)}
    >
      <OpenConversation conversation={conversation} failure={failure} />
    </Animated.View>
  );
};

const styles = StyleSheet.create({
  wrapper: { flex: 1, backgroundColor: '#fcfcfc' },
  emptyContainer: {
    flex: 1,
    width: '100%',
    backgroundColor: 'transparent',
    justifyContent: 'center',
    alignItems: 'center',
  },
  emptyText: { fontSize: 24, fontWeight: 'bold' },
  failureText: { color: '#B00020', fontSize: 15, paddingHorizontal: 24, textAlign: 'center' },
  retryText: {
    color: '#005FFF',
    fontSize: 15,
    fontWeight: '600',
    paddingTop: 4,
    textAlign: 'center',
  },
});
