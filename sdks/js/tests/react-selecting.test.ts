import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { describe, it } from "node:test";
import { fileURLToPath } from "node:url";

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
