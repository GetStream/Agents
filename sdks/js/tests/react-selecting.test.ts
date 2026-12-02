import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { describe, it } from "node:test";
import { fileURLToPath } from "node:url";

import { StateStore } from "@stream-io/state-store";

import { selecting } from "../src/react.js";

describe("what a hook selects", () => {
  it("shows the newest value after its selector changed, though the old one picked the same", () => {
    const store = new StateStore({ a: 0, b: 1 });
    const latest = { current: (state: { a: number; b: number }) => ({ shown: state.a }) };
    const { subscribe, read } = selecting(store, latest);
    let told = 0;
    subscribe(() => told++);
    assert.equal(read().shown, 0);

    // A prop changed what it reads, as a tool call's id does: b, which is 1.
    latest.current = (state) => ({ shown: state.b });
    assert.equal(read().shown, 1);
    // b becomes what a held: the old selector's last pick, 0.
    store.partialNext({ b: 0 });

    assert.ok(told > 0, "told of the change");
    assert.equal(read().shown, 0);
  });

  it("tells of a selection that shrank, though every value left is the same", () => {
    const store = new StateStore<{ ids: readonly string[] }>({ ids: [] });
    const { subscribe, read } = selecting(store, { current: (state: { ids: readonly string[] }) => state.ids });
    const lengths: number[] = [];
    subscribe(() => lengths.push(read().length));

    store.partialNext({ ids: ["m1"] });
    store.partialNext({ ids: [] });

    assert.deepEqual(lengths, [1, 0]);
  });

  it("stays the same object while nothing it picks changed", () => {
    const store = new StateStore({ a: 0, b: 0 });
    const { read } = selecting(store, { current: (state: { a: number; b: number }) => ({ a: state.a }) });
    const first = read();
    store.partialNext({ b: 1 });
    assert.equal(read(), first);
  });
});

describe("the types the main entries publish", () => {
  /** The source files `entry` reaches through its imports, type-only ones included. */
  function reached(entry: string): Set<string> {
    const source = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "src");
    const seen = new Set<string>();
    const queue = [entry];
    while (queue.length > 0) {
      const file = queue.pop()!;
      if (seen.has(file)) continue;
      seen.add(file);
      const text = readFileSync(join(source, file), "utf8");
      for (const [, path] of text.matchAll(/from "(\.{1,2}\/[^"]+)\.js"/g)) {
        queue.push(join(dirname(file), `${path}.ts`));
      }
    }
    return seen;
  }

  it("never reach the optional @stream-io/video-client, which only the /video entry needs", () => {
    const source = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "src");
    for (const entry of ["index.ts", "chat.ts", "react.ts"]) {
      const offending = [...reached(entry)].filter((file) =>
        readFileSync(join(source, file), "utf8").includes('from "@stream-io/video-client"'),
      );
      assert.deepEqual(offending, [], `${entry} reaches it through ${offending.join(", ")}`);
    }
  });
});
