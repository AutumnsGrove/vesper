"""Pure-logic tests: word offsets and MP3 frame arithmetic.

Neither needs the model, so both run everywhere. The one test that does need
Kokoro is marked slow and skipped unless `VESPER_VOICEBOX_SLOW=1`.
"""

from __future__ import annotations

import os
from dataclasses import dataclass

import numpy as np
import pytest

from vesper_voicebox.kokoro import _collect_words
from vesper_voicebox.mp3 import (
    MP3_BITRATE,
    duration_seconds,
    encode,
    frame_count,
)


@dataclass
class FakeToken:
    text: str
    whitespace: str = ""
    start_ts: float = 0.0
    end_ts: float = 0.0


def tokens_from(text: str, words: list[str]) -> list[FakeToken]:
    """Build the token stream misaki actually produces: words and punctuation
    as separate tokens, whitespace attached to whatever precedes it."""
    out: list[FakeToken] = []
    cursor = 0
    t = 0.0
    for word in words:
        index = text.find(word, cursor)
        assert index >= 0, f"{word!r} not in {text!r} after {cursor}"
        gap = text[cursor:index]
        if gap and out:
            out[-1].whitespace = gap
        out.append(FakeToken(word, "", t, t + 0.5))
        t += 0.5
        cursor = index + len(word)
    return out


def collect(text: str, tokens: list[FakeToken]):
    out: list = []
    cursor = _collect_words(tokens, text, 0, out)
    return out, cursor


def test_contractions_and_hyphens_stay_whole():
    text = "Don't stop the well-known fix."
    tokens = tokens_from(text, ["Don't", "stop", "the", "well-known", "fix", "."])
    words, _ = collect(text, tokens)
    assert [w.text for w in words] == ["Don't", "stop", "the", "well-known", "fix"]
    for word in words:
        assert text[word.start : word.end] == word.text


def test_punctuation_is_dropped_but_still_advances():
    text = "Wait... really?"
    tokens = tokens_from(text, ["Wait", ".", ".", ".", "really", "?"])
    words, _ = collect(text, tokens)
    assert [w.text for w in words] == ["Wait", "really"]
    assert [(w.start, w.end) for w in words] == [(0, 4), (8, 14)]


def test_quotes_and_em_dashes_do_not_become_words():
    text = "\u201cElla\u201d said \u2014 nothing."
    tokens = tokens_from(
        text, ["\u201c", "Ella", "\u201d", "said", "\u2014", "nothing", "."]
    )
    words, _ = collect(text, tokens)
    assert [w.text for w in words] == ["Ella", "said", "nothing"]
    for word in words:
        assert text[word.start : word.end] == word.text


def test_repeated_words_resolve_in_order():
    text = "the cat saw the dog"
    tokens = tokens_from(text, text.split())
    words, _ = collect(text, tokens)
    assert [w.start for w in words] == [0, 4, 8, 12, 16]


def test_every_offset_is_a_slice_of_the_input():
    text = "  The curb was wet, and the bus was already pulling away.  "
    tokens = tokens_from(text.strip(), text.strip().split())
    words, _ = collect(text.strip(), tokens)
    assert len(words) == 11
    assert all(text.strip()[w.start : w.end] == w.text for w in words)


def test_timings_advance_monotonically():
    text = "One two three four."
    tokens = tokens_from(text, ["One", "two", "three", "four", "."])
    words, _ = collect(text, tokens)
    assert all(a.t_end <= b.t_start for a, b in zip(words, words[1:]))


# --- MP3 -------------------------------------------------------------------


def tone(seconds: float, rate: int = 24000, hz: float = 220.0) -> np.ndarray:
    t = np.arange(int(seconds * rate)) / rate
    return (0.2 * np.sin(2 * np.pi * hz * t)).astype(np.float32)


def test_mp3_is_paragraph_of_real_frames():
    pcm = tone(1.5)
    mp3 = encode(pcm, 24000)
    frames = frame_count(mp3)
    assert frames > 0
    # 1.5 s at 24 ms per frame is about 62 frames, plus encoder padding.
    assert 55 <= frames <= 70
    assert mp3[:2] == b"\xff\xfb" or (mp3[0] == 0xFF and (mp3[1] & 0xE0) == 0xE0)


def test_mp3_has_no_xing_header_frame():
    mp3 = encode(tone(1.0), 24000)
    # A Xing/Info tag can only live in the first frame; it would make the file
    # unindexable once concatenated.
    assert b"Xing" not in mp3[:512]
    assert b"Info" not in mp3[:512]


def test_mp3_duration_is_measured_from_frames():
    mp3 = encode(tone(2.0), 24000)
    measured = duration_seconds(mp3)
    assert abs(measured - 2.0) < 0.1, measured


def test_two_segments_concatenate_into_valid_frames():
    a = encode(tone(1.0, hz=220), 24000)
    b = encode(tone(1.0, hz=330), 24000)
    joined = a + b
    assert frame_count(joined) == frame_count(a) + frame_count(b)


