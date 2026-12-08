import {
  type ComponentProps,
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from 'react';
import {
  ActivityIndicator,
  Alert,
  Linking,
  Platform,
  Pressable,
  ScrollView,
  StatusBar,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import Animated, {
  Easing,
  FadeIn,
  FadeOut,
  useAnimatedStyle,
  useSharedValue,
  withSpring,
  withTiming,
} from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import type {
  AgentSessionStateValue,
  MessageAttachment,
  MessagePart,
  SourcePart,
} from '@stream-io/stream-agents/chat';
import { useStateStore } from '@stream-io/stream-agents/react';
import {
  type AgentSessionComponentFactory,
  AIReplyActionsView,
  type AssistantMessageParams,
  AssistantMessageItem,
  AITypingIndicatorView,
  type AIUIAction,
  aiUIActionJSON,
  AIUIHost,
  isAnswering,
  MessageComposer,
  type MessageComposerFactory,
  MessageList,
  type MessageListActions,
  type UserMessageParams,
  UserMessageItem,
} from '@stream-io/stream-agents-react-native';
import { createA2UIRenderer } from '@stream-io/stream-agents-react-native/a2ui';
import { AudioAttachment, AudioPlayerProvider } from 'stream-chat-expo';

import { AgentNotices } from './AgentNotices';
import { VoiceMemoBar, VoiceMemoButton } from './VoiceMemo';

import { crewBackend } from '../agent/agents';
import { type Conversation, withTitles } from '../agent/conversation';
import { imagesOf } from '../agent/photos';
import { VoiceMode } from '../components/VoiceMode';
import { useAppContext } from '../contexts/AppContext';
import { type Flow, FLOWS } from '../flows';

/** A voice memo, then voice mode, after the composer. */
const Trailing = () => (
  <View style={styles.trailing}>
    <VoiceMemoButton />
    <VoiceMode />
  </View>
);

const COMPOSER: Partial<MessageComposerFactory> = { TrailingComposerView: Trailing };

const composerSelector = ({ connection, status }: AgentSessionStateValue) => ({
  connection,
  status,
});

/**
 * The composer, with what rides the keyboard above it: the voice memo being recorded, and why
 * something failed, with a way to try again when the conversation couldn't be opened. And voice
 * memos and voice mode beside it. A question the agent couldn't answer says why itself, under the
 * conversation, with a way to ask again.
 */
const ComposerArea = ({
  conversation,
  failure,
}: {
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
      composerFactory={COMPOSER}
      enableVoiceDictation={false}
      header={
        <>
          <VoiceMemoBar />
          {failure ? <Text style={styles.failureText}>{failure}</Text> : null}
          {openFailure ? (
            <Pressable accessibilityRole='button' onPress={() => state.retry()}>
              <Text style={styles.failureText}>{openFailure}</Text>
              <Text style={styles.retryText}>Try again</Text>
            </Pressable>
          ) : null}
        </>
      }
      images={imagesOf}
      state={state}
    />
  );
};

/** What the assistant helps with, for an empty conversation: each starts a new one. */
const Flows = ({ conversation }: { conversation: Conversation }) => {
  const { startConversationAbout } = useAppContext();
  const start = (flow: Flow) =>
    'event' in flow
      ? startConversationAbout(flow.event)
      : conversation.state.createResponse(flow.ask);
  return (
    <ScrollView contentContainerStyle={styles.flows}>
      <Text style={styles.hello}>Hi Jordan 👋</Text>
      <Text style={styles.helloSub}>What do you need before, during or after your shift?</Text>
      <View style={styles.grid}>
        {FLOWS.map((flow) => (
          <Pressable
            accessibilityRole='button'
            key={flow.id}
            onPress={() => start(flow)}
            style={({ pressed }) => [styles.flow, pressed && styles.pressed]}
            testID={`flow-${flow.id}`}
          >
            <Text style={styles.flowEmoji}>{flow.emoji}</Text>
            <Text style={styles.flowTitle}>{flow.title}</Text>
            <Text style={styles.flowSubtitle}>{flow.subtitle}</Text>
          </Pressable>
        ))}
      </View>
    </ScrollView>
  );
};

const connectionSelector = ({ connection }: AgentSessionStateValue) => ({ connection });

/**
 * What an empty conversation shows: the flows, a spinner while one from the drawer opens, or the
 * agent getting ready to open one about an event.
 */
const EmptyContent = () => {
  const { awaitingAgent, conversation } = useAppContext();
  const connection = useStateStore(conversation?.state.state, connectionSelector)?.connection;
  if (!conversation) return null;
  if (awaitingAgent) {
    return (
      <View>
        <AITypingIndicatorView text='Crew is getting things ready' />
      </View>
    );
  }
  // A conversation carried on from the drawer isn't empty: it shows no flows until it is open.
  const isLoading = conversation.carriesOn && connection?.kind !== 'ready';
  return isLoading ? <ActivityIndicator /> : <Flows conversation={conversation} />;
};

const SOURCES_OPEN = { duration: 300, easing: Easing.out(Easing.ease) };

/** Opens what it holds from nothing as it shows, so what is below it moves down rather than jumps. */
const Opening = ({ children }: { children: ReactNode }) => {
  const height = useSharedValue(0);
  const progress = useSharedValue(0);
  const style = useAnimatedStyle(() => ({
    height: height.value * progress.value,
    opacity: progress.value,
  }));
  return (
    <Animated.View style={[styles.opening, style]}>
      <View
        onLayout={({ nativeEvent }) => {
          height.value = nativeEvent.layout.height;
          if (progress.value === 0) progress.value = withTiming(1, SOURCES_OPEN);
        }}
        style={styles.openingContent}
      >
        {children}
      </View>
    </Animated.View>
  );
};

/** The handbook passages and pages a reply was answered from, under it. */
const ReplySources = ({
  opens,
  sources,
}: {
  /** Whether it opens as it shows, rather than show at once. */
  opens: boolean;
  sources: readonly SourcePart[];
}) => {
  if (sources.length === 0) return null;
  const card = (
    <View style={styles.sources} testID='reply-sources'>
      <Text style={styles.sourcesTitle}>Sources</Text>
      {sources.map((source, index) => (
        <Pressable
          accessibilityRole='link'
          key={source.id}
          onPress={() => void Linking.openURL(source.url)}
          style={styles.source}
        >
          <Text style={styles.sourceIndex}>{index + 1}</Text>
          <View style={styles.sourceBody}>
            <Text style={styles.sourceTitle}>{source.title}</Text>
            {source.citation ? (
              <Text numberOfLines={2} style={styles.sourceCitation}>
                {source.citation}
              </Text>
            ) : null}
          </View>
        </Pressable>
      ))}
    </View>
  );
  return opens ? <Opening>{card}</Opening> : card;
};

// One player pool for the conversation, as a channel has: starting one memo pauses another.
const AUDIO_PLAYER = { allowConcurrentAudioPlayback: false };

const isVoiceNote = (attachment: MessageAttachment) =>
  attachment.kind === 'audio' && !!attachment.url;

/**
 * A voice memo as the chat SDK's voice recording view plays it: one the router kept has its
 * length.
 */
const audioItemOf = (
  note: MessageAttachment,
  id: string,
): ComponentProps<typeof AudioAttachment>['item'] => ({
  ...note.extraData,
  asset_url: note.url,
  custom: { ...note.extraData, mime_type: note.mimeType },
  id,
  type: note.extraData.duration ? 'voiceRecording' : 'audio',
});

/** The voice memos on a person's message, played with the chat SDK's own voice recording view. */
const VoiceNotes = ({
  messageId,
  notes,
}: {
  messageId: string;
  notes: readonly MessageAttachment[];
}) => (
  <View style={styles.voiceNotes}>
    {notes.map((note, index) => (
      <AudioAttachment
        item={audioItemOf(note, `${messageId}-${index}`)}
        key={note.url}
        showTitle={false}
      />
    ))}
  </View>
);

// The spring the agent's reasoning folds with.
const FOLD_SPRING = { damping: 26.5, mass: 1, stiffness: 195 };

/** The transcript, springing open and folded with `isOpen`. */
const TranscriptFold = ({ isOpen, text }: { isOpen: boolean; text: string }) => {
  const height = useSharedValue(0);
  const progress = useSharedValue(0);
  useEffect(() => {
    progress.value = withSpring(isOpen ? 1 : 0, FOLD_SPRING);
  }, [isOpen, progress]);
  const style = useAnimatedStyle(() => ({
    height: height.value * progress.value,
    opacity: progress.value,
  }));
  return (
    <Animated.View
      accessibilityElementsHidden={!isOpen}
      importantForAccessibility={isOpen ? 'auto' : 'no-hide-descendants'}
      style={[styles.transcriptFold, style]}
    >
      <View
        onLayout={({ nativeEvent }) => {
          height.value = nativeEvent.layout.height;
        }}
        style={styles.transcriptPanel}
      >
        <Text style={styles.transcriptText}>{text}</Text>
      </View>
    </Animated.View>
  );
};

/** What the router heard in a voice memo, folded away until asked for. */
const Transcript = ({ text }: { text: string }) => {
  const [isOpen, setIsOpen] = useState(false);
  const [hasOpened, setHasOpened] = useState(false);
  return (
    <View style={styles.transcript}>
      <Pressable
        accessibilityRole='button'
        accessibilityState={{ expanded: isOpen }}
        hitSlop={8}
        onPress={() => {
          setHasOpened(true);
          setIsOpen(!isOpen);
        }}
        testID='voice-memo-transcript-toggle'
      >
        <Text style={styles.transcriptToggle}>
          {isOpen ? 'Hide transcript' : 'Show transcript'}
        </Text>
      </Pressable>
      {hasOpened ? <TranscriptFold isOpen={isOpen} text={text} /> : null}
    </View>
  );
};

/**
 * The person's message as the SDK shows it. One sent as a voice memo shows the memo, and the words
 * the router heard in it only when asked for.
 */
const UserMessage = (params: UserMessageParams) => {
  const { attachments, message, text } = params;
  const notes = useMemo(() => attachments.filter(isVoiceNote), [attachments]);
  if (notes.length > 0) {
    const others = attachments.filter((attachment) => !isVoiceNote(attachment));
    return (
      <View>
        <VoiceNotes messageId={message.id} notes={notes} />
        {text ? <Transcript text={text} /> : null}
        {others.length > 0 ? (
          <UserMessageItem attachments={others} message={message} text='' />
        ) : null}
      </View>
    );
  }
  return text || attachments.length > 0 ? <UserMessageItem {...params} /> : null;
};

const isSource = (part: MessagePart): part is SourcePart => part.type === 'source';

/**
 * The agent's reply as the SDK shows it, with every tool's step titled, then the sources it was
 * answered from.
 */
const AssistantMessage = (params: AssistantMessageParams) => {
  const { isGenerating, message, onWritingChange, parts } = params;
  const sources = useMemo(() => parts.filter(isSource), [parts]);
  const shown = useMemo(() => withTitles(parts.filter((part) => !isSource(part))), [parts]);
  const [watched, setWatched] = useState<string>();
  if (isGenerating && watched !== message.id) setWatched(message.id);
  const [writing, setWriting] = useState<string>();
  const onWriting = useCallback(
    (isWriting: boolean) => {
      setWriting(isWriting ? message.id : undefined);
      onWritingChange?.(isWriting);
    },
    [message.id, onWritingChange],
  );
  return (
    <View>
      <AssistantMessageItem {...params} onWritingChange={onWriting} parts={shown} />
      {isGenerating || writing === message.id ? null : (
        <ReplySources opens={watched === message.id} sources={sources} />
      )}
    </View>
  );
};

/** The event the agent's clock-out form sends when the person saves their reflection. */
const REFLECTION_SAVED = 'reflection_done';

/**
 * Saves a reflection from the agent's clock-out form with the backend, and gives back the action
 * to send the agent, which says it is saved.
 */
const saveReflection = async (action: AIUIAction): Promise<AIUIAction> => {
  const context = (action.payload.context ?? {}) as Record<string, unknown>;
  const challenges = Array.isArray(context.challenges) ? context.challenges : [];
  await crewBackend('crew/reflections', {
    body: {
      energy: Math.round(Number(context.energy)),
      themes: challenges
        .filter((challenge): challenge is string => typeof challenge === 'string')
        .map((challenge) => challenge.replace(/_/g, ' ')),
      win: typeof context.win === 'string' ? context.win.trim() : '',
    },
  });
  return { ...action, payload: { ...action.payload, context: { ...context, saved: true } } };
};

// Replies can be rated, copied and shared. The agents router keeps the conversation in Stream
// Chat and can't rewind it, so a reply can't be written again or a message edited: either would
// only be asked again as new.
const ACTIONS: MessageListActions = ['rate'];

// What the agent is doing, and why it couldn't answer, show under the latest turn.
const COMPONENTS: Partial<AgentSessionComponentFactory> = {
  AssistantMessage,
  EmptyView: EmptyContent,
  Footer: AgentNotices,
  ReplyActions: AIReplyActionsView,
  UserMessage,
};

/** The open conversation, as its `AgentSessionState` has it. */
const ConversationView = ({ conversation }: { conversation: Conversation }) => {
  const { state } = conversation;

  // The UI the agent writes for its replies, in A2UI: checklists, quizzes and forms. One host per
  // conversation, so what a reply's UI holds survives scrolling. What the person does in it goes
  // to the agent as their next message.
  const [ui] = useState(
    () =>
      new AIUIHost({
        renderers: [createA2UIRenderer()],
        send: async (action) => {
          if (isAnswering(state.state.getLatestValue().status)) {
            throw new Error('Crew is still answering');
          }
          let sent = action;
          if (action.name === REFLECTION_SAVED) {
            try {
              sent = await saveReflection(action);
            } catch (error) {
              Alert.alert(
                "Your reflection wasn't saved",
                error instanceof Error ? error.message : String(error),
              );
              throw error;
            }
          }
          state.createResponse(sent.label, { uiAction: aiUIActionJSON(sent) });
        },
      }),
  );

  return (
    <AudioPlayerProvider value={AUDIO_PLAYER}>
      <MessageList actions={ACTIONS} componentFactory={COMPONENTS} state={state} ui={ui} />
    </AudioPlayerProvider>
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
      {/* The keyboard is the SDK's: the conversation makes room for it, the composer rides it. */}
      <ConversationView conversation={conversation} />
      <ComposerArea conversation={conversation} failure={failure} />
    </Animated.View>
  );
};

const styles = StyleSheet.create({
  emptyContainer: {
    alignItems: 'center',
    backgroundColor: 'transparent',
    flex: 1,
    justifyContent: 'center',
    width: '100%',
  },
  failureText: { color: '#B00020', fontSize: 15, paddingHorizontal: 24, textAlign: 'center' },
  flow: {
    backgroundColor: '#FFFFFF',
    borderColor: '#E6E8EC',
    borderRadius: 16,
    borderWidth: 1,
    gap: 4,
    padding: 14,
    width: '48%',
  },
  flowEmoji: { fontSize: 24 },
  flowSubtitle: { color: '#5C6370', fontSize: 13 },
  flowTitle: { color: '#0B1220', fontSize: 15, fontWeight: '700' },
  flows: { paddingHorizontal: 16, paddingVertical: 24 },
  grid: { flexDirection: 'row', flexWrap: 'wrap', gap: 12, justifyContent: 'space-between' },
  hello: { color: '#0B1220', fontSize: 26, fontWeight: '800' },
  helloSub: { color: '#5C6370', fontSize: 15, marginBottom: 20, marginTop: 4 },
  pressed: { opacity: 0.6 },
  retryText: {
    color: '#C8102E',
    fontSize: 15,
    fontWeight: '600',
    paddingTop: 4,
    textAlign: 'center',
  },
  source: { flexDirection: 'row', gap: 10, paddingVertical: 6 },
  sourceBody: { flex: 1 },
  sourceCitation: { color: '#5C6370', fontSize: 13 },
  sourceIndex: {
    backgroundColor: '#FDECEE',
    borderRadius: 10,
    color: '#C8102E',
    fontSize: 12,
    fontWeight: '700',
    height: 20,
    lineHeight: 20,
    textAlign: 'center',
    width: 20,
  },
  sourceTitle: { color: '#0B1220', fontSize: 14, fontWeight: '600' },
  opening: { overflow: 'hidden' },
  openingContent: { left: 0, position: 'absolute', right: 0, top: 0 },
  sources: {
    backgroundColor: '#F7F8FA',
    borderRadius: 12,
    marginHorizontal: 16,
    marginTop: 4,
    padding: 12,
  },
  sourcesTitle: { color: '#5C6370', fontSize: 12, fontWeight: '700', marginBottom: 4 },
  trailing: { alignItems: 'center', flexDirection: 'row', gap: 8 },
  transcript: { alignItems: 'flex-end', paddingHorizontal: 20, paddingTop: 6 },
  transcriptFold: { alignSelf: 'stretch', overflow: 'hidden' },
  transcriptPanel: { alignItems: 'flex-end', paddingTop: 4, position: 'absolute', width: '100%' },
  transcriptText: { color: '#5C6370', fontSize: 14, lineHeight: 20 },
  transcriptToggle: { color: '#C8102E', fontSize: 13, fontWeight: '600' },
  voiceNotes: { alignItems: 'flex-end', gap: 6, paddingHorizontal: 16, paddingTop: 8 },
  wrapper: { backgroundColor: '#FCFCFC', flex: 1 },
});
