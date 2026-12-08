# Tieline Commander

Go/Wails replacement for Tieline's TLG3GUI codec controller. It starts **monitor-only**:
`codec` sends nothing but queries, hellos and ACKs (a test enforces this) until
control is enabled, which a dropped link turns off again. Commands (keys, dial, hang up)
are never resent. The codec accepts one TCP controller at a time.

- Test: `go vet ./... && go test ./...`
- Build: `wails build` -> `build/bin/tieline-commander.exe`
- Protocol probe: `go run ./cmd/probe -addr <ip> [-hello]`

Layout: `rptp/` wire framing, `codec/` connection and panel state, `frontend/dist/` plain
HTML/JS (hand-written, no npm).

Don't connect to live codecs without asking. The test codec's address is in `CLAUDE.local.md` (not committed).
