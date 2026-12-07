import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { Client, ConfigurationError, supportBranchOf } from "../src/index.js";
import { setTimeout as delay } from "node:timers/promises";

import { registerChat, registerVideo, streamTokens, type ChatClient, type ChatVersion, type VideoConstructor } from "../src/stream.js";
import { captureLogs, messages, quiet } from "./logs.js";

/** The user each chat client built here was connected as. */
const connectedAs: unknown[] = [];

/** stream-chat 9's shape: no `userId`, only a `userID` set once connected. */
class Chat9 implements ChatClient {
  userID?: string;
  channel(type: string, id: string): unknown {
    return { type, id };
  }
  async connectUser(user: { id: string }): Promise<void> {
    connectedAs.push(user);
    this.userID = user.id;
  }
  async disconnectUser(): Promise<void> {}
}

/** stream-chat 10's shape: `userId` is a getter, there before anybody connects. */
class Chat10 extends Chat9 {
  get userId(): string | undefined {
    return this.userID;
  }
}

/** What stream-chat 10.0.2 exports as `version`; 9 exports none. */
const v10: ChatVersion = { major: 10 };

/**
 * The user the chat client the SDK builds is connected as, after `setUser(user)`, with the
 * `version` the installed stream-chat exports.
 */
async function connect(
  Chat: typeof Chat9,
  user: { id: string; [field: string]: unknown },
  version?: ChatVersion,
): Promise<unknown> {
  registerChat(Chat, version);
  connectedAs.length = 0;
  const api = new Client({ url: "http://127.0.0.1:9", customerId: "local", apiKey: "key" });
  await api.setUser(user, "token");
  await api.peers.chat();
  return connectedAs[0];
}

// The user `setUser` takes keeps the app's own fields top level, as stream-chat 9 does. 10
// takes them only under `custom`, and would not keep one written anywhere else.
describe("the user the built chat client connects as", () => {
  it("is the user as given, for stream-chat 9", async () => {
    const user = { id: "jim", name: "Jim", image: "https://example.com/jim.png", team: "blue" };

    assert.deepEqual(await connect(Chat9, user), user);
  });

  it("has the app's own fields under custom, for stream-chat 10", async () => {
    const user = { id: "jim", name: "Jim", image: "https://example.com/jim.png", language: "en", team: "blue" };

    assert.deepEqual(await connect(Chat10, user, v10), {
      id: "jim",
      name: "Jim",
      image: "https://example.com/jim.png",
      language: "en",
      custom: { team: "blue" },
    });
  });

  it("keeps what the app already put under custom, for stream-chat 10", async () => {
    const user = { id: "jim", custom: { team: "blue" }, mood: "fine" };

    assert.deepEqual(await connect(Chat10, user, v10), { id: "jim", custom: { mood: "fine", team: "blue" } });
  });

  it("sends no custom when there is nothing of the app's, for stream-chat 10", async () => {
    assert.deepEqual(await connect(Chat10, { id: "jim", name: "Jim" }, v10), { id: "jim", name: "Jim" });
  });

  // A linked checkout has no version injected, and stream-chat says to take it as the newest.
  it("has the app's own fields under custom, for a stream-chat build with no version", async () => {
    const user = { id: "jim", name: "Jim", team: "blue" };

    assert.deepEqual(await connect(Chat10, user, { major: 0 }), { id: "jim", name: "Jim", custom: { team: "blue" } });
  });

  // Telling the two apart by the version, not by the client: a 9 client with `userId` is still 9.
  it("is the user as given, for stream-chat 9, whatever the client looks like", async () => {
    const user = { id: "jim", team: "blue" };

    assert.deepEqual(await connect(Chat10, user), user);
  });
});

