/**
 * semantic-release for @stream-io/stream-agents, run by .github/workflows/release-sdk-js.yml.
 * The React and React Native views (sdks/react, sdks/react-native) are released the same way,
 * each by its own workflow, from the `releaseConfig` here with their own scope and tag.
 *
 * The repository holds every SDK, the router and the Python packages, so a release reads
 * only commits with the package's scope (`sdk-js`, `sdk-react`, `sdk-react-native`): a
 * `feat(router)!:` that happens to touch this directory must not move this package. Tags are
 * `<scope>-v<version>`, clear of the Python `v*` and the router's `accelerate-v*`.
 *
 * semantic-release and the preset are devDependencies of the workspace root (../../package.json),
 * run with `yarn release:<scope>`. The preset stays on 9: semantic-release 25's notes generator
 * ships conventional-changelog-writer 8, which cannot render preset 10. semantic-release 26
 * brings writer 9, but it needs Node 26.13+ and, so far, beta plugins.
 */

import { fileURLToPath } from "node:url";

const zeroMajor = fileURLToPath(new URL("./release-zero-major.mjs", import.meta.url));

export function releaseConfig(scope, packageName) {
  return {
    branches: ["main"],
    tagFormat: `${scope}-v\${version}`,
    plugins: [
      [
        "@semantic-release/commit-analyzer",
        {
          preset: "conventionalcommits",
          // The highest release among the matching rules wins, and `false` only wins when it
          // is matched first, so the catch-all leads. A commit no custom rule matches would
          // fall through to the default rules and release on any scope.
          releaseRules: [
            { release: false },
            { scope, type: "feat", release: "patch" },
            { scope, type: "fix", release: "patch" },
            { scope, type: "perf", release: "patch" },
            // A breaking change moves the minor: these packages stay on 0.x.y. Going to 1.0.0
            // is a decision, made by removing this rule and release-zero-major.mjs.
            { scope, breaking: true, release: "minor" },
          ],
        },
      ],
      // Refuses any version outside 0.x.y (release-zero-major.mjs).
      zeroMajor,
      [
        "@semantic-release/release-notes-generator",
        { preset: "conventionalcommits", presetConfig: { scope, scopeOnly: true } },
      ],
      "@semantic-release/npm",
      [
        "@semantic-release/github",
        {
          // A draft, published by the workflow with `--latest=false`, so the repository's
          // latest release stays the repository's vX.Y.Z release.
          draftRelease: true,
          releaseNameTemplate: `${packageName} v<%= nextRelease.version %>`,
          // Every commit since the last tag is in context, router ones included, so a comment
          // or label per resolved pull request would land on work that is not in this package.
          successComment: false,
          releasedLabels: false,
          failTitle: `The ${scope} release is failing`,
        },
      ],
    ],
  };
}

export default releaseConfig("sdk-js", "@stream-io/stream-agents");
