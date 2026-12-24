#!/usr/bin/env bash
# The window test: SonaChat.exe under Wine, on a hidden display of its own.
#
#   tests/private.sh tests/window-test.sh PATH/TO/SonaChat.exe PATH/TO/barnard-headless
#
# SonaChat.exe ("Alice") runs a script that drives its own window: it checks
# that every control has a name, connects from the server list, joins a
# channel from the tree, sends and receives chat and private messages. A
# headless client ("Bob", the same core on Linux) answers. Then real key
# presses are typed into the window on the hidden display (xdotool, only on
# that display): Ctrl+T to talk, F1 and Escape, Ctrl+1 and M to mute
# yourself, Ctrl+Alt+T (the talk key from any program), Ctrl+4 and typing
# a message with an M in it, Enter to send; Audio, Audio quality, Down to
# Medium and Enter. The quality is also set by the script (High, mono), and
# the status must say it. Monitor my audio: F8 turns it on (said, with the
# headphones tip), Alt+Shift+Down makes it quieter, Shift+F8 tries Test my
# microphone (there is no microphone here, which it says), Alt+O (the check
# box under the message box) turns it off, Alt+U and Up move the monitor
# volume slider; sona-chat.toml keeps it.
# Then Bob plays a left-only and a right-only file and SonaChat.exe records
# what it hears, which must still be stereo. Last, SonaChat.exe starts once
# with no settings at all, and must write Sona's first settings to the
# private %APPDATA%\Sona Chat.
#
# Needs: wine, Xvfb, xdotool, xprop, mumble-server, sqlite3, python3.
set -euo pipefail
exe=$(readlink -f "${1:?path to SonaChat.exe}")
bob=$(readlink -f "${2:?path to barnard-headless}")
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"

private_folders "${BW_TEST_DIR:-/tmp/bwwin}"
python3 -I "$here/stereo_tool.py" make "$T"
start_server
wine_prefix

