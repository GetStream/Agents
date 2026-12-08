// For the tests: an app's own Babel config (babel-preset-expo, or @react-native/babel-preset with
// Reanimated's worklets plugin) compiles this package's source when Metro bundles it.
module.exports = {
  presets: ["module:@react-native/babel-preset"],
  plugins: ["react-native-worklets/plugin"],
};
