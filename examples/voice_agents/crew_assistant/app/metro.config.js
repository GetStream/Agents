const fs = require('fs');
const path = require('path');
const { getDefaultConfig } = require('expo/metro-config');

const config = getDefaultConfig(__dirname);

// Code from outside this app is read where it really is, so a package it imports would come
// from beside it: a second React breaks hooks, and a second StateStore or chat client is not
// the one the app holds. Its imports of the app's own dependencies are resolved from the app.
// Expo already watches the workspace.
//
// - @stream-io/stream-agents is the workspace's sdks/js, linked into node_modules.
// - @stream-io/stream-agents-react-native is the workspace's sdks/react-native, read from its
//   TypeScript source. Its own node_modules count too, so a package only it depends on, such as
//   @legendapp/list, imports the app's React and React Native.
// - STREAM_CHAT_RN_DIR, when set, is a checkout of the chat SDK, read from its source:
//   `STREAM_CHAT_RN_DIR=~/Projects/stream-chat-react-native yarn expo start`.
const foreignRoots = [
  path.join(fs.realpathSync(path.join(__dirname, 'node_modules/@stream-io/stream-agents')), 'dist'),
  fs.realpathSync(path.join(__dirname, 'node_modules/@stream-io/stream-agents-react-native')),
];
const aliases = {};

const sdkDir = process.env.STREAM_CHAT_RN_DIR;
if (sdkDir) {
  const sdkRoot = path.resolve(sdkDir);
  const sdkPackageDir = path.join(sdkRoot, 'package');
  aliases['stream-chat-expo'] = path.join(sdkPackageDir, 'expo-package');
  aliases['stream-chat-react-native-core'] = sdkPackageDir;
  foreignRoots.push(sdkRoot);
  config.watchFolders = [...config.watchFolders, sdkPackageDir, path.join(sdkRoot, 'node_modules')];
}

// Metro warns of require cycles only outside node_modules; this code is a dependency, read from
// where it really is, so it is spared them too. The app matches them against module names
// relative to the project, such as ../../../sdks/js/dist/client.js.
const escapeRegExp = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
config.resolver.requireCycleIgnorePatterns = [
  ...config.resolver.requireCycleIgnorePatterns,
  ...foreignRoots.map((root) => new RegExp(`^${escapeRegExp(path.relative(config.projectRoot, root) + path.sep)}`)),
];

const appOrigin = path.join(__dirname, 'package.json');
const appDependencies = new Set(Object.keys(require('./package.json').dependencies));
const packageNameOf = (moduleName) =>
  moduleName.split('/').slice(0, moduleName.startsWith('@') ? 2 : 1).join('/');

config.resolver.resolveRequest = (context, moduleName, platform) => {
  const packageName = packageNameOf(moduleName);
  if (aliases[packageName]) {
    const target = aliases[packageName] + moduleName.slice(packageName.length);
    return context.resolveRequest(context, target, platform);
  }
  const fromForeignCode = foreignRoots.some((root) => context.originModulePath.startsWith(root + path.sep));
  if (fromForeignCode && appDependencies.has(packageName)) {
    return context.resolveRequest({ ...context, originModulePath: appOrigin }, moduleName, platform);
  }
  return context.resolveRequest(context, moduleName, platform);
};

module.exports = config;
