/**
 * A semantic-release plugin, in releaseConfig (release.config.mjs): the JS SDK, the React views
 * and the React Native views are released only as 0.x.y. The rules there already keep a breaking
 * change on the minor, so what this stops is 1.0.0 by accident: a package with no tag yet, which
 * semantic-release starts at 1.0.0, or a change to those rules. It runs in a dry run too.
 * Going to 1.0.0 is a decision, made by removing this plugin and the rule.
 */
export function verifyRelease(_config, { nextRelease, lastRelease }) {
  if (nextRelease.version.startsWith("0.")) return;
  const reason = lastRelease.version
    ? `the release rules raised ${lastRelease.version} to it`
    : `there is no ${nextRelease.gitTag.replace(/v[^v]*$/, "v*")} tag yet: publish the first version by hand and tag it, as the release-sdks skill says`;
  throw new Error(`${nextRelease.version} is not a 0.x.y version, and these packages stay on 0.x.y: ${reason}.`);
}
