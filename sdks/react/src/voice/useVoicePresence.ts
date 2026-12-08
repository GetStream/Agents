import type { Session, Turn } from "@stream-io/stream-agents";
import type { Call } from "@stream-io/video-client";
import { useCallback, useEffect, useRef, useState } from "react";

import { type VoiceCaption, VoiceCaptionTracker } from "./captions.js";
import { type VoicePhase, VoicePresence } from "./presence.js";
import { useAudioLevel } from "./useAudioLevel.js";
import { VoiceMeter } from "./voiceMeter.js";

/** How often the levels are read and the phase and captions move on, in milliseconds. */
const TICK_MS = 33;

export type VoicePresenceValue = {
  /** What the agent is doing, held long enough to read. */
  readonly phase: VoicePhase;
  /** What is being said, a sentence at a time. */
  readonly caption: VoiceCaption | undefined;
  /** Whether the caption shows: while it is said, and a moment after. */
  readonly isCaptionVisible: boolean;
  /**
   * The level of whoever is talking, from 0 to 1, for a visualization's `audioLevel`: the agent's
   * while it speaks, the person's while they do, undefined otherwise. Read once a frame, so it
   * redraws nothing.
   */
  readonly audioLevel: () => number | undefined;
};

const READY: VoicePhase = { kind: "ready" };

/**
 * What a call with an agent is doing, moment to moment: who is talking and how loud, what the
 * agent is doing, and the captions. The levels come from the call's audio, the rest from the
 * session, of which only what is said on this call counts.
 */
export const useVoicePresence = (session: Session, call: Call | undefined): VoicePresenceValue => {
  const [phase, setPhase] = useState<VoicePhase>(READY);
  const [caption, setCaption] = useState<{ caption: VoiceCaption | undefined; visible: boolean }>({
    caption: undefined,
    visible: false,
  });
  const level = useRef<number | undefined>(undefined);
  const [agentStream, setAgentStream] = useState<MediaStream | undefined>(undefined);
  const [micStream, setMicStream] = useState<MediaStream | undefined>(undefined);
  const agentLevel = useAudioLevel(agentStream);
  const personLevel = useAudioLevel(micStream);

  useEffect(() => {
    if (!call) {
      return;
    }
    // The agent is the call's other participant. Its track can change when the call
    // resubscribes, so the level follows whichever one is current.
    const remote = call.state.remoteParticipants$.subscribe((participants) =>
      setAgentStream(participants.find((each) => each.audioStream)?.audioStream),
    );
    const mic = call.microphone.state.mediaStream$.subscribe((stream) => setMicStream(stream ?? undefined));
    return () => {
      remote.unsubscribe();
      mic.unsubscribe();
    };
  }, [call]);

  useEffect(() => {
    setPhase(READY);
    level.current = undefined;
    if (!call) {
      return;
    }
    const agentMeter = new VoiceMeter(0.04);
    const personMeter = new VoiceMeter(0.02);
    const presence = new VoicePresence(performance.now());
    const captions = new VoiceCaptionTracker();
    // What was said before the call is the chat's: only what is said on it moves the glow and
    // the captions.
    const before = new Set(session.state.getLatestValue().turns.map((turn) => turn.id));
    let last = performance.now();
    let shown: VoicePhase = presence.phase;

    const timer = setInterval(() => {
      const now = performance.now();
      const agent = agentMeter.read(agentLevel(), now);
      const person = personMeter.read(personLevel(), now);
      const { activity, turns } = session.state.getLatestValue();
      const latest: Turn | undefined = turns[turns.length - 1];
      const turn = latest && !before.has(latest.id) ? latest : undefined;

      const next = presence.step({
        now,
        agentAudible: agent !== undefined,
        personSpeaking: call.state.localParticipant?.isSpeaking === true,
        state: activity.kind,
        skills: activity.skills,
        turn,
      });
      if (next !== shown) {
        shown = next;
        setPhase(next);
      }
      level.current = next.kind === "speaking" ? (agent ?? 0) : next.kind === "listening" ? (person ?? 0) : undefined;

      captions.update({
        turn,
        agentIsAudible: agent !== undefined,
        agentIsAnswering: activity.kind === "responding" || activity.kind === "working",
        now,
        elapsed: now - last,
      });
      last = now;
      setCaption((was) =>
        was.caption === captions.caption && was.visible === captions.isVisible
          ? was
          : { caption: captions.caption, visible: captions.isVisible },
      );
    }, TICK_MS);
    return () => clearInterval(timer);
  }, [agentLevel, call, personLevel, session]);

  const audioLevel = useCallback(() => level.current, []);
  return { phase, caption: caption.caption, isCaptionVisible: caption.visible, audioLevel };
};
