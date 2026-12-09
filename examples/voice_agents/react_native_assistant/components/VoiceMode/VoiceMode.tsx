// Stream's React Native video SDK, before the call's code: it sets WebRTC up for the call.
import '@stream-io/video-react-native-sdk';

import { useCallback, useEffect, useMemo, useState } from 'react';
import { Modal, Pressable, StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import Svg, { Line } from 'react-native-svg';

import { VoiceState, type VoiceStateValue } from '@stream-io/stream-agents/video';
import { useAgentTheme } from '@stream-io/stream-agents-react-native';
import {
  VoiceIndicator,
  type VoiceIndicatorProps,
  VoiceView,
  type VoiceViewFactory,
} from '@stream-io/stream-agents-react-native/voice';

import type { Conversation } from '../../agent/conversation';
import { useAppContext } from '../../contexts/AppContext';
import { useLiveUITurn, VoiceLiveUI } from './VoiceLiveUI';

/** The colors the glow takes while the person is talking. The agent's are the theme's. */
const PERSON_COLORS = ['#ff2626'];

/** Where the call is, for a subscription. */
const callShown = ({ isActive, isCallJoined, phase }: VoiceStateValue) => ({
  isActive,
  isCallJoined,
  phase,
});

/**
 * Talking to the agent, full screen, over the conversation that was open.
 *
 * Voice is started on the conversation's own session, so the agent joins its call with
 * everything said so far, and what is said on the call is written into the same channel: the
 * chat shows it once voice mode is closed. The session's socket stays open the whole time and
 * runs the phone's tools, and a tool that asks first asks here, on a card over the call. Stream's
 * `VoiceView` shows the conversation's `VoiceState`: the agent, the captions and what failed.
 */
const VoiceModeScreen = ({
  conversation,
  onClose,
}: {
  conversation: Conversation;
  onClose: () => void;
}) => {
  const { bottom, top } = useSafeAreaInsets();
  const [voice] = useState(() => VoiceState.forSession(conversation.state));
  const views = useMemo<Partial<VoiceViewFactory>>(
    () => ({
      Indicator: (props: VoiceIndicatorProps) => <Stage conversation={conversation} {...props} />,
      TopBar: () => <BackToChat onPress={onClose} />,
    }),
    [conversation, onClose],
  );

  useEffect(() => {
    // Over by itself, as when voice stops on another device or the agent leaves the call: back
    // to the chat. A call that could not be joined stays, saying why.
    let wasJoined = false;
    return voice.state.subscribeWithSelector(callShown, ({ isActive, isCallJoined, phase }) => {
      if (isCallJoined) wasJoined = true;
      if (wasJoined && !isActive && phase.kind !== 'failed') onClose();
    });
  }, [onClose, voice]);

  // Closed any other way, such as by Android's back button: the call is hung up too.
  useEffect(() => () => voice.hangUp(), [voice]);

  return (
    <View style={[styles.screen, { paddingBottom: bottom, paddingTop: top }]}>
      <VoiceView
        autoStart
        listeningColors={PERSON_COLORS}
        onHangUp={onClose}
        viewFactory={views}
        voice={voice}
      />
    </View>
  );
};

/**
 * The glow, and under it what the agent shows while it talks: the glow makes room for it, as on
 * iOS and Android.
 */
const Stage = ({ conversation, ...props }: VoiceIndicatorProps & { conversation: Conversation }) => {
  const live = useLiveUITurn(conversation);
  return (
    <View style={styles.stage}>
      <View style={live ? styles.smallGlow : styles.glow}>
        <VoiceIndicator {...props} />
      </View>
      {live ? <VoiceLiveUI session={live.session} turn={live.turn} /> : null}
    </View>
  );
};

/** The way back to the chat, over the call, which hangs up. */
const BackToChat = ({ onPress }: { onPress: () => void }) => (
  <View style={styles.topBar}>
    <Pressable
      accessibilityLabel='Back to chat'
      accessibilityRole='button'
      hitSlop={12}
      onPress={onPress}
      style={({ pressed }) => [styles.close, pressed && styles.pressed]}
    >
      <Text style={styles.closeText}>✕</Text>
    </Pressable>
  </View>
);

/**
 * A static waveform icon. The button stays still: a live `VoiceGlow` here would redraw every frame
 * for as long as the chat is open.
 */
const VoiceIcon = ({ color, size }: { color: string; size: number }) => (
  <Svg height={size} viewBox='0 0 22 22' width={size}>
    {[
      [3, 8, 14],
      [7, 4, 18],
      [11, 2, 20],
      [15, 5, 17],
      [19, 9, 13],
    ].map(([x, y1, y2]) => (
      <Line
        key={x}
        stroke={color}
        strokeLinecap='round'
        strokeWidth={2.4}
        x1={x}
        x2={x}
        y1={y1}
        y2={y2}
      />
    ))}
  </Svg>
);

/**
 * Opens voice mode on the open conversation: a button after the composer, the size of the attach
 * button before it.
 */
export const VoiceMode = () => {
  const { conversation } = useAppContext();
  const [open, setOpen] = useState(false);
  const size = useAgentTheme().composer.inputPillHeight;
  const close = useCallback(() => setOpen(false), []);

  return (
    <>
      <Pressable
        accessibilityLabel='Start voice mode'
        accessibilityRole='button'
        disabled={!conversation}
        onPress={() => setOpen(true)}
        style={({ pressed }) => [
          styles.button,
          { borderRadius: size / 2, height: size, width: size },
          pressed && styles.pressed,
        ]}
      >
        <VoiceIcon color='#005fff' size={22} />
      </Pressable>
      <Modal animationType='slide' onRequestClose={close} visible={open && !!conversation}>
        {open && conversation ? <VoiceModeScreen conversation={conversation} onClose={close} /> : null}
      </Modal>
    </>
  );
};

const styles = StyleSheet.create({
  button: {
    alignItems: 'center',
    backgroundColor: '#ffffff',
    borderColor: '#ececec',
    borderWidth: 1,
    justifyContent: 'center',
    overflow: 'hidden',
  },
  close: {
    alignItems: 'center',
    backgroundColor: '#f2f2f2',
    borderRadius: 22,
    height: 44,
    justifyContent: 'center',
    width: 44,
  },
  closeText: { color: '#000000', fontSize: 18, fontWeight: '600' },
  glow: { alignItems: 'center', alignSelf: 'stretch' },
  pressed: { opacity: 0.7 },
  screen: { backgroundColor: '#ffffff', flex: 1 },
  smallGlow: { alignItems: 'center', width: 220 },
  stage: { alignItems: 'center', alignSelf: 'stretch', gap: 8 },
  topBar: { alignItems: 'flex-end', paddingHorizontal: 16, paddingTop: 8 },
});
