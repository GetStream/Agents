"""Tests for the Yoob plugin.

Unit tests run against an in-process fake of the Yoob API; integration tests need YOOB_API_KEY.
"""

import asyncio
import json
import os

import numpy as np
import pytest
from aiohttp import WSMsgType, web
from dotenv import load_dotenv
from getstream.video.rtc.track_util import AudioFormat, PcmData
from vision_agents.core.edge.types import Participant
from vision_agents.core.stt import Transcript
from vision_agents.plugins.yoob import STT, TTS

load_dotenv()


def _participant() -> Participant:
    return Participant(original=None, user_id="user-1", id="user-1")


def _pcm(seconds: float, rate: int = 48000) -> PcmData:
    t = np.arange(int(seconds * rate)) / rate
    samples = (np.sin(2 * np.pi * 220 * t) * 8000).astype(np.int16)
    return PcmData(
        samples=samples, sample_rate=rate, format=AudioFormat.S16, channels=1
    )


@pytest.fixture
async def fake_yoob():
    state: dict = {
        "audio_bytes": 0,
        "query": None,
        "auth": [],
        "controls": [],
        "speech": [],
    }

    async def stream(request: web.Request) -> web.WebSocketResponse:
        state["query"] = dict(request.query)
        state["auth"].append(request.headers.get("Authorization"))
        ws = web.WebSocketResponse()
        await ws.prepare(request)
        async for msg in ws:
            if msg.type == WSMsgType.BINARY:
                state["audio_bytes"] += len(msg.data)
                if state["audio_bytes"] >= 16000 and not state.get("answered"):
                    state["answered"] = True
                    await ws.send_str(json.dumps({"type": "partial", "text": "hello"}))
                    await ws.send_str(
                        json.dumps(
                            {
                                "type": "final",
                                "text": "hello there",
                                "start": 0.0,
                                "end": 0.6,
                            }
                        )
                    )
            elif msg.type == WSMsgType.TEXT:
                state["controls"].append(json.loads(msg.data)["type"])
        return ws

    async def speech(request: web.Request) -> web.StreamResponse:
        state["auth"].append(request.headers.get("Authorization"))
        state["speech"].append(await request.json())
        if state.get("speech_status"):
            return web.json_response(
                {"error": {"message": "Invalid API key", "code": "invalid_api_key"}},
                status=state["speech_status"],
            )
        resp = web.StreamResponse(headers={"X-Yoob-Sample-Rate": "48000"})
        await resp.prepare(request)
        pcm = _pcm(0.5).samples.tobytes()
        await resp.write(pcm[:1001])  # an odd split on purpose
        await resp.write(pcm[1001:])
        await resp.write_eof()
        return resp

    app = web.Application()
    app.router.add_get("/v1/audio/transcriptions/stream", stream)
    app.router.add_post("/v1/audio/speech", speech)
    runner = web.AppRunner(app)
    await runner.setup()
    site = web.TCPSite(runner, "127.0.0.1", 0)
    await site.start()
    port = site._server.sockets[0].getsockname()[1]
    state["base_url"] = f"http://127.0.0.1:{port}/v1"
    yield state
    await runner.cleanup()


