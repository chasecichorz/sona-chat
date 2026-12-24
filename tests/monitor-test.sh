#!/usr/bin/env bash
# The Monitor my audio and Test my microphone test: sona-chat-engine ("Bob")
# talks on a local Mumble server with a tone for a microphone, and what he
# hears himself is measured, in a private PipeWire with null sinks only.
# A second engine ("Carol") is in the same channel and hears Bob as the
# others do. tests/monitor_test.py says what is checked.
#
#   tests/private.sh tests/monitor-test.sh PATH/TO/sona-chat-engine
#
# Private like the other tests: its own folders, no display, no network but
# 127.0.0.1, no sound cards (/dev/snd is empty here, and the test stops if it
# is not). Its own D-Bus session, and its own PipeWire, WirePlumber (the
# policy only, which opens no sound card) and pipewire-pulse, with the
# programs' own settings, not this computer's. The microphone is a null sink
# the test plays a tone into; the speakers are null sinks too. Nothing is
# heard, and the person's own sound is never touched.
#
# Needs: mumble-server, sqlite3, pipewire, pipewire-pulse, wireplumber,
# pactl, paplay, parecord, pw-link, pw-record, dbus-run-session, python3.
set -euo pipefail
engine=$(readlink -f "${1:?path to sona-chat-engine}")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
private_folders "${BW_TEST_DIR:-/tmp/bwmon}"
unset ALSOFT_DRIVERS
start_server

if [ -d /dev/snd ] && [ -n "$(ls -A /dev/snd 2>/dev/null)" ]; then
    echo "Sound cards can be seen here; this test runs only inside tests/private.sh"; exit 1
fi
for t in pipewire pipewire-pulse wireplumber pactl paplay parecord pw-link pw-record dbus-run-session python3; do
    command -v "$t" > /dev/null || { echo "missing tool: $t"; exit 1; }
done
mkdir -p "$T/state" "$T/data"
pw=$(readlink -f "$(command -v pipewire)")
wp=$(readlink -f "$(command -v wireplumber)")
dbus=$(readlink -f "$(command -v dbus-run-session)")
export PIPEWIRE_RUNTIME_DIR=$T/run PULSE_RUNTIME_PATH=$T/run/pulse
export PULSE_SERVER=unix:$T/run/pulse/native
export PIPEWIRE_CONFIG_DIR=$(dirname "$(dirname "$pw")")/share/pipewire
export WIREPLUMBER_CONFIG_DIR=$(dirname "$(dirname "$wp")")/share/wireplumber
export XDG_STATE_HOME=$T/state XDG_DATA_HOME=$T/data
unset PIPEWIRE_REMOTE DBUS_SESSION_BUS_ADDRESS || true
conf=$(dirname "$(dirname "$dbus")")/share/dbus-1/session.conf
status=0
dbus-run-session --config-file="$conf" -- python3 -I "$here/monitor_test.py" "$engine" "$T" "$port" || status=$?
exit $status
