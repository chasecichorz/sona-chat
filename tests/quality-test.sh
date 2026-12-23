#!/usr/bin/env bash
# The audio quality test: one sona-chat-engine ("Bob") on a local Mumble
# server with a bandwidth limit, talking with a tone, driven over its control
# link and its command pipe (tests/quality_test.py says what is checked).
#
#   tests/private.sh tests/quality-test.sh PATH/TO/sona-chat-engine
#
# Private like the other tests: its own folders, no display, no D-Bus, no
# network but 127.0.0.1, no sound cards. The microphone is a private
# PulseAudio pipe fed with a tone; what is played goes to a null sink.
#
# Needs: mumble-server, sqlite3, pulseaudio, pactl, python3.
set -euo pipefail
engine=$(readlink -f "${1:?path to sona-chat-engine}")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
private_folders "${BW_TEST_DIR:-/tmp/bwqual}"
unset ALSOFT_DRIVERS
start_server

pulse=$T/run/pulse.sock
pulseaudio -n --daemonize=no --exit-idle-time=-1 --disable-shm=yes --use-pid-file=no \
    -L "module-native-protocol-unix socket=$pulse auth-anonymous=1" \
    -L "module-pipe-source source_name=tonemic file=$T/mic.fifo format=s16le rate=48000 channels=2" \
    -L "module-null-sink sink_name=nowhere" \
    -L "module-always-sink" > "$T/pulse.log" 2>&1 &
pids+=("$!")
for _ in $(seq 200); do [ -S "$pulse" ] && break; sleep 0.1; done
PULSE_SERVER=unix:$pulse pactl info | grep -q "Server String: unix:$pulse" \
    || { echo "the private PulseAudio is not the one answering"; cat "$T/pulse.log"; exit 1; }
PULSE_SERVER=unix:$pulse pactl set-default-source tonemic
PULSE_SERVER=unix:$pulse pactl set-default-sink nowhere

# set_bandwidth BITS: the server again, with this limit (python3 asks for
# it through the file $T/restart).
set_bandwidth() {
    kill "$server_pid"; wait "$server_pid" 2>/dev/null || true
    sed -i '/^bandwidth=/d' "$T/srv/murmur.ini"
    echo "bandwidth=$1" >> "$T/srv/murmur.ini"
    _server_once
}
set_bandwidth 200000

python3 -I "$here/quality_test.py" "$engine" "$T" "$port" "$pulse" &
test_pid=$!
pids+=("$test_pid")
# The test writes a limit to $T/restart when it wants the server again.
while kill -0 "$test_pid" 2>/dev/null; do
    if [ -s "$T/restart" ]; then
        bits=$(cat "$T/restart"); rm -f "$T/restart"
        echo "Mumble server again, bandwidth=$bits"
        set_bandwidth "$bits"
        touch "$T/restarted"
    fi
    sleep 0.2
done
wait "$test_pid"
