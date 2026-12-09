// Tests release-commits.mjs on real git history, through the stock commit analyzer and notes
// generator it hands the package's commits to. Run with `node --test release-commits.test.mjs`
// from sdks/js after installing the workspace root (ci-sdks.yml does).

import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { after, describe, it } from "node:test";

import { analyzeCommits, generateNotes } from "./release-commits.mjs";
import reactNativeConfig from "../react-native/release.config.mjs";
import { releaseConfig } from "./release.config.mjs";

const [, options] = releaseConfig("sdk-js", "@stream-io/stream-agents", ["src", "package.json"]).plugins[0];
const [, reactNative] = reactNativeConfig.plugins[0];
const quiet = { log() {}, error() {}, success() {}, warn() {} };
const repos = [];

after(() => repos.forEach((repo) => rmSync(repo, { recursive: true, force: true })));

// A repository with a released package in pkg/, a tag on that release, and `build` run on top.
// Returns the context semantic-release hands a plugin, run from pkg/.
function history(build) {
  const repo = mkdtempSync(join(tmpdir(), "release-commits-"));
  repos.push(repo);
  const git = (...args) =>
    execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@t", ...args], { cwd: repo, encoding: "utf8" });
  const write = (file, text) => {
    mkdirSync(dirname(join(repo, file)), { recursive: true });
    writeFileSync(join(repo, file), text);
  };
  const commit = (message, file) => {
    if (file) write(file, `${message}\n`);
    git("add", "-A");
    git("commit", "--allow-empty", "-q", "-m", message);
  };
  git("init", "-q", "-b", "main");
  write("pkg/package.json", "{}\n");
  commit("feat(sdk-js): first release", "pkg/src/index.ts");
  git("tag", "sdk-js-v0.1.0");
  build({ git, commit });
  const records = git("log", "--format=%H%x1f%s%x1f%b%x1f%B%x1e", "sdk-js-v0.1.0..HEAD").split("\x1e");
  const commits = records
    .map((record) => record.trim())
    .filter(Boolean)
    .map((record) => {
      const [hash, subject, body, message] = record.split("\x1f");
      return { hash, subject, body: body.trim(), message: message.trim() };
    });
  return {
    cwd: join(repo, "pkg"),
    env: process.env,
    commits,
    logger: quiet,
    lastRelease: { version: "0.1.0", gitTag: "sdk-js-v0.1.0", gitHead: git("rev-parse", "sdk-js-v0.1.0").trim() },
    nextRelease: { version: "0.1.1", gitTag: "sdk-js-v0.1.1" },
    options: { repositoryUrl: "https://github.com/GetStream/Agents" },
  };
}

