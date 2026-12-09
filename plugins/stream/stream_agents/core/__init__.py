from stream_agents.core.agents import Agent
from stream_agents.core.agents.agent_launcher import AgentLauncher, AgentSession
from stream_agents.core.agents.session_registry import (
    InMemorySessionKVStore,
    SessionInfo,
    SessionKVStore,
    SessionRegistry,
)
from stream_agents.core.edge.types import User
from stream_agents.core.runner import Runner, ServeOptions

__all__ = [
    "Agent",
    "AgentLauncher",
    "AgentSession",
    "InMemorySessionKVStore",
    "Runner",
    "ServeOptions",
    "SessionInfo",
    "SessionKVStore",
    "SessionRegistry",
    "User",
]

try:
    from stream_agents.core.agents.session_registry import RedisSessionKVStore

    __all__ += ["RedisSessionKVStore"]
except ImportError as exc:
    redis_missing = (
        exc.name and exc.name.startswith("redis")
    ) or "RedisSessionKVStore" in str(exc)
    if not redis_missing:
        raise
