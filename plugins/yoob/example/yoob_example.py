"""
Yoob Example

A voice agent with:
- Yoob STT (yoob-asr-turbo-v1) for realtime speech-to-text
- Yoob TTS for expressive text-to-speech
- OpenAI for the LLM
- GetStream for real-time edge communication

Requirements:
- YOOB_API_KEY environment variable
- OPENAI_API_KEY environment variable
- STREAM_API_KEY and STREAM_API_SECRET environment variables
"""

import asyncio
import logging

from dotenv import load_dotenv
from vision_agents.core import Agent, Runner, User
from vision_agents.core.agents import AgentLauncher
from vision_agents.plugins import getstream, openai, yoob

logger = logging.getLogger(__name__)

load_dotenv()


async def create_agent(**kwargs) -> Agent:
    """Create the agent with Yoob STT and TTS."""
    agent = Agent(
        edge=getstream.Edge(),
        agent_user=User(name="Yoob Agent", id="agent"),
        instructions=(
            "You are a friendly voice assistant. Keep replies short and conversational. "
            "You may add [laughing] or [sigh] where it fits; the voice performs them."
        ),
        stt=yoob.STT(model="yoob-asr-turbo-v1", language="en"),
        tts=yoob.TTS(voice="w1243"),
        llm=openai.LLM(),
    )
    return agent


async def join_call(agent: Agent, call_type: str, call_id: str, **kwargs) -> None:
    """Join the call and start the agent."""
    call = await agent.create_call(call_type, call_id)

    logger.info("Starting Yoob Agent...")

    async with agent.join(call):
        logger.info("Joined call")

        await asyncio.sleep(5)
        await agent.responses.create(text="Hello! How can I help you today?")

        await agent.finish()


if __name__ == "__main__":
    Runner(AgentLauncher(create_agent=create_agent, join_call=join_call)).cli()
