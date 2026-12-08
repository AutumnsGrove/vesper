"""MP3 encoding, and the frame arithmetic the chapter assembler depends on.

Vesper concatenates segment MP3s frame by frame, so three things have to be
exactly true of every file this module produces:

1. constant bitrate and sample rate, or the concatenation is invalid audio;
2. no Xing/Info/VBR header frame, because that frame is a lie once it is not
   the first frame of the file it came from;
3. a duration that can be measured from the bytes alone, because the chapter
   timeline is built from real durations rather than from what the model
   predicted.
"""

from __future__ import annotations

import numpy as np

MP3_BITRATE = 128
MP3_CHANNELS = 1

# MPEG-2 Layer III frame lengths in bytes, per bitrate, at 24 kHz. A 24 kHz
# stream is MPEG-2 (not MPEG-1), so the frame is 576 samples, not 1152.
_MPEG2_SAMPLES_PER_FRAME = 576
_MPEG2_BITRATES = {
    8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160,
}


def encode(pcm: np.ndarray, sample_rate: int) -> bytes:
    """Encode mono float32 PCM to constant-bitrate MP3."""
    if pcm.ndim != 1:
        raise ValueError(f"expected mono PCM, got shape {pcm.shape}")
    if sample_rate != 24000:
        raise ValueError(
            f"Kokoro speaks at 24000 Hz, refusing to label {sample_rate} Hz audio"
        )
    if MP3_BITRATE not in _MPEG2_BITRATES:
        raise ValueError(f"{MP3_BITRATE} kbps is not a valid 24 kHz MPEG-2 bitrate")

    import lameenc

    encoder = lameenc.Encoder()
    encoder.set_bit_rate(MP3_BITRATE)
    encoder.set_in_sample_rate(sample_rate)
    encoder.set_channels(MP3_CHANNELS)
    encoder.set_quality(2)
    # The Xing/Info tag is a per-file index. It is wrong the moment the frames
    # are appended to another file, and it is not audio, so it is never written.
    if hasattr(encoder, "set_xing_tag"):
        encoder.set_xing_tag(False)

    samples = np.clip(pcm, -1.0, 1.0)
    pcm16 = (samples * 32767.0).astype("<i2")
    return bytes(encoder.encode(pcm16.tobytes()) + encoder.flush())


def frame_count(mp3: bytes) -> int:
    """Count complete MPEG-2 Layer III frames in a buffer.

    Walks real frame headers rather than trusting a declared length, because
    the declared length is exactly the thing a concatenation invalidates.
    """
    frames = 0
    i = 0
    n = len(mp3)
    while i + 4 <= n:
        header = int.from_bytes(mp3[i : i + 4], "big")
        if (header & 0xFFE00000) != 0xFFE00000:
            i += 1
            continue
        version = (header >> 19) & 0b11  # 0b10 is MPEG-2
        layer = (header >> 17) & 0b11  # 0b01 is Layer III
        bitrate_index = (header >> 12) & 0b1111
        padding = (header >> 9) & 0b1
        if version != 0b10 or layer != 0b01 or bitrate_index in (0, 0b1111):
            i += 1
            continue
        bitrate = _mpeg2_bitrates_kbps(bitrate_index)
        if bitrate is None:
            i += 1
            continue
        # MPEG-2 Layer III: 72 * bitrate / sample_rate, in bytes.
        length = (72 * bitrate * 1000) // 24000 + padding
        if length <= 4:
            i += 1
            continue
        frames += 1
        i += length
    return frames


def _mpeg2_bitrates_kbps(index: int) -> int | None:
    # MPEG-2 Layer III is halved from the MPEG-1 table.
    table = [0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, None]
    return table[index] if 0 <= index < len(table) else None


def duration_seconds(mp3: bytes) -> float:
    """Duration of a CBR MP3, measured from its frames."""
    return frame_count(mp3) * _MPEG2_SAMPLES_PER_FRAME / 24000.0
