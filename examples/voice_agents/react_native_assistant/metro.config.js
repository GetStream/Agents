const fs = require('fs');
const path = require('path');
const { getDefaultConfig } = require('expo/metro-config');

const config = getDefaultConfig(__dirname);

const sdkDir = process.env.STREAM_CHAT_RN_DIR;

if (sdkDir) {
  const sdkRoot = path.resolve(sdkDir);
  const sdkPackageDir = path.join(sdkRoot, 'package');
  const sdkPackages = {
    'stream-chat-expo': path.join(sdkPackageDir, 'expo-package'),
    'stream-chat-react-native-core': sdkPackageDir,
  };
  const appDependencies = new Set(Object.keys(require('./package.json').dependencies));
  const appOrigin = path.join(__dirname, 'package.json');
  const packageNameOf = (moduleName) =>
    moduleName.split('/').slice(0, moduleName.startsWith('@') ? 2 : 1).join('/');

  config.watchFolders = [sdkPackageDir, path.join(sdkRoot, 'node_modules')];
  config.resolver.resolveRequest = (context, moduleName, platform) => {
    const packageName = packageNameOf(moduleName);
    if (sdkPackages[packageName]) {
      const target = sdkPackages[packageName] + moduleName.slice(packageName.length);
      return context.resolveRequest(context, target, platform);
    }
    if (appDependencies.has(packageName) && context.originModulePath.startsWith(sdkRoot + path.sep)) {
      return context.resolveRequest({ ...context, originModulePath: appOrigin }, moduleName, platform);
    }
    return context.resolveRequest(context, moduleName, platform);
  };
}

// @stream-io/stream-agents is linked from sdks/js (`file:` in package.json), which has its own
// node_modules. What it imports is taken from this app instead, so there is one react, one
// stream-chat and one @stream-io/state-store, whose stores the AI components' hooks read.
const agentsLink = path.join(__dirname, 'node_modules/@stream-io/stream-agents');
const agentsRoot = fs.existsSync(agentsLink) ? fs.realpathSync(agentsLink) : undefined;
if (agentsRoot && !agentsRoot.includes(`${path.sep}node_modules${path.sep}`)) {
  if (!fs.existsSync(path.join(agentsRoot, 'dist'))) {
    throw new Error(`@stream-io/stream-agents is linked from ${agentsRoot}, which is not built: run npm run sdk`);
  }
  const appOrigin = path.join(__dirname, 'package.json');
  const resolve = config.resolver.resolveRequest;
  config.watchFolders = [...(config.watchFolders ?? []), agentsRoot];
  // Its own node_modules are never read, so Metro neither crawls them nor meets a second react.
  const ownModules = new RegExp(`^${agentsRoot.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}/node_modules/.*`);
  config.resolver.blockList = [].concat(config.resolver.blockList ?? [], ownModules);
  config.resolver.resolveRequest = (context, moduleName, platform) => {
    const bare = !moduleName.startsWith('.') && !moduleName.startsWith('/');
    const fromAgents = context.originModulePath.startsWith(agentsRoot + path.sep);
    const next = bare && fromAgents ? { ...context, originModulePath: appOrigin } : context;
    return resolve ? resolve(next, moduleName, platform) : next.resolveRequest(next, moduleName, platform);
  };
}

module.exports = config;
