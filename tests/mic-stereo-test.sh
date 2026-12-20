#!/usr/bin/env bash
# The stereo microphone test: Bob talks through a stereo "microphone" whose
# left side carries a 440 Hz tone and whose right side, after it, a 660 Hz
# tone. Alice records what she hears and the test measures the channels.
#
#   tests/private.sh tests/mic-stereo-test.sh linux|wine PATH/TO/barnard-headless[.exe]
#
# The microphone is a private PulseAudio server of the test's own (its own
# socket in the test folder, no sound cards: tests/private.sh hides them),
# with a pipe source fed from the tone files. In wine mode Bob's Windows
# program reaches it through Wine's own PulseAudio driver, so the whole
# Windows capture path (OpenAL Soft, WASAPI, Wine) is used.
set -euo pipefail
mode=$1; client=$(readlink -f "$2")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
private_folders "${BW_TEST_DIR:-/tmp/bwmic}"
python3 -I "$here/stereo_tool.py" make "$T"
start_server
p=unix
if [ "$mode" = wine ]; then
    wine_prefix
    p=wine
    # Bob's Wine may use PulseAudio, which here is only the private server.
    export WINEDLLOVERRIDES="$WINE_BASE_OVERRIDES;winealsa.drv=d;wineoss.drv=d"
    wine reg add 'HKCU\Software\Wine\Drivers' /v Audio /d 'pulse' /f > /dev/null 2>&1
    wine_settle
fi

# The private PulseAudio with the stereo pipe microphone.
pulse=$T/run/pulse.sock
pulseaudio -n --daemonize=no --exit-idle-time=-1 --disable-shm=yes --use-pid-file=no \
    -L "module-native-protocol-unix socket=$pulse auth-anonymous=1" \
    -L "module-pipe-source source_name=stereomic file=$T/mic.fifo format=s16le rate=48000 channels=2" \
    -L "module-null-sink sink_name=nowhere" \
    -L "module-always-sink" > "$T/pulse.log" 2>&1 &
pids+=("$!")
for _ in $(seq 200); do [ -S "$pulse" ] && break; sleep 0.1; done
PULSE_SERVER=unix:$pulse pactl info | grep -q "Server String: unix:$pulse" \
    || { echo "the private PulseAudio is not the one answering"; cat "$T/pulse.log"; exit 1; }
PULSE_SERVER=unix:$pulse pactl set-default-source stereomic
PULSE_SERVER=unix:$pulse pactl set-default-sink nowhere
echo "Private PulseAudio at $pulse, microphone: stereomic"

client_settings "$T/a" Alice $p
client_settings "$T/b" Bob $p
cat > "$T/b/alsoft.conf" <<EOF
[general]
drivers=$( [ "$mode" = wine ] && echo wasapi || echo pulse )
EOF

cat > "$T/a/script.txt" <<EOF
connect Local
join Stereo
record
wait Recording to 15
wait Bob joined Stereo 60
say ready
wait Bob: done 60
record
wait Recording saved 15
quit
EOF
cat > "$T/b/script.txt" <<EOF
connect Local
join Stereo
wait Alice: ready 30
check status
talk on
sleep 12
talk off
sleep 1
say done
sleep 1
quit
EOF

# Feed the microphone: silence until Bob talks, then the tones, as long
# as the pipe is read.
# (The pipe source made the pipe itself.)
[ -p "$T/mic.fifo" ] || { echo "no microphone pipe"; exit 1; }
(
    exec 3> "$T/mic.fifo"
    python3 -I - "$T" <<'PY' >&3
import os, sys, wave, time
t = sys.argv[1]
out = sys.stdout.buffer
CHUNK = 480  # 10 ms of 48 kHz stereo frames
silence = bytes(4 * CHUNK)
start = time.monotonic()
sent = 0
def send(data):
    # At the pace of a real microphone: the pipe source reads as fast as it
    # is fed, and a capture buffer would overflow.
    global sent
    for i in range(0, len(data), 4 * CHUNK):
        try:
            out.write(data[i:i + 4 * CHUNK]); out.flush()
        except BrokenPipeError:
            os._exit(0)  # the microphone was closed: the test is over
        sent += 1
        ahead = start + sent * 0.01 - time.monotonic()
        if ahead > 0:
            time.sleep(ahead)
def wav(name):
    with wave.open(f"{t}/{name}", "rb") as w:
        return w.readframes(w.getnframes())
# silence until Bob talks (his log says so)
while True:
    try:
        if "step talk on" in open(f"{t}/b/log.txt").read():
            break
    except FileNotFoundError:
        pass
    send(silence * 10)
send(silence * 300)
for name in ("left.wav", "right.wav"):
    send(wav(name))
send(silence * 1000)
PY
) &
pids+=("$!")

run() {
    local who=$1 pulse_env=$2
    if [ "$mode" = wine ]; then
        env $pulse_env SONA_CHAT_CONFIG_DIR=$(winpath "$T/$who") ALSOFT_CONF=$(winpath "$T/$who/alsoft.conf") \
            wine "$client" -trust -script "$(winpath "$T/$who/script.txt")" -log "$(winpath "$T/$who/log.txt")" \
            > "$T/$who/out.txt" 2>&1
    else
        env $pulse_env SONA_CHAT_CONFIG_DIR=$T/$who ALSOFT_CONF=$T/$who/alsoft.conf ALSOFT_DRIVERS= \
            "$client" -trust -script "$T/$who/script.txt" -log "$T/$who/log.txt" > "$T/$who/out.txt" 2>&1
    fi
}
ALSOFT_DRIVERS=wave run a "ALSOFT_DRIVERS=wave" & a_pid=$!; pids+=("$a_pid")
sleep 3
if [ "$mode" = wine ]; then
    run b "PULSE_SERVER=unix:$pulse ALSOFT_DRIVERS=wasapi" & b_pid=$!
else
    run b "PULSE_SERVER=unix:$pulse ALSOFT_DRIVERS=pulse" & b_pid=$!
fi
pids+=("$b_pid")
status=0
wait "$b_pid" || status=1
wait "$a_pid" || status=1
echo "--- Bob ---"; cat "$T/b/log.txt"
echo "--- Alice ---"; cat "$T/a/log.txt"
[ $status = 0 ] || exit 1
grep -q "stereo microphone" "$T/b/log.txt" && echo "Bob's microphone was opened in stereo" \
    || { echo "Bob's microphone was not stereo"; status=1; }
python3 -I "$here/stereo_tool.py" measure "$(ls "$T/a/recordings"/*.wav | head -1)" || status=1
exit $status
