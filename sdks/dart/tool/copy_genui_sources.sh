#!/usr/bin/env bash
# Copies Stream Chat AI's Flutter generative-UI code into the Agents Dart SDK, unchanged but for
# package names and import paths. Every later change to the copies is a commit of its own, listed
# in each package's DEVELOPMENT.md.
#
# Usage, from sdks/dart:
#   tool/copy_genui_sources.sh /path/to/stream-chat-flutter-ai
#
# The source repository is read, never written. Run it on a clean tree: it overwrites the copies.
set -euo pipefail

src="${1:?usage: tool/copy_genui_sources.sh /path/to/stream-chat-flutter-ai}"
src="$(cd "$src" && pwd)/packages"
dest="$(cd "$(dirname "$0")/.." && pwd)"

# Renames inside copied text files: package names first, then the core package's barrel.
rename() {
  find "$1" -type f \( -name '*.dart' -o -name '*.yaml' -o -name '*.md' \) -print0 |
    xargs -0 sed -i.bak \
      -e 's/stream_chat_flutter_ai_a2ui_conformance/stream_agents_a2ui_conformance/g' \
      -e 's/stream_chat_flutter_ai_openui_conformance/stream_agents_openui_conformance/g' \
      -e 's/stream_chat_flutter_ai_a2ui/stream_agents_a2ui/g' \
      -e 's/stream_chat_flutter_ai_openui/stream_agents_openui/g' \
      -e 's#package:stream_chat_flutter_ai/stream_chat_flutter_ai\.dart#package:stream_agents_ui/stream_agents_ui.dart#g'
  find "$1" -name '*.bak' -delete
}

# copy <source package> <destination package> <paths...>
copy() {
  local from="$src/$1" to="$dest/$2"
  shift 2
  mkdir -p "$to"
  for path in "$@"; do
    if [[ -e "$from/$path" ]]; then
      rm -rf "${to:?}/$path"
      mkdir -p "$(dirname "$to/$path")"
      cp -R "$from/$path" "$to/$path"
    fi
  done
}

# The renderers: their library and tests, with the barrel renamed.
copy stream_chat_flutter_ai_a2ui stream_agents_a2ui lib test doc dart_test.yaml README.md
mv "$dest/stream_agents_a2ui/lib/stream_chat_flutter_ai_a2ui.dart" "$dest/stream_agents_a2ui/lib/stream_agents_a2ui.dart"
copy stream_chat_flutter_ai_openui stream_agents_openui lib test dart_test.yaml README.md THIRD_PARTY_NOTICES
mv "$dest/stream_agents_openui/lib/stream_chat_flutter_ai_openui.dart" "$dest/stream_agents_openui/lib/stream_agents_openui.dart"

# The conformance suites: tests and fixtures only.
copy stream_chat_flutter_ai_a2ui_conformance stream_agents_a2ui_conformance test dart_test.yaml README.md
copy stream_chat_flutter_ai_openui_conformance stream_agents_openui_conformance test dart_test.yaml README.md

# OpenUI's charts: Chat AI's chart view and chart theme, private to OpenUI in their own area.
copy stream_chat_flutter_ai stream_agents_openui lib/src/chart test/src/chart
mkdir -p "$dest/stream_agents_openui/lib/src/chart" "$dest/stream_agents_openui/test/src/chart"
cp "$src/stream_chat_flutter_ai/lib/src/theme/components/chart_theme.dart" "$dest/stream_agents_openui/lib/src/chart/chart_theme.dart"
cp "$src/stream_chat_flutter_ai/test/src/theme/chart_theme_test.dart" "$dest/stream_agents_openui/test/src/chart/chart_theme_test.dart"

# The host's value types, into stream_agents_ui's ui area. The host, renderer, component and
# component context are written for this SDK (sdks/dart/stream_agents_ui/lib/src/ui/generative_ui).
genui="$dest/stream_agents_ui/lib/src/ui/generative_ui"
mkdir -p "$genui"
for file in ai_ui_arguments ai_ui_component ai_ui_component_definition ai_ui_entrance \
  ai_ui_parameter ai_ui_schema ai_ui_stage; do
  cp "$src/stream_chat_flutter_ai/lib/src/genui/$file.dart" "$genui/$file.dart"
done
cp "$src/stream_chat_flutter_ai/lib/src/parts/json_fields.dart" "$genui/json_fields.dart"
# Inside an area, imports are relative.
sed -i.bak \
  -e 's#package:stream_chat_flutter_ai/src/genui/##g' \
  -e 's#package:stream_chat_flutter_ai/src/parts/json_fields\.dart#json_fields.dart#g' \
  "$genui"/*.dart
rm -f "$genui"/*.bak

for package in stream_agents_a2ui stream_agents_openui stream_agents_a2ui_conformance \
  stream_agents_openui_conformance; do
  rename "$dest/$package"
done

echo "Copied from $(git -C "$src" rev-parse HEAD)"
