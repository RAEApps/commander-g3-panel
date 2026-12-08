# Tieline Commander

A Windows app for monitoring and controlling Tieline Commander G3 rack codecs over IP. It shows
the codec's front panel, and its keypad and menu selector work the menus and make and answer calls.

Unofficial: not made or endorsed by Tieline. Tested only on a TLR300B.

Download the latest version from [Releases](https://github.com/RAEApps/tieline-commander/releases).
Windows warns about it on first run because it isn't signed.

**The codec's control port (TCP and UDP 5550) has no login that we have found.** Keep it off the public
internet. The codec accepts one controller at a time over TCP.

## Build

Needs Go 1.26 and [Wails](https://wails.io) 2.11.

    go test ./...
    wails build

The app is written to `build/bin/tieline-commander.exe`. Add codecs from **Codecs**; each gets
its own panel in the window. They connect in monitor mode; tick **Enable control** to operate one.
Incoming calls show in a banner, and ring through this PC's speakers unless **Ring sound** is off.
Codecs connect over TCP; UDP is available per codec but has not been tried on real hardware.

The codec list is saved in `%AppData%\TielineCommander\phonebook.json`.
Daily logs, including the keys pressed, are kept in `logs` beside it for 90 days.
