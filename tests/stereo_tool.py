#!/usr/bin/env python3
"""Make and measure the stereo test sounds. Plain Python, no extra modules.

  stereo_tool.py make DIR
      left.wav: a 440 Hz tone on the left only, the right silent.
      right.wav: a 660 Hz tone on the right only, the left silent.
      Both 48 kHz 16-bit stereo, 3 seconds.

  stereo_tool.py measure FILE.wav
      Prints, for each channel, the strength of 440 Hz and of 660 Hz
      (Goertzel filter over the whole file) and the RMS level, and checks:
      the left channel carries the 440 Hz tone and hardly any 660 Hz, the
      right channel the 660 Hz tone and hardly any 440 Hz. Exit code 0 when
      the stereo came through, 1 when not.
"""
import math
import struct
import sys
import wave

RATE = 48000
LEFT_HZ = 440.0
RIGHT_HZ = 660.0


def make(directory):
    seconds = 3.0
    n = int(RATE * seconds)
    for name, hz, side in (("left.wav", LEFT_HZ, 0), ("right.wav", RIGHT_HZ, 1)):
        frames = bytearray()
        for i in range(n):
            # soft start and end so the tone does not click
            env = min(1.0, i / 2400, (n - i) / 2400)
            v = int(0.5 * 32767 * env * math.sin(2 * math.pi * hz * i / RATE))
            pair = (v, 0) if side == 0 else (0, v)
            frames += struct.pack("<hh", *pair)
        with wave.open(f"{directory}/{name}", "wb") as w:
            w.setnchannels(2)
            w.setsampwidth(2)
            w.setframerate(RATE)
            w.writeframes(bytes(frames))


def goertzel(samples, rate, hz):
    k = 2 * math.cos(2 * math.pi * hz / rate)
    s1 = s2 = 0.0
    for x in samples:
        s0 = x + k * s1 - s2
        s2, s1 = s1, s0
    power = s1 * s1 + s2 * s2 - k * s1 * s2
    return math.sqrt(max(power, 0.0)) / max(len(samples), 1)


def read(path):
    with wave.open(path, "rb") as w:
        channels, width, rate = w.getnchannels(), w.getsampwidth(), w.getframerate()
        data = w.readframes(w.getnframes())
    if width != 2:
        raise SystemExit(f"{path}: expected 16-bit samples, got {width * 8}-bit")
    count = len(data) // 2
    values = struct.unpack(f"<{count}h", data[: count * 2])
    if channels == 1:
        return rate, list(values), list(values)
    return rate, list(values[0::channels]), list(values[1::channels])


def measure(path):
    rate, left, right = read(path)
    res = {}
    for name, ch in (("left", left), ("right", right)):
        rms = math.sqrt(sum(x * x for x in ch) / max(len(ch), 1))
        res[name] = {
            "rms": rms,
            "440": goertzel(ch, rate, LEFT_HZ),
            "660": goertzel(ch, rate, RIGHT_HZ),
        }
        print(f"{path}: {name:5s} rms {rms:8.1f}  440Hz {res[name]['440']:8.2f}  660Hz {res[name]['660']:8.2f}")
    seconds = len(left) / rate
    print(f"{path}: {seconds:.1f} seconds at {rate} Hz")
    ok = True
    l440, l660 = res["left"]["440"], res["left"]["660"]
    r440, r660 = res["right"]["440"], res["right"]["660"]
    # Each tone must be at least 20 dB (10 times) stronger on its own side.
    if l440 < 50:
        print("FAIL: the left tone (440 Hz) did not arrive on the left"); ok = False
    if r660 < 50:
        print("FAIL: the right tone (660 Hz) did not arrive on the right"); ok = False
    if r440 * 10 > l440:
        print("FAIL: the left tone leaked into the right channel"); ok = False
    if l660 * 10 > r660:
        print("FAIL: the right tone leaked into the left channel"); ok = False
    # While the left file plays, how loud is the right side, and the reverse?
    win = rate // 10
    seg = {"left": [0.0, 0.0, 0], "right": [0.0, 0.0, 0]}
    for i in range(0, len(left) - win, win):
        a, b = left[i:i + win], right[i:i + win]
        ra = math.sqrt(sum(x * x for x in a) / win)
        rb = math.sqrt(sum(x * x for x in b) / win)
        if goertzel(a, rate, LEFT_HZ) > 1000:
            s = seg["left"]
        elif goertzel(b, rate, RIGHT_HZ) > 1000:
            s = seg["right"]
        else:
            continue
        s[0] += ra * ra; s[1] += rb * rb; s[2] += 1
    for name, (sl, sr, n) in seg.items():
        if n == 0:
            print(f"FAIL: no part where the {name} tone plays"); ok = False
            continue
        loud, quiet = (sl, sr) if name == "left" else (sr, sl)
        db = 10 * math.log10(loud / max(quiet, 1e-9))
        other = "right" if name == "left" else "left"
        print(f"while the {name} tone plays ({n / 10:.1f} s): the {other} side is {db:.0f} dB quieter")
        if db < 20:
            print(f"FAIL: the {other} side is not near silent"); ok = False
    if ok:
        db_l = 20 * math.log10(l440 / max(r440, 1e-9))
        db_r = 20 * math.log10(r660 / max(l660, 1e-9))
        print(f"PASS: stereo kept. Left tone {db_l:.0f} dB louder on the left, right tone {db_r:.0f} dB louder on the right")
    return 0 if ok else 1


def loud(path):
    rate, left, right = read(path)
    rms = math.sqrt(sum(x * x for x in left + right) / max(len(left) * 2, 1))
    print(f"{path}: rms {rms:.1f}, {len(left) / rate:.1f} seconds")
    return 0 if rms > 100 else 1


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "make":
        make(sys.argv[2])
    elif len(sys.argv) == 3 and sys.argv[1] == "measure":
        sys.exit(measure(sys.argv[2]))
    elif len(sys.argv) == 3 and sys.argv[1] == "loud":
        sys.exit(loud(sys.argv[2]))
    else:
        print(__doc__)
        sys.exit(2)
