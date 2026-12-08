import { afterEach, describe, expect, it } from "vitest";

import { completeConnectorSignIn, ConnectorSignInError, popupSignIn, readConnectorSignInResult } from "../src/index.js";

const LAUNCH = "https://router.example/v1/connectors/attempts/a1/launch";
const TOKEN = "a+b&c=d";

/** The launch page as the state hands it over: the token percent-encoded in its fragment. */
const handedOver = `${LAUNCH}#handoff_token=${encodeURIComponent(TOKEN)}`;

/** A popup window, recording what this page posts it. */
class Popup {
  closed = false;
  readonly posted: { data: unknown; origin: string }[] = [];
  postMessage(data: unknown, origin: string) {
    this.posted.push({ data, origin });
  }
  close() {
    this.closed = true;
  }
}

const { open } = window;

/**
 * The browser's `window.open`, as a fixture that records what it was asked to open and opens
 * `popup`, or nothing, as when the browser blocks it.
 */
function opening(popup: Popup | null) {
  const opened: string[] = [];
  window.open = (url?: string | URL) => {
    opened.push(String(url));
    return popup as unknown as Window;
  };
  return opened;
}

/** The launch page asking its opener for the token, from `origin`. */
const ready = (source: unknown, origin: string) =>
  window.dispatchEvent(new MessageEvent("message", { data: { type: "va.connector.oauth.ready" }, origin, source: source as Window }));

afterEach(() => {
  window.open = open;
});

describe("popupSignIn", () => {
  it("opens the launch page without its token, and hands the token only to the popup at the page's origin once it asks", async () => {
    const popup = new Popup();
    const opened = opening(popup);

    const signingIn = popupSignIn({ closedPollIntervalMs: 5 })(handedOver);
    expect(opened).toEqual([LAUNCH]);

    ready(popup, "https://evil.example");
    ready(new Popup(), "https://router.example");
    expect(popup.posted).toEqual([]);

    ready(popup, "https://router.example");
    expect(popup.posted).toEqual([
      { data: { handoff_token: TOKEN, type: "va.connector.oauth.handoff" }, origin: "https://router.example" },
    ]);

    completeConnectorSignIn({ close: false, search: "?connection_id=conn_1&status=connected" });
    await expect(signingIn).resolves.toBe(true);
  });

  it("says the person did not sign in when the return page reports anything but connected", async () => {
    const popup = new Popup();
    opening(popup);
    const signingIn = popupSignIn()(handedOver);
    ready(popup, "https://router.example");

    completeConnectorSignIn({ close: false, search: "?connection_id=conn_1&status=denied" });

    await expect(signingIn).resolves.toBe(false);
  });

  it("ignores an outcome reported before the token was handed over", async () => {
    const popup = new Popup();
    opening(popup);
    const signingIn = popupSignIn({ closedPollIntervalMs: 5 })(handedOver);

    completeConnectorSignIn({ close: false, search: "?connection_id=conn_1&status=connected" });
    // Reported on a channel: it would land before the popup closing is noticed.
    await new Promise<void>((resolve) => queueMicrotask(resolve));
    popup.closed = true;

    await expect(signingIn).resolves.toBe(false);
  });

  it("says the person did not sign in when they close the popup before the page asks", async () => {
    const popup = new Popup();
    opening(popup);
    const signingIn = popupSignIn({ closedPollIntervalMs: 5 })(handedOver);

    popup.closed = true;

    await expect(signingIn).resolves.toBe(false);
  });

  it("fails when the browser blocks the popup, or the page carries no token to hand over", async () => {
    opening(null);

    await expect(popupSignIn()(handedOver)).rejects.toMatchObject({ reason: "blocked" });
    await expect(popupSignIn()(LAUNCH)).rejects.toBeInstanceOf(ConnectorSignInError);
  });

  it("fails, closing the popup, when the launch page never asks for the token", async () => {
    const popup = new Popup();
    opening(popup);

    await expect(popupSignIn({ readyTimeoutMs: 10 })(handedOver)).rejects.toMatchObject({ reason: "unreachable" });
    expect(popup.closed).toBe(true);
  });
});

describe("completeConnectorSignIn", () => {
  it("reads only an outcome the router sends, and reports nothing for another query", () => {
    expect(readConnectorSignInResult("?connection_id=conn_1&status=account_mismatch")).toEqual({
      connectionId: "conn_1",
      status: "account_mismatch",
    });
    expect(readConnectorSignInResult("?connection_id=conn_1&status=hacked")).toBeNull();
    expect(readConnectorSignInResult("?connection_id=../x&status=connected")).toBeNull();
    expect(completeConnectorSignIn({ close: false, search: "" })).toBeNull();
  });
});
