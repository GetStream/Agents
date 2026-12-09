/**
 * semantic-release for @stream-io/stream-agents-react-native, run by
 * .github/workflows/release-sdk-react-native.yml: commits that changed what sdks/react-native
 * ships or are scoped `sdk-react-native`, tags `sdk-react-native-v*`. The rules are the JS SDK's
 * (../js/release.config.mjs).
 */

import { releaseConfig } from "../js/release.config.mjs";

// Its `files` in package.json, but for README.md and LICENSE, and with the same tests left out.
export default releaseConfig("sdk-react-native", "@stream-io/stream-agents-react-native", [
  "src",
  ":(exclude,glob)src/**/__tests__/**",
  "ios",
  "android/build.gradle",
  "android/gradle.properties",
  "android/src",
  "plugin",
  "app.plugin.js",
  "react-native.config.js",
  "stream-agents-react-native.podspec",
  "package.json",
]);
