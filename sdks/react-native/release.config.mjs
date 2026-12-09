/**
 * semantic-release for @stream-io/stream-agents-react-native, run by
 * .github/workflows/release-sdk-react-native.yml: commits scoped `sdk-react-native`, tags
 * `sdk-react-native-v*`. The rules are the JS SDK's (../js/release.config.mjs).
 */

import { releaseConfig } from "../js/release.config.mjs";

export default releaseConfig("sdk-react-native", "@stream-io/stream-agents-react-native");
