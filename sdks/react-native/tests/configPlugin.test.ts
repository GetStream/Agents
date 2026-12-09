/// <reference types="node" />
import fs from "fs";
import os from "os";
import path from "path";

type Config = { name: string; slug: string; applied?: string[] };

// The `expo` of an app being configured, whose config plugin helpers say which of them ran.
const EXPO_CONFIG_PLUGINS = `
const recorded = (file) => (config) => ({ ...config, applied: [...(config.applied || []), file] });
module.exports = {
  createRunOncePlugin: (plugin) => plugin,
  withPlugins: (config, plugins) => plugins.reduce((next, [plugin, props]) => plugin(next, props), config),
  withAndroidManifest: recorded("AndroidManifest.xml"),
  withInfoPlist: recorded("Info.plist"),
  withPodfileProperties: recorded("Podfile.properties.json"),
};
`;

describe("the config plugin", () => {
  const cwd = process.cwd();
  let app: string;

  beforeEach(() => {
    app = fs.mkdtempSync(path.join(os.tmpdir(), "stream-agents-app-"));
    const expo = path.join(app, "node_modules", "expo");
    fs.mkdirSync(expo, { recursive: true });
    fs.writeFileSync(path.join(expo, "package.json"), JSON.stringify({ name: "expo", version: "58.0.0" }));
    fs.writeFileSync(path.join(expo, "config-plugins.js"), EXPO_CONFIG_PLUGINS);
    // Expo's CLI configures the app it runs in.
    process.chdir(app);
  });

  afterEach(() => {
    process.chdir(cwd);
    fs.rmSync(app, { force: true, recursive: true });
  });

  it("configures an app it is linked into from a workspace, which has the only expo", () => {
    // This package has no expo of its own here, as in a workspace whose apps keep theirs.
    const withStreamAgents = require("../app.plugin.js") as (config: Config, props?: object) => Config;
    expect(withStreamAgents({ name: "app", slug: "app" }).applied).toEqual([
      "Info.plist",
      "Podfile.properties.json",
      "AndroidManifest.xml",
    ]);
  });
});
