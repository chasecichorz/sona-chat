Sona Chat
=========

Sona Chat is a talking Mumble voice chat program for Windows, made for
people who use a screen reader: NVDA, JAWS or Narrator.

Sona Chat is based on Barnard by Storm Dragon
(git.stormux.org/storm/barnard), which continued bmmcginty's original
Barnard. The Mumble connection, the stereo sound, file playback and
recording are Barnard's own code; Sona Chat puts them in a plain Windows
window. It is free software under the GNU General Public License,
version 2 only (LICENSE.txt).


Installing
----------

1. Unzip the zip file to a folder of your own, for example your
   Documents folder. You get a folder called Sona Chat.
2. Open SonaChat.exe in that folder.

That is all. Nothing else needs to be installed. The first time, Windows
may ask whether to allow Sona Chat on the network: say yes. Windows
SmartScreen may also warn about a program it does not know yet: choose
More info, then Run anyway.

To remove it, delete the folder. Your settings are in
%APPDATA%\Sona Chat; delete that folder too if you want them gone.


The window
----------

The window has four parts. Tab and Shift+Tab move between them.

- Server list. Sona's server (sonalinux.com) is already in it.
  Enter connects to the server that is chosen. The buttons after the
  list add, edit and remove servers.
- Who is here. The channels of the server and the people in them, as a
  tree. Enter on a channel joins it. Enter on a person writes them a
  private message.
- Chat history. Everything that happens and every message. You can read
  it with the arrow keys; new lines do not move your place.
- Message box. Type, then press Enter to send to your channel.

Under the message box: the Monitor my audio and Test my microphone check
boxes, and the Monitor volume slider (see Hearing yourself, below).

Your screen reader also reads events and messages as they come (someone
joined, a message). With NVDA this works best when the file
nvdaControllerClient.dll from NVDA's controller client is next to
SonaChat.exe. Without it, Sona Chat uses Windows' own notifications,
which Narrator and JAWS read. You can turn this off in Settings.

The title of the window always says the state, for example "Sona Chat:
Connected to Sona, in Lobby, talking". NVDA reads it with Insert+T.


Keys
----

In Who is here:
  Right arrow       a person louder, for you only
  Left arrow        a person quieter, for you only
  Backspace         normal volume
  M                 mute or unmute a person for you only (on yourself:
                    mute yourself for everyone; on a channel: mute the
                    whole channel for you)
  Applications key or Shift+F10   a menu with all of these
  On a channel the arrow keys open, close and move as in any tree.

Anywhere in the window:
  Ctrl+T            talk on or off
  Alt+M             mute yourself (Audio menu, Mute myself)
  M                 mute yourself too, everywhere except in the message
                    box and the chat history, where it is a letter
  Alt+D             deafen yourself
  Ctrl+R            record on or off
  Ctrl+O            play a sound file to the channel, in stereo
  Ctrl+Shift+O      stop the file
  Ctrl+P            private message to the person chosen in Who is here
  Ctrl+I            say the status
  F9                noise suppression on or off
  F12               automatic microphone level on or off
  F8                Monitor my audio on or off: hear yourself
  Shift+F8          Test my microphone on or off: hear yourself,
                    nothing is sent
  Alt+Shift+Up      the monitor louder
  Alt+Shift+Down    the monitor quieter
  F3                times in the chat history
  Ctrl+L            clear the chat history
  Ctrl+1 to Ctrl+4  go to the server list, Who is here, the history,
                    the message box
  F1                the keys
  Ctrl+Q or Alt+F4  exit

Talk key in every program: Ctrl+Alt+T starts and stops talking even
while you are in another program. In Settings (Server menu) you can
choose another key, turn it off, or choose "Talk only while I hold the
key" for push to talk.

The keys are the same as in Barnard on Sona, where Windows allows. You
can change them in the settings file while Sona Chat is closed:
%APPDATA%\Sona Chat\sona-chat.toml


Channels and people
-------------------

The Applications key (or Shift+F10) on a channel or a person in Who is
here also has these. What you may not do, the server refuses, and Sona
Chat says so.

On a channel:
- Channel information: who and how many are in it, the limit, where it
  is, links, whether you may go in, and its description.
- Set channel password, and Remove channel password, on a channel you
  run. The password is typed hidden and has no spaces.
- Set channel position: the order of the channels (lower comes first).
- Link with my channel, or Unlink: linked channels hear each other.
- On the top channel: List server administrators.

