# Shared parts of Sona Chat's tests. Sourced by the test scripts, which run
# inside tests/private.sh (no network but loopback, no sound cards).

# private_folders DIR: fresh folders, and the environment pointed at them.
private_folders() {
    T=$1
    rm -rf "$T"
    mkdir -p "$T/run" "$T/home" "$T/srv"
    chmod 700 "$T/run"
    export HOME=$T/home XDG_RUNTIME_DIR=$T/run XDG_CONFIG_HOME=$T/home/.config
    export PULSE_SERVER=unix:/nonexistent
    export DBUS_SESSION_BUS_ADDRESS=unix:path=$T/run/no-session-bus
    export DBUS_SYSTEM_BUS_ADDRESS=unix:path=$T/run/no-system-bus
    export ALSOFT_DRIVERS=wave
    unset DISPLAY WAYLAND_DISPLAY || true
    pids=()
    trap cleanup EXIT
}

cleanup() {
    for p in "${pids[@]}"; do
        kill "$p" 2>/dev/null || true
    done
    if [ -n "${WINEPREFIX:-}" ] && [ -d "${WINEPREFIX:-/nonexistent}" ]; then
        wineserver -k 2>/dev/null || true
    fi
}

# start_server: a Mumble server on 127.0.0.1 with a channel "Stereo".
start_server() {
    port=$((40000 + RANDOM % 20000))
    cat > "$T/srv/murmur.ini" <<EOI
database=$T/srv/murmur.sqlite
host=127.0.0.1
port=$port
logfile=$T/srv/murmur.log
welcometext="Sona Chat test server"
users=10
registerName=
ice=
bonjour=false
zeroconf=false
EOI
    _server_once
    kill "$server_pid"; wait "$server_pid" 2>/dev/null || true
    sqlite3 "$T/srv/murmur.sqlite" \
      "INSERT INTO channels (server_id, channel_id, parent_id, name, inheritacl) VALUES (1, 1, 0, 'Stereo', 1);"
    _server_once
    echo "Mumble server on 127.0.0.1:$port"
}

_server_once() {
    : > "$T/srv/stdout.log"
    mumble-server -fg -ini "$T/srv/murmur.ini" > "$T/srv/stdout.log" 2>&1 &
    server_pid=$!
    pids+=("$server_pid")
    for _ in $(seq 100); do
        grep -q "Server listening on 127.0.0.1:$port" "$T/srv/stdout.log" 2>/dev/null && return 0
        sleep 0.1
    done
    echo "the Mumble server did not start"; cat "$T/srv/stdout.log"; exit 1
}

winpath() { printf 'Z:%s' "${1//\//\\}"; }

WINE_BASE_OVERRIDES="mscoree=;mshtml=;plugplay.exe=d;winemenubuilder.exe=d"

# wine_prefix: a Wine prefix of its own with no sound driver at all, and
# without the Mono and Gecko installers. Wine's plug and play service
# (plugplay.exe) crashed at start in most runs inside tests/private.sh (its
# /dev has no devices), and wineboot stopped half way with it, so it is
# turned off; nothing here needs it. The prefix is still checked (Windows' sound device list,
# MMDeviceEnumerator, must be registered) and made again, up to 3 times.
wine_prefix() {
    export WINEPREFIX=$T/wine WINEDEBUG=-all
    export WINEDLLOVERRIDES="$WINE_BASE_OVERRIDES;winealsa.drv=d;wineoss.drv=d;winepulse.drv=d"
    local try
    for try in 1 2 3; do
        echo "Making a private Wine prefix in $WINEPREFIX (try $try)"
        rm -rf "$WINEPREFIX"
        timeout 180 wineboot -i > "$T/wineboot.log" 2>&1 || true
        wine_settle
        if grep -qi 'bcde0395-e52f-467c-8e3d-c4579291692e' "$WINEPREFIX/system.reg" 2>/dev/null; then
            wine reg add 'HKCU\Software\Wine\Drivers' /v Audio /d '' /f >> "$T/wineboot.log" 2>&1
            wine_settle
            return 0
        fi
        tail -3 "$T/wineboot.log"
    done
    echo "Wine could not make a prefix"; exit 1
}

# wine_settle: wait for this prefix's Wine to finish its work. If it is
# still busy after two minutes, this prefix's server (only this one:
# WINEPREFIX is set) is told to stop; it saves the registry as it goes.
wine_settle() {
    timeout 120 wineserver -w 2>/dev/null && return 0
    wineserver -k 2>/dev/null || true
    timeout 30 wineserver -w 2>/dev/null || true
}

# client_settings DIR NAME: a settings file and an OpenAL file for one client.
client_settings() {
    local dir=$1 name=$2 path=${3:-unix}
    mkdir -p "$dir"
    local rec=$dir/recordings played=$dir/played.wav
    if [ "$path" = wine ]; then rec=$(winpath "$rec"); played=$(winpath "$played"); fi
    cat > "$dir/sona-chat.toml" <<EOI
Username = '$name'
SavedServers = [{Name = 'Local', Host = '127.0.0.1', Port = $port}]
EventSounds = false
SpeakEvents = true
RememberTransmissionState = false
TransmissionActive = false
RecordingFormat = 'wav'
RecordingDirectory = '$rec'
EOI
    cat > "$dir/alsoft.conf" <<EOI
[general]
drivers=wave
channels=stereo
sample-type=int16
frequency=48000

[wave]
file=$played
EOI
}
