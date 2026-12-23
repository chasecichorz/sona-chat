#!/usr/bin/env python3
"""The audio quality test: one sona-chat-engine (Bob) on a local Mumble
server with a bandwidth limit. Run by tests/quality-test.sh inside
tests/private.sh; see there.

    quality_test.py ENGINE FOLDER PORT PULSE-SOCKET

Checked, with the server allowing 200000 bits a second (headers included),
while Bob talks (his microphone is a stereo tone): for every choice, the
bitrate the encoder really used for the packets sent; never above the
server's limit; mono and stereo; a custom number, clamped; a new packet
length waits for the next talk while talking, and is used after it; the
choice is kept in Barnard's ~/.barnard.toml layout and a new engine reads
it; the command pipe takes "quality". Then the server comes back with a
lower limit (130000): the quality follows, and the log says so.
"""

import json
import math
import os
import re
import socket
import struct
import subprocess
import sys
import threading
import time

ENGINE, T, PORT, PULSE = sys.argv[1], sys.argv[2], int(sys.argv[3]), sys.argv[4]
fails = []


def check(cond, what):
    print(("ok   " if cond else "FAIL ") + what, flush=True)
    if not cond:
        fails.append(what)


class Client:
    def __init__(self, name, args, env):
        self.name = name
        self.msgs = []
        self.state = {}
        self.lock = threading.RLock()
        ours, theirs = socket.socketpair()
        self.sock = ours
        os.makedirs(f"{T}/{name}", exist_ok=True)
        self.err = open(f"{T}/{name}/engine.err", "w")
        self.proc = subprocess.Popen([ENGINE] + args + ["-gui-fd", str(theirs.fileno())],
                                     pass_fds=(theirs.fileno(),), env=env,
                                     stdin=subprocess.DEVNULL, stdout=self.err, stderr=self.err)
        theirs.close()
        threading.Thread(target=self.read, daemon=True).start()

    def read(self):
        buf = b""
        while True:
            try:
                data = self.sock.recv(65536)
            except OSError:
                return
            if not data:
                return
            buf += data
            while b"\n" in buf:
                line, buf = buf.split(b"\n", 1)
                try:
                    m = json.loads(line)
                except ValueError:
                    continue
                with self.lock:
                    self.msgs.append(m)
                    if m.get("t") == "state":
                        self.state = m

    def send(self, cmd):
        self.sock.sendall((cmd + "\n").encode())

    def wait(self, pred, secs=20):
        end = time.time() + secs
        while time.time() < end:
            with self.lock:
                try:
                    if pred(self):
                        return True
                except (KeyError, TypeError):
                    pass
            time.sleep(0.1)
        return False

    def q(self):
        with self.lock:
            return dict(self.state.get("quality") or {})

    def line(self, text, secs=20):
        return self.wait(lambda c: any(m.get("t") == "line" and text in m.get("text", "")
                                       for m in c.msgs), secs)

    def mark(self):
        with self.lock:
            return len(self.msgs)

    def line_after(self, mark, text, secs=20):
        return self.wait(lambda c: any(m.get("t") == "line" and text in m.get("text", "")
                                       for m in c.msgs[mark:]), secs)


def feed_tone(path, seconds):
    """Bob's microphone: a 440 Hz tone, left and right, into the pipe."""
    rate = 48000
    with open(path, "wb") as f:
        chunk = 4800
        for start in range(0, rate * seconds, chunk):
            frames = bytearray()
            for i in range(start, start + chunk):
                v = int(12000 * math.sin(2 * math.pi * 440 * i / rate))
                frames += struct.pack("<hh", v, v)
            try:
                f.write(frames)
                f.flush()
            except OSError:
                return
            time.sleep(chunk / rate * 0.9)


