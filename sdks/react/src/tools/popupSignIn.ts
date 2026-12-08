// A connector's sign-in in a popup, for `AgentSessionState`'s `signIn`: the web counterpart of
// iOS's `AIWebAuthentication.signIn`.
//
// The state hands over the router's launch page with the sign-in's handoff token in its fragment.
// The popup opens the page without it; the page asks this window for the token, then leaves for
// the provider, clearing its opener on the way. So the page the router finally sends the popup
// back to (the session's `returnUrl`, which runs `completeConnectorSignIn`) reports how it ended
// over a BroadcastChannel instead.

/** The BroadcastChannel the return page reports a sign-in's outcome on. */
export const CONNECTOR_SIGN_IN_CHANNEL = "stream-agents-connector-sign-in";

const READY = "va.connector.oauth.ready";
const HANDOFF = "va.connector.oauth.handoff";
const RESULT = "va.connector.oauth.result";

/** How the router says a sign-in ended, in the return page's `status` query parameter. */
export type ConnectorSignInStatus = "connected" | "denied" | "failed" | "account_mismatch";

const OUTCOMES: readonly string[] = ["connected", "denied", "failed", "account_mismatch"] satisfies ConnectorSignInStatus[];

const CONNECTION_ID = /^[\w-]{1,128}$/;

/** A sign-in's outcome, as the return page read it from its query. */
export type ConnectorSignInResult = {
  readonly connectionId: string;
  readonly status: ConnectorSignInStatus;
};

/**
 * Why a sign-in could not be opened: the browser blocked the popup (`blocked`), the launch page
 * never asked for the token, as when it does not take it from this origin (`unreachable`), or the
 * page carries no token to hand it (`unavailable`). The card then says the sign-in couldn't open.
 */
export class ConnectorSignInError extends Error {
  readonly reason: "blocked" | "unavailable" | "unreachable";

  constructor(reason: ConnectorSignInError["reason"]) {
    super(`The sign-in couldn't be opened (${reason}).`);
    this.name = "ConnectorSignInError";
    this.reason = reason;
  }
}

export type PopupSignInOptions = {
  /** The BroadcastChannel name, the return page's too. `CONNECTOR_SIGN_IN_CHANNEL` by default. */
  readonly channelName?: string | undefined;
  /** How often to check whether the person closed the popup, in milliseconds. 500 by default. */
  readonly closedPollIntervalMs?: number | undefined;
  /** The popup's window features. A 520 × 720 popup by default. */
  readonly popupFeatures?: string | undefined;
  readonly popupName?: string | undefined;
  /** How long the launch page has to ask for the token, in milliseconds. 15 s by default. */
  readonly readyTimeoutMs?: number | undefined;
  /** How long to wait for the outcome once the token is handed over, in milliseconds. 10 minutes, the router's consent lifetime, by default. */
  readonly timeoutMs?: number | undefined;
};

/**
 * Opens a connector's sign-in in a popup and says whether the person signed in: give it to
 * `AgentSessionState.create` as `signIn`, with the sessions' `returnUrl` a page of this origin
 * that runs `completeConnectorSignIn()`.
 *
 * ```ts
 * const state = AgentSessionState.create(agent, { session: { returnUrl }, signIn: popupSignIn() });
 * ```
 *
 * The popup opens from the click itself, at the launch page without its token, which this
 * window posts to the page's origin once the page asks. It resolves `true` once the return page
 * reports the account connected, and `false` when the popup was closed or the sign-in ended
 * otherwise. It rejects with a `ConnectorSignInError` when it could not be opened.
 */
