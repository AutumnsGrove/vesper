"""The Kokoro wrapper: one model instance, synthesis, and native word timings.

Timings are not derived. Kokoro has a duration predictor whose `pred_dur`
output the upstream pipeline turns into per-token `start_ts` / `end_ts` in
seconds. We only add the character offsets, so a consumer never has to guess
which word in the sentence a timestamp belongs to.
"""

from __future__ import annotations

import logging
import os
import re
import threading
import time
from dataclasses import dataclass, field
from pathlib import Path

import numpy as np

log = logging.getLogger(__name__)

SAMPLE_RATE = 24000
_WORDISH = re.compile(r"[^\W_]", re.UNICODE)


@dataclass(frozen=True)
class Word:
    """One word, in both coordinate spaces Vesper cares about."""

    text: str
    start: int  # character offset into the request's `input`
    end: int
    t_start: float  # seconds into the audio
    t_end: float


@dataclass(frozen=True)
class Synthesis:
    pcm: np.ndarray
    sample_rate: int
    words: list[Word] = field(default_factory=list)
    speak_ms: int = 0


class VoiceBox:
    """A single Kokoro pipeline, guarded by a lock.

    Like the box's one SQLite writer: the model is not thread safe, so requests
    queue on one lock rather than fighting over shared weights. At RTF 0.2 a
    queue is cheaper than a second copy of the model.
    """

    def __init__(self, lang_code: str = "a", repo_id: str = "hexgrad/Kokoro-82M"):
        from kokoro import KPipeline

        started = time.perf_counter()
        self._pipeline = KPipeline(lang_code=lang_code, repo_id=repo_id)
        self._lock = threading.Lock()
        self.lang_code = lang_code
        self.repo_id = repo_id
        self.load_ms = int((time.perf_counter() - started) * 1000)
        self._voices = _cached_voices(repo_id)
        self._warm()
        log.info(
            "loaded %s lang=%s in %d ms, %d voices cached",
            repo_id,
            lang_code,
            self.load_ms,
            len(self._voices),
        )

    def _warm(self) -> None:
        """Pay kernel compilation and voice loading once, not per request."""
        with self._lock:
            list(
                self._pipeline(
                    "Warm up.",
                    voice=self._voices[0] if self._voices else "af_heart",
                    speed=1.0,
                )
            )

    @property
    def voices(self) -> list[str]:
        """Cached voice ids, re-read each time.

        A voice is a 500 KB file that a warming script drops into the cache, so
        the list has to reflect the directory rather than whatever existed at
        startup. The glob is one directory deep, which is why it is safe to do
        per request when it used to take a minute.
        """
        current = _cached_voices(self.repo_id)
        if current:
            self._voices = current
        return list(self._voices)

    def synthesize(self, text: str, voice: str) -> Synthesis:
        """Speak one segment at 1.0x and return the audio with its timeline.

        Speed is never a synthesis parameter: the player scales playback, so
        the vaulted audio stays usable at any rate (D6).
        """
        if not text or not text.strip():
            raise ValueError("nothing to speak")

        started = time.perf_counter()
        with self._lock:
            results = list(self._pipeline(text, voice=voice, speed=1.0))

        chunks = []
        words: list[Word] = []
        cursor = 0
        elapsed = 0.0
        for result in results:
            if result.audio is None:
                continue
            audio = result.audio
            if hasattr(audio, "numpy"):  # torch tensors, mlx arrays
                audio = audio.numpy()
            chunk = np.asarray(audio, dtype=np.float32).reshape(-1)
            # Token timestamps restart at zero for every chunk the pipeline
            # emits, so they have to be shifted by the audio already spoken.
            # Without this a long text yields a timeline covering only its first
            # chunk, which is exactly what a chapter-sized input does.
            cursor = _collect_words(result.tokens or [], text, cursor, words, elapsed)
            chunks.append(chunk)
            elapsed += len(chunk) / SAMPLE_RATE

        if not chunks:
            raise ValueError("the pipeline produced no audio")

        return Synthesis(
            pcm=np.concatenate(chunks),
            sample_rate=SAMPLE_RATE,
            words=words,
            speak_ms=int((time.perf_counter() - started) * 1000),
        )


def _collect_words(
    tokens, text: str, cursor: int, out: list[Word], offset: float = 0.0
) -> int:
    """Turn pipeline tokens into words with exact character offsets.

    Punctuation is a token of its own (and an ellipsis is three tokens), so it
    advances the cursor without becoming a word: highlighting a full stop for
    50 ms is noise, and the player already shows the sentence.

    `offset` is the seconds of audio already spoken before this chunk.
    """
    for token in tokens:
        raw = token.text
        if not raw:
            continue
        found = text.find(raw, cursor)
        if found < 0:
            # The token stream is authoritative for timing, the input for
            # offsets. If they ever disagree, keep the timing and advance.
            continue
        start, end = found, found + len(raw)
        cursor = end
        if not _WORDISH.search(raw):
            continue
        if token.start_ts is None or token.end_ts is None:
            continue
        out.append(
            Word(
                text=raw,
                start=start,
                end=end,
                t_start=round(offset + float(token.start_ts), 4),
                t_end=round(offset + float(token.end_ts), 4),
            )
        )
    return cursor


def _cached_voices(repo_id: str) -> list[str]:
    """Voice ids already on disk.

    A voice that has to be fetched mid-request would block a chapter, so the
    catalogue is what is cached, not what Hugging Face could offer. This globs
    the one snapshot directory rather than calling `scan_cache_dir()`, which
    stats every repo in the cache and took over a minute on this machine.
    """
    folder = "models--" + repo_id.replace("/", "--")
    try:
        for snapshot in (_hub_cache() / folder / "snapshots").iterdir():
            voices = snapshot / "voices"
            if voices.is_dir():
                names = sorted(p.stem for p in voices.glob("*.pt"))
                if names:
                    return names
    except FileNotFoundError:
        pass
    log.warning("no cached voices for %s; the first request will fetch one", repo_id)
    return []


def _hub_cache() -> Path:
    """Where `huggingface_hub` puts things, without importing it."""
    if hub := os.environ.get("HF_HUB_CACHE"):
        return Path(hub)
    if home := os.environ.get("HF_HOME"):
        return Path(home) / "hub"
    return Path.home() / ".cache" / "huggingface" / "hub"
