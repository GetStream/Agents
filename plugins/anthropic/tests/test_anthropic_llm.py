import asyncio
import json
import os
from typing import AsyncIterator

import anthropic
import pytest
from aiohttp import web
from aiohttp.test_utils import TestServer
from dotenv import load_dotenv
from vision_agents.core.agents.conversation import InMemoryConversation, Message
from vision_agents.core.edge.types import Participant
from vision_agents.core.llm.llm import SEVERAL_SPEAKERS
from vision_agents.plugins.anthropic.anthropic_llm import ClaudeLLM
from vision_agents.testing import answer, collect_simple_response

load_dotenv()

ALICE = Participant(original=None, user_id="alice", id="alice-1", name="Alice")
BOB = Participant(original=None, user_id="bob", id="bob-1", name="Bob")


@pytest.fixture
async def anthropic_api() -> AsyncIterator[
    tuple[str, list[dict], list[dict | list[dict]]]
]:
    """Serve queued Anthropic responses, defaulting to a streamed "Ok"."""
    bodies: list[dict] = []
    replies: list[dict | list[dict]] = []
    events = [
        {
            "type": "message_start",
            "message": {
                "id": "msg_1",
                "type": "message",
                "role": "assistant",
                "model": "test",
                "content": [],
                "stop_reason": None,
                "stop_sequence": None,
                "usage": {"input_tokens": 1, "output_tokens": 1},
            },
        },
        {
            "type": "content_block_start",
            "index": 0,
            "content_block": {"type": "text", "text": ""},
        },
        {
            "type": "content_block_delta",
            "index": 0,
            "delta": {"type": "text_delta", "text": "Ok"},
        },
        {"type": "content_block_stop", "index": 0},
        {
            "type": "message_delta",
            "delta": {"stop_reason": "end_turn", "stop_sequence": None},
            "usage": {"output_tokens": 1},
        },
        {"type": "message_stop"},
    ]

    async def messages(request: web.Request) -> web.StreamResponse:
        index = len(bodies)
        bodies.append(await request.json())
        reply = replies[index] if replies else events
        if isinstance(reply, dict):
            return web.json_response(reply)
        response = web.StreamResponse(headers={"Content-Type": "text/event-stream"})
        await response.prepare(request)
        for event in reply:
            line = f"event: {event['type']}\ndata: {json.dumps(event)}\n\n"
            await response.write(line.encode())
        await response.write_eof()
        return response

    app = web.Application()
    app.router.add_post("/v1/messages", messages)
    server = TestServer(app)
    await server.start_server()
    try:
        yield str(server.make_url("")).rstrip("/"), bodies, replies
    finally:
        await server.close()


@pytest.fixture
async def llm():
    llm = ClaudeLLM(model="claude-sonnet-4-6")
    llm.set_conversation(InMemoryConversation("be friendly", []))
    yield llm
    await llm.close()


