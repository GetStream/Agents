"""Pin stream-agents to this package's own version.

vision-agents is only a set of aliases for stream_agents modules, so a vision-agents release
works with exactly the stream-agents of the same release. Both take their version from the
same git tag (hatch-vcs), and this hook reads it after it is resolved.
"""

from typing import Any

from hatchling.metadata.plugin.interface import MetadataHookInterface


class CustomMetadataHook(MetadataHookInterface):
    def update(self, metadata: dict[str, Any]) -> None:
        metadata["dependencies"] = [f"stream-agents=={metadata['version']}"]
