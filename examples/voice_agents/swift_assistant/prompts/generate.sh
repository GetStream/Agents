#!/usr/bin/env bash
# Writes a2ui/instructions.md and openui/instructions.md from their prompt.json, with the A2UI and
# OpenUI code the app renders with, StreamAgentsA2UI and StreamAgentsOpenUI in sdks/swift/ui, so
# the agent is told exactly what the app renders:
#
#     prompts/generate.sh
#
# Only the formats' own code is built, for this Mac: their renderers (AIUI/ and GenerativeUI/)
# stand on StreamAgentsUI, which needs UIKit. Each generator is built into the same module as its
# format's code, as the prompt builders they use aren't public.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
assistant="$(dirname "$here")"
sdk="$(cd "$assistant/../../../sdks/swift/ui" && pwd)"

package="${TMPDIR:-/tmp}/swift-assistant-prompts"
mkdir -p "$package/Sources"
rm -rf "$package/Sources/a2ui-prompt" "$package/Sources/openui-prompt"
for format in a2ui openui; do
  mkdir -p "$package/Sources/$format-prompt"
  ln -sfn "$here/$format-prompt/main.swift" "$package/Sources/$format-prompt/main.swift"
done
ln -sfn "$sdk/Sources/StreamAgentsA2UI" "$package/Sources/a2ui-prompt/StreamAgentsA2UI"
ln -sfn "$sdk/Sources/StreamAgentsOpenUI" "$package/Sources/openui-prompt/StreamAgentsOpenUI"
cat > "$package/Package.swift" <<'SWIFT'
// swift-tools-version:6.0
import PackageDescription

let package = Package(
    name: "SwiftAssistantPrompts",
    defaultLocalization: "en",
    platforms: [.macOS(.v14)],
    targets: [
        .executableTarget(name: "a2ui-prompt", exclude: ["StreamAgentsA2UI/AIUI"]),
        .executableTarget(
            name: "openui-prompt",
            exclude: ["StreamAgentsOpenUI/GenerativeUI"],
            resources: [.process("StreamAgentsOpenUI/Resources")]
        )
    ]
)
SWIFT

swift build --package-path "$package" -c release >&2
bin="$(swift build --package-path "$package" -c release --show-bin-path)"

# Each file is replaced only once its instructions are written, so a broken example keeps the old one.
for format in a2ui openui; do
  "$bin/$format-prompt" "$assistant/$format/prompt.json" > "$assistant/$format/instructions.md.new"
  mv "$assistant/$format/instructions.md.new" "$assistant/$format/instructions.md"
done
