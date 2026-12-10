import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import { AgentChat } from "../src/chat.js";
import { LiteChatClient } from "../src/chat-client.js";
import { followRewinds } from "../src/branches.js";
import { TestRouter } from "./router.js";
import { until } from "./stream-chat.js";

const CID = "agent:support-1";
const QUERY_PATH = "/api/v2/chat/channels/agent/support-1/query";

function msg(id: string, second: number, extra: Record<string, unknown> = {}): Record<string, unknown> {
  const ns = Date.UTC(2026, 0, 1, 0, 0, second) * 1e6;
  return {
    id,
    cid: CID,
    text: id,
    type: "regular",
    user: { id: "john" },
    created_at: ns,
    updated_at: ns,
    ...extra,
  };
}

describe("LiteChatClient", () => {
  let server: TestRouter;

  beforeEach(async () => {
    server = await TestRouter.start();
  });

  afterEach(async () => {
    await server.stop();
  });

  it("authenticates on /api/v2/connect, watches a channel, streams updates, and paginates older messages", async () => {
    const client = new LiteChatClient("key_123", { baseURL: server.url, pingIntervalMs: 50, connectionCheckTimeoutMs: 5_000 });
    const connecting = client.connectUser({ id: "john", name: "John" }, "jwt_1");
    const ws = await server.socket();

    assert.equal(ws.path, "/api/v2/connect");
    assert.equal(ws.query.get("api_key"), "key_123");
    assert.equal(ws.query.get("stream-auth-type"), "jwt");

    const auth = await ws.next();
    assert.deepEqual(auth, {
      token: "jwt_1",
      user_details: { id: "john", name: "John" },
      products: ["chat"],
    });

    ws.send({ type: "connection.ok", connection_id: "conn_abc", me: { id: "john" } });
    await connecting;
    assert.equal(client.userId, "john");

    // Health check ping is sent on schedule after connection.ok.
    const ping = await ws.next();
    assert.ok(Array.isArray(ping));
    assert.equal((ping as { type?: string }[])[0]?.type, "health.check");

    server.serve("POST", QUERY_PATH, (request) => {
      const body = request.body as { messages?: { id_lt?: string } };
      if (body.messages?.id_lt === "m2") {
        return { body: { channel: { cid: CID }, messages: [msg("m1", 1)] } };
      }
      return {
        body: {
          channel: { cid: CID },
          messages: [
            msg("m3", 3),
            msg("m2", 2),
            msg("reply_in_thread", 4, { parent_id: "m2" }),
          ],
        },
      };
    });

    const channel = client.channel("agent", "support-1");
    const received: string[] = [];
    channel.on((event) => received.push(event.type));

    await channel.watch({ messages: { limit: 30 } });
    const watchReq = server.received.find((req) => req.path === QUERY_PATH);
    assert.ok(watchReq);
    assert.equal(watchReq.query.get("api_key"), "key_123");
    assert.equal(watchReq.query.get("user_id"), "john");
    assert.equal(watchReq.query.get("connection_id"), "conn_abc");
    assert.equal(watchReq.headers["authorization"], "jwt_1");
    assert.equal(watchReq.headers["stream-auth-type"], "jwt");

    // Sorted oldest first, thread reply excluded.
    assert.deepEqual(
      channel.state.messages.map((m) => m.id),
      ["m2", "m3"],
    );

    // Older page merges cleanly ahead of existing messages.
    await channel.query({ messages: { id_lt: "m2", limit: 30 } });
    assert.deepEqual(
      channel.state.messages.map((m) => m.id),
      ["m1", "m2", "m3"],
    );

    // Live message.new, message.updated, and hard message.deleted over WS.
    ws.send({ type: "message.new", cid: CID, message: msg("m4", 4, { text: "hel" }) });
    await until(() => channel.state.messages.some((m) => m.id === "m4"));
    ws.send({ type: "message.updated", cid: CID, message: msg("m4", 4, { text: "hello" }) });
    await until(() => channel.state.messages.find((m) => m.id === "m4")?.["text"] === "hello");
    ws.send({ type: "message.deleted", cid: CID, hard_delete: true, message: { id: "m2" } });
    await until(() => !channel.state.messages.some((m) => m.id === "m2"));

    assert.deepEqual(
      channel.state.messages.map((m) => m.id),
      ["m1", "m3", "m4"],
    );
    assert.deepEqual(received, ["message.new", "message.updated", "message.deleted"]);

    await client.disconnectUser();
  });

  it("refreshes an expired token on both WebSocket connect and HTTP channel query", async () => {
    let minted = 0;
    const client = new LiteChatClient("key_123", { baseURL: server.url });
    const connecting = client.connectUser({ id: "john" }, async () => `jwt_${++minted}`);

    // First WS attempt gets TOKEN_EXPIRED (code 40).
    const ws1 = await server.socket();
    const auth1 = await ws1.next();
    assert.equal(auth1["token"], "jwt_1");
    ws1.send({ error: { code: 40, StatusCode: 401, message: "token expired" } });

    // Second WS attempt refreshes the token and succeeds.
    const ws2 = await server.socket();
    const auth2 = await ws2.next();
    assert.equal(auth2["token"], "jwt_2");
    ws2.send({ type: "connection.ok", connection_id: "conn_2" });
    await connecting;

    // Channel query gets 401 / code 40 once, refreshes token, and retries.
    server.serve("POST", QUERY_PATH, (_req, calls) =>
      calls === 0
        ? { status: 401, body: { code: 40, message: "token expired" } }
        : { body: { channel: { cid: CID }, messages: [msg("m1", 1)] } },
    );

    const channel = client.channel("agent", "support-1");
    await channel.watch({ messages: { limit: 10 } });
    const queries = server.received.filter((req) => req.path === QUERY_PATH);
    assert.equal(queries.length, 2);
    assert.equal(queries[0]?.headers["authorization"], "jwt_2");
    assert.equal(queries[1]?.headers["authorization"], "jwt_3");
    assert.deepEqual(
      channel.state.messages.map((m) => m.id),
      ["m1"],
    );

    await client.disconnectUser();
  });

  it("reconnects after a socket drop, emits connection.changed, and works with AgentChat and followRewinds", async () => {
    const client = new LiteChatClient("key_123", { baseURL: server.url });
    const states: boolean[] = [];
    client.on("connection.changed", (event) => {
      if (typeof event.online === "boolean") states.push(event.online);
    });

    const connecting = client.connectUser({ id: "john" }, "jwt_1");
    const ws1 = await server.socket();
    await ws1.next();
    ws1.send({ type: "connection.ok", connection_id: "conn_1" });
    await connecting;

    let watchCount = 0;
    server.serve("POST", QUERY_PATH, () => {
      watchCount += 1;
      return {
        body: {
          channel: { cid: CID },
          messages: watchCount === 1 ? [msg("m1", 1), msg("m2", 2)] : [msg("m1", 1), msg("m2", 2), msg("m3", 3)],
        },
      };
    });

    const channel = client.channel("agent", "support-1");
    const unfollow = followRewinds(client, channel, CID);
    const chat = new AgentChat({ open: () => Promise.reject(new Error("unused")) });
    await chat.follow(channel);

    assert.deepEqual(
      chat.state.getLatestValue().messages.map((m) => m.id),
      ["m1", "m2"],
    );

    // Drop the socket abruptly; client reconnects and AgentChat re-watches the latest page.
    ws1.socket.terminate();
    const ws2 = await server.socket();
    await ws2.next();
    ws2.send({ type: "connection.ok", connection_id: "conn_2" });

    await until(() => chat.state.getLatestValue().messages.length === 3);
    assert.deepEqual(states, [false, true]);

    // A rewind event runs followRewinds (client listener) before readerV9 (channel listener).
    server.serve("POST", QUERY_PATH, () => ({ body: { channel: { cid: CID }, messages: [msg("m1", 1)] } }));
    ws2.send({
      type: "channel.rewound",
      cid: CID,
      rewind: { id: "rw_1", message_id: "m1", inclusive: false, created_at: Date.UTC(2026, 0, 1, 0, 0, 5) * 1e6 },
    });

    await until(() => chat.state.getLatestValue().messages.length === 1);
    assert.deepEqual(
      chat.state.getLatestValue().messages.map((m) => m.id),
      ["m1"],
    );

    unfollow?.();
    await chat.close();
    await client.disconnectUser();
  });
});
