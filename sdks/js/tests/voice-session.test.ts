import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import {
  CallFailedError,
  CameraFrames,
  Client,
  ConfigurationError,
  Session,
  StreamAgentsError,
  isLive,
  registerCameraTrackSampler,
} from "../src/index.js";
import { VoiceSession, type VoiceStatus } from "../src/video.js";
import { inPage } from "./device.js";
import { TestRouter, type Connection } from "./router.js";
import { until } from "./stream-chat.js";

/** An observable with a current value, the shape the Video SDK's call state has. */
class Subject<T> {
  private readonly listeners = new Set<(value: T) => void>();
  constructor(private value: T) {}
  subscribe(listener: (value: T) => void): { unsubscribe(): void } {
    this.listeners.add(listener);
    listener(this.value);
    return { unsubscribe: () => this.listeners.delete(listener) };
  }
  next(value: T): void {
    this.value = value;
    this.listeners.forEach((listener) => listener(value));
  }
  get observed(): number {
    return this.listeners.size;
  }
}

/** Where a device of a call is, as the Video SDK says it. */
type DeviceStatus = "enabled" | "disabled" | undefined;

/** A Stream call that records what was done to it. Joining waits for `fail.held`, if given. */
function fakeCall(
  type: string,
  id: string,
  log: string[],
  fail: { join?: Error | undefined; held?: Promise<void> | undefined } = {},
) {
  return {
    type,
    id,
    camera: {
      selectDirection: async (direction: string) => void log.push(`camera.${direction}`),
      async enable() {
        log.push("camera.on");
        this.state.status$.next("enabled");
      },
      async disable() {
        log.push("camera.off");
        this.state.status$.next("disabled");
      },
      state: { mediaStream$: new Subject<unknown>(undefined), status$: new Subject<DeviceStatus>(undefined) },
    },
    microphone: {
      async enable() {
        log.push("mic.on");
        this.state.status$.next("enabled");
      },
      async disable() {
        log.push("mic.off");
        this.state.status$.next("disabled");
      },
      state: { status$: new Subject<DeviceStatus>(undefined) },
    },
    join: async (options: unknown) => {
      log.push(`join ${JSON.stringify(options)}`);
      await fail.held;
      if (fail.join) {
        throw fail.join;
      }
    },
    leave: async () => void log.push("leave"),
    state: {
      remoteParticipants$: new Subject<{ isSpeaking: boolean }[]>([]),
      localParticipant$: new Subject<{ isSpeaking: boolean } | undefined>(undefined),
    },
  };
}

type FakeCall = ReturnType<typeof fakeCall>;

/** Calls `told` each time the voice session's state changes from now on. */
function changes(voice: VoiceSession, told: () => void): void {
  let first = true;
  voice.state.subscribe(() => {
    if (!first) {
      told();
    }
    first = false;
  });
}

/** What the session answers the agent's look through the camera from, if anything: its own business, read here to see it let go. */
function framesOf(session: Session): CameraFrames | undefined {
  return (session as unknown as { cameraFrames?: CameraFrames }).cameraFrames;
}

/** A promise the test resolves, for a device or a leave that takes as long as the test says. */
function gate(): { wait: Promise<void>; open: () => void } {
  let open = (): void => undefined;
  const wait = new Promise<void>((resolve) => {
    open = resolve;
  });
  return { wait, open };
}