class TestClaudeLLM:
    @pytest.fixture
    async def llm(self):
        """A key of its own: these tests build messages and send none."""
        llm = await asyncio.to_thread(
            ClaudeLLM, model="claude-sonnet-4-6", api_key="test-key"
        )
        llm.set_conversation(InMemoryConversation("be friendly", []))
        yield llm
        await llm.close()

    async def test_message(self, llm: ClaudeLLM):
        messages = ClaudeLLM._normalize_message("say hi")
        assert isinstance(messages[0], Message)
        message = messages[0]
        assert message.original is not None
        assert message.content == "say hi"

    async def test_advanced_message(self, llm: ClaudeLLM):
        advanced = {
            "role": "user",
            "content": "Explain quantum entanglement in simple terms.",
        }
        messages2 = ClaudeLLM._normalize_message(advanced)
        assert messages2[0].original is not None

    # Building the Anthropic client stats files, which blockbuster refuses in a loop.
    @pytest.mark.skip_blockbuster
    async def test_the_model_is_told_once_a_second_person_has_spoken(
        self, anthropic_api: tuple[str, list[dict], list[dict | list[dict]]]
    ):
        url, bodies, _ = anthropic_api
        conversation = InMemoryConversation("", [])
        llm = ClaudeLLM(
            model="test", client=anthropic.AsyncAnthropic(api_key="test", base_url=url)
        )
        llm.set_conversation(conversation)
        llm.set_instructions("be brief")

        for participant, text in ((ALICE, "Hi"), (ALICE, "Hello?"), (BOB, "Me too")):
            await answer(llm, conversation, participant, text)
        await llm.close()

        # One person: what the base sha (b5a81650b) sent.
        told = [body["system"] for body in bodies]
        assert told == ["be brief", "be brief", "be brief\n\n" + SEVERAL_SPEAKERS]
        assert bodies[-1]["messages"][-1] == {"role": "user", "content": "Bob: Me too"}

    async def test_a_named_turn_already_in_the_conversation_is_sent_once(
        self, llm: ClaudeLLM
    ):
        conversation = InMemoryConversation("", [])
        llm.set_conversation(conversation)
        alice = Participant(original=None, user_id="alice", id="alice-1", name="Alice")
        bob = Participant(original=None, user_id="bob", id="bob-1", name="Bob")
        await conversation.upsert_message(
            role="user", user_id="alice", content="Hi", participant=alice
        )
        await conversation.send_message(role="assistant", user_id="agent", content="Ok")
        await conversation.upsert_message(
            role="user", user_id="bob", content="Me too", participant=bob
        )

        sent = llm._apply_conversation_history(
            [{"role": "user", "content": "Bob: Me too"}]
        )
        assert sent == [
            {"role": "user", "content": "Hi"},
            {"role": "assistant", "content": "Ok"},
            {"role": "user", "content": "Bob: Me too"},
        ]
        assert len(conversation.messages) == 3, "the turn is not kept a second time"

    def test_merge_messages_alternating_roles_unchanged(self, llm: ClaudeLLM):
        messages = [
            {"role": "user", "content": "hello"},
            {"role": "assistant", "content": "hi"},
            {"role": "user", "content": "bye"},
        ]
        assert llm._merge_messages(messages) == messages

    def test_merge_messages_identical_consecutive_collapses(self, llm: ClaudeLLM):
        messages = [
            {"role": "user", "content": "hello"},
            {"role": "user", "content": "hello"},
        ]
        result = llm._merge_messages(messages)
        assert len(result) == 1
        assert result[0] == {"role": "user", "content": "hello"}

    def test_merge_messages_different_content_produces_blocks(self, llm: ClaudeLLM):
        messages = [
            {"role": "user", "content": "first"},
            {"role": "user", "content": "second"},
        ]
        result = llm._merge_messages(messages)
        assert len(result) == 1
        assert result[0]["role"] == "user"
        assert result[0]["content"] == [
            {"type": "text", "text": "first"},
            {"type": "text", "text": "second"},
        ]

    def test_merge_messages_list_content_merges(self, llm: ClaudeLLM):
        messages = [
            {"role": "user", "content": [{"type": "text", "text": "a"}]},
            {"role": "user", "content": "b"},
        ]
        result = llm._merge_messages(messages)
        assert len(result) == 1
        assert result[0]["content"] == [
            {"type": "text", "text": "a"},
            {"type": "text", "text": "b"},
        ]

    def test_merge_messages_empty_input(self, llm: ClaudeLLM):
        assert llm._merge_messages([]) == []

    def test_normalize_message_string_content(self, llm: ClaudeLLM):
        messages = ClaudeLLM._normalize_message({"role": "user", "content": "hello"})
        assert len(messages) == 1
        assert messages[0].content == "hello"
        assert messages[0].role == "user"

    def test_normalize_message_list_content_stringified(self, llm: ClaudeLLM):
        messages = ClaudeLLM._normalize_message(
            {
                "role": "assistant",
                "content": [
                    {"type": "text", "text": "hello"},
                    {"type": "text", "text": "world"},
                ],
            }
        )
        assert len(messages) == 1
        assert messages[0].content == "hello world"
        assert isinstance(messages[0].content, str)
        assert messages[0].role == "assistant"

    @pytest.fixture
    def usage_llm(
        self, anthropic_api: tuple[str, list[dict], list[dict | list[dict]]]
    ) -> tuple[ClaudeLLM, list[dict | list[dict]]]:
        url, _, replies = anthropic_api
        # Construct the SDK client outside the async loop so Blockbuster stays active.
        llm = ClaudeLLM(
            model="test", client=anthropic.AsyncAnthropic(api_key="test", base_url=url)
        )
        llm.set_conversation(InMemoryConversation("be friendly", []))

        @llm.register_function(description="probe")
        async def probe() -> str:
            return "ok"

        return llm, replies

    @pytest.mark.parametrize("stream", [False, True])
    async def test_usage_is_summed_across_tool_hops(
        self, usage_llm: tuple[ClaudeLLM, list[dict | list[dict]]], stream: bool
    ) -> None:
        llm, replies = usage_llm
        tool = {"type": "tool_use", "id": "toolu_1", "name": "probe", "input": {}}
        hop = {"type": "text", "text": "thinking"}
        finalization = {"type": "text", "text": "done"}
        if stream:
            replies.extend(
                [
                    _usage_stream(tool, 10, 2, 5),
                    _usage_stream(hop, 20, 3, 6),
                    _usage_stream(finalization, 30, 4, 7),
                ]
            )
        else:
            replies.extend(
                [
                    _usage_message(tool, 10, 5),
                    _usage_message(hop, 20, 6),
                    _usage_message(finalization, 30, 7),
                ]
            )

        try:
            final = await llm.create_message(
                messages=[{"role": "user", "content": "hi"}],
                max_tokens=1000,
                stream=stream,
            )
        finally:
            await llm.close()

        assert final.input_tokens == 60
        assert final.output_tokens == 18
        assert final.total_tokens == 78

    async def test_streaming_usage_without_tools_is_unchanged(
        self, usage_llm: tuple[ClaudeLLM, list[dict | list[dict]]]
    ) -> None:
        llm, replies = usage_llm
        replies.append(_usage_stream({"type": "text", "text": "done"}, 10, 3, 5))
        try:
            _, final = await collect_simple_response(llm.simple_response("hi"))
        finally:
            await llm.close()

        assert final.input_tokens == 10
        assert final.output_tokens == 5


