# Verification (2026-12-27)
- Added selectable binary TCP 1E/4E to existing 3E driver; missing frame retains 3E. No new dependencies or write commands.
- Local Go 1.25.5 linux/amd64: go test -p=2 -count=1 -v ./... passed (1E and 4E exact-request fixtures, segmented reply, serial and PLC error rejection, default 3E and runtime lifecycle). Independent Python 3E simulator also passed when explicitly enabled (6 top-level tests, including simulator). Standalone go build -p=2 -buildvcs=false passed.
- Mitsubishi SH-080008 (pp. 392, 403–406) and SH-080956 (pp. 26, 40) define frames and bit order. The previous 3E M nibble order was reversed; it is corrected across all three modes.
- 1E D/M group sizes bounded to 64/256, no non-PC routing; 4E serial IDs validated, no parallel requests. No hardware, platform deployment or container image acceptance.
