"""Yoob realtime Speech-to-Text over WebSocket.

The stream takes 16 kHz 16-bit mono PCM and returns ``partial`` transcripts while
the user speaks and a ``final`` transcript when the utterance ends.

Models:
    - ``yoob-asr-turbo-v1`` (default): lowest latency
    - ``yoob-asr-pro-v1``: most accurate
"""

import asyncio
import json
import logging
import os
import time
from typing import Any, Optional
from urllib.parse import urlencode

import aiohttp
from getstream.video.rtc.track_util import PcmData
from vision_agents.core import stt
from vision_agents.core.edge.types import Participant
from vision_agents.core.stt import TranscriptResponse

logger = logging.getLogger(__name__)

DEFAULT_BASE_URL = "https://tts-api.yoob.com/v1"
SAMPLE_RATE = 16000
HEARTBEAT_INTERVAL_S = 20
SUPPORTED_MODELS = {"yoob-asr-turbo-v1", "yoob-asr-pro-v1"}


class STT(stt.STT):
    """Yoob streaming Speech-to-Text.

    A final transcript closes each utterance, so no extra turn detector is required;
    one can still be added to the agent.
    """

    def __init__(
        self,
        api_key: Optional[str] = None,
        model: str = "yoob-asr-turbo-v1",
        language: Optional[str] = None,
        base_url: Optional[str] = None,
    ) -> None:
        """Initialize Yoob STT.

        Args:
            api_key: Yoob API key. Falls back to the ``YOOB_API_KEY`` env var.
            model: ``yoob-asr-turbo-v1`` (default) or ``yoob-asr-pro-v1``.
            language: Language code such as ``en`` or ``de``. ``None`` lets Yoob detect it.
            base_url: API base URL. Defaults to ``YOOB_BASE_URL`` or ``https://tts-api.yoob.com/v1``.
        """
        super().__init__(provider_name="yoob")

        if model not in SUPPORTED_MODELS:
            raise ValueError(
                f"Unsupported Yoob STT model '{model}'. "
                f"Expected one of: {sorted(SUPPORTED_MODELS)}"
            )
        self._api_key = api_key or os.environ.get("YOOB_API_KEY")
        if not self._api_key:
            raise ValueError(
                "YOOB_API_KEY env var or api_key parameter required for Yoob STT"
            )

        self.model = model
        self.language = language
        self.base_url = (
            base_url or os.environ.get("YOOB_BASE_URL") or DEFAULT_BASE_URL
        ).rstrip("/")

        self._session: Optional[aiohttp.ClientSession] = None
        self._ws: Optional[aiohttp.ClientWebSocketResponse] = None
        self._receive_task: Optional[asyncio.Task[None]] = None
        self._heartbeat_task: Optional[asyncio.Task[None]] = None
        self._connection_ready = asyncio.Event()
        self._current_participant: Optional[Participant] = None
        self._audio_start_time: Optional[float] = None

    def _build_ws_url(self) -> str:
        params = {"model": self.model}
        if self.language:
            params["language"] = self.language
        base = self.base_url.replace("https://", "wss://", 1).replace(
            "http://", "ws://", 1
        )
        return f"{base}/audio/transcriptions/stream?{urlencode(params)}"

    async def start(self) -> None:
        """Open the Yoob WebSocket and start the receive loop."""
        await super().start()
        await self._connect()

    async def _connect(self) -> None:
        if self._session is None or self._session.closed:
            self._session = aiohttp.ClientSession()
        self._ws = await self._session.ws_connect(
            self._build_ws_url(),
            headers={
                "Authorization": f"Bearer {self._api_key}",
                "User-Agent": "vision-agents",
            },
        )
        self._receive_task = asyncio.create_task(self._receive_loop(self._ws))
        self._start_heartbeat()
        self._connection_ready.set()
        self._on_connected()

    async def process_audio(self, pcm_data: PcmData, participant: Participant) -> None:
        """Send a PCM chunk to Yoob, resampled to 16 kHz mono."""
        if self.closed:
            logger.warning("Yoob STT is closed, ignoring audio")
            return

        await self._connection_ready.wait()
        if self._ws is None or self._ws.closed:
            # The API closes a stream after 3 minutes without audio; open a new one.
            self._connection_ready.clear()
            try:
                await self._connect()
            except aiohttp.ClientError as e:
                self._emit_error_event(e, context="yoob_reconnect")
                return

        self._current_participant = participant
        if self._audio_start_time is None:
            self._audio_start_time = time.perf_counter()
        audio = pcm_data.resample(SAMPLE_RATE, 1).samples.tobytes()
        if self._ws is not None:
            await self._ws.send_bytes(audio)

    async def _receive_loop(self, ws: aiohttp.ClientWebSocketResponse) -> None:
        try:
            async for msg in ws:
                if msg.type == aiohttp.WSMsgType.TEXT:
                    try:
                        parsed = json.loads(msg.data)
                    except json.JSONDecodeError:
                        logger.warning("Yoob STT sent non-JSON text")
                        continue
                    self._handle_message(parsed)
                elif msg.type in (
                    aiohttp.WSMsgType.CLOSED,
                    aiohttp.WSMsgType.CLOSING,
                    aiohttp.WSMsgType.ERROR,
                ):
                    break
        except asyncio.CancelledError:
            raise
        except aiohttp.ClientError:
            logger.exception("Yoob STT receive loop error")

    def _handle_message(self, data: dict[str, Any]) -> None:
        """Dispatch a Yoob stream message: ``partial``, ``final``, ``done`` or ``error``."""
        kind = data.get("type")
        if kind == "error":
            if data.get("code") == "idle_timeout":
                logger.debug("Yoob closed an idle stream; it reopens on the next audio")
                return
            self._emit_error_event(
                Exception(f"Yoob STT error ({data.get('code') or 'error'})"),
                context="yoob_streaming",
            )
            return
        if kind not in ("partial", "final"):
            return

        text = str(data.get("text") or "").strip()
        participant = self._current_participant
        if not text or participant is None:
            return

        processing_time_ms: Optional[float] = None
        if self._audio_start_time is not None:
            processing_time_ms = (time.perf_counter() - self._audio_start_time) * 1000

        audio_duration_ms: Optional[int] = None
        start, end = data.get("start"), data.get("end")
        if isinstance(start, (int, float)) and isinstance(end, (int, float)):
            audio_duration_ms = int((end - start) * 1000)

        response = TranscriptResponse(
            language=data.get("language") or self.language or "auto",
            model_name=self.model,
            processing_time_ms=processing_time_ms,
            audio_duration_ms=audio_duration_ms,
        )
        if kind == "partial":
            self._emit_transcript_event(text, participant, response, mode="replacement")
            return
        self._emit_transcript_event(text, participant, response)
        self._audio_start_time = None

    def _start_heartbeat(self) -> None:
        self._stop_heartbeat()
        self._heartbeat_task = asyncio.create_task(self._heartbeat_loop())

    def _stop_heartbeat(self) -> None:
        if self._heartbeat_task is not None:
            self._heartbeat_task.cancel()
            self._heartbeat_task = None

    async def _heartbeat_loop(self) -> None:
        # A heartbeat keeps the socket alive between turns without sending (billed) audio.
        try:
            while True:
                await asyncio.sleep(HEARTBEAT_INTERVAL_S)
                if self._ws is None or self._ws.closed:
                    return
                await self._ws.send_str(json.dumps({"type": "hb"}))
        except asyncio.CancelledError:
            pass
        except (aiohttp.ClientError, ConnectionError):
            logger.debug("Yoob STT heartbeat send failed")

    async def close(self) -> None:
        """Ask for the last results, close the WebSocket, and clean up."""
        await super().close()
        self._stop_heartbeat()

        if self._ws is not None and not self._ws.closed:
            try:
                await self._ws.send_str(json.dumps({"type": "stop"}))
            except (aiohttp.ClientError, ConnectionError):
                logger.debug("Could not send stop to Yoob")
            await self._ws.close()
        self._ws = None

        if self._receive_task is not None:
            self._receive_task.cancel()
            try:
                await self._receive_task
            except asyncio.CancelledError:
                pass
            self._receive_task = None

        if self._session is not None and not self._session.closed:
            await self._session.close()
        self._session = None

        self._connection_ready.clear()
        self._on_disconnected()
        self._audio_start_time = None