def server_bytes(limit, ms):
    """AutoBitrate's rule: the most Opus bytes a packet may carry."""
    return max(10, limit // (8 * (1000 // ms + 5)) - 42)


def rate(nbytes, ms):
    return nbytes * 8000 // ms


def toml_text():
    with open(T + "/b/barnard.toml") as f:
        return f.read()


base = dict(os.environ, PULSE_SERVER="unix:" + PULSE, ALSOFT_DRIVERS="pulse")
os.makedirs(T + "/b", exist_ok=True)
with open(T + "/b/barnard.toml", "w") as f:
    f.write("NotifyCommand = ''\nRememberTransmissionState = false\nMicVolume = 0.9\n")

server = f"127.0.0.1:{PORT}"
LIMIT = 200000
AUTO10 = rate(server_bytes(LIMIT, 10), 10)       # 156800
bob = Client("b", ["-server", server, "-insecure", "-username", "Bob", "-certificate", "",
                   "-config", T + "/b/barnard.toml", "-fifo", T + "/b/commands",
                   "-sound-volume", "0"], base)
carol = None
try:
    check(bob.wait(lambda c: c.state.get("connected")), "Bob connects")
    check(bob.wait(lambda c: c.q().get("server_max") == LIMIT),
          "the engine knows the server's limit, 200000")
    qq = bob.q()
    check(qq.get("choice") == "auto" and qq.get("bitrate") == AUTO10 and qq.get("packet_ms") == 10,
          f"Automatic is the default: {AUTO10} bits in 10 ms packets ({qq})")

    threading.Thread(target=feed_tone, args=(T + "/mic.fifo", 120), daemon=True).start()
    time.sleep(1)
    bob.send("toggle")
    check(bob.wait(lambda c: c.state.get("tx")), "Bob talks")

    def encoder_is(bits, channels=None, secs=10):
        return bob.wait(lambda c: c.q().get("encoder_bitrate") == bits and
                        (channels is None or c.q().get("encoder_channels") == channels), secs)

    check(encoder_is(AUTO10, 2), f"the encoder sends {AUTO10} bits a second, in stereo")

    cases = [
        ("high", 96000, 2, False),
        ("mono", 64000, 1, False),          # High, sent in mono
        ("medium", 48000, 1, False),
        ("stereo", 48000, 2, False),
        ("low", 24000, 2, False),
        ("custom 64", 64000, 2, False),
        ("custom 300", AUTO10, 2, True),     # above the server's limit: lowered
        ("5", 8000, 2, False),               # below Opus's least: 8 kbps
        ("auto", AUTO10, 2, False),
    ]
    for cmd, bits, channels, limited in cases:
        m = bob.mark()
        bob.send("quality " + cmd)
        ok = encoder_is(bits, channels)
        got = bob.q()
        check(ok and got.get("bitrate") == bits and bool(got.get("limited")) == limited,
              f"quality {cmd}: the encoder uses {bits} bits, {channels} channel(s)"
              + (", lowered to the server's limit" if limited else "")
              + f" (it used {got.get('encoder_bitrate')}, {got.get('encoder_channels')})")
        check(bob.line_after(m, "Used now", 5), f"quality {cmd}: the log says it is used now")
        check(got.get("bitrate", 0) <= AUTO10, f"quality {cmd}: never above the server's limit")

    # A new packet length, while talking, waits for the next talk.
    bob.send("quality low")
    m = bob.mark()
    bob.send("quality packet 40")
    check(bob.line_after(m, "from the next time you talk"), "a packet length while talking waits; the log says so")
    check(bob.wait(lambda c: c.q().get("packet_later") and c.q().get("packet_ms") == 10),
          "until then the packets stay 10 ms")
    bob.send("toggle")
    check(bob.wait(lambda c: not c.state.get("tx")), "Bob stops talking")
    bob.send("toggle")
    check(bob.wait(lambda c: c.state.get("tx")), "Bob talks again")
    check(bob.wait(lambda c: c.q().get("packet_ms") == 40 and not c.q().get("packet_later")),
          "now the packets are 40 ms")
    check(encoder_is(24000), "and Low is still 24000 bits a second in them")

    m = bob.mark()
    bob.send("quality highest")
    want = rate(server_bytes(LIMIT, 40), 40)
    check(encoder_is(want), f"Highest with 40 ms packets: {want} bits (the server's most)")
    bob.send("toggle")
    check(bob.wait(lambda c: not c.state.get("tx")), "Bob stops talking")
    m = bob.mark()
    bob.send("quality packet auto")
    check(bob.line_after(m, "Used now"), "not talking, a packet length is used at once")
    check(bob.wait(lambda c: c.q().get("packet_ms") == 10 and c.q().get("bitrate") == AUTO10),
          "Highest, packet length automatic, on a roomy server: 10 ms packets")

    # The status says the quality.
    m = bob.mark()
    bob.send("status")
    check(bob.line_after(m, "Audio quality: Highest, 156.8 kilobits, stereo, 10 millisecond packets"),
          "the status says the audio quality")

    # The command pipe.
    with open(T + "/b/commands", "w") as f:
        f.write("quality high\n")
    check(bob.wait(lambda c: c.q().get("choice") == "high" and c.q().get("bitrate") == 96000),
          "the command pipe takes quality high")
    bob.send("quality mono")
    bob.send("quality custom 40")
    check(bob.wait(lambda c: c.q().get("choice") == "custom" and c.q().get("mono")), "custom 40, mono")
    time.sleep(0.5)
    text = toml_text()
    check("AudioQuality = 'custom'" in text and "AudioBitrate = 40" in text and "SendMono = true" in text,
          "the choice is kept in ~/.barnard.toml, in Barnard's layout")
    check("MicVolume = 0.9" in text and "NotifyCommand = ''" in text, "Barnard's other settings stay")

    # A new engine reads it.
    carol = Client("c", ["-server", server, "-insecure", "-username", "Carol", "-certificate", "",
                         "-config", T + "/b/barnard.toml", "-no-save", "-sound-volume", "0"], base)
    check(carol.wait(lambda c: c.q().get("choice") == "custom" and c.q().get("custom_kbps") == 40
                     and c.q().get("mono") and c.q().get("bitrate") == 40000),
          "an engine started later reads the quality from the file")
    carol.send("exit")
    carol.proc.wait(10)

    # The server comes back with a lower limit: Highest follows.
    bob.send("quality stereo")
    bob.send("quality highest")
    time.sleep(0.5)
    m = bob.mark()
    with open(T + "/restart", "w") as f:
        f.write("130000")
    check(bob.wait(lambda c: not c.state.get("connected"), 15), "the server goes away")
    check(bob.wait(lambda c: c.state.get("connected"), 60), "and Bob is connected again")
    check(bob.line_after(m, "The server lowered its limit", 10), "the log says the server lowered its limit")
    want = rate(server_bytes(130000, 20), 20)
    check(bob.wait(lambda c: c.q().get("server_max") == 130000 and c.q().get("packet_ms") == 20
                   and c.q().get("bitrate") == want),
          f"Highest follows: {want} bits in 20 ms packets, more than 10 ms ones would carry ({bob.q()})")
    bob.send("quality high")
    check(bob.wait(lambda c: c.q().get("limited") and c.q().get("bitrate") <= want),
          "High is lowered to the new limit")
    bob.send("exit")
    bob.proc.wait(10)
finally:
    for c in (bob, carol):
        if c and c.proc.poll() is None:
            c.proc.terminate()
            try:
                c.proc.wait(5)
            except subprocess.TimeoutExpired:
                c.proc.kill()

if fails:
    print("--- Bob's errors ---")
    print(open(f"{T}/b/engine.err").read())
    print(f"{len(fails)} FAILED")
    sys.exit(1)
print("ALL PASSED")