describe("VoiceSession", () => {
  let router: TestRouter;
  let api: Client;
  let log: string[];
  let calls: FakeCall[];
  let failJoin: Error | undefined;
  let holdJoin: Promise<void> | undefined;

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, customerId: "local" });
    router.serve("POST", "/v1/agents/sessions", {
      status: 201,
      body: {
        id: "sess_1",
        call_id: "sess_1",
        call_type: "agent",
        user_id: "john",
        agent_id: "john",
        state: "live",
        created_at: "2026-01-01T00:00:00Z",
      },
    });
    router.serve("POST", "/v1/agents/sessions/sess_1/stop", { status: 204 });
    log = [];
    calls = [];
    failJoin = undefined;
    holdJoin = undefined;
    api.use({
      video: {
        streamClient: { userID: "john" },
        call: (type: string, id: string) => {
          const call = fakeCall(type, id, log, { join: failJoin, held: holdJoin });
          calls.push(call);
          return call;
        },
        disconnectUser: async () => undefined,
      },
    });
  });

  afterEach(async () => {
    await router.stop();
  });

  async function started(): Promise<[VoiceSession, Connection]> {
    const starting = VoiceSession.start(api.agent("john"));
    const connection = await router.socket();
    return [await starting, connection];
  }

  it("starts a session with voice on, for the agent named", async () => {
    const [voice] = await started();
    const created = router.received.find((each) => each.path === "/v1/agents/sessions");
    assert.deepEqual(created?.body, { agent: "john", start_voice: true });
    assert.equal(voice.state.getLatestValue().status, "connecting");
    await voice.end();
  });

  it("starts a session from a page in the device's own zone", async () => {
    const [voice] = await inPage("Europe/Lisbon", started);
    const created = router.received.find((each) => each.path === "/v1/agents/sessions");
    assert.deepEqual(created?.body, { agent: "john", start_voice: true, timezone: "Europe/Lisbon" });
    await voice.end();
  });

  it("joins with the microphone on and the camera off, creating the call", async () => {
    const [voice] = await started();
    await voice.join();

    assert.deepEqual(log, ["camera.off", "mic.on", 'join {"create":true}']);
    assert.equal(voice.state.getLatestValue().call, calls[0]);
    assert.deepEqual(
      { muted: voice.state.getLatestValue().isMuted, cameraEnabled: voice.state.getLatestValue().isCameraEnabled, status: voice.state.getLatestValue().status },
      { muted: false, cameraEnabled: false, status: "idle" },
    );
    await voice.end();
  });

  it("picks the back lens before the camera is turned on, so nothing else is published", async () => {
    const [voice] = await started();
    await voice.join({ camera: true });

    assert.deepEqual(log.slice(0, 3), ["camera.back", "camera.on", "mic.on"]);
    assert.equal(voice.state.getLatestValue().isCameraEnabled, true);
    assert.ok(framesOf(voice.session), "the agent can ask what the camera showed");
    await voice.end();
    assert.equal(framesOf(voice.session), undefined);
  });

  it("joins once however many times it is asked", async () => {
    const [voice] = await started();
    await Promise.all([voice.join(), voice.join()]);
    await voice.join();
    assert.equal(log.filter((each) => each.startsWith("join")).length, 1);
    await voice.end();
  });

  it("rejects a failed join, lets go of the devices, and joins a fresh call when asked again", async () => {
    failJoin = new Error("Permission denied");
    const [voice] = await started();

    await assert.rejects(voice.join(), /Permission denied/);
    assert.deepEqual(log.slice(-2).sort(), ["camera.off", "mic.off"]);
    assert.equal(voice.state.getLatestValue().status, "idle");
    const failure = voice.state.getLatestValue().failure;
    assert.equal(failure?.message, "Permission denied", "kept for the page to show");
    // One type for whatever failed, so a page tells the SDK's failures from anything else
    // with one check, and still reaches what Stream Video threw.
    assert.ok(failure instanceof CallFailedError);
    assert.ok(failure instanceof StreamAgentsError);
    assert.equal(failure.cause, failJoin);

    failJoin = undefined;
    // The client hands back fresh calls from here on; the failed one is never reused.
    calls.splice(0);
    await voice.join();
    assert.equal(calls.length, 1);
    assert.equal(voice.state.getLatestValue().call, calls[0]);
    assert.equal(voice.state.getLatestValue().failure, undefined, "a join that works clears it");
    assert.deepEqual([calls[0]?.type, calls[0]?.id], ["agent", "sess_1"]);
    await voice.end();
  });

  it("connects again when a failed join is tried again, rather than staying idle", async () => {
    failJoin = new Error("Permission denied");
    const [voice] = await started();
    await assert.rejects(voice.join(), /Permission denied/);

    failJoin = undefined;
    const seen: VoiceStatus[] = [];
    voice.state.subscribeWithSelector(({ status }) => ({ status }), ({ status }, before) => before && seen.push(status));
    await voice.join();
    assert.deepEqual(seen, ["connecting", "idle"]);
    await voice.end();
  });

  it("mutes and unmutes the microphone", async () => {
    const [voice] = await started();
    await voice.setMuted(true);
    assert.equal(voice.state.getLatestValue().isMuted, true, "kept for when it joins");
    await voice.setMuted(false);
    assert.equal(voice.state.getLatestValue().isMuted, false);

    await voice.join();
    await voice.setMuted(true);
    assert.equal(voice.state.getLatestValue().isMuted, true);
    await voice.setMuted(false);
    assert.equal(voice.state.getLatestValue().isMuted, false);
    assert.deepEqual(log.slice(-2), ["mic.off", "mic.on"]);
    await voice.end();
  });

  it("says the microphone and the camera are as the call has them, whoever turned them on or off", async () => {
    const [voice] = await started();
    await voice.join();
    const call = calls[0]!;

    // A control of the Video SDK's own, beside this: the call is told, and this never asked.
    call.microphone.state.status$.next("disabled");
    call.camera.state.status$.next("enabled");
    const on = voice.state.getLatestValue();
    assert.deepEqual([on.isMuted, on.isCameraEnabled], [true, true]);
    assert.ok(framesOf(voice.session), "a camera turned on some other way is one the agent can look through");

    call.microphone.state.status$.next("enabled");
    call.camera.state.status$.next("disabled");
    const off = voice.state.getLatestValue();
    assert.deepEqual([off.isMuted, off.isCameraEnabled], [false, false]);
    assert.equal(framesOf(voice.session), undefined);
    await voice.end();
  });

  it("joins muted when muted while the camera was coming up, so the microphone is never published", async () => {
    const camera = gate();
    api.use({
      video: {
        streamClient: { userID: "john" },
        call: (type: string, id: string) => {
          const call = fakeCall(type, id, log);
          const enable = call.camera.enable;
          call.camera.enable = async function slow() {
            await camera.wait;
            await enable.call(this);
          };
          calls.push(call);
          return call;
        },
        disconnectUser: async () => undefined,
      },
    });
    const [voice] = await started();
    const joining = voice.join({ camera: true });
    await until(() => log.includes("camera.back"));

    await voice.setMuted(true);
    camera.open();
    await joining;

    assert.ok(!log.includes("mic.on"), "read when the microphone was set, not when dialling began");
    assert.equal(voice.state.getLatestValue().isMuted, true);
    await voice.end();
  });

  it("joins muted when muted before joining, so the microphone is never published", async () => {
    const [voice] = await started();
    await voice.setMuted(true);
    await voice.join();

    assert.deepEqual(log, ["camera.off", "mic.off", 'join {"create":true}']);
    assert.equal(voice.state.getLatestValue().isMuted, true);
    await voice.setMuted(false);
    assert.equal(log.at(-1), "mic.on");
    assert.equal(voice.state.getLatestValue().isMuted, false);
    await voice.end();
  });

  it("keeps why the camera failed until it next works, so a page shows no stale error", async () => {
    const [voice] = await started();
    await voice.join();
    const camera = calls[0]!.camera;
    const enable = camera.enable;
    camera.enable = async () => {
      throw new Error("Permission denied");
    };

    await assert.rejects(voice.setCameraEnabled(true), /Permission denied/);
    assert.equal(voice.state.getLatestValue().failure?.message, "Permission denied");

    camera.enable = enable;
    await voice.setCameraEnabled(true);
    assert.equal(voice.state.getLatestValue().failure, undefined);
    assert.equal(voice.state.getLatestValue().isCameraEnabled, true);
    await voice.end();
  });

  it("turns the camera on with the back lens, and forgets what it showed when off", async () => {
    const [voice] = await started();
    await voice.join();
    await voice.setCameraEnabled(true);
    assert.ok(framesOf(voice.session));
    framesOf(voice.session)?.record("AAAA", Date.now());

    await voice.setCameraEnabled(false);
    assert.equal(framesOf(voice.session), undefined);
    assert.equal(voice.state.getLatestValue().isCameraEnabled, false);
    assert.deepEqual(log.slice(-3), ["camera.back", "camera.on", "camera.off"]);
    await voice.end();
  });

  it("samples the camera through a registered track sampler where there is no DOM", async () => {
    const sampling: {
      id: string;
      keep: (capturedAt: number, jpeg: () => Promise<string>) => void;
      stopped: boolean;
    }[] = [];
    registerCameraTrackSampler((track, keep) => {
      const entry = { id: track.id, keep, stopped: false };
      sampling.push(entry);
      return () => {
        entry.stopped = true;
      };
    });
    try {
      const [voice] = await started();
      await voice.join();
      const stream = (id: string) => ({ getVideoTracks: () => [{ id }] });
      calls[0]!.camera.state.mediaStream$.next(stream("front"));
      assert.equal(sampling.length, 0, "nothing is sampled while the camera is off");

      await voice.setCameraEnabled(true);
      assert.deepEqual(sampling.map((entry) => entry.id), ["front"]);
      const now = Date.now();
      sampling[0]!.keep(now, async () => "AAAA");
      assert.deepEqual((await framesOf(voice.session)?.read(now, 1))?.map((frame) => frame.jpeg), ["AAAA"]);

      calls[0]!.camera.state.mediaStream$.next(stream("back"));
      assert.deepEqual(sampling.map((entry) => [entry.id, entry.stopped]), [["front", true], ["back", false]]);

      const late = sampling[1]!.keep;
      await voice.setCameraEnabled(false);
      assert.equal(sampling[1]!.stopped, true);
      late(Date.now(), async () => "BBBB");
      assert.equal(framesOf(voice.session), undefined);
      await voice.end();
    } finally {
      registerCameraTrackSampler(undefined);
    }
  });

  it("turns off a camera that came on as the call was left, and does not look through it", async () => {
    const [voice] = await started();
    await voice.join();
    const opened = gate();
    calls[0]!.camera.enable = async () => {
      log.push("camera.on");
      await opened.wait;
    };

    const enabling = voice.setCameraEnabled(true);
    await until(() => log.includes("camera.on"));
    await voice.leave();
    opened.open();
    await enabling;

    assert.equal(framesOf(voice.session), undefined, "nothing samples a call this device left");
    assert.equal(voice.state.getLatestValue().isCameraEnabled, false);
    assert.equal(log.at(-1), "camera.off", "the call left is not left filming");
  });

  it("does not show a call it left as muted when the mute lands after", async () => {
    const [voice] = await started();
    await voice.join();
    const muted = gate();
    calls[0]!.microphone.disable = async () => {
      log.push("mic.off");
      await muted.wait;
    };

    const muting = voice.setMuted(true);
    await until(() => log.includes("mic.off"));
    await voice.leave();
    muted.open();
    await muting;

    assert.equal(voice.state.getLatestValue().isMuted, false);
  });

  it("turns off a microphone that came on as the call was left", async () => {
    const [voice] = await started();
    await voice.join();
    await voice.setMuted(true);
    const unmuted = gate();
    calls[0]!.microphone.enable = async () => {
      log.push("mic.on");
      await unmuted.wait;
    };

    const unmuting = voice.setMuted(false);
    await until(() => log.at(-1) === "mic.on");
    await voice.leave();
    unmuted.open();
    await unmuting;

    assert.equal(log.at(-1), "mic.off", "the call left is not left listening");
  });

  it("closes the session it started when it leaves", async () => {
    const [voice] = await started();
    await voice.join();
    await voice.leave();

    assert.equal(log.at(-1), "leave");
    assert.equal(isLive(voice.session.state.getLatestValue()), false);
    assert.equal(voice.state.getLatestValue().call, undefined);
    assert.equal(voice.state.getLatestValue().status, "idle", "a call that is over is not still connecting");
  });

  it("refuses to rejoin an owned session after leaving stopped its agent", async () => {
    const [voice] = await started();
    await voice.leave();
    await assert.rejects(() => voice.join(), ConfigurationError);
    assert.equal(voice.state.getLatestValue().call, undefined);
    assert.equal(voice.state.getLatestValue().status, "idle");
  });

  it("shows a session that ended before it was joined as idle, rather than connecting", async () => {
    const [voice] = await started();
    await voice.session.close();

    await assert.rejects(() => voice.join(), ConfigurationError);
    assert.equal(voice.state.getLatestValue().status, "idle");
    assert.match(voice.state.getLatestValue().failure?.message ?? "", /ended/, "kept for the page to show");
  });

  it("leaves the call when its person signs out, saying so rather than that the session ended", async () => {
    await api.setUser({ id: "john", name: "John" }, "token-for-john");
    const [voice] = await started();
    await voice.join();

    api.clearUser();
    await until(() => voice.state.getLatestValue().failure !== undefined, "the page was never told why the call went");

    const { call, failure } = voice.state.getLatestValue();
    assert.equal(log.at(-1), "leave");
    assert.equal(call, undefined);
    assert.match(failure?.message ?? "", /signed out/);
    assert.match(failure?.message ?? "", /sessions\.attach/, "says how to carry on");
    assert.doesNotMatch(failure?.message ?? "", /has ended/, "the conversation goes on for their other devices");
    assert.equal(router.requestsTo("POST", "/v1/agents/sessions/sess_1/stop").length, 0);
    await assert.rejects(() => voice.join(), /signed out/);
  });

  it("refuses to join again once the session has ended under the call", async () => {
    const [voice] = await started();
    await voice.join();
    await voice.session.close();

    await assert.rejects(() => voice.join(), ConfigurationError);
    await voice.end();
  });

  it("refuses to rejoin an attached session after leaving closed its watcher", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", { body: {
      id: "sess_1", call_id: "sess_1", call_type: "agent", user_id: "john", agent_id: "john",
      state: "live", modality: "voice", created_at: "2026-01-01T00:00:00Z",
    } });
    const voice = await VoiceSession.attach(api, "sess_1");
    await router.socket();
    await voice.leave();
    await assert.rejects(() => voice.join(), ConfigurationError);
    assert.equal(voice.state.getLatestValue().call, undefined);
    assert.equal(voice.state.getLatestValue().status, "idle");
  });

  it("connects again when it joins after leaving", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    await router.socket();
    const session = await opening;
    const voice = VoiceSession.of(session);
    await voice.join();
    await voice.leave();

    const seen: VoiceStatus[] = [];
    voice.state.subscribeWithSelector(({ status }) => ({ status }), ({ status }, before) => before && seen.push(status));
    await voice.join();
    assert.deepEqual(seen, ["connecting", "idle"]);
    await voice.end();
  });

  it("refuses a join asked for while leaving closes its session, rather than dialling under it", async () => {
    const [voice, connection] = await started();
    await voice.join();
    const left = gate();
    calls[0]!.leave = async () => {
      log.push("leave");
      await left.wait;
    };

    const leaving = voice.leave();
    await until(() => log.includes("leave"));
    const refused = assert.rejects(voice.join(), ConfigurationError);
    left.open();
    await leaving;

    await refused;
    assert.equal(calls.length, 1, "no second call was dialled");
    assert.equal(voice.state.getLatestValue().call, undefined);
    assert.equal(voice.state.getLatestValue().status, "idle");
    assert.match(voice.state.getLatestValue().failure?.message ?? "", /ended/, "kept for the page to show");
    assert.deepEqual(await connection.next(), { type: "close" }, "the session it started is closed");
  });

  it("dials nothing for a join a later leave overtook before it dialled", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    await router.socket();
    const session = await opening;
    const voice = VoiceSession.of(session);
    await voice.join();
    const left = gate();
    calls[0]!.leave = async () => {
      log.push("leave");
      await left.wait;
    };

    const leaving = voice.leave();
    await until(() => log.includes("leave"));
    const joining = voice.join();
    const ending = voice.end();
    left.open();
    await Promise.all([leaving, joining, ending]);

    assert.equal(calls.length, 1, "no call was dialled only to be hung up");
    assert.equal(voice.state.getLatestValue().call, undefined);
    assert.equal(voice.state.getLatestValue().status, "idle");
    assert.equal(voice.state.getLatestValue().failure, undefined, "leaving is what was asked for");
    assert.equal(isLive(session.state.getLatestValue()), false);
  });

  it("joins a fresh call once the one it is leaving has gone, when leaving keeps the session", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    await router.socket();
    const session = await opening;
    const voice = VoiceSession.of(session);
    await voice.join();
    const left = gate();
    calls[0]!.leave = async () => {
      log.push("leave");
      await left.wait;
      log.push("left");
    };

    const leaving = voice.leave();
    await until(() => log.includes("leave"));
    const joining = voice.join();
    left.open();
    await Promise.all([leaving, joining]);

    assert.deepEqual(
      log.slice(log.indexOf("leave")),
      ["leave", "left", "camera.off", "mic.on", 'join {"create":true}'],
      "the call is left before the next is dialled",
    );
    assert.equal(voice.state.getLatestValue().call, calls[1]);
    assert.equal(isLive(session.state.getLatestValue()), true);
    await voice.end();
  });

  it("joins again after a leave asked for while joining, though that join landed after the leave", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    await router.socket();
    const voice = VoiceSession.of(await opening);
    const joined = gate();
    holdJoin = joined.wait;
    const joining = voice.join();
    await until(() => log.some((each) => each.startsWith("join")));
    holdJoin = undefined;
    const left = gate();
    calls[0]!.leave = async () => {
      log.push("leave");
      await left.wait;
    };

    const leaving = voice.leave();
    joined.open();
    await until(() => log.includes("leave"));
    const rejoining = voice.join();
    left.open();
    await Promise.all([leaving, joining, rejoining]);

    assert.equal(calls.length, 2, "the join that landed does not stand for one asked for after the leave");
    assert.equal(voice.state.getLatestValue().call, calls[1]);
    await voice.end();
  });

  it("dials a join asked for after a leave only once the join left while dialling has hung up", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    await router.socket();
    const voice = VoiceSession.of(await opening);
    const joined = gate();
    holdJoin = joined.wait;
    const joining = voice.join();
    await until(() => log.some((each) => each.startsWith("join")));
    holdJoin = undefined;

    await voice.leave();
    const rejoining = voice.join();
    await new Promise((resolve) => setTimeout(resolve, 20));
    assert.equal(calls.length, 1, "no second call while the first may still land");
    joined.open();
    await Promise.all([joining, rejoining]);

    assert.equal(calls.length, 2);
    assert.ok(log.indexOf("leave") < log.lastIndexOf(log.filter((each) => each.startsWith("join")).at(-1)!), "the stale call left before the next was dialled");
    assert.equal(voice.state.getLatestValue().call, calls[1]);
    await voice.end();
  });

  it("ends the session without waiting on a stalled dial, when leaving a second time after a rejoin", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    const connection = await router.socket();
    const voice = VoiceSession.of(await opening);
    const stalled = gate();
    holdJoin = stalled.wait;
    const joining = voice.join();
    await until(() => log.some((each) => each.startsWith("join")));
    holdJoin = undefined;

    await voice.leave();
    const rejoining = voice.join();
    const ending = voice.end();
    await until(() => !isLive(voice.session.state.getLatestValue()), "the second hang-up waited on the dial that never answered");
    await ending;
    assert.deepEqual(await connection.next(), { type: "close" }, "the session it started is closed");
    assert.equal(calls.length, 1, "the rejoin was never dialled");

    stalled.open();
    await Promise.all([joining, rejoining]);
    assert.equal(voice.state.getLatestValue().call, undefined);
  });

  it("ends the session without waiting for a join that is still dialling", async () => {
    const [voice, connection] = await started();
    const joined = gate();
    holdJoin = joined.wait;
    const joining = voice.join();
    await until(() => log.some((each) => each.startsWith("join")));

    const ending = voice.end();
    await until(() => !isLive(voice.session.state.getLatestValue()), "hanging up waited on a call that had not answered");
    await ending;
    assert.deepEqual(await connection.next(), { type: "close" }, "the session it started is closed");
    assert.equal(voice.state.getLatestValue().status, "idle");

    joined.open();
    await joining;
    assert.equal(voice.state.getLatestValue().call, undefined);
  });

  it("hangs up a call whose join lands after a leave, rather than publishing it", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    await router.socket();
    const voice = VoiceSession.of(await opening);
    const joined = gate();
    holdJoin = joined.wait;
    const joining = voice.join();
    await until(() => log.some((each) => each.startsWith("join")));

    const leaving = voice.leave();
    const shown: boolean[] = [];
    changes(voice, () => shown.push(voice.state.getLatestValue().call !== undefined));
    joined.open();
    await Promise.all([leaving, joining]);

    assert.deepEqual(shown.filter(Boolean), [], "a call this device left is never shown as joined");
    assert.deepEqual(
      log.slice(log.findIndex((each) => each.startsWith("join")) + 1).sort(),
      ["camera.off", "leave", "mic.off"],
      "the call it landed on is left, and not left listening",
    );
    assert.deepEqual(
      { call: voice.state.getLatestValue().call, muted: voice.state.getLatestValue().isMuted, status: voice.state.getLatestValue().status, failure: voice.state.getLatestValue().failure },
      { call: undefined, muted: false, status: "idle", failure: undefined },
    );
    await voice.end();
  });

  it("leaves the call and says why when the session ends under it", async () => {
    const [voice, connection] = await started();
    await voice.join();

    connection.socket.close(1000);
    await until(() => voice.state.getLatestValue().call === undefined, "still on the call of a conversation that is over");

    assert.equal(log.at(-1), "leave");
    assert.equal(voice.state.getLatestValue().status, "idle");
    assert.match(voice.state.getLatestValue().failure?.message ?? "", /ended/, "kept for the page to show");
    await voice.end();
  });

  it("leaves the call when its socket dropped and the router says the session has ended", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", { body: { id: "sess_1", call_id: "sess_1", state: "ended" } });
    const [voice, connection] = await started();
    await voice.join();

    connection.socket.terminate();
    await until(() => voice.state.getLatestValue().call === undefined, "still on the call of a session the router ended");

    assert.equal(log.at(-1), "leave");
    assert.match(voice.state.getLatestValue().failure?.message ?? "", /ended/);
    await voice.end();
  });

  it("stays on the call when the page lets go of the session, which goes on with voice on", async () => {
    const [voice] = await started();
    await voice.join();
    const call = voice.state.getLatestValue().call;

    await voice.session.detach();

    assert.equal(voice.state.getLatestValue().call, call, "still on the call");
    assert.notEqual(log.at(-1), "leave");
    assert.equal(voice.state.getLatestValue().failure, undefined);
    await voice.leave();
  });

  it("stays on the call when the session's socket drops, but says so", async () => {
    // The look-up after the drop is refused, which says nothing of whether the call goes on.
    router.serve("GET", "/v1/agents/sessions/sess_1", { status: 403, body: { error: { message: "no" } } });
    const [voice, connection] = await started();
    await voice.join();

    connection.socket.terminate();
    await until(() => voice.state.getLatestValue().failure !== undefined, "a lost conversation showed as merely idle");

    const { connection: dropped } = voice.session.state.getLatestValue();
    assert.equal(voice.state.getLatestValue().failure, dropped.kind === "disconnected" ? dropped.cause : undefined);
    assert.equal(voice.state.getLatestValue().call, calls[0], "the router may still hold the call, and the agent on it");
    assert.ok(!log.includes("leave"));
    await voice.end();
  });

  it("stays on the call of a session nothing watches, which goes on until it is closed", async () => {
    const session = await Session.open(api, { agent: "john", start_voice: true }, { watch: false });
    const voice = VoiceSession.of(session);

    await voice.join();

    assert.ok(voice.state.getLatestValue().call, "joined, and still on the call");
    assert.ok(!log.includes("leave"), "never hung up");
    await voice.leave();
  });

  it("leaves a session it was handed running, unless it ends it", async () => {
    const opening = Session.open(api, { agent: "john", start_voice: true });
    await router.socket();
    const session = await opening;

    const visitor = VoiceSession.of(session);
    await visitor.join();
    await visitor.leave();
    assert.equal(isLive(session.state.getLatestValue()), true);

    const host = VoiceSession.of(session);
    await host.join();
    await host.end();
    assert.equal(isLive(session.state.getLatestValue()), false);
  });

  it("attaches to a call by the session's id alone, and leaving keeps the session going", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", {
      body: {
        id: "sess_1",
        call_id: "sess_1",
        call_type: "agent",
        user_id: "john",
        agent_id: "john",
        state: "live",
        created_at: "2026-01-01T00:00:00Z",
      },
    });
    const attaching = VoiceSession.attach(api, "sess_1");
    const connection = await router.socket();
    const voice = await attaching;
    await voice.join();

    assert.equal(connection.path, "/v1/agents/sessions/sess_1/events");
    const sent: string[] = [];
    connection.socket.on("message", (data) => sent.push(String(data)));
    await voice.leave();
    assert.equal(isLive(voice.session.state.getLatestValue()), false, "its own watcher stopped");
    assert.equal(router.requestsTo("POST", "/v1/agents/sessions/sess_1/stop").length, 0);
    assert.deepEqual(sent.filter((frame) => frame.includes('"close"')), [], "the conversation goes on");
  });

  it("refuses a session held in writing", async () => {
    router.serve("POST", "/v1/agents/sessions", {
      status: 201,
      body: {
        id: "sess_2",
        user_id: "john",
        agent_id: "john",
        state: "live",
        created_at: "2026-01-01T00:00:00Z",
      },
    });
    const opening = Session.open(api, { agent: "john" });
    await router.socket();
    const session = await opening;

    assert.throws(() => VoiceSession.of(session), ConfigurationError);
    await session.close();
  });

  it("shows what the agent is doing, with speaking taken from the call", async () => {
    const [voice, connection] = await started();
    const seen: VoiceStatus[] = [];
    voice.state.subscribeWithSelector(({ status }) => ({ status }), ({ status }, before) => before && seen.push(status));
    await voice.join();
    const call = calls[0]!;

    // Fed through the socket, in the order a turn goes.
    async function after(frame: Record<string, unknown>): Promise<void> {
      connection.send(frame);
      for await (const event of voice.session.events()) {
        if (event.kind === frame["type"]) {
          return;
        }
      }
    }

    call.state.localParticipant$.next({ isSpeaking: true });
    await after({ type: "hearing" });
    call.state.localParticipant$.next({ isSpeaking: false });
    await after({ type: "heard" });
    await after({ type: "responding" });
    await after({ type: "delegated", skill: "vision" });
    await after({ type: "task_settled", skill: "vision" });
    call.state.remoteParticipants$.next([{ isSpeaking: true }]);
    await after({ type: "responded" });
    call.state.remoteParticipants$.next([{ isSpeaking: false }]);

    // Heard, the person is no longer being transcribed: idle until the model takes the turn up,
    // as the phones have it, rather than listening on for a reply that may never come.
    assert.deepEqual(seen, ["idle", "listening", "idle", "thinking", "speaking", "idle"]);
    await voice.end();
  });

  describe("a reply written before it is spoken", () => {
    const reply = "Octopuses have three hearts.";

    /** Sends a frame down the socket, and waits until the session has read it. */
    async function fed(voice: VoiceSession, connection: Connection, frame: Record<string, unknown>) {
      connection.send(frame);
      for await (const event of voice.session.events()) {
        if (event.kind === frame["type"]) {
          return;
        }
      }
    }

    /** A turn written in full, and its voice starting, without the call hearing it yet. */
    async function written(voice: VoiceSession, connection: Connection): Promise<void> {
      await fed(voice, connection, { type: "responding", turn_id: "t1" });
      await fed(voice, connection, { type: "response_delta", turn_id: "t1", text: reply });
      await fed(voice, connection, { type: "responded", turn_id: "t1", text: reply });
      assert.equal(voice.state.getLatestValue().status, "thinking", "written, and nothing said yet");
      await fed(voice, connection, {
        type: "speaking",
        turn_id: "t1",
        synthesis_id: "t1",
        text: reply,
        at: "2026-10-27T12:00:00Z",
      });
    }

    it("thinks until the call hears it, then speaks", async () => {
      const [voice, connection] = await started();
      await voice.join();
      const call = calls[0]!;
      const seen: VoiceStatus[] = [];
      changes(voice, () => {
        if (seen.at(-1) !== voice.state.getLatestValue().status) {
          seen.push(voice.state.getLatestValue().status);
        }
      });

      await written(voice, connection);
      assert.equal(voice.state.getLatestValue().status, "thinking", "the session says it started; the call has not heard it");
      call.state.remoteParticipants$.next([{ isSpeaking: true }]);
      call.state.remoteParticipants$.next([{ isSpeaking: false }]);

      assert.deepEqual(seen, ["thinking", "speaking", "idle"]);
      await voice.end();
    });

    it("stops thinking when the call never hears it", async () => {
      const [voice, connection] = await started();
      await voice.join();

      await written(voice, connection);
      assert.equal(voice.state.getLatestValue().status, "thinking");
      await new Promise((resolve) => setTimeout(resolve, 1_600));

      assert.equal(voice.state.getLatestValue().status, "idle");
      await voice.end();
    });
  });

  it("stops following the call once it has left", async () => {
    const [voice] = await started();
    await voice.join();
    const call = calls[0]!;
    await voice.end();

    assert.equal(call.state.remoteParticipants$.observed, 0);
    assert.equal(call.state.localParticipant$.observed, 0);
    let told = 0;
    changes(voice, () => told++);
    call.state.remoteParticipants$.next([{ isSpeaking: true }]);
    assert.equal(told, 0);
  });
});
