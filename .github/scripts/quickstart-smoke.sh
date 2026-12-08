#!/usr/bin/env bash
# Install the Python quickstart's packages the way the docs tell a new user to, in an empty
# folder, and check that the worker it shows imports and registers its tool.
#
#   quickstart-smoke.sh X.Y.Z [find-links dir]
#
# Why: release.yml's install check used to install only `vision-agents`, so it stayed green
# while PyPI had no `stream` extra and the quickstart failed for every Python user (AI-4911).
# The worker is the quickstart's, without its last line: run_dispatch needs live credentials.
# Keep it in step with content/docs/agents/quickstart.md in GetStream/getstream.io.
#
# The optional second argument points uv at locally built files, so Release check can run
# this on a pull request without anything on PyPI.
set -euo pipefail

version=${1:?usage: quickstart-smoke.sh X.Y.Z [find-links dir]}
links=${2:-}

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cd "$dir"

uv init --bare --no-workspace --quiet --python 3.10

add=(uv add --quiet "vision-agents[stream]==$version")
if [ -n "$links" ]; then
  add+=(--find-links "$(cd "$OLDPWD" && cd "$links" && pwd)")
fi

# Why: PyPI's simple index can lag an upload by a few minutes, and this job runs right after
# the upload, so a miss is retried before it counts as a failure.
for attempt in 1 2 3 4 5 6; do
  if "${add[@]}"; then
    break
  fi
  if [ "$attempt" = 6 ]; then
    echo "::error::vision-agents[stream]==$version does not install from an empty folder"
    exit 1
  fi
  sleep 30
done

cat > worker.py <<'EOF'
import asyncio
import inspect

from vision_agents.plugins import stream

client = stream.Client()


@client.tools.register()
async def weather_lookup(location: str) -> str:
    """Look up the current weather for a location.

    Args:
        location: a city or region.
    """
    return f"no forecast for {location}"


assert client.tools.list_functions() == ["weather_lookup"], client.tools.list_functions()
assert inspect.iscoroutinefunction(client.run_dispatch), "Client.run_dispatch is missing"
assert asyncio.run(weather_lookup("Amsterdam")) == "no forecast for Amsterdam"
print("quickstart worker imports and registers weather_lookup")
EOF

STREAM_API_KEY=smoke STREAM_API_SECRET=smoke uv run --quiet python worker.py
