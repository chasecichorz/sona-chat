#!/bin/bash
# barnard-sound.sh
# Description: Sounds and notification script for barnard.
#
# Copyright 2019, F123 Consulting, <information@f123.org>
# Copyright 2019, Storm Dragon, <storm_dragon@linux-a11y.org>
#
# This is free software; you can redistribute it and/or modify it under the
# terms of the GNU General Public License as published by the Free
# Software Foundation; either version 3, or (at your option) any later
# version.
#
# This software is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the GNU
# General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with this package; see the file COPYING.  If not, write to the Free
# Software Foundation, Inc., 51 Franklin Street, Fifth Floor, Boston, MA
# 02110-1301, USA.
#
#--code--
                                                                                                                                                                
# shellcheck disable=SC2329
# 1 is off, 0 is on
notify=0
sound=0

# Select notify type, notify-send or fenrir
notifyType="fenrir"

connect() {
    [[ $sound ]] && play -n synth .05 pl 1050 pl 1100 remix - pad 0 .05 repeat
    [[ $notify ]] && notify "${1}ed."
}

disconnect() {
    [[ $sound ]] && play "|sox -np synth .1 sin 350 sin 440 norm -4 pad 0 .1 repeat 10 remix -" fade p 0 1 .5
    [[ $notify ]] && notify "${1}ed."
}

is_function() {
    LC_ALL=C type "$1" 2> /dev/null | grep -q "$1 is a function"
}

join() {
    [[ $sound ]] && play "|sox -np synth .04 sin 1400 sin 2060 sin 2450 sin 2600 norm -8 remix - pad 0 .02 repeat 25" fade p 0 .75 .5
    [[ $notify ]] && notify "$2 ${1}ed the channel."
}

leave() {
    [[ $sound ]] && play -n synth .5 sin 480 sin 620 remix - norm -8 pad 0 0.5 repeat
    [[ $notify ]] && notify "$2 left the channel."
}

micdown() {
    [[ $sound ]] && play -qnV0 synth .25 sin G6:E5  norm -8
    [[ $notify ]] && notify "You have stopped transmitting."
}

micup() {
    [[ $sound ]] && play -qnV0 synth .25 sin E5:G6  norm -8
    [[ $notify ]] && notify "You are now transmitting."
}

mute() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You muted yourself."
    else
        [[ $notify ]] && notify "$2 muted."
    fi
}

unmute() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You unmuted yourself."
    else
        [[ $notify ]] && notify "$2 unmuted."
    fi
}

mutedeafen() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You muted and deafened yourself."
    else
        [[ $notify ]] && notify "$2 muted and deafened."
    fi
}

deafen() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You deafened yourself."
    else
        [[ $notify ]] && notify "$2 deafened."
    fi
}

undeafen() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You undeafened yourself."
    else
        [[ $notify ]] && notify "$2 undeafened."
    fi
}

muteundeafen() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You undeafened yourself. Your microphone remains muted."
    else
        [[ $notify ]] && notify "$2 muted and undeafened."
    fi
}

unmuteundeafen() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You unmuted and undeafened yourself."
    else
        [[ $notify ]] && notify "$2 unmuted and undeafened."
    fi
}

unmutedeafen() {
    if [[ "$2" == "me" ]]; then
        [[ $notify ]] && notify "You unmuted and deafened yourself."
    else
        [[ $notify ]] && notify "$2 unmuted and deafened."
    fi
}

msg() {
    [[ $sound ]] && play -n synth .3 sin 1290:1490 sin 1494:1294 remix - norm -8
    [[ $notify ]] && notify "$1 from $2: $3"
}

notify_fenrir() {
    local message="$1"
    local socatFile=""
    if ! command -v socat > /dev/null 2>&1; then
        return 1
    fi
    if [[ -e "/tmp/fenrirscreenreader-daemon.sock" ]]; then
        socatFile="/tmp/fenrirscreenreader-daemon.sock"
    else
        socatFile="$(find /tmp/ -maxdepth 1 -type s -name 'fenrirscreenreader-*.sock' | head -1)"
    fi
    if [[ -z "$socatFile" ]]; then
        return 1
    fi
    printf 'command notify %s\n' "$message" | socat - "UNIX-CLIENT:$socatFile" > /dev/null 2>&1
}

notify_speech() {
    local message="$1"
    if command -v spd-say > /dev/null 2>&1; then
        spd-say "$message" > /dev/null 2>&1 && return 0
    fi
    if command -v espeak-ng > /dev/null 2>&1; then
        espeak-ng "$message" > /dev/null 2>&1 && return 0
    fi
    return 1
}

notify() {
    local message="$*"
    if [[ "$notifyType" == "notify-send" ]]; then
        command -v notify-send > /dev/null 2>&1 && notify-send "$@" && return 0
    else
        notify_fenrir "$message" && return 0
    fi
    notify_speech "$message" || true
}

pm() {
    [[ $sound ]] && play -n synth .5 sin 440 sin 480 remix - norm -8
    [[ $notify ]] && notify "$1 from $2: $3"
}

recordstart() {
    [[ $notify ]] && notify "Recording started."
}

recordstop() {
    [[ $notify ]] && notify "Recording stopped."
}

recorderror() {
    [[ $notify ]] && notify "Recording error: $3"
}

userrecordstart() {
    [[ $notify ]] && notify "$2 started recording."
}

userrecordstop() {
    [[ $notify ]] && notify "$2 stopped recording."
}

status() {
    # If transmitting: Payphone coin drop tones (1700+2200 Hz simultaneous, like quarter = 5 tones)
    # If not transmitting: Special Information Tone (SIT) - call failed (913.8, 1370.6, 1776.7 Hz)
    if [[ "$3" == "transmitting" ]]; then
        [[ $sound ]] && play -n synth .025 sin 1700 sin 2200 remix - norm -12 pad 0 .025 repeat 4
        [[ $notify ]] && notify "You are transmitting."
    else
        [[ $sound ]] && play -n synth .250 sin 913.8 pad 0 .050 norm -15 : synth .250 sin 1370.6 pad 0 .050 norm -15 : synth .350 sin 1776.7 remix - norm -15
        [[ $notify ]] && notify "You are not transmitting."
    fi
}

if is_function "$1" ; then
    eval "$1" "$1" "$2" "$3" &> /dev/null
else
    echo "The given barnard event has not yet been added."
fi

exit 0
