const { withPodfileProperties } = require("./configPlugins");

/**
 * Tells the package's podspec whether to compile the dictation module in, through the
 * `stream-agents.enableDictation` key of ios/Podfile.properties.json.
 */
const withStreamPodfileProperties = (configuration, props = {}) =>
  withPodfileProperties(configuration, (config) => {
    config.modResults["stream-agents.enableDictation"] = String(props.enableDictation !== false);
    return config;
  });

module.exports = withStreamPodfileProperties;
