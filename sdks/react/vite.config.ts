import { readdirSync, readFileSync } from "node:fs";
import { defineConfig, type Plugin } from "vite";

const manifest = JSON.parse(readFileSync(new URL("./package.json", import.meta.url), "utf8")) as {
  exports: Record<string, string | { default: string }>;
  dependencies: Record<string, string>;
  peerDependencies: Record<string, string>;
};

// One entry per module subpath in `exports`: "./dist/voice.js" is built from "src/voice.ts".
// `./styles.css` is the stylesheet below, not a module.
const entries = Object.fromEntries(
  Object.values(manifest.exports)
    .filter((target): target is { default: string } => typeof target === "object")
    .map(({ default: file }) => {
      const name = file.replace(/^\.\/dist\//, "").replace(/\.js$/, "");
      return [name, `src/${name}.ts`];
    }),
);

// The peers stay the app's own copies, and so do the dependencies, which the app's bundler
// resolves and splits: the highlighter and the charts load only when a reply shows one.
const external = [...Object.keys(manifest.peerDependencies), ...Object.keys(manifest.dependencies)];

const STYLES = new URL("./src/styles/", import.meta.url);

/**
 * `dist/styles.css`: the plain CSS files of `src/styles`, in the order of their names, the tokens
 * first. No component imports CSS, so the modules stay free of side effects.
 */
const stylesheet = (): Plugin => ({
  name: "stream-agents-react-styles",
  generateBundle() {
    const files = readdirSync(STYLES)
      .filter((file) => file.endsWith(".css"))
      .sort();
    const source = files.map((file) => readFileSync(new URL(file, STYLES), "utf8")).join("\n");
    this.emitFile({ type: "asset", fileName: "styles.css", source });
  },
});

export default defineConfig({
  plugins: [stylesheet()],
  build: {
    outDir: "dist",
    target: "es2023",
    minify: false,
    lib: { entry: entries, formats: ["es"], fileName: (_format, name) => `${name}.js` },
    rolldownOptions: {
      external: (id) => external.some((name) => id === name || id.startsWith(`${name}/`)),
      output: {
        // A module per source file, so the entries share one copy of each.
        preserveModules: true,
        preserveModulesRoot: "src",
        // The views run in the browser: a React Server Component that imports an entry renders
        // them as client components. The modules behind the entries are reached only through
        // them, so they need no directive of their own.
        banner: (chunk) => (chunk.isEntry ? '"use client";' : ""),
      },
    },
  },
});
