# Tieline Commander

Go/Wails replacement for Tieline's TLG3GUI codec controller. It starts **monitor-only**:
`codec` sends nothing but identity queries, hellos and ACKs (a test enforces this) until
control is enabled, which a dropped link turns off again. Key presses are never resent.

- Test: `go vet ./... && go test ./...`
- Build: `wails build` -> `build/bin/tieline-commander.exe`
- Protocol probe: `go run ./cmd/probe -addr <ip> [-hello]`

Layout: `rptp/` wire framing, `codec/` connection and panel state, `frontend/dist/` plain
HTML/JS (hand-written, no npm).

Test codec: 192.168.11.11 (spare; identifies as TLR350). Don't connect to live codecs without asking.