describe("release-commits", () => {
  it("releases a commit of another scope that changed what the package ships", async () => {
    const context = history(({ commit }) => commit("feat(api): a new field", "pkg/src/generated/api.ts"));

    assert.equal(await analyzeCommits(options, context), "patch");
  });

  it("releases a commit with a misspelt scope that changed the package", async () => {
    const context = history(({ commit }) => commit("feat(sdks/js): voice calls", "pkg/src/voice.ts"));

    assert.equal(await analyzeCommits(options, context), "patch");
  });

  it("releases nothing for a commit that changed only the package's tests and docs", async () => {
    const context = history(({ commit }) => {
      commit("fix(api): cover the new error code", "pkg/tests/errors.test.ts");
      commit("feat(api): describe the new field", "pkg/README.md");
    });

    assert.equal(await analyzeCommits(options, context), null);
  });

  it("releases nothing for a commit outside the package", async () => {
    const context = history(({ commit }) => commit("feat(router)!: a new endpoint", "router/main.go"));

    assert.equal(await analyzeCommits(options, context), null);
  });

  it("releases a commit with the package's scope that changed nothing it ships", async () => {
    const context = history(({ commit }) => commit("feat(sdk-js): release the voice calls"));

    assert.equal(await analyzeCommits(options, context), "patch");
  });

  it("moves the minor for a break of any scope that changed what the package ships", async () => {
    const context = history(({ commit }) => commit("fix(api)!: rename a field", "pkg/src/generated/api.ts"));

    assert.equal(await analyzeCommits(options, context), "minor");
  });

  it("reads a merged pull request by its title, not by the commits it brought in", async () => {
    const context = history(({ git, commit }) => {
      git("checkout", "-q", "-b", "branch");
      commit("fix(api)!: wip", "pkg/src/voice.ts");
      commit("address review", "pkg/src/voice.ts");
      git("checkout", "-q", "main");
      commit("chore: unrelated", "router/main.go");
      git(
        "merge",
        "-q",
        "--no-ff",
        "branch",
        "-m",
        "Merge pull request #7 from org/branch",
        "-m",
        "feat(api): voice calls",
      );
    });

    assert.equal(await analyzeCommits(options, context), "patch");
    const notes = await generateNotes(options, context);
    assert.match(notes, /voice calls/);
    assert.doesNotMatch(notes, /wip|address review/);
  });

  it("keeps a commit on main that a pull request's branch merged in before it was merged", async () => {
    const context = history(({ git, commit }) => {
      git("checkout", "-q", "-b", "branch");
      commit("docs: a guide", "docs/guide.md");
      git("checkout", "-q", "main");
      commit("feat(api): a new field", "pkg/src/generated/api.ts");
      git("checkout", "-q", "branch");
      git("merge", "-q", "--no-ff", "main", "-m", "Merge branch 'main' into branch");
      git("checkout", "-q", "main");
      git("merge", "-q", "--no-ff", "branch", "-m", "Merge pull request #8 from org/branch", "-m", "docs: guide");
    });

    assert.equal(await analyzeCommits(options, context), "patch");
  });

  it("releases nothing for a pull request whose branch is behind the package's last change", async () => {
    const context = history(({ git, commit }) => {
      git("checkout", "-q", "-b", "branch");
      commit("fix(sdk-dart): a Dart fix", "dart/lib.dart");
      git("checkout", "-q", "main");
      commit("chore(api): regenerate the types", "pkg/src/generated/api.ts");
      git("merge", "-q", "--no-ff", "branch", "-m", "fix(sdk-dart): a Dart fix (#9)");
    });

    assert.equal(await analyzeCommits(options, context), null);
  });

  it("releases a patch for a title that is not conventional, whatever its footer says", async () => {
    const context = history(({ commit }) =>
      commit("AI-1234: change the router\n\nBREAKING CHANGE: the router's sessions moved", "pkg/src/generated/api.ts"),
    );

    assert.equal(await analyzeCommits(options, context), "patch");
    const notes = await generateNotes(options, context);
    assert.match(notes, /### Other Changes\n\n\* AI-1234: change the router/);
    assert.doesNotMatch(notes, /BREAKING|sessions moved/);
  });

  it("releases nothing for a title that is not conventional outside what the package ships", async () => {
    const context = history(({ commit }) => {
      commit("AI-1234: cover the voice view", "pkg/tests/voice.test.ts");
      commit("[AI-1235] Router sessions", "router/sessions.go");
    });

    assert.equal(await analyzeCommits(options, context), null);
  });

  it("moves the minor for a conventional title with a breaking footer", async () => {
    const context = history(({ commit }) =>
      commit("feat(api): move them\n\nBREAKING CHANGE: the router's sessions moved", "pkg/src/generated/api.ts"),
    );

    assert.equal(await analyzeCommits(options, context), "minor");
  });

  it("releases nothing for React Native when a fix changed only tests inside its sources", async () => {
    const context = history(({ commit }) => {
      commit("fix(api): cover the voice view", "pkg/src/voice/__tests__/view.test.ts");
      commit("fix(api): cover the index", "pkg/src/__tests__/index.test.ts");
    });

    assert.equal(await analyzeCommits(reactNative, context), null);
  });

  it("releases React Native when a fix changed its native code", async () => {
    const context = history(({ commit }) => commit("fix(api): dictation on iOS", "pkg/ios/Dictation.swift"));

    assert.equal(await analyzeCommits(reactNative, context), "patch");
  });
});
