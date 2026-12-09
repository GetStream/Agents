# vision-agents is now stream-agents

Vision Agents is now Stream Agents. Install the one package:

```bash
uv add stream-agents
```

and import from the new paths:

| Was | Is |
| --- | --- |
| `vision_agents.core` | `stream_agents.core` |
| `vision_agents.cli` | `stream_agents.cli` |
| `vision_agents.testing` | `stream_agents.testing` |
| `vision_agents.plugins.getstream` | `stream_agents.getstream` |
| `vision-agents-plugins-getstream` | part of `stream-agents` |
| the `vision-agents` command | `stream-agents` (`vision-agents` still works) |

```python
from stream_agents.core import Agent, User
from stream_agents import getstream
import stream_agents as stream
```

This package, `vision-agents`, is kept for code that has not moved yet. It installs the
`stream-agents` of the same version and makes the old names above resolve to the
`stream_agents` modules themselves, so a class imported under either name is the same class.
The first import of an old name emits a `DeprecationWarning`.

Its extras still install the `vision-agents-plugins-*` packages (`vision-agents[openai]` and so
on). Those are frozen at 0.6.9 and no longer published; they keep working on top of
`stream-agents` through the same aliases. Python 3.11 or newer is required.

Docs: <https://getstream.io/agents/docs/>
