import { existsSync } from "node:fs";

import react from "@vitejs/plugin-react";
import { defineConfig, searchForWorkspaceRoot } from "vite";

// @stream-io/stream-agents is linked from sdks/js, whose build is not checked in.
if (!existsSync(new URL("../../../sdks/js/dist/index.js", import.meta.url))) {
  throw new Error("@stream-io/stream-agents is linked from sdks/js, which is not built: run npm run sdk");
}

export default defineConfig({
  plugins: [react()],
  // @stream-io/stream-agents is linked from sdks/js (`file:` in package.json), which has its own
  // node_modules: what it imports is this app's, so the page has one copy of each.
  resolve: { dedupe: ["react", "react-dom", "stream-chat", "@stream-io/video-client", "@stream-io/state-store"] },
  server: {
    // The router takes a sign-in's return page only on the origin the session named, and an
    // http one only on localhost, so the page is always served here.
    host: "localhost",
    port: 5173,
    strictPort: true,
    // The trip components are described beside the iOS app, for every platform.
    fs: { allow: [searchForWorkspaceRoot(process.cwd()), "../swift_assistant/app/SwiftAssistant/UIComponents.json"] },
    // swift_assistant's backend answers no browser of another origin, so it is reached
    // through this server instead.
    proxy: {
      "/backend": {
        target: process.env.BACKEND_URL ?? "http://localhost:8098",
        rewrite: (path) => path.replace(/^\/backend/, ""),
      },
    },
  },
  build: { rolldownOptions: { input: { main: "index.html", connected: "connected.html" } } },
});
