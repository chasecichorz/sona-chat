#!/usr/bin/env bash
# The admin test: channel passwords, channel information, and roles and
# permissions, with the window's own code (core/admin.go), through a local
# Mumble server.
#
#   tests/admin-test.sh linux PATH/TO/barnard-headless
#   tests/admin-test.sh wine  PATH/TO/barnard-headless.exe
#
# SuperUser puts a password on the channel Stereo. Tester goes there, is
# refused and asked for the password, gives a wrong one (asked again, not
# kept), then the right one (let in, and saved in the settings). SuperUser
# registers Tester, makes them a server administrator, lists the
# administrators, denies them speaking in Stereo, reads that back, leaves
# it to the channel again, takes the administrator away and the password.
# Steps are a second and a half apart, as a person's would be: Mumble
# servers drop messages that come faster than a few a second.
#
# Private like the other tests: its own folders, no display, no D-Bus, no
# sound server; the server listens on 127.0.0.1. Run it inside
# tests/private.sh (run-all.sh does).
set -euo pipefail

mode=${1:?linux or wine}
client=$(readlink -f "${2:?path to barnard-headless}")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
private_folders "${BW_TEST_DIR:-/tmp/bwad}"
mkdir -p "$T/a" "$T/b"

start_server
# SuperUser's password, then the server again.
kill "$server_pid"; wait "$server_pid" 2>/dev/null || true
mumble-server -ini "$T/srv/murmur.ini" -supw secretword > "$T/srv/supw.log" 2>&1 || true
_server_once
p=unix
if [ "$mode" = wine ]; then
    wine_prefix
    p=wine
else
    winpath() { printf '%s' "$1"; }
fi
client_settings "$T/a" SuperUser $p
client_settings "$T/b" Tester $p
sed -i "s/^SavedServers = .*/SavedServers = [{Name = 'Local', Host = '127.0.0.1', Port = $port, Password = 'secretword'}]/" "$T/a/sona-chat.toml"
sed -i 's/^SpeakEvents = true/SpeakEvents = false/' "$T/a/sona-chat.toml" "$T/b/sona-chat.toml"

cat > "$T/a/script.txt" <<EOF
connect Local
wait Tester 60
sleep 1.5
admin password Stereo opensesame
wait Channel password set for Stereo 15
pm Tester password-set
wait Private message from Tester: inside 60
sleep 1.5
admin register Tester
sleep 2
sleep 1.5
admin server-admin Tester on
wait Tester is now a server administrator 15
sleep 1.5
admin list-admins
wait Server administrators (1): Tester 15
sleep 1.5
admin deny Tester 1
wait Tester may no longer speak in Stereo 15
sleep 1.5
admin roles Tester
wait may not speak 15
sleep 1.5
admin default Tester 1
wait usual rules decide who may speak in Stereo 15
sleep 1.5
admin server-admin Tester off
wait Tester is no longer a server administrator 15
sleep 1.5
admin remove-password Stereo
wait Channel password removed for Stereo 15
sleep 1.5
pm Tester done
sleep 1
quit
EOF
cat > "$T/b/script.txt" <<EOF
connect Local
wait Private message from SuperUser: password-set 60
admin answer wrong-word
admin answer opensesame
join Stereo
wait password question for Stereo 15
wait password question: wrong, asked again for Stereo 15
wait The password is saved 15
admin info Stereo
wait Channel Stereo; 1 person 10
pm SuperUser inside
wait Private message from SuperUser: done 90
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
wait "$b_pid" || { echo "Tester's script failed"; status=1; }
wait "$a_pid" || { echo "SuperUser's script failed"; status=1; }
for who in a b; do
    echo "--- $who log ---"; cat "$T/$who/log.txt" || true
done
[ $status = 0 ] || { cat "$T/a/stdout.txt" "$T/b/stdout.txt"; exit 1; }

echo "--- Tester's saved channel passwords ---"
if grep -q "opensesame" "$T/b/sona-chat.toml" && ! grep -q "wrong-word" "$T/b/sona-chat.toml"; then
    echo "ok: the right password is kept, the wrong one is not"
else
    echo "FAIL: the settings file has the wrong passwords"; grep -n "Tokens" -A3 "$T/b/sona-chat.toml" || true
    status=1
fi
# (The script's own steps name it; what the program wrote must not.)
if grep -v " step " "$T/a/log.txt" "$T/b/log.txt" | grep -q "opensesame"; then
    echo "FAIL: a password was written in the history"; status=1
else
    echo "ok: no password in either history"
fi
[ $status = 0 ] && echo "ALL PASSED"
exit $status
