#!/usr/bin/env bash
# Runs a command in a private world for Sona Chat's tests (bubblewrap):
#  - no network but its own loopback (127.0.0.1): no real Mumble server,
#    no sonalinux.com, can be reached;
#  - an empty /dev without sound cards (/dev/snd), so nothing can be heard
#    or recorded from the real microphone;
#  - the person's display, sound server, D-Bus and screen reader are not
#    passed in (the test makes its own folders and display);
#  - a clean environment (env -i), so nothing of the person's session leaks.
# The rest of the file system is the real one, read and write, so the test's
# own folders in /tmp and the Nix store work.
#
# The test runs as a process group of its own (setsid). When it ends, or
# when this script is stopped, that group is stopped: only processes the
# test started are in it. (bubblewrap's own process number space,
# --unshare-pid, would do this too, but Wine's plug and play service
# crashed at start in most runs with it, and wineboot stopped half way.)
set -uo pipefail
setsid bwrap --bind / / --dev /dev --tmpfs /dev/shm --unshare-net --unshare-ipc --die-with-parent \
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