When you go to a channel that has a password, Sona Chat asks for it,
typed hidden. The right one is remembered for that server, so next time
you go straight in. A wrong one is not kept, and you are asked again.

On a person, Roles and permissions (on a server or channel you run):
- Register them first if they aren't registered: roles need it.
- Make them a server administrator (they can run every channel), or an
  administrator of the channel they are in, or take it away.
- Say their roles and permissions in their channel.
- Permissions for them in that channel: go in, speak, write messages,
  make channels, move people, mute and deafen others, kick and ban; each
  allowed, denied, or left to the channel's usual rules.

If the server doesn't answer, Sona Chat says so: wait a moment and try
again. Mumble servers drop messages that come too fast.

Sound quality: by itself, Sona Chat sends at the best quality the
server allows. Sona's server allows Mumble's best. To choose another,
use the Audio menu, Audio quality (it opens Settings there):

- Automatic, the best the server allows. This is the usual choice.
- Highest: the most the server allows. On a server with a tight limit
  it takes longer packets, if they leave more room for the sound.
- High: about 96 kilobits a second in stereo, 64 in mono.
- Medium: about 48 kilobits.
- Low: about 24 kilobits, to save data on a weak connection.
- Custom: the number of kilobits you type, 8 to 510.

Sona Chat never sends more than the server allows. If the server lowers
its limit, Sona Chat follows, and says so in the chat history.

Stereo or mono when sending: stereo sends a stereo microphone or file in
stereo; mono always sends one channel.

Audio packet length: Automatic (10 milliseconds, or what Highest picks),
10, 20, 40 or 60 milliseconds. Longer packets save data; shorter ones
have less delay.

A new quality is used at once while you are connected. A new packet
length is used at once too, or, while you talk or a file plays, the next
time you start talking. Say the status (View menu, or Ctrl+I) to hear
the quality, for example "Audio quality: High, 96 kilobits, stereo,
10 millisecond packets".


Hearing yourself
----------------

Monitor my audio (F8, the check box under the message box, or the Audio
menu) plays your own voice while you talk, exactly as the others hear
it: after the audio quality, encoded and decoded again. Use it to check
your microphone level, the quality you chose, and noise. It plays only
while Sona Chat sends your voice (and a file you play to the channel).
It is off until you turn it on, and Sona Chat remembers your choice.
Sona Chat says "Monitor my audio on" and "off".

Test my microphone (Shift+F8, or its check box) is for when you are not
talking, or not connected at all: you hear yourself in the same way,
and nothing is sent, so nobody else hears it. Talking ends the test.

Monitor volume: the slider after the check boxes, or Alt+Shift+Up and
Alt+Shift+Down, ten percent at a time. 100 percent is as loud as the
others hear you. It is also in Settings.

Use headphones. From speakers, your microphone hears your voice again,
and you get an echo; Sona Chat says so the first time you turn it on.

You hear yourself a little later than you speak, about a tenth of a
second, as the others do.


Stereo
------

Sona Chat keeps Barnard's stereo, in both directions:

- If your microphone or sound card input is stereo, Sona Chat sends it
  in stereo. Choose it in the Audio menu, Sound devices.
- Other people who send stereo are heard in stereo: their left stays on
  your left and their right on your right.
- Files you play to the channel (Ctrl+O) are sent in stereo.

Files: WAV, FLAC and Ogg Vorbis files play as they are. MP3 and other
files, and web addresses, need ffmpeg.exe in the Sona Chat folder.

Recordings (Ctrl+R) are WAV files in Music\Sona Chat recordings, with
everyone you hear and what you say. The server tells everyone that you
record. FLAC and Opus recordings need ffmpeg.exe.


Settings
--------

Audio menu, Sound devices: choose your microphone and your speakers or
headphones. Choose a stereo microphone or line input here for stereo.

Server menu, Settings: your name, microphone, speakers or headphones,
volumes, event sounds, reading by the screen reader, noise suppression,
audio quality, recording folder and format, the talk key, Monitor my
audio and the monitor volume.

Your name starts as your Windows account name. Your identity on Mumble
servers is a certificate Sona Chat makes the first time, in
%APPDATA%\Sona Chat\sona-chat-certificate.pem. Keep a copy of it: a
server that registered your name knows you by it.

When a server has a certificate of its own that Windows does not know
(common for Mumble servers), Sona Chat asks once whether to trust it,
and remembers your answer for that server.


Building
--------

Sona Chat is built on Linux with Nix: "nix build" makes the zip file.
The tests are in the tests folder; see the top of each script.