// The mark the router puts on each message it writes, read without the React components.
describe("a message's place among its alternatives", () => {
  const mark = {
    response_id: "resp_2",
    parent_response_id: "resp_1",
    question_response_id: "resp_0",
    of: "reply",
    index: 2,
    count: 3,
  };
  const expected = {
    of: "reply",
    index: 2,
    count: 3,
    responseId: "resp_2",
    parentResponseId: "resp_1",
    questionResponseId: "resp_0",
  };

  it("is read top level, where stream-chat 9 keeps the app's fields", () => {
    assert.deepEqual(supportBranchOf({ id: "m1", text: "Lisbon", support_branch: mark }), expected);
  });

  it("is read under custom, where stream-chat 10 and a read-back branch keep them", () => {
    assert.deepEqual(supportBranchOf({ id: "m1", custom: { support_branch: mark } }), expected);
  });

  it("is absent for a message with no mark or a garbled one", () => {
    assert.equal(supportBranchOf({ id: "m1", text: "From before branches" }), undefined);
    assert.equal(supportBranchOf({ id: "m1", support_branch: { ...mark, of: "sideways" } }), undefined);
    assert.equal(supportBranchOf({ id: "m1", support_branch: { ...mark, index: "2" } }), undefined);
  });

  it("is 1 of 1 for a mark with no place, a reply or a question by who wrote it", () => {
    const { of: _, index: __, count: ___, ...alone } = mark;
    assert.deepEqual(supportBranchOf({ support_branch: alone, support_runtime: { role: "assistant" } }), {
      ...expected,
      index: 1,
      count: 1,
    });
    assert.equal(
      supportBranchOf({ custom: { support_branch: alone, support_runtime: { role: "user" } } })?.of,
      "question",
    );
    assert.equal(supportBranchOf({ support_branch: alone }), undefined, "nobody to tell which it is");
  });

  it("names no parent for a conversation's first response", () => {
    const { parent_response_id: _, question_response_id: __, ...first } = mark;
    assert.deepEqual(supportBranchOf({ support_branch: first }), {
      ...expected,
      parentResponseId: "",
      questionResponseId: "",
    });
  });
});

/** Who has a Stream client of one kind connected, and whether one ever opened beside another. */
class Connections {
  readonly users = new Set<string>();
  overlapped = false;
  disconnects = 0;

  open(user: string): void {
    if (this.users.size > 0) {
      this.overlapped = true;
    }
    this.users.add(user);
  }

  close(user: string): void {
    this.users.delete(user);
    this.disconnects++;
  }
}

/**
 * Registers a chat and a video class that count their connections, each saying goodbye over
 * `goodbyeMs` before it is disconnected, as a Stream client does over the network.
 */
function counted(goodbye: { ms: number; fails?: boolean } = { ms: 0 }): { chat: Connections; video: Connections } {
  const chat = new Connections();
  const video = new Connections();
  class Chat implements ChatClient {
    userID?: string;
    channel(type: string, id: string): unknown {
      return { type, id };
    }
    async connectUser(user: { id: string }): Promise<void> {
      chat.open(user.id);
      this.userID = user.id;
    }
    async disconnectUser(): Promise<void> {
      await delay(goodbye.ms);
      chat.close(this.userID ?? "");
      if (goodbye.fails) {
        throw new Error("the network went away");
      }
    }
  }
  class Video {
    readonly streamClient: { userID?: string };
    constructor(options: { user: { id: string } }) {
      video.open(options.user.id);
      this.streamClient = { userID: options.user.id };
    }
    call(type: string, id: string): unknown {
      return { type, id };
    }
    async disconnectUser(): Promise<void> {
      await delay(goodbye.ms);
      video.close(this.streamClient.userID ?? "");
    }
  }
  registerChat(Chat);
  registerVideo(Video as VideoConstructor);
  return { chat, video };
}

async function signedIn(user: string): Promise<Client> {
  const api = new Client({ url: "http://127.0.0.1:9", customerId: "local", apiKey: "key" });
  await api.setUser({ id: user }, `token-for-${user}`);
  return api;
}

/** `work`, or a failure saying `message` when it has not settled within two seconds. */
async function within<T>(work: Promise<T>, message: string): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new assert.AssertionError({ message })), 2_000);
  });
  try {
    return await Promise.race([work, late]);
  } finally {
    clearTimeout(timer);
  }
}

