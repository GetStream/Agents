module.exports = function (api) {
  api.cache(true);
  return {
    presets: ['babel-preset-expo'],
    plugins: [
      // Needed by `@a2ui/web_core`, the A2UI renderer's core: its `zod` dependency ships `export * as`.
      '@babel/plugin-transform-export-namespace-from',
      // react-native-worklets/plugin has to be the last one
      'react-native-worklets/plugin',
    ],
  };
};
