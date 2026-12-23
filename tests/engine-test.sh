#!/usr/bin/env bash
# The Linux engine test: two sona-chat-engines, driven over their control
# links as Sona's Linux window drives them (tests/engine_test.py says what is
# checked), on a local Mumble server.
#
#   tests/private.sh tests/engine-test.sh PATH/TO/sona-chat-engine
#
# Private like the other tests: its own folders, no display, no D-Bus, no
# network but 127.0.0.1, no sound cards. The sound goes through a private
# PulseAudio server of the test's own (its socket in the test folder): Bob's
# microphone is a pipe fed with a tone, and what is played goes to a null
# sink, so nothing is heard.
#
# Needs: mumble-server, sqlite3, pulseaudio, pactl, openssl, python3.
set -euo pipefail
engine=$(readlink -f "${1:?path to sona-chat-engine}")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
private_folders "${BW_TEST_DIR:-/tmp/bweng}"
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

# SuperUser's password, for Alice.
kill "$server_pid"; wait "$server_pid" 2>/dev/null || true
mumble-server -ini "$T/srv/murmur.ini" -supw secretword > "$T/srv/supw.log" 2>&1 || true
_server_once

python3 -I "$here/engine_test.py" "$engine" "$T" "$port" "$pulse"
