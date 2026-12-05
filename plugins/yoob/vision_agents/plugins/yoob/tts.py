"""Yoob expressive Text-to-Speech.

Streams 48 kHz 16-bit mono PCM from ``/v1/audio/speech``. Inline tags such as
``[laughing]``, ``[sigh]`` or ``[whisper] ... [/whisper]`` are performed, not read out.
"""

import logging
import os
from typing import Any, AsyncIterator, Optional

import aiohttp
from getstream.video.rtc.track_util import AudioFormat, PcmData
from vision_agents.core import tts

logger = logging.getLogger(__name__)

DEFAULT_BASE_URL = "https://tts-api.yoob.com/v1"
SAMPLE_RATE = 48000
CHUNK_BYTES = 9600  # 100 ms at 48 kHz


class TTS(tts.TTS):
    """Text-to-Speech plugin backed by the Yoob speech API."""

    def __init__(
        self,
        api_key: Optional[str] = None,
        voice: str = "w1243",
        instructions: Optional[str] = None,
        speed: Optional[float] = None,
        quality: str = "fast",
        base_url: Optional[str] = None,
    ) -> None:
        """Create a Yoob TTS instance.

        Args:
            api_key: Yoob API key. Falls back to the ``YOOB_API_KEY`` env var.
            voice: A voice id from ``GET https://tts-api.yoob.com/v1/voices``, including cloned voices.
            instructions: Delivery notes, such as ``"warm, softly spoken"``.
            speed: Speaking rate multiplier.
            quality: ``fast`` (quicker first sound, default) or ``best``.
            base_url: API base URL. Defaults to ``YOOB_BASE_URL`` or ``https://tts-api.yoob.com/v1``.
        """
        super().__init__(provider_name="yoob")

        self._api_key = api_key or os.environ.get("YOOB_API_KEY")
        if not self._api_key:
            raise ValueError(
                "YOOB_API_KEY env var or api_key parameter required for Yoob TTS"
            )
        if quality not in ("fast", "best"):
            raise ValueError("quality must be 'fast' or 'best'")

        self.voice = voice
        self.instructions = instructions
        self.speed = speed
        self.quality = quality
        self.base_url = (
            base_url or os.environ.get("YOOB_BASE_URL") or DEFAULT_BASE_URL
        ).rstrip("/")
        self._session: Optional[aiohttp.ClientSession] = None
        self._response: Optional[aiohttp.ClientResponse] = None

    def _body(self, text: str) -> dict[str, Any]:
        body: dict[str, Any] = {
            "model": "yoob-tts-1",
            "voice": self.voice,
            "input": text,
            "response_format": "pcm",
            "quality": self.quality,
        }
        if self.instructions:
            body["instructions"] = self.instructions
        if self.speed is not None:
            body["speed"] = self.speed
        return body

    async def stream_audio(
        self, text: str, *_: Any, **__: Any
    ) -> AsyncIterator[PcmData]:
        """Stream speech for ``text`` as ``PcmData`` chunks."""

        async def _stream() -> AsyncIterator[PcmData]:
            if self._session is None or self._session.closed:
                self._session = aiohttp.ClientSession()
            async with self._session.post(
                f"{self.base_url}/audio/speech",
                json=self._body(text),
                headers={
                    "Authorization": f"Bearer {self._api_key}",
                    "User-Agent": "vision-agents",
                },
            ) as response:
                if response.status >= 400:
                    code = None
                    try:
                        code = ((await response.json()).get("error") or {}).get("code")
                    except (aiohttp.ContentTypeError, ValueError):
                        pass
                    raise RuntimeError(
                        f"Yoob TTS error (HTTP {response.status}, {code or 'error'})"
                    )
                rate = int(response.headers.get("X-Yoob-Sample-Rate") or SAMPLE_RATE)
                self._response = response
                rest = b""
                try:
                    async for chunk in response.content.iter_chunked(CHUNK_BYTES):
                        rest += chunk
                        usable = len(rest) // 2 * 2
                        if usable:
                            yield PcmData.from_bytes(
                                rest[:usable],
                                sample_rate=rate,
                                channels=1,
                                format=AudioFormat.S16,
                            )
                            rest = rest[usable:]
                finally:
                    self._response = None

        return _stream()

    async def stop_audio(self) -> None:
        """Stop the request in flight, if any."""
        if self._response is not None:
            self._response.close()
            self._response = None

    async def close(self) -> None:
        """Release the HTTP session."""
        try:
            if self._session is not None and not self._session.closed:
                await self._session.close()
            self._session = None
        finally:
            await super().close()