def _usage_message(block: dict, input_tokens: int, output_tokens: int) -> dict:
    return {
        "id": "msg_1",
        "type": "message",
        "role": "assistant",
        "model": "test",
        "content": [block],
        "stop_reason": "tool_use" if block["type"] == "tool_use" else "end_turn",
        "stop_sequence": None,
        "usage": {"input_tokens": input_tokens, "output_tokens": output_tokens},
    }


def _usage_stream(
    block: dict, input_tokens: int, first_output: int, final_output: int
) -> list[dict]:
    message = _usage_message(block, input_tokens, 0)
    stop_reason = message["stop_reason"]
    message["content"] = []
    message["stop_reason"] = None
    return [
        {"type": "message_start", "message": message},
        {"type": "content_block_start", "index": 0, "content_block": block},
        {"type": "content_block_stop", "index": 0},
        {
            "type": "message_delta",
            "delta": {"stop_reason": None, "stop_sequence": None},
            "usage": {"output_tokens": first_output},
        },
        {
            "type": "message_delta",
            "delta": {"stop_reason": stop_reason, "stop_sequence": None},
            "usage": {"output_tokens": final_output},
        },
        {"type": "message_stop"},
    ]


@pytest.mark.integration
@pytest.mark.skipif(
    not os.getenv("ANTHROPIC_API_KEY"), reason="ANTHROPIC_API_KEY not set"
)
class TestClaudeLLMIntegration:
    """Test suite for ClaudeLLM class with real API calls."""

    async def test_stream(self, llm: ClaudeLLM):
        deltas, final_response = await collect_simple_response(
            llm.simple_response("Explain magma to a 5 year old")
        )
        assert deltas
        assert final_response.text

    async def test_memory(self, llm: ClaudeLLM):
        await collect_simple_response(
            llm.simple_response(text="There are 2 dogs in the room")
        )
        _, response = await collect_simple_response(
            llm.simple_response("How many paws are there in the room?")
        )

        assert "8" in response.text or "eight" in response.text

    async def test_tool_calling(self, llm: ClaudeLLM):
        calls: list[str] = []

        @llm.register_function(description="Return a deterministic probe marker.")
        async def probe_tool() -> str:
            calls.append("called")
            return "anthropic_tool_call_probe_ok"

        _, response = await collect_simple_response(
            llm.simple_response(
                "Call the tool named probe_tool now. After receiving the tool result, "
                "reply with only the exact string returned by the tool."
            )
        )

        assert calls == ["called"], "probe_tool was not invoked by Claude"
        assert "anthropic_tool_call_probe_ok" in response.text
