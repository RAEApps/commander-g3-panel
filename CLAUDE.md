# Tieline Commander

Go/Wails replacement for Tieline's TLG3GUI codec controller. Currently **monitor-only**:
`codec` must send nothing but identity queries, hellos and ACKs (a test enforces this).

- Test: `go vet ./... && go test ./...`
- Build: `wails build` -> `build/bin/tieline-commander.exe`
- Protocol probe: `go run ./cmd/probe -addr <ip> [-hello]`

Layout: `rptp/` wire framing, `codec/` connection and panel state, `frontend/dist/` plain
HTML/JS (hand-written, no npm).

Test codec: 192.168.11.11 (spare; identifies as TLR350). Don't connect to live codecs without asking.
