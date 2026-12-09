const fs = require('fs');
const path = require('path');
const presetResolver = require(require('jest-expo/jest-preset').resolver);

// metro.config.js's rule, for the tests: @stream-io/stream-agents is the workspace's sdks/js, and
// @stream-io/stream-agents-react-native its sdks/react-native, so their imports of this app's own
// dependencies (react, stream-chat, the state store) are resolved from the app, not from their
// own node_modules, whose React is another version.
const foreignRoots = [
  path.join(fs.realpathSync(path.join(__dirname, 'node_modules/@stream-io/stream-agents')), 'dist'),
  fs.realpathSync(path.join(__dirname, 'node_modules/@stream-io/stream-agents-react-native')),
];
const appDependencies = new Set(Object.keys(require('./package.json').dependencies));
const packageNameOf = (moduleName) =>
  moduleName.split('/').slice(0, moduleName.startsWith('@') ? 2 : 1).join('/');

module.exports = (request, options) => {
  const fromForeignCode = foreignRoots.some(
    (root) => options.basedir === root || options.basedir.startsWith(root + path.sep),
  );
  return presetResolver(
    request,
    fromForeignCode && appDependencies.has(packageNameOf(request)) ? { ...options, basedir: __dirname } : options,
  );
};
