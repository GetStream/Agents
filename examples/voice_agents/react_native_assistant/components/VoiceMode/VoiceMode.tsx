// Stream's React Native video SDK, before the call's code: it sets WebRTC up for the call.
import '@stream-io/video-react-native-sdk';

import { useCallback, useEffect, useMemo, useState } from 'react';
import { Modal, PermissionsAndroid, Platform, Pressable, StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import Svg, { Line, Path, Rect } from 'react-native-svg';

import { type MediaStream as NativeMediaStream, RTCView } from '@stream-io/react-native-webrtc';
import { useStateStore } from '@stream-io/stream-agents/react';
import { VoiceState, type VoiceStateValue } from '@stream-io/stream-agents/video';
import { useAgentTheme } from '@stream-io/stream-agents-react-native';
import {
  VoiceControls,
  type VoiceControlsProps,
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

/** The call and whether its camera is on, for the camera button and its preview. */
const cameraOf = ({ call, isCameraEnabled }: VoiceStateValue) => ({ call, isCameraEnabled });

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
      Controls: (props: VoiceControlsProps) => <Controls voice={voice} {...props} />,
      Indicator: (props: VoiceIndicatorProps) => <Stage conversation={conversation} voice={voice} {...props} />,
      TopBar: () => <BackToChat onPress={onClose} />,
    }),
    [conversation, onClose, voice],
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
 * What the camera shows, the glow, and under it what the agent shows while it talks: the glow
 * makes room for both, as on iOS and Android.
 */
const Stage = ({
  conversation,
  voice,
  ...props
}: VoiceIndicatorProps & { conversation: Conversation; voice: VoiceState }) => {
  const live = useLiveUITurn(conversation);
  const { call, isCameraEnabled } = useStateStore(voice.state, cameraOf);
  return (
    <View style={styles.stage}>
      {call && isCameraEnabled ? <CameraPreview call={call} /> : null}
      <View style={live || isCameraEnabled ? styles.smallGlow : styles.glow}>
        <VoiceIndicator {...props} />
      </View>
      {live ? <VoiceLiveUI session={live.session} turn={live.turn} /> : null}
    </View>
  );
};

/**
 * What the camera shows, which is what the agent sees when it looks: this phone's own video on
 * the call. The camera button turns it on, and the call's session answers the agent's requests
 * to look with what it showed.
 */
const CameraPreview = ({ call }: { call: NonNullable<VoiceStateValue['call']> }) => {
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    const subscription = call.camera.state.mediaStream$.subscribe((stream) =>
      setUrl(stream ? (stream as unknown as NativeMediaStream).toURL() : undefined),
    );
    return () => subscription.unsubscribe();
  }, [call]);
  return (
    <View accessibilityLabel='What the agent sees' style={styles.preview}>
      {url ? <RTCView objectFit='cover' streamURL={url} style={styles.previewVideo} /> : null}
    </View>
  );
};

/** Turns the camera on or off. Android asks for the camera first, as iOS does by itself. */
const setCamera = async (voice: VoiceState, enabled: boolean) => {
  if (enabled && Platform.OS === 'android') {
    const answer = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.CAMERA);
    if (answer !== PermissionsAndroid.RESULTS.GRANTED) return;
  }
  voice.setCameraEnabled(enabled);
};

/** The call's buttons, with the camera before them once on the call. */
const Controls = ({ voice, ...props }: VoiceControlsProps & { voice: VoiceState }) => {
  const { isCameraEnabled } = useStateStore(voice.state, cameraOf);
  if (!props.isActive) return <VoiceControls {...props} />;
  return (
    <View style={styles.controls}>
      <Pressable
        accessibilityLabel={isCameraEnabled ? 'Stop showing the agent' : 'Show the agent the camera'}
        accessibilityRole='button'
        accessibilityState={{ disabled: !props.canMute, selected: isCameraEnabled }}
        disabled={!props.canMute}
        onPress={() => void setCamera(voice, !isCameraEnabled)}
        style={({ pressed }) => [
          styles.cameraButton,
          isCameraEnabled && styles.cameraButtonOn,
          !props.canMute ? styles.disabled : pressed && styles.pressed,
        ]}
      >
        <CameraIcon color={isCameraEnabled ? '#ffffff' : '#000000'} off={!isCameraEnabled} />
      </Pressable>
      <VoiceControls {...props} style={styles.controlsRow} />
    </View>
  );
};

/** A video camera, struck through while it is off. */
const CameraIcon = ({ color, off }: { color: string; off: boolean }) => (
  <Svg height={24} viewBox='0 0 24 24' width={24}>
    <Rect fill='none' height={12} rx={2.5} stroke={color} strokeWidth={2} width={13} x={2} y={6} />
    <Path d='M15 10.5 21 7v10l-6-3.5z' fill='none' stroke={color} strokeLinejoin='round' strokeWidth={2} />
    {off ? <Line stroke={color} strokeLinecap='round' strokeWidth={2} x1={3} x2={21} y1={3} y2={21} /> : null}
  </Svg>
);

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
  cameraButton: {
    alignItems: 'center',
    backgroundColor: '#f2f2f2',
    borderRadius: 28,
    height: 56,
    justifyContent: 'center',
    width: 56,
  },
  cameraButtonOn: { backgroundColor: '#000000' },
  close: {
    alignItems: 'center',
    backgroundColor: '#f2f2f2',
    borderRadius: 22,
    height: 44,
    justifyContent: 'center',
    width: 44,
  },
  closeText: { color: '#000000', fontSize: 18, fontWeight: '600' },
  controls: { alignItems: 'center', flexDirection: 'row', gap: 12, justifyContent: 'center' },
  controlsRow: { flexGrow: 0 },
  disabled: { opacity: 0.5 },
  glow: { alignItems: 'center', alignSelf: 'stretch' },
  pressed: { opacity: 0.7 },
  preview: {
    alignSelf: 'stretch',
    backgroundColor: '#ececec',
    borderRadius: 20,
    height: 260,
    marginHorizontal: 16,
    overflow: 'hidden',
  },
  previewVideo: { flex: 1 },
  screen: { backgroundColor: '#ffffff', flex: 1 },
  smallGlow: { alignItems: 'center', width: 220 },
  stage: { alignItems: 'center', alignSelf: 'stretch', gap: 8 },
  topBar: { alignItems: 'flex-end', paddingHorizontal: 16, paddingTop: 8 },
});
