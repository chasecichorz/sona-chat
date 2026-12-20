#!/usr/bin/env python3
"""Makes cmd/barnard-windows/barnard.ico, Sona Chat's icon: a white speech
bubble with two sound waves on a blue square, at 16, 32 and 48 pixels.
Plain Python, no extra modules.  Run: python3 tools/make-icon.py OUT.ico"""
import math
import struct
import sys


def pixel(x, y, n):
    # coordinates from 0 to 1, y downwards
    u, v = (x + 0.5) / n, (y + 0.5) / n
    blue, white = (0xB0, 0x4A, 0x1E, 255), (255, 255, 255, 255)  # BGRA
    # the bubble: an ellipse with a small tail at the lower left
    in_bubble = ((u - 0.5) / 0.38) ** 2 + ((v - 0.45) / 0.28) ** 2 <= 1
    in_tail = 0.22 <= u <= 0.40 and 0.62 <= v <= 0.86 and (u - 0.22) <= (0.86 - v) * 0.8
    if in_bubble or in_tail:
        # two sound waves inside the bubble, in blue
        r = math.hypot(u - 0.34, v - 0.45)
        ang = abs(math.atan2(v - 0.45, u - 0.34))
        if ang < 0.8 and any(abs(r - w) < 0.035 + 0.5 / n for w in (0.12, 0.24)):
            return blue
        if r < 0.05 + 0.5 / n:
            return blue
        return white
    return blue


def image(n):
    rows = []
    for y in range(n - 1, -1, -1):  # bottom-up, as BMP
        rows.append(b"".join(bytes(pixel(x, y, n)) for x in range(n)))
    xor = b"".join(rows)
    mask_row = ((n + 31) // 32) * 4
    andmask = bytes(mask_row * n)
    header = struct.pack("<IiiHHIIiiII", 40, n, 2 * n, 1, 32, 0, len(xor) + len(andmask), 0, 0, 0, 0)
    return header + xor + andmask


def main(out):
    sizes = (16, 32, 48)
    images = [image(n) for n in sizes]
    data = struct.pack("<HHH", 0, 1, len(sizes))
    offset = 6 + 16 * len(sizes)
    for n, img in zip(sizes, images):
        data += struct.pack("<BBBBHHII", n, n, 0, 0, 1, 32, len(img), offset)
        offset += len(img)
    data += b"".join(images)
    with open(out, "wb") as f:
        f.write(data)


if __name__ == "__main__":
    main(sys.argv[1])
