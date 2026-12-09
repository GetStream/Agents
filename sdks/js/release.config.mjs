/**
 * semantic-release for @stream-io/stream-agents, run by .github/workflows/release-sdk-js.yml.
 * The React and React Native views (sdks/react, sdks/react-native) are released the same way,
 * each by its own workflow, from the `releaseConfig` here with their own scope and tag.
 *
 * The repository holds every SDK, the router and the Python packages, so a release reads only
 * the package's commits: those that changed a file it ships (`paths`), whatever their scope, and
 * those with its scope (`sdk-js`, `sdk-react`, `sdk-react-native`), whatever they changed
 * (release-commits.mjs). A `feat(api)` that regenerates the SDK's types is in the release; a
 * `feat(router)` that leaves the package alone, or a `fix(api)` that only adds a test to it, is
 * not. Tags are `<scope>-v<version>`, clear of the Python `v*` and the router's `accelerate-v*`.
 *
 * semantic-release and the preset are devDependencies of the workspace root (../../package.json),
 * run with `yarn release:<scope>`, with the commit analyzer and the release notes generator that
 * release-commits.mjs imports, pinned to the versions semantic-release itself installs. The
 * preset stays on 9: semantic-release 25's notes generator ships conventional-changelog-writer 8,
 * which cannot render preset 10. semantic-release 26 brings writer 9, but it needs Node 26.13+
 * and, so far, beta plugins.
 */

import { fileURLToPath } from "node:url";
import { DEFAULT_COMMIT_TYPES } from "conventional-changelog-conventionalcommits";

const packageCommits = fileURLToPath(new URL("./release-commits.mjs", import.meta.url));
const zeroMajor = fileURLToPath(new URL("./release-zero-major.mjs", import.meta.url));

/**
 * `paths` are what the package ships, relative to its directory: the sources of its `files` in
 * package.json, and package.json itself. A commit that changes only something else (tests, docs,
 * the build and release setup) moves the version only when it carries the package's scope.
 */
export function releaseConfig(scope, packageName, paths) {
  return {
    branches: ["main"],
    tagFormat: `${scope}-v\${version}`,
    plugins: [
      [
        packageCommits,
        {
          scope,
          paths,
          // The commit analyzer's config, for the package's commits only.
          analyzer: {
            preset: "conventionalcommits",
            // The highest release among the matching rules wins, and `false` only wins when it
            // is matched first, so the catch-all leads. A commit no custom rule matches would
            // fall through to the default rules, where `feat` is a minor and a break a major.
            releaseRules: [
              { release: false },
              { type: "feat", release: "patch" },
              { type: "fix", release: "patch" },
              { type: "perf", release: "patch" },
              // A commit whose title is not conventional, as release-commits.mjs reads it.
              { type: "other", release: "patch" },
              // A breaking change moves the minor: these packages stay on 0.x.y. Going to 1.0.0
              // is a decision, made by removing this rule and release-zero-major.mjs. It holds
              // whatever the scope: a `fix(api)!` that regenerates the SDK's types may break its
              // callers, and the views take the core within one minor (`~0.9.0`), so a break
              // released as a patch would reach them. A minor too many only asks for a new range.
              { breaking: true, release: "minor" },
            ],
          },
          // The release notes generator's config, for the same commits. The commits whose title
          // is not conventional are listed under their own heading.
          notes: {
            preset: "conventionalcommits",
            presetConfig: {
              types: [...DEFAULT_COMMIT_TYPES, { type: "other", section: "Other Changes" }],
            },
          },
        },
      ],
      // Refuses any version outside 0.x.y (release-zero-major.mjs).
      zeroMajor,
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

export default releaseConfig("sdk-js", "@stream-io/stream-agents", ["src", "package.json"]);
