#!/usr/bin/env bash
# Puts the newest stream-chat of a major (old enough for .yarnrc.yml's npmMinimalAgeGate) in
# place of the one the lockfile pins, for CI to run the suite against:
#
#     scripts/use-stream-chat.sh 9
#
# It changes package.json and the root yarn.lock, and installs only this workspace (the example
# apps' node_modules go), so it is for a throwaway checkout. Prints the version installed and
# fails if it is not of that major.
set -euo pipefail

major=$1
cd "$(dirname "$0")/.."

YARN_ENABLE_IMMUTABLE_INSTALLS=false yarn add -D "stream-chat@^$major" --mode=update-lockfile
yarn workspaces focus @stream-io/stream-agents

# stream-chat does not export its package.json, so findPackageJSON finds it.
version=$(node -p "require(require('node:module').findPackageJSON('stream-chat', require('node:url').pathToFileURL('package.json'))).version")
echo "stream-chat $version"
[[ $version == "$major".* ]]