class TestYoobSTT:
    async def test_requires_api_key(self, monkeypatch):
        monkeypatch.delenv("YOOB_API_KEY", raising=False)
        with pytest.raises(ValueError, match="YOOB_API_KEY"):
            STT()

    async def test_defaults(self):
        stt = STT(api_key="yk_test")
        assert stt.model == "yoob-asr-turbo-v1"
        assert stt.provider_name == "yoob"
        assert stt.turn_detection is False

    async def test_rejects_unknown_model(self):
        with pytest.raises(ValueError, match="Unsupported Yoob STT model"):
            STT(api_key="yk_test", model="nope")

    async def test_ws_url(self):
        stt = STT(api_key="yk_test", model="yoob-asr-pro-v1", language="de")
        assert stt._build_ws_url() == (
            "wss://tts-api.yoob.com/v1/audio/transcriptions/stream?model=yoob-asr-pro-v1&language=de"
        )

    async def test_streams_audio_and_emits_partial_then_final(self, fake_yoob):
        stt = STT(api_key="yk_test", language="en", base_url=fake_yoob["base_url"])
        await stt.start()
        try:
            participant = _participant()
            for _ in range(5):
                await stt.process_audio(_pcm(0.2), participant)
            got: list[Transcript] = []

            async def collect():
                async for item in stt.output:
                    if isinstance(item, Transcript):
                        got.append(item)
                        if item.final:
                            return

            await asyncio.wait_for(collect(), 5)
        finally:
            await stt.close()
        assert [(t.text, t.final) for t in got] == [
            ("hello", False),
            ("hello there", True),
        ]
        assert got[-1].model_name == "yoob-asr-turbo-v1"
        assert got[-1].audio_duration_ms == 600
        assert fake_yoob["query"] == {"model": "yoob-asr-turbo-v1", "language": "en"}
        assert fake_yoob["auth"][0] == "Bearer yk_test"
        # 1 s of 48 kHz audio arrives as 16 kHz 16-bit mono
        assert abs(fake_yoob["audio_bytes"] - 32000) <= 64

    async def test_close_sends_stop(self, fake_yoob):
        stt = STT(api_key="yk_test", base_url=fake_yoob["base_url"])
        await stt.start()
        await stt.close()
        await asyncio.sleep(0.1)
        assert "stop" in fake_yoob["controls"]


class TestYoobTTS:
    async def test_requires_api_key(self, monkeypatch):
        monkeypatch.delenv("YOOB_API_KEY", raising=False)
        with pytest.raises(ValueError, match="YOOB_API_KEY"):
            TTS()

    async def test_rejects_bad_quality(self):
        with pytest.raises(ValueError):
            TTS(api_key="yk_test", quality="ultra")

    async def test_streams_pcm(self, fake_yoob):
        tts = TTS(
            api_key="yk_test",
            voice="w7",
            instructions="warm",
            base_url=fake_yoob["base_url"],
        )
        try:
            chunks = [c async for c in await tts.stream_audio("[laughing] Hi!")]
        finally:
            await tts.close()
        assert sum(len(c.samples) for c in chunks) == 24000
        assert all(c.sample_rate == 48000 for c in chunks)
        assert fake_yoob["speech"][0] == {
            "model": "yoob-tts-1",
            "voice": "w7",
            "input": "[laughing] Hi!",
            "response_format": "pcm",
            "quality": "fast",
            "instructions": "warm",
        }

    async def test_http_error_raises(self, fake_yoob):
        fake_yoob["speech_status"] = 401
        tts = TTS(api_key="bad", base_url=fake_yoob["base_url"])
        try:
            with pytest.raises(RuntimeError, match="invalid_api_key"):
                [c async for c in await tts.stream_audio("hi")]
        finally:
            await tts.close()


def _require_key() -> str:
    key = os.getenv("YOOB_API_KEY")
    if not key:
        pytest.fail("Yoob integration tests require YOOB_API_KEY.", pytrace=False)
    return key


@pytest.mark.integration
class TestYoobIntegration:
    async def test_tts_then_stt_round_trip(self):
        tts = TTS(api_key=_require_key())
        try:
            chunks = [
                c
                async for c in await tts.stream_audio(
                    "The quick brown fox jumps over the lazy dog."
                )
            ]
        finally:
            await tts.close()
        assert chunks

        stt = STT(api_key=_require_key(), language="en")
        await stt.start()
        participant = _participant()
        finals: list[str] = []

        async def collect():
            async for item in stt.output:
                if isinstance(item, Transcript) and item.final:
                    finals.append(item.text)
                    return

        collector = asyncio.create_task(collect())
        silence = PcmData(
            samples=np.zeros(4800, dtype=np.int16),
            sample_rate=48000,
            format=AudioFormat.S16,
            channels=1,
        )
        try:
            for c in chunks:
                await stt.process_audio(c, participant)
                await asyncio.sleep(0.02)
            for _ in range(50):
                if collector.done():
                    break
                await stt.process_audio(silence, participant)
                await asyncio.sleep(0.1)
            await asyncio.wait_for(collector, 10)
        finally:
            await stt.close()
        assert "fox" in " ".join(finals).lower()
