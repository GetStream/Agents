/**
 * The browser's `SpeechRecognition`, which happy-dom has none of, as a test fixture: it records
 * each recognizer made, how it was set up and what it was asked, and lets a test say what was
 * heard or what went wrong.
 */
export class FakeSpeechRecognition {
  static instances: FakeSpeechRecognition[] = [];

  lang = "";
  continuous = true;
  interimResults = false;
  maxAlternatives = 0;
  onstart: (() => unknown) | null = null;
  onend: (() => unknown) | null = null;
  onerror: ((event: { readonly error: string }) => unknown) | null = null;
  onresult: ((event: { readonly results: ArrayLike<unknown> }) => unknown) | null = null;
  /** How many times each was asked. */
  starts = 0;
  stops = 0;
  aborts = 0;
  /** Set to make `start` throw, as a browser does when it is already listening. */
  failsToStart = false;

  constructor() {
    FakeSpeechRecognition.instances.push(this);
  }

  start() {
    if (this.failsToStart) {
      throw new DOMException("recognition has already started", "InvalidStateError");
    }
    this.starts += 1;
    this.onstart?.();
  }

  stop() {
    this.stops += 1;
    this.onend?.();
  }

  abort() {
    this.aborts += 1;
    this.onend?.();
  }

  /** What was heard, as results: each `[transcript, isFinal]`. */
  hear(...results: readonly (readonly [string, boolean])[]) {
    this.onresult?.({ results: results.map(([transcript, isFinal]) => Object.assign([{ transcript, confidence: 1 }], { isFinal })) });
  }

  /** A failure with the browser's error code, then the end it brings. */
  fail(error: string) {
    this.onerror?.({ error });
    this.onend?.();
  }
}

/** Gives the page `SpeechRecognition`, or with `webkit`, only Safari's and Chrome's prefixed one. */
export const installFakeSpeechRecognition = ({ webkit = false } = {}) => {
  FakeSpeechRecognition.instances = [];
  Object.defineProperty(window, webkit ? "webkitSpeechRecognition" : "SpeechRecognition", {
    configurable: true,
    value: FakeSpeechRecognition,
    writable: true,
  });
};

export const uninstallFakeSpeechRecognition = () => {
  Reflect.deleteProperty(window, "SpeechRecognition");
  Reflect.deleteProperty(window, "webkitSpeechRecognition");
  FakeSpeechRecognition.instances = [];
};

/** The recognizer made last; throws when none was. */
export const latestRecognition = (): FakeSpeechRecognition => {
  const instance = FakeSpeechRecognition.instances.at(-1);
  if (!instance) {
    throw new Error("No SpeechRecognition was made");
  }
  return instance;
};