export const popupSignIn = ({
  channelName = CONNECTOR_SIGN_IN_CHANNEL,
  closedPollIntervalMs = 500,
  popupFeatures = "popup,width=520,height=720",
  popupName = "stream-agents-sign-in",
  readyTimeoutMs = 15_000,
  timeoutMs = 10 * 60_000,
}: PopupSignInOptions = {}): ((url: string) => Promise<boolean>) => {
  return (url: string) => {
    const target = new URL(url);
    const handoffToken = new URLSearchParams(target.hash.slice(1)).get("handoff_token");
    if (!handoffToken) {
      return Promise.reject(new ConnectorSignInError("unavailable"));
    }
    // Handed over by message, so it never sits in the popup's address or history.
    target.hash = "";
    // Opened before anything is awaited, so the click still counts as the person's gesture.
    const popup = window.open(target.href, popupName, popupFeatures);
    if (!popup) {
      return Promise.reject(new ConnectorSignInError("blocked"));
    }
    return new Promise<boolean>((resolve, reject) => {
      let handedOff = false;
      let done = false;
      const stops: (() => void)[] = [];
      const finish = (outcome: boolean | ConnectorSignInError) => {
        if (done) {
          return;
        }
        done = true;
        stops.forEach((stop) => stop());
        if (outcome instanceof ConnectorSignInError) {
          reject(outcome);
        } else {
          resolve(outcome);
        }
      };

      const onMessage = (event: MessageEvent) => {
        if (handedOff || event.source !== popup || event.origin !== target.origin) {
          return;
        }
        const data = event.data as { type?: unknown } | null;
        if (data?.type !== READY) {
          return;
        }
        handedOff = true;
        popup.postMessage({ handoff_token: handoffToken, type: HANDOFF }, target.origin);
      };
      window.addEventListener("message", onMessage);
      stops.push(() => window.removeEventListener("message", onMessage));

      if (typeof BroadcastChannel !== "undefined") {
        const channel = new BroadcastChannel(channelName);
        channel.onmessage = (event: MessageEvent) => {
          const data = event.data as { status?: unknown; type?: unknown } | null;
          if (!handedOff || data?.type !== RESULT || typeof data.status !== "string" || !OUTCOMES.includes(data.status)) {
            return;
          }
          finish(data.status === "connected");
        };
        stops.push(() => channel.close());
      }

      // A launch page that never asks refused this origin as its opener.
      const readyTimer = setTimeout(() => {
        if (!handedOff) {
          popup.close();
          finish(new ConnectorSignInError("unreachable"));
        }
      }, readyTimeoutMs);
      stops.push(() => clearTimeout(readyTimer));
      const expiryTimer = setTimeout(() => finish(false), Math.max(timeoutMs, readyTimeoutMs));
      stops.push(() => clearTimeout(expiryTimer));

      // A provider's page can sever the popup from this window (Google's consent does), which
      // then looks closed while the person still decides there. So once the token is handed
      // over, a closed popup ends the sign-in only when the person is back on this page.
      const closedTimer = setInterval(() => {
        if (popup.closed && (!handedOff || document.hasFocus())) {
          finish(false);
        }
      }, closedPollIntervalMs);
      stops.push(() => clearInterval(closedTimer));
    });
  };
};

/** Reads the router's redirect to the return page: `?connection_id=…&status=…`. */
export const readConnectorSignInResult = (search: string): ConnectorSignInResult | null => {
  const params = new URLSearchParams(search);
  const connectionId = params.get("connection_id") ?? "";
  const status = params.get("status") ?? "";
  if (!CONNECTION_ID.test(connectionId) || !OUTCOMES.includes(status)) {
    return null;
  }
  return { connectionId, status: status as ConnectorSignInStatus };
};

export type CompleteConnectorSignInOptions = {
  /** The BroadcastChannel name, the same as `popupSignIn`'s. `CONNECTOR_SIGN_IN_CHANNEL` by default. */
  readonly channelName?: string | undefined;
  /** Whether to close the popup once the outcome is reported. True by default. */
  readonly close?: boolean | undefined;
  /** The query to read. `window.location.search` by default. */
  readonly search?: string | undefined;
};

/**
 * Runs on the page a sign-in comes back to, the sessions' `returnUrl`: reads `connection_id` and
 * `status` from its query, reports them to the page that opened the sign-in, and closes the
 * popup. Returns what it read, or null when the query holds no outcome.
 *
 * ```ts
 * // connected.html
 * import { completeConnectorSignIn } from "@stream-io/stream-agents-react";
 * completeConnectorSignIn();
 * ```
 */
export const completeConnectorSignIn = ({
  channelName = CONNECTOR_SIGN_IN_CHANNEL,
  close = true,
  search = typeof window === "undefined" ? "" : window.location.search,
}: CompleteConnectorSignInOptions = {}): ConnectorSignInResult | null => {
  const result = readConnectorSignInResult(search);
  if (!result) {
    return null;
  }
  if (typeof BroadcastChannel !== "undefined") {
    const channel = new BroadcastChannel(channelName);
    channel.postMessage({ connection_id: result.connectionId, status: result.status, type: RESULT });
    channel.close();
  }
  if (close && typeof window !== "undefined") {
    window.close();
  }
  return result;
};
