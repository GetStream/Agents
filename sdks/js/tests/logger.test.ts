import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { ConfigurationError, RouterError, SocketClosedError, SocketSilentError } from "../src/index.js";
import { described } from "../src/logger.js";

describe("described", () => {
  it("names a refusal by its status, code and request, never the router's own words", () => {
    const refused = new RouterError(403, "POST /v1/agents/sessions", "the router answered 403: user u_9 may not", {
      code: "forbidden",
      requestId: "req_1",
    });

    assert.equal(described(refused), "HTTP 403 forbidden, request req_1");
  });

  it("names a request that got no answer without the host its cause names", () => {
    const network = new TypeError("fetch failed", { cause: new Error("connect ECONNREFUSED 10.1.2.3:8080") });
    const unanswered = new RouterError(0, "POST /v1/agents/sessions", "the router at https://router.internal:8080 did not answer", {
      cause: network,
    });

    assert.equal(described(unanswered), "RouterError, no answer");
    assert.equal(described(new Error("could not open the session", { cause: unanswered })), "Error");
  });

  it("names a socket that closed by its code, not the URL it was dialled at", () => {
    const refused = new SocketClosedError("the router refused the socket at wss://router.internal/v1/sessions/s1?token=secret");

    assert.equal(described(refused), "SocketClosedError");
    assert.equal(described(new SocketClosedError("the router closed the socket (1012: restarting)", 1012)), "SocketClosedError 1012");
    assert.equal(described(new SocketSilentError(30_000)), "SocketSilentError");
  });

  it("keeps the message of what the app threw, which is the app's own", () => {
    assert.equal(described(new Error("no such order")), "Error: no such order");
    assert.equal(described(new ConfigurationError("there is no token for the chat connection")), "ConfigurationError: there is no token for the chat connection");
    assert.equal(described(new TypeError("order.id is undefined")), "TypeError: order.id is undefined");
    assert.equal(described("a string thrown"), "a string thrown");
  });

  it("stops at a cause that loops back on itself", () => {
    const looping = new Error("looped");
    (looping as { cause?: unknown }).cause = looping;

    assert.equal(described(looping), "Error: looped");
  });
});