# The hidden display.
disp=${SC_DISPLAY:-:$((70 + RANDOM % 20))}
while [ -e "/tmp/.X${disp#:}-lock" ]; do disp=:$((${disp#:} + 1)); done
Xvfb "$disp" -screen 0 1280x800x24 -nolisten tcp > "$T/xvfb.log" 2>&1 &
pids+=("$!")
export DISPLAY=$disp
for _ in $(seq 50); do xprop -root > /dev/null 2>&1 && break; sleep 0.1; done
xprop -root > /dev/null || { echo "no display"; exit 1; }
echo "Hidden display $DISPLAY"

client_settings "$T/a" Alice wine
client_settings "$T/b" Bob

cat > "$T/a/script.txt" <<EOF
check names
check settings-file
connect Local
join Stereo
check tree
wait Bob joined Stereo 60
say hello from the window
wait Bob: hello back 30
wait Private message from Bob: a secret 30
pm Bob got it
check quality high
wait Audio quality: High, 96 kilobits, stereo 10
check quality mono
wait Audio quality: High, 64 kilobits, mono 10
check speech
check status
# Now the outside types real keys into the window.
wait Bob: keys arrived 90
record
wait Recording to 15
say ready for stereo
wait Bob: done 60
record
wait Recording saved 15
quit
EOF
cat > "$T/b/script.txt" <<EOF
connect Local
join Stereo
wait Alice: hello from the window 60
say hello back
pm Alice a secret
wait Private message from Alice: got it 30
wait Alice: my message, typed with real keys 90
say keys arrived
wait Alice: ready for stereo 30
play $T/left.wav
wait The file has finished playing 20
sleep 0.5
play $T/right.wav
wait The file has finished playing 20
sleep 1
say done
sleep 2
quit
EOF

WINEDEBUG=err+all SONA_CHAT_CONFIG_DIR=$(winpath "$T/a") ALSOFT_CONF=$(winpath "$T/a/alsoft.conf") \
    wine "$exe" -trust -script "$(winpath "$T/a/script.txt")" -log "$(winpath "$T/a/log.txt")" \
    > "$T/a/stdout.txt" 2>&1 &
a_pid=$!; pids+=("$a_pid")
sleep 4
SONA_CHAT_CONFIG_DIR=$T/b ALSOFT_CONF=$T/b/alsoft.conf \
    "$bob" -trust -script "$T/b/script.txt" -log "$T/b/log.txt" > "$T/b/stdout.txt" 2>&1 &
b_pid=$!; pids+=("$b_pid")

# Wait for the script to reach the keyboard part.
for _ in $(seq 120); do
    grep -q "step check status" "$T/a/log.txt" 2>/dev/null && break
    sleep 0.5
done
sleep 1
win=$(xdotool search --onlyvisible --name '^Sona Chat' | tail -1 || true)
if [ -z "$win" ]; then
    echo "The window was not found on the hidden display"
    echo "--- SonaChat.exe's log ---"; { grep -v "Name check" "$T/a/log.txt" || true; } | tail -30
    echo "--- the windows on the display ---"
    for w in $(xdotool search --name '.' 2>/dev/null); do echo "$w $(xdotool getwindowname "$w" 2>/dev/null)"; done | tail -20
    import -window root "$T/no-window.png" 2>/dev/null || true
    echo "--- Wine's errors ---"; { grep -v MESA "$T/a/stdout.txt" || true; } | tail -30
    echo "--- where SonaChat.exe's threads are (winedbg) ---"
    timeout 60 winedbg --command "bt all" 2>&1 | grep -v "^fixme" | head -120 || true
    echo "--- Wine's processes ---"; timeout 60 winedbg --command "info process" 2>&1 | tail -15 || true
    exit 1
fi
echo "Window $win: $(xdotool getwindowname "$win")"
import -window root "$T/window.png" 2>/dev/null || true
# Real key presses (XTEST) go to the focused window of the hidden display.
xdotool windowfocus "$win" 2>/dev/null || true
sleep 0.5
echo "Focused window: $(xdotool getwindowfocus getwindowname 2>/dev/null || true)"
# No program of the real screen reader may be in this test's Wine.
timeout 60 winedbg --command "info process" > "$T/wine-processes.txt" 2>&1 || true
if grep -qi "linda" "$T/wine-processes.txt"; then
    echo "Linda's Wine bridge joined the test's Wine: the test is not private"; cat "$T/wine-processes.txt"; exit 1
fi
echo "No Linda program in the test's Wine ($(grep -c "'" "$T/wine-processes.txt") Wine programs)"
xdotool key ctrl+t       # talk: there is no microphone here
sleep 1
xdotool key F1           # the keys help opens
sleep 1.5
help=""
if xdotool search --onlyvisible --name '^Keys and help$' > /dev/null 2>&1; then help="Keys and help"; fi
echo "After F1 the open window is: ${help:-none}"
import -window root "$T/help.png" 2>/dev/null || true
xdotool key Escape       # and Escape closes it
sleep 1
if xdotool search --onlyvisible --name '^Keys and help$' > /dev/null 2>&1; then
    echo "Escape did not close the help"; help=""
fi
xdotool key ctrl+1       # to the server list
sleep 0.5
xdotool key m            # M outside a text box: mute yourself
sleep 1
xdotool key ctrl+alt+t   # the talk key from any program (RegisterHotKey)
sleep 1
xdotool key alt+a        # the Audio menu,
sleep 1
xdotool key u            # Audio quality: the settings, on the quality
sleep 2
qdialog=""
if xdotool search --onlyvisible --name '^Settings: audio quality$' > /dev/null 2>&1; then qdialog=yes; fi
echo "After Audio, Audio quality the open window is: ${qdialog:+Settings: audio quality}"
import -window root "$T/quality.png" 2>/dev/null || true
xdotool key Down         # from High to Medium
sleep 0.5
xdotool key Return       # OK
sleep 2
xdotool key F8           # Monitor my audio on
sleep 1
xdotool key alt+shift+Down  # the monitor quieter: 90 percent
sleep 1
xdotool key shift+F8     # Test my microphone: no microphone here
sleep 1.5
xdotool key alt+o        # the Monitor my audio check box: off
sleep 1
xdotool key alt+u        # to the Monitor volume slider,
sleep 0.5
xdotool key Up           # and up: 100 percent
sleep 1
xdotool key ctrl+4       # to the message box
sleep 0.5
xdotool type --delay 30 "my message, typed with real keys"
xdotool key Return
sleep 1

status=0
wait "$b_pid" || { echo "Bob's script failed"; status=1; }
for _ in $(seq 40); do kill -0 "$a_pid" 2>/dev/null || break; sleep 0.5; done
echo "--- SonaChat.exe (Alice) log ---"; cat "$T/a/log.txt" || true
echo "--- Bob log ---"; cat "$T/b/log.txt" || true
grep -q "^.* line PASSED" "$T/a/log.txt" || { echo "SonaChat.exe's script did not pass"; status=1; }
grep -q "Could not start talking: no microphone was found" "$T/a/log.txt" \
    && echo "Ctrl+T reached Sona Chat (no microphone in the test, as expected)" \
    || { echo "Ctrl+T did not reach Sona Chat"; status=1; }
[ "$help" = "Keys and help" ] && echo "F1 opened Keys and help" || { echo "F1 did not open the help"; status=1; }
grep -q "has no name" "$T/a/log.txt" && status=1
grep -q "You muted yourself" "$T/a/log.txt" && echo "M on the server list muted Alice" \
    || { echo "M on the server list did not mute"; status=1; }
grep -q "You cannot talk while you are muted" "$T/a/log.txt" && echo "Ctrl+Alt+T, the talk key, reached Sona Chat" \
    || { echo "Ctrl+Alt+T, the talk key, did not reach Sona Chat"; status=1; }
grep -q "Status: .*Audio quality: High, 64 kilobits, mono" "$T/a/log.txt" && echo "The status says the audio quality" \
    || { echo "The status does not say the audio quality"; status=1; }
[ -n "$qdialog" ] && echo "Audio, Audio quality opened the settings on the quality" \
    || { echo "Audio, Audio quality did not open the settings"; status=1; }
grep -q "Audio quality: Medium, 48 kilobits, mono, 10 millisecond packets. Used now" "$T/a/log.txt" \
    && echo "Medium chosen in the dialog with real keys is used at once" \
    || { echo "Medium chosen in the dialog was not used"; status=1; }
grep -q "^AudioQuality = 'medium'" "$T/a/sona-chat.toml" && grep -q "^SendMono = true" "$T/a/sona-chat.toml" \
    && echo "The quality is saved in sona-chat.toml" || { echo "The quality was not saved"; status=1; }
grep -q "Monitor my audio on. Headphones are best" "$T/a/log.txt" \
    && echo "F8 turned Monitor my audio on, and said that headphones are best" \
    || { echo "F8 did not turn Monitor my audio on"; status=1; }
grep -q "Monitor volume 90 percent" "$T/a/log.txt" && echo "Alt+Shift+Down made the monitor quieter" \
    || { echo "Alt+Shift+Down did not reach the monitor volume"; status=1; }
grep -q "Test my microphone: no microphone was found" "$T/a/log.txt" \
    && echo "Shift+F8 reached Test my microphone (no microphone in the test, as expected)" \
    || { echo "Shift+F8 did not reach Test my microphone"; status=1; }
grep -q "Monitor my audio off" "$T/a/log.txt" && echo "Alt+O, the Monitor my audio check box, turned it off" \
    || { echo "the Monitor my audio check box did not turn it off"; status=1; }
grep -q "^MonitorAudio = false" "$T/a/sona-chat.toml" && grep -q "^MonitorVolume = 1.0" "$T/a/sona-chat.toml" \
    && grep -q "^MonitorTipSaidFor = 'default'" "$T/a/sona-chat.toml" \
    && echo "The monitor volume slider moved to 100 percent with Up, and sona-chat.toml keeps the monitor" \
    || { echo "The monitor was not kept as chosen in sona-chat.toml"; status=1; }
grep -q 'Name check: main window: msctls_trackbar32 1015 is "Monitor volume"' "$T/a/log.txt" \
    && grep -q 'Name check: main window: Button 1012 is "Monitor my audio"' "$T/a/log.txt" \
    && echo "The check box and the slider have their names" || { echo "The monitor controls have no clear names"; status=1; }
echo "--- what SonaChat.exe recorded ---"
python3 -I "$here/stereo_tool.py" measure "$(ls "$T/a/recordings"/*.wav | head -1)" || status=1
echo "--- what SonaChat.exe's OpenAL played (wave backend) ---"
python3 -I "$here/stereo_tool.py" measure "$T/a/played.wav" || status=1
echo "--- settings file SonaChat.exe wrote ---"
cat "$T/a/sona-chat.toml"

# A first start, as a new user: no settings folder given, so SonaChat.exe
# uses %APPDATA% of the private Wine prefix. It does not connect.
printf 'check settings-file\nquit\n' > "$T/first.txt"
ALSOFT_CONF=$(winpath "$T/a/alsoft.conf") timeout 120 wine "$exe" -script "$(winpath "$T/first.txt")" \
    -log "$(winpath "$T/first-log.txt")" > "$T/first-out.txt" 2>&1 || true
cat "$T/first-log.txt" || true
first=$(ls "$WINEPREFIX"/drive_c/users/*/AppData/Roaming/"Sona Chat"/sona-chat.toml 2>/dev/null | head -1)
if [ -n "$first" ] && grep -q "Host = 'sonalinux.com'" "$first" && grep -q "Name = 'Sona'" "$first" \
    && grep -q "^Username = '.\+'" "$first"; then
    echo "First start wrote %APPDATA%\\Sona Chat\\sona-chat.toml with the Sona server and the account name"
else
    echo "First start did not write the expected settings in %APPDATA%"; status=1
fi
exit $status
