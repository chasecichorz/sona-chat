#!/usr/bin/env bash
# Runs a command in a private world for Sona Chat's tests (bubblewrap):
#  - no network but its own loopback (127.0.0.1): no real Mumble server,
#    no sonalinux.com, can be reached;
#  - an empty /dev without sound cards (/dev/snd), so nothing can be heard
#    or recorded from the real microphone;
#  - the person's display, sound server, D-Bus and screen reader are not
#    passed in (the test makes its own folders and display);
#  - a clean environment (env -i), so nothing of the person's session leaks;
#  - a /tmp of its own: on the real disk it is SC_PRIVATE_TMP (default
#    /tmp/sona-chat-tests/private/tmp). The running screen reader, Linda,
#    attaches its Wine bridge to every Wine prefix it can find: by the
#    prefix's path, or by looking in /tmp up to four folders deep. Test
#    prefixes live in this /tmp, so Linda finds neither (the window test
#    checks that no Linda program joined its Wine). Linda's bridge in a test
#    prefix made SonaChat.exe hang at start, crashed Wine's plug and play
#    service, kept "wineserver -w" waiting, and could have read the test's
#    windows on the real screen reader.
# The rest of the file system is the real one, read and write, so the Nix
# store and the source folder work. Paths given to the test must not be in
# /tmp (they would not be found inside); give /nix/store paths.
#
# The test has its own process numbers (--unshare-pid) and runs as a
# process group of its own (setsid). When it ends, or when this script is
# stopped, that group is stopped: only processes the test started are in it.
set -uo pipefail
private_tmp=${SC_PRIVATE_TMP:-/tmp/sona-chat-tests/private/tmp}
mkdir -p "$private_tmp" && chmod 700 "$private_tmp"
setsid bwrap --bind / / --bind "$private_tmp" /tmp --dev /dev --tmpfs /dev/shm --unshare-net --unshare-ipc --unshare-pid --die-with-parent \
    -- /usr/bin/env -i PATH="$PATH" TERM=dumb LANG=C.UTF-8 "$@" &
group=$!
stop_group() {
    kill -TERM -- "-$group" 2>/dev/null || return 0
    for _ in 1 2 3 4 5 6 7 8 9 10; do
        kill -0 -- "-$group" 2>/dev/null || return 0
        sleep 0.5
    done
    kill -KILL -- "-$group" 2>/dev/null || true
}
trap stop_group EXIT
trap 'exit 143' INT TERM HUP
wait "$group"
