#!/usr/bin/env python3
"""The Monitor my audio and Test my microphone test. Run by
tests/monitor-test.sh inside tests/private.sh; see there.

    monitor_test.py ENGINE FOLDER PORT

A private PipeWire (null sinks only): Bob's microphone is a null sink
"mic_in" seen through a source "mic" (what is played into mic_in, Bob's
engine records), Bob's speakers are the null sink "speakers", Carol's the
null sink "carol". Carol is a second engine in Bob's channel: she hears
Bob as the others do. A 1000 Hz tone is played into Bob's microphone.

Checked:
- Monitor my audio is off at first: Bob talks, the tone reaches Carol, and
  Bob's own speakers stay silent.
- "monitor on": it says "Monitor my audio on" and, once, that headphones
  are best; now the tone is on Bob's speakers while he talks, at about the
  level Carol hears; not while he does not talk.
- The monitor is what is sent: at a Low quality (24 kilobits) Bob's monitor
  and what Carol hears are alike, and both differ from the tone as much.
- The volume: 50 percent is half as loud, 0 is silent, "up" and "down" go
  by ten percent; it is said.
- The choice is kept in ~/.barnard.toml (MonitorAudio, MonitorVolume,
  MonitorTipSaidFor) and a new engine starts with it.
- "monitor off": silence again, and "off" is said. Turned on again, the
  headphones tip is not said again.
- The delay from the microphone to the speakers, measured at the null sinks
  themselves (both in one recording), for 10 and 20 millisecond packets,
  through OpenAL's PulseAudio way out and through its own choice (as on
  Sona, which is PipeWire's own). It is printed. And the monitor plays
  smoothly: it seldom runs dry while Bob talks.
- Test my microphone, connected and not talking: Bob hears the tone, Carol
  hears nothing (nothing is sent). Talking ends it, and says so.
- Test my microphone with no server at all (-mic-test): the tone is heard;
  "mictest off" stops it, and the engine ends. Without a microphone it
  says so and ends at once.
- A file Bob plays while the monitor is on is heard once, as sent, not
  twice.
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
import wave

ENGINE, T, PORT = sys.argv[1], sys.argv[2], int(sys.argv[3])
RATE = 48000
TONE = 1000
fails = []
started = []   # processes this test started; only these are stopped
RUN = os.environ["XDG_RUNTIME_DIR"]


def check(cond, what):
    print(("ok   " if cond else "FAIL ") + what, flush=True)
    if not cond:
        fails.append(what)


def sh(*cmd, timeout=15):
    try:
        r = subprocess.run(list(cmd), capture_output=True, text=True, timeout=timeout)
    except subprocess.TimeoutExpired:
        return ""
    return r.stdout if r.returncode == 0 else ""


def background(cmd, log, env=None):
    p = subprocess.Popen(cmd, stdout=log, stderr=log, stdin=subprocess.DEVNULL, env=env)
    started.append(p)
    return p


def stop(p):
    if p.poll() is None:
        p.terminate()
        try:
            p.wait(5)
        except subprocess.TimeoutExpired:
            p.kill()
            p.wait()


def wait_for(fn, secs=10, step=0.1):
    end = time.monotonic() + secs
    while time.monotonic() < end:
        got = fn()
        if got:
            return got
        time.sleep(step)
    return fn()


# ---------- sound ----------

def write_wav(path, samples, channels=1):
    with wave.open(path, "wb") as w:
        w.setnchannels(channels)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes(b"".join(struct.pack("<h", int(max(-32767, min(32767, s * 32767)))) for s in samples))


def tone(seconds, level=0.25, freq=TONE, lead=0.0):
    n = int(RATE * seconds)
    out = [0.0] * int(RATE * lead)
    out += [level * math.sin(2 * math.pi * freq * i / RATE) for i in range(n)]
    return out


def read_wav(path):
    try:
        with wave.open(path, "rb") as w:
            ch = w.getnchannels()
            raw = w.readframes(w.getnframes())
    except (OSError, wave.Error, EOFError):
        return [], 1
    vals = struct.unpack(f"<{len(raw) // 2}h", raw)
    return [v / 32768 for v in vals], ch


def channel(vals, ch, n):
    return vals[n::ch]


def rms(xs):
    return math.sqrt(sum(x * x for x in xs) / len(xs)) if xs else 0.0


def tone_level(xs, freq=TONE):
    """The amplitude of the tone in xs (Goertzel)."""
    if not xs:
        return 0.0
    k = 2 * math.cos(2 * math.pi * freq / RATE)
    s1 = s2 = 0.0
    for x in xs:
        s1, s2 = x + k * s1 - s2, s1
    return 2 * math.sqrt(max(0.0, s1 * s1 + s2 * s2 - k * s1 * s2)) / len(xs)


def onset(xs, threshold=0.05):
    for i, x in enumerate(xs):
        if abs(x) > threshold:
            return i
    return None


def record(device, seconds, name):
    """What a sink plays, for seconds (parecord from its monitor)."""
    return record_both([device], seconds, name)[0]


def record_both(devices, seconds, name):
    """What some sinks play, recorded at the same time."""
    procs, paths = [], []
    for n, device in enumerate(devices):
        path = os.path.join(T, f"{name}-{n}.wav")
        p = subprocess.Popen(["parecord", "-d", device, "--rate=48000", "--channels=2", "--format=s16le",
                              "--file-format=wav", "--latency-msec=20", path],
                             stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        started.append(p)
        procs.append(p)
        paths.append(path)
    time.sleep(seconds)
    out = []
    for p, path in zip(procs, paths):
        p.terminate()
        try:
            p.wait(5)
        except subprocess.TimeoutExpired:
            p.kill()
        vals, ch = read_wav(path)
        # Skip the first 0.2 seconds (parecord starting).
        out.append(channel(vals, ch, 0)[int(RATE * 0.2):])
    return out


class Mic:
    """A tone played into Bob's microphone, again and again, until stop."""

    def __init__(self, path):
        self.path = path
        self.on = False
        self.proc = None
        self.thread = None

    def start(self):
        self.on = True
        self.thread = threading.Thread(target=self.loop, daemon=True)
        self.thread.start()
        time.sleep(0.3)

    def loop(self):
        while self.on:
            self.proc = subprocess.Popen(["paplay", "-d", "mic_in", self.path],
                                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            started.append(self.proc)
            self.proc.wait()

    def stop(self):
        self.on = False
        if self.proc:
            stop(self.proc)
        if self.thread:
            self.thread.join(5)


# ---------- the engine ----------

class Engine:
    def __init__(self, name, args, env):
        self.name = name
        self.msgs = []
        self.state = {}
        self.lock = threading.RLock()
        ours, theirs = socket.socketpair()
        self.sock = ours
        os.makedirs(f"{T}/{name}", exist_ok=True)
        self.err = open(f"{T}/{name}/engine.err", "a")
        self.proc = subprocess.Popen([ENGINE] + args + ["-gui-fd", str(theirs.fileno())],
                                     pass_fds=(theirs.fileno(),), env=env,
                                     stdin=subprocess.DEVNULL, stdout=self.err, stderr=self.err)
        started.append(self.proc)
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

    def mark(self):
        with self.lock:
            return len(self.msgs)

    def lines(self, since=0):
        with self.lock:
            return [m.get("text", "") for m in self.msgs[since:] if m.get("t") == "line"]

    def said(self, since, text, secs=10):
        return self.wait(lambda e: any(text in m.get("text", "") for m in e.msgs[since:]
                                       if m.get("t") == "line" and m.get("speak")), secs)

    def quit(self):
        try:
            self.send("exit")
        except OSError:
            pass
        try:
            self.proc.wait(10)
        except subprocess.TimeoutExpired:
            stop(self.proc)


def settings_file(path, extra=""):
    with open(path, "w") as f:
        f.write("NotifyCommand = ''\nRememberTransmissionState = false\nMicVolume = 1.0\n"
                "AGCEnabled = false\nNoiseSuppressionEnabled = false\n" + extra)


def toml_text(path):
    try:
        with open(path) as f:
            return f.read()
    except OSError:
        return ""


def main():
    pulse = f"unix:{RUN}/pulse/native"
    assert os.environ.get("PULSE_SERVER") == pulse, "the private sound system is not the one named"
    assert RUN.startswith(T) and os.environ["HOME"].startswith(T), "not private"
    log = open(os.path.join(T, "sound.log"), "a")
    background(["pipewire"], log)
    if not wait_for(lambda: os.path.exists(os.path.join(RUN, "pipewire-0")), 10):
        print("The private PipeWire did not start")
        return 1
    background(["wireplumber", "-p", "policy"], log)
    background(["pipewire-pulse"], log)
    info = wait_for(lambda: sh("pactl", "info"), 15)
    check(f"Server String: {pulse}" in info, "pactl talks to the private PipeWire and no other")
    if f"Server String: {pulse}" not in info:
        print(info)
        return 1
    for name in ("speakers", "carol", "mic_in", "probe"):
        sh("pactl", "load-module", "module-null-sink", f"sink_name={name}", "rate=48000", "channels=2",
           f"sink_properties=device.description={name}")
    sh("pactl", "load-module", "module-remap-source", "master=mic_in.monitor", "source_name=mic",
       "source_properties=device.description=mic")
    check(wait_for(lambda: all(n in sh("pactl", "list", "short", "sinks") for n in ("speakers", "carol", "mic_in"))),
          "null sinks only: speakers, carol, mic_in, probe")
    def defaults():
        # Again until they hold: the sinks may still be coming up.
        if sh("pactl", "get-default-sink").strip() != "speakers":
            sh("pactl", "set-default-sink", "speakers")
        if sh("pactl", "get-default-source").strip() != "mic":
            sh("pactl", "set-default-source", "mic")
        return (sh("pactl", "get-default-sink").strip() == "speakers"
                and sh("pactl", "get-default-source").strip() == "mic")
    check(wait_for(defaults, 20, 0.3), "the made-up microphone and speakers are the defaults")
    cards = sh("pactl", "list", "short", "cards").strip()
    check(cards == "", f"no sound card in the private PipeWire ({cards!r})")

    tonefile = os.path.join(T, "tone.wav")
    write_wav(tonefile, tone(30.0))
    mic = Mic(tonefile)

    server = f"127.0.0.1:{PORT}"
    base = dict(os.environ, ALSOFT_DRIVERS="pulse")
    btoml = os.path.join(T, "b", "barnard.toml")
    ctoml = os.path.join(T, "c", "barnard.toml")
    os.makedirs(os.path.dirname(btoml), exist_ok=True)
    os.makedirs(os.path.dirname(ctoml), exist_ok=True)
    settings_file(btoml)
    # Carol hears on her own speakers (OpenAL's name for the sink).
    settings_file(ctoml, "OutputDevice = 'carol'\n")
    common = ["-insecure", "-certificate", "", "-sound-volume", "0"]
    carol = Engine("c", ["-server", server, "-username", "Carol", "-config", ctoml, "-channel", "Stereo"] + common, base)
    blog = os.path.join(T, "b", "debug.log")
    bob = Engine("b", ["-server", server, "-username", "Bob", "-config", btoml, "-channel", "Stereo",
                       "-log", "debug", "-logfile", blog] + common, base)
    try:
        check(bob.wait(lambda e: e.state.get("connected") and e.state.get("channel") == "Stereo", 30), "Bob is in Stereo")
        check(carol.wait(lambda e: e.state.get("connected") and e.state.get("channel") == "Stereo", 30), "Carol is in Stereo")
        check(bob.state.get("monitor") is False and bob.state.get("mic_test") is False,
              "Monitor my audio and Test my microphone are off at first")
        check("MonitorAudio" not in toml_text(btoml), "and nothing about them is in the settings file")

        mic.start()
        bob.send("toggle")
        check(bob.wait(lambda e: e.state.get("tx")), "Bob talks")
        time.sleep(1.0)
        own, heard = record_both(["speakers.monitor", "carol.monitor"], 2.0, "off")
        check(tone_level(heard) > 0.1, f"Carol hears Bob's tone ({tone_level(heard):.3f})")
        check(rms(own) < 0.003, f"with the monitor off, Bob's speakers are silent (RMS {rms(own):.4f})")

        m = bob.mark()
        bob.send("monitor on")
        check(bob.wait(lambda e: e.state.get("monitor") is True), "monitor on: the state says so")
        check(bob.said(m, "Monitor my audio on"), "it says Monitor my audio on")
        check(bob.said(m, "Headphones are best"), "and, the first time, that headphones are best")
        time.sleep(0.8)
        own, heard = record_both(["speakers.monitor", "carol.monitor"], 2.0, "on")
        lb, lc = tone_level(own), tone_level(heard)
        check(lb > 0.1, f"with the monitor on, Bob hears his tone ({lb:.3f})")
        check(lc > 0 and 0.75 < lb / lc < 1.33, f"at about the level Carol hears him ({lb:.3f} and {lc:.3f})")
        full = lb

        # The monitor is what is sent: Low quality changes both alike.
        bob.send("quality low")
        check(bob.wait(lambda e: (e.state.get("quality") or {}).get("choice") == "low"), "quality low")
        time.sleep(1.0)
        own, heard = record_both(["speakers.monitor", "carol.monitor"], 2.0, "low")
        # How much of what is heard is not the tone: the codec's work.
        def rest(xs):
            t = tone_level(xs)
            return math.sqrt(max(0.0, rms(xs) ** 2 - (t * t) / 2)) / max(t, 1e-9)
        rb, rc = rest(own), rest(heard)
        check(tone_level(own) > 0.1 and abs(rb - rc) < 0.05 + 0.5 * max(rb, rc),
              f"at Low quality Bob's monitor and Carol's sound are alike (not the tone: {rb:.3f} and {rc:.3f})")
        bob.send("quality auto")
        check(bob.wait(lambda e: (e.state.get("quality") or {}).get("choice") == "auto"), "quality auto again")

        # The volume.
        m = bob.mark()
        bob.send("monitorvolume 50")
        check(bob.wait(lambda e: e.state.get("monitor_volume") == 50), "monitorvolume 50")
        check(bob.said(m, "Monitor volume 50 percent"), "it says the monitor volume")
        time.sleep(0.6)
        half = tone_level(record("speakers.monitor", 2.0, "half-bob"))
        check(full > 0 and 0.4 < half / full < 0.6, f"at 50 percent the monitor is half as loud ({half:.3f} of {full:.3f})")
        m = bob.mark()
        bob.send("monitorvolume up")
        check(bob.wait(lambda e: e.state.get("monitor_volume") == 60) and bob.said(m, "Monitor volume 60 percent"),
              "monitorvolume up: 60 percent, and said")
        bob.send("monitorvolume down")
        bob.send("monitorvolume down")
        check(bob.wait(lambda e: e.state.get("monitor_volume") == 40), "monitorvolume down twice: 40 percent")
        bob.send("monitorvolume 0")
        check(bob.wait(lambda e: e.state.get("monitor_volume") == 0), "monitorvolume 0")
        time.sleep(0.6)
        zero = record("speakers.monitor", 1.5, "zero-bob")
        check(rms(zero) < 0.003, f"at 0 percent the monitor is silent (RMS {rms(zero):.4f})")
        bob.send("monitorvolume 50")
        check(bob.wait(lambda e: e.state.get("monitor_volume") == 50), "monitorvolume 50 again")
        time.sleep(0.5)
        text = toml_text(btoml)
        check("MonitorAudio = true" in text and "MonitorVolume = 0.5" in text and "MonitorTipSaidFor = 'default'" in text,
              "kept in ~/.barnard.toml: MonitorAudio, MonitorVolume and the tip said")
        check("NotifyCommand = ''" in text and "AGCEnabled = false" in text, "Barnard's other settings stay")

        # Not talking: nothing from the monitor.
        bob.send("toggle")
        check(bob.wait(lambda e: not e.state.get("tx")), "Bob stops talking")
        time.sleep(0.5)
        quiet = record("speakers.monitor", 1.5, "nottalking-bob")
        check(rms(quiet) < 0.003, f"not talking, the monitor is silent (RMS {rms(quiet):.4f})")

        # The delay, microphone to speakers, at the null sinks.
        delays = {}
        mic.stop()
        bob.send("monitorvolume 100")
        check(bob.wait(lambda e: e.state.get("monitor_volume") == 100), "monitorvolume 100")
        for packet in (10, 20):
            bob.send(f"quality packet {packet}")
            check(bob.wait(lambda e: (e.state.get("quality") or {}).get("packet_ms") == packet), f"{packet} ms packets")
            delays[("pulse", packet)] = measure_delay(bob, f"pulse-{packet}")
        bob.send("quality packet auto")

        # Off.
        bob.send("toggle")
        check(bob.wait(lambda e: e.state.get("tx")), "Bob talks again")
        mic.start()
        m = bob.mark()
        bob.send("monitor off")
        check(bob.wait(lambda e: e.state.get("monitor") is False) and bob.said(m, "Monitor my audio off"),
              "monitor off: it says Monitor my audio off")
        time.sleep(0.5)
        own = record("speakers.monitor", 1.5, "offagain-bob")
        check(rms(own) < 0.003, f"off again: Bob's speakers are silent (RMS {rms(own):.4f})")
        check("MonitorAudio" not in toml_text(btoml), "off is the first value: the file leaves it out")
        m = bob.mark()
        bob.send("monitor")
        check(bob.wait(lambda e: e.state.get("monitor") is True) and bob.said(m, "Monitor my audio on"),
              "monitor (alone) turns it on again")
        time.sleep(0.5)
        check(not any("Headphones" in t for t in bob.lines(m)), "the headphones tip is not said a second time")

        # A file while the monitor is on: heard once, as sent.
        mic.stop()
        filetone = os.path.join(T, "file.wav")
        write_wav(filetone, tone(2.5, 0.25, 500))
        time.sleep(0.5)
        bob.send("toggle")
        check(bob.wait(lambda e: not e.state.get("tx")), "Bob stops talking, for the file")
        bob.send("file " + filetone)
        check(bob.wait(lambda e: e.state.get("file")), "Bob plays a file to the channel")
        time.sleep(0.8)
        own, heard = record_both(["speakers.monitor", "carol.monitor"], 1.2, "file")
        fb, fc = tone_level(own, 500), tone_level(heard, 500)
        check(fb > 0.05 and fc > 0 and 0.7 < fb / fc < 1.4,
              f"the file is heard once, as Carol hears it, not twice ({fb:.3f} and {fc:.3f})")
        check(bob.wait(lambda e: not e.state.get("file"), 15), "the file ends")
        # Playing a file turns talking on (as in Barnard); off again.
        if bob.state.get("tx"):
            bob.send("toggle")

        # Test my microphone, connected and not talking.
        bob.send("monitor off")
        check(bob.wait(lambda e: e.state.get("monitor") is False and not e.state.get("tx")), "monitor off, not talking")
        mic.start()
        m = bob.mark()
        bob.send("mictest on")
        check(bob.wait(lambda e: e.state.get("mic_test") is True), "mictest on: the state says so")
        check(bob.said(m, "Test my microphone on"), "it says Test my microphone on")
        time.sleep(1.0)
        own, heard = record_both(["speakers.monitor", "carol.monitor"], 2.0, "test")
        check(tone_level(own) > 0.1, f"Bob hears his microphone ({tone_level(own):.3f})")
        check(rms(heard) < 0.003, f"and nothing is sent: Carol hears nothing (RMS {rms(heard):.4f})")
        check(not bob.state.get("tx"), "Bob is not talking")
        m = bob.mark()
        bob.send("toggle")
        check(bob.wait(lambda e: e.state.get("tx") and not e.state.get("mic_test")), "talking ends the test")
        check(bob.said(m, "Test my microphone off: you are talking"), "and says so")
        bob.send("toggle")
        bob.wait(lambda e: not e.state.get("tx"))
        mic.stop()
        bob.quit()
        carol.quit()

        # A new engine starts with what was kept.
        bob2 = Engine("b2", ["-server", server, "-username", "Bob", "-config", btoml] + common, base)
        check(bob2.wait(lambda e: e.state.get("connected")) and bob2.state.get("monitor") is False
              and bob2.state.get("monitor_volume") == 100, "a new engine reads the monitor from the file")
        bob2.quit()

        # Test my microphone with no server at all, the PipeWire way out.
        pw = dict(os.environ, ALSOFT_DRIVERS="pipewire")
        mic.start()
        solo = Engine("solo", ["-mic-test", "-config", btoml, "-sound-volume", "0"], pw)
        check(solo.wait(lambda e: e.state.get("mic_test") is True, 20) and not solo.state.get("connected"),
              "-mic-test: testing, not connected")
        check(solo.said(0, "Test my microphone on"), "it says Test my microphone on")
        time.sleep(1.0)
        own = record("speakers.monitor", 2.0, "solo")
        check(tone_level(own) > 0.1, f"with no server, Bob hears his microphone ({tone_level(own):.3f})")
        m = solo.mark()
        solo.send("mictest off")
        check(solo.said(m, "Test my microphone off"), "mictest off: said")
        try:
            code = solo.proc.wait(10)
        except subprocess.TimeoutExpired:
            code = None
        check(code == 0, f"and the engine ends with the test (exit code {code})")
        time.sleep(0.5)
        own = record("speakers.monitor", 1.5, "solo-off")
        check(rms(own) < 0.003, f"and it is silent (RMS {rms(own):.4f})")
        mic.stop()
        solo.quit()
        # No microphone at all: it says so, and ends at once.
        nomic = dict(pw, ALSOFT_DRIVERS="null")
        lone = Engine("lone", ["-mic-test", "-config", btoml, "-sound-volume", "0", "-no-save"], nomic)
        try:
            code = lone.proc.wait(15)
        except subprocess.TimeoutExpired:
            code = None
        check(code == 1 and any("Test my microphone: no microphone was found" in t for t in lone.lines()),
              f"-mic-test without a microphone says so and ends (exit code {code})")

        # The delay with OpenAL's own choice, as on Sona (no driver named,
        # no PULSE_SERVER: it takes PipeWire's own way out).
        own_choice = {k: v for k, v in os.environ.items() if k not in ("PULSE_SERVER", "ALSOFT_DRIVERS")}
        own_choice["ALSOFT_LOGLEVEL"] = "3"
        bob3 = Engine("b3", ["-server", server, "-username", "Bob", "-config", btoml] + common, own_choice)
        if bob3.wait(lambda e: e.state.get("connected"), 30):
            bob3.send("monitor on")
            bob3.wait(lambda e: e.state.get("monitor") is True)
            for packet in (10, 20):
                bob3.send(f"quality packet {packet}")
                bob3.wait(lambda e: (e.state.get("quality") or {}).get("packet_ms") == packet)
                delays[("its own choice", packet)] = measure_delay(bob3, f"own-{packet}")
            bob3.send("quality packet auto")
        else:
            check(False, "Bob connects with OpenAL's own choice of sound system")
        bob3.quit()
        chosen = re.findall(r'Initialized backend "(\w+)"', open(f"{T}/b3/engine.err").read())
        print(f"OpenAL's own choice of sound system here: {chosen}")

        # Smooth: the monitor seldom ran dry while Bob talked.
        dry = [int(x) for x in re.findall(r"monitor: played=\d+ left out=\d+ dry=(\d+)", open(blog).read())]
        played = [int(x) for x in re.findall(r"monitor: played=(\d+)", open(blog).read())]
        check(dry and played and max(played) > 500 and max(dry) <= max(played) // 200,
              f"the monitor played smoothly: {max(played or [0])} packets, ran dry {max(dry or [0])} times")

        print("--- the delay from the microphone to the speakers (Monitor my audio) ---")
        for (way, packet), d in sorted(delays.items()):
            print(f"OpenAL, {way}, {packet} ms packets: " + ("not measured" if d is None else f"{d:.0f} ms"))
    finally:
        mic.stop()
        for p in reversed(started):
            stop(p)
    if fails:
        for name in ("b", "c", "b2", "b3", "solo"):
            path = f"{T}/{name}/engine.err"
            if os.path.exists(path):
                print(f"--- {name}'s errors ---")
                print(open(path).read()[-2000:])
        print(f"{len(fails)} FAILED")
        return 1
    print("ALL PASSED")
    return 0


def measure_delay(engine, name):
    """Bob talks; a tone starts after silence; the microphone (mic_in) and the
    speakers go to one recording, left and right (pw-link, no other delay),
    and the delay is where the tone starts on the right, after the left."""
    burst = os.path.join(T, "burst.wav")
    write_wav(burst, tone(0.6, 0.25, lead=0.8))
    for a, b in (("mic_in:monitor_FL", "probe:playback_FL"), ("speakers:monitor_FL", "probe:playback_FR")):
        subprocess.run(["pw-link", a, b], capture_output=True, timeout=10)
    engine.send("micup")
    engine.wait(lambda e: e.state.get("tx"))
    time.sleep(0.8)
    results = []
    for n in range(3):
        path = os.path.join(T, f"delay-{name}-{n}.wav")
        # pw-record: parecord gets nothing from links made with pw-link.
        rec = subprocess.Popen(["pw-record", "--target", "probe", "-P", "stream.capture.sink=true", "--rate", "48000",
                                "--channels", "2", "--format", "s16", path],
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        started.append(rec)
        time.sleep(0.3)
        play = subprocess.Popen(["paplay", "-d", "mic_in", burst], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        started.append(play)
        play.wait(10)
        time.sleep(0.6)
        rec.terminate()
        rec.wait(5)
        vals, ch = read_wav(path)
        left, right = channel(vals, ch, 0), channel(vals, ch, 1)
        a, b = onset(left), onset(right)
        if a is not None and b is not None and b > a:
            results.append((b - a) * 1000 / RATE)
    engine.send("micdown")
    engine.wait(lambda e: not e.state.get("tx"))
    for a, b in (("mic_in:monitor_FL", "probe:playback_FL"), ("speakers:monitor_FL", "probe:playback_FR")):
        subprocess.run(["pw-link", "-d", a, b], capture_output=True, timeout=10)
    check(len(results) >= 2, f"the delay was measured ({name}: {[round(r) for r in results]} ms)")
    if not results:
        return None
    results.sort()
    return results[len(results) // 2]


if __name__ == "__main__":
    sys.exit(main())