def test_refuses_to_label_wrong_sample_rate():
    with pytest.raises(ValueError, match="24000"):
        encode(tone(0.1, rate=44100), 44100)


def test_bitrate_is_128k():
    assert MP3_BITRATE == 128


# --- model, opt in ---------------------------------------------------------


@pytest.mark.skipif(
    os.environ.get("VESPER_VOICEBOX_SLOW") != "1",
    reason="loads Kokoro; set VESPER_VOICEBOX_SLOW=1",
)
def test_real_synthesis_timings_cover_the_audio():
    from vesper_voicebox.kokoro import VoiceBox

    box = VoiceBox()
    text = "The curb was wet and the bus was already pulling away."
    out = box.synthesize(text, box.voices[0])
    duration = len(out.pcm) / out.sample_rate
    assert len(out.words) == 11
    assert all(text[w.start : w.end] == w.text for w in out.words)
    assert out.words[0].t_start >= 0
    assert out.words[-1].t_end <= duration
    assert out.words[-1].t_end > duration * 0.8


@pytest.mark.skipif(
    os.environ.get("VESPER_VOICEBOX_SLOW") != "1",
    reason="loads Kokoro; set VESPER_VOICEBOX_SLOW=1",
)
def test_multi_chunk_timeline_spans_the_whole_audio():
    """A long input makes the pipeline emit several chunks.

    Each chunk's token timestamps restart at zero, so a timeline that is not
    shifted by the audio already spoken covers only the first chunk of a
    chapter. This is the regression that found it.
    """
    from vesper_voicebox.kokoro import VoiceBox

    box = VoiceBox()
    paragraph = (
        "The Mole had been working very hard all the morning, spring-cleaning his little home. "
        "It was small wonder, then, that he suddenly flung down his brush on the floor."
    )
    # Enough paragraphs to force more than one internal chunk.
    text = "\n\n".join([paragraph] * 6)
    out = box.synthesize(text, box.voices[0])
    duration = len(out.pcm) / out.sample_rate

    assert len(out.words) == len(text.split())
    assert all(text[w.start : w.end] == w.text for w in out.words)
    assert all(
        a.t_end <= b.t_start + 1e-6 for a, b in zip(out.words, out.words[1:])
    ), "timings must be monotonic across chunk boundaries"
    assert out.words[-1].t_end > duration * 0.7, (
        f"timeline stops at {out.words[-1].t_end:.2f}s of {duration:.2f}s"
    )


@pytest.mark.skipif(
    os.environ.get("VESPER_VOICEBOX_SLOW") != "1",
    reason="loads Kokoro; set VESPER_VOICEBOX_SLOW=1",
)
def test_synthesis_is_stable_but_not_byte_identical():
    """The property the vault depends on, pinned as a test.

    A re-render gives the same duration and the same timings but a different
    waveform, so a segment is addressed by ``sha256(text + spec)`` and never by
    a hash of its audio (D9, D10). If this ever starts failing because the
    output became byte-identical, that is interesting rather than bad, but it
    should be a decision, not a surprise.
    """
    from vesper_voicebox.kokoro import VoiceBox

    box = VoiceBox()
    text = "Some mornings are like that."
    first = box.synthesize(text, box.voices[0])
    second = box.synthesize(text, box.voices[0])

    assert len(first.pcm) == len(second.pcm)
    assert [(w.start, w.end, w.t_start, w.t_end) for w in first.words] == [
        (w.start, w.end, w.t_start, w.t_end) for w in second.words
    ]
    assert first.pcm.tobytes() != second.pcm.tobytes(), (
        "synthesis became byte-identical; revisit the D9 reasoning"
    )


# --- the load path -------------------------------------------------------------------------------------------

class _FakeApp:
    """Just enough of a FastAPI app for the loader: it reads and writes these two attributes."""

    def __init__(self) -> None:
        self.state = type("State", (), {"box": None, "failure": None})()


def test_a_clean_load_reports_the_box():
    from vesper_voicebox.app import _load_box

    app = _FakeApp()
    sentinel = object()
    _load_box(app, factory=lambda: sentinel)  # type: ignore[arg-type]

    assert app.state.box is sentinel
    assert app.state.failure is None


def test_a_loading_failure_is_reported_not_left_loading():
    """The bug this pins: `SystemExit` is a BaseException, so an `except Exception`
    loader let the thread die silently and /health answered "loading" forever.
    Measured on the Air, where spaCy's download calls `sys.exit(1)` because
    launchd's PATH has no pip or uv."""
    from vesper_voicebox.app import _load_box

    def blow_up():
        raise SystemExit(1)

    app = _FakeApp()
    _load_box(app, factory=blow_up)

    assert app.state.box is None
    assert app.state.failure is not None
    assert "SystemExit" in app.state.failure
