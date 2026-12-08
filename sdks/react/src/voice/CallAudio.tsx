import type { Call, StreamVideoParticipant } from "@stream-io/video-client";
import { useEffect, useRef, useState } from "react";

const ParticipantAudio = ({ call, sessionId }: { readonly call: Call; readonly sessionId: string }) => {
  const audio = useRef<HTMLAudioElement>(null);
  useEffect(() => {
    if (!audio.current) {
      return;
    }
    return call.bindAudioElement(audio.current, sessionId);
  }, [call, sessionId]);
  return <audio autoPlay ref={audio} />;
};

/** Plays the agent: an audio element bound to each other participant on the call. */
export const CallAudio = ({ call }: { readonly call: Call }) => {
  const [participants, setParticipants] = useState<readonly StreamVideoParticipant[]>([]);
  useEffect(() => {
    const subscription = call.state.remoteParticipants$.subscribe(setParticipants);
    return () => subscription.unsubscribe();
  }, [call]);
  return (
    <>
      {participants.map((participant) => (
        <ParticipantAudio call={call} key={participant.sessionId} sessionId={participant.sessionId} />
      ))}
    </>
  );
};
