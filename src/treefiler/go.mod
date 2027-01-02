module treefiler

go 1.26.0

require (
	atomicfile v0.0.0
	charm.land/bubbletea/v2 v2.4.2
	github.com/creack/pty v1.1.24
	github.com/jiikko/dotfiles/src/termsafe v0.0.0
	github.com/jiikko/dotfiles/src/tuikit v0.0.0
	github.com/quasilyte/go-ruleguard/dsl v0.3.23
	golang.org/x/sys v0.47.0
	subproc v0.0.0
	userdirs v0.0.0
)

require (
	github.com/alecthomas/chroma/v2 v2.27.0 // indirect
	github.com/charmbracelet/colorprofile v0.4.3 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20261229025949-248a43a2084f // indirect
	github.com/charmbracelet/x/ansi v0.12.0 // indirect
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/dlclark/regexp2/v2 v2.5.2 // indirect
	github.com/jiikko/dotfiles/src/testwait v0.0.0
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/mattn/go-runewidth v0.0.30 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/xo/terminfo v1.0.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	safefs v0.0.0
)

replace github.com/jiikko/dotfiles/src/termsafe => ../termsafe

replace github.com/jiikko/dotfiles/src/tuikit => ../tuikit

replace subproc => ../subproc

replace atomicfile => ../atomicfile

replace safefs => ../safefs

replace userdirs => ../userdirs

replace github.com/jiikko/dotfiles/src/testwait => ../testwait

replace oplog => ../oplog

require oplog v0.0.0

require github.com/bits-and-blooms/bitset v1.24.6 // indirect
