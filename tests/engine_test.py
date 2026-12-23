#!/usr/bin/env python3
"""The Linux engine test: two sona-chat-engines (Alice and Bob) on a local
Mumble server, each driven over its control link as the Linux window drives
it. Run by tests/engine-test.sh inside tests/private.sh; see there.

    engine_test.py ENGINE FOLDER PORT PULSE-SOCKET

Alice is the server's SuperUser (with the password), with a certificate of
her own; Bob has no certificate (-certificate "", as Sona Assist's voice
help) and goes into Stereo by -channel. Checked: hello and protocol 2;
connect and the list of channels and people; joining by name; chat and
private messages, spoken; a person's volume, kept in Barnard's own
settings file (with Barnard's other settings untouched); talking (Bob's
microphone is a private PulseAudio pipe with a tone) seen by Alice;
Alice's recording of it; the actions menu making a channel through its
question; the command pipe (-fifo); closing the link ends the engine.
"""

import json
import math
import os
import socket
import struct
import subprocess
import sys
import threading
import time
import wave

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
        self.tree = []
        self.menu = None
        self.lock = threading.Lock()
        ours, theirs = socket.socketpair()
        self.sock = ours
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
                    elif m.get("t") == "tree":
                        self.tree = m.get("items") or []
                    elif m.get("t") == "menu":
                        self.menu = m

    def send(self, cmd):
        self.sock.sendall((cmd + "\n").encode())

    def wait(self, pred, secs=20):
        end = time.time() + secs
        while time.time() < end:
            with self.lock:
                if pred(self):
                    return True
            time.sleep(0.1)
        return False

    def line(self, text, secs=20):
        def has(c):
            return any(m.get("t") == "line" and text in m.get("text", "") for m in c.msgs)
        return self.wait(has, secs)

    def line_msg(self, text):
        with self.lock:
            for m in self.msgs:
                if m.get("t") == "line" and text in m.get("text", ""):
                    return m
        return None

    def session_of(self, name):
        for it in self.tree:
            if it.get("kind") == "user" and it.get("name") == name:
                return it["session"]
        return None

    def channel_id(self, name):
        for it in self.tree:
            if it.get("kind") == "channel" and it.get("name") == name:
                return it["id"]
        return None


def find_item(items, label_start):
    for it in items or []:
        if it.get("label", "").startswith(label_start):
            return it
        found = find_item(it.get("children"), label_start)
        if found:
            return found
    return None


def feed_tone(path, seconds):
    """Bob's microphone: a 440 Hz tone into the PulseAudio pipe source."""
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


base = dict(os.environ, PULSE_SERVER="unix:" + PULSE, ALSOFT_DRIVERS="pulse")
os.makedirs(T + "/a/recordings", exist_ok=True)
os.makedirs(T + "/b", exist_ok=True)
# Barnard's settings files, as terminal Barnard writes them: Alice's with a
# hotkey table and a notify command that must survive; both record as wav.
with open(T + "/a/barnard.toml", "w") as f:
    f.write("NotifyCommand = ''\nRecordingFormat = 'wav'\n"
            f"RecordingDirectory = '{T}/a/recordings'\n"
            "MicVolume = 0.8\n\n[Hotkeys]\nTalk = 'ctrl_t'\n")
with open(T + "/b/barnard.toml", "w") as f:
    f.write("NotifyCommand = ''\nRememberTransmissionState = false\n")
with open(T + "/a/password", "w") as f:
    f.write("secretword\n")
subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "30",
                "-subj", "/CN=Alice", "-keyout", T + "/a/cert.pem", "-out", T + "/a/cert.pem"],
               capture_output=True, check=True)
with open(T + "/a/cert.pem") as f:
    pem = f.read()
with open(T + "/a/cert.pem", "w") as f:  # key and certificate in one file, as barnard-ui makes
    f.write(pem)

server = f"127.0.0.1:{PORT}"
alice = Client("a", ["-server", server, "-insecure", "-username", "SuperUser",
                     "-password-file", T + "/a/password", "-config", T + "/a/barnard.toml",
                     "-certificate", T + "/a/cert.pem", "-sound-volume", "0"], base)
bob = Client("b", ["-server", server, "-insecure", "-username", "Bob", "-channel", "Stereo",
                   "-certificate", "", "-config", T + "/b/barnard.toml", "-fifo", T + "/b/commands",
                   "-sound-volume", "0"], base)
