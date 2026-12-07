const fs = require('fs');
const path = require('path');
const presetResolver = require(require('jest-expo/jest-preset').resolver);

// metro.config.js's rule, for the tests: @stream-io/stream-agents is the workspace's sdks/js, so
// its build's imports of this app's own dependencies (react, stream-chat, the state store) are
// resolved from the app, not from sdks/js/node_modules, whose React is another version.
const agentsDist = path.join(fs.realpathSync(path.join(__dirname, 'node_modules/@stream-io/stream-agents')), 'dist');
const appDependencies = new Set(Object.keys(require('./package.json').dependencies));
const packageNameOf = (moduleName) =>
  moduleName.split('/').slice(0, moduleName.startsWith('@') ? 2 : 1).join('/');

module.exports = (request, options) => {
  const fromAgentsBuild = options.basedir === agentsDist || options.basedir.startsWith(agentsDist + path.sep);
  return presetResolver(
    request,
    fromAgentsBuild && appDependencies.has(packageNameOf(request)) ? { ...options, basedir: __dirname } : options,
  );
};
