/**
 * semantic-release for @stream-io/stream-agents-react, run by
 * .github/workflows/release-sdk-react.yml: commits that changed what sdks/react ships or are
 * scoped `sdk-react`, tags `sdk-react-v*`. The rules are the JS SDK's (../js/release.config.mjs).
 */

import { releaseConfig } from "../js/release.config.mjs";

export default releaseConfig("sdk-react", "@stream-io/stream-agents-react", [
  "src",
  "package.json",
]);