try:
    check(alice.wait(lambda c: any(m.get("t") == "hello" and m.get("version") == 2 for m in c.msgs)),
          "the engine says hello, protocol version 2")
    check(alice.wait(lambda c: c.state.get("connected")), "Alice connects")
    check(bob.wait(lambda c: c.state.get("connected") and c.state.get("channel") == "Stereo"),
          "Bob connects without a certificate and goes into Stereo (-channel)")
    check(alice.wait(lambda c: c.session_of("Bob") is not None), "Alice's list shows Bob")
    check(alice.wait(lambda c: c.channel_id("Stereo") is not None), "Alice's list shows the channel Stereo")

    alice.send("join Stereo")
    check(alice.wait(lambda c: c.state.get("channel") == "Stereo"), "Alice goes into Stereo by name")
    check(bob.line("SuperUser joined Stereo"), "Bob hears that Alice came in")
    time.sleep(1.5)

    alice.send("say hello Bob")
    check(bob.line("SuperUser: hello Bob"), "Bob gets Alice's message")
    m = bob.line_msg("SuperUser: hello Bob")
    check(m is not None and m.get("speak") is True, "and it is to be spoken")
    time.sleep(1.5)
    bob.send(f"pm {bob.session_of('SuperUser')} just for you")
    check(alice.line("Private message from Bob: just for you"), "Alice gets Bob's private message")

    bob_session = alice.session_of("Bob")
    alice.send(f"user {bob_session} up")
    check(alice.wait(lambda c: any(it.get("session") == bob_session and it.get("volume") == 110
                                   for it in c.tree)), "Bob is louder for Alice: 110 percent")
    time.sleep(0.5)
    with open(T + "/a/barnard.toml") as f:
        toml = f.read()
    # 110 percent is Barnard's boost 2 at full volume.
    check("Username = 'Bob'\nBoost = 2\nVolume = 1.0" in toml,
          "Bob's volume is kept in Alice's Barnard settings file")
    check("[Hotkeys]" in toml and "NotifyCommand = ''" in toml and "MicVolume = 0.8" in toml,
          "Barnard's own settings in that file stay as they were")

    # Talking: Bob's microphone is the tone.
    threading.Thread(target=feed_tone, args=(T + "/mic.fifo", 25), daemon=True).start()
    time.sleep(1)
    alice.send("record")
    check(alice.wait(lambda c: c.state.get("recording")), "Alice records")
    bob.send("toggle")
    check(bob.wait(lambda c: c.state.get("tx")), "Bob transmits (the state says so)")
    check(alice.line("Recording to"), "Alice's recording has begun")
    time.sleep(4)
    bob.send("toggle")
    check(bob.wait(lambda c: not c.state.get("tx")), "Bob stops transmitting")
    alice.send("record")
    check(alice.wait(lambda c: not c.state.get("recording")), "Alice stops recording")
    time.sleep(1)
    recs = [f for f in os.listdir(T + "/a/recordings") if f.endswith(".wav")]
    check(len(recs) == 1, "one recording was written")
    if recs:
        with wave.open(f"{T}/a/recordings/{recs[0]}") as w:
            n = w.getnframes()
            data = w.readframes(n)
        samples = struct.unpack("<%dh" % (len(data) // 2), data)
        loud = max((abs(x) for x in samples), default=0)
        print(f"     recording: {n} frames, {w.getnchannels()} channels, peak {loud}")
        check(n > 48000 * 2 and loud > 1000, "the recording holds Bob's voice (the tone)")

    # The actions menu: a new channel, through its question.
    time.sleep(1.5)
    alice.send("menu channel 0")
    check(alice.wait(lambda c: c.menu and c.menu.get("open") and
                     find_item(c.menu.get("items"), "Create child channel")),
          "the actions menu on Root offers Create child channel")
    item = find_item(alice.menu["items"], "Create child channel")
    if item:
        alice.send(f"menuact {item['id']} {item['label']}")
        check(alice.wait(lambda c: any(m.get("t") == "prompt" for m in c.msgs)),
              "it asks for the new channel's name")
        alice.send("prompt Made by test")
        check(alice.wait(lambda c: c.channel_id("Made by test") is not None),
              "the new channel is in the list")
    alice.send("menuclose")
    alice.send(f"menu user {bob_session}")
    check(alice.wait(lambda c: c.menu and c.menu.get("target") == "user Bob" and
                     find_item(c.menu.get("items"), "Kick Bob")),
          "the menu on Bob offers to kick him (SuperUser may)")
    alice.send("menuclose")

    # The command pipe.
    time.sleep(1.5)
    with open(T + "/b/commands", "w") as f:
        f.write("say from the command pipe\n")
    check(alice.line("Bob: from the command pipe"), "a script writes to Bob's command pipe, and Alice gets it")

    bob.sock.shutdown(socket.SHUT_RDWR)
    bob.sock.close()
    try:
        code = bob.proc.wait(10)
    except subprocess.TimeoutExpired:
        code = None
    check(code == 0, "closing the control link ends the engine")
    check(alice.line("Bob left Stereo"), "and Bob has left the server")
    check(not os.path.exists(T + "/b/commands"), "the command pipe is gone with it")
    alice.send("exit")
    try:
        code = alice.proc.wait(10)
    except subprocess.TimeoutExpired:
        code = None
    check(code == 0, "exit ends the engine")
finally:
    for c in (alice, bob):
        if c.proc.poll() is None:
            c.proc.terminate()
            try:
                c.proc.wait(5)
            except subprocess.TimeoutExpired:
                c.proc.kill()

if fails:
    for who in ("a", "b"):
        print(f"--- {who} errors ---")
        print(open(f"{T}/{who}/engine.err").read())
    print(f"{len(fails)} FAILED")
    sys.exit(1)
print("ALL PASSED")
