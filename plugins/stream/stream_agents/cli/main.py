"""Top-level ``stream-agents`` command group, also installed as ``vision-agents``."""

import click

from stream_agents.cli.agent import agent_cmd
from stream_agents.cli.init import init_cmd


@click.group(help="Stream Agents command-line interface.")
@click.version_option(package_name="stream-agents")
def main() -> None:
    """Top-level command group."""


main.add_command(init_cmd)
main.add_command(agent_cmd)
