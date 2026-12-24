#!/usr/bin/env bash
# Builds Sona Chat and runs every test, each in the private world of
# tests/private.sh (no network but loopback, no sound cards, no display but
# its own hidden Xvfb, no D-Bus, Wine in a prefix of its own).
#
#   tests/run-all.sh            all tests
#   tests/run-all.sh window     only the tests whose name has "window"
#
# Results and build links go to /tmp/sona-chat-tests (SC_TEST_OUT to change);
# the tests' own folders are in /tmp/sona-chat-tests/private/tmp.
# Nothing is played on the speakers: OpenAL Soft writes wave files, and the
# monitor test uses a private PipeWire with null sinks only.
# SC_DISPLAY=:NN gives the window test that hidden display number.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
out=${SC_TEST_OUT:-/tmp/sona-chat-tests}
only=${1:-}
mkdir -p "$out"
cd "$repo"

echo "Building (Linux shared code, SonaChat.exe, test tools)"
env -u DISPLAY -u WAYLAND_DISPLAY nix build -o "$out/linux" .#barnard-linux || exit 1
env -u DISPLAY -u WAYLAND_DISPLAY nix build -o "$out/win" .#sona-chat || exit 1
# Result links keep the tools from being cleaned away while the tests run.
tools=(murmur sqlite xdotool xprop pulseaudio pipewire wireplumber dbus imagemagick bubblewrap openssl wineWow64Packages.unstable)
path=""
for t in "${tools[@]}"; do
    env -u DISPLAY -u WAYLAND_DISPLAY nix build --inputs-from . -o "$out/tool-$t" "nixpkgs#$t" || exit 1
    for link in "$out/tool-$t"*; do
        [ -d "$link/bin" ] && path="$path:$(readlink -f "$link")/bin"
    done
done
export PATH="${path#:}:$PATH"
for t in mumble-server sqlite3 xdotool xprop pulseaudio pipewire wireplumber pw-link pw-record dbus-run-session import bwrap wine wineserver; do
    command -v "$t" > /dev/null || { echo "missing tool: $t"; exit 1; }
done

# Store paths: the tests' own /tmp is private (tests/private.sh).
linux=$(readlink -f "$out/linux")/bin/barnard-headless
engine=$(readlink -f "$out/linux")/bin/sona-chat-engine
winclient=$(readlink -f "$out/win")/test/barnard-headless.exe
exe="$(readlink -f "$out/win")/Sona Chat/SonaChat.exe"

results=()
run() {
    local name=$1; shift
    if [ -n "$only" ] && [[ "$name" != *"$only"* ]]; then return; fi
    echo "=== $name"
    if timeout 1200 "$here/private.sh" env ${SC_DISPLAY:+SC_DISPLAY=$SC_DISPLAY} "$@" > "$out/$name.log" 2>&1; then
        results+=("PASSED  $name"); echo "passed"
    else
        results+=("FAILED  $name (see $out/$name.log)"); echo "FAILED"; tail -20 "$out/$name.log"
    fi
}

if [ -z "$only" ] || [[ "go-tests" == *"$only"* ]]; then
    echo "=== go-tests"
    if env -u DISPLAY -u WAYLAND_DISPLAY nix develop --command go test -tags nolibopusfile ./... > "$out/go-tests.log" 2>&1; then
        results+=("PASSED  go-tests"); echo passed
    else
        results+=("FAILED  go-tests (see $out/go-tests.log)"); echo FAILED
    fi
fi
run stereo-linux      "$here/stereo-test.sh" linux "$linux"
run stereo-wine       "$here/stereo-test.sh" wine "$winclient"
run mic-stereo-linux  "$here/mic-stereo-test.sh" linux "$linux"
run mic-stereo-wine   "$here/mic-stereo-test.sh" wine "$winclient"
run admin-linux       "$here/admin-test.sh" linux "$linux"
run admin-wine        "$here/admin-test.sh" wine "$winclient"
run sounds-linux      "$here/sounds-test.sh" linux "$linux"
run sounds-wine       "$here/sounds-test.sh" wine "$winclient"
run window-wine       "$here/window-test.sh" "$exe" "$linux"
run engine-linux      "$here/engine-test.sh" "$engine"
run quality-linux     "$here/quality-test.sh" "$engine"
run monitor-linux     "$here/monitor-test.sh" "$engine"

echo
printf '%s\n' "${results[@]}"
for r in "${results[@]}"; do [[ "$r" == FAILED* ]] && exit 1; done
exit 0
