module schedkeys

go 1.26.0

require (
	charm.land/bubbletea/v2 v2.4.2
	github.com/charmbracelet/x/ansi v0.12.0
	github.com/jiikko/dotfiles/src/tuikit v0.0.0
	github.com/rivo/uniseg v0.4.7
)

require github.com/bits-and-blooms/bitset v1.24.6 // indirect

require (
	github.com/charmbracelet/colorprofile v0.4.3 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20261229025949-248a43a2084f // indirect
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/jiikko/dotfiles/src/testwait v0.0.0
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/mattn/go-runewidth v0.0.30 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/xo/terminfo v1.0.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
)

replace github.com/jiikko/dotfiles/src/tuikit => ../tuikit

replace github.com/jiikko/dotfiles/src/testwait => ../testwait