/** Waits for `done` to hold, which a disconnect running in the background makes true. */
async function eventually(done: () => boolean, message: string): Promise<void> {
  const deadline = Date.now() + 2_000;
  while (!done()) {
    if (Date.now() > deadline) {
      assert.fail(message);
    }
    await delay(5);
  }
}

// Signing out has to stop the device receiving the user's chat and call events, and signing in
// as somebody else must not leave two clients of one kind connected, which Stream Video warns
// against. Swift does the same (GetStream/Agents#2736).
describe("signing out", () => {
  it("disconnects the chat and video clients built for the user", async () => {
    const { chat, video } = counted();
    const api = await signedIn("john");
    await api.peers.chat();
    await api.peers.video();

    api.clearUser();

    await eventually(() => chat.users.size === 0 && video.users.size === 0, "john is still connected");
    assert.equal(chat.disconnects, 1);
    assert.equal(video.disconnects, 1);
  });

  it("opens another user's client only once the last user's is disconnected", async () => {
    const { chat, video } = counted({ ms: 50 });
    const api = await signedIn("john");
    await api.peers.chat();
    await api.peers.video();

    await api.setUser({ id: "jane" }, "token-for-jane");
    const [janesChat, janesVideo] = await Promise.all([api.peers.chat(), api.peers.video()]);

    assert.equal(janesChat.userID, "jane");
    assert.equal(janesVideo.streamClient.userID, "jane");
    assert.equal(chat.overlapped, false, "jane's chat opened while john's was connected");
    assert.equal(video.overlapped, false, "jane's video opened while john's was connected");
    assert.deepEqual([...chat.users, ...video.users], ["jane", "jane"]);
  });

  it("keeps the clients when the same user hands over a new token", async () => {
    const { chat } = counted();
    const api = await signedIn("john");
    const first = await api.peers.chat();

    await api.setUser({ id: "john" }, "another-token");
    const second = await api.peers.chat();
    await api.disconnect();

    assert.equal(first, second);
    assert.equal(chat.disconnects, 1, "only disconnect() let it go");
  });

  it("leaves the clients the app handed over connected", async () => {
    counted();
    const api = await signedIn("john");
    let disconnects = 0;
    api.use({
      chat: {
        userID: "john",
        channel: (type: string, id: string) => ({ type, id }),
        connectUser: async () => undefined,
        disconnectUser: async () => {
          disconnects++;
        },
      },
    });
    await api.peers.chat();

    api.clearUser();
    await api.disconnect();

    assert.equal(disconnects, 0, "the app's client is the app's to disconnect");
  });

  it("builds no client while a disconnect is still under way", async () => {
    const { chat } = counted({ ms: 30 });
    const api = await signedIn("john");
    await api.peers.chat();

    const disconnecting = api.disconnect();
    await api.peers.chat();

    assert.equal(chat.overlapped, false, "a second chat client opened while the first was disconnecting");
    await disconnecting;
  });

  it("takes a clearUser with nobody signed in for no sign-out, and keeps the app's own client", async () => {
    const api = new Client({ url: "http://127.0.0.1:9", customerId: "local", apiKey: "key" });
    const given = {
      userID: "kiosk",
      channel: (type: string, id: string) => ({ type, id }),
      connectUser: async () => undefined,
      disconnectUser: async () => undefined,
    };
    api.use({ chat: given });

    api.clearUser();

    assert.equal(await api.peers.chat(), given);
  });

  it("refuses the app's own clients still connected as the last user once nobody is set", async () => {
    counted();
    const api = await signedIn("john");
    api.use({
      chat: {
        userID: "john",
        channel: (type: string, id: string) => ({ type, id }),
        connectUser: async () => undefined,
        disconnectUser: async () => undefined,
      },
      video: {
        streamClient: { userID: "john" },
        call: (type: string, id: string) => ({ type, id }),
        disconnectUser: async () => undefined,
      },
    });
    await api.peers.chat();

    api.clearUser();

    for (const opening of [api.peers.chat(), api.peers.video()]) {
      await assert.rejects(opening, (error: Error) => {
        assert.equal(error.name, "ConfigurationError");
        assert.match(error.message, /connected as john but no user is set/);
        return true;
      });
    }
  });

  it("disconnects a client still fetching its token once it has opened", async () => {
    const { chat } = counted();
    const api = new Client({ url: "http://127.0.0.1:9", customerId: "local", apiKey: "key" });
    await api.setUser({ id: "john" }, async () => {
      await delay(20);
      return "token-for-john";
    });
    const opening = api.peers.chat();
    await delay(5);

    api.clearUser();
    await opening;

    await eventually(() => chat.users.size === 0, "the client that opened after sign-out is still connected");
  });

  it("never connects a client asked for as a user who signed out before it opened", async () => {
    const { chat } = counted();
    const api = await signedIn("john");
    const opening = api.peers.chat();

    api.clearUser();

    await assert.rejects(opening, /asked for as john, who has since signed out/);
    assert.equal(chat.users.size, 0);
  });

  // A token fetch or a connect can hang (a fetch with no timeout, offline); the next user waits
  // for the last one's client no longer than a request would.
  it("opens the next user's client when the last one's never finishes opening", async () => {
    counted();
    const api = new Client({ url: "http://127.0.0.1:9", customerId: "local", apiKey: "key", timeoutMs: 50 });
    let asked = false;
    await api.setUser({ id: "john" }, () => {
      asked = true;
      return new Promise<string>(() => undefined);
    });
    void api.peers.chat();
    await eventually(() => asked, "john's token was never asked for");

    await api.setUser({ id: "jane" }, "token-for-jane");

    const jane = await within(api.peers.chat(), "jane's chat waited on john's for good");
    assert.equal(jane.userID, "jane");
    await within(api.disconnect(), "disconnect() waited on john's chat for good");
  });

  it("has disconnect() wait for a sign-out's disconnect, and disconnect nothing twice", async () => {
    const { chat } = counted({ ms: 50 });
    const api = await signedIn("john");
    await api.peers.chat();

    api.clearUser();
    await api.disconnect();

    assert.equal(chat.users.size, 0, "disconnect() returned with john still connected");
    assert.equal(chat.disconnects, 1);
  });

  it("opens the next user's client even when the last one's goodbye failed", async () => {
    const { chat } = counted({ ms: 0, fails: true });
    const api = await signedIn("john");
    await api.peers.chat();

    await api.setUser({ id: "jane" }, "token-for-jane");
    const jane = await api.peers.chat();

    assert.equal(jane.userID, "jane");
    assert.deepEqual([...chat.users], ["jane"]);
  });

  it("logs a goodbye that failed, which nobody else waits to hear of", async () => {
    counted({ ms: 0, fails: true });
    const api = await signedIn("john");
    await api.peers.chat();
    const logged = captureLogs();
    try {
      api.clearUser();
      await eventually(() => logged.length > 0, "the failed goodbye was never logged");

      assert.deepEqual(
        logged.map(({ level, message }) => `${level} ${message}`),
        ["warn [agents:stream]: the Stream chat client could not be disconnected (Error: the network went away)"],
      );
    } finally {
      quiet();
    }
  });
});

describe("the token a Stream client is handed", () => {
  it("is refused, and logged, for a connection that belongs to somebody who signed out", async () => {
    const api = await signedIn("john");
    const tokens = streamTokens(api.backend, { apiKey: "key", user: { id: "jane" }, token: "token-for-jane" }, "video");
    const logged = captureLogs();
    try {
      await assert.rejects(tokens(), ConfigurationError);

      assert.deepEqual(messages(logged), [
        "[agents:stream]: a token for the Stream video connection could not be had (ConfigurationError: the video connection belongs to jane; disconnect it after changing users)",
      ]);
      assert.ok(messages(logged).every((line) => !line.includes("token-for")), "never the token itself");
    } finally {
      quiet();
    }
  });
});
