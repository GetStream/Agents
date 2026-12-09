/**
 * A semantic-release plugin, in releaseConfig (release.config.mjs): it picks which commits since
 * the last tag belong to the package, then hands only those to the stock commit analyzer and
 * release notes generator. A commit belongs when it changed a file the package ships (`paths`,
 * relative to the package's directory, where semantic-release runs), whatever its scope, or when
 * its scope is the package's (`sdk-js`, `sdk-react`, `sdk-react-native`), whatever it changed. So a
 * `feat(api)` that regenerates the SDK's types, or a `feat(sdks/react-native)` with a misspelt
 * scope, is in the release, a `fix(api)` that only adds a test is not, and a `feat(sdk-react):`
 * that changes no file still moves the package. A commit whose title is not conventional
 * (`AI-1234: ...`) and changed what the package ships is read as `other: <its title>`, which the
 * release rules make a patch: its body is never read, so a `BREAKING CHANGE:` footer under such a
 * title is not a break.
 *
 * A pull request counts once, by its title, however it was merged: only the commits on the
 * branch's first-parent line count. A squash merge is one commit named by the title. A merge commit
 * is compared with its first parent, which is what it brought into `main`, and the commits it
 * brought in are left out: their subjects are the branch's (`wip`, `address review`, `Merge branch
 * 'main' into ...`), not the pull request's. GitHub names a merge commit either by the title or as
 * "Merge pull request #123 from <branch>" with the title as its body; the latter is read by its
 * body.
 */

import { execFileSync } from "node:child_process";
import { analyzeCommits as analyze } from "@semantic-release/commit-analyzer";
import { generateNotes as notes } from "@semantic-release/release-notes-generator";

export function analyzeCommits({ scope, paths, analyzer }, context) {
  return analyze(analyzer, { ...context, commits: packageCommits(scope, paths, context) });
}

export function generateNotes({ scope, paths, notes: notesConfig }, context) {
  return notes(notesConfig, { ...context, commits: packageCommits(scope, paths, context) });
}

const pullRequestMerge = /^Merge pull request #\d+ from /;
// The conventionalcommits preset's header: `<type>(<scope>)!: <description>`.
const conventional = /^\w+(?:\(.*\))?!?: \S/;

function packageCommits(scope, paths, { cwd, commits, lastRelease, logger }) {
  if (commits.length === 0) return commits;
  const git = (...args) =>
    execFileSync("git", args, { cwd, encoding: "utf8", maxBuffer: 64 * 1024 * 1024 })
      .split("\n")
      .filter(Boolean);
  const range = ["HEAD", ...(lastRelease.gitHead ? [`^${lastRelease.gitHead}`] : [])];
  const mainline = new Set(git("rev-list", "--first-parent", ...range));
  // With a pathspec and --first-parent, git keeps a commit only when it changed something under
  // `paths` against its first parent: a merge is judged by what it brought into `main`.
  const changed = new Set(git("log", "--first-parent", "--format=%H", ...range, "--", ...paths));
  const scoped = new RegExp(`^\\w+\\(${scope}\\)!?: `);
  const picked = commits
    .filter((c) => mainline.has(c.hash))
    .map((c) => (pullRequestMerge.test(c.message) && c.body ? titled(c) : c))
    .filter((c) => changed.has(c.hash) || scoped.test(c.message))
    .map((c) => (conventional.test(c.message) ? c : other(c)));
  logger.log(`${picked.length} of ${commits.length} commits since the last tag are the package's`);
  return picked;
}

// A "Merge pull request #123 from <branch>" commit, read as the pull request's title, its body.
function titled(commit) {
  return { ...commit, message: commit.body, subject: commit.body.split("\n")[0] };
}

// A commit whose title is not conventional, read as `other: <its title>`, without its body.
function other(commit) {
  const title = commit.message.split("\n")[0];
  return { ...commit, message: `other: ${title}`, subject: `other: ${title}` };
}
