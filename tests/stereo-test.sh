#!/usr/bin/env bash
# The stereo test: two Sona Chat clients (Barnard's own core) through a local Mumble server.
#
#   tests/stereo-test.sh linux PATH/TO/barnard-headless
#   tests/stereo-test.sh wine  PATH/TO/barnard-headless.exe
#
# Alice (the listener) records what she hears. Bob plays a file with a
# 440 Hz tone on the left only, then one with a 660 Hz tone on the right
# only, through Barnard's stereo Opus encoder. Then the test measures
# Alice's recording and what her OpenAL actually played: the left channel
# must have the 440 Hz tone and hardly any 660 Hz, the right channel the
# reverse. Chat and private messages are checked on the way.
#
# Everything is private: its own folders, no display, no D-Bus, no sound
# server. OpenAL Soft uses its "wave" backend, which writes the sound to a
# file instead of a sound card, so nothing is heard. The Mumble server
# listens on 127.0.0.1 only. Only processes started here are stopped.
set -euo pipefail

mode=${1:?linux or wine}
client=$(readlink -f "${2:?path to barnard-headless}")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
private_folders "${BW_TEST_DIR:-/tmp/bwst}"
mkdir -p "$T/a" "$T/b"

python3 -I "$here/stereo_tool.py" make "$T"
start_server
p=unix
if [ "$mode" = wine ]; then
    wine_prefix
    p=wine
else
    winpath() { printf '%s' "$1"; }
fi
client_settings "$T/a" Alice $p
client_settings "$T/b" Bob $p
# Nothing to read the events out loud in this test.
sed -i 's/^SpeakEvents = true/SpeakEvents = false/' "$T/a/sona-chat.toml" "$T/b/sona-chat.toml"

cat > "$T/a/script.txt" <<EOF
connect Local
join Stereo
record
wait Recording to 15
wait Bob joined Stereo 60
say ready
wait Private message from Bob: is it stereo? 30
pm Bob yes
wait Bob: done 60
record
wait Recording saved 15
quit
EOF
cat > "$T/b/script.txt" <<EOF
connect Local
join Stereo
wait Alice: ready 30
pm Alice is it stereo?
wait Private message from Alice: yes 20
play $(winpath "$T/left.wav")
wait The file has finished playing 20
sleep 0.5
play $(winpath "$T/right.wav")
wait The file has finished playing 20
sleep 1
say done
sleep 1
quit
EOF

run_client() {
    local who=$1
    if [ "$mode" = wine ]; then
        SONA_CHAT_CONFIG_DIR=$(winpath "$T/$who") ALSOFT_CONF=$(winpath "$T/$who/alsoft.conf") \
            wine "$client" -trust -script "$(winpath "$T/$who/script.txt")" -log "$(winpath "$T/$who/log.txt")" \
            > "$T/$who/stdout.txt" 2>&1
    else
        SONA_CHAT_CONFIG_DIR=$T/$who ALSOFT_CONF=$T/$who/alsoft.conf \
            "$client" -trust -script "$T/$who/script.txt" -log "$T/$who/log.txt" \
            > "$T/$who/stdout.txt" 2>&1
    fi
}

run_client a & a_pid=$!; pids+=("$a_pid")
sleep 3
run_client b & b_pid=$!; pids+=("$b_pid")
status=0
wait "$b_pid" || { echo "Bob's script failed"; status=1; }
wait "$a_pid" || { echo "Alice's script failed"; status=1; }

for who in a b; do
    echo "--- $who log ---"; cat "$T/$who/log.txt" || true
done
[ $status = 0 ] || { cat "$T/a/stdout.txt" "$T/b/stdout.txt"; exit 1; }

recording=$(ls "$T/a/recordings"/*.wav | head -1)
echo "--- Alice's recording (what the client decoded) ---"
python3 -I "$here/stereo_tool.py" measure "$recording" || status=1
echo "--- what Alice's OpenAL played (wave backend) ---"
python3 -I "$here/stereo_tool.py" measure "$T/a/played.wav" || status=1
echo "--- settings file written ---"
cat "$T/a/sona-chat.toml" | head -5
[ -s "$T/a/sona-chat-certificate.pem" ] && echo "certificate made: $(grep -c 'BEGIN' "$T/a/sona-chat-certificate.pem") PEM blocks"
exit $status
