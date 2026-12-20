#!/usr/bin/env bash
# The event sounds test: plays every event sound (made in Go, no sox)
# through OpenAL's wave backend into a file, and checks it is not silent.
#   tests/private.sh tests/sounds-test.sh linux|wine PATH/TO/barnard-headless[.exe]
set -euo pipefail
mode=$1; client=$(readlink -f "$2")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
private_folders "${BW_TEST_DIR:-/tmp/bwsnd}"
port=1
p=unix; [ "$mode" = wine ] && { wine_prefix; p=wine; }
client_settings "$T/a" Alice $p
printf 'check sounds\nquit\n' > "$T/a/script.txt"
if [ "$mode" = wine ]; then
    SONA_CHAT_CONFIG_DIR=$(winpath "$T/a") ALSOFT_CONF=$(winpath "$T/a/alsoft.conf") \
        wine "$client" -script "$(winpath "$T/a/script.txt")" -log "$(winpath "$T/a/log.txt")" > "$T/a/out.txt" 2>&1
else
    SONA_CHAT_CONFIG_DIR=$T/a ALSOFT_CONF=$T/a/alsoft.conf \
        "$client" -script "$T/a/script.txt" -log "$T/a/log.txt" > "$T/a/out.txt" 2>&1
fi
cat "$T/a/log.txt"
python3 -I "$here/stereo_tool.py" loud "$T/a/played.wav"
