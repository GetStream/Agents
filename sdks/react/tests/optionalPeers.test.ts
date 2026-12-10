// @vitest-environment node
import { existsSync, readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const SRC = resolve(ROOT, "src");

const manifest = JSON.parse(readFileSync(resolve(ROOT, "package.json"), "utf8")) as {
  peerDependenciesMeta: Record<string, { optional?: boolean }>;
};

const OPTIONAL_PEERS = Object.entries(manifest.peerDependenciesMeta)
  .filter(([, meta]) => meta.optional)
  .map(([name]) => name);

const IMPORT_SPECIFIERS = /(?:from\s+|import\s*\(\s*)["']([^"']+)["']/g;

const resolveLocalSource = (fromFile: string, specifier: string): string | undefined => {
  const base = resolve(dirname(fromFile), specifier).replace(/\.js$/, "");
  for (const candidate of [`${base}.ts`, `${base}.tsx`, `${base}.js`, resolve(base, "index.ts"), resolve(base, "index.tsx")]) {
    if (existsSync(candidate)) {
      return candidate;
    }
  }
  return undefined;
};

const collectExternalImports = (entryFile: string): Set<string> => {
  const visited = new Set<string>();
  const externals = new Set<string>();
  const stack = [entryFile];
  while (stack.length > 0) {
    const file = stack.pop()!;
    if (visited.has(file)) continue;
    visited.add(file);
    const source = readFileSync(file, "utf8");
    for (const match of source.matchAll(IMPORT_SPECIFIERS)) {
      const specifier = match[1];
      if (!specifier) continue;
      if (specifier.startsWith(".")) {
        const next = resolveLocalSource(file, specifier);
        if (next) stack.push(next);
      } else {
        externals.add(specifier);
      }
    }
  }
  return externals;
};

describe("optional peer boundaries", () => {
  it("never reaches any optional peer dependency from the root entry", () => {
    const imports = [...collectExternalImports(resolve(SRC, "index.ts"))];
    const leaked = imports.filter((specifier) =>
      OPTIONAL_PEERS.some((peer) => specifier === peer || specifier.startsWith(`${peer}/`)),
    );
    expect(leaked).toEqual([]);
  });

  it("keeps chart.js and react-syntax-highlighter isolated to /charts and /code", () => {
    const chartsImports = [...collectExternalImports(resolve(SRC, "charts.ts"))];
    const codeImports = [...collectExternalImports(resolve(SRC, "code.ts"))];

    expect(chartsImports.some((specifier) => specifier === "chart.js" || specifier.startsWith("chart.js/"))).toBe(true);
    expect(chartsImports.some((specifier) => specifier.startsWith("react-syntax-highlighter"))).toBe(false);

    expect(codeImports.some((specifier) => specifier.startsWith("react-syntax-highlighter"))).toBe(true);
    expect(codeImports.some((specifier) => specifier === "chart.js" || specifier.startsWith("chart.js/"))).toBe(false);
  });

  it("never depends on or imports stream-chat or use-sync-external-store", () => {
    const pkg = JSON.parse(readFileSync(resolve(ROOT, "package.json"), "utf8")) as {
      dependencies?: Record<string, string>;
      peerDependencies?: Record<string, string>;
    };
    expect(pkg.dependencies?.["stream-chat"]).toBeUndefined();
    expect(pkg.peerDependencies?.["stream-chat"]).toBeUndefined();
    expect(pkg.dependencies?.["use-sync-external-store"]).toBeUndefined();
    expect(pkg.peerDependencies?.["use-sync-external-store"]).toBeUndefined();

    const imports = [...collectExternalImports(resolve(SRC, "index.ts"))];
    expect(imports.some((specifier) => specifier === "stream-chat" || specifier.startsWith("stream-chat/"))).toBe(false);
    expect(
      imports.some(
        (specifier) => specifier === "use-sync-external-store" || specifier.startsWith("use-sync-external-store/"),
      ),
    ).toBe(false);
  });
});
