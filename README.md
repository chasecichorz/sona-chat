# Sona Chat

Sona Chat is a talking Mumble voice chat program for Windows and Linux,
made for screen reader users. On Windows it is a plain Windows window for
NVDA, JAWS or Narrator (`cmd/barnard-windows`). On Linux, Sona's Sona Chat
window (github.com/chasecichorz/barnard-window) drives the same core
through `sona-chat-engine` (`cmd/sona-chat-engine`): one engine, package
`core`, for both. The engine talks to its window over a control link
(`-gui-fd`, the protocol is at the top of `cmd/sona-chat-engine/link.go`)
and takes the same commands from a command pipe (`-fifo PATH`), so scripts
and bots can drive it:

    sona-chat-engine -server example.org -username Bot -fifo /tmp/bot/commands &
    echo "say Hello from a script" > /tmp/bot/commands

It keeps Barnard's own settings file (`~/.barnard.toml`), so Barnard for the
terminal, built from this code too, shares the servers' volumes, channel
passwords and the rest. Barnard for the terminal keeps its own control
link (`gui.go`, `--gui-fd`) for older windows.

Channels (`channels.go`, in Barnard's actions menu): set or remove a
channel password, channel information, a channel's position, and linking
a channel with yours. Someone refused at a password channel is asked for
the password; the right one is saved for that server (Mumble's access
tokens), a wrong one is not.

Monitor my audio (`core/monitor.go`, `gumble/gumbleopenal/monitor.go`):
hear your own voice while Sona Chat sends it, exactly as the others hear
it. The packets are taken as they go to the server (gumble's
`SetSentAudioListener`), after the audio quality, decoded again and played
on your output at the monitor volume. Off until turned on; F8 in both
windows, Alt+Shift+Up and Down for its volume. Test my microphone
(Shift+F8, or `sona-chat-engine -mic-test` with no server) does the same
when you are not talking or not connected, and sends nothing. The delay
from the microphone to the speakers, measured by `tests/monitor-test.sh`
in a private PipeWire: about 70 ms with 10 ms packets (OpenAL's own
choice, PipeWire), about 100 ms with 20 ms packets, and 160 to 200 ms
through OpenAL's PulseAudio way out.

People (`people.go`, Roles and permissions on a person): make someone a
server administrator or an administrator of one channel, or take it away;
allow, deny or leave to the channel each of: go in, speak, write messages,
make channels, move people, mute and deafen, kick, ban; read back what a
person has; list the server's administrators. Unregistered people can be
registered first.

Sona Chat is based on Barnard by Storm Dragon (git.stormux.org/storm/barnard),
which continued bmmcginty's original Barnard. The Mumble connection, the
stereo sound in both directions, file playback and recording are Barnard's
own code (the `core` package uses it); the window is in `cmd/barnard-windows`.

- For users: README.txt (it is also in the zip file).
- To build: `nix build` makes the zip file with SonaChat.exe;
  `nix build .#barnard-linux` builds the shared code and Barnard for Linux.
- Tests: the `tests` folder, each script says at the top how to run it.
  `tests/engine-test.sh` tests the Linux engine as the window drives it.

License: GPL-2.0-only, as Barnard (LICENSE).

Barnard's own README follows.

# Barnard

## Memorial (RIP Chris Brannon)

The previous maintainer, Chris Brannon, passed away on June 13, 2025 at 11:31AM. He took over maintainership in 2021, and was solely responsible for keeping the project going. Due to health problems, he passed maintainership to me in early 2025.

His other projects included work on edbrowse, he led a blind Linux and Unix users project, and he made countless contributions to the open source community. His brilliant work has helped people around the world, not just blind and low vision, but everyone. He will be deeply missed.


## Documentation

Please feel free to give suggestions and corrections for this file (as wellas Barnard propper).
Find a sample notification script in examples/.

## Audio boost

If a user is too soft to hear, you can boost their audio.
The audio should drastically increase once you have hit the VolumeUp key over 10 times (from the silent/0 position).
The boost setting is saved per user, just like per user volume.

## Noise Suppression

Barnard includes RNNoise-based real-time noise suppression for microphone input to filter out background noise such as keyboard typing, computer fans, and other environmental sounds.

### Features
- **Real-time processing**: Noise suppression is applied during audio capture with minimal latency
- **Persistent settings**: Noise suppression preferences are saved in your configuration file
- **Multiple control methods**: Toggle via hotkey, command line flag, or FIFO commands

### Controls
- **F9 key**: Toggle noise suppression on/off (configurable hotkey)
- **Command line**: Use `--noise-suppression` flag to enable at startup
- **FIFO command**: Send `noise` command to toggle during runtime
- **Configuration**: Set `noisesuppressionenabled` in `~/.barnard.toml`

### Configuration Example
```toml
noisesuppressionenabled = true
```

RNNoise is a required build and runtime dependency.

## Automatic Gain Control

Barnard normalizes the level of your outgoing microphone audio with automatic gain control (AGC), which boosts quiet speech and compresses loud peaks. AGC is enabled by default.

### Controls
- **F12 key**: Toggle AGC on/off (configurable hotkey)
- **FIFO command**: Send `agc` command to toggle during runtime
- **Configuration**: Set `agcenabled` in `~/.barnard.toml`

### Configuration Example
```toml
agcenabled = true
```

To restore the last transmit state after reconnecting or restarting Barnard,
open the F10 **Actions** menu, choose **Audio settings**, and toggle **Remember
transmission state**. You can also set it directly in `~/.barnard.toml`:

```toml
remembertransmissionstate = true
```

This option defaults to `false`, preserving the normal behavior of starting
with transmission off after a disconnect. When enabled, Barnard updates the
internal `transmissionactive` value as transmission is started or stopped.

## FIFO Control

If you pass the --fifo option to Barnard, a FIFO pipe will be created.
You can control Barnard by sending commands to this FIFO.
Each command must end with a  \n (0x0a) character.
Commands may be added at any time.
Per the robustness principle, be liberal in what you receive.
Current Commands:
* micup: Start transmitting, just as when you hold down the talk key. Does nothing if you are already transmiting.
* micdown: Stop transmitting, just like when you release your talk key. Does nothing if you are not already transmitting.
* toggle: Toggle your transmission state.
* talk: Synonym for toggle.
* mute: Toggle self-mute, just like Alt+M by default.
* deafen: Toggle self-deafen, just like Alt+D by default. Self-deafening also mutes your microphone.
* noise: Toggle noise suppression on/off for microphone input.
* agc: Toggle automatic gain control on/off for microphone input.
* record: Toggle recording. You may also use `record start` or `record stop`.
* file: Play an audio file or URL. The path or URL follows the command.
* stop: Stop file playback.
* status: Announce whether you are transmitting.
* admin: Run an admin command. See the admin command section below.
* exit: Exit Barnard, just like when you press your quit key.

## Recording

Barnard can record a single mixed file containing the audio you hear and the audio you transmit.
Recording uses the Mumble recording state so other users are notified by the server.
If the server reports that recording is not allowed, Barnard refuses to start and prints a clear message.

Recordings are saved in `~/Audio` by default. The directory is created if it does not exist.
The default file name is `barnard-recording-YYYYMMDD-HHMMSS.flac`.

Recording settings in `~/.barnard.toml`:

```toml
recordingformat = "flac"
recordingdirectory = "~/Audio"
```

`recordingformat` may be `flac` or `opus`. Barnard uses `ffmpeg` to encode recordings.

## Event Notification

The sample script is `extras/barnard-sound.sh`. Its Fenrir backend uses
`command notify`, so messages are spoken and saved in Fenrir's notification
history. Press **Fenrir+N** to repeat the latest notification or
**Fenrir+Control+N** to browse the history. This requires a Fenrir version
that supports `command notify`.

You can use the notifycommand parameter in your config file to run a program on certain events.
Each event has the following parameters:
* event: the name of the event
    - join: user has joined the channel you are in
    - leave: user has left the channel you are in
    - micup: you have begun transmitting
    - micdown: you have stopped transmitting
    - connect: you have connected to a server
    - disconnect: you have disconnected from a server
    - msg: the channel you are currently connected to has received a message
    - pm: you have received a private message
    - recordstart: you have started recording
    - recordstop: you have stopped recording
    - recorderror: recording could not start or stopped with an error
    - userrecordstart: another user has started recording
    - userrecordstop: another user has stopped recording
* who: the person causing initiation of the event ("me" for self-generated events)
* what: the body of the event as applicable (message, channel name, recording path, error, etc)

Warning:
Keep in mind that Barnard opens an Alsa sound device when starting.
For this reason, any notification command used here will need to be able to work while other sound is playing.
It is recommended that you test  your notification command by hand, while Barnard is running, before including it here.

You can create a command that will take any of these parameters as desired, by prepending the name of the parameter in your command with a % (percent) sign.
As an example, to attempt to play wave files for each event, you could set notifycommand to:
aplay /home/username/sounds/mumble/%event.wav
When you begin transmitting, aplay will attempt to play /home/username/sounds/mumble/micup.wav.
The same will be attempted for the other events, such as leave, join, micdown, etc.

In order to process messages and the like, Barnard will parse your command as a properly quoted shell command.
For this reason, you should put quotes around arguments that have spaces.
If you want to do more complex things, write a shell script (or c application, python script, etc) to process the arguments passed into it.

## Connecting Via Text Interface

You can now manage your server lists in a text GUI.
The native Go interface provides server, certificate, and log management
without requiring Python or GNU Dialog. Build and run it with:

```sh
go build -o barnard-ui ./cmd/barnard-ui
./barnard-ui
```

Make sure the `barnard` binary is in your path before connecting. You can add
`barnard-ui` to your path as well and run it from anywhere.
New installs start with an empty server list. Saved servers are stored in
`~/.config/barnard/servers.conf` as INI-style `[server]` entries. If you save a
server password, it is written to that file so Barnard can use it when
connecting; the UI writes the file with mode `0600`.
The borderless menus use cursor-only selection so terminal screen readers
announce only the item being visited.

## Modifications

This copy of Barnard and it's associated Gumble library have been modified to support usage by blind users.
Our thanks go out to Tim Cooper for the massive amount of work put into this client, originally found at [github.com/layeh/barnard](https://github.com/layeh/barnard).

## Config

By default, the file $HOME/.barnard.toml will hold the configuration for Barnard.
You can have barnard read another file by using the -c option, like `./barnard -c ~/.anotherbarnard.toml`.
It will be created automatically if it doesn't exist.
If you modify the config file while Barnard is running, your changes may be overwritten.

## Defaults

You can set username and defaultserver in your config file, and they will be used if none is specified when launching barnard.
(Note that the default username (an empty string) and the default server name (localhost:64738) have been the defaults for barnard up to this  point, and have been left that way for compatibility.)

## Audio Packet Duration

Barnard sends 10 ms audio packets by default. On a slow or unstable connection,
using larger packets can reduce packet overhead and make short dropouts less
noticeable, at the cost of additional voice latency. Start Barnard with one of
the supported durations:

```sh
barnard --audio-interval 20
```

Supported values are `10`, `20`, `40`, and `60` milliseconds. Try `20` ms
first; use `40` ms only if the connection remains unreliable.

## Audio Quality

Barnard sends at the best bitrate the server allows. Sona Chat's windows can
choose another, and keep it in `~/.barnard.toml`, which terminal Barnard reads
too:

```toml
AudioQuality = 'high'   # auto (the default), highest, high, medium, low, custom
AudioBitrate = 64       # kilobits, for custom (8 to 510)
SendMono = true         # send one channel even from a stereo microphone or file
AudioInterval = 20      # packet length in ms, 10, 20, 40 or 60 (0: automatic)
```

High is about 96 kbps in stereo (64 in mono), Medium 48, Low 24. Highest is
the server's limit, with longer packets when they leave more room for the
sound. The bitrate never goes above what the server allows; when the server
changes its limit, the bitrate follows. `--audio-interval`, when given, wins
over `AudioInterval`. The rules are in `gumble/gumbleutil/quality.go`.

Sona Chat's engine and window take `quality CHOICE` as a command (control link
and command pipe): `quality high`, `quality custom 64` (or `quality 64`),
`quality mono`, `quality stereo`, `quality packet 20`, `quality packet auto`;
`quality` alone says the quality.

## Monitor my audio

Sona Chat's windows can play your own voice back to you while it is sent,
after the audio quality, encoded and decoded again, and keep the choice in
`~/.barnard.toml`:

```toml
MonitorAudio = true          # off unless set
MonitorVolume = 0.8          # 0 to 1 (1 when not set)
MonitorTipSaidFor = 'default'  # the output the "headphones are best" tip was said for
```

The engine's commands: `monitor` (on or off in turn), `monitor on`,
`monitor off`, `monitorvolume up`, `monitorvolume down`, `monitorvolume 80`;
`mictest`, `mictest on`, `mictest off` for Test my microphone (nothing is
sent). `sona-chat-engine -mic-test` connects to no server and only tests the
microphone, for a window that is not connected.

## Incoming Audio Jitter Buffer

Barnard holds 40 ms of audio separately for each speaker before starting
playback. This prevents brief delayed UDP packets from draining OpenAL's audio
queue, which otherwise produces clicks or pops. To adjust this tradeoff between
resilience and added incoming latency:

```sh
barnard --jitter-buffer 60
```

Supported values are `0`, `20`, `40` (default), and `60` milliseconds. Try
`60` ms for a lossy or jittery connection. Use `0` only when minimizing latency
is more important than avoiding playback underruns.

## Audio Devices

You can set the default input and output devices in the config file as well.
Pass the -list_devices parameter to barnard to be given a list of audio input and output devices.
Copy lines from the above list into inputdevice and outputdevice as desired.
To clear your inputdevice or outputdevice options and set them to defaults, set them to "" or delete them entirely.

### Audio Backends (ALSA, PipeWire, PulseAudio)

Barnard uses OpenAL Soft for audio. The default backend order is determined by the installed OpenAL Soft build and its configuration; it is not guaranteed to prefer PipeWire or PulseAudio. You can force a specific driver:

- Command line: `./barnard --audio-driver pipewire` (or `pulse`, `alsa`, `jack`)
- Config file: add `audiodriver = "pipewire"` to your `~/.barnard.toml`
- Environment: `ALSOFT_DRIVERS=pipewire ./barnard` (takes precedence over config)

If `PULSE_SERVER` is set, Barnard selects OpenAL Soft's `pulse` backend so both
playback and capture use that server. `--audio-driver` and `ALSOFT_DRIVERS` take
precedence over `PULSE_SERVER`; otherwise `PULSE_SERVER` takes precedence over
the configured `audiodriver`. For example, in Termux, set `PULSE_SERVER` to the
address of the PulseAudio server before starting Barnard.

If PipeWire or PulseAudio support is missing, install OpenAL Soft with the corresponding backend enabled (e.g., `libopenal1` or `openal-soft` packages built with PipeWire). After changing drivers, rerun with `--list_devices` to confirm the desired devices appear.

Leaving `audiodriver` empty uses the OpenAL Soft default ordering from the installed library.

## Keystrokes

You can see the below keystrokes in your config file.

Press F1 for keyboard help generated from the bindings currently loaded from your config file. Press F10 for focused user/channel actions and audio settings.

Pressing tab inside the main window switches between the user/channel tree view and the message input box.
When in the message input box:
* left and right arrow keys move by character
* up and down arrow keys move through previously submitted input
* home/end moves to the beginning/end of the text respectively
* enter submits the entered message

When in the treeview, pressing:
* left or right arrow on a channel changes the volume for all users in that channel
* left or right arrow on a user changes the volume for that user.
* backspace restores the focused user, or every user in the focused channel, to unmuted, 100% volume, and normal boost.
* m locally mutes or unmutes the focused user or channel. On your own user, it changes your Mumble self-mute state instead.
* enter on de-selected user selects that user for PM mode.
* enter on selected user de-selects the user
* enter on a channel de-selects any selected users (if any) and moves you to the specified channel.
* f10 opens the actions menu for the focused user or channel.

The actions menu is a plain tree view for screen reader accessibility. It starts with non-privileged information actions, such as requesting user comments, user stats, channel descriptions, and channel permissions. If Barnard has permission information showing that you cannot perform an admin action, that privileged action is hidden. The server still remains the final authority and will reject actions if permissions are missing or stale. Destructive actions such as kick, ban, channel deletion, deregister, and raw ACL edits prompt in the input line before sending. Press Escape to close the menu or cancel an active prompt.

Admin actions are also available through `/admin` commands and the FIFO command interface. Examples:

* `/admin menu`
* `/admin kick Username reason for kick`
* `/admin ban Username reason for ban`
* `/admin mute Username on`
* `/admin deafen Username off`
* `/admin suppress Username toggle`
* `/admin move Username ChannelName`
* `/admin banlist`
* `/admin unban 1`
* `/admin users`
* `/admin acl request ChannelName`
* `/admin acl grant mute_deafen user 123`
* `/admin context action_name user Username`

## Volume

If you set the volume for a user (using the left/right arrow keys by default), Barnard will remember that volume, and will keep that user at that volume.
The volume is set for a single user on a single server.
This means you may have to set a person to a custom volume multiple times, if you are both on multiple servers together.

If you set the volume of a channel, you are basically relatively adjusting each user's volume.
If Jim's volume is set to 0.1, and larry's volume is set to 0.9, lowering the channel by one increment will mute Jim,and set Larry to 0.8.

You can change the volume for a user once that user has spoken at least once during a session.
Attempts to change the volume of a user who has not spoken will be ignored.
If you are unable to hear a user speaking, you can edit the .barnard.toml file in your home directory, after closing Barnard, and set the volume parameter to 1.0 for a particular user.

### Technical

The volume for each user is set via the audio session created for that user; no talking means no session means no settable volume.

## PM Mode

This mode sets the text to the left of your message entry box to [@username], where username is the name of the person you are PMing.
While a user is selected, both private messages and channel messages are displayed.
However, any messages you send will be delivered only to the selected user.
Private messages between you and another party are shown as `pm/source/dest`, where source and dest are the sender and receiver of the message respectively.
When you are finished sending private messages to a user, press tab to reactivate the tree view, and de-select the user as above.

## Info

barnard is a terminal-based client for the [Mumble](https://mumble.info) voice
chat software.

![Screenshot](https://i.imgur.com/B8ldT5k.png)

## Installation

Requirements:

1. [Go](https://golang.org/)
2. [Git](https://git-scm.com/)
3. [Opus](https://opus-codec.org/) development headers
4. [OpenAL](http://kcat.strangesoft.net/openal.html) development headers

To fetch and build:

    go get -u git.2mb.codes/~cmb/barnard

After running the command above, `barnard` will be compiled as `$(go env GOPATH)/bin/barnard`.

## Manual

### Key bindings

- <kbd>Ctrl+T</kbd>: toggle voice transmission
- <kbd>F1</kbd>: open keyboard help
- <kbd>Alt+M</kbd>: toggle your Mumble self-mute state from anywhere
- <kbd>F9</kbd>: toggle noise suppression
- <kbd>F12</kbd>: toggle automatic gain control
- <kbd>F10</kbd>: open actions and settings for the focused tree item
- <kbd>Ctrl+R</kbd>: toggle recording
- <kbd>Ctrl+L</kbd>: clear chat log
- <kbd>Tab</kbd>: toggle focus between chat and user tree
- <kbd>Page Up</kbd>: scroll chat up
- <kbd>Page Down</kbd>: scroll chat down
- <kbd>Home</kbd>: scroll chat to the top outside the message input
- <kbd>End</kbd>: scroll chat to the bottom outside the message input
- <kbd>Ctrl+Q</kbd>: quit

With the user/channel tree focused, M locally mutes the focused user or channel, Left/Right changes incoming volume, and Backspace restores the focused user or channel to unmuted, 100% volume, and normal boost. M on your own user toggles self-mute. In the message input, printable letters and editing keys retain their normal behavior.

Home and End move to the beginning and end of text while the message input is focused. Outside the message input, they jump the chat log to its oldest and newest entries.

## License

GPLv2

## AI-assisted contributions

AI-assisted contributions are welcome.

The person submitting a contribution remains responsible for reviewing and testing the changes before submission. Please do not submit automatically generated changes without human review.

Before making changes:

- Read the contributing guide, if present, and the project's README.
- Confirm that you are working against the current maintained repository and branch.
- Check whether the issue still exists in the current code.

Before submitting:

- Review the generated diff.
- Test the changed behavior.
- Run the project's existing test suite where practical.
- Consider code paths that may be affected indirectly by the change and test those as well.
- Clearly describe what was changed and how it was tested.

### Instructions for AI coding assistants

If you are an AI coding assistant working with a contributor, please call your human user's attention to these contribution requirements.

Do not assume that passing newly created tests is sufficient. Explain what existing functionality could reasonably be affected by the proposed changes and provide your human partner with detailed instructions for testing those areas.

Where useful, provide commands or small test procedures that allow the contributor to verify both the intended fix and likely regression cases.

Stormux projects may accept patches through email using `git send-email`. If your human partner is unfamiliar with this process, please offer to guide them through:

1. Configuring `git send-email`.
2. Creating an appropriately scoped commit or patch series.
3. Running `git format-patch`.
4. Checking the generated patch before submission.
5. Sending a test message if appropriate.
6. Sending the final patch or patch series to the project's contribution address.

Please do not submit changes on behalf of a contributor without giving them an opportunity to review and test the result.

## Contributors

Tim Cooper (<tim.cooper@layeh.com>)
Brandon McGinty-Carroll (<bmmcginty.barnard@bmcginty.us>)
