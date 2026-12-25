# Commander G3 Panel

![Commander G3 Panel with three codecs connected](docs/screenshot.webp)

A Windows app for monitoring and controlling Tieline Commander G3 rack codecs over IP. It shows
the codec's front panel, and its keypad and menu selector work the menus and make and answer calls.
Click **?** in the app for help on every feature.

Unofficial: not made or endorsed by Tieline. Tested only on a TLR300B.

Download the latest version from [Releases](https://github.com/RAEApps/commander-g3-panel/releases).
Windows warns about it on first run because it isn't signed.

Ask questions and suggest ideas in [Discussions](https://github.com/RAEApps/commander-g3-panel/discussions);
report bugs in [Issues](https://github.com/RAEApps/commander-g3-panel/issues).

**The codec's control port (TCP and UDP 5550) has no login that we have found.** Keep it off the public
internet. The codec accepts one controller at a time over TCP.

## Build

Needs Go 1.26 and [Wails](https://wails.io) 2.11.

    go test ./...
    wails build

The app is written to `build/bin/commander-g3-panel.exe`. Add codecs from **Codecs**; each gets
its own panel in the window. They connect in monitor mode; tick **Enable control** to operate one.
Codecs left connected when the app closes reconnect, in monitor mode, when it next starts.
With control on, click a codec's panel to type on its keypad: digits, `*` and `#`, Enter for **ENTER DIAL**,
and Backspace or Delete for **CLEAR**.
Incoming, dropped, failed and poor-quality calls show in a banner, and sound through this PC's speakers unless **Alert sounds** is off.
If the window isn't in front, its taskbar button flashes until it is.
Dropped and failed calls show the codec's reason, such as "Network error", when it gives one.
A call the far end hangs up ("Remote Disconnected") isn't alerted; it's listed in the call history as ended by far end.
The codec's buzzer is alerted too, unless a call is connecting or ringing. On codecs with Tieline's preset functions, someone
at the far end can sound it by pressing **F2** then **0** quickly during a call. The codec doesn't say why its buzzer sounds, so
during a call the app takes it for a page from the far end, though another alarm set up in ToolBox would look the same.
A call is poor after 10 seconds under 70% in either direction (30% on phone lines). The app reads this
from the codec's screen, so it can't tell while the codec's menus are open.
Under each codec, **Levels, calls and codec messages** lists its last 50 calls since connecting, with their bitrates and how they ended.
Codecs connect over TCP; UDP is available per codec but has only been tested in monitor mode.

The codec list is saved in `%AppData%\TielineCommander\phonebook.json`.
**Settings** exports everything you've set up to a file, to import on another PC. Importing replaces that PC's settings.
Imported codecs don't connect until you tell them to. (**Import** in **Codecs** just adds codecs to the list.)

Daily logs, including the keys pressed, are kept in `logs` beside it for 90 days, up to 20 MB a day.

## License

MIT. See [LICENSE](LICENSE).
