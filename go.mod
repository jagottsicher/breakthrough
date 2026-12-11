module github.com/jagottsicher/breakthrough

go 1.27.0

// Pinned, not just a floor: the release binaries are built with whatever
// toolchain CI resolves from this file, and go1.27.5 is where the
// net/http and encoding/json advisories GO-2026-7038/7049/7051/7052 are
// fixed. `go 1.27.0` above stays the language requirement for building
// from source; this line is what decides which compiler actually runs.
toolchain go1.27.5

require (
	github.com/alecthomas/chroma/v2 v2.27.0
	github.com/aymanbagabas/go-udiff v0.4.1
	github.com/creack/pty v1.1.24
	github.com/emersion/go-imap/v2 v2.0.0-beta.8
	github.com/evanoberholster/imagemeta v1.1.0
	github.com/gdamore/tcell/v2 v2.13.10
	github.com/hinshun/vt10x v0.0.0-20220301184237-5011da428d02
	github.com/klauspost/compress v1.20.2
	github.com/ledongthuc/pdf v0.0.0-20250511090121-5959a4027728
	github.com/pkg/sftp v1.13.11
	github.com/richardlehane/mscfb v1.0.9
	github.com/richardlehane/msoleps v1.0.3
	github.com/rivo/tview v0.42.0
	github.com/rivo/uniseg v0.4.7
	github.com/ulikunitz/xz v0.5.16
	golang.org/x/crypto v0.56.0
	golang.org/x/image v0.45.0
	golang.org/x/sys v0.47.0
	golang.org/x/term v0.45.0
)

require (
	github.com/dlclark/regexp2/v2 v2.2.1 // indirect
	github.com/emersion/go-message v0.18.2 // indirect
	github.com/emersion/go-sasl v0.0.0-20241020182733-b788ff22d5a6 // indirect
	github.com/gdamore/encoding v1.0.1 // indirect
	github.com/kr/fs v0.1.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.3.0 // indirect
	github.com/philhofer/fwd v1.2.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/tinylib/msgp v1.6.3 // indirect
	golang.org/x/text v0.41.0 // indirect
)
