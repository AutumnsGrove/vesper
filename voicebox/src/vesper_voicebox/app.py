"""The HTTP surface.

Two doors, on purpose:

- `POST /v1/audio/speech` is the OpenAI shape, byte for byte, so any client that
  can talk to OpenRouter can talk to this box and the driver needs no special
  case (D2).
- `POST /v1/audio/speech/timed` returns the same audio plus the native word
  timeline. A provider with no timings simply has no second door, which is a
  catalogue row, not a branch (D3).

`/health` answers without touching the model, so the circuit breaker's 500 ms
deadline is a real measurement rather than a guess about load.
"""

from __future__ import annotations

import base64
import io
import logging
import threading
from collections.abc import Callable
from contextlib import asynccontextmanager
from typing import Annotated

from fastapi import Body, FastAPI, HTTPException, Response
from fastapi.responses import JSONResponse
from pydantic import BaseModel, Field

from . import __version__
from .kokoro import SAMPLE_RATE, Synthesis, VoiceBox
from .mp3 import MP3_BITRATE, encode as encode_mp3, duration_seconds

log = logging.getLogger(__name__)

MODEL_ID = "kokoro-82m"


class SpeechRequest(BaseModel):
    """Superset of the OpenAI text-to-speech request.

    Unknown fields are ignored, so a client built for OpenRouter's audio
    endpoint posts here unchanged. `speed` is accepted and deliberately not
    honoured: audio is always synthesised at 1.0x (D6).
    """

    model: str = MODEL_ID
    input: str
    voice: str = "af_heart"
    response_format: str = "mp3"
    speed: float = 1.0


class Word(BaseModel):
    text: str
    start: int = Field(description="character offset into the request input")
    end: int
    t_start: float = Field(description="seconds into the audio")
    t_end: float


class TimedSpeech(BaseModel):
    model: str
    engine: str
    voice: str
    format: str
    sample_rate: int
    channels: int
    bitrate_kbps: int | None
    duration_s: float
    speak_ms: int
    text: str
    timings: list[Word]


def create_app(box: VoiceBox | None = None) -> FastAPI:
    """Build the app.

    The model loads on a thread, not in the lifespan, so the box answers
    `/health` while it is still warming up. A circuit breaker needs to hear "not
    ready yet" rather than a closed port it cannot tell apart from a dead
    machine.
    """

    @asynccontextmanager
    async def lifespan(app: FastAPI):
        app.state.box = box
        app.state.failure = None
        if box is None:
            threading.Thread(target=_load, args=(app,), daemon=True).start()
        yield

    def _load(app: FastAPI) -> None:
        _load_box(app)

    app = FastAPI(
        title="Vesper voice box",
        description="Kokoro on the Air, with the timings the model already knows.",
        version=__version__,
        lifespan=lifespan,
    )

    def voice_box() -> VoiceBox:
        current = getattr(app.state, "box", None)
        if current is None:
            raise HTTPException(
                status_code=503,
                detail="model is still loading"
                if not getattr(app.state, "failure", None)
                else f"model failed to load: {app.state.failure}",
            )
        return current

    @app.get("/health")
    async def health() -> dict:
        current = getattr(app.state, "box", None)
        failure = getattr(app.state, "failure", None)
        status = "ok" if current else ("error" if failure else "loading")
        return {
            "status": status,
            "version": __version__,
            "model": MODEL_ID,
            "voices": len(current.voices) if current else 0,
        }

    @app.get("/v1/models")
    async def models() -> dict:
        import time

        return {
            "object": "list",
            "data": [
                {
                    "id": MODEL_ID,
                    "object": "model",
                    "created": int(time.time()),
                    "owned_by": "vesper",
                }
            ],
        }

    @app.get("/v1/audio/voices")
    async def voices() -> dict:
        return {"voices": [{"id": v} for v in voice_box().voices]}

    @app.post("/v1/audio/speech")
    async def speech(request: SpeechRequest) -> Response:
        synthesis, fmt = _speak(voice_box(), request)
        body, media_type = _render(synthesis, fmt)
        return Response(content=body, media_type=media_type)

    @app.post("/v1/audio/speech/timed", response_model=TimedSpeech)
    async def timed_speech(request: SpeechRequest) -> JSONResponse:
        synthesis, fmt = _speak(voice_box(), request)
        body, _ = _render(synthesis, fmt)
        duration = (
            duration_seconds(body) if fmt == "mp3" else len(synthesis.pcm) / SAMPLE_RATE
        )
        payload = TimedSpeech(
            model=MODEL_ID,
            engine="kokoro",
            voice=request.voice,
            format=fmt,
            sample_rate=synthesis.sample_rate,
            channels=1,
            bitrate_kbps=MP3_BITRATE if fmt == "mp3" else None,
            duration_s=round(duration, 4),
            speak_ms=synthesis.speak_ms,
            text=request.input,
            timings=[
                Word(
                    text=w.text,
                    start=w.start,
                    end=w.end,
                    t_start=w.t_start,
                    t_end=w.t_end,
                )
                for w in synthesis.words
            ],
        )
        return JSONResponse(
            content={
                **payload.model_dump(),
                "audio": base64.b64encode(body).decode("ascii"),
            }
        )

    return app


def _speak(box: VoiceBox, request: SpeechRequest) -> tuple[Synthesis, str]:
    text = request.input
    if not text or not text.strip():
        raise HTTPException(status_code=400, detail="`input` is empty")
    if request.voice not in box.voices:
        raise HTTPException(
            status_code=404,
            detail=f"voice {request.voice!r} is not cached; have {box.voices}",
        )
    fmt = _format(request.response_format)
    try:
        return box.synthesize(text, request.voice), fmt
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except Exception as exc:  # noqa: BLE001 - surfaced to the caller, not swallowed
        log.exception("synthesis failed")
        raise HTTPException(status_code=500, detail=f"synthesis failed: {exc}") from exc


def _format(requested: str) -> str:
    aliases = {"mp3": "mp3", "wav": "wav", "pcm": "wav"}
    fmt = aliases.get((requested or "mp3").lower())
    if fmt is None:
        raise HTTPException(
            status_code=400,
            detail=f"response_format {requested!r} is not supported; use mp3 or wav",
        )
    return fmt


def _load_box(app: FastAPI, factory: Callable[[], VoiceBox] = VoiceBox) -> None:
    """Load the model on the calling thread and report the outcome on /health.

    `BaseException`, not `Exception`, on purpose. spaCy's model download calls
    `sys.exit(1)` when it cannot find a pip or uv to fetch with, and `SystemExit`
    is a `BaseException`: catching only `Exception` let that thread die silently,
    which left /health answering "loading" forever instead of "error" with a
    reason. An endpoint that never becomes ready is much harder to diagnose than
    one that says why it failed.
    """
    try:
        app.state.box = factory()
    except BaseException as exc:  # noqa: BLE001 - reported by /health
        app.state.failure = f"{type(exc).__name__}: {exc}"
        log.exception("model failed to load")


def _render(synthesis: Synthesis, fmt: str) -> tuple[bytes, str]:
    if fmt == "mp3":
        return encode_mp3(synthesis.pcm, synthesis.sample_rate), "audio/mpeg"
    import soundfile as sf

    buffer = io.BytesIO()
    sf.write(buffer, synthesis.pcm, synthesis.sample_rate, format="WAV", subtype="PCM_16")
    return buffer.getvalue(), "audio/wav"


app = create_app()
