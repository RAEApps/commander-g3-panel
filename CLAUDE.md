# Commander G3 Panel

Go/Wails replacement for Tieline's TLG3GUI codec controller. It starts **monitor-only**:
`codec` sends nothing but queries, hellos and ACKs (a test enforces this) until
control is enabled, which a dropped link turns off again. Commands (buttons, knobs)
are never resent. The codec accepts one TCP controller at a time.

- Test: `go vet ./... && go test ./...`, and `node --test frontend/controls.test.js` for the panel controls
- Build: `wails build` -> `build/bin/commander-g3-panel.exe`
- Protocol probe: `go run ./cmd/probe -addr <ip> [-hello]`

Layout: `rptp/` wire framing (TCP and UDP), `codec/` connection and panel state, `app.go` one session per
codec, `phonebook.go` saved codecs, `frontend/dist/` plain
HTML/JS (hand-written, no npm; `controls.js` is the buttons, knobs and selector).

Don't connect to live codecs without asking. The test codec's address is in `CLAUDE.local.md` (not committed).

Release: set `productVersion` in `wails.json` (`YYYY.MM.minor`), `wails build -trimpath`, tag
`v<version>`, then `gh release create` with the exe.
