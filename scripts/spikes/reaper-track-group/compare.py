#!/usr/bin/env python3
"""Source audio for the track group probe, and the differences between renders.

compare.py sources <folder>          writes the noise files the probe plays
compare.py report <folder> <output>  adds each case's differences to its result

A difference is the largest gap between two samples at the same place, as a
fraction of full scale, and is given in dB too. Zero means sample for sample.
"""

import json
import math
import random
import struct
import sys
import wave
from pathlib import Path

RATE = 48000
SECONDS = 0.25


def write_sources(folder: Path) -> None:
    for seed, (name, channels) in enumerate(
        [("a", 2), ("b", 2), ("c", 2), ("d", 2), ("e", 2), ("f", 2), ("wide", 4)]
    ):
        noise = random.Random(seed)
        with wave.open(str(folder / f"{name}.wav"), "wb") as out:
            out.setnchannels(channels)
            out.setsampwidth(3)
            out.setframerate(RATE)
            out.writeframes(
                b"".join(
                    struct.pack("<i", noise.randint(-800000, 800000))[:3]
                    for _ in range(int(RATE * SECONDS) * channels)
                )
            )


def samples(path: Path) -> tuple[int, tuple[float, ...]]:
    data = path.read_bytes()
    if data[:4] not in (b"RIFF", b"RF64") or data[8:12] != b"WAVE":
        raise ValueError(f"{path.name} is not a WAV file")
    offset, channels, body = 12, 0, b""
    while offset + 8 <= len(data):
        name, size = data[offset : offset + 4], struct.unpack_from("<I", data, offset + 4)[0]
        if name == b"fmt ":
            kind, channels, _, _, _, bits = struct.unpack_from("<HHIIHH", data, offset + 8)
            if kind == 0xFFFE:
                kind = struct.unpack_from("<H", data, offset + 8 + 24)[0]
            if kind != 3 or bits != 64:
                raise ValueError(f"{path.name} is not 64-bit float ({kind}, {bits})")
        if name == b"data":
            body = data[offset + 8 : offset + 8 + size]
        offset += 8 + size + size % 2
    return channels, struct.unpack(f"<{len(body) // 8}d", body[: len(body) // 8 * 8])


def compare(left: Path, right: Path) -> dict:
    left_channels, a = samples(left)
    right_channels, b = samples(right)
    peak = max(map(abs, a), default=0.0)
    if left_channels != right_channels or len(a) != len(b):
        return {"length": [len(a), len(b)], "channels": [left_channels, right_channels], "peak": peak}
    gap = max((abs(x - y) for x, y in zip(a, b)), default=0.0)
    return {
        "largest_difference": gap,
        "db": round(20 * math.log10(gap), 1) if gap else None,
        "identical": gap == 0,
        "peak": peak,
        "samples": len(a),
    }


def report(folder: Path, output: Path) -> None:
    result = json.loads((folder / "result.json").read_text())
    for case in result["cases"]:
        step = case["step"]
        renders = step.get("renders") or {}
        lines = []
        if "before" in renders:
            step["differences"] = {}
            for name in sorted(set(renders) - {"before"}):
                found = compare(folder / "renders" / renders["before"], folder / "renders" / renders[name])
                step["differences"][name] = found
                gap = found.get("largest_difference")
                lines.append(f"{name} {'other length' if gap is None else 'same' if gap == 0 else f'{gap:.3g}'}")
        print(f"{case['name']:36} {', '.join(lines)} {step.get('error', '')}")
    output.write_text(json.dumps(result, indent=1) + "\n")
    print("errors:", result["errors"] or "none")


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "sources":
        write_sources(Path(sys.argv[2]))
    elif len(sys.argv) == 4 and sys.argv[1] == "report":
        report(Path(sys.argv[2]), Path(sys.argv[3]))
    else:
        sys.exit(__doc__)
